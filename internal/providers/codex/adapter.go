package codex

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/lines"
)

// Adapter delivers to a Codex thread through the thread's native queue. The TUI that owns the thread consumes the
// queued item after its current turn, without touching the draft in its input box (verified with 0.172.0, see
// docs/evidence/phase2/codex-live-queue-current.json).
type Adapter struct {
	Binary string // codex executable
	Home   string // CODEX_HOME
	Dir    string // working directory of the owned app-server
	// Screen reads the visible part of the target's pane (no scrollback), after checking the pane still runs the
	// joined process. The daemon sets it; when nil the on-screen check (DC-47) is skipped.
	Screen func(ctx context.Context, t providers.Target) (string, error)

	mu     sync.Mutex
	app    *AppServer
	states map[string]*tracked
	login  *providers.LoginCache

	usageMu    sync.Mutex
	usageTails map[string]usageTail // by rollout path
}

type tracked struct {
	offset int64
	state  State
}

// New returns an adapter for the codex executable on PATH and the default home.
func New() *Adapter {
	home, _ := os.UserHomeDir()
	return &Adapter{Binary: "codex", Home: Home(), Dir: home}
}

// ClientMessageID derives the clientUserMessageId of an attempt (a version 5 style UUID), so the same attempt is
// found again after a restart without storing anything else.
func ClientMessageID(attemptID string) string {
	sum := sha1.Sum([]byte("wmux-codex-attempt:" + attemptID))
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

// Capabilities implements providers.Described.
func (a *Adapter) Capabilities() map[providers.Capability]providers.Support {
	evidence := "docs/evidence/phase5/codex-approval-queue-current.json"
	return map[providers.Capability]providers.Support{
		providers.CapBind: {Level: providers.Verified, Version: "0.172.0", VerifiedOn: "2026-11-28",
			Reason: "pairing code: `!wmux join --code` claims CODEX_THREAD_ID and the rollout shows that command in the pane's folder"},
		providers.CapObserve: {Level: providers.Limited, Version: "0.172.0", VerifiedOn: "2026-11-28", Reason: "rollout task_started/task_complete; an approval prompt is not in the rollout, so a working session's screen is read for it (DC-58, 0.177.4 2026-12-15)"},
		providers.CapSubmit: {Level: providers.Verified, Version: "0.172.0", VerifiedOn: "2026-11-28",
			Reason: "thread/queue/add consumed by the owning TUI, client id seen in the rollout; a busy turn and an open approval prompt keep the item queued until the turn ends (" + evidence + "); an unknown outcome is never resent"},
		providers.CapReceiptLookup: {Level: providers.Verified, Version: "0.172.0", VerifiedOn: "2026-11-28", Reason: "thread/queue/list while pending, rollout client_id after the turn"},
		providers.CapMainPlan: {Level: providers.Verified, Version: "0.172.0", VerifiedOn: "2026-11-28",
			Reason: "codex exec, read-only sandbox, tools and features off, --output-schema; plan returned, 0 tool uses (also for a hostile request)"},
		providers.CapInterrupt: {Level: providers.Unsupported, Version: "0.172.0", VerifiedOn: "2026-11-28",
			Reason: "the TUI's turn runs in the shared Codex daemon, which wmux does not drive; interrupt it in the CLI (Esc)"},
		providers.CapResume: {Level: providers.Limited, Version: "0.172.0", VerifiedOn: "2026-11-28",
			Reason: "`codex resume <thread>` in a new pane; the conversation is confirmed again by a pairing code"},
		providers.CapRestart: {Level: providers.Limited, Version: "0.172.0", VerifiedOn: "2026-11-28",
			Reason: "at idle, with confirmation: SIGTERM to the verified CLI, then resume"},
	}
}

func (a *Adapter) server(ctx context.Context) (*AppServer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.app != nil && a.app.Alive() {
		return a.app, nil
	}
	app, err := StartAppServer(ctx, a.Binary, a.Dir)
	if err != nil {
		return nil, err
	}
	a.app = app
	return app, nil
}

// Close stops the owned app-server.
func (a *Adapter) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.app != nil {
		a.app.Close()
		a.app = nil
	}
}

type queuedSubmission struct {
	ID                  string `json:"id"`
	ClientUserMessageID string `json:"clientUserMessageId"`
}

