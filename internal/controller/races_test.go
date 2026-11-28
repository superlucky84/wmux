package controller

import (
	"context"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/fake"
)

// hooked runs a user action at an exact point of a pass: after the queue was read (inside the readiness check, which
// comes before the claim) or while the provider holds the input (inside Submit).
type hooked struct {
	*fake.Provider
	beforeClaim, duringSubmit func()
}

func (h *hooked) Ready(ctx context.Context, t providers.Target) (bool, string, error) {
	if f := h.beforeClaim; f != nil {
		h.beforeClaim = nil
		f()
	}
	return h.Provider.Ready(ctx, t)
}

func (h *hooked) Submit(ctx context.Context, r providers.SubmitRequest) (providers.SubmitResult, error) {
	result, err := h.Provider.Submit(ctx, r)
	if f := h.duringSubmit; f != nil {
		h.duringSubmit = nil
		f()
	}
	return result, err
}

func newHookedFixture(t *testing.T) (*dispatchFixture, *hooked) {
	f := newDispatchFixture(t)
	h := &hooked{Provider: f.provider}
	f.sender = f.svc.NewDispatcher(map[string]Adapter{"fake": h})
	f.sender.Timeout = 200 * time.Millisecond
	return f, h
}

// A user action committed after the pass picked an instruction and before it was claimed wins: the claim re-checks
// everything in its own transaction, so the stale pick sends nothing (IC-07, IC-08).
func TestAUserActionBetweenThePickAndTheClaimWins(t *testing.T) {
	cases := map[string]struct {
		action func(f *dispatchFixture, id string)
		// afterwards: what a later pass may send (0 or 1 calls) and the body it sends
		later int
		body  string
	}{
		"exclude": {func(f *dispatchFixture, id string) {
			if _, err := f.svc.Exclude(f.ctx, f.auth, f.ref, "user"); err != nil {
				f.t.Fatal(err)
			}
		}, 0, ""},
		"pause": {func(f *dispatchFixture, id string) {
			if err := f.svc.SetAutomationPaused(f.ctx, f.auth, true, "user"); err != nil {
				f.t.Fatal(err)
			}
		}, 0, ""},
		"edit": {func(f *dispatchFixture, id string) {
			if _, err := f.svc.Edit(f.ctx, f.auth, id, f.instruction(f.auth, id).Revision, "고친 지시"); err != nil {
				f.t.Fatal(err)
			}
		}, 1, "고친 지시"},
		"cancel": {func(f *dispatchFixture, id string) {
			if err := f.svc.Cancel(f.ctx, f.auth, id, f.instruction(f.auth, id).Revision); err != nil {
				f.t.Fatal(err)
			}
		}, 0, ""},
		// The user's own input goes first; the instruction waits for the idle after it, then goes once as it was.
		"typing in the CLI": {func(f *dispatchFixture, id string) {
			f.observe(f.auth, f.ref, "typed", ActivityWorking, "", true)
		}, 1, "원래 지시"},
		"rejoin": {func(f *dispatchFixture, id string) {
			if _, err := f.svc.Exclude(f.ctx, f.auth, f.ref, "user"); err != nil {
				f.t.Fatal(err)
			}
			if _, err := f.svc.Rejoin(f.ctx, f.auth, f.ref.SessionID, Binding{TmuxServer: "srv", PaneID: "%1", PanePID: 100,
				PaneStarted: "start-1", NativeConversationID: "native-1"}); err != nil {
				f.t.Fatal(err)
			}
		}, 0, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f, h := newHookedFixture(t)
			id := f.direct("원래 지시")
			f.idle()
			h.beforeClaim = func() { c.action(f, id) }
			report := f.run()
			if len(f.provider.Calls()) != 0 || len(report.Attempts) != 0 || report.Waiting[id] == "" {
				t.Fatalf("sent through the user's action: calls %d report %+v", len(f.provider.Calls()), report)
			}
			if f.count("SELECT count(*) FROM dispatch_attempts") != 0 {
				t.Fatal("an attempt row was left")
			}
			// A later pass after a fresh idle of whatever membership is active now (a rejoin is a new epoch and is not
			// handed the old epoch's instruction).
			if members, _ := f.svc.ActiveMembers(f.ctx); len(members) == 1 {
				f.events++
				f.observe(f.auth, members[0].Ref, "idle-later", ActivityIdle, "", false)
			}
			f.run()
			if calls := f.provider.Calls(); len(calls) != c.later || (c.later == 1 && calls[0].Payload != c.body) {
				t.Fatalf("later pass: %+v", calls)
			}
		})
	}
}

// Excluding the session while the provider holds the input does not lose the outcome: the attempt and the
// instruction record what happened, and nothing is sent again.
func TestExcludingDuringSubmitKeepsTheOutcome(t *testing.T) {
	f, h := newHookedFixture(t)
	id := f.direct("전송 중 제외")
	f.idle()
	h.duringSubmit = func() {
		if _, err := f.svc.Exclude(f.ctx, f.auth, f.ref, "user"); err != nil {
			f.t.Fatal(err)
		}
	}
	report := f.run()
	if len(report.Attempts) != 1 || report.Attempts[0].State != "accepted" || f.state(id) != "accepted" {
		t.Fatalf("report %+v state %s", report, f.state(id))
	}
	if _, err := f.svc.Rejoin(f.ctx, f.auth, f.ref.SessionID, Binding{TmuxServer: "srv", PaneID: "%1", PanePID: 100,
		PaneStarted: "start-1", NativeConversationID: "native-1"}); err != nil {
		t.Fatal(err)
	}
	f.run()
	if len(f.provider.Calls()) != 1 {
		t.Fatalf("sent again after the rejoin: %d", len(f.provider.Calls()))
	}
}
