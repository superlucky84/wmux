package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/transport"
)

type fakeCall struct {
	method string
	params map[string]any
}

// fakeBackend answers like the daemon from a snapshot the test controls, and records every request.
type fakeBackend struct {
	mu      sync.Mutex
	snap    controller.Snapshot
	replies map[string][]controller.ReplyRecord
	calls   []fakeCall
	fail    map[string]error
}

func (f *fakeBackend) Call(ctx context.Context, method string, params, out any) error {
	data, _ := json.Marshal(params)
	var p map[string]any
	json.Unmarshal(data, &p)
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{method, p})
	snap, err := f.snap, f.fail[method]
	replies := f.replies[fmt.Sprint(p["session_id"])]
	f.mu.Unlock()
	if err != nil {
		return err
	}
	var result any = map[string]any{}
	switch method {
	case "snapshot":
		result = snap
	case "events.recent":
		result = []controller.Event{{Seq: 1, ControllerID: "c1", Kind: "controller.created", CreatedAt: time.Now().Format(time.RFC3339Nano)}}
	case "replies.list":
		result = replies
	case "session.preview":
		result = map[string]any{"lines": []string{"$ 원래 화면", "› "}}
	case "draft.load":
		result = map[string]any{"found": false}
	case "session.locate":
		result = map[string]any{"server_key": "srv", "pane_id": "%7", "pane_pid": 700, "window_id": "@3", "tmux_session_id": "$2"}
	case "sessions.panes":
		result = map[string]string{"sa": "srv|%5", "sb": "srv|%7"}
	case "instruction.direct", "instruction.rule", "instruction.relay":
		result = map[string]any{"instruction_id": "ins-9"}
	case "main.proposal":
		result = controller.Proposal{ID: fmt.Sprint(p["proposal_id"]), ControllerID: "c1", State: "proposed", Actions: []controller.ResolvedAction{
			{Type: "send", TargetAlias: "B", Target: controller.SessionRef{SessionID: "sb", Epoch: 1}, Body: "A 결과로 테스트를 작성해 줘",
				Condition: "after_task_completion", SourceAlias: "A", SourceTask: "task-1"}}}
	case "main.confirm":
		result = map[string]any{"instructions": []string{"ins-10"}}
	case "queue.waiting":
		result = map[string]string{"ins-1": "target not ready: Codex 화면에 이 대화가 보이지 않습니다"}
	case "instruction.attempts":
		result = []controller.AttemptRecord{{AttemptID: "att-1", State: "delivery_unknown", Reason: "no receipt", StartedAt: time.Now().Format(time.RFC3339Nano)}}
	}
	encoded, _ := json.Marshal(result)
	if out != nil {
		return json.Unmarshal(encoded, out)
	}
	return nil
}
func (f *fakeBackend) Events() <-chan transport.EventData    { return nil }
func (f *fakeBackend) Resyncs() <-chan transport.HelloResult { return nil }

func (f *fakeBackend) called(method string) []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var list []fakeCall
	for _, c := range f.calls {
		if c.method == method {
			list = append(list, c)
		}
	}
	return list
}

func towerSnapshot(epochA int) controller.Snapshot {
	return controller.Snapshot{Seq: 5, Towers: []controller.TowerSummary{{Controller: controller.Controller{ID: "c1", Name: "로그인 기능"},
		Sessions: []controller.SessionSummary{
			{SessionID: "sa", Alias: "A", Provider: "claude", Epoch: epochA, Activity: controller.ActivityIdle},
			{SessionID: "sb", Alias: "B", Provider: "codex", Epoch: 1, Activity: "waiting_permission", Attention: 1},
		}}},
		Instructions: []controller.Instruction{{ID: "ins-1", ControllerID: "c1", Origin: controller.OriginUserDirect, Target: controller.SessionRef{SessionID: "sb", Epoch: 1},
			Condition: controller.Immediate, Body: "이전 지시", Revision: 1, State: "delivery_unknown"}}}
}

