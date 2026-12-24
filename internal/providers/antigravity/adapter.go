package antigravity

import (
	"context"
	"errors"
	"strings"

	"github.com/superlucky84/wmux/internal/providers"
)

// ErrDeliverUncertain reports a failure after paste-buffer already wrote into the pane (e.g. Enter failed),
// so the dispatcher records delivery_unknown and never blindly resends.
var ErrDeliverUncertain = errors.New("antigravity pane write succeeded but submit confirmation failed")

// Adapter reports what wmux can do with an Antigravity session. When the conversation is actively waiting in
// `wmux receive`, delivery uses that pull channel; otherwise, when idle and verified, direct user instructions
// can be delivered into the bound Antigravity tmux pane via guarded bracketed paste + Enter.
type Adapter struct {
	AppDataDir string
	// ReadyCheck verifies the bound Antigravity pane is still running the exact recorded `agy` process
	// and is idle/safe for guarded tmux delivery. Wired by the daemon.
	ReadyCheck func(ctx context.Context, t providers.Target) (bool, string, error)
	// Deliver sends payload directly into the verified Antigravity tmux pane (bracketed paste + Enter).
	// Wired by the daemon.
	Deliver func(ctx context.Context, t providers.Target, payload string) (string, error)
	// ReadyBusyCheck and DeliverWhileBusy are ReadyCheck and Deliver for a user-approved handoff while the agent is
	// mid-turn: the TUI queues a message submitted during a turn ("alt+m to send immediately") and runs it as the next
	// turn (2026-12-14 live check on 1.5.30). A question or a permission/trust prompt still blocks. Wired by the daemon.
	ReadyBusyCheck   func(ctx context.Context, t providers.Target) (bool, string, error)
	DeliverWhileBusy func(ctx context.Context, t providers.Target, payload string) (string, error)
	// Command runs `agy` for Usage (tests); nil runs the one on PATH.
	Command CommandFunc
	// UsageFile has the limits reported by `wmux antigravity-statusline`.
	UsageFile string
}

// New returns the adapter.
func New() *Adapter { return &Adapter{AppDataDir: AppDataDir()} }

func (a *Adapter) dataDir() string {
	if a != nil && a.AppDataDir != "" {
		return a.AppDataDir
	}
	return AppDataDir()
}

// TranscriptPath returns the transcript.jsonl path of cid when it exists.
func (a *Adapter) TranscriptPath(cid string) (string, error) {
	return TranscriptPath(a.dataDir(), cid)
}

// Records reads complete transcript records starting at offset.
func (a *Adapter) Records(cid string, offset int64) ([]Record, int64, error) {
	path, err := a.TranscriptPath(cid)
	if err != nil {
		return nil, offset, err
	}
	return ReadFrom(path, offset)
}

// End returns the current byte offset after the last complete line in cid's transcript.
func (a *Adapter) End(cid string) (int64, error) {
	path, err := a.TranscriptPath(cid)
	if err != nil {
		return 0, err
	}
	return End(path)
}

// CurrentState replays cid's transcript to determine its current activity and end offset.
func (a *Adapter) CurrentState(cid string) (State, int64, error) {
	path, err := a.TranscriptPath(cid)
	if err != nil {
		return State{}, 0, err
	}
	return CurrentState(path)
}

// MatchScreen uniquely matches a pane's visible text against recently modified transcripts under AppDataDir.
func (a *Adapter) MatchScreen(screen string, exclude map[string]bool) (string, bool) {
	return MatchScreenConversation(a.dataDir(), screen, exclude)
}

