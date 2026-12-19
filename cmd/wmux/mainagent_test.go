package main

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/planner"
)

// mainWorld is a tower with a main agent, two member panes, and a task on A.
func mainWorld(t *testing.T, plan daemon.PlanFunc) (*joinWorld, string) {
	w, tower, _ := mainWorldTask(t, plan)
	return w, tower
}

func mainWorldTask(t *testing.T, plan daemon.PlanFunc) (*joinWorld, string, string) {
	t.Helper()
	w := newJoinWorldWith(t, func(d *daemon.Daemon) { d.Planner = plan })
	model := os.Getenv("WMUX_LIVE_MAIN_MODEL")
	if model == "" {
		model = "sonnet"
	}
	out, err := w.cli("tower", "create", "main", "--main-provider", "claude", "--main-model", model, "--tmux-socket", w.socket)
	if err != nil {
		t.Fatalf("tower: %v %s", err, out)
	}
	tower := strings.Fields(out)[0]
	for _, alias := range []string{"A", "B"} {
		pane := w.agent("codex", "WMUX_FAKE_AGENT=idle")
		if out, err := w.cli("session", "invite", "--tower", tower, "--pane", pane, "--alias", alias); err != nil {
			t.Fatalf("invite %s: %v %s", alias, err, out)
		}
	}
	towers, _ := w.d.Service().Towers(context.Background())
	task := ""
	for _, tw := range towers {
		if tw.ID == tower {
			ref := controller.SessionRef{SessionID: tw.Sessions[0].SessionID, Epoch: tw.Sessions[0].Epoch}
			var err error
			if task, err = w.d.Service().StartTask(context.Background(), tower, ref, "turn-1"); err != nil {
				t.Fatal(err)
			}
		}
	}
	return w, tower, task
}

func confirmProposal(t *testing.T, w *joinWorld, tower, answer string) {
	t.Helper()
	id := regexp.MustCompile(`제안 (prp_[A-Za-z0-9]+)`).FindStringSubmatch(answer)
	if id == nil {
		t.Fatalf("no proposal in %q", answer)
	}
	queue, _ := w.cli("queue", "--tower", tower)
	if !strings.Contains(queue, "대기열이 비어 있습니다") {
		t.Fatalf("registered before confirmation: %s", queue)
	}
	out, err := w.cli("proposal", "confirm", "--tower", tower, id[1])
	if err != nil || !strings.Contains(out, "등록했습니다: ins_") {
		t.Fatalf("confirm: %v %s", err, out)
	}
	queue, _ = w.cli("queue", "--tower", tower, "--to", "B")
	if !strings.Contains(queue, "waiting_condition") || !strings.Contains(queue, "after_task_completion") {
		t.Fatalf("queue after confirm: %s", queue)
	}
}

func TestAskProposesAndConfirmRegistersThroughTheCLI(t *testing.T) {
	w, tower, task := mainWorldTask(t, func(ctx context.Context, r planner.Request) planner.Result {
		return planner.Result{Plan: &controller.Plan{Reply: "B에게 보낼게요", Actions: []controller.PlanAction{
			{Type: "send", Target: "B", Body: "A의 결과로 테스트를 작성해 줘", When: "after_completion", Source: "A"}}}}
	})
	out, err := w.cli("ask", "--tower", tower, "A가 끝나면 B에게 테스트를 써 달라고 해")
	if err != nil || !strings.Contains(out, "메인: B에게 보낼게요") || !strings.Contains(out, "B에 보내기 (after_task_completion · 기준 A)") {
		t.Fatalf("ask: %v %s", err, out)
	}
	confirmProposal(t, w, tower, out)
	// A's reply, confirmed complete by the user, meets the rule and becomes its fixed material.
	if _, err := w.d.Service().CaptureReply(context.Background(), tower, task, controller.Reply{ID: "r1", Content: "A의 결과"}); err != nil {
		t.Fatal(err)
	}
	if out, err := w.cli("replies", "--tower", tower, "--to", "A", "--confirm", "1"); err != nil || !strings.Contains(out, "완료를 확인했습니다") {
		t.Fatalf("confirm completion: %v %s", err, out)
	}
	if queue, _ := w.cli("queue", "--tower", tower, "--to", "B"); !strings.Contains(queue, "registered") {
		t.Fatalf("rule after completion: %s", queue)
	}
	if _, err := w.cli("tower", "create", "bad", "--main-provider", "gpt", "--tmux-socket", w.socket); err == nil {
		t.Fatal("unknown main provider accepted")
	}
	if out, err := w.cli("models", "--provider", "claude"); err != nil || !strings.Contains(out, "sonnet") {
		t.Fatalf("models: %v %s", err, out)
	}
}