// run applies a message and every command it starts, the way the program loop would (synchronously).
func run(m *Tower, msg tea.Msg) {
	queue := []tea.Msg{msg}
	for steps := 0; len(queue) > 0 && steps < 200; steps++ {
		next := queue[0]
		queue = queue[1:]
		if next == nil {
			continue
		}
		if batch, ok := next.(tea.BatchMsg); ok {
			for _, c := range batch {
				if c != nil {
					queue = append(queue, c())
				}
			}
			continue
		}
		if _, ok := next.(tea.QuitMsg); ok {
			continue
		}
		if _, ok := next.(tickMsg); ok && steps > 0 {
			continue
		}
		_, cmd := m.Update(next)
		if cmd != nil {
			queue = append(queue, runCmd(cmd)...)
		}
	}
}

func runCmd(cmd tea.Cmd) []tea.Msg {
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if seq, ok := msg.(tea.BatchMsg); ok {
			return []tea.Msg{seq}
		}
		return []tea.Msg{msg}
	case <-time.After(200 * time.Millisecond):
		return nil // blink and tick timers
	}
}

func newTestTower(t *testing.T, w, h int) (*Tower, *fakeBackend) {
	t.Helper()
	f := &fakeBackend{snap: towerSnapshot(1), replies: map[string][]controller.ReplyRecord{}, fail: map[string]error{}}
	m := NewTower(f, "c1", w, h)
	run(m, loadSnapshot(f)())
	run(m, loadHistory(f, "c1")())
	return m, f
}