// Capabilities implements providers.Described.
func (a *Adapter) Capabilities() map[providers.Capability]providers.Support {
	return map[providers.Capability]providers.Support{
		providers.CapBind: {Level: providers.Limited, Version: "1.5.20", VerifiedOn: "2026-12-01",
			Reason: "`!` commands run below the CLI with TMUX_PANE; `wmux receive` binds ANTIGRAVITY_CONVERSATION_ID"},
		providers.CapObserve: {Level: providers.Limited, Version: "1.5.20", VerifiedOn: "2026-12-01",
			Reason: "observes transcript.jsonl (and optional in-memory ConversationService) once `wmux receive` binds the conversation ID"},
		providers.CapSubmit: {Level: providers.Limited, Version: "1.5.20", VerifiedOn: "2026-12-01",
			Reason: "delivers via wmux receive when actively waiting, or guarded tmux paste+Enter when Antigravity is idle"},
		providers.CapMainPlan: {Level: providers.Limited, Version: "1.5.19", VerifiedOn: "2026-11-28",
			Reason: "--print --json-schema with strict tool permission: plan returned, 0 tool uses, but the tool list stays loaded (no way to turn tools off)"},
		providers.CapInterrupt: {Level: providers.Unsupported, Reason: "no verified local control of a running TUI; interrupt it in the CLI"},
		providers.CapResume: {Level: providers.Unsupported,
			Reason: "the conversation ID is not given to wmux, so `agy --conversation` cannot be targeted; resume it in the CLI"},
		providers.CapRestart: {Level: providers.Unsupported, Reason: "needs resume"},
	}
}

// Ready implements providers.ReadyChecker.
func (a *Adapter) Ready(ctx context.Context, t providers.Target) (bool, string, error) {
	if a == nil || a.ReadyCheck == nil {
		return false, "Antigravity pane delivery is not connected", nil
	}
	return a.ReadyCheck(ctx, t)
}

// ReadyWhileBusy implements providers.BusyReadyChecker.
func (a *Adapter) ReadyWhileBusy(ctx context.Context, t providers.Target) (bool, string, error) {
	if a == nil || a.ReadyBusyCheck == nil {
		return false, "Antigravity pane delivery is not connected", nil
	}
	return a.ReadyBusyCheck(ctx, t)
}

// Submit implements providers.Submitter.
func (a *Adapter) Submit(ctx context.Context, r providers.SubmitRequest) (providers.SubmitResult, error) {
	deliver := a.deliverer(r.WhileBusy)
	if deliver == nil {
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: "Antigravity pane delivery is not connected"}, nil
	}
	receipt, err := deliver(ctx, r.Target, r.Payload)
	if err != nil {
		if errors.Is(err, ErrDeliverUncertain) {
			return providers.SubmitResult{Outcome: providers.OutcomeUnknown, Reason: err.Error()}, nil
		}
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: err.Error()}, nil
	}
	return providers.SubmitResult{Outcome: providers.Accepted, ReceiptID: receipt}, nil
}

func (a *Adapter) deliverer(whileBusy bool) func(context.Context, providers.Target, string) (string, error) {
	switch {
	case a == nil:
		return nil
	case whileBusy:
		return a.DeliverWhileBusy
	}
	return a.Deliver
}

// ScreenPromptReason reports a permission, trust or question prompt visible at the bottom of the pane: a message
// pasted there would answer the prompt, so nothing is delivered, not even mid-turn.
func ScreenPromptReason(screen string) string {
	if ApprovalShown(screen) {
		return "Antigravity가 권한·신뢰 확인을 기다리는 중입니다"
	}
	tail := screenTail(screen)
	for _, pat := range promptPatterns {
		if strings.Contains(tail, pat) {
			return "Antigravity가 권한·신뢰 확인을 기다리는 중입니다"
		}
	}
	return ""
}

// ScreenQueuedReason reports a message the TUI already holds for its next turn.
func ScreenQueuedReason(screen string) string {
	tail := screenTail(screen)
	if strings.Contains(tail, "send immediately") || strings.Contains(tail, "edit queued messages") {
		return "Antigravity에 이미 다음 턴을 기다리는 메시지가 있습니다"
	}
	return ""
}

// ScreenDraftReason reports text in the input box (the last line starting with ">" near the bottom), or an input box
// it cannot find. It errs toward waiting: only the agent-mode placeholders below count as an empty box.
func ScreenDraftReason(screen string) string {
	lines := strings.Split(strings.TrimRight(screen, "\n "), "\n")
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-8; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, ">") {
			if rest := strings.TrimSpace(strings.TrimPrefix(line, ">")); rest == "" || modePlaceholder(rest) {
				return ""
			}
			return "Antigravity 입력창에 작성 중인 글이 있습니다"
		}
	}
	return "Antigravity 입력창을 화면에서 찾지 못했습니다"
}

