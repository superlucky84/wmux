package antigravity

import (
	"context"

	"github.com/superlucky84/wmux/internal/providers"
)

// Adapter reports what wmux can do with an Antigravity session. With 1.5.19 a join binds the pane (its `!` commands
// run below the CLI) but carries no conversation ID, and no local path into a running TUI is verified, so delivery
// stays unknown and the dispatcher never sends (DESIGN 5.9).
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

// Capabilities implements providers.Described.
func (a *Adapter) Capabilities() map[providers.Capability]providers.Support {
	return map[providers.Capability]providers.Support{
		providers.CapBind: {Level: providers.Limited, Version: "1.5.19", VerifiedOn: "2026-11-28",
			Reason: "`!` commands run below the CLI with TMUX_PANE but no conversation ID: pane only"},
		providers.CapObserve: {Level: providers.Unknown, Reason: "no verified record of the running TUI's conversation"},
		providers.CapSubmit:  {Level: providers.Unknown, Reason: "Antigravity 대화에서 에이전트에게 wmux receive를 실행해 달라고 하면 그 대화로 지시를 보낼 수 있습니다"},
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
	return false, "delivery to Antigravity is not verified", nil
}

// Submit implements providers.Submitter. It is never reached through the dispatcher (capability unknown).
func (a *Adapter) Submit(ctx context.Context, r providers.SubmitRequest) (providers.SubmitResult, error) {
	return providers.SubmitResult{Outcome: providers.NotSent, Reason: "delivery to Antigravity is not verified"}, nil
}

// Login implements providers.LoginChecker. Antigravity has no login status command (Phase 0 audit), so the state
// is unknown; wmux does not guess it from a model list.
func (a *Adapter) Login(ctx context.Context) (providers.LoginState, string) {
	return providers.LoginUnknown, "Antigravity has no login status command; check it in the CLI"
}