func key(m *Tower, code rune)  { run(m, tea.KeyPressMsg{Code: code}) }
func ctrl(m *Tower, code rune) { run(m, tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl}) }
func typeText(m *Tower, text string) {
	for _, r := range text {
		run(m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}
func letter(m *Tower, r rune) { run(m, tea.KeyPressMsg{Code: r, Text: string(r)}) }

func TestTowerShowsSessionsStateAndTarget(t *testing.T) {
	m, _ := newTestTower(t, 130, 34)
	screen := ansi.Strip(m.Render())
	for _, want := range []string{"로그인 기능", "메인 없음", "공유 OFF", "자동화 실행", "A  Claude", "B  Codex", "권한 대기", "주의 1",
		"대상 A (Claude)", "시점 지금", "관제탑을 만들었습니다"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
}

func TestSubmitGoesOnlyToTheNamedOrChosenMembership(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	typeText(m, "!B 테스트를 작성해줘")
	key(m, tea.KeyF5)
	calls := f.called("instruction.direct")
	if len(calls) != 1 || calls[0].params["body"] != "테스트를 작성해줘" || calls[0].params["target"].(map[string]any)["session_id"] != "sb" {
		t.Fatalf("direct %+v", calls)
	}
	if m.input.Value() != "" || len(f.called("draft.delete")) == 0 {
		t.Fatalf("input not cleared after submit: %q", m.input.Value())
	}
	typeText(m, "!Z 없는 대상")
	key(m, tea.KeyF5)
	if len(f.called("instruction.direct")) != 1 || !m.noticeErr || m.input.Value() == "" {
		t.Fatal("unknown alias was sent or the draft was lost")
	}
}

func TestAChangedEpochIsNotWrittenToBySurprise(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	f.snap = towerSnapshot(2) // A was restarted
	run(m, loadSnapshot(f)())
	typeText(m, "확인해 줘")
	key(m, tea.KeyF5)
	if len(f.called("instruction.direct")) != 0 || !strings.Contains(m.notice, "1→2") || m.input.Value() != "확인해 줘" {
		t.Fatalf("sent across an epoch change: %q", m.notice)
	}
	key(m, tea.KeyF5)
	calls := f.called("instruction.direct")
	if len(calls) != 1 || calls[0].params["target"].(map[string]any)["epoch"] != float64(2) {
		t.Fatalf("after confirming: %+v", calls)
	}
}

func TestTimingRegistersARuleOnTheChosenSessionsTask(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	key(m, tea.KeyF7)
	if !strings.Contains(ansi.Strip(m.Render()), "시점 응답 후") {
		t.Fatal("timing not shown")
	}
	typeText(m, "!B 결과를 검토해줘")
	key(m, tea.KeyF5)
	calls := f.called("instruction.rule")
	if len(calls) != 1 || calls[0].params["condition"] != "after_response" || calls[0].params["source_session"].(map[string]any)["session_id"] != "sa" {
		t.Fatalf("rule %+v", calls)
	}
}

func TestUpdatesKeepTheDraftCursorAndReadingPosition(t *testing.T) {
	m, f := newTestTower(t, 110, 30)
	for i := 0; i < 60; i++ {
		m.appendEntry(fmt.Sprintf("기록 %02d 한글 줄", i))
	}
	run(m, tea.PasteMsg{Content: "여러 줄\n초안 한글"})
	key(m, tea.KeyLeft)
	key(m, tea.KeyPgUp)
	before := ansi.Strip(m.historyText(10))
	cursor := m.View().Cursor.Position
	for i := 0; i < 5; i++ {
		run(m, eventMsg{controller.Event{Seq: int64(10 + i), ControllerID: "c1", Kind: "session.observed",
			Body: json.RawMessage(`{"session":{"session_id":"sa","epoch":1},"activity":"working"}`), CreatedAt: time.Now().Format(time.RFC3339Nano)}})
	}
	run(m, loadSnapshot(f)())
	run(m, tea.WindowSizeMsg{Width: 111, Height: 30})
	run(m, tea.WindowSizeMsg{Width: 110, Height: 30})
	if m.input.Value() != "여러 줄\n초안 한글" || m.View().Cursor.Position != cursor {
		t.Fatalf("draft or cursor changed: %q", m.input.Value())
	}
	if after := ansi.Strip(m.historyText(10)); after != before {
		t.Fatalf("reading position moved:\n%s\n---\n%s", before, after)
	}
	if len(f.called("instruction.direct")) != 0 {
		t.Fatal("an update submitted the draft")
	}
}

func TestRelayShowsTheSourceAndTheFullContentBeforeSending(t *testing.T) {
	m, f := newTestTower(t, 130, 40)
	f.replies["sa"] = []controller.ReplyRecord{{ReplyID: "r1", TaskRunID: "task-1", Epoch: 1, TaskState: controller.TaskCompletionPending,
		Content: "API 구현을 마쳤습니다.\n남은 일: 테스트", CapturedAt: time.Now().Format(time.RFC3339Nano)}}
	run(m, loadReplies(f, "c1", "sa")())
	key(m, tea.KeyTab)
	key(m, tea.KeyTab) // detail
	letter(m, 'm')
	key(m, tea.KeyDown) // B
	key(m, tea.KeyEnter)
	typeText(m, "이 내용으로 테스트를 써줘")
	key(m, tea.KeyF5)
	screen := ansi.Strip(m.Render())
	for _, want := range []string{"출처: A", "작업 task-1", "대상: B", "남은 일: 테스트", "이 내용으로 테스트를 써줘"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("relay confirmation lacks %q:\n%s", want, screen)
		}
	}
	if len(f.called("instruction.relay")) != 0 {
		t.Fatal("relayed before confirmation")
	}
	key(m, tea.KeyEnter)
	calls := f.called("instruction.relay")
	if len(calls) != 1 || calls[0].params["material_reply_id"] != "r1" || calls[0].params["target"].(map[string]any)["session_id"] != "sb" {
		t.Fatalf("relay %+v", calls)
	}
}

func TestPreviewIsReadOnlyWhenAsked(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	key(m, tea.KeyF2) // queue
	if len(f.called("session.preview")) != 0 {
		t.Fatal("preview read without asking")
	}
	key(m, tea.KeyF2) // preview
	if len(f.called("session.preview")) != 1 || !strings.Contains(ansi.Strip(m.Render()), "원래 화면") {
		t.Fatal("preview not shown on request")
	}
}

func TestQueueResolvesAnUnknownDelivery(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	key(m, tea.KeyTab)
	key(m, tea.KeyDown) // B
	key(m, tea.KeyTab)
	key(m, tea.KeyF2) // queue
	if !strings.Contains(ansi.Strip(m.Render()), "결과 불명") {
		t.Fatalf("unknown delivery not shown:\n%s", ansi.Strip(m.Render()))
	}
	letter(m, 'n')
	calls := f.called("instruction.resolve")
	if len(calls) != 1 || calls[0].params["resolution"] != "not_received" || calls[0].params["instruction_id"] != "ins-1" {
		t.Fatalf("resolve %+v", calls)
	}
}

func assertCursorOn(t *testing.T, m *Tower, marker string) {
	t.Helper()
	v := m.View()
	if v.Cursor == nil {
		t.Fatal("focused editor has no real terminal cursor")
	}
	for y, line := range strings.Split(ansi.Strip(v.Content), "\n") {
		if i := strings.Index(line, marker); i >= 0 {
			if x := lipgloss.Width(line[:i]); v.Cursor.X != x || v.Cursor.Y != y {
				t.Fatalf("cursor (%d,%d) is not at the edit position (%d,%d)", v.Cursor.X, v.Cursor.Y, x, y)
			}
			return
		}
	}
	t.Fatalf("edit position %q not on screen", marker)
}

func TestRealCursorFollowsKoreanWrappedAndScrolledInput(t *testing.T) {
	for _, size := range [][2]int{{130, 34}, {110, 24}, {96, 20}, {80, 24}, {50, 20}, {36, 17}} {
		for name, prefix := range map[string]string{"middle": "한글과 ab", "wrapped": strings.Repeat("한글abc ", 30),
			"scrolled": strings.Repeat("앞줄 한글\n", 20) + "끝줄 ab"} {
			t.Run(fmt.Sprintf("%dx%d/%s", size[0], size[1], name), func(t *testing.T) {
				m, _ := newTestTower(t, size[0], size[1])
				run(m, tea.PasteMsg{Content: prefix + "界tail"})
				for i := 0; i < 5; i++ {
					key(m, tea.KeyLeft)
				}
				assertCursorOn(t, m, "界")
				key(m, tea.KeyF1)
				if m.View().Cursor != nil {
					t.Fatal("cursor shown under the help overlay")
				}
				key(m, tea.KeyEscape)
				assertCursorOn(t, m, "界")
				for _, r := range [][2]int{{80, 24}, {36, 17}, size} {
					run(m, tea.WindowSizeMsg{Width: r[0], Height: r[1]})
					assertCursorOn(t, m, "界")
				}
				key(m, tea.KeyTab)
				if m.View().Cursor != nil {
					t.Fatal("cursor shown outside the editor")
				}
				key(m, tea.KeyTab)
				key(m, tea.KeyTab)
				assertCursorOn(t, m, "界")
			})
		}
	}
}

func TestPasteAndKoreanKeysNeverSubmit(t *testing.T) {
	m, f := newTestTower(t, 110, 30)
	run(m, tea.PasteMsg{Content: "!A 첫 줄\n둘째 줄\n"})
	key(m, tea.KeyEnter)
	typeText(m, "ㄴㄴ")
	if len(f.called("instruction.direct")) != 0 {
		t.Fatal("paste, Enter or Korean typing submitted")
	}
	ctrl(m, 'ㄴ') // Ctrl+S on a Korean layout
	if len(f.called("instruction.direct")) != 1 {
		t.Fatal("Ctrl+S on a Korean layout did not submit")
	}
}

func TestSmallScreensKeepTheDraft(t *testing.T) {
	m, _ := newTestTower(t, 110, 30)
	typeText(m, "작은 화면")
	run(m, tea.WindowSizeMsg{Width: 30, Height: 12})
	if !strings.Contains(m.Render(), "창을 조금 넓혀") || m.View().Cursor != nil {
		t.Fatal("small screen")
	}
	run(m, tea.WindowSizeMsg{Width: 60, Height: 20})
	if m.input.Value() != "작은 화면" {
		t.Fatal("draft lost on a small screen")
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "대상 A") || !strings.Contains(screen, "공유 OFF") {
		t.Fatalf("narrow screen hides target or policy:\n%s", screen)
	}
}

func TestSwitchingTowersKeepsEachTowersDraft(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	f.snap.Towers = append(f.snap.Towers, controller.TowerSummary{Controller: controller.Controller{ID: "c2", Name: "기술 조사"},
		Sessions: []controller.SessionSummary{{SessionID: "sc", Alias: "C", Provider: "antigravity", Epoch: 1}}})
	run(m, loadSnapshot(f)())
	typeText(m, "탑1 초안")
	key(m, tea.KeyF3)
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "기술 조사") || !strings.Contains(screen, "C  Antigravity") {
		t.Fatalf("list:\n%s", screen)
	}
	for i := 0; i < 4; i++ {
		key(m, tea.KeyDown) // B, header c2, C
	}
	key(m, tea.KeyEnter)
	saves := f.called("draft.save")
	if m.towerID != "c2" || m.selected != "sc" || m.input.Value() != "" || len(saves) == 0 ||
		saves[len(saves)-1].params["controller_id"] != "c1" || len(f.called("instruction.direct")) != 0 {
		t.Fatalf("switch: tower %s selected %s input %q saves %+v", m.towerID, m.selected, m.input.Value(), saves)
	}
	if loads := f.called("draft.load"); loads[len(loads)-1].params["controller_id"] != "c2" {
		t.Fatal("new tower's draft not loaded")
	}
}

func TestDraftKeepsItsCursor(t *testing.T) {
	m, f := newTestTower(t, 110, 30)
	run(m, tea.PasteMsg{Content: "첫 줄\n둘째 줄 끝"})
	key(m, tea.KeyUp)
	key(m, tea.KeyHome)
	key(m, tea.KeyRight) // after "첫"
	if got := m.cursorOffset(); got != 1 {
		t.Fatalf("offset %d", got)
	}
	again := NewTower(f, "c1", 110, 30)
	run(again, draftMsg{text: "첫 줄\n둘째 줄 끝", cursor: 6, found: true}) // after "첫 줄\n둘"
	if again.input.Line() != 1 || again.input.Column() != 2 || !again.restored {
		t.Fatalf("restored at line %d column %d", again.input.Line(), again.input.Column())
	}
}

func withMain(f *fakeBackend) {
	f.snap.Towers[0].MainProvider, f.snap.Towers[0].MainModel = "claude", "sonnet"
}

func TestPlainTextGoesToTheMainAndAProposalNeedsConfirmation(t *testing.T) {
	m, f := newTestTower(t, 130, 40)
	withMain(f)
	run(m, loadSnapshot(f)())
	typeText(m, "A가 끝나면 B에게 테스트 써 달라고 해")
	key(m, tea.KeyF5)
	asks := f.called("main.ask")
	if len(asks) != 1 || asks[0].params["text"] != "A가 끝나면 B에게 테스트 써 달라고 해" || len(f.called("instruction.direct")) != 0 {
		t.Fatalf("main.ask %+v", asks)
	}
	if !strings.Contains(ansi.Strip(m.Render()), "메인이 답하는 중") {
		t.Fatal("waiting for the main not shown")
	}
	now := time.Now().Format(time.RFC3339Nano)
	run(m, eventMsg{controller.Event{Seq: 20, ControllerID: "c1", Kind: "main.message", CreatedAt: now,
		Body: json.RawMessage(`{"role":"main","text":"B에게 보낼게요","proposal_id":"prp-1"}`)}})
	screen := ansi.Strip(m.Render())
	for _, want := range []string{"메인 제안", "B에 보내기", "A의 현재 작업 완료 후", "A 결과로 테스트를 작성해 줘", "아무것도 등록하지 않습니다"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("proposal lacks %q:\n%s", want, screen)
		}
	}
	if len(f.called("main.confirm")) != 0 {
		t.Fatal("registered before confirmation")
	}
	letter(m, 'n') // later
	key(m, tea.KeyF9)
	key(m, tea.KeyEnter)
	if c := f.called("main.confirm"); len(c) != 1 || c[0].params["proposal_id"] != "prp-1" {
		t.Fatalf("confirm %+v", c)
	}
	if !strings.Contains(strings.Join(m.entries, "\n"), "메인 · B에게 보낼게요") {
		t.Fatal("the main's words are not in the history")
	}
	typeText(m, "!A 직접은 그대로")
	key(m, tea.KeyF5)
	if len(f.called("instruction.direct")) != 1 {
		t.Fatal("!alias does not go directly with a main")
	}
}

