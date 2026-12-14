package controller

import (
	"errors"
	"strings"
	"testing"
)

func handoffPlan() Plan {
	a := send("A", "구현", "now", "")
	a.Handoffs = []HandoffStep{{"B", "리뷰"}, {"C", "문서화"}}
	return Plan{Actions: []PlanAction{a}}
}

func TestExplicitHandoffChain(t *testing.T) {
	f := newDispatchFixture(t)
	ctx, cid, a := f.ctx, f.auth, f.ref
	b, c := f.invite(cid, "B"), f.invite(cid, "C")
	if p := f.propose(cid, handoffPlan()); p.Proposal != nil || len(p.Problems) == 0 {
		t.Fatal("sharing off")
	}
	f.svc.SetSharing(ctx, cid, true)
	p := f.propose(cid, handoffPlan())
	if p.Proposal == nil {
		t.Fatal(p.Problems)
	}
	ids, err := f.svc.ConfirmProposal(ctx, cid, p.Proposal.ID)
	if err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	id := ids[0]
	if _, err = f.svc.Advance(ctx, cid, a, id, "결과", false); err == nil {
		t.Fatal("before receipt")
	}
	f.idle()
	f.run()
	if calls := f.provider.Calls(); len(calls) != 1 || !strings.Contains(calls[0].Payload, "wmux handoff --for "+id) {
		t.Fatal(calls)
	}
	task := f.start(cid, a)
	f.complete(cid, a, task, f.capture(cid, task, "r1", "응답"))
	if f.count("SELECT count(*) FROM instructions") != 1 || !f.instruction(cid, id).AwaitingHandoff() {
		t.Fatal("completion advanced the chain")
	}
	if err = f.svc.Remind(ctx, cid, id); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.Advance(ctx, cid, b, id, "결과", false); !errors.Is(err, ErrOutOfScope) {
		t.Fatal(err)
	}
	if _, err = f.svc.Advance(ctx, cid, a, id, "결과", true); err == nil {
		t.Fatal("early report")
	}
	f.svc.SetAutomationPaused(ctx, cid, true, "test")
	if _, err = f.svc.Advance(ctx, cid, a, id, "결과", false); !errors.Is(err, ErrPolicy) {
		t.Fatal(err)
	}
	f.svc.SetAutomationPaused(ctx, cid, false, "")
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := f.svc.Advance(ctx, cid, a, id, "구현 결과", false); results <- err }()
	}
	one, two := <-results, <-results
	if (one == nil) == (two == nil) {
		t.Fatal(one, two)
	}
	if err = f.svc.Remind(ctx, cid, id); err == nil {
		t.Fatal("stale reminder")
	}
	bid := f.instruction(cid, id).Handoff.Next
	inbox, err := f.svc.Inbox(ctx, cid, b)
	if err != nil || len(inbox) != 1 || inbox[0].InstructionID != bid || !strings.Contains(inbox[0].Body, "구현 결과") || !strings.Contains(inbox[0].Body, "wmux handoff --for "+bid) {
		t.Fatal(inbox, err)
	}
	next, err := f.svc.Advance(ctx, cid, b, bid, "리뷰 결과", false)
	if err != nil {
		t.Fatal(err)
	}
	inbox, err = f.svc.Inbox(ctx, cid, c)
	if err != nil || len(inbox) != 1 || !strings.Contains(inbox[0].Body, "wmux report --for "+next.InstructionID) || !strings.Contains(inbox[0].Body, "리뷰 결과") {
		t.Fatal(inbox, err)
	}
	if _, err = f.svc.Advance(ctx, cid, c, next.InstructionID, "문서 완료", true); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.Advance(ctx, cid, c, next.InstructionID, "다른 결과", true); err == nil {
		t.Fatal("repeated report")
	}
	if got := f.instruction(cid, next.InstructionID).Handoff.Report; got != "문서 완료" {
		t.Fatal(got)
	}
}

func TestHandoffRecipientChangeAndLimits(t *testing.T) {
	f := newDispatchFixture(t)
	ctx, cid := f.ctx, f.auth
	b := f.invite(cid, "B")
	f.invite(cid, "C")
	f.svc.SetSharing(ctx, cid, true)
	p := f.propose(cid, handoffPlan()).Proposal
	ids, err := f.svc.ConfirmProposal(ctx, cid, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.idle()
	f.run()
	f.svc.SetAutonomyLimit(ctx, cid, 1)
	if _, err := f.svc.Handoff(ctx, cid, f.ref, "B", "별도 작업"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Tell(ctx, cid, b, "A", "질문"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Advance(ctx, cid, f.ref, ids[0], "결과", false); !errors.Is(err, ErrPolicy) {
		t.Fatal(err)
	}
	f.svc.ResetConversations(ctx, cid)
	pending := f.propose(cid, handoffPlan()).Proposal
	if _, err := f.svc.Exclude(ctx, cid, b, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Rejoin(ctx, cid, b.SessionID, Binding{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ConfirmProposal(ctx, cid, pending.ID); !errors.Is(err, ErrProposalChanged) {
		t.Fatal(err)
	}
	if _, err := f.svc.Advance(ctx, cid, f.ref, ids[0], "결과", false); !errors.Is(err, ErrProposalChanged) {
		t.Fatal(err)
	}
	if !f.instruction(cid, ids[0]).AwaitingHandoff() {
		t.Fatal("failed handoff consumed the step")
	}
}
