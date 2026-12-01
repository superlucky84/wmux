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

// Submit implements providers.Submitter.
func (a *Adapter) Submit(ctx context.Context, r providers.SubmitRequest) (providers.SubmitResult, error) {
	if a == nil || a.Deliver == nil {
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: "Antigravity pane delivery is not connected"}, nil
	}
	receipt, err := a.Deliver(ctx, r.Target, r.Payload)
	if err != nil {
		if errors.Is(err, ErrDeliverUncertain) {
			return providers.SubmitResult{Outcome: providers.OutcomeUnknown, Reason: err.Error()}, nil
		}
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: err.Error()}, nil
	}
	return providers.SubmitResult{Outcome: providers.Accepted, ReceiptID: receipt}, nil
}

// ScreenBusyReason inspects the bottom visible portion of an Antigravity tmux pane and returns a non-empty
// reason when a permission prompt, question modal, or active response generation is visible on screen.
func ScreenBusyReason(screen string) string {
	lines := strings.Split(screen, "\n")
	if len(lines) > 16 {
		lines = lines[len(lines)-16:]
	}
	tail := strings.ToLower(strings.Join(lines, "\n"))
	for _, pat := range []string{
		"allow once",
		"allow for this",
		"always allow",
		"bypasssandbox",
		"do you want to allow",
		"approve this command",
		"permission required",
		"trust this folder",
		"trust workspace",
	} {
		if strings.Contains(tail, pat) {
			return "Antigravity가 권한·신뢰 확인을 기다리는 중입니다"
		}
	}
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