func TestRejectingAProposalAndConfirmingCompletion(t *testing.T) {
	m, f := newTestTower(t, 130, 40)
	withMain(f)
	run(m, loadSnapshot(f)())
	run(m, loadProposal(f, "c1", "prp-2")())
	key(m, tea.KeyEscape)
	if r := f.called("main.reject"); len(r) != 1 || r[0].params["proposal_id"] != "prp-2" {
		t.Fatalf("reject %+v", r)
	}
	f.replies["sa"] = []controller.ReplyRecord{{ReplyID: "r1", TaskRunID: "task-1", TaskState: controller.TaskCompletionPending, Content: "끝",
		CapturedAt: time.Now().Format(time.RFC3339Nano)}, {ReplyID: "r0", TaskRunID: "task-0", TaskState: controller.TaskCompleted, Content: "예전"}}
	run(m, loadReplies(f, "c1", "sa")())
	key(m, tea.KeyTab)
	key(m, tea.KeyTab)
	letter(m, 'y')
	if c := f.called("task.confirm"); len(c) != 1 || c[0].params["task_run_id"] != "task-1" || c[0].params["reply_id"] != "r1" {
		t.Fatalf("task.confirm %+v", c)
	}
	key(m, tea.KeyDown)
	letter(m, 'y')
	if len(f.called("task.confirm")) != 1 || !m.noticeErr {
		t.Fatal("a completed task was confirmed again")
	}
}

