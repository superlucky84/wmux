package controller

import (
	"errors"
	"testing"
)

func (f *fixture) register(controllerID string, r InstructionRequest) string {
	f.t.Helper()
	id, err := f.svc.Register(f.ctx, controllerID, r)
	if err != nil {
		f.t.Fatalf("register: %v", err)
	}
	return id
}

func (f *fixture) instruction(controllerID, id string) Instruction {
	f.t.Helper()
	queue, err := f.svc.Queue(f.ctx, controllerID, f.targetOf(id))
	if err != nil {
		f.t.Fatal(err)
	}
	for _, in := range queue {
		if in.ID == id {
			return in
		}
	}
	f.t.Fatalf("instruction %s not in its queue", id)
	return Instruction{}
}

func (f *fixture) targetOf(id string) string {
	var session string
	f.db.DB().QueryRow("SELECT target_session_id FROM instructions WHERE instruction_id = ?", id).Scan(&session)
	return session
}

func (f *fixture) complete(controllerID string, ref SessionRef, task, reply string) {
	f.t.Helper()
	f.observe(controllerID, ref, "idle-"+reply, ActivityIdle, "", false)
	if err := f.svc.Complete(f.ctx, controllerID, task, Completion{Basis: BasisReport, ReplyID: reply, BackgroundClear: true}); err != nil {
		f.t.Fatalf("complete: %v", err)
	}
}

func TestImmediateInstructionIsRegisteredForTheActiveMembershipOnly(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	id := f.register(auth, InstructionRequest{Origin: OriginUserDirect, Target: ref, Condition: Immediate, Body: "테스트 실행"})
	if in := f.instruction(auth, id); in.State != "registered" || in.Position != 1 || in.Revision != 1 {
		t.Fatalf("registered as %+v", in)
	}
	stale := SessionRef{SessionID: ref.SessionID, Epoch: 9}
	if _, err := f.svc.Register(f.ctx, auth, InstructionRequest{Origin: OriginUserDirect, Target: stale, Condition: Immediate}); !errors.Is(err, ErrStaleMembership) {
		t.Fatalf("stale target: %v", err)
	}
	if _, err := f.svc.Register(f.ctx, auth, InstructionRequest{Origin: "user", Target: ref, Condition: Immediate}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown origin: %v", err)
	}
}

func TestAutonomousMessagesNeedSharingAndAreCancelledWhenItTurnsOff(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	b := f.invite(auth, "B")
	// Since Phase 5 an agent's message exists only through Tell (sender and conversation); a bare one is refused.
	if _, err := f.svc.Register(f.ctx, auth, InstructionRequest{Origin: OriginAutonomous, Target: ref, Condition: Immediate, Body: "x"}); !errors.Is(err, ErrPolicy) {
		t.Fatalf("bare autonomous message: %v", err)
	}
	if _, err := f.svc.Tell(f.ctx, auth, b, "A", "자율 메시지"); !errors.Is(err, ErrPolicy) {
		t.Fatalf("autonomous with sharing off: %v", err)
	}
	f.svc.SetSharing(f.ctx, auth, true)
	told, err := f.svc.Tell(f.ctx, auth, b, "A", "자율 메시지")
	if err != nil {
		t.Fatal(err)
	}
	autonomous := told.InstructionID
	rule := f.register(auth, InstructionRequest{Origin: OriginUserDirect, Target: ref, Condition: Immediate, Body: "사용자 지시"})
	if n, err := f.svc.SetSharing(f.ctx, auth, false); err != nil || n != 1 {
		t.Fatalf("cancelled %d: %v", n, err)
	}
	if f.instruction(auth, autonomous).State != "cancelled" || f.instruction(auth, rule).State != "registered" {
		t.Fatal("sharing off changed the wrong instructions")
	}
	if f.count("SELECT policy_generation FROM controllers WHERE controller_id = ?", auth) != 3 {
		t.Fatal("policy generation did not advance on each change")
	}
}

