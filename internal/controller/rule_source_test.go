package controller

import (
	"errors"
	"strings"
	"testing"
)

func TestRuleSourceAfterNewerCompletion(t *testing.T) {
	f := newFixture(t)
	cid := f.tower("test")
	a, b := f.invite(cid, "A"), f.invite(cid, "B")
	first := f.start(cid, a)
	rule := func() string {
		return f.register(cid, InstructionRequest{Origin: OriginUserRule, Target: b, Condition: AfterTaskCompletion, SourceTaskRunID: first, Body: "검토"})
	}
	keep, move := rule(), rule()
	original := f.instruction(cid, move)
	old := f.capture(cid, first, "old", "원래 답변")
	next := f.start(cid, a)
	f.complete(cid, a, next, f.capture(cid, next, "new", "새 답변"))
	if err := f.svc.Rebind(f.ctx, cid, original.Selection()); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
	in := f.instruction(cid, move)
	if in.State != "waiting_condition" || !strings.Contains(in.SourceStatus(), "이전 작업 · 완료 확인 대기") {
		t.Fatal(in)
	}
	if err := f.svc.Rebind(f.ctx, cid, in.Selection()); err != nil {
		t.Fatal(err)
	}
	moved := f.instruction(cid, move)
	if moved.State != "registered" || moved.MaterialReplyID != "new" || moved.Revision != original.Revision+1 || moved.CreatedAt != original.CreatedAt || moved.Position != original.Position {
		t.Fatal(moved)
	}
	sel := f.instruction(cid, keep).Selection()
	r, err := f.svc.RuleReply(f.ctx, cid, sel)
	if err != nil || r.Content != "원래 답변" || r.ReplyID != old {
		t.Fatal(r, err)
	}
	if err = f.svc.Complete(f.ctx, cid, first, Completion{Basis: BasisUserConfirmation, ReplyID: r.ReplyID, Rule: &sel}); err != nil {
		t.Fatal(err)
	}
	if f.instruction(cid, keep).MaterialReplyID != old || f.instruction(cid, move).MaterialReplyID != "new" {
		t.Fatal("wrong reply")
	}
	if err = f.svc.Rebind(f.ctx, cid, sel); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
}

func TestRebindOnlyFiresWhenSelectedTaskCompletes(t *testing.T) {
	f := newFixture(t)
	cid := f.tower("test")
	a, b := f.invite(cid, "A"), f.invite(cid, "B")
	first := f.start(cid, a)
	id := f.register(cid, InstructionRequest{Origin: OriginUserRule, Target: b, Condition: AfterTaskCompletion, SourceTaskRunID: first, Body: "검토"})
	old := f.capture(cid, first, "old", "원래 답변")
	f.start(cid, a)
	stale := f.instruction(cid, id).Selection()
	last := f.start(cid, a)
	if err := f.svc.Rebind(f.ctx, cid, stale); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
	sel := f.instruction(cid, id).Selection()
	if err := f.svc.Rebind(f.ctx, cid, sel); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Complete(f.ctx, cid, first, Completion{Basis: BasisUserConfirmation, ReplyID: old, Rule: &sel}); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
	if f.instruction(cid, id).State != "waiting_condition" {
		t.Fatal("early dispatch")
	}
	f.complete(cid, a, last, f.capture(cid, last, "last", "마지막"))
	if f.instruction(cid, id).MaterialReplyID != "last" {
		t.Fatal("missing material")
	}
}