// formatSubmission attaches a concise wmux context header when sharing is on or a reply is relayed, while keeping
// direct instructions clean when metadata is absent or sharing is off.
func formatSubmission(r providers.SubmitRequest) string {
	m := r.Meta
	if m.Origin == "autonomous" || (!m.SharingEnabled && m.Origin != "user_relay" && m.Origin != "user_rule") {
		return r.Payload
	}
	tower := "wmux 관제탑"
	if m.TowerName != "" {
		tower = fmt.Sprintf("wmux 관제탑 %q", m.TowerName)
	}
	parts := []string{tower}
	if m.TargetAlias != "" {
		parts = append(parts, "내 별칭: "+m.TargetAlias)
	}
	if m.Origin == "user_relay" && m.SourceAlias != "" {
		parts = append(parts, m.SourceAlias+"의 답변 중계")
	} else if m.Origin == "user_rule" && m.SourceAlias != "" {
		parts = append(parts, m.SourceAlias+" 기준 예약 지시")
	}
	if m.SharingEnabled {
		parts = append(parts, "공유 ON · 셸에서 `wmux peers` / `wmux tell 별칭 \"내용\"`")
	}
	return "[" + strings.Join(parts, " · ") + "]\n\n" + r.Payload
}

// Submit adds the payload to the thread's native queue under the attempt's client message ID.
func (a *Adapter) Submit(ctx context.Context, r providers.SubmitRequest) (providers.SubmitResult, error) {
	if r.Target.NativeID == "" {
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: "thread unknown: run `wmux join` inside the Codex CLI"}, nil
	}
	app, err := a.server(ctx)
	if err != nil {
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: "codex app-server did not start: " + err.Error()}, nil
	}
	client := ClientMessageID(r.AttemptID)
	var reply struct {
		QueuedSubmission queuedSubmission `json:"queuedSubmission"`
	}
	err = app.Call(ctx, "thread/queue/add", map[string]any{"threadId": r.Target.NativeID, "clientUserMessageId": client,
		"input": []map[string]any{{"type": "text", "text": formatSubmission(r), "text_elements": []any{}}}}, &reply)
	var refused *RPCError
	switch {
	case errors.As(err, &refused):
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: refused.Error()}, nil
	case err != nil:
		return providers.SubmitResult{}, err
	case reply.QueuedSubmission.ID == "" || reply.QueuedSubmission.ClientUserMessageID != client:
		return providers.SubmitResult{Outcome: providers.OutcomeUnknown, Reason: "queue answer does not name this attempt"}, nil
	}
	return providers.SubmitResult{Outcome: providers.Accepted, ReceiptID: "codex-queue:" + reply.QueuedSubmission.ID}, nil
}

func (a *Adapter) queue(ctx context.Context, thread string) ([]queuedSubmission, error) {
	app, err := a.server(ctx)
	if err != nil {
		return nil, err
	}
	var listed struct {
		Data []queuedSubmission `json:"data"`
	}
	if err := app.Call(ctx, "thread/queue/list", map[string]any{"threadId": thread}, &listed); err != nil {
		return nil, err
	}
	return listed.Data, nil
}

