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
	return controller.Snapshot{Seq: 5, Towers: []controller.TowerSummary{{Controller: controller.Controller{ID: "c1", Name: "로그인 기능", MainProvider: "codex"},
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
	for _, want := range []string{"로그인 기능", "메인 Codex", "공유 OFF", "자동화 실행", "A  Claude", "B  Codex", "권한 대기", "주의 1",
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
