package daemon

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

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

func TestMainReadRepliesOptInAndBounds(t *testing.T) {
	ctx := context.Background()
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, _ := dial(t, home)
	w := setup(t, r, c)
	svc := r.d.Service()

	longKorean := strings.Repeat("가나다라마바사아자차", 250) // ~7500 bytes (> maxMainReplyBytes)
	taskA, err := svc.StartTask(ctx, w.tower, w.a, "t-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CaptureReply(ctx, w.tower, taskA, controller.Reply{Content: "A-SUMMARY-OPTIN:" + longKorean}); err != nil {
		t.Fatal(err)
	}
	taskB, err := svc.StartTask(ctx, w.tower, w.b, "t-b")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CaptureReply(ctx, w.tower, taskB, controller.Reply{Content: "B-EXCLUDED-SECRET"}); err != nil {
		t.Fatal(err)
	}
	// Exclude B so its reply must not be shared even after opting in.
	if _, err := svc.Exclude(ctx, w.tower, w.b, "user"); err != nil {
		t.Fatal(err)
	}

	// Default OFF: no reply content exposed.
	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reqOff, err := (&handler{d: r.d}).mainRequest(ctx, snap.Towers[0], "요약해줘", 10000)
	if err != nil {
		t.Fatal(err)
	}
	if reqOff.ReadRepliesEnabled || strings.Contains(planner.Prompt(reqOff), "A-SUMMARY-OPTIN") {
		t.Fatalf("default OFF leaked reply: %+v", reqOff)
	}

	// Opt-in via RPC: active A gets bounded UTF-8 reply; excluded B stays hidden.
	if err := call(t, c, "main.read_replies", map[string]any{"controller_id": w.tower, "enabled": true}, nil); err != nil {
		t.Fatalf("main.read_replies on: %v", err)
	}
	snap, err = svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reqOn, err := (&handler{d: r.d}).mainRequest(ctx, snap.Towers[0], "요약해줘", 10000)
	if err != nil {
		t.Fatal(err)
	}
	if !reqOn.ReadRepliesEnabled {
		t.Fatal("expected ReadRepliesEnabled=true")
	}
	sessA, sessB := reqOn.Sessions[0], reqOn.Sessions[1]
	if !strings.HasPrefix(sessA.LatestReply, "A-SUMMARY-OPTIN:") || !sessA.LatestReplyTruncated || len(sessA.LatestReply) > maxMainReplyBytes || !utf8.ValidString(sessA.LatestReply) {
		t.Fatalf("unexpected bounded reply for A: len=%d validUTF8=%v truncated=%v prefix=%q", len(sessA.LatestReply), utf8.ValidString(sessA.LatestReply), sessA.LatestReplyTruncated, sessA.LatestReply[:min(30, len(sessA.LatestReply))])
	}
	if sessB.LatestReply != "" || strings.Contains(planner.Prompt(reqOn), "B-EXCLUDED-SECRET") {
		t.Fatalf("excluded session B reply leaked: %+v", sessB)
	}

	// Tower-wide 16 KB budget exhaustion marks remaining active sessions as truncated instead of silently omitting.
	for i := 1; i <= 9; i++ {
		alias := fmt.Sprintf("S%d", i)
		ref, err := svc.Invite(ctx, w.tower, alias, "fake", controller.Binding{})
		if err != nil {
			t.Fatal(err)
		}
		tid, err := svc.StartTask(ctx, w.tower, ref, "t-"+alias)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CaptureReply(ctx, w.tower, tid, controller.Reply{Content: strings.Repeat("x", 2500)}); err != nil {
			t.Fatal(err)
		}
	}
	snap, err = svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reqCap, err := (&handler{d: r.d}).mainRequest(ctx, snap.Towers[0], "전체 요약", 10000)
	if err != nil {
		t.Fatal(err)
	}
	lastSess := reqCap.Sessions[len(reqCap.Sessions)-1]
	if lastSess.LatestReply != "" || !lastSess.LatestReplyTruncated {
		t.Fatalf("expected budget-exhausted session to set LatestReplyTruncated=true with empty body: %+v", lastSess)
	}

	// Opt-out via RPC: replies disappear immediately.
	if err := call(t, c, "main.read_replies", map[string]any{"controller_id": w.tower, "enabled": false}, nil); err != nil {
		t.Fatalf("main.read_replies off: %v", err)
	}
	snap, err = svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reqBackOff, err := (&handler{d: r.d}).mainRequest(ctx, snap.Towers[0], "요약해줘", 10000)
	if err != nil {
		t.Fatal(err)
	}
	if reqBackOff.ReadRepliesEnabled || reqBackOff.Sessions[0].LatestReply != "" {
		t.Fatalf("opt-out still leaked reply: %+v", reqBackOff.Sessions[0])
	}
}

