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

func TestStructuredAgentErrorsCarryPendingIDsAndRecoveryHints(t *testing.T) {
	f := newDispatchFixture(t)
	ctx, cid, a := f.ctx, f.auth, f.ref
	b := f.invite(cid, "B")
	f.invite(cid, "C")

	// Sharing disabled returns sharing_disabled and still matches ErrPolicy.
	if _, err := f.svc.Tell(ctx, cid, a, "B", "hi"); err == nil {
		t.Fatal("expected error with sharing off")
	} else {
		var aErr *AgentError
		if !errors.Is(err, ErrPolicy) || !errors.As(err, &aErr) || aErr.Code() != "sharing_disabled" || aErr.SuggestedAction == "" {
			t.Fatalf("sharing off error: %#v", err)
		}
	}

	f.svc.SetSharing(ctx, cid, true)

	// Self target & unknown peer.
	if _, err := f.svc.Tell(ctx, cid, a, "A", "hi"); err == nil {
		t.Fatal("expected self_target error")
	} else {
		var aErr *AgentError
		if !errors.Is(err, ErrInvalid) || !errors.As(err, &aErr) || aErr.Code() != "self_target" {
			t.Fatalf("self_target error: %#v", err)
		}
	}
	if _, err := f.svc.Tell(ctx, cid, a, "Z", "hi"); err == nil {
		t.Fatal("expected peer_not_found error")
	} else {
		var aErr *AgentError
		if !errors.Is(err, ErrInvalid) || !errors.As(err, &aErr) || aErr.Code() != "peer_not_found" {
			t.Fatalf("peer_not_found error: %#v", err)
		}
	}

	// Confirm a handoff chain A -> B -> C and deliver A's instruction.
	p := f.propose(cid, handoffPlan()).Proposal
	ids, err := f.svc.ConfirmProposal(ctx, cid, p.ID)
	if err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	id := ids[0]
	f.idle()
	f.run()

	// Missing instruction ID on report surfaces pending_ids and exact handoff suggestion.
	if _, err := f.svc.Advance(ctx, cid, a, "", "done", true); err == nil {
		t.Fatal("expected missing_instruction_id")
	} else {
		var aErr *AgentError
		if !errors.Is(err, ErrInvalid) || !errors.As(err, &aErr) || aErr.Code() != "missing_instruction_id" {
			t.Fatalf("missing id: %#v", err)
		}
		if len(aErr.PendingIDs) != 1 || aErr.PendingIDs[0] != id || !strings.Contains(aErr.SuggestedAction, "wmux handoff --for "+id) {
			t.Fatalf("missing id recovery: %+v", aErr)
		}
	}

	// Wrong ID returns instruction_not_found with pending_ids.
	if _, err := f.svc.Advance(ctx, cid, a, "ins_typo", "done", false); err == nil {
		t.Fatal("expected instruction_not_found")
	} else {
		var aErr *AgentError
		if !errors.Is(err, ErrNotFound) || !errors.As(err, &aErr) || aErr.Code() != "instruction_not_found" {
			t.Fatalf("wrong id: %#v", err)
		}
		if len(aErr.PendingIDs) != 1 || aErr.PendingIDs[0] != id {
			t.Fatalf("wrong id pending: %+v", aErr)
		}
	}

	// Calling report instead of handoff returns wrong_command with exact handoff suggestion.
	if _, err := f.svc.Advance(ctx, cid, a, id, "done", true); err == nil {
		t.Fatal("expected wrong_command")
	} else {
		var aErr *AgentError
		if !errors.Is(err, ErrInvalid) || !errors.As(err, &aErr) || aErr.Code() != "wrong_command" {
			t.Fatalf("wrong command: %#v", err)
		}
		if !strings.Contains(aErr.SuggestedAction, "wmux handoff --for "+id) {
			t.Fatalf("wrong command suggestion: %+v", aErr)
		}
	}

	// Complete A's handoff; Told.To carries next recipient B.
	told, err := f.svc.Advance(ctx, cid, a, id, "구현 완료", false)
	if err != nil {
		t.Fatal(err)
	}
	if told.To != "B" {
		t.Fatalf("told.To = %q, want B", told.To)
	}

	// Repeating A's handoff returns already_completed.
	if _, err := f.svc.Advance(ctx, cid, a, id, "중복", false); err == nil {
		t.Fatal("expected already_completed")
	} else {
		var aErr *AgentError
		if !errors.Is(err, ErrTransition) || !errors.As(err, &aErr) || aErr.Code() != "already_completed" {
			t.Fatalf("already_completed: %#v", err)
		}
	}

	// B takes inbox (awaiting handoff to C) then advances; C gets final report step.
	if _, err := f.svc.Inbox(ctx, cid, b); err != nil {
		t.Fatal(err)
	}
	next, err := f.svc.Advance(ctx, cid, b, told.InstructionID, "리뷰 완료", false)
	if err != nil || next.To != "C" {
		t.Fatalf("b advance: %+v %v", next, err)
	}
	// Wrong session trying to advance B's completed/other instruction gets out_of_scope.
	if _, err := f.svc.Advance(ctx, cid, a, next.InstructionID, "권한 없음", true); err == nil {
		t.Fatal("expected out_of_scope")
	} else {
		var aErr *AgentError
		if !errors.Is(err, ErrOutOfScope) || !errors.As(err, &aErr) || aErr.Code() != "out_of_scope" {
			t.Fatalf("out_of_scope: %#v", err)
		}
	}

	// Non-agent user RPC (Remind) keeps plain ErrPolicy without AgentError when sharing is off.
	p2 := f.propose(cid, handoffPlan()).Proposal
	ids2, err := f.svc.ConfirmProposal(ctx, cid, p2.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.idle()
	f.run()
	f.svc.SetSharing(ctx, cid, false)
	if err := f.svc.Remind(ctx, cid, ids2[0]); err == nil {
		t.Fatal("expected ErrPolicy from Remind with sharing off")
	} else {
		var aErr *AgentError
		if !errors.Is(err, ErrPolicy) || errors.As(err, &aErr) {
			t.Fatalf("non-agent Remind should return plain ErrPolicy, got %#v", err)
		}
	}
}

func TestPendingIDsExcludeDeliveryUnknownAndOrderMultiplePending(t *testing.T) {
	f := newDispatchFixture(t)
	ctx, cid, a := f.ctx, f.auth, f.ref
	b := f.invite(cid, "B")
	f.invite(cid, "C")
	f.svc.SetSharing(ctx, cid, true)

	// Confirm two handoff instructions for A and accept both so A has 2 pending IDs.
	p1 := f.propose(cid, handoffPlan()).Proposal
	ids1, err := f.svc.ConfirmProposal(ctx, cid, p1.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.idle()
	f.run()

	// Register a second handoff via B -> A and take it from A's inbox so A now has 2 accepted pending IDs.
	told2, err := f.svc.Handoff(ctx, cid, b, "A", "두 번째 인계")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Inbox(ctx, cid, a); err != nil {
		t.Fatal(err)
	}

	// Register a third instruction and leave it in delivery_unknown.
	p3 := f.propose(cid, handoffPlan()).Proposal
	ids3, err := f.svc.ConfirmProposal(ctx, cid, p3.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.DB().Exec("UPDATE instructions SET state = 'delivery_unknown' WHERE instruction_id = ?", ids3[0]); err != nil {
		t.Fatal(err)
	}

	// Missing --for must list the two settled pending IDs in order and NEVER leak the delivery_unknown ID.
	if _, err := f.svc.Advance(ctx, cid, a, "", "done", true); err == nil {
		t.Fatal("expected missing_instruction_id")
	} else {
		var aErr *AgentError
		if !errors.As(err, &aErr) || aErr.Code() != "missing_instruction_id" {
			t.Fatalf("unexpected error: %#v", err)
		}
		if len(aErr.PendingIDs) != 2 || aErr.PendingIDs[0] != ids1[0] || aErr.PendingIDs[1] != told2.InstructionID {
			t.Fatalf("pending_ids = %v, want [%s %s] (must exclude delivery_unknown %s)", aErr.PendingIDs, ids1[0], told2.InstructionID, ids3[0])
		}
		if !strings.Contains(aErr.SuggestedAction, "pending_ids 중") {
			t.Fatalf("expected multi-pending hint, got %q", aErr.SuggestedAction)
		}
	}
}