// modePlaceholder matches the hint an empty input box shows in a non-default agent mode (Antigravity 1.5.30 measured
// 2026-12-15: "Auto mode: edits & safe commands auto-approved (shift+tab to cycle)", "Plan mode: research & plan only
// (shift+tab to cycle)", "Accept-edits mode: file edits auto-approved (shift+tab to cycle)"; the default mode shows
// none). The hint is drawn in the dim hint color while typed text has none; plain capture cannot see color, so the
// wording decides.
func modePlaceholder(text string) bool {
	head, ok := strings.CutSuffix(text, "(shift+tab to cycle)")
	mode, _, found := strings.Cut(head, " mode: ")
	return ok && found && mode != "" && !strings.ContainsAny(mode, " >")
}

func screenTail(screen string) string {
	lines := strings.Split(screen, "\n")
	if len(lines) > 16 {
		lines = lines[len(lines)-16:]
	}
	return strings.ToLower(strings.Join(lines, "\n"))
}

// ApprovalShown reports an open permission prompt at the bottom of the Antigravity TUI (DC-62). Antigravity 1.6.1
// (measured 2026-12-22, default mode) asks before a command ("Requesting permission for:" … "Run this command?"
// "> 1. Yes, run command" … "4. No, cancel") and before a file change ("Allow creation of this file?"
// "> 1. Yes, allow creation" "2. No, deny creation"), each above an "esc to cancel" footer. A numbered Yes choice,
// a numbered No choice and that footer must all be in the last 16 non-empty lines; the folder trust prompt
// ("Yes, I trust this folder" / "No, exit") counts too.
func ApprovalShown(screen string) bool {
	lines := strings.Split(screen, "\n")
	yes, no, footer := false, false, false
	for i, seen := len(lines)-1, 0; i >= 0 && seen < 16; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		seen++
		choice := strings.TrimSpace(strings.TrimPrefix(line, ">"))
		switch {
		case choice == "Yes, I trust this folder":
			return true
		case numberedChoice(choice, "Yes"):
			yes = true
		case numberedChoice(choice, "No"):
			no = true
		case strings.HasPrefix(line, "esc to cancel"):
			footer = true
		}
	}
	return yes && no && footer
}

// numberedChoice matches "2. No, deny creation" for word "No".
func numberedChoice(line, word string) bool {
	num, rest, ok := strings.Cut(line, ". ")
	if !ok || num == "" || strings.Trim(num, "0123456789") != "" {
		return false
	}
	return rest == word || strings.HasPrefix(rest, word+",") || strings.HasPrefix(rest, word+" ")
}

var promptPatterns = []string{
	"requesting permission for:",
	"run this command?",
	"allow creation of this file?",
	"allow once",
	"allow for this",
	"always allow",
	"bypasssandbox",
	"do you want to allow",
	"approve this command",
	"permission required",
	"trust this folder",
	"trust workspace",
}

// ScreenBusyReason inspects the bottom visible portion of an Antigravity tmux pane and returns a non-empty
// reason when a permission prompt, question modal, or active response generation is visible on screen.
func ScreenBusyReason(screen string) string {
	if reason := ScreenPromptReason(screen); reason != "" {
		return reason
	}
	tail := screenTail(screen)
	for _, pat := range []string{
		"esc to interrupt",
		"esc to cancel",
		"ctrl+c to cancel",
		"thinking…",
		"thinking...",
		"generating…",
		"generating...",
		"working…",
		"running command",
	} {
		if strings.Contains(tail, pat) {
			return "Antigravity가 응답을 생성하거나 명령을 실행 중입니다"
		}
	}
	return ""
}

// Login implements providers.LoginChecker. Antigravity has no login status command (Phase 0 audit), so the state
// is unknown; wmux does not guess it from a model list.
func (a *Adapter) Login(ctx context.Context) (providers.LoginState, string) {
	return providers.LoginUnknown, "Antigravity has no login status command; check it in the CLI"
}