// TestLiveMainThroughTheProduct asks the real Claude Code main (one model call) through the daemon and the CLI.
func TestLiveMainThroughTheProduct(t *testing.T) {
	if os.Getenv("WMUX_LIVE_MAIN") != "1" {
		t.Skip("set WMUX_LIVE_MAIN=1 to ask the real Claude Code main (calls the model)")
	}
	w, tower := mainWorld(t, nil)
	out, err := w.cli("ask", "--tower", tower, "A가 지금 하는 작업이 끝나면 B에게 'A의 결과를 보고 테스트를 작성해 줘'라고 전해 줘")
	if err != nil {
		t.Fatalf("ask: %v %s", err, out)
	}
	t.Logf("%s", out)
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, []byte(out), 0o600)
	}
	confirmProposal(t, w, tower, out)
}

func TestAttachmentProposalThroughCLI(t *testing.T) {
	w, tower, task := mainWorldTask(t, func(ctx context.Context, r planner.Request) planner.Result {
		return planner.Result{Plan: &controller.Plan{Reply: "조사 정리", Actions: []controller.PlanAction{{Type: "send", When: "now", Target: "B", Body: "취합", Attach: []string{"A"}}}}}
	})
	if _, err := w.d.Service().CaptureReply(context.Background(), tower, task, controller.Reply{Content: "조사 자료 표식"}); err != nil {
		t.Fatal(err)
	}
	out, err := w.cli("ask", "--tower", tower, "A의 답변을 B가 정리하게 해줘")
	match := regexp.MustCompile(`제안 (prp_[A-Za-z0-9]+)`).FindStringSubmatch(out)
	if err != nil || len(match) != 2 || !strings.Contains(out, "첨부 · A") || !strings.Contains(out, "조사 자료 표식") {
		t.Fatal(out, err)
	}
	if out, err := w.cli("proposal", "confirm", "--tower", tower, match[1]); err != nil {
		t.Fatal(out, err)
	}
	out, err = w.cli("queue", "--tower", tower, "--to", "B")
	if err != nil || !strings.Contains(out, "첨부 답변 1개") {
		t.Fatal(out, err)
	}
}

func TestMainReadAutoCompleteAndQueueOrderThroughCLI(t *testing.T) {
	w, tower, _ := mainWorldTask(t, func(ctx context.Context, r planner.Request) planner.Result {
		return planner.Result{Plan: &controller.Plan{Reply: "확인"}}
	})
	if out, err := w.cli("main-read", "on", "--tower", tower); err != nil || !strings.Contains(out, "답변 읽기를 켰습니다") {
		t.Fatalf("main-read on: %v %s", err, out)
	}
	if out, err := w.cli("automation", "auto-complete", "on", "--after", "45", "--tower", tower); err != nil || !strings.Contains(out, "유휴 45초") {
		t.Fatalf("automation auto-complete on: %v %s", err, out)
	}
	listOut, err := w.cli("tower", "list")
	if err != nil || !strings.Contains(listOut, "메인읽기 켬") || !strings.Contains(listOut, "자동완료 45초") {
		t.Fatalf("tower list missing opt-in flags: %v\n%s", err, listOut)
	}
	if out, err := w.cli("send", "--tower", tower, "--to", "B", "첫 번째 지시"); err != nil {
		t.Fatalf("send 1: %v %s", err, out)
	}
	qOut, err := w.cli("queue", "--tower", tower, "--to", "B")
	if err != nil || !strings.Contains(qOut, "정렬: 대상별 순번(#)순") || !strings.Contains(qOut, "#1") || !strings.Contains(qOut, "등록 ") {
		t.Fatalf("queue output missing sort criteria/position/time: %v\n%s", err, qOut)
	}
	if _, err := w.cli("main-read", "on", "--tower", tower, "extra"); err == nil {
		t.Fatal("main-read accepted unexpected trailing positional argument")
	}
	if _, err := w.cli("automation", "auto-complete", "on", "--tower", tower, "45"); err == nil {
		t.Fatal("automation auto-complete accepted unexpected trailing positional argument")
	}
	if out, err := w.cli("main-read", "off", "--tower", tower); err != nil || !strings.Contains(out, "답변 읽기를 껐습니다") {
		t.Fatalf("main-read off: %v %s", err, out)
	}
	if out, err := w.cli("automation", "auto-complete", "off", "--tower", tower); err != nil || !strings.Contains(out, "자동 완료를 껐습니다") {
		t.Fatalf("automation auto-complete off: %v %s", err, out)
	}
}

