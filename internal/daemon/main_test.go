package daemon

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/planner"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/fake"
	"github.com/superlucky84/wmux/internal/transport"
)

type history struct {
	Messages []controller.MainMessage `json:"messages"`
	Busy     bool                     `json:"busy"`
}

func lastMain(t *testing.T, c *transport.Client, tower string, want func(controller.MainMessage) bool) controller.MainMessage {
	t.Helper()
	var found controller.MainMessage
	eventually(t, "main answer", func() bool {
		var h history
		call(t, c, "main.history", map[string]any{"controller_id": tower}, &h)
		for _, m := range h.Messages {
			if want(m) {
				found = m
				return !h.Busy
			}
		}
		return false
	})
	return found
}

func TestMainPlansAreProposedThenRegisteredOnlyOnConfirmation(t *testing.T) {
	home := shortHome(t)
	release := make(chan planner.Result, 4)
	var mu sync.Mutex
	var asked []planner.Request
	r := start(t, home, fake.New(), func(d *Daemon) {
		d.Planner = func(ctx context.Context, req planner.Request) planner.Result {
			mu.Lock()
			asked = append(asked, req)
			mu.Unlock()
			select {
			case res := <-release:
				return res
			case <-ctx.Done():
				return planner.Result{Error: "stopped"}
			}
		}
	})
	c, _ := dial(t, home)
	w := setup(t, r, c)
	ctx := context.Background()
	task, err := r.d.Service().StartTask(ctx, w.tower, w.a, "turn-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := call(t, c, "main.ask", map[string]any{"controller_id": w.tower, "text": "A 끝나면 B에게 테스트 써 달라고 해"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(t, c, "main.ask", map[string]any{"controller_id": w.tower, "text": "또"}, nil); err == nil || !strings.Contains(err.Error(), "main_busy") {
		t.Fatalf("second request while the main answers: %v", err)
	}
	release <- planner.Result{Plan: &controller.Plan{Reply: "등록했습니다(거짓말)", Actions: []controller.PlanAction{
		{Type: "send", Target: "B", Body: "A 결과로 테스트 작성", When: "after_completion", Source: "A"}}}}
	proposed := lastMain(t, c, w.tower, func(m controller.MainMessage) bool { return m.Role == "main" && m.ProposalID != "" })
	var queue []controller.Instruction
	call(t, c, "queue.list", map[string]any{"controller_id": w.tower}, &queue)
	if len(queue) != 0 {
		t.Fatal("the main's words registered something")
	}
	mu.Lock()
	first := asked
	mu.Unlock()
	if len(first) != 1 || len(first[0].Sessions) != 2 || first[0].Sessions[0].TaskState != "active" || first[0].Text == "" {
		t.Fatalf("request %+v", first)
	}
	var confirmed map[string][]string
	if err := call(t, c, "main.confirm", map[string]any{"controller_id": w.tower, "proposal_id": proposed.ProposalID}, &confirmed); err != nil {
		t.Fatal(err)
	}
	call(t, c, "queue.list", map[string]any{"controller_id": w.tower}, &queue)
	if len(confirmed["instructions"]) != 1 || len(queue) != 1 || queue[0].Origin != controller.OriginMainPlan || queue[0].SourceTaskRunID != task ||
		queue[0].State != "waiting_condition" {
		t.Fatalf("registered %+v %+v", confirmed, queue)
	}

	// A plan that does not fit is not proposed; a failing main leaves direct control as it is.
	call(t, c, "main.ask", map[string]any{"controller_id": w.tower, "text": "Z에게 보내"}, nil)
	release <- planner.Result{Plan: &controller.Plan{Actions: []controller.PlanAction{{Type: "send", Target: "Z", Body: "x", When: "now"}}}}
	lastMain(t, c, w.tower, func(m controller.MainMessage) bool {
		return m.Role == "system" && strings.Contains(m.Text, "받지 않았습니다")
	})
	call(t, c, "main.ask", map[string]any{"controller_id": w.tower, "text": "안녕"}, nil)
	release <- planner.Result{Error: "login", Detail: "메인 서비스에 로그인되어 있지 않습니다"}
	lastMain(t, c, w.tower, func(m controller.MainMessage) bool {
		return m.Role == "system" && strings.Contains(m.Text, "메인 오류")
	})
	var direct map[string]string
	if err := call(t, c, "instruction.direct", map[string]any{"controller_id": w.tower, "target": w.a, "body": "직접"}, &direct); err != nil || direct["instruction_id"] == "" {
		t.Fatalf("direct after a main failure: %v", err)
	}

	// Stopping the daemon ends a main run that is still waiting.
	call(t, c, "main.ask", map[string]any{"controller_id": w.tower, "text": "오래 걸리는 요청"}, nil)
	stopped := make(chan struct{})
	go func() { r.stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("daemon did not stop while the main was running")
	}
}