func TestQueueEditsAPendingInstructionAndShowsItsDeliveries(t *testing.T) {
	m, f := newTestTower(t, 130, 40)
	f.snap.Instructions = append(f.snap.Instructions, controller.Instruction{ID: "ins-2", ControllerID: "c1", Origin: controller.OriginUserDirect,
		Target: controller.SessionRef{SessionID: "sb", Epoch: 1}, Condition: controller.Immediate, Body: "고칠 지시", Revision: 3, State: "registered"})
	run(m, loadSnapshot(f)())
	key(m, tea.KeyTab)
	key(m, tea.KeyDown) // B
	key(m, tea.KeyTab)
	key(m, tea.KeyF2) // queue
	key(m, tea.KeyDown)
	key(m, tea.KeyUp)
	if !strings.Contains(ansi.Strip(m.Render()), "전달 내역") || !strings.Contains(ansi.Strip(m.Render()), "결과 불명 · ") {
		t.Fatalf("attempts not shown:\n%s", ansi.Strip(m.Render()))
	}
	letter(m, 'e') // the unknown one cannot be edited
	if m.editing != nil || !m.noticeErr {
		t.Fatal("an unknown delivery became editable")
	}
	key(m, tea.KeyDown)
	letter(m, 'e')
	if m.editing == nil || m.input.Value() != "고칠 지시" {
		t.Fatalf("edit not started: %q", m.input.Value())
	}
	run(m, tea.KeyPressMsg{Code: tea.KeyEnd})
	typeText(m, " (보강)")
	key(m, tea.KeyF5)
	c := f.called("instruction.edit")
	if len(c) != 1 || c[0].params["body"] != "고칠 지시 (보강)" || c[0].params["revision"] != float64(3) || len(f.called("main.ask")) != 0 {
		t.Fatalf("edit %+v", c)
	}
}

