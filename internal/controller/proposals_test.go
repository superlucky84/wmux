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
	if state := f.state(ids[1]); state != "registered" || report.Waiting[ids[1]] != ConfirmReason {
		t.Fatalf("conditional main step over a limited path: %s %+v", state, report)
	}
}

func TestProposalPartialApprovalAndInlineBodyEdit(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	a := f.invite(auth, "A")
	b := f.invite(auth, "B")
	oldID, err := f.svc.Register(f.ctx, auth, InstructionRequest{
		Origin: OriginUserDirect, Target: a, Condition: Immediate, Body: "취소 대상",
	})
	if err != nil {
		t.Fatal(err)
	}
	out := f.propose(auth, Plan{Actions: []PlanAction{
		send("A", "원래 문구", "now", ""),
		send("B", "제외할 동작", "now", ""),
		{Type: "cancel", InstructionID: oldID},
	}})
	if out.Proposal == nil || len(out.Proposal.Actions) != 3 {
		t.Fatalf("propose: %+v", out)
	}
	pid := out.Proposal.ID

	// Validation errors leave the proposal pending.
	for name, overrides := range map[string][]ActionOverride{
		"empty":         {},
		"out-of-range":  {{Index: 5}},
		"duplicate":     {{Index: 0}, {Index: 0}},
		"empty-edit":    {{Index: 0, EditBody: true, Body: "   "}},
		"oversize-edit": {{Index: 0, EditBody: true, Body: strings.Repeat("a", MaxPlanBody+1)}},
		"edit-cancel":   {{Index: 2, EditBody: true, Body: "nope"}},
	} {
		if _, err := f.svc.ConfirmProposalWith(f.ctx, auth, pid, overrides); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: got %v, want ErrInvalid", name, err)
		}
	}

	// Exclude B (action 1), then confirm actions 0 (with edited body) and 2 (cancel).
	// Even though B was excluded from the tower, action 1 was NOT selected so approval succeeds cleanly.
	if _, err := f.svc.Exclude(f.ctx, auth, b, "test"); err != nil {
		t.Fatal(err)
	}
	ids, err := f.svc.ConfirmProposalWith(f.ctx, auth, pid, []ActionOverride{
		{Index: 2},
		{Index: 0, EditBody: true, Body: "수정한 문구"},
	})
	if err != nil {
		t.Fatalf("ConfirmProposalWith: %v", err)
	}
	if len(ids) != 1 {
		t.Fatalf("expected 1 registered send instruction, got %v", ids)
	}
	queue, err := f.svc.Queue(f.ctx, auth, "")
	if err != nil {
		t.Fatal(err)
	}
	var foundEdited, foundCancelled bool
	for _, in := range queue {
		if in.ID == ids[0] {
			if in.Body != "수정한 문구" || in.Target != a {
				t.Fatalf("unexpected registered instruction: %+v", in)
			}
			foundEdited = true
		}
		if in.ID == oldID {
			if in.State != "cancelled" {
				t.Fatalf("expected oldID cancelled, got %s", in.State)
			}
			foundCancelled = true
		}
		if in.Body == "제외할 동작" {
			t.Fatalf("excluded action was registered: %+v", in)
		}
	}
	if !foundEdited || !foundCancelled {
		t.Fatalf("missing expected results: edited=%v cancelled=%v", foundEdited, foundCancelled)
	}
	prop, err := f.svc.ProposalOf(f.ctx, auth, pid)
	if err != nil || prop.State != "confirmed" || len(prop.Actions) != 2 || prop.Actions[0].Body != "수정한 문구" {
		t.Fatalf("stored confirmed proposal mismatch: %+v err=%v", prop, err)
	}
	var evBody string
	if err := f.db.DB().QueryRow("SELECT body FROM events WHERE kind = 'main.confirmed' AND subject_id = ?", pid).Scan(&evBody); err != nil {
		t.Fatal(err)
	}
	if !contains(evBody, `"selected_count":2`) || !contains(evBody, `"total_count":3`) || !contains(evBody, `"edited":true`) {
		t.Fatalf("unexpected main.confirmed event body: %s", evBody)
	}
}

func TestSessionRoleTagAndPeerVisibility(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	a := f.invite(auth, "A")
	b := f.invite(auth, "B")
	if _, err := f.svc.SetSharing(f.ctx, auth, true); err != nil {
		t.Fatal(err)
	}

	// Overlong role rejected.
	if _, _, err := f.svc.SetSessionRole(f.ctx, auth, a.SessionID, strings.Repeat("가", MaxSessionRoleLen+1)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("overlong role accepted: %v", err)
	}
	// Normalizes whitespace and persists in Snapshot + Peers.
	alias, role, err := f.svc.SetSessionRole(f.ctx, auth, a.SessionID, "  backend\t API \n 담당  ")
	if err != nil || alias != "A" || role != "backend API 담당" {
		t.Fatalf("SetSessionRole: alias=%q role=%q err=%v", alias, role, err)
	}
	snap, err := f.svc.Snapshot(f.ctx)
	if err != nil || snap.Towers[0].Sessions[0].Role != "backend API 담당" {
		t.Fatalf("snapshot missing role: %+v err=%v", snap.Towers[0].Sessions[0], err)
	}
	peers, err := f.svc.Peers(f.ctx, auth, b)
	if err != nil || len(peers) != 1 || peers[0].Role != "backend API 담당" {
		t.Fatalf("peers missing role: %+v err=%v", peers, err)
	}
	// Clear role with empty string.
	if _, role, err = f.svc.SetSessionRole(f.ctx, auth, a.SessionID, "   "); err != nil || role != "" {
		t.Fatalf("clear role failed: role=%q err=%v", role, err)
	}
	// Control characters rejected; repeated identical role is a no-op (no duplicate event).
	if _, _, err := f.svc.SetSessionRole(f.ctx, auth, a.SessionID, "bad\x1b[31mrole"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("control character role accepted: %v", err)
	}
	evBefore := f.count("SELECT count(*) FROM events WHERE kind = 'session.role_updated'")
	if _, _, err := f.svc.SetSessionRole(f.ctx, auth, a.SessionID, ""); err != nil {
		t.Fatal(err)
	}
	if f.count("SELECT count(*) FROM events WHERE kind = 'session.role_updated'") != evBefore {
		t.Fatal("no-op SetSessionRole emitted duplicate event")
	}
	snap, err = f.svc.Snapshot(f.ctx)
	if err != nil || snap.Towers[0].Sessions[0].Role != "" {
		t.Fatalf("expected cleared role, got %q", snap.Towers[0].Sessions[0].Role)
	}
}