func TestCompletionRuleWaitsForCompletionNotTheResponse(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	source, target := f.invite(auth, "A"), f.invite(auth, "B")
	task := f.start(auth, source)
	rule := f.register(auth, InstructionRequest{Origin: OriginUserRule, Target: target, Condition: AfterTaskCompletion,
		SourceTaskRunID: task, Body: "결과를 검토해"})
	if f.instruction(auth, rule).State != "waiting_condition" {
		t.Fatal("rule not waiting")
	}
	reply := f.capture(auth, task, "r1", "A의 결과")
	if in := f.instruction(auth, rule); in.State != "waiting_condition" || in.MaterialReplyID != "" {
		t.Fatalf("response end satisfied a completion rule: %+v", in)
	}
	f.complete(auth, source, task, reply)
	in := f.instruction(auth, rule)
	if in.State != "registered" || in.MaterialReplyID != "r1" {
		t.Fatalf("after completion: %+v", in)
	}
	// A later answer of the source session never replaces the fixed material.
	later := f.start(auth, source)
	f.capture(auth, later, "r2", "다음 작업 답변")
	if f.instruction(auth, rule).MaterialReplyID != "r1" {
		t.Fatal("material re-read the latest answer")
	}
}

func TestResponseRuleFiresWithThatResponse(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	source, target := f.invite(auth, "A"), f.invite(auth, "B")
	task := f.start(auth, source)
	rule := f.register(auth, InstructionRequest{Origin: OriginUserRule, Target: target, Condition: AfterResponse, SourceTaskRunID: task})
	f.capture(auth, task, "r1", "첫 응답")
	if in := f.instruction(auth, rule); in.State != "registered" || in.MaterialReplyID != "r1" {
		t.Fatalf("after response: %+v", in)
	}
}

func TestRuleOnAFinishedTask(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	source, target := f.invite(auth, "A"), f.invite(auth, "B")
	done := f.start(auth, source)
	f.complete(auth, source, done, f.capture(auth, done, "r1", "완료 답변"))
	rule := f.register(auth, InstructionRequest{Origin: OriginUserRule, Target: target, Condition: AfterTaskCompletion, SourceTaskRunID: done})
	if in := f.instruction(auth, rule); in.State != "registered" || in.MaterialReplyID != "r1" {
		t.Fatalf("rule on a completed task: %+v", in)
	}
	if _, err := f.svc.Register(f.ctx, auth, InstructionRequest{Origin: OriginUserRule, Target: target, Condition: AfterResponse,
		SourceTaskRunID: done}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("response rule on a completed task: %v", err)
	}
	failed := f.start(auth, source)
	waiting := f.register(auth, InstructionRequest{Origin: OriginUserRule, Target: target, Condition: AfterTaskCompletion, SourceTaskRunID: failed})
	if err := f.svc.SetTaskState(f.ctx, auth, failed, TaskFailed, "provider error"); err != nil {
		t.Fatal(err)
	}
	if f.instruction(auth, waiting).State != "waiting_condition" ||
		f.count("SELECT count(*) FROM events WHERE kind = 'instruction.condition_unreachable' AND subject_id = ?", waiting) != 1 {
		t.Fatal("unreachable condition not reported, or the rule was changed")
	}
}

func TestConditionMetForAnExcludedTargetIsHeld(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	source, target := f.invite(auth, "A"), f.invite(auth, "B")
	task := f.start(auth, source)
	rule := f.register(auth, InstructionRequest{Origin: OriginUserRule, Target: target, Condition: AfterTaskCompletion, SourceTaskRunID: task})
	f.svc.Exclude(f.ctx, auth, target, "user")
	f.svc.Rejoin(f.ctx, auth, target.SessionID, Binding{})
	f.complete(auth, source, task, f.capture(auth, task, "r1", "답변"))
	if in := f.instruction(auth, rule); in.State != "waiting_target" || in.Target.Epoch != 1 || in.MaterialReplyID != "r1" {
		t.Fatalf("rule for an excluded target: %+v", in)
	}
}

