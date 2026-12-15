package controller

import (
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/fake"
)

// approvedHandoff confirms "A implements, B reviews" and returns the instruction sent to A.
func (f *dispatchFixture) approvedHandoff() (cid string, b SessionRef, id string) {
	f.t.Helper()
	cid = f.auth
	b = f.invite(cid, "B")
	f.svc.SetSharing(f.ctx, cid, true)
	plan := Plan{Actions: []PlanAction{send("A", "구현 끝나면 B에게 리뷰를 넘겨", "now", "")}}
	plan.Actions[0].Handoffs = []HandoffStep{{"B", "리뷰"}}
	p := f.propose(cid, plan)
	if p.Proposal == nil {
		f.t.Fatal(p.Problems)
	}
	ids, err := f.svc.ConfirmProposal(f.ctx, cid, p.Proposal.ID)
	if err != nil || len(ids) != 1 {
		f.t.Fatal(ids, err)
	}
	return cid, b, ids[0]
}

func (f *dispatchFixture) working(ref SessionRef) {
	f.t.Helper()
	f.events++
	f.observe(f.auth, ref, "work-"+string(rune('a'+f.events)), ActivityWorking, "", false)
	f.provider.SetReady(ref.SessionID, false, "session is busy")
}

func TestApprovedHandoffGoesToAWorkingAgentThatCanHoldIt(t *testing.T) {
	f := newDispatchFixture(t)
	_, _, id := f.approvedHandoff()
	f.working(f.ref)

	// A CLI that cannot hold a message mid-turn waits for idle as before.
	report := f.run()
	if len(f.provider.Calls()) != 0 || !strings.Contains(report.Waiting[id], "cannot hold") {
		t.Fatalf("delivered without mid-turn support: %+v %+v", f.provider.Calls(), report)
	}

	f.provider.HoldMidTurn = true
	f.run()
	calls := f.provider.Calls()
	if len(calls) != 1 || !calls[0].WhileBusy || f.state(id) != "accepted" {
		t.Fatalf("approved handoff not delivered mid-turn: %+v state=%s", calls, f.state(id))
	}
	// One at a time: nothing more goes before a newer observation.
	f.direct("다음 지시")
	f.run()
	if len(f.provider.Calls()) != 1 {
		t.Fatal("a second delivery went on the same observation")
	}
}

func TestOnlyApprovedHandoffsGoMidTurnAndNeverIntoAPrompt(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.HoldMidTurn = true
	direct := f.direct("그냥 지시")
	f.working(f.ref)
	f.run()
	if len(f.provider.Calls()) != 0 || f.state(direct) != "registered" {
		t.Fatal("an ordinary instruction went mid-turn")
	}
	f.svc.Cancel(f.ctx, f.auth, direct, 1)

	_, _, id := f.approvedHandoff()
	f.events++
	f.observe(f.auth, f.ref, "perm", ActivityWaitingPermission, "", false)
	f.run()
	if len(f.provider.Calls()) != 0 {
		t.Fatal("delivered while a permission prompt waits")
	}
	f.working(f.ref)
	f.provider.SetPrompt(f.ref.SessionID, "waiting for a question")
	f.run()
	if len(f.provider.Calls()) != 0 {
		t.Fatal("delivered while the CLI shows a question")
	}
	f.provider.SetPrompt(f.ref.SessionID, "")
	f.svc.SetAutomationPaused(f.ctx, f.auth, true, "test")
	f.working(f.ref)
	f.run()
	if calls := f.provider.Calls(); len(calls) != 0 {
		// The first step is the user's own confirmed send, so a pause lets it go only at idle.
		t.Fatalf("mid-turn delivery while paused: %+v", calls)
	}
	f.svc.SetAutomationPaused(f.ctx, f.auth, false, "")
	f.working(f.ref)
	f.run()
	if f.state(id) != "accepted" {
		t.Fatal(f.state(id))
	}
}

func TestLimitedPathCarriesApprovedStepsButNotAnAgentsOwnHandoff(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.SubmitLevel = providers.Limited
	cid, b, id := f.approvedHandoff()
	f.idle()
	f.run()
	if f.state(id) != "accepted" {
		t.Fatal(f.state(id))
	}
	// An agent's own `wmux handoff B` without --for is not approved: a limited path does not carry it.
	own, err := f.svc.Handoff(f.ctx, cid, f.ref, "B", "내 마음대로 넘김")
	if err != nil {
		t.Fatal(err)
	}
	f.observe(cid, b, "b-idle", ActivityIdle, "", false)
	report := f.run()
	if f.state(own.InstructionID) != "registered" || !strings.Contains(report.Waiting[own.InstructionID], "limited") {
		t.Fatalf("unapproved handoff delivered on a limited path: %s %+v", f.state(own.InstructionID), report)
	}
	f.svc.Cancel(f.ctx, cid, own.InstructionID, 1)

	// The approved next step goes: the user confirmed the whole route.
	next, err := f.svc.Advance(f.ctx, cid, f.ref, id, "구현 결과", false)
	if err != nil {
		t.Fatal(err)
	}
	f.observe(cid, b, "b-idle-2", ActivityIdle, "", false)
	f.run()
	if got := f.instruction(cid, next.InstructionID); got.State != "accepted" || !got.Handoff.Approved {
		t.Fatalf("approved step not delivered on a limited path: %+v", got)
	}
}

