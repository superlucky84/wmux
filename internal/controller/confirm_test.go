package controller

import (
	"errors"
	"testing"

	"github.com/superlucky84/wmux/internal/providers"
)

func (f *dispatchFixture) ruleAfterResponse(body string) string {
	f.t.Helper()
	task := f.start(f.auth, f.ref)
	id := f.register(f.auth, InstructionRequest{Origin: OriginUserRule, Target: f.ref, Condition: AfterResponse, SourceTaskRunID: task, Body: body})
	f.capture(f.auth, task, "r-"+body, "응답")
	return id
}

func (f *dispatchFixture) attention() int {
	f.t.Helper()
	towers, err := f.svc.Towers(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, tw := range towers {
		if tw.ID == f.auth {
			return tw.Attention
		}
	}
	return -1
}

// DC-48: a rule whose condition is met over a limited path asks the user once, and goes when the user confirms it.
func TestALimitedPathAsksOnceAndSendsWhatTheUserConfirms(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.SubmitLevel = providers.Limited
	rule := f.ruleAfterResponse("규칙")
	f.idle()
	report := f.run()
	if f.state(rule) != "registered" || report.Waiting[rule] != ConfirmReason || len(f.provider.Calls()) != 0 {
		t.Fatalf("held %s %+v", f.state(rule), report)
	}
	f.run()
	if n := f.count("SELECT count(*) FROM events WHERE kind = 'instruction.confirm_needed' AND subject_id = ?", rule); n != 1 {
		t.Fatalf("asked %d times", n)
	}
	if in := f.instruction(f.auth, rule); !in.ConfirmRequested || in.ConfirmedAt != "" || f.attention() != 1 {
		t.Fatalf("request %+v attention %d", in, f.attention())
	}
	revision := f.instruction(f.auth, rule).Revision
	if err := f.svc.ConfirmNow(f.ctx, f.auth, rule, revision+1); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	if err := f.svc.ConfirmNow(f.ctx, f.auth, rule, revision); err != nil {
		t.Fatal(err)
	}
	f.run()
	if calls := f.provider.Calls(); len(calls) != 1 || calls[0].Payload != PayloadWithSource("규칙", "응답", "A") || f.state(rule) != "accepted" || f.attention() != 0 {
		t.Fatalf("after the confirmation: %+v %s attention %d", calls, f.state(rule), f.attention())
	}
	if err := f.svc.ConfirmNow(f.ctx, f.auth, rule, revision); !errors.Is(err, ErrAlreadyHanded) {
		t.Fatalf("confirming a handed instruction: %v", err)
	}
}

func TestAnEditAfterTheConfirmationAsksAgain(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.SubmitLevel = providers.Limited
	rule := f.ruleAfterResponse("처음 글")
	f.idle()
	f.run()
	if err := f.svc.ConfirmNow(f.ctx, f.auth, rule, 1); err != nil {
		t.Fatal(err)
	}
	f.provider.SetReady(f.ref.SessionID, false, "busy") // the edit lands before the next pass can send it
	if _, err := f.svc.Edit(f.ctx, f.auth, rule, 1, "고친 글"); err != nil {
		t.Fatal(err)
	}
	f.provider.SetReady(f.ref.SessionID, true, "")
	report := f.run()
	if len(f.provider.Calls()) != 0 || report.Waiting[rule] != ConfirmReason {
		t.Fatalf("the edited text went on the old confirmation: %+v %+v", f.provider.Calls(), report)
	}
	if n := f.count("SELECT count(*) FROM events WHERE kind = 'instruction.confirm_needed' AND subject_id = ?", rule); n != 2 {
		t.Fatalf("asked %d times", n)
	}
}

// While paused, a confirmation given after the pause counts as what the user sends now; one given before it does not.
func TestAConfirmationAfterThePauseGoesAndOneBeforeWaits(t *testing.T) {
	f := newDispatchFixture(t)
	early := f.ruleAfterResponse("먼저 확인")
	if err := f.svc.SetAutomationPaused(f.ctx, f.auth, true, "user"); err != nil {
		t.Fatal(err)
	}
	f.idle()
	f.run()
	if len(f.provider.Calls()) != 0 {
		t.Fatal("a rule went while paused")
	}
	if err := f.svc.ConfirmNow(f.ctx, f.auth, early, 1); err != nil {
		t.Fatal(err)
	}
	f.run()
	if calls := f.provider.Calls(); len(calls) != 1 || f.state(early) != "accepted" {
		t.Fatalf("confirmed after the pause: %+v", calls)
	}

	g := newDispatchFixture(t)
	before := g.ruleAfterResponse("일시정지 전 확인")
	g.provider.SetReady(g.ref.SessionID, false, "busy")
	if err := g.svc.ConfirmNow(g.ctx, g.auth, before, 1); err != nil {
		t.Fatal(err)
	}
	if err := g.svc.SetAutomationPaused(g.ctx, g.auth, true, "user"); err != nil {
		t.Fatal(err)
	}
	g.provider.SetReady(g.ref.SessionID, true, "")
	g.idle()
	g.run()
	if len(g.provider.Calls()) != 0 {
		t.Fatal("a confirmation from before the pause went through it")
	}
}

func TestWhatCannotBeConfirmed(t *testing.T) {
	f := newDispatchFixture(t)
	task := f.start(f.auth, f.ref)
	waiting := f.register(f.auth, InstructionRequest{Origin: OriginUserRule, Target: f.ref, Condition: AfterResponse, SourceTaskRunID: task, Body: "아직"})
	if err := f.svc.ConfirmNow(f.ctx, f.auth, waiting, 1); !errors.Is(err, ErrTransition) {
		t.Fatalf("condition not met: %v", err)
	}
	other := f.tower("other")
	if err := f.svc.ConfirmNow(f.ctx, other, waiting, 1); !errors.Is(err, ErrOutOfScope) {
		t.Fatalf("another tower: %v", err)
	}
	if err := f.svc.ConfirmNow(f.ctx, f.auth, "ins_missing", 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

// DC-48: nothing the user sends is registered for a session nothing can be delivered to, and a main plan with such a
// step is refused whole; an agent's message is still registered (taken with wmux inbox).
func TestNothingTheUserSendsIsRegisteredForAnUndeliverableSession(t *testing.T) {
	f := newDispatchFixture(t)
	f.svc.Undeliverable = func(provider string) string {
		if provider == "fake" {
			return "no verified delivery"
		}
		return ""
	}
	if _, err := f.svc.Register(f.ctx, f.auth, InstructionRequest{Origin: OriginUserDirect, Target: f.ref, Condition: Immediate, Body: "x"}); !errors.Is(err, ErrUndeliverable) {
		t.Fatalf("direct: %v", err)
	}
	out := f.propose(f.auth, Plan{Reply: "보낼게요", Actions: []PlanAction{send("A", "해 줘", "now", "")}})
	if out.Proposal != nil || len(out.Problems) != 1 {
		t.Fatalf("plan to an undeliverable session: %+v", out)
	}
	f.svc.Undeliverable = nil
	if out := f.propose(f.auth, Plan{Reply: "보낼게요", Actions: []PlanAction{send("A", "해 줘", "now", "")}}); out.Proposal == nil {
		t.Fatalf("plan without the check: %+v", out)
	}
}

func TestRetireSessionAndDeleteController(t *testing.T) {
	f := newDispatchFixture(t)
	// Cannot retire an active session before excluding it.
	if err := f.svc.RetireSession(f.ctx, f.auth, f.ref.SessionID); !errors.Is(err, ErrAlreadyActive) {
		t.Fatalf("retire active session: %v", err)
	}
	if _, err := f.svc.Exclude(f.ctx, f.auth, f.ref, "user"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RetireSession(f.ctx, f.auth, f.ref.SessionID); err != nil {
		t.Fatalf("retire excluded session: %v", err)
	}
	// Retired session disappears from Towers/Snapshot, cannot be rejoined, and frees its alias "A".
	towers, err := f.svc.Towers(f.ctx)
	if err != nil || len(towers) != 1 || len(towers[0].Sessions) != 0 {
		t.Fatalf("retired session still listed: %+v %v", towers, err)
	}
	if _, err := f.svc.Rejoin(f.ctx, f.auth, f.ref.SessionID, Binding{PaneID: "%2"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rejoined retired session: %v", err)
	}
	reused, err := f.svc.Invite(f.ctx, f.auth, "A", "fake", Binding{PaneID: "%3"})
	if err != nil {
		t.Fatalf("alias A not freed after retire: %v", err)
	}
	// DeleteController removes the tower, ends active memberships, hides instructions, and leaves other towers intact.
	other := f.tower("other")
	f.register(f.auth, InstructionRequest{Origin: OriginUserDirect, Target: reused, Condition: Immediate, Body: "pending"})
	excluded, err := f.svc.DeleteController(f.ctx, f.auth)
	if err != nil || excluded != 1 {
		t.Fatalf("delete controller: excluded=%d err=%v", excluded, err)
	}
	snap, err := f.svc.Snapshot(f.ctx)
	if err != nil || len(snap.Towers) != 1 || snap.Towers[0].ID != other || len(snap.Instructions) != 0 {
		t.Fatalf("snapshot after delete: %+v %v", snap, err)
	}
	if members, err := f.svc.ActiveMembers(f.ctx); err != nil || len(members) != 0 {
		t.Fatalf("active members after delete: %+v %v", members, err)
	}
}
