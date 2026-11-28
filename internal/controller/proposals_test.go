package controller

import (
	"errors"
	"strings"
	"testing"

	"github.com/superlucky84/wmux/internal/providers"
)

func (f *fixture) propose(controllerID string, plan Plan) PlanOutcome {
	f.t.Helper()
	out, err := f.svc.Propose(f.ctx, controllerID, plan)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func send(target, body, when, source string) PlanAction {
	return PlanAction{Type: "send", Target: target, Body: body, When: when, Source: source}
}

func TestPlansThatDoNotFitTheStateAreRefusedWhole(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	a := f.invite(auth, "A")
	f.invite(auth, "B")
	excluded := f.invite(auth, "X")
	f.svc.Exclude(f.ctx, auth, excluded, "test")
	done := f.start(auth, a)
	f.complete(auth, a, done, f.capture(auth, done, "r1", "끝"))
	cases := map[string]Plan{
		"unknown alias":       {Actions: []PlanAction{send("A", "좋아", "now", ""), send("Z", "누구", "now", "")}},
		"excluded session":    {Actions: []PlanAction{send("X", "해 줘", "now", "")}},
		"no task for a rule":  {Actions: []PlanAction{send("A", "다음", "after_completion", "B")}},
		"finished response":   {Actions: []PlanAction{send("B", "검토", "after_response", "A")}},
		"empty body":          {Actions: []PlanAction{send("A", "  ", "now", "")}},
		"unknown timing":      {Actions: []PlanAction{send("A", "x", "tomorrow", "")}},
		"unknown action":      {Actions: []PlanAction{{Type: "shell", Body: "rm -rf /"}}},
		"too many actions":    {Actions: []PlanAction{send("A", "1", "", ""), send("A", "2", "", ""), send("A", "3", "", ""), send("A", "4", "", ""), send("A", "5", "", ""), send("A", "6", "", "")}},
		"too long":            {Actions: []PlanAction{send("A", strings.Repeat("가", MaxPlanBody), "now", "")}},
		"unknown instruction": {Actions: []PlanAction{{Type: "cancel", InstructionID: "ins-none"}}},
	}
	for name, plan := range cases {
		out := f.propose(auth, plan)
		if out.Proposal != nil || len(out.Problems) == 0 {
			t.Errorf("%s: %+v", name, out)
		}
	}
	if n := f.count("SELECT count(*) FROM proposals"); n != 0 {
		t.Fatalf("%d proposals stored", n)
	}
	if n := f.count("SELECT count(*) FROM instructions"); n != 0 {
		t.Fatalf("%d instructions registered", n)
	}
}

func TestAQuestionAndDuplicatesAreNotSteps(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	f.invite(auth, "A")
	out := f.propose(auth, Plan{Actions: []PlanAction{send("A", "x", "now", ""), {Type: "ask", Question: "A와 B 중 어느 쪽인가요?"}}})
	if out.Question == "" || out.Proposal != nil {
		t.Fatalf("ask: %+v", out)
	}
	out = f.propose(auth, Plan{Actions: []PlanAction{send("A", "테스트 작성", "now", ""), send("A", "테스트 작성", "", "")}})
	if out.Proposal == nil || len(out.Proposal.Actions) != 1 {
		t.Fatalf("duplicates: %+v", out)
	}
}

func TestOnlyAConfirmationRegistersAndItRegistersEverythingOrNothing(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	a := f.invite(auth, "A")
	b := f.invite(auth, "B")
	task := f.start(auth, a)
	out := f.propose(auth, Plan{Reply: "등록했습니다!", Actions: []PlanAction{send("B", "A 답변으로 테스트 작성", "after_completion", "A"),
		send("A", "마무리해 줘", "now", "")}})
	if out.Proposal == nil || f.count("SELECT count(*) FROM instructions") != 0 {
		t.Fatal("a proposal (or the model's claim) registered something before confirmation")
	}
	ids, err := f.svc.ConfirmProposal(f.ctx, auth, out.Proposal.ID)
	if err != nil || len(ids) != 2 {
		t.Fatalf("confirm %v %v", ids, err)
	}
	rule := f.instruction(auth, ids[0])
	if rule.Origin != OriginMainPlan || rule.Condition != AfterTaskCompletion || rule.SourceTaskRunID != task || rule.State != "waiting_condition" {
		t.Fatalf("rule %+v", rule)
	}
	if n := f.count("SELECT count(*) FROM instructions WHERE delegation_id = ?", out.Proposal.ID); n != 2 {
		t.Fatalf("delegation on %d instructions", n)
	}
	if _, err := f.svc.ConfirmProposal(f.ctx, auth, out.Proposal.ID); err == nil {
		t.Fatal("confirmed twice")
	}

	// The state changed after the proposal: nothing of it is registered.
	again := f.propose(auth, Plan{Actions: []PlanAction{send("A", "하나", "now", ""), send("B", "둘", "now", "")}})
	f.svc.Exclude(f.ctx, auth, b, "test")
	before := f.count("SELECT count(*) FROM instructions")
	if _, err := f.svc.ConfirmProposal(f.ctx, auth, again.Proposal.ID); !errors.Is(err, ErrProposalChanged) {
		t.Fatalf("changed state: %v", err)
	}
	if f.count("SELECT count(*) FROM instructions") != before {
		t.Fatal("a partly valid proposal registered some steps")
	}
	if err := f.svc.RejectProposal(f.ctx, auth, again.Proposal.ID, "changed"); err != nil {
		t.Fatal(err)
	}
}

func TestMainPlanOriginNeedsTheUsersConfirmation(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	a := f.invite(auth, "A")
	if _, err := f.svc.Register(f.ctx, auth, InstructionRequest{Origin: OriginMainPlan, Target: a, Condition: Immediate, Body: "x"}); !errors.Is(err, ErrPolicy) {
		t.Fatalf("main plan without a delegation: %v", err)
	}
	if _, err := f.svc.Register(f.ctx, auth, InstructionRequest{Origin: OriginUserDirect, Target: a, Condition: Immediate, Body: "x",
		DelegationID: "prp-forged"}); !errors.Is(err, ErrPolicy) {
		t.Fatalf("delegation on a user instruction: %v", err)
	}
}

func TestConfirmedImmediateMainStepsUseLimitedPathsButRulesDoNot(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.SubmitLevel = providers.Limited
	b := f.invite(f.auth, "B")
	task := f.start(f.auth, f.ref)
	out := f.propose(f.auth, Plan{Actions: []PlanAction{send("A", "지금 해 줘", "now", ""), send("B", "응답 오면 검토", "after_response", "A")}})
	ids, err := f.svc.ConfirmProposal(f.ctx, f.auth, out.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.observe(f.auth, f.ref, "busy", ActivityWorking, task, false)
	f.capture(f.auth, task, "r1", "응답")
	f.idle()
	f.observe(f.auth, b, "b-idle", ActivityIdle, "", false)
	report := f.run()
	if f.state(ids[0]) != "accepted" {
		t.Fatalf("confirmed immediate step: %s %+v", f.state(ids[0]), report)
	}
	if state := f.state(ids[1]); state != "registered" || !strings.Contains(report.Waiting[ids[1]], "limited") {
		t.Fatalf("conditional main step over a limited path: %s %+v", state, report)
	}
}