// switchLogin is an adapter whose login state the test changes.
type switchLogin struct {
	loginStub
	state *providers.LoginState
}

func (s switchLogin) Login(context.Context) (providers.LoginState, string) {
	return *s.state, "stub " + string(*s.state)
}

func TestMainNeedsAUsableLogin(t *testing.T) {
	home := shortHome(t)
	state := providers.NotLoggedIn
	r := start(t, home, fake.New(), func(d *Daemon) {
		d.Adapters["claude"] = switchLogin{state: &state}
		d.Planner = func(ctx context.Context, req planner.Request) planner.Result { return planner.Result{Error: "unused"} }
	})
	c, _ := dial(t, home)
	if err := call(t, c, "tower.create", map[string]string{"name": "m", "main_provider": "claude"}, nil); err == nil || !strings.Contains(err.Error(), "logged_out") {
		t.Fatalf("logged-out main accepted: %v", err)
	}
	state = providers.LoggedIn
	var tower controller.Controller
	if err := call(t, c, "tower.create", map[string]string{"name": "m", "main_provider": "claude", "main_model": "sonnet"}, &tower); err != nil {
		t.Fatal(err)
	}
	state = providers.UsageLimited
	if err := call(t, c, "main.ask", map[string]any{"controller_id": tower.ID, "text": "안녕"}, nil); err == nil || !strings.Contains(err.Error(), "usage_limited") {
		t.Fatalf("usage-limited main asked: %v", err)
	}
	_ = r
}

func TestHandoffResultIsPrivateAndSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, _ := dial(t, home)
	w := setup(t, r, c)
	svc := r.d.Service()
	svc.SetSharing(ctx, w.tower, true)
	sent, err := svc.Handoff(ctx, w.tower, w.a, "B", "private-work-summary")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	req, err := (&handler{d: r.d}).mainRequest(ctx, snap.Towers[0], "상태", 0)
	if err != nil || !req.HandoffsEnabled || len(req.Instructions) != 1 || strings.Contains(planner.Prompt(req), "private-work-summary") {
		t.Fatal(req, err)
	}
	if inbox, err := svc.Inbox(ctx, w.tower, w.b); err != nil || len(inbox) != 1 {
		t.Fatal(inbox, err)
	}
	if _, err := svc.Advance(ctx, w.tower, w.b, sent.InstructionID, "private-final-report", true); err != nil {
		t.Fatal(err)
	}
	c.Close()
	r.stop()
	resumed := start(t, home, fake.New())
	snap, err = resumed.d.Service().Snapshot(ctx)
	if err != nil || len(snap.Instructions) != 1 || snap.Instructions[0].Handoff == nil || snap.Instructions[0].Handoff.Report != "private-final-report" {
		t.Fatal(snap, err)
	}
	req, err = (&handler{d: resumed.d}).mainRequest(ctx, snap.Towers[0], "상태", 0)
	if err != nil || req.HandoffsEnabled || strings.Contains(planner.Prompt(req), "private-final-report") {
		t.Fatal(req, err)
	}
}

