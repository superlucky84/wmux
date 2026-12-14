package controller

import (
	"errors"
	"strings"
	"testing"
)

func collect(aliases ...string) PlanAction {
	a := send("A", "정리", "now", "")
	a.Attach = aliases
	return a
}

func TestAttachmentsFreezeInOrderAndChangeRejectsWholePlan(t *testing.T) {
	f := newDispatchFixture(t)
	cid := f.auth
	refs := map[string]SessionRef{}
	for _, alias := range []string{"B", "C", "D"} {
		ref := f.invite(cid, alias)
		refs[alias] = ref
		f.capture(cid, f.start(cid, ref), alias, "답변"+alias)
	}
	action := collect("D", "B", "C")
	p := f.propose(cid, Plan{Actions: []PlanAction{send("A", "다른 지시", "now", ""), action}}).Proposal
	if p == nil || p.Actions[1].Attachments[0].Preview != "답변D" {
		t.Fatal(p)
	}
	f.capture(cid, f.start(cid, refs["B"]), "b2", "답변B2")
	if _, err := f.svc.ConfirmProposal(f.ctx, cid, p.ID); !errors.Is(err, ErrProposalChanged) || f.count("SELECT count(*) FROM instructions") != 0 {
		t.Fatal(err)
	}
	p = f.propose(cid, Plan{Actions: []PlanAction{action}}).Proposal
	ids, err := f.svc.ConfirmProposal(f.ctx, cid, p.ID)
	if err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	in := f.instruction(cid, ids[0])
	if in.AttachmentCount != 3 || in.Body != "정리" {
		t.Fatal(in)
	}
	if _, err = f.svc.Edit(f.ctx, cid, in.ID, in.Revision, "교체"); !errors.Is(err, ErrPolicy) {
		t.Fatal(err)
	}
	f.capture(cid, f.start(cid, refs["B"]), "b3", "다른 답변")
	f.idle()
	f.run()
	f.run()
	want := "정리\n\n--- D의 답변 ---\n답변D\n\n--- B의 답변 ---\n답변B2\n\n--- C의 답변 ---\n답변C"
	if got := f.provider.Calls(); len(got) != 1 || got[0].Payload != want {
		t.Fatal(got)
	}
}

func TestAttachmentRejectsUnusableSourcesAndMissingRows(t *testing.T) {
	f := newDispatchFixture(t)
	cid := f.auth
	b := f.invite(cid, "B")
	f.invite(cid, "C")
	f.capture(cid, f.start(cid, b), "r", "자료")
	condition := collect("B")
	condition.When = "after_completion"
	chain := collect("B")
	chain.Handoffs = []HandoffStep{{"B", "검토"}}
	for _, a := range []PlanAction{collect("C"), collect("missing"), collect("B", "B"), condition, chain} {
		if out := f.propose(cid, Plan{Actions: []PlanAction{a}}); out.Proposal != nil || len(out.Problems) == 0 {
			t.Fatal(out)
		}
	}
	plan := Plan{Actions: []PlanAction{collect("B")}}
	p := f.propose(cid, plan).Proposal
	ids, err := f.svc.ConfirmProposal(f.ctx, cid, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.DB().Exec("DELETE FROM instruction_attachments WHERE instruction_id=?", ids[0]); err != nil {
		t.Fatal(err)
	}
	f.idle()
	if report := f.run(); len(report.Attempts) > 0 || report.Waiting[ids[0]] == "" {
		t.Fatal(report)
	}
	f.capture(cid, f.start(cid, b), "large", strings.Repeat("x", maxAttachedPayload))
	if out := f.propose(cid, plan); out.Proposal != nil {
		t.Fatal("oversize")
	}
	if _, err = f.svc.CaptureReply(f.ctx, cid, f.start(cid, b), Reply{ID: "cut", Content: "partial", Truncated: true}); err != nil {
		t.Fatal(err)
	}
	if out := f.propose(cid, plan); out.Proposal != nil {
		t.Fatal("truncated")
	}
}