func TestLateReceiptSettlesAHeldHandoff(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.HoldMidTurn = true
	_, _, id := f.approvedHandoff()
	f.working(f.ref)
	f.provider.Script("unknown")
	f.run()
	if f.state(id) != "delivery_unknown" {
		t.Fatal(f.state(id))
	}
	unknown, err := f.svc.UnknownAttempts(f.ctx, f.ref)
	if err != nil || len(unknown) != 1 || unknown[0].InstructionID != id {
		t.Fatal(unknown, err)
	}
	if err := f.svc.SettleLateReceipt(f.ctx, f.auth, unknown[0], "receipt-1"); err != nil {
		t.Fatal(err)
	}
	if f.state(id) != "accepted" {
		t.Fatal(f.state(id))
	}
	accepted, _ := f.svc.AcceptedAttempts(f.ctx, f.ref)
	if len(accepted) != 1 || accepted[0].InstructionID != id {
		t.Fatal(accepted)
	}
	if err := f.svc.SettleLateReceipt(f.ctx, f.auth, unknown[0], "receipt-2"); err != nil || f.count("SELECT count(*) FROM events WHERE kind = 'dispatch.recovered'") != 1 {
		t.Fatal("settled twice", err)
	}
}

func TestLateReceiptNeverOverridesTheUsersDecision(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.HoldMidTurn = true
	_, _, id := f.approvedHandoff()
	f.working(f.ref)
	f.provider.Script(fake.Unknown)
	f.run()
	unknown, _ := f.svc.UnknownAttempts(f.ctx, f.ref)
	if err := f.svc.ResolveUnknown(f.ctx, f.auth, id, ResolvedNotReceived); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SettleLateReceipt(f.ctx, f.auth, unknown[0], "late"); err != nil || f.state(id) != "not_sent" {
		t.Fatalf("a late receipt overrode the user's decision: %s %v", f.state(id), err)
	}
}

// held runs an approved handoff that the CLI holds without a receipt yet.
func (f *dispatchFixture) held() (cid, id string) {
	f.t.Helper()
	f.provider.HoldMidTurn = true
	cid, _, id = f.approvedHandoff()
	f.working(f.ref)
	f.provider.ScriptHeld()
	f.run()
	if f.state(id) != "delivery_unknown" {
		f.t.Fatal(f.state(id))
	}
	return cid, id
}

func TestHeldHandoffExpiresOnlyWhenTheTargetLeftItsTurn(t *testing.T) {
	f := newDispatchFixture(t)
	cid, id := f.held()
	now := f.svc.now()
	later := now.Add(time.Hour)
	if n, err := f.svc.ExpireHeld(f.ctx, later); err != nil || n != 0 {
		t.Fatalf("expired while the target still works: %d %v", n, err)
	}
	f.events++
	f.observe(cid, f.ref, "perm-held", ActivityWaitingPermission, "", false)
	if n, _ := f.svc.ExpireHeld(f.ctx, later); n != 0 {
		t.Fatal("expired while the turn waits on a prompt")
	}
	f.idle()
	if n, _ := f.svc.ExpireHeld(f.ctx, f.svc.now()); n != 0 {
		t.Fatal("expired inside the grace period")
	}
	if snap, _ := f.svc.Snapshot(f.ctx); snap.Towers[0].Sessions[0].Attention != 0 {
		t.Fatal("a held handoff counted as needing attention")
	}
	if n, err := f.svc.ExpireHeld(f.ctx, later); err != nil || n != 1 || f.count("SELECT count(*) FROM events WHERE kind = 'dispatch.held_expired'") != 1 {
		t.Fatalf("not expired after the grace period: %d %v", n, err)
	}
	if snap, _ := f.svc.Snapshot(f.ctx); snap.Towers[0].Sessions[0].Attention != 1 {
		t.Fatal("an expired handoff does not ask for attention")
	}
	if f.state(id) != "delivery_unknown" {
		t.Fatal("expiry changed the outcome", f.state(id))
	}
}

func TestTheRecipientsHandoffSettlesItsHeldInstruction(t *testing.T) {
	f := newDispatchFixture(t)
	cid, id := f.held()
	next, err := f.svc.Advance(f.ctx, cid, f.ref, id, "구현 결과", false)
	if err != nil {
		t.Fatalf("the recipient's handoff was refused while held: %v", err)
	}
	if f.state(id) != "accepted" || next.InstructionID == "" {
		t.Fatal(f.state(id), next)
	}
	var receipt string
	f.db.DB().QueryRow("SELECT receipt_id FROM dispatch_attempts WHERE instruction_id = ?", id).Scan(&receipt)
	if receipt != "agent-ack:"+id {
		t.Fatal(receipt)
	}
}

// An idle target whose mid-turn check fails (an Antigravity input box it cannot read as empty) gets the ordinary
// delivery path, not the mid-turn one whose stricter screen check would refuse it as not_sent.
func TestIdleTargetTakesTheMidTurnPathOnlyWhenItsCheckPasses(t *testing.T) {
	f := newDispatchFixture(t)
	_, _, id := f.approvedHandoff()
	f.idle()
	report := f.run()
	calls := f.provider.Calls()
	if len(calls) != 1 || calls[0].WhileBusy || f.state(id) != "accepted" {
		t.Fatalf("idle target with a failing mid-turn check: %+v state=%s %+v", calls, f.state(id), report)
	}

	g := newDispatchFixture(t)
	g.provider.HoldMidTurn = true
	_, _, id = g.approvedHandoff()
	g.idle()
	g.run()
	if calls := g.provider.Calls(); len(calls) != 1 || !calls[0].WhileBusy || g.state(id) != "accepted" {
		t.Fatalf("idle target with a passing mid-turn check: %+v state=%s", calls, g.state(id))
	}
}