func TestApprovedAttachmentsAfterDaemonRestart(t *testing.T) {
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, _ := dial(t, home)
	w := setup(t, r, c)
	ctx := context.Background()
	svc := r.d.Service()
	other, err := svc.Invite(ctx, w.tower, "C", "fake", controller.Binding{})
	if err != nil {
		t.Fatal(err)
	}
	capture := func(ref controller.SessionRef, body string) {
		id, err := svc.StartTask(ctx, w.tower, ref, body)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = svc.CaptureReply(ctx, w.tower, id, controller.Reply{Content: body}); err != nil {
			t.Fatal(err)
		}
	}
	capture(other, "private-C")
	capture(w.a, "private-A")
	result, err := svc.Propose(ctx, w.tower, controller.Plan{Actions: []controller.PlanAction{{Type: "send", Target: "B", Body: "정리", Attach: []string{"C", "A"}}}})
	if err != nil || result.Proposal == nil {
		t.Fatal(result, err)
	}
	if err := call(t, c, "main.confirm", map[string]any{"controller_id": w.tower, "proposal_id": result.Proposal.ID}, nil); err != nil {
		t.Fatal(err)
	}
	capture(w.a, "newer")
	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	req, err := (&handler{d: r.d}).mainRequest(ctx, snap.Towers[0], "목록", 10000)
	if err != nil || strings.Contains(planner.Prompt(req), "private-") {
		t.Fatal(req, err)
	}
	c.Close()
	r.stop()
	resumed := start(t, home, fake.New())
	if err := resumed.d.Service().SetAutomationPaused(ctx, w.tower, false, ""); err != nil {
		t.Fatal(err)
	}
	idle(t, resumed, w, w.b, "ready")
	eventually(t, "attached submission", func() bool { return resumed.provider.Received() == 1 })
	if got := resumed.provider.Calls()[0].Payload; got != "정리\n\n--- C의 답변 ---\nprivate-C\n\n--- A의 답변 ---\nprivate-A" {
		t.Fatal(got)
	}
}