func TestEditAndCancelNeedTheSeenRevisionAndAnUnhandedInstruction(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	id := f.register(auth, InstructionRequest{Origin: OriginUserDirect, Target: ref, Condition: Immediate, Body: "v1"})
	next, err := f.svc.Edit(f.ctx, auth, id, 1, "v2")
	if err != nil || next != 2 {
		t.Fatalf("edit: %d %v", next, err)
	}
	if _, err := f.svc.Edit(f.ctx, auth, id, 1, "stale"); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	if err := f.svc.Cancel(f.ctx, auth, id, 1); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale cancel: %v", err)
	}
	handed := f.register(auth, InstructionRequest{Origin: OriginUserDirect, Target: ref, Condition: Immediate, Body: "x"})
	f.db.DB().Exec("UPDATE instructions SET state = 'delivery_unknown' WHERE instruction_id = ?", handed)
	if _, err := f.svc.Edit(f.ctx, auth, handed, 1, "y"); !errors.Is(err, ErrAlreadyHanded) {
		t.Fatalf("edit of a handed instruction: %v", err)
	}
	if err := f.svc.Cancel(f.ctx, auth, handed, 1); !errors.Is(err, ErrAlreadyHanded) {
		t.Fatalf("cancel of a handed instruction: %v", err)
	}
	if err := f.svc.Cancel(f.ctx, auth, id, 2); err != nil || f.instruction(auth, id).State != "cancelled" {
		t.Fatalf("cancel: %v", err)
	}
	if body := f.instruction(auth, id).Body; body != "v2" {
		t.Fatalf("body %q", body)
	}
}

func TestMoveReordersPendingInstructionsOfOneTarget(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	var ids []string
	for _, body := range []string{"1", "2", "3", "4"} {
		ids = append(ids, f.register(auth, InstructionRequest{Origin: OriginUserDirect, Target: ref, Condition: Immediate, Body: body}))
	}
	f.db.DB().Exec("UPDATE instructions SET state = 'accepted' WHERE instruction_id = ?", ids[0])
	if err := f.svc.Move(f.ctx, auth, ids[0], 0); !errors.Is(err, ErrAlreadyHanded) {
		t.Fatalf("moved a handed instruction: %v", err)
	}
	if err := f.svc.Move(f.ctx, auth, ids[3], 0); err != nil {
		t.Fatal(err)
	}
	queue, _ := f.svc.Queue(f.ctx, auth, ref.SessionID)
	var order []string
	for _, in := range queue {
		order = append(order, in.Body)
	}
	if got := join(order); got != "1,4,2,3" {
		t.Fatalf("order %s", got)
	}
	if err := f.svc.Move(f.ctx, auth, ids[1], 5); !errors.Is(err, ErrInvalid) {
		t.Fatalf("out of range: %v", err)
	}
}

func join(items []string) string {
	out := ""
	for i, item := range items {
		if i > 0 {
			out += ","
		}
		out += item
	}
	return out
}

func TestCompletionAndRuleMaterialCommitTogether(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	source, target := f.invite(auth, "A"), f.invite(auth, "B")
	task := f.start(auth, source)
	rule := f.register(auth, InstructionRequest{Origin: OriginUserRule, Target: target, Condition: AfterTaskCompletion, SourceTaskRunID: task})
	reply := f.capture(auth, task, "r1", "답변")
	f.observe(auth, source, "idle", ActivityIdle, "", false)
	if _, err := f.db.DB().Exec(`CREATE TRIGGER inject BEFORE UPDATE OF material_reply_id ON instructions
BEGIN SELECT RAISE(ABORT, 'injected failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Complete(f.ctx, auth, task, Completion{Basis: BasisReport, ReplyID: reply, BackgroundClear: true}); err == nil {
		t.Fatal("injected failure not reported")
	}
	if f.taskState(task) != TaskCompletionPending || f.instruction(auth, rule).State != "waiting_condition" ||
		f.count("SELECT count(*) FROM events WHERE kind = 'task.completed'") != 0 {
		t.Fatal("partial completion was committed")
	}
	f.db.DB().Exec("DROP TRIGGER inject")
	if err := f.svc.Complete(f.ctx, auth, task, Completion{Basis: BasisReport, ReplyID: reply, BackgroundClear: true}); err != nil {
		t.Fatal(err)
	}
	if f.instruction(auth, rule).State != "registered" {
		t.Fatal("rule not satisfied after the retry")
	}
}