func TestSessionRoleAndProposalPartialConfirmThroughCLI(t *testing.T) {
	w, tower, _ := mainWorldTask(t, func(ctx context.Context, r planner.Request) planner.Result {
		return planner.Result{Plan: &controller.Plan{
			Reply: "두 작업을 제안합니다",
			Actions: []controller.PlanAction{
				{Type: "send", Target: "A", When: "now", Body: "첫 번째 작업"},
				{Type: "send", Target: "B", When: "now", Body: "두 번째 작업"},
			},
		}}
	})
	towers, _ := w.d.Service().Towers(context.Background())
	var sessAID string
	for _, tw := range towers {
		if tw.ID == tower {
			sessAID = tw.Sessions[0].SessionID
		}
	}
	if out, err := w.cli("session", "role", "--tower", tower, "--session", sessAID, "backend"); err != nil || !strings.Contains(out, "[backend]") {
		t.Fatalf("session role set: %v %s", err, out)
	}
	if _, err := w.cli("session", "role", "--tower", tower, "--session", sessAID, "--clear", "backend"); err == nil {
		t.Fatal("session role accepted --clear with role value")
	}
	if _, err := w.cli("session", "role", "--tower", tower, "--session", sessAID, "--role", "a", "b"); err == nil {
		t.Fatal("session role accepted --role with positional value")
	}
	if out, err := w.cli("tower", "list"); err != nil || !strings.Contains(out, "[backend]") {
		t.Fatalf("tower list missing role: %v\n%s", err, out)
	}
	if out, err := w.cli("session", "role", "--tower", tower, "--session", sessAID, "--clear"); err != nil || !strings.Contains(out, "역할을 해제했습니다") {
		t.Fatalf("session role clear: %v %s", err, out)
	}

	askOut, err := w.cli("ask", "--tower", tower, "둘 다 계획해 줘")
	if err != nil {
		t.Fatalf("ask: %v %s", err, askOut)
	}
	match := regexp.MustCompile(`제안 (prp_[A-Za-z0-9]+)`).FindStringSubmatch(askOut)
	if len(match) != 2 {
		t.Fatalf("missing proposal ID in %q", askOut)
	}
	if _, err := w.cli("proposal", "confirm", "--tower", tower, "--only", "", match[1]); err == nil {
		t.Fatal("proposal confirm accepted empty --only")
	}
	if _, err := w.cli("proposal", "confirm", "--tower", tower, "--only", "0", match[1]); err == nil {
		t.Fatal("proposal confirm accepted --only 0")
	}
	if _, err := w.cli("proposal", "reject", "--tower", tower, "--only", "1", match[1]); err == nil {
		t.Fatal("proposal reject accepted --only")
	}
	if out, err := w.cli("proposal", "confirm", "--tower", tower, "--only", "1", match[1]); err != nil || !strings.Contains(out, "등록했습니다: ins_") {
		t.Fatalf("proposal confirm --only 1: %v %s", err, out)
	}
	qA, _ := w.cli("queue", "--tower", tower, "--to", "A")
	qB, _ := w.cli("queue", "--tower", tower, "--to", "B")
	if !strings.Contains(qA, "첫 번째 작업") || !strings.Contains(qB, "대기열이 비어 있습니다") {
		t.Fatalf("expected only action #1 registered:\nA=%s\nB=%s", qA, qB)
	}
}

func TestTowerSortCLIAndTmuxSessionRecording(t *testing.T) {
	w, tower, _ := mainWorldTask(t, func(ctx context.Context, r planner.Request) planner.Result {
		return planner.Result{Plan: &controller.Plan{Reply: "ok"}}
	})
	// Invited panes on the isolated tmux server automatically record their tmux session name.
	listOut, err := w.cli("tower", "list")
	if err != nil || !strings.Contains(listOut, "tmux:") {
		t.Fatalf("tower list missing recorded tmux session: %v\n%s", err, listOut)
	}
	if _, err := w.cli("tower", "sort", "badmode", "--tower", tower); err == nil {
		t.Fatal("tower sort accepted invalid mode")
	}
	if out, err := w.cli("tower", "sort", "tmux", "--tower", tower); err != nil || !strings.Contains(out, "tmux") {
		t.Fatalf("tower sort tmux: %v %s", err, out)
	}
	listOut, err = w.cli("tower", "list")
	if err != nil || !strings.Contains(listOut, "정렬:tmux") {
		t.Fatalf("tower list missing 정렬:tmux: %v\n%s", err, listOut)
	}
	if out, err := w.cli("tower", "sort", "project", "--tower", tower); err != nil || !strings.Contains(out, "project") {
		t.Fatalf("tower sort project: %v %s", err, out)
	}
	if out, err := w.cli("tower", "sort", "created", "--tower", tower); err != nil || !strings.Contains(out, "created") {
		t.Fatalf("tower sort created: %v %s", err, out)
	}
	// Verify live tmux session rename syncs without breaking membership Verify().
	w.tmux("rename-session", "renamed-live")
	deadline := time.Now().Add(4 * time.Second)
	synced := false
	for time.Now().Before(deadline) {
		out, err := w.cli("tower", "list")
		if err == nil && strings.Contains(out, "tmux:renamed-live") {
			synced = true
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !synced {
		out, _ := w.cli("tower", "list")
		t.Fatalf("expected renamed tmux session to sync into tower list:\n%s", out)
	}
}