// State replays the thread's rollout (incrementally, from where the last call stopped) into its current state.
func (a *Adapter) State(thread string) (State, error) {
	path, err := FindRollout(a.Home, thread)
	if err != nil {
		return State{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.states == nil {
		a.states = map[string]*tracked{}
	}
	t := a.states[path]
	if t == nil {
		t = &tracked{}
		a.states[path] = t
	}
	events, end, err := ReadFrom(path, t.offset)
	if errors.Is(err, lines.ErrRewound) {
		// The record was replaced: what was replayed from it says nothing now. Replay the new file from the start.
		*t = tracked{}
		events, end, err = ReadFrom(path, 0)
	}
	if err != nil {
		return State{}, err
	}
	for _, e := range events {
		t.state.Apply(e)
	}
	t.offset = end
	return t.state, nil
}

// EventsFrom reads the thread's rollout events after a stored cursor. An empty cursor starts at the current end, so
// history from before the join is not replayed as new work. A record shorter than the cursor is lines.ErrRewound,
// returned with a cursor at the new end (nothing in it is replayed).
func (a *Adapter) EventsFrom(thread, cursor string) ([]Event, string, error) {
	path, err := FindRollout(a.Home, thread)
	if err != nil {
		return nil, cursor, err
	}
	offset := int64(-1)
	if stored, at, ok := ParseCursor(cursor); ok && stored == path {
		offset = at
	}
	if offset < 0 {
		end, err := lines.End(path)
		if err != nil {
			return nil, cursor, err
		}
		return nil, Cursor(path, end), nil
	}
	events, end, err := ReadFrom(path, offset)
	if errors.Is(err, lines.ErrRewound) {
		at, endErr := lines.End(path)
		if endErr != nil {
			return nil, cursor, endErr
		}
		return nil, Cursor(path, at), err
	}
	if err != nil {
		return nil, cursor, err
	}
	return events, Cursor(path, end), nil
}

// Ready implements providers.ReadyChecker: a known thread whose last turn completed, with no prompt waiting and
// nothing left in its native queue (one instruction at a time).
func (a *Adapter) Ready(ctx context.Context, t providers.Target) (bool, string, error) {
	return a.ready(ctx, t, false)
}

// ReadyWhileBusy implements providers.BusyReadyChecker: thread/queue/add during a turn stays in the native queue and
// runs as the next turn when the current one ends (Phase 2 live queue evidence; 2026-12-14 TUI check). A prompt
// waiting for approval or input still blocks.
func (a *Adapter) ReadyWhileBusy(ctx context.Context, t providers.Target) (bool, string, error) {
	return a.ready(ctx, t, true)
}

func (a *Adapter) ready(ctx context.Context, t providers.Target, allowBusy bool) (bool, string, error) {
	if t.NativeID == "" {
		return false, "thread unknown: run `wmux join` inside the Codex CLI", nil
	}
	if login, detail := a.Login(ctx); login != providers.LoggedIn {
		return false, detail, nil
	}
	state, err := a.State(t.NativeID)
	switch {
	case err != nil:
		return false, "rollout not readable: " + err.Error(), nil
	case !state.Seen:
		return false, "no completed turn observed yet", nil
	case state.Waiting:
		return false, "waiting for approval or input in the CLI", nil
	case state.Working && !allowBusy:
		return false, "turn in progress", nil
	}
	pending, err := a.queue(ctx, t.NativeID)
	if err != nil {
		return false, "native queue not readable: " + err.Error(), nil
	}
	if len(pending) > 0 {
		return false, fmt.Sprintf("%d item(s) already in the native queue", len(pending)), nil
	}
	if a.Screen != nil {
		// DC-47: the TUI may have moved to another conversation (/new, /resume), which nothing but the screen shows;
		// the shared daemon would run this thread's queue unseen. Send only while the pane shows this conversation.
		screen, err := a.Screen(ctx, t)
		if err != nil {
			return false, "pane screen not readable: " + err.Error(), nil
		}
		// While this thread's turn runs, a long answer scrolls its marks away, but the TUI cannot leave the
		// conversation either: /new and /resume are refused while a task is in progress (checked on 0.177.4).
		midTurn := allowBusy && state.Working && statusLineSays(screen, "esc to interrupt")
		if !midTurn && !Shows(screen, state.Marks()) {
			return false, NotShownReason, nil
		}
	}
	return true, "", nil
}

// statusLineSays reports text in the last few non-empty lines of the pane (the TUI's status line), not in scrolled
// output that may quote it.
// ApprovalShown reports an approval prompt at the bottom of the Codex TUI. Codex 0.177.4 (measured 2026-12-15) writes
// nothing to the rollout while it waits: the escalated command call stays without its output. The prompt reads
// "Would you like to run the following command?" (or "... make the following edits?") above numbered choices and
// "Press enter to confirm or esc to cancel". Both lines must be in the last 16 non-empty lines.
func ApprovalShown(screen string) bool {
	lines := strings.Split(screen, "\n")
	question, footer := false, false
	for i, seen := len(lines)-1, 0; i >= 0 && seen < 16; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		seen++
		switch {
		case strings.HasPrefix(line, "Would you like to "):
			question = true
		case strings.HasPrefix(line, "Press enter to confirm or esc to cancel"):
			footer = true
		}
	}
	return question && footer
}

func statusLineSays(screen, text string) bool {
	lines := strings.Split(screen, "\n")
	seen := 0
	for i := len(lines) - 1; i >= 0 && seen < 4; i-- {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		seen++
		if strings.Contains(lines[i], text) {
			return true
		}
	}
	return false
}

// NotShownReason is why a delivery waits when the pane does not show the joined conversation (DC-47).
const NotShownReason = "Codex 화면에 이 대화가 보이지 않습니다. /new·/resume로 대화를 바꿨다면 wmux session exclude 뒤 다시 초대하세요"

// LookupReceipt implements providers.ReceiptLookup: the attempt's client message ID in the pending queue, or as the
// client_id of a user message in the rollout.
func (a *Adapter) LookupReceipt(ctx context.Context, r providers.SubmitRequest) (string, bool, error) {
	if r.Target.NativeID == "" {
		return "", false, nil
	}
	client := ClientMessageID(r.AttemptID)
	pending, err := a.queue(ctx, r.Target.NativeID)
	if err != nil {
		return "", false, err
	}
	for _, item := range pending {
		if item.ClientUserMessageID == client {
			return "codex-queue:" + item.ID, true, nil
		}
	}
	path, err := FindRollout(a.Home, r.Target.NativeID)
	if err != nil {
		return "", false, err
	}
	events, _, err := ReadFrom(path, 0)
	if err != nil {
		return "", false, err
	}
	for _, e := range events {
		if e.Kind == UserInput && e.ClientID == client {
			return "codex-rollout:" + e.TurnID, true, nil
		}
	}
	return "", false, nil
}

func errorsAs(err error, target any) bool { return errors.As(err, target) }