func TestDaemonAutoCompleteEndToEnd(t *testing.T) {
	ctx := context.Background()
	home := shortHome(t)
	var clockMu sync.Mutex
	cur := time.Date(2026, 12, 19, 14, 0, 0, 0, time.UTC)
	advance := func(d time.Duration) {
		clockMu.Lock()
		cur = cur.Add(d)
		clockMu.Unlock()
	}
	r := start(t, home, fake.New(), func(d *Daemon) {
		d.Now = func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return cur
		}
	})
	c, _ := dial(t, home)
	w := setup(t, r, c)
	svc := r.d.Service()

	var acRes struct {
		Enabled  bool `json:"enabled"`
		AfterSec int  `json:"after_sec"`
	}
	if err := call(t, c, "automation.auto_complete", map[string]any{
		"controller_id": w.tower, "enabled": true, "after_sec": 10,
	}, &acRes); err != nil {
		t.Fatalf("automation.auto_complete on: %v", err)
	}
	if !acRes.Enabled || acRes.AfterSec != 10 {
		t.Fatalf("unexpected auto_complete response: %+v", acRes)
	}
	if err := svc.SetAutomationPaused(ctx, w.tower, false, ""); err != nil {
		t.Fatal(err)
	}

	advance(1 * time.Second)
	taskA, err := svc.StartTask(ctx, w.tower, w.a, "turn-auto")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(ctx, w.tower, controller.InstructionRequest{
		Origin: controller.OriginUserRule, Target: w.b, Condition: controller.AfterTaskCompletion,
		SourceTaskRunID: taskA, Body: "자동 완료 후 검토",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CaptureReply(ctx, w.tower, taskA, controller.Reply{Content: "작업 결과 본문"}); err != nil {
		t.Fatal(err)
	}
	advance(1 * time.Second)
	idle(t, r, w, w.a, "a-idle-auto")
	idle(t, r, w, w.b, "b-idle-auto")

	// Still inside grace window (5s): B must not receive anything yet.
	advance(5 * time.Second)
	time.Sleep(150 * time.Millisecond)
	if r.provider.Received() != 0 {
		t.Fatalf("delivered before auto-complete grace: %d", r.provider.Received())
	}

	// Past grace window (+6s -> 11s total idle): daemon auto-completes A and delivers rule to B.
	advance(6 * time.Second)
	eventually(t, "auto-complete triggers rule delivery to B", func() bool { return r.provider.Received() == 1 })
	if got := r.provider.Calls()[0].Payload; !strings.Contains(got, "작업 결과 본문") || !strings.Contains(got, "자동 완료 후 검토") {
		t.Fatalf("unexpected delivered payload: %q", got)
	}
	// Persistent read paths surface completion_estimated = true.
	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var foundA *controller.SessionSummary
	for i := range snap.Towers[0].Sessions {
		if snap.Towers[0].Sessions[i].SessionID == w.a.SessionID {
			foundA = &snap.Towers[0].Sessions[i]
			break
		}
	}
	if foundA == nil || !foundA.TaskCompletionEstimated {
		t.Fatalf("expected SessionSummary.TaskCompletionEstimated=true for A: %+v", foundA)
	}
	reps, err := svc.RecentReplies(ctx, w.tower, w.a.SessionID, 5)
	if err != nil || len(reps) == 0 || !reps[0].CompletionEstimated {
		t.Fatalf("expected ReplyRecord.CompletionEstimated=true: %+v err=%v", reps, err)
	}
}

func TestSessionRoleRPCAndPartialProposalConfirmRPC(t *testing.T) {
	ctx := context.Background()
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, _ := dial(t, home)
	w := setup(t, r, c)
	svc := r.d.Service()

	var roleRes map[string]string
	if err := call(t, c, "session.role", map[string]any{
		"controller_id": w.tower, "session_id": w.a.SessionID, "role": "backend",
	}, &roleRes); err != nil || roleRes["role"] != "backend" {
		t.Fatalf("session.role A: %+v err=%v", roleRes, err)
	}
	if err := call(t, c, "session.role", map[string]any{
		"controller_id": w.tower, "session_id": w.b.SessionID, "role": "reviewer",
	}, &roleRes); err != nil || roleRes["role"] != "reviewer" {
		t.Fatalf("session.role B: %+v err=%v", roleRes, err)
	}

	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	req, err := (&handler{d: r.d}).mainRequest(ctx, snap.Towers[0], "백엔드 구현 끝나면 리뷰어에게 넘겨줘", 10000)
	if err != nil {
		t.Fatal(err)
	}
	if req.Sessions[0].Role != "backend" || req.Sessions[1].Role != "reviewer" {
		t.Fatalf("mainRequest missing roles: %+v", req.Sessions)
	}
	prompt := planner.Prompt(req)
	if !strings.Contains(prompt, `"role": "backend"`) || !strings.Contains(prompt, `"role": "reviewer"`) {
		t.Fatalf("planner prompt missing roles:\n%s", prompt)
	}

	prop, err := svc.Propose(ctx, w.tower, controller.Plan{Actions: []controller.PlanAction{
		{Type: "send", Target: "A", When: "now", Body: "원본 지시 1"},
		{Type: "send", Target: "B", When: "now", Body: "제외할 지시 2"},
	}})
	if err != nil || prop.Proposal == nil {
		t.Fatalf("propose: %+v %v", prop, err)
	}
	var confirmed struct {
		Instructions []string `json:"instructions"`
	}
	if err := call(t, c, "main.confirm", map[string]any{
		"controller_id": w.tower,
		"proposal_id":   prop.Proposal.ID,
		"actions": []controller.ActionOverride{
			{Index: 0, EditBody: true, Body: "인라인 수정 지시 1"},
		},
	}, &confirmed); err != nil {
		t.Fatalf("partial main.confirm RPC failed: %v", err)
	}
	if len(confirmed.Instructions) != 1 {
		t.Fatalf("expected 1 instruction, got %v", confirmed.Instructions)
	}
	queue, err := svc.Queue(ctx, w.tower, "")
	if err != nil || len(queue) != 1 || queue[0].Body != "인라인 수정 지시 1" {
		t.Fatalf("unexpected queue after partial confirm: %+v err=%v", queue, err)
	}
}

func TestTowerSortAndSessionMoveRPCsSyncPlannerNumbers(t *testing.T) {
	ctx := context.Background()
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, _ := dial(t, home)
	w := setup(t, r, c)
	svc := r.d.Service()

	if _, err := svc.SetSessionTmuxName(ctx, w.tower, w.a.SessionID, "zeta"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetSessionTmuxName(ctx, w.tower, w.b.SessionID, "alpha"); err != nil {
		t.Fatal(err)
	}
	if err := call(t, c, "tower.sort", map[string]any{
		"controller_id": w.tower, "session_sort": "tmux",
	}, nil); err != nil {
		t.Fatalf("tower.sort tmux: %v", err)
	}
	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Towers[0].SessionSort != controller.SessionSortTmux ||
		snap.Towers[0].Sessions[0].Alias != "B" || snap.Towers[0].Sessions[1].Alias != "A" {
		t.Fatalf("unexpected tmux-sorted snapshot: %+v", snap.Towers[0])
	}
	req, err := (&handler{d: r.d}).mainRequest(ctx, snap.Towers[0], "1번 상태 알려줘", 10000)
	if err != nil {
		t.Fatal(err)
	}
	if req.Sessions[0].Alias != "B" || req.Sessions[0].Number != 1 || req.Sessions[1].Alias != "A" || req.Sessions[1].Number != 2 {
		t.Fatalf("planner numbers out of sync with sorted sessions: %+v", req.Sessions)
	}

	var moved struct {
		Alias string `json:"alias"`
		Index int    `json:"index"`
	}
	if err := call(t, c, "session.move", map[string]any{
		"controller_id": w.tower, "session_id": w.a.SessionID, "index": 0,
	}, &moved); err != nil || moved.Alias != "A" || moved.Index != 0 {
		t.Fatalf("session.move A->0: %+v err=%v", moved, err)
	}
	snap, err = svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Towers[0].SessionSort != controller.SessionSortManual || snap.Towers[0].Sessions[0].Alias != "A" {
		t.Fatalf("unexpected manual-sorted snapshot: %+v", snap.Towers[0])
	}
}