func TestPauseAndSharingKeysAndWhatIsHeld(t *testing.T) {
	m, f := newTestTower(t, 140, 40)
	key(m, tea.KeyF4)
	if c := f.called("automation.pause"); len(c) != 1 {
		t.Fatalf("pause %+v", c)
	}
	f.snap.Towers[0].AutomationPaused, f.snap.Towers[0].PausedReason = true, "user"
	f.snap.Instructions = append(f.snap.Instructions, controller.Instruction{ID: "ins-r", ControllerID: "c1", Origin: controller.OriginUserRule,
		Target: controller.SessionRef{SessionID: "sb", Epoch: 1}, Condition: "after_response", Body: "규칙", State: "waiting_condition"},
		controller.Instruction{ID: "ins-x", ControllerID: "c1", Origin: controller.OriginAutonomous, Target: controller.SessionRef{SessionID: "sb", Epoch: 1},
			Condition: controller.Immediate, Body: "자율", State: "registered"})
	run(m, loadSnapshot(f)())
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "자동화 일시정지(user) · 기다림 2 · 전송 중 0 · 결과 불명 1") {
		t.Fatalf("paused header:\n%s", screen)
	}
	key(m, tea.KeyF4)
	if len(f.called("automation.resume")) != 1 {
		t.Fatal("resume")
	}
	key(m, tea.KeyF6)
	if c := f.called("sharing.set"); len(c) != 1 || c[0].params["enabled"] != true {
		t.Fatalf("sharing %+v", c)
	}
	key(m, tea.KeyTab)
	key(m, tea.KeyDown) // B
	key(m, tea.KeyTab)
	key(m, tea.KeyF2)
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "규칙 · 조건 대기") || !strings.Contains(screen, "자율 · 대기") || !strings.Contains(screen, "직접 · 결과 불명") {
		t.Fatalf("queue origins:\n%s", screen)
	}
}