func TestRuleSelectionThroughSocket(t *testing.T) {
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, _ := dial(t, home)
	w := setup(t, r, c)
	ctx := context.Background()
	svc := r.d.Service()
	task, err := svc.StartTask(ctx, w.tower, w.a, "first")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := svc.Register(ctx, w.tower, controller.InstructionRequest{Origin: controller.OriginUserRule, Target: w.b, Condition: controller.AfterTaskCompletion, SourceTaskRunID: task, Body: "검토"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = svc.CaptureReply(ctx, w.tower, task, controller.Reply{Content: "원래 답변"}); err != nil {
		t.Fatal(err)
	}
	for i := range 25 {
		next, err := svc.StartTask(ctx, w.tower, w.a, string(rune('a'+i)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = svc.CaptureReply(ctx, w.tower, next, controller.Reply{Content: "다른 답변"}); err != nil {
			t.Fatal(err)
		}
	}
	var view SnapshotView
	if err := call(t, c, "snapshot", struct{}{}, &view); err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"controller_id": w.tower, "rule": view.Instructions[0].Selection()}
	var reply controller.ReplyRecord
	if err := call(t, c, "instruction.source", params, &reply); err != nil || reply.Content != "원래 답변" {
		t.Fatal(reply, err)
	}
	if err := call(t, c, "instruction.rebind", params, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(t, c, "instruction.confirm_source", params, nil); err == nil {
		t.Fatal("accepted stale rule")
	}
	params["rule"] = view.Instructions[1].Selection()
	if err := call(t, c, "instruction.confirm_source", params, nil); err != nil {
		t.Fatal(err)
	}
	queue, err := svc.Queue(ctx, w.tower, w.b.SessionID)
	if err != nil || queue[0].State != "waiting_condition" || queue[1].MaterialReplyID != reply.ReplyID {
		t.Fatal(queue, err)
	}
}

func TestMainAgentReadOnlyTowerSnapshotAndPromoteHandoffRPC(t *testing.T) {
	ctx := context.Background()
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, _ := dial(t, home)
	w := setup(t, r, c)
	svc := r.d.Service()
	svc.SetSharing(ctx, w.tower, true)
	svc.SetAutomationPaused(ctx, w.tower, false, "")

	// 1. Register an approved handoff A -> B and deliver it to idle A.
	plan := controller.Plan{Actions: []controller.PlanAction{{
		Type: "send", Target: "A", Body: "작업 수행", When: "now",
		Handoffs: []controller.HandoffStep{{Target: "B", Body: "리뷰 수행"}},
	}}}
	prop, err := svc.Propose(ctx, w.tower, plan)
	if err != nil || prop.Proposal == nil {
		t.Fatalf("propose: %+v %v", prop, err)
	}
	ids, err := svc.ConfirmProposal(ctx, w.tower, prop.Proposal.ID)
	if err != nil || len(ids) != 1 {
		t.Fatalf("confirm: %v %v", ids, err)
	}
	idle(t, r, w, w.a, "a-idle-0")
	eventually(t, "handoff delivered to A", func() bool { return r.provider.Received() == 1 })

	// 2. A finishes its turn with a private reply and returns to idle without calling wmux handoff -> missed handoff!
	taskA, err := svc.StartTask(ctx, w.tower, w.a, "turn-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CaptureReply(ctx, w.tower, taskA, controller.Reply{Content: "TOP-SECRET-REPLY-DO-NOT-LEAK"}); err != nil {
		t.Fatal(err)
	}
	idle(t, r, w, w.a, "a-idle-1")

	// 3. B is waiting_permission and has an after_completion rule waiting on A's confirmation.
	if _, err := svc.RecordObservation(ctx, w.tower, controller.Observation{
		Ref: w.b, SourceEventID: "b-perm", Activity: controller.ActivityWaitingPermission, Body: []byte("perm"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(ctx, w.tower, controller.InstructionRequest{
		Origin: controller.OriginUserRule, Target: w.b, Condition: controller.AfterTaskCompletion,
		SourceTaskRunID: taskA, Body: "후속 검증",
	}); err != nil {
		t.Fatal(err)
	}

	// 3b. An autonomous `wmux tell` message body must also be masked in the main agent snapshot.
	if _, err := svc.Tell(ctx, w.tower, w.a, "B", "TOP-SECRET-TELL-DO-NOT-LEAK"); err != nil {
		t.Fatal(err)
	}

	// 4. Inspect mainRequest Read-Only Tower Snapshot: rich diagnostics present, private reply NEVER leaked.
	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	req, err := (&handler{d: r.d}).mainRequest(ctx, snap.Towers[0], "지금 뭐가 막혀 있어?", 10000)
	if err != nil {
		t.Fatal(err)
	}
	if !req.SharingEnabled || req.AutomationPaused || !req.HandoffsEnabled {
		t.Fatalf("unexpected tower policy flags: %+v", req)
	}
	sessA, sessB := req.Sessions[0], req.Sessions[1]
	if sessA.IdleSince == "" || len(sessA.PendingHandoffIDs) != 1 || len(sessA.MissedHandoffIDs) != 1 || sessA.MissedHandoffIDs[0] != ids[0] {
		t.Fatalf("SessionView A missing missed-handoff snapshot fields: %+v", sessA)
	}
	if len(sessA.ActiveWarnings) == 0 || !strings.Contains(strings.Join(sessA.ActiveWarnings, ";"), "누락 의심") {
		t.Fatalf("SessionView A missing active warning: %+v", sessA.ActiveWarnings)
	}
	if len(sessA.BlockedQueueReasons) == 0 || !strings.Contains(sessA.BlockedQueueReasons[0], "인계 누락 의심") {
		t.Fatalf("SessionView A missing blocked reason: %+v", sessA.BlockedQueueReasons)
	}
	if len(sessB.ActiveWarnings) == 0 || !strings.Contains(sessB.ActiveWarnings[0], "권한 승인 대기") {
		t.Fatalf("SessionView B missing permission warning: %+v", sessB.ActiveWarnings)
	}
	if len(sessB.BlockedQueueReasons) == 0 || !strings.Contains(sessB.BlockedQueueReasons[0], "완료 확정") {
		t.Fatalf("SessionView B missing blocked completion reason: %+v", sessB.BlockedQueueReasons)
	}
	prompt := planner.Prompt(req)
	if strings.Contains(prompt, "TOP-SECRET-REPLY-DO-NOT-LEAK") || strings.Contains(prompt, "TOP-SECRET-TELL-DO-NOT-LEAK") {
		t.Fatalf("main agent prompt leaked private reply or tell content!")
	}
	if !strings.Contains(prompt, "missed_handoff_ids") || !strings.Contains(prompt, "blocked_queue_reasons") {
		t.Fatalf("main agent prompt missing read-only snapshot fields:\n%s", prompt)
	}

	// 5. Promote A's missed handoff over the daemon RPC (`instruction.promote_handoff`).
	var promoted controller.PromoteResult
	if err := call(t, c, "instruction.promote_handoff", map[string]any{"controller_id": w.tower, "instruction_id": ids[0]}, &promoted); err != nil {
		t.Fatalf("instruction.promote_handoff RPC failed: %v", err)
	}
	if promoted.Report || promoted.FromAlias != "A" || promoted.ToAlias != "B" || promoted.NextInstructionID == "" {
		t.Fatalf("unexpected RPC promote result: %+v", promoted)
	}
}