func TestProposalInlineEditPreservesAttachmentsHandoffsAndRollback(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	a := f.invite(auth, "A")
	_ = f.invite(auth, "B")
	if _, err := f.svc.SetSharing(f.ctx, auth, true); err != nil {
		t.Fatal(err)
	}

	// 1. Edited body with attachments: 64 KiB overflow returns ErrInvalid (keeping proposal proposed),
	//    shortened valid edit succeeds, and live attachment change returns ErrProposalChanged.
	taskA := f.start(auth, a)
	bigReply := strings.Repeat("x", (62<<10))
	f.capture(auth, taskA, "r-big", bigReply)
	attOut := f.propose(auth, Plan{Actions: []PlanAction{
		{Type: "send", Target: "B", When: "now", Body: "짧은 요청", Attach: []string{"A"}},
	}})
	if attOut.Proposal == nil {
		t.Fatalf("propose attachment: %+v", attOut)
	}
	attPID := attOut.Proposal.ID
	if _, err := f.svc.ConfirmProposalWith(f.ctx, auth, attPID, []ActionOverride{
		{Index: 0, EditBody: true, Body: strings.Repeat("y", 4096)},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("64 KiB overflow on edited body should return ErrInvalid, got %v", err)
	}
	prop, err := f.svc.ProposalOf(f.ctx, auth, attPID)
	if err != nil || prop.State != "proposed" {
		t.Fatalf("proposal should remain proposed after ErrInvalid overflow: %+v err=%v", prop, err)
	}
	if ids, err := f.svc.ConfirmProposalWith(f.ctx, auth, attPID, []ActionOverride{
		{Index: 0, EditBody: true, Body: "짧게 고친 요청"},
	}); err != nil || len(ids) != 1 {
		t.Fatalf("valid edited attachment confirm failed: ids=%v err=%v", ids, err)
	}

	// 2. Edited body with handoffs preserves Approved=true and appends handoff prompt.
	hoOut := f.propose(auth, Plan{Actions: []PlanAction{
		{
			Type: "send", Target: "A", When: "now", Body: "원래 구현 지시",
			Handoffs: []HandoffStep{{Target: "B", Body: "리뷰 수행"}},
		},
	}})
	if hoOut.Proposal == nil {
		t.Fatalf("propose handoff: %+v", hoOut)
	}
	hoIDs, err := f.svc.ConfirmProposalWith(f.ctx, auth, hoOut.Proposal.ID, []ActionOverride{
		{Index: 0, EditBody: true, Body: "수정한 구현 지시"},
	})
	if err != nil || len(hoIDs) != 1 {
		t.Fatalf("confirm edited handoff: %v %v", hoIDs, err)
	}
	queue, err := f.svc.Queue(f.ctx, auth, a.SessionID)
	if err != nil || len(queue) == 0 {
		t.Fatalf("queue: %+v %v", queue, err)
	}
	lastIn := queue[len(queue)-1]
	if lastIn.Handoff == nil || !lastIn.Handoff.Approved || !strings.Contains(lastIn.Body, "수정한 구현 지시") || !strings.Contains(lastIn.Body, "wmux handoff --for "+hoIDs[0]) {
		t.Fatalf("edited handoff instruction invalid: %+v", lastIn)
	}

	// 3. Atomic rollback when partial selection includes one valid and one stale action (original index reported).
	c := f.invite(auth, "C")
	rollOut := f.propose(auth, Plan{Actions: []PlanAction{
		send("A", "유지", "now", ""),
		send("B", "제외", "now", ""),
		send("C", "만료될 대상", "now", ""),
	}})
	if rollOut.Proposal == nil {
		t.Fatalf("propose rollback: %+v", rollOut)
	}
	if _, err := f.svc.Exclude(f.ctx, auth, c, "gone"); err != nil {
		t.Fatal(err)
	}
	beforeCount := f.count("SELECT count(*) FROM instructions")
	_, err = f.svc.ConfirmProposalWith(f.ctx, auth, rollOut.Proposal.ID, []ActionOverride{{Index: 0}, {Index: 2}})
	if !errors.Is(err, ErrProposalChanged) || !strings.Contains(err.Error(), "3번째 동작") {
		t.Fatalf("expected ErrProposalChanged naming 3번째 동작, got %v", err)
	}
	if f.count("SELECT count(*) FROM instructions") != beforeCount {
		t.Fatal("partial confirm failed to roll back atomically")
	}
}