func TestTheQueueShowsWhyAnInstructionIsHeldBack(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	key(m, tea.KeyTab)
	key(m, tea.KeyDown) // B
	key(m, tea.KeyTab)
	key(m, tea.KeyF2) // queue
	run(m, tickMsg(time.Now()))
	if len(f.called("queue.waiting")) == 0 {
		t.Fatal("the tick did not refresh the reasons")
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "보내지 않은 이유: target not") {
		t.Fatalf("reason not shown:\n%s", screen)
	}
}

// DC-48: a target nothing can be delivered to offers "copy and go" instead of failing; Enter copies the text and
// opens the list on this screen's client with the session selected (the real key press is replaced here).
func TestAnUndeliverableTargetOffersToCopyAndGo(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	m.Home = t.TempDir()
	f.fail["instruction.direct"] = &transport.Error{Code: "delivery_unavailable", Message: "B (antigravity): no verified local delivery"}
	var copied string
	var went struct{ socket, pane, home, session string }
	oldCopier, oldGoTo := Copier, goTo
	t.Cleanup(func() { Copier, goTo = oldCopier, oldGoTo })
	Copier = func(_ context.Context, text string) (string, error) { copied = text; return "테스트", nil }
	goTo = func(_ context.Context, socket, pane, home, session string) error {
		went.socket, went.pane, went.home, went.session = socket, pane, home, session
		return nil
	}
	t.Setenv("TMUX", "/tmp/fake-tmux-socket,1,0")
	t.Setenv("TMUX_PANE", "%9")
	typeText(m, "!B 이 글을 넘겨 줘")
	ctrl(m, 's')
	screen := ansi.Strip(m.Render())
	if m.overlay != overlayOffer || !strings.Contains(screen, "관제탑에서 보낼 수 없습니다") || !strings.Contains(screen, "no verified local delivery") {
		t.Fatalf("no offer:\n%s", screen)
	}
	key(m, tea.KeyEnter)
	if copied != "이 글을 넘겨 줘" || went.session != "sb" || went.pane != "%9" || went.socket != "/tmp/fake-tmux-socket" || went.home != m.Home {
		t.Fatalf("copied %q went %+v", copied, went)
	}
	if m.overlay != overlayNone || !strings.Contains(m.notice, "열린 목록에서 Enter로 B에 이동") || m.input.Value() != "" {
		t.Fatalf("after copy and go: overlay %v notice %q input %q", m.overlay, m.notice, m.input.Value())
	}
	// Esc keeps the text and sends nothing; c copies without opening the list.
	typeText(m, "!B 두 번째")
	ctrl(m, 's')
	key(m, tea.KeyEscape)
	if m.overlay != overlayNone || m.input.Value() != "!B 두 번째" {
		t.Fatalf("esc: %v %q", m.overlay, m.input.Value())
	}
	went.session = ""
	ctrl(m, 's')
	letter(m, 'c')
	if copied != "두 번째" || went.session != "" {
		t.Fatalf("copy only: %q %+v", copied, went)
	}
}
