package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

func TestQueueDisplaysSortCriteriaPositionAndRegistrationTime(t *testing.T) {
	m, f := newTestTower(t, 160, 36)
	created1 := time.Date(2026, 12, 19, 9, 10, 11, 0, time.UTC).Format(controller.StampFormat)
	created2 := time.Date(2026, 12, 19, 9, 15, 22, 0, time.UTC).Format(controller.StampFormat)
	f.snap.Towers[0].MainReadReplies = true
	f.snap.Towers[0].AutoComplete = true
	f.snap.Towers[0].AutoCompleteAfterSec = 45
	f.snap.Instructions = []controller.Instruction{
		{
			ID: "ins_1", ControllerID: "c1", Origin: controller.OriginUserDirect,
			Target: controller.SessionRef{SessionID: "sa", Epoch: 1}, Condition: controller.Immediate,
			Body: "첫 작업", State: "registered", Position: 1, Revision: 1, CreatedAt: created1,
		},
		{
			ID: "ins_2", ControllerID: "c1", Origin: controller.OriginUserRule,
			Target: controller.SessionRef{SessionID: "sa", Epoch: 1}, Condition: controller.AfterTaskCompletion,
			Body: "둘째 작업", State: "waiting_condition", Position: 2, Revision: 1, CreatedAt: created2,
		},
	}
	m.applySnapshot(f.snap)

	key(m, tea.KeyTab) // sessions (A selected)
	key(m, tea.KeyTab) // detail
	letter(m, '2')     // queue

	screen := ansi.Strip(m.Render())
	for _, want := range []string{
		"메인읽기 ON",
		"자동완료 45초",
		"정렬: 대상별 순번(#)순",
		"#1 ·",
		"#2 ·",
		"순번 #1 · 등록",
	} {
		if !strings.Contains(screen, want) {
			t.Fatalf("queue screen missing %q:\n%s", want, screen)
		}
	}
}

func TestMainReadAndAutoCompleteSlashCommandsAndFormatting(t *testing.T) {
	m, f := newTestTower(t, 130, 34)

	// /main-read on calls main.read_replies with enabled=true.
	typeText(m, "/main-read on")
	key(m, tea.KeyEnter)
	mrCalls := f.called("main.read_replies")
	if len(mrCalls) != 1 || mrCalls[0].params["enabled"] != true {
		t.Fatalf("unexpected main.read_replies calls: %+v", mrCalls)
	}
	if m.noticeErr || !strings.Contains(m.notice, "답변 읽기를 켰습니다") {
		t.Fatalf("unexpected notice: err=%v notice=%q", m.noticeErr, m.notice)
	}

	// /auto-complete 45초 calls automation.auto_complete with enabled=true, after_sec=45.
	typeText(m, "/auto-complete 45초")
	key(m, tea.KeyEnter)
	acCalls := f.called("automation.auto_complete")
	if len(acCalls) != 1 || acCalls[0].params["enabled"] != true || acCalls[0].params["after_sec"] != float64(45) {
		t.Fatalf("unexpected automation.auto_complete calls: %+v", acCalls)
	}
	if m.noticeErr || !strings.Contains(m.notice, "유휴 45초") {
		t.Fatalf("unexpected notice: err=%v notice=%q", m.noticeErr, m.notice)
	}

	// Estimated completion shows clearly on both session card and [답변] detail tab.
	f.snap.Towers[0].Sessions[0].TaskState = controller.TaskCompleted
	f.snap.Towers[0].Sessions[0].TaskCompletionEstimated = true
	f.replies["sa"] = []controller.ReplyRecord{{
		ReplyID: "r-est", TaskRunID: "run_1", SessionID: "sa", Epoch: 1,
		TaskState: controller.TaskCompleted, CompletionEstimated: true,
		Content: "추정 완료된 답변", CapturedAt: time.Now().Format(controller.StampFormat),
	}}
	m.applySnapshot(f.snap)
	m.detailHidden = false
	m.detail = detailReplies
	m.repliesFor, m.replies = "sa", f.replies["sa"]
	estScreen := ansi.Strip(m.Render())
	if !strings.Contains(estScreen, "작업 완료(추정)") || !strings.Contains(estScreen, "완료(추정)") {
		t.Fatalf("expected estimated completion labels on session card and replies tab:\n%s", estScreen)
	}

	// Invalid /auto-complete delay shows an error notice without calling the backend.
	typeText(m, "/auto-complete 2")
	key(m, tea.KeyEnter)
	if !m.noticeErr || len(f.called("automation.auto_complete")) != 1 {
		t.Fatalf("invalid delay should not call backend: noticeErr=%v calls=%d", m.noticeErr, len(f.called("automation.auto_complete")))
	}

	// Activity log formatting distinguishes estimated auto-completion and option toggles.
	names := eventNames{
		aliases:     map[string]string{"sa": "A"},
		taskSession: map[string]string{"run_1": "sa"},
	}
	stamp := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC).Format(controller.StampFormat)
	gotAuto := names.describe(controller.Event{
		Kind:      "task.completed",
		Subject:   "run_1",
		Body:      json.RawMessage(`{"task_run_id":"run_1","basis":"report","auto_completed":true,"estimated":true,"idle_seconds":30}`),
		CreatedAt: stamp,
	})
	if !strings.Contains(gotAuto, "작업 완료 · 자동 완료(추정 · 유휴 30초)") {
		t.Fatalf("estimated completion format = %q", gotAuto)
	}
	gotMR := names.describe(controller.Event{
		Kind:      "controller.main_read_replies",
		Body:      json.RawMessage(`{"enabled":true}`),
		CreatedAt: stamp,
	})
	if !strings.Contains(gotMR, "메인 답변 읽기 켬") {
		t.Fatalf("main_read_replies format = %q", gotMR)
	}
	gotAC := names.describe(controller.Event{
		Kind:      "controller.auto_complete",
		Body:      json.RawMessage(`{"enabled":true,"after_sec":45}`),
		CreatedAt: stamp,
	})
	if !strings.Contains(gotAC, "자동 완료 켬") || !strings.Contains(gotAC, "45초") {
		t.Fatalf("auto_complete format = %q", gotAC)
	}
}
