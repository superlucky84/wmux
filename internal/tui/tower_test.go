package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

func init() {
	// Never mutate @wmux_tower or query the developer's live tmux pane during unit tests.
	tagPaneTower = func(string) {}
	currentPanePath = func() string { return "" }
}

type fakeCall struct {
	method string
	params map[string]any
}

// fakeBackend answers like the daemon from a snapshot the test controls, and records every request.
type fakeBackend struct {
	mu         sync.Mutex
	snap       controller.Snapshot
	replies    map[string][]controller.ReplyRecord
	candidates []inviteCandidate
	notify     *store.NotifySettings
	calls      []fakeCall
	fail       map[string]error
	// promoteAsks makes instruction.promote_preview return a reply that ends by asking the user.
	promoteAsks bool
}

func (f *fakeBackend) Call(ctx context.Context, method string, params, out any) error {
	data, _ := json.Marshal(params)
	var p map[string]any
	json.Unmarshal(data, &p)
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{method, p})
	snap, err := f.snap, f.fail[method]
	replies := f.replies[fmt.Sprint(p["session_id"])]
	candidates := f.candidates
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
	case "instruction.source":
		result = controller.ReplyRecord{ReplyID: "old-r", Content: "이전 답변 내용", TaskState: controller.TaskCompletionPending}
	case "replies.list":
		result = replies
	case "session.preview":
		result = map[string]any{"lines": []string{"$ 원래 화면", "› "}}
	case "draft.load":
		result = map[string]any{"found": false}
	case "usage.get":
		result = []UsageStatus{}
	case "session.locate":
		result = map[string]any{"server_key": "srv", "pane_id": "%7", "pane_pid": 700, "window_id": "@3", "tmux_session_id": "$2"}
	case "sessions.panes":
		result = map[string]string{"sa": "srv|%5", "sb": "srv|%7"}
	case "tower.create":
		str := func(k string) string {
			if v, ok := p[k].(string); ok {
				return v
			}
			return ""
		}
		result = controller.Controller{ID: "new", Name: str("name"), MainProvider: str("main_provider"), MainModel: str("main_model"), TmuxServer: str("tmux_server")}
	case "models.list":
		prov := fmt.Sprint(p["provider"])
		switch prov {
		case "antigravity":
			result = modelListResult{Provider: prov, Listed: true, Models: []modelChoice{{ID: "gemini-fixture"}}}
		case "claude":
			result = modelListResult{Provider: "claude", Login: "logged_in", Models: []modelChoice{{ID: "sonnet"}, {ID: "opus"}, {ID: "haiku"}}}
		case "codex":
			result = modelListResult{Provider: "codex", Listed: true, Login: "logged_in", Models: []modelChoice{{ID: "gpt-5.4"}, {ID: "gpt-5.4-mini"}}}
		default:
			result = modelListResult{Provider: prov, Login: "unknown"}
		}
	case "session.candidates":
		if candidates != nil {
			result = candidates
		} else {
			result = []inviteCandidate{{PaneID: "%1"}, {PaneID: "%5", Provider: "claude", JoinedSessionID: "sa"},
				{PaneID: "%8", Provider: "antigravity", CWD: "/tmp/agy", Binding: &controller.Binding{PaneID: "%8", AgentPID: 123}},
				{PaneID: "%9", Provider: "codex", CWD: "/tmp/codex"}}
		}
	case "session.invite":
		result = map[string]any{"session_id": "new-session", "epoch": 1, "pairing_code": "ABCD-EFGH"}
	case "session.launch":
		prov := fmt.Sprint(p["provider"])
		code := ""
		if prov == "codex" {
			code = "LAUNCH-CODE"
		}
		result = map[string]any{"session_id": "launched-1", "epoch": 1, "provider": prov, "pairing_code": code}
	case "session.resume", "session.restart":
		sid := fmt.Sprint(p["session_id"])
		code := ""
		for _, tw := range snap.Towers {
			for _, s := range tw.Sessions {
				if s.SessionID == sid && s.Provider == "codex" {
					code = "CONT-CODE"
				}
			}
		}
		result = map[string]any{"session_id": sid, "epoch": 2, "pairing_code": code}
	case "session.rename":
		result = map[string]any{"session_id": fmt.Sprint(p["session_id"]), "old_alias": "A", "alias": fmt.Sprint(p["alias"])}
	case "session.role":
		role := strings.Join(strings.Fields(fmt.Sprint(p["role"])), " ")
		if p["role"] == nil {
			role = ""
		}
		alias := "A"
		for _, tw := range snap.Towers {
			for _, s := range tw.Sessions {
				if s.SessionID == fmt.Sprint(p["session_id"]) {
					alias = s.Alias
				}
			}
		}
		result = map[string]any{"session_id": fmt.Sprint(p["session_id"]), "alias": alias, "role": role}
	case "tower.sort":
		result = map[string]any{"session_sort": fmt.Sprint(p["session_sort"])}
	case "session.move":
		idx := 0
		if v, ok := p["index"].(float64); ok {
			idx = int(v)
		}
		alias := "A"
		for _, tw := range snap.Towers {
			for _, s := range tw.Sessions {
				if s.SessionID == fmt.Sprint(p["session_id"]) {
					alias = s.Alias
				}
			}
		}
		result = map[string]any{"session_id": fmt.Sprint(p["session_id"]), "alias": alias, "index": idx}
	case "session.refresh":
		result = map[string]int{"refreshed": 2}
	case "instruction.direct", "instruction.rule", "instruction.relay":
		result = map[string]any{"instruction_id": "ins-9"}
	case "instruction.promote_preview":
		body := "구현을 마쳤습니다. 테스트 12개가 통과했습니다."
		if f.promoteAsks {
			body = "준비는 끝났습니다.\n\n배포까지 진행할까요?"
		}
		result = controller.PromotePreview{
			InstructionID: fmt.Sprint(p["instruction_id"]),
			ReplyID:       "r-last",
			CapturedAt:    "2026-12-22T07:29:12Z",
			FromAlias:     "A",
			ToAlias:       map[bool]string{false: "B"}[f.promoteAsks],
			Report:        f.promoteAsks,
			Asking:        f.promoteAsks,
			Body:          body,
			Bytes:         len(body),
		}
	case "instruction.promote_handoff":
		result = controller.PromoteResult{
			InstructionID:     fmt.Sprint(p["instruction_id"]),
			NextInstructionID: "ins-next-1",
			ReplyID:           "r-last",
			FromAlias:         "A",
			ToAlias:           "B",
		}
	case "main.read_replies":
		result = map[string]any{"enabled": p["enabled"]}
	case "automation.auto_complete":
		sec := controller.DefaultAutoCompleteAfterSec
		if v, ok := p["after_sec"].(float64); ok && v > 0 {
			sec = int(v)
		}
		result = map[string]any{"enabled": p["enabled"], "after_sec": sec}
	case "relay.status":
		f.mu.Lock()
		tw := f.snap.Towers[0]
		pct := tw.RelayThresholdPct
		if pct <= 0 {
			pct = controller.DefaultRelayThresholdPct
		}
		result = controller.RelayStatus{
			ControllerID: tw.ID,
			Config: controller.RelayConfig{
				AutoRelay:           tw.AutoRelay,
				ThresholdPct:        pct,
				DrainTimeoutSec:     controller.DefaultRelayDrainTimeoutSec,
				MaxHops:             controller.DefaultRelayMaxHops,
				MaxDurationMin:      controller.DefaultRelayMaxDurationMin,
				MaxFailures:         controller.DefaultRelayMaxFailures,
				HaltedReason:        tw.RelayHaltedReason,
				AutoPromote:         tw.AutoPromote,
				AutoPromoteAfterSec: controller.DefaultAutoPromoteAfterSec,
			},
			RecentRuns: []controller.RelayRun{},
		}
		f.mu.Unlock()
	case "relay.config":
		f.mu.Lock()
		if v, ok := p["auto_relay"].(bool); ok {
			f.snap.Towers[0].AutoRelay = v
		}
		if v, ok := p["auto_promote"].(bool); ok {
			f.snap.Towers[0].AutoPromote = v
		}
		if v, ok := p["threshold_pct"].(float64); ok && v > 0 {
			f.snap.Towers[0].RelayThresholdPct = int(v)
		}
		tw := f.snap.Towers[0]
		pct := tw.RelayThresholdPct
		if pct <= 0 {
			pct = controller.DefaultRelayThresholdPct
		}
		result = controller.RelayConfig{
			AutoRelay:           tw.AutoRelay,
			ThresholdPct:        pct,
			DrainTimeoutSec:     controller.DefaultRelayDrainTimeoutSec,
			MaxHops:             controller.DefaultRelayMaxHops,
			MaxDurationMin:      controller.DefaultRelayMaxDurationMin,
			MaxFailures:         controller.DefaultRelayMaxFailures,
			HaltedReason:        tw.RelayHaltedReason,
			AutoPromote:         tw.AutoPromote,
			AutoPromoteAfterSec: controller.DefaultAutoPromoteAfterSec,
		}
		f.mu.Unlock()
	case "relay.reset":
		f.mu.Lock()
		f.snap.Towers[0].RelayHaltedReason = ""
		f.mu.Unlock()
		result = map[string]any{"reset": true}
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
	case "notify.get":
		f.mu.Lock()
		if f.notify == nil {
			def := store.DefaultNotifySettings()
			f.notify = &def
		}
		result = *f.notify
		f.mu.Unlock()
	case "notify.set":
		var next store.NotifySettings
		if err := json.Unmarshal(data, &next); err != nil {
			return err
		}
		norm, err := store.NormalizeNotifySettings(next)
		if err != nil {
			return err
		}
		f.mu.Lock()
		f.notify = &norm
		f.mu.Unlock()
		result = norm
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

func TestTowerLetterShortcutsAndInvitePreserveTheDraft(t *testing.T) {
	m, f := newTestTower(t, 80, 24)
	typeText(m, "초안 i")
	key(m, tea.KeyLeft)
	draftCursor := m.cursorOffset()
	ctrl(m, 'g')
	key(m, tea.KeyEscape)
	if m.prefix || m.input.Value() != "초안 i" || len(f.called("session.candidates")) != 0 {
		t.Fatal("cancelling the prefix changed the draft or opened the invite")
	}
	ctrl(m, 'g')
	letter(m, '?')
	if m.overlay != overlayHelp || !strings.Contains(ansi.Strip(m.Render()), "세션 초대") {
		t.Fatal("the letter shortcut did not open help")
	}
	key(m, tea.KeyEscape)
	ctrl(m, 'g')
	letter(m, 't')
	if m.timing != "after_response" {
		t.Fatalf("timing %s", m.timing)
	}
	ctrl(m, 'g')
	letter(m, 'i')
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "%8  Antigravity") || strings.Contains(screen, "%5") || strings.Contains(screen, "%1") {
		t.Fatalf("invite candidates:\n%s", screen)
	}
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	if len(f.called("session.invite")) != 0 {
		t.Fatal("invited without an alias")
	}
	run(m, tea.PasteMsg{Content: "  G  "})
	f.fail["session.invite"] = fmt.Errorf("binding changed")
	key(m, tea.KeyEnter)
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "binding changed") || !strings.Contains(screen, "별칭    G") {
		t.Fatalf("invite error lost the alias:\n%s", screen)
	}
	delete(f.fail, "session.invite")
	key(m, tea.KeyEnter)
	calls := f.called("session.invite")
	if len(calls) != 2 || calls[1].params["controller_id"] != "c1" || calls[1].params["pane_id"] != "%8" ||
		calls[1].params["alias"] != "G" || calls[1].params["expected_binding"].(map[string]any)["agent_pid"] != float64(123) {
		t.Fatalf("invite requests %+v", calls)
	}
	if m.invite != nil || m.input.Value() != "초안 i" || m.cursorOffset() != draftCursor || len(f.called("instruction.direct")) != 0 {
		t.Fatal("Antigravity invite left a pairing dialog or changed the existing draft")
	}
	ctrl(m, 'g')
	letter(m, 'i')
	letter(m, 'j')
	key(m, tea.KeyEnter)
	letter(m, 'C')
	key(m, tea.KeyEnter)
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "%9의 Codex") || !strings.Contains(screen, "!wmux join --code ABCD-EFGH") {
		t.Fatalf("Codex pairing instructions:\n%s", screen)
	}
	key(m, tea.KeyEscape)
	if m.invite != nil || m.input.Value() != "초안 i" {
		t.Fatal("closing the pairing code changed the draft")
	}
}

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
	f.snap.Towers[0].Sessions[1].PairingPending = true
	run(m, loadSnapshot(f)())
	typeText(m, "!B 테스트를 작성해줘")
	key(m, tea.KeyF5)
	calls := f.called("instruction.direct")
	if len(calls) != 1 || calls[0].params["body"] != "테스트를 작성해줘" || calls[0].params["target"].(map[string]any)["session_id"] != "sb" {
		t.Fatalf("direct %+v", calls)
	}
	if m.input.Value() != "" || len(f.called("draft.delete")) == 0 {
		t.Fatalf("input not cleared after submit: %q", m.input.Value())
	}
	if !strings.Contains(m.notice, "지시를 등록했습니다") || !strings.Contains(m.notice, controller.PairingWaitReason) ||
		!strings.Contains(ansi.Strip(m.sessionList(24)), controller.PairingWaitReason) {
		t.Fatalf("registered instruction with unpaired target: %q", m.notice)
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

func TestSlashTimingShowsTheNewModeWithAMainAgent(t *testing.T) {
	m, f := newTestTower(t, 46, 24)
	f.snap.Towers[0].MainProvider = "codex"
	run(m, loadSnapshot(f)())

	for _, step := range []struct{ command, label string }{
		{"/timing", "응답 후"},
		{"/시점", "완료 후"},
		{"/timing", "지금"},
	} {
		typeText(m, step.command)
		key(m, tea.KeyEnter)
		screen := ansi.Strip(m.Render())
		if m.input.Value() != "" || !strings.Contains(screen, "전달 시점 "+step.label) {
			t.Fatalf("%s did not show the change to %s:\n%s", step.command, step.label, screen)
		}
		m.setNotice("", false)
		if !strings.Contains(ansi.Strip(m.heading()), "!지시 시점 "+step.label) {
			t.Fatalf("heading lost the current mode %s:\n%s", step.label, m.heading())
		}
	}
	if len(f.called("main.ask")) != 0 {
		t.Fatal("a timing command was sent to the main agent")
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

func TestQueueShowsAHandoffHeldForTheNextTurn(t *testing.T) {
	m, f := newTestTower(t, 220, 34)
	snap := f.snap
	for i := range snap.Instructions {
		if snap.Instructions[i].ID == "ins-1" {
			snap.Instructions[i].WaitReason = providers.HeldReason
		}
	}
	run(m, snapshotMsg{snap: snap})
	key(m, tea.KeyTab)
	key(m, tea.KeyDown) // B
	key(m, tea.KeyTab)
	key(m, tea.KeyF2) // queue
	screen := ansi.Strip(m.Render())
	if !strings.Contains(screen, "작업 후 처리 대기") || strings.Contains(screen, "보내지 않은 이유") {
		t.Fatalf("held handoff shown as a lost delivery:\n%s", screen)
	}
	letter(m, 'n')
	if len(f.called("instruction.resolve")) != 0 || !strings.Contains(m.notice, "보관 중") {
		t.Fatal("'not received' allowed on a handoff the CLI still holds")
	}
}

func TestMovingTheSelectionOverAFoldedDetailDoesNotMarkRepliesSeen(t *testing.T) {
	m, f := newTestTower(t, 160, 34)
	snap := f.snap
	snap.Towers[0].Sessions[1].Activity = controller.ActivityIdle
	snap.Towers[0].Sessions[1].UnreadReply = true
	snap.Towers[0].Sessions[1].LastReplyID = "r-b"
	run(m, snapshotMsg{snap: snap})
	key(m, tea.KeyEscape) // sessions
	key(m, tea.KeyDown)   // B
	if len(f.called("session.seen")) != 0 {
		t.Fatal("a reply was marked seen while the detail was folded")
	}
	letter(m, 'n') // the jump to the next new reply opens the detail and reads it
	if !m.detailShown() || len(f.called("session.seen")) != 1 {
		t.Fatalf("n did not open the reply: shown=%v seen=%d", m.detailShown(), len(f.called("session.seen")))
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
	run(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	run(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	ctrl(m, 'j')
	typeText(m, "ㄴㄴ")
	if len(f.called("instruction.direct")) != 0 {
		t.Fatal("paste, newline keys or Korean typing submitted")
	}
	if !strings.Contains(m.input.Value(), "둘째 줄\n\n\n\nㄴㄴ") {
		t.Fatalf("newline keys did not insert newlines: %q", m.input.Value())
	}
	ctrl(m, 'ㄴ') // Ctrl+S on a Korean layout
	if len(f.called("instruction.direct")) != 1 {
		t.Fatal("Ctrl+S on a Korean layout did not submit")
	}
	// Plain Enter submits from the input editor (DC-50).
	typeText(m, "!A 엔터 전송")
	key(m, tea.KeyEnter)
	if calls := f.called("instruction.direct"); len(calls) != 2 || calls[1].params["body"] != "엔터 전송" {
		t.Fatalf("plain Enter did not submit: %+v", calls)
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

// DC-48 / DC-50: a target nothing can be delivered to offers "copy and jump" instead of failing; Enter copies the
// text and jumps directly to that session's pane in 1 step (the real key press is replaced here).
func TestAnUndeliverableTargetOffersToCopyAndGo(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	m.Home = t.TempDir()
	f.fail["instruction.direct"] = &transport.Error{Code: "delivery_unavailable", Message: "B (antigravity): no verified local delivery"}
	var copied string
	var went struct{ socket, pane, home, target string }
	oldCopier, oldJumpTo := Copier, jumpTo
	t.Cleanup(func() { Copier, jumpTo = oldCopier, oldJumpTo })
	Copier = func(_ context.Context, text string) (string, error) { copied = text; return "테스트", nil }
	jumpTo = func(_ context.Context, socket, pane, home, target string) error {
		went.socket, went.pane, went.home, went.target = socket, pane, home, target
		return nil
	}
	t.Setenv("TMUX", "/tmp/fake-tmux-socket,1,0")
	t.Setenv("TMUX_PANE", "%9")
	typeText(m, "!B 이 글을 넘겨 줘")
	ctrl(m, 's')
	screen := ansi.Strip(m.Render())
	if m.overlay != overlayOffer || !strings.Contains(screen, "직접 보낼 수 없습니다") || !strings.Contains(screen, "no verified local delivery") {
		t.Fatalf("no offer:\n%s", screen)
	}
	key(m, tea.KeyEnter)
	if copied != "이 글을 넘겨 줘" || went.target != "session:sb" || went.pane != "%9" || went.socket != "/tmp/fake-tmux-socket" || went.home != m.Home {
		t.Fatalf("copied %q went %+v", copied, went)
	}
	if m.overlay != overlayNone || !strings.Contains(m.notice, "B의 원래 pane으로 바로 이동합니다") || m.input.Value() != "" {
		t.Fatalf("after copy and go: overlay %v notice %q input %q", m.overlay, m.notice, m.input.Value())
	}
	// Esc keeps the text and sends nothing; c copies without moving.
	typeText(m, "!B 두 번째")
	ctrl(m, 's')
	key(m, tea.KeyEscape)
	if m.overlay != overlayNone || m.input.Value() != "!B 두 번째" {
		t.Fatalf("esc: %v %q", m.overlay, m.input.Value())
	}
	went.target = ""
	ctrl(m, 's')
	letter(m, 'c')
	if copied != "두 번째" || went.target != "" {
		t.Fatalf("copy only: %q %+v", copied, went)
	}
}

func TestDirectJumpExcludeInvitePolishAndTimelineResolution(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	m.Home = t.TempDir()
	var jumped []string
	var copied string
	oldJump, oldCopy := jumpTo, Copier
	t.Cleanup(func() { jumpTo, Copier = oldJump, oldCopy })
	jumpTo = func(_ context.Context, socket, pane, home, target string) error {
		jumped = append(jumped, target)
		return nil
	}
	Copier = func(_ context.Context, text string) (string, error) { copied = text; return "테스트", nil }
	t.Setenv("TMUX", "/tmp/fake-tmux-socket,1,0")
	t.Setenv("TMUX_PANE", "%9")

	// 1) Ctrl+G, g jumps straight to the currently selected session (sa).
	ctrl(m, 'g')
	letter(m, 'g')
	if len(jumped) != 1 || jumped[0] != "session:sa" {
		t.Fatalf("Ctrl+G g jump: %v", jumped)
	}

	// 2) Focus sessions: '2' selects B, Enter jumps straight to B without submitting the input.
	typeText(m, "초안 유지")
	key(m, tea.KeyTab) // focusSessions
	letter(m, '2')
	if m.selected != "sb" {
		t.Fatalf("number shortcut did not select B: %s", m.selected)
	}
	key(m, tea.KeyEnter)
	if len(jumped) != 2 || jumped[1] != "session:sb" || len(f.called("instruction.direct")) != 0 || m.input.Value() != "초안 유지" {
		t.Fatalf("session Enter jump: jumped=%v directs=%d draft=%q", jumped, len(f.called("instruction.direct")), m.input.Value())
	}

	// 3) Exclude confirmation in sessions focus: Esc cancels, Enter removes immediately (exclude_first), e excludes only.
	letter(m, 'x')
	if m.overlay != overlayExclude || !strings.Contains(ansi.Strip(m.Render()), "삭제할까요") {
		t.Fatalf("exclude confirmation not shown: %v", m.overlay)
	}
	key(m, tea.KeyEscape)
	if m.overlay != overlayNone || len(f.called("session.remove")) != 0 || len(f.called("session.exclude")) != 0 {
		t.Fatal("cancelled exclude called session.remove or session.exclude")
	}
	letter(m, 'x')
	key(m, tea.KeyEnter)
	if calls := f.called("session.remove"); len(calls) != 1 || calls[0].params["exclude_first"] != true {
		t.Fatalf("exclude Enter should remove immediately: %+v", calls)
	}
	letter(m, 'x')
	letter(m, 'e')
	if calls := f.called("session.exclude"); len(calls) != 1 {
		t.Fatalf("exclude 'e' should keep excluded in list: %+v", calls)
	}

	// 4) Detail focus direct tab keys (1/2/3) and g jump, Esc back to input.
	key(m, tea.KeyTab) // focusDetail
	letter(m, '2')
	if m.detail != detailQueue {
		t.Fatalf("detail 2: %v", m.detail)
	}
	letter(m, '3')
	if m.detail != detailPreview {
		t.Fatalf("detail 3: %v", m.detail)
	}
	letter(m, '1')
	if m.detail != detailReplies {
		t.Fatalf("detail 1: %v", m.detail)
	}
	letter(m, 'g')
	if len(jumped) != 3 || jumped[2] != "session:sb" {
		t.Fatalf("detail g jump: %v", jumped)
	}
	key(m, tea.KeyEscape)
	if m.focus != focusInput {
		t.Fatalf("Esc from detail did not return to input: %v", m.focus)
	}

	// 5) List overlay (Ctrl+G, w): g on session row jumps directly.
	ctrl(m, 'g')
	letter(m, 'w')
	letter(m, 'g')
	if m.overlay != overlayNone || len(jumped) != 4 || jumped[3] != "session:sb" {
		t.Fatalf("list overlay g jump: overlay=%v jumped=%v", m.overlay, jumped)
	}

	// 6) Invite: Tab fills suggested alias; Codex pairing screen supports c (copy) and g (copy+jump).
	ctrl(m, 'g')
	letter(m, 'i')
	letter(m, 'j') // %9 codex (/tmp/codex)
	key(m, tea.KeyEnter)
	key(m, tea.KeyTab) // fill suggested alias "codex"
	key(m, tea.KeyEnter)
	if m.invite == nil || m.invite.pairingCode != "ABCD-EFGH" {
		t.Fatalf("codex pairing not opened: %+v", m.invite)
	}
	letter(m, 'c')
	if copied != "!wmux join --code ABCD-EFGH" {
		t.Fatalf("pairing copy: %q", copied)
	}
	letter(m, 'g')
	if m.invite != nil || len(jumped) != 5 || jumped[4] != "session:new-session" {
		t.Fatalf("pairing g jump: invite=%v jumped=%v", m.invite, jumped)
	}
}

func TestTimelineShowsSentBodyReplyPreviewAndResolvesLateSnapshot(t *testing.T) {
	f := &fakeBackend{snap: towerSnapshot(1), replies: map[string][]controller.ReplyRecord{
		"sa": {{ReplyID: "rep-1", TaskRunID: "run-1", Epoch: 1, TaskState: controller.TaskCompletionPending,
			Content: "네, 잘 들립니다!\n두 번째 줄 답변입니다.", CapturedAt: time.Now().Format(time.RFC3339Nano)}},
	}, fail: map[string]error{}}
	f.snap.Instructions = append(f.snap.Instructions, controller.Instruction{
		ID: "ins-hi", ControllerID: "c1", Origin: controller.OriginUserDirect,
		Target: controller.SessionRef{SessionID: "sa", Epoch: 1}, Condition: controller.Immediate, Body: "내말 들려?", State: "accepted",
	})
	m := NewTower(f, "c1", 130, 34)
	now := time.Now().Format(time.RFC3339Nano)
	// Deliver history BEFORE snapshot (reproduces the startup race condition).
	run(m, historyMsg{events: []controller.Event{
		{Seq: 1, ControllerID: "c1", Kind: "instruction.registered", Subject: "ins-hi", CreatedAt: now,
			Body: json.RawMessage(`{"instruction_id":"ins-hi","target":{"session_id":"sa","epoch":1},"condition":"immediate"}`)},
		{Seq: 2, ControllerID: "c1", Kind: "task.started", Subject: "run-1", CreatedAt: now,
			Body: json.RawMessage(`{"task_run_id":"run-1","session":{"session_id":"sa","epoch":1}}`)},
		{Seq: 3, ControllerID: "c1", Kind: "task.response_ready", Subject: "run-1", CreatedAt: now,
			Body: json.RawMessage(`{"task_run_id":"run-1","reply_id":"rep-1"}`)},
	}})
	// Now snapshot arrives (and triggers loading replies for sessions).
	run(m, loadSnapshot(f)())
	screen := ansi.Strip(m.Render())
	for _, want := range []string{"→ A에게 지시 (지금): \"내말 들려?\"", "A 응답 종료 · 답변 저장", "│ 네, 잘 들립니다!", "│ 두 번째 줄 답변입니다."} {
		if !strings.Contains(screen, want) {
			t.Fatalf("timeline lacks %q:\n%s", want, screen)
		}
	}
}

func TestSimplifiedShortcutsPaletteSlashCommandsAndEscToggle(t *testing.T) {
	origJump := jumpTo
	t.Cleanup(func() { jumpTo = origJump })
	t.Setenv("TMUX", "/tmp/tmux-1000/default,1,0")
	t.Setenv("TMUX_PANE", "%1")
	var jumped []string
	jumpTo = func(_ context.Context, _, _, _, target string) error {
		jumped = append(jumped, target)
		return nil
	}

	m, f := newTestTower(t, 130, 34)
	m.Home = t.TempDir()

	// Keep a draft while using single-stroke Ctrl shortcuts.
	typeText(m, "작성 중인 초안")
	ctrl(m, 'o')
	if len(jumped) != 1 || jumped[0] != "session:sa" || m.input.Value() != "작성 중인 초안" {
		t.Fatalf("Ctrl+O jump=%v draft=%q", jumped, m.input.Value())
	}

	ctrl(m, 'l')
	if m.overlay != overlayList {
		t.Fatalf("Ctrl+L did not open list: %v", m.overlay)
	}
	ctrl(m, 'l')
	if m.overlay != overlayNone {
		t.Fatalf("second Ctrl+L did not close list: %v", m.overlay)
	}

	ctrl(m, 'n')
	if m.invite == nil {
		t.Fatal("Ctrl+N did not open invite")
	}
	key(m, tea.KeyEscape)
	if m.invite != nil || m.input.Value() != "작성 중인 초안" {
		t.Fatalf("invite close lost draft: %q", m.input.Value())
	}

	// Command palette (Ctrl+K): filter and execute sharing toggle while preserving draft.
	ctrl(m, 'k')
	if m.overlay != overlayPalette || !strings.Contains(ansi.Strip(m.Render()), "명령 팔레트") {
		t.Fatalf("Ctrl+K did not open palette: %v", m.overlay)
	}
	typeText(m, "공유")
	if items := m.filteredPalette(); len(items) != 1 || items[0].action != "sharing" {
		t.Fatalf("palette filter '공유': %+v", items)
	}
	key(m, tea.KeyEnter)
	if m.overlay != overlayNone || len(f.called("sharing.set")) != 1 || m.input.Value() != "작성 중인 초안" {
		t.Fatalf("palette execute failed: overlay=%v calls=%d draft=%q", m.overlay, len(f.called("sharing.set")), m.input.Value())
	}

	// Esc toggles input <-> sessions while preserving draft.
	key(m, tea.KeyEscape)
	if m.focus != focusSessions || m.input.Value() != "작성 중인 초안" {
		t.Fatalf("Esc from input did not enter focusSessions: focus=%v draft=%q", m.focus, m.input.Value())
	}
	key(m, tea.KeyEscape)
	if m.focus != focusInput || m.input.Value() != "작성 중인 초안" {
		t.Fatalf("Esc from sessions did not return to input: focus=%v draft=%q", m.focus, m.input.Value())
	}

	// Slash commands: /go B jumps straight to B; /pause toggles automation; unknown shows error; !A /compact goes to session.
	m.input.Reset()
	typeText(m, "/go B")
	if !strings.Contains(ansi.Strip(m.Render()), "/go pane이동") {
		t.Fatalf("live slash hint missing:\n%s", ansi.Strip(m.Render()))
	}
	key(m, tea.KeyEnter)
	if len(jumped) != 2 || jumped[1] != "session:sb" || m.input.Value() != "" {
		t.Fatalf("/go B jump=%v input=%q", jumped, m.input.Value())
	}

	typeText(m, "/pause")
	key(m, tea.KeyEnter)
	if len(f.called("automation.pause")) != 1 || m.input.Value() != "" {
		t.Fatalf("/pause calls=%d input=%q", len(f.called("automation.pause")), m.input.Value())
	}

	typeText(m, "/unknowncmd")
	key(m, tea.KeyEnter)
	if !m.noticeErr || len(f.called("instruction.direct")) != 0 {
		t.Fatalf("unknown slash command sent or did not warn: err=%v calls=%d", m.noticeErr, len(f.called("instruction.direct")))
	}

	m.input.Reset()
	typeText(m, "!A /compact")
	key(m, tea.KeyEnter)
	if calls := f.called("instruction.direct"); len(calls) != 1 || calls[0].params["body"] != "/compact" {
		t.Fatalf("!A /compact should pass through to session A: %+v", calls)
	}
}

func TestKoreanShortcutsWorkAcrossTowerWithoutBreakingTextInput(t *testing.T) {
	origJump := jumpTo
	t.Cleanup(func() { jumpTo = origJump })
	t.Setenv("TMUX", "/tmp/tmux-1000/default,1,0")
	t.Setenv("TMUX_PANE", "%1")
	var jumped []string
	jumpTo = func(_ context.Context, _, _, _, target string) error {
		jumped = append(jumped, target)
		return nil
	}

	m, _ := newTestTower(t, 130, 34)
	m.Home = t.TempDir()

	// Korean typing in input box works normally and is not intercepted as shortcuts.
	typeText(m, "한글 초안")
	if m.input.Value() != "한글 초안" {
		t.Fatalf("Korean input broken: %q", m.input.Value())
	}

	// Single-stroke Ctrl keys on Korean keyboard layout (Ctrl+ㅏ=K, Ctrl+ㅐ=O, Ctrl+ㅜ=N, Ctrl+ㅣ=L).
	ctrl(m, 'ㅏ')
	if m.overlay != overlayPalette {
		t.Fatalf("Ctrl+ㅏ (Ctrl+K) did not open palette: %v", m.overlay)
	}
	ctrl(m, 'ㅏ')
	if m.overlay != overlayNone {
		t.Fatalf("second Ctrl+ㅏ did not close palette: %v", m.overlay)
	}
	ctrl(m, 'ㅐ')
	if len(jumped) != 1 || jumped[0] != "session:sa" {
		t.Fatalf("Ctrl+ㅐ (Ctrl+O) jump=%v", jumped)
	}
	ctrl(m, 'ㅜ')
	if m.invite == nil {
		t.Fatal("Ctrl+ㅜ (Ctrl+N) did not open invite")
	}
	letter(m, 'ㅂ') // Korean 'q' closes invite
	if m.invite != nil {
		t.Fatal("Korean 'ㅂ' (q) did not close invite")
	}
	ctrl(m, 'ㅣ')
	if m.overlay != overlayList {
		t.Fatalf("Ctrl+ㅣ (Ctrl+L) did not open list: %v", m.overlay)
	}
	letter(m, 'ㅂ') // Korean 'q' closes list
	if m.overlay != overlayNone {
		t.Fatalf("Korean 'ㅂ' (q) did not close list: %v", m.overlay)
	}

	// Esc -> focusSessions: Korean single-letter keys (ㅓ=j, ㅎ=g, ㅌ=x, ㅜ=n, ㅑ=i).
	key(m, tea.KeyEscape)
	if m.focus != focusSessions {
		t.Fatalf("Esc focus=%v", m.focus)
	}
	letter(m, 'ㅓ') // j -> B
	if m.selected != "sb" {
		t.Fatalf("Korean 'ㅓ' (j) did not select B: %s", m.selected)
	}
	letter(m, 'ㅎ') // g -> jump to B
	if len(jumped) != 2 || jumped[1] != "session:sb" {
		t.Fatalf("Korean 'ㅎ' (g) jump=%v", jumped)
	}
	letter(m, 'ㅌ') // x -> exclude confirm
	if m.overlay != overlayExclude {
		t.Fatalf("Korean 'ㅌ' (x) did not open exclude: %v", m.overlay)
	}
	letter(m, 'ㅜ') // n -> cancel exclude
	if m.overlay != overlayNone {
		t.Fatalf("Korean 'ㅜ' (n) did not cancel exclude: %v", m.overlay)
	}
	if m.input.Value() != "한글 초안" {
		t.Fatalf("Korean shortcuts modified draft: %q", m.input.Value())
	}

	// Return to input and verify Korean jamo slash command (/ㅎ A).
	key(m, tea.KeyEscape)
	m.input.Reset()
	typeText(m, "/ㅎ A")
	key(m, tea.KeyEnter)
	if len(jumped) != 3 || jumped[2] != "session:sa" || m.input.Value() != "" {
		t.Fatalf("Korean slash /ㅎ A failed: jumped=%v input=%q", jumped, m.input.Value())
	}
}

func TestTowerRemovesExcludedSessionAndDeletesTower(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	m.Home = t.TempDir()
	os.Chmod(m.Home, 0o700)
	f.snap.Towers = append(f.snap.Towers, controller.TowerSummary{
		Controller: controller.Controller{ID: "c2", Name: "남은 탑"},
		Sessions:   []controller.SessionSummary{{SessionID: "sc", Alias: "C", Provider: "codex", Epoch: 1}},
	})
	run(m, loadSnapshot(f)())
	SaveLastTower(m.Home, "c1")

	// 1) Active session A: Esc -> x opens exclude confirm; Enter (or d) excludes & removes in 1 step.
	key(m, tea.KeyEscape) // focusSessions
	letter(m, 'x')
	if m.overlay != overlayExclude || !strings.Contains(ansi.Strip(m.Render()), "Enter/y 제외 후 삭제") {
		t.Fatalf("exclude overlay missing 1-step delete hint:\n%s", ansi.Strip(m.Render()))
	}
	letter(m, 'd')
	if calls := f.called("session.remove"); len(calls) != 1 || calls[0].params["exclude_first"] != true || calls[0].params["session_id"] != "sa" {
		t.Fatalf("1-step exclude+remove calls: %+v", calls)
	}

	// 2) Already-excluded session B (Epoch=0): x -> Enter removes from list.
	f.snap.Towers[0].Sessions[1].Epoch = 0
	run(m, loadSnapshot(f)())
	letter(m, 'j') // select B
	letter(m, 'x')
	if m.overlay != overlayExclude || !strings.Contains(ansi.Strip(m.Render()), "완전히 삭제할까요") {
		t.Fatalf("excluded session remove confirm not shown:\n%s", ansi.Strip(m.Render()))
	}
	key(m, tea.KeyEnter)
	if calls := f.called("session.remove"); len(calls) != 2 || calls[1].params["session_id"] != "sb" {
		t.Fatalf("excluded session remove calls: %+v", calls)
	}

	// 3) Slash command /delete-tower deletes current tower c1 and switches smoothly to remaining tower c2.
	key(m, tea.KeyEscape) // back to focusInput
	typeText(m, "/delete-tower")
	key(m, tea.KeyEnter)
	if m.overlay != overlayDeleteTower || !strings.Contains(ansi.Strip(m.Render()), "관제탑 삭제 확인") {
		t.Fatalf("delete tower overlay not opened: %v", m.overlay)
	}
	// Remove c1 from fake snapshot before confirming so follow-up snapshot load reflects deletion.
	f.snap.Towers = f.snap.Towers[1:]
	key(m, tea.KeyEnter)
	if calls := f.called("tower.delete"); len(calls) != 1 || calls[0].params["controller_id"] != "c1" {
		t.Fatalf("tower.delete calls: %+v", calls)
	}
	if m.towerID != "c2" || LoadLastTower(m.Home) != "c2" {
		t.Fatalf("did not switch to remaining tower c2: tower=%q last=%q", m.towerID, LoadLastTower(m.Home))
	}
}

func TestConversationFirstLayoutOrdersSessionsLogDetailAndFoldsDetail(t *testing.T) {
	m, f := newTestTower(t, 160, 34)
	f.replies["sa"] = []controller.ReplyRecord{{
		ReplyID:    "r1",
		TaskRunID:  "task-1",
		Epoch:      1,
		TaskState:  controller.TaskCompletionPending,
		Content:    "Antigravity 상태 추적과 Codex 자동 매칭 구현을 완료했습니다.\n모든 단위 테스트가 통과했습니다.",
		CapturedAt: time.Now().Format(time.RFC3339Nano),
	}}
	run(m, loadReplies(f, "c1", "sa")())

	// Folded by default: the activity log takes everything beside the session list.
	if !m.detailHidden {
		t.Fatal("detail column should start folded")
	}
	sessW, _, histW := m.columnWidths()
	if sessW < 32 || histW < 100 {
		t.Fatalf("expected a wide session list and a log filling the rest, got sess=%d hist=%d", sessW, histW)
	}
	if screen := ansi.Strip(m.Render()); strings.Contains(screen, "[답변]") || !strings.Contains(screen, "Ctrl+D 상세 펴기") {
		t.Fatalf("folded detail still shown:\n%s", screen)
	}

	// Ctrl+D unfolds it to the right of the activity log; the log stays the widest column.
	ctrl(m, 'd')
	sessW, detailW, histW := m.columnWidths()
	if m.detailHidden || histW <= detailW {
		t.Fatalf("expected the log (%d) wider than the detail (%d) once unfolded (sess=%d)", histW, detailW, sessW)
	}
	screen := ansi.Strip(m.Render())
	found := false
	for _, line := range strings.Split(screen, "\n") {
		if strings.Contains(line, "활동 로그") && strings.Contains(line, "[답변]") {
			found = true
			if strings.Index(line, "세션") > strings.Index(line, "활동 로그") || strings.Index(line, "[답변]") < strings.Index(line, "활동 로그") {
				t.Fatalf("expected sessions · activity log · detail order:\n%s", line)
			}
		}
	}
	if !found {
		t.Fatalf("did not find column header row with both detail and activity log:\n%s", screen)
	}

	// Ctrl+D folds it again; Tab onto a folded detail peeks at it and leaving folds it back.
	ctrl(m, 'd')
	if !m.detailHidden || m.focus != focusInput {
		t.Fatalf("Ctrl+D should fold the detail, hidden=%v focus=%v", m.detailHidden, m.focus)
	}
	key(m, tea.KeyTab)
	key(m, tea.KeyTab)
	if m.focus != focusDetail || !strings.Contains(ansi.Strip(m.Render()), "[답변]") {
		t.Fatalf("focusing a folded detail should show it, focus=%v", m.focus)
	}
	ctrl(m, 'd')
	if m.focus != focusInput || strings.Contains(ansi.Strip(m.Render()), "[답변]") {
		t.Fatalf("Ctrl+D on a peeked detail should fold it and return to the input, focus=%v", m.focus)
	}
	key(m, tea.KeyTab)
	key(m, tea.KeyTab)
	key(m, tea.KeyTab)
	if m.focus != focusInput || strings.Contains(ansi.Strip(m.Render()), "[답변]") {
		t.Fatalf("leaving a peeked detail should fold it back, focus=%v", m.focus)
	}
}

func TestInputStartsAsOneLineAndGrowsWithNewlines(t *testing.T) {
	m, _ := newTestTower(t, 130, 34)
	if h := m.input.Height(); h != 1 {
		t.Fatalf("empty input should be one line, got %d", h)
	}
	typeText(m, "첫 줄")
	run(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	typeText(m, "둘째 줄")
	if h := m.input.Height(); h != 2 {
		t.Fatalf("input should grow to two lines, got %d", h)
	}
	if prompts := strings.Count(ansi.Strip(m.input.View()), "›"); prompts != 1 {
		t.Fatalf("only the first line should carry the prompt, got %d", prompts)
	}
}

func TestProviderLabelsHaveTheirOwnColors(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range []string{"claude", "codex", "antigravity"} {
		tag := providerTag(p)
		if ansi.Strip(tag) != providerLabel(p) || tag == providerLabel(p) || seen[tag] {
			t.Fatalf("provider %s tag not distinctly colored: %q", p, tag)
		}
		seen[tag] = true
	}
}

func TestBatchInviteSelectsMultipleAndHandlesFallbackPairing(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	ctrl(m, 'n')
	if m.invite == nil || len(m.invite.candidates) != 2 {
		t.Fatalf("expected 2 invite candidates, got %+v", m.invite)
	}
	// Press 'a' to select all candidates (%8 Antigravity and %9 Codex).
	letter(m, 'a')
	if m.invite.selectedCount() != 2 {
		t.Fatalf("expected 2 selected after 'a', got %d", m.invite.selectedCount())
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "2개 선택됨") || !strings.Contains(screen, "[x] %8") || !strings.Contains(screen, "[x] %9") {
		t.Fatalf("batch invite UI missing checkboxes:\n%s", screen)
	}
	// Press Enter to batch-invite both with auto-generated unique aliases.
	key(m, tea.KeyEnter)
	calls := f.called("session.invite")
	if len(calls) != 2 {
		t.Fatalf("expected 2 session.invite calls, got %d: %+v", len(calls), calls)
	}
	if calls[0].params["pane_id"] != "%8" || calls[0].params["alias"] != "agy" ||
		calls[1].params["pane_id"] != "%9" || calls[1].params["alias"] != "codex" {
		t.Fatalf("unexpected batch invite params: %+v", calls)
	}
	// fakeBackend returns pairing_code "ABCD-EFGH", so Codex shows in pairings summary while Antigravity succeeded directly.
	if m.invite == nil || len(m.invite.pairings) != 1 || m.invite.pairings[0].paneID != "%9" {
		t.Fatalf("expected 1 codex fallback pairing, got %+v", m.invite)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "!wmux join --code ABCD-EFGH") {
		t.Fatalf("batch pairing fallback screen:\n%s", screen)
	}
	key(m, tea.KeyEscape)
	if m.invite != nil {
		t.Fatal("Esc did not close batch pairing summary")
	}

	// Also verify Space toggles a single item and advances cursor.
	ctrl(m, 'n')
	run(m, tea.KeyPressMsg{Code: tea.KeySpace})
	if m.invite.selectedCount() != 1 || !m.invite.selected["%8"] || m.invite.index != 1 {
		t.Fatalf("Space toggle failed: count=%d selected=%v index=%d", m.invite.selectedCount(), m.invite.selected, m.invite.index)
	}
}

func TestSessionRenameViaModalAndSlashCommand(t *testing.T) {
	m, f := newTestTower(t, 130, 34)

	// Open rename modal from focusSessions using 'r'.
	key(m, tea.KeyEscape)
	if m.focus != focusSessions {
		t.Fatalf("expected focusSessions, got %v", m.focus)
	}
	letter(m, 'r')
	if m.rename == nil || m.rename.sessionID != "sa" || m.rename.input.Value() != "A" {
		t.Fatalf("r did not open rename modal prefilled with A: %+v", m.rename)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "세션 이름 변경") {
		t.Fatalf("rename overlay not rendered:\n%s", screen)
	}
	// Whitespace alias is rejected inside the modal without calling the daemon.
	typeText(m, " bad")
	key(m, tea.KeyEnter)
	if m.rename == nil || m.rename.err == "" || len(f.called("session.rename")) != 0 {
		t.Fatalf("whitespace alias should fail locally: rename=%+v calls=%d", m.rename, len(f.called("session.rename")))
	}
	// Replace with valid alias and submit.
	ctrl(m, 'u')
	typeText(m, "프론트")
	key(m, tea.KeyEnter)
	calls := f.called("session.rename")
	if len(calls) != 1 || calls[0].params["session_id"] != "sa" || calls[0].params["alias"] != "프론트" || m.rename != nil {
		t.Fatalf("modal rename failed: calls=%+v rename=%+v", calls, m.rename)
	}

	// Return to input and rename via slash commands: /rename <new> and /rename <old> <new>.
	key(m, tea.KeyEscape)
	typeText(m, "/rename api")
	key(m, tea.KeyEnter)
	calls = f.called("session.rename")
	if len(calls) != 2 || calls[1].params["session_id"] != "sa" || calls[1].params["alias"] != "api" || m.input.Value() != "" {
		t.Fatalf("/rename api failed: calls=%+v input=%q", calls, m.input.Value())
	}

	typeText(m, "/rename B worker")
	key(m, tea.KeyEnter)
	calls = f.called("session.rename")
	if len(calls) != 3 || calls[2].params["session_id"] != "sb" || calls[2].params["alias"] != "worker" {
		t.Fatalf("/rename B worker failed: calls=%+v", calls)
	}

	// Force-refresh via /refresh slash command and Shift+R in focusSessions.
	typeText(m, "/refresh")
	key(m, tea.KeyEnter)
	if len(f.called("session.refresh")) != 1 || m.input.Value() != "" {
		t.Fatalf("/refresh calls=%d input=%q", len(f.called("session.refresh")), m.input.Value())
	}
	key(m, tea.KeyEscape)
	run(m, tea.KeyPressMsg{Code: 'R', Mod: tea.ModShift, Text: "R"})
	if len(f.called("session.refresh")) != 2 {
		t.Fatalf("Shift+R in focusSessions calls=%d, want 2", len(f.called("session.refresh")))
	}
}

func TestBangNumberAndDoubleBangDirectTargeting(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	// Configure a main agent so plain text goes to main, verifying !N and !! bypass main cleanly.
	m.tower.MainProvider = "claude"
	m.tower.MainModel = "sonnet"

	// 1) !2 resolves to 2nd session (B / sb) and shows live resolved preview in heading.
	typeText(m, "!2 상태 알려줘")
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "대상 !2 → B (Codex)") {
		t.Fatalf("expected live !2 -> B preview in heading:\n%s", screen)
	}
	key(m, tea.KeyEnter)
	calls := f.called("instruction.direct")
	if len(calls) != 1 || calls[0].params["body"] != "상태 알려줘" || len(f.called("main.ask")) != 0 {
		t.Fatalf("!2 submit failed: direct=%+v main=%d", calls, len(f.called("main.ask")))
	}
	targetMap, _ := calls[0].params["target"].(map[string]any)
	if targetMap["session_id"] != "sb" {
		t.Fatalf("!2 targeted %v, want sb", targetMap)
	}

	// 2) !! sends directly to currently selected session (sa / A) even when main agent is enabled.
	typeText(m, "!! 바로 확인")
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "대상 !! → A (Claude)") {
		t.Fatalf("expected live !! -> A preview in heading:\n%s", screen)
	}
	key(m, tea.KeyEnter)
	calls = f.called("instruction.direct")
	if len(calls) != 2 || calls[1].params["body"] != "바로 확인" || len(f.called("main.ask")) != 0 {
		t.Fatalf("!! submit failed: direct=%+v main=%d", calls, len(f.called("main.ask")))
	}
	targetMap, _ = calls[1].params["target"].(map[string]any)
	if targetMap["session_id"] != "sa" {
		t.Fatalf("!! targeted %v, want sa", targetMap)
	}

	// 3) Out-of-range number shows warning preview and refuses to send.
	typeText(m, "!9 없는 세션")
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "대상 !9 (세션 없음)") {
		t.Fatalf("expected missing target preview for !9:\n%s", screen)
	}
	key(m, tea.KeyEnter)
	if !m.noticeErr || len(f.called("instruction.direct")) != 2 {
		t.Fatalf("!9 should not send: noticeErr=%v calls=%d", m.noticeErr, len(f.called("instruction.direct")))
	}
	m.input.Reset()

	// 4) Slash commands also resolve 1-based numbers (/rename 2 worker).
	typeText(m, "/rename 2 worker")
	key(m, tea.KeyEnter)
	if rcalls := f.called("session.rename"); len(rcalls) != 1 || rcalls[0].params["session_id"] != "sb" || rcalls[0].params["alias"] != "worker" {
		t.Fatalf("/rename 2 worker failed: %+v", rcalls)
	}

	// 5) Exact alias match takes priority over 1-based list position (session #1 literally named "2").
	m.tower.Sessions[0].Alias = "2"
	got, ok := m.byAlias("2")
	if !ok || got.SessionID != "sa" {
		t.Fatalf("exact alias '2' should win over position 2: got=%+v ok=%v", got, ok)
	}

	// 6) Multiline body after !1 works cleanly.
	s, body, problem := m.target("!1\n첫째 줄\n둘째 줄")
	if problem != "" || s.SessionID != "sa" || body != "첫째 줄\n둘째 줄" {
		t.Fatalf("multiline !1 target: s=%+v body=%q problem=%q", s, body, problem)
	}
}

func TestInviteShowsOtherTowerPanesAndTransfersSafely(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	f.candidates = []inviteCandidate{
		{PaneID: "%5", Provider: "claude", CWD: "/tmp/cur", JoinedSessionID: "sa", JoinedControllerID: "c1", JoinedTowerName: "로그인 기능", JoinedAlias: "A"},
		{PaneID: "%12", Provider: "codex", CWD: "/tmp/other", JoinedSessionID: "s_other", JoinedControllerID: "c2", JoinedTowerName: "다른탑", JoinedAlias: "worker", JoinedPendingCount: 2},
		{PaneID: "%8", Provider: "antigravity", CWD: "/tmp/agy"},
	}

	ctrl(m, 'n')
	if m.invite == nil || len(m.invite.candidates) != 2 {
		t.Fatalf("expected 1 unjoined + 1 other-tower candidate (same-tower hidden), got %+v", m.invite)
	}
	// Unjoined pane comes first, other-tower pane second.
	if m.invite.candidates[0].PaneID != "%8" || m.invite.candidates[1].PaneID != "%12" {
		t.Fatalf("unexpected candidate order: %+v", m.invite.candidates)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "[다른 탑: 다른탑 · worker]") {
		t.Fatalf("missing other-tower badge:\n%s", screen)
	}

	// 'a' (select all) must select ONLY unjoined panes and never auto-grab other-tower panes.
	letter(m, 'a')
	if !m.invite.selected["%8"] || m.invite.selected["%12"] {
		t.Fatalf("'a' should select only unjoined panes: selected=%v", m.invite.selected)
	}
	letter(m, 'a') // toggle off
	if m.invite.selectedCount() != 0 {
		t.Fatalf("second 'a' should clear unjoined selection: selected=%v", m.invite.selected)
	}

	// Navigate to other-tower pane (%12) and press Enter -> warning banner + Tab suggests old alias + sends transfer:true.
	key(m, tea.KeyDown)
	key(m, tea.KeyEnter)
	if m.invite.alias == nil || m.invite.suggested != "worker" {
		t.Fatalf("expected alias prompt suggesting 'worker', got alias=%v suggested=%q", m.invite.alias, m.invite.suggested)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "'다른탑'에서 자동 제외·삭제 후 이 관제탑으로 옮깁니다") || !strings.Contains(screen, "대기 지시 2개 취소") {
		t.Fatalf("missing transfer warning on alias screen:\n%s", screen)
	}
	key(m, tea.KeyTab)
	key(m, tea.KeyEnter)
	calls := f.called("session.invite")
	if len(calls) != 1 || calls[0].params["pane_id"] != "%12" || calls[0].params["alias"] != "worker" || calls[0].params["transfer"] != true {
		t.Fatalf("transfer invite call mismatch: %+v", calls)
	}
}

func TestBatchPairingKeepsModalOpenAutoPrunesAndPersistsInDetail(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	m.Home = t.TempDir()

	var copied string
	var jumped []string
	origCopier, origJump := Copier, jumpTo
	t.Cleanup(func() { Copier, jumpTo = origCopier, origJump })
	Copier = func(_ context.Context, text string) (string, error) { copied = text; return "test", nil }
	jumpTo = func(_ context.Context, _, _, _, target string) error { jumped = append(jumped, target); return nil }
	t.Setenv("TMUX", "/tmp/fake-tmux-socket,1,0")
	t.Setenv("TMUX_PANE", "%1")

	// Seed two pairing-pending Codex sessions into the tower snapshot and open the batch pairing modal.
	snap := towerSnapshot(2)
	snap.Towers[0].Sessions = append(snap.Towers[0].Sessions,
		controller.SessionSummary{SessionID: "sc1", Alias: "codex1", Provider: "codex", Epoch: 1, Activity: controller.ActivityIdle, PairingPending: true, PairingCode: "CODE1111"},
		controller.SessionSummary{SessionID: "sc2", Alias: "codex2", Provider: "codex", Epoch: 1, Activity: controller.ActivityIdle, PairingPending: true, PairingCode: "CODE2222"},
	)
	f.snap = snap
	m.applySnapshot(snap)
	m.invite = &inviteForm{
		tower: "c1",
		pairings: []pairingItem{
			{paneID: "%10", alias: "codex1", sessionID: "sc1", code: "CODE1111"},
			{paneID: "%11", alias: "codex2", sessionID: "sc2", code: "CODE2222"},
		},
	}

	// 1) Pressing 'g' on item 0 copies+jumps WITHOUT closing the modal, marks item 0 copied, and advances to item 1.
	letter(m, 'g')
	if m.invite == nil || len(m.invite.pairings) != 2 {
		t.Fatalf("expected batch pairing modal to stay open after g, got %+v", m.invite)
	}
	if copied != "!wmux join --code CODE1111" || len(jumped) != 1 || jumped[0] != "session:sc1" {
		t.Fatalf("first g mismatch: copied=%q jumped=%v", copied, jumped)
	}
	if !m.invite.pairings[0].copied || m.invite.pairingIdx != 1 {
		t.Fatalf("expected item 0 marked copied and cursor moved to 1, got copied=%v idx=%d", m.invite.pairings[0].copied, m.invite.pairingIdx)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "[복사함]") || !strings.Contains(screen, "CODE2222") {
		t.Fatalf("expected copied badge and remaining code in modal:\n%s", screen)
	}

	// 2) When snapshot reports sc1 paired, sc1 is pruned from the modal while sc2 remains focused.
	snap2 := snap
	snap2.Towers = append([]controller.TowerSummary{}, snap.Towers...)
	snap2.Towers[0].Sessions = append([]controller.SessionSummary{}, snap.Towers[0].Sessions...)
	snap2.Towers[0].Sessions[2].PairingPending = false
	snap2.Towers[0].Sessions[2].PairingCode = ""
	m.applySnapshot(snap2)
	if m.invite == nil || len(m.invite.pairings) != 1 || m.invite.pairings[0].sessionID != "sc2" || m.invite.pairingIdx != 0 {
		t.Fatalf("expected sc1 pruned and sc2 remaining at idx 0, got %+v", m.invite)
	}

	// 3) Even if the user closes the modal (Esc), selecting sc2 shows the persistent pairing banner and c/g still copy+jump.
	key(m, tea.KeyEscape)
	if m.invite != nil {
		t.Fatal("Esc should close batch pairing modal")
	}
	m.selected, m.selEpoch = "sc2", 1
	m.repliesFor, m.replies = "sc2", nil
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "!wmux join --code CODE2222") {
		t.Fatalf("expected persistent pairing code banner in detail panel:\n%s", screen)
	}
	m.focus = focusSessions
	copied = ""
	letter(m, 'c')
	if copied != "!wmux join --code CODE2222" {
		t.Fatalf("session list 'c' should copy pairing code, got %q", copied)
	}
	copied = ""
	letter(m, 'g')
	if copied != "!wmux join --code CODE2222" || len(jumped) != 2 || jumped[1] != "session:sc2" {
		t.Fatalf("session list 'g' on pending Codex should copy+jump: copied=%q jumped=%v", copied, jumped)
	}

	// 4) Auto-close when the last remaining item in an open modal completes pairing.
	m.invite = &inviteForm{
		tower:    "c1",
		pairings: []pairingItem{{paneID: "%11", alias: "codex2", sessionID: "sc2", code: "CODE2222", copied: true}},
	}
	snap3 := snap2
	snap3.Towers = append([]controller.TowerSummary{}, snap2.Towers...)
	snap3.Towers[0].Sessions = append([]controller.SessionSummary{}, snap2.Towers[0].Sessions...)
	snap3.Towers[0].Sessions[3].PairingPending = false
	snap3.Towers[0].Sessions[3].PairingCode = ""
	m.applySnapshot(snap3)
	if m.invite != nil || !strings.Contains(m.notice, "대화 연결이 완료") {
		t.Fatalf("expected modal auto-closed when all pairings finish, invite=%+v notice=%q", m.invite, m.notice)
	}
}

func TestUnreadReplyBadgeElapsedTimeNextJumpAndAutoSeen(t *testing.T) {
	origNow := nowFunc
	fixedNow := time.Date(2026, 12, 3, 18, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return fixedNow }
	t.Cleanup(func() { nowFunc = origNow })

	m, f := newTestTower(t, 130, 34)
	snap := towerSnapshot(2)
	snap.Towers[0].Unread = 2
	snap.Towers[0].Sessions[0].Activity = controller.ActivityIdle
	snap.Towers[0].Sessions[0].TaskState = controller.TaskCompletionPending
	snap.Towers[0].Sessions[0].UnreadReply = true
	snap.Towers[0].Sessions[0].LastReplyID = "rep-a"
	snap.Towers[0].Sessions[0].LastReplyAt = fixedNow.Add(-2 * time.Minute).Format(time.RFC3339Nano)
	snap.Towers[0].Sessions[1].Activity = controller.ActivityIdle
	snap.Towers[0].Sessions[1].TaskState = controller.TaskCompletionPending
	snap.Towers[0].Sessions[1].UnreadReply = true
	snap.Towers[0].Sessions[1].LastReplyID = "rep-b"
	snap.Towers[0].Sessions[1].LastReplyAt = fixedNow.Add(-15 * time.Second).Format(time.RFC3339Nano)
	f.snap = snap
	m.applySnapshot(snap)

	// 1) Background snapshot must NOT auto-clear the already-selected session sa.
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "★2") ||
		!strings.Contains(screen, "★ 새 응답 · 2분 전") ||
		!strings.Contains(screen, "★ 새 응답 · 방금") {
		t.Fatalf("expected unread badges and relative timestamps:\n%s", screen)
	}

	// 2) In session list, pressing 'n' jumps to the next unread session (sb), marks it seen, and shows calm 대기.
	key(m, tea.KeyEscape) // focusSessions
	letter(m, 'n')
	if m.selected != "sb" {
		t.Fatalf("expected 'n' to jump to sb, selected=%s", m.selected)
	}
	seenCalls := f.called("session.seen")
	if len(seenCalls) != 1 || seenCalls[0].params["session_id"] != "sb" || seenCalls[0].params["reply_id"] != "rep-b" {
		t.Fatalf("expected session.seen for sb/rep-b, got %+v", seenCalls)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "★1") || !strings.Contains(screen, "● 대기 · 방금") {
		t.Fatalf("expected sb marked seen as 대기 · 방금 and ★1 left:\n%s", screen)
	}

	// 3) Stale snapshot arriving before daemon persists must not flicker sb back to unread.
	m.applySnapshot(snap)
	if s, _ := m.session("sb"); s.UnreadReply {
		t.Fatalf("stale snapshot flickered sb back to unread: %+v", s)
	}

	// 4) Pressing 'n' again wraps to sa, marks sa seen, and a third 'n' reports none remaining.
	letter(m, 'n')
	if m.selected != "sa" {
		t.Fatalf("expected second 'n' to wrap to sa, selected=%s", m.selected)
	}
	seenCalls = f.called("session.seen")
	if len(seenCalls) != 2 || seenCalls[1].params["session_id"] != "sa" || seenCalls[1].params["reply_id"] != "rep-a" {
		t.Fatalf("expected session.seen for sa/rep-a, got %+v", seenCalls)
	}
	if screen := ansi.Strip(m.Render()); strings.Contains(screen, "★ 새 응답") || !strings.Contains(screen, "● 대기 · 2분 전") {
		t.Fatalf("expected all unread cleared and sa shown as 대기 · 2분 전:\n%s", screen)
	}
	letter(m, 'n')
	if !strings.Contains(m.notice, "확인하지 않은 새 응답이 없습니다") {
		t.Fatalf("expected no-unread notice, got %q", m.notice)
	}
}

func TestHandoffProposalQueueAndReminder(t *testing.T) {
	m, f := newTestTower(t, 140, 40)
	step := controller.ResolvedStep{HandoffStep: controller.HandoffStep{Target: "A", Body: "검토"}}
	m.proposal = &controller.Proposal{Actions: []controller.ResolvedAction{{Type: "send", TargetAlias: "B", Body: "구현", Condition: controller.Immediate, Handoffs: []controller.ResolvedStep{step}}}}
	if got := m.proposalText(); !strings.Contains(got, "A에 인계 · 검토") {
		t.Fatal(got)
	}
	m.proposal = nil
	m.selected = "sb"
	m.focus = focusDetail
	m.detail = detailQueue
	in := &m.snap.Instructions[0]
	in.State = "accepted"
	in.Handoff = &controller.Handoff{Steps: []controller.ResolvedStep{step}}
	if got := m.detailText(65, 10); !strings.Contains(got, "인계 대기 → A") || !strings.Contains(got, "재요청") {
		t.Fatal(got)
	}
	letter(m, 'h')
	if calls := f.called("instruction.remind"); len(calls) != 1 || calls[0].params["instruction_id"] != "ins-1" {
		t.Fatal(calls)
	}
}

func TestRuleQueueSourceAndRebindKeys(t *testing.T) {
	m, f := newTestTower(t, 140, 40)
	m.selected = "sb"
	m.focus = focusDetail
	m.detail = detailQueue
	in := &f.snap.Instructions[0]
	in.Condition = controller.AfterTaskCompletion
	in.State = "waiting_condition"
	in.SourceTaskRunID = "old"
	in.Source = &controller.RuleSource{Alias: "A", Active: true, Latest: "new", ReplyID: "old-r", State: controller.TaskCompletionPending, LatestState: controller.TaskActive}
	m.snap = f.snap
	if got := m.detailText(70, 12); !strings.Contains(got, "이전 작업 · 완료 확인 대기") {
		t.Fatal(got)
	}
	letter(m, 'b')
	if m.overlay != overlayRebind || !strings.Contains(m.Render(), "new") {
		t.Fatal(m.Render())
	}
	key(m, tea.KeyEscape)
	if len(f.called("instruction.rebind")) != 0 {
		t.Fatal("cancel sent request")
	}
	letter(m, 'o')
	if m.overlay != overlaySource || !strings.Contains(m.Render(), "이전 답변 내용") {
		t.Fatal(m.Render())
	}
	m.ruleReply.Content = strings.Repeat("긴 답변\n", 40)
	for range 20 {
		letter(m, 'j')
	}
	bottom := m.scroll
	letter(m, 'k')
	if bottom != 11 || m.scroll != bottom-1 {
		t.Fatalf("scroll %d → %d", bottom, m.scroll)
	}
	letter(m, 'y')
	if len(f.called("instruction.confirm_source")) != 1 {
		t.Fatal("missing confirmation")
	}
	letter(m, 'b')
	key(m, tea.KeyEnter)
	if calls := f.called("instruction.rebind"); len(calls) != 1 || calls[0].params["rule"].(map[string]any)["latest"] != "new" {
		t.Fatal(calls)
	}
}

func TestSessionListScrollsToKeepSelectedSessionVisible(t *testing.T) {
	m, f := newTestTower(t, 130, 24)
	sessions := make([]controller.SessionSummary, 10)
	for i := range sessions {
		sessions[i] = controller.SessionSummary{
			SessionID:   fmt.Sprintf("s%02d", i+1),
			Alias:       fmt.Sprintf("agent-%02d", i+1),
			Provider:    "codex",
			ProjectRoot: fmt.Sprintf("/work/proj-%02d", i+1),
			Epoch:       1,
			Activity:    controller.ActivityIdle,
		}
	}
	f.snap.Towers[0].Sessions = sessions
	m.applySnapshot(f.snap)
	m.focus = focusSessions

	// At top: first session is visible, last session is scrolled below and header shows ↓ indicator.
	initial := ansi.Strip(m.Render())
	if !strings.Contains(initial, "› 1 agent-01") {
		t.Fatalf("first session not visible at top:\n%s", initial)
	}
	if strings.Contains(initial, "10 agent-10") {
		t.Fatalf("expected bottom session to overflow on short height:\n%s", initial)
	}
	if !strings.Contains(initial, "↓") {
		t.Fatalf("expected downward scroll indicator in initial view:\n%s", initial)
	}

	// Move down with j until the last session: list scrolls so agent-10 is visible and header shows ↑ indicator.
	for range len(sessions) - 1 {
		letter(m, 'j')
	}
	if m.selected != "s10" {
		t.Fatalf("selected = %q, want s10", m.selected)
	}
	atBottom := ansi.Strip(m.Render())
	if !strings.Contains(atBottom, "› 10 agent-10") {
		t.Fatalf("last session not visible after scrolling down:\n%s", atBottom)
	}
	if strings.Contains(atBottom, "1 agent-01") {
		t.Fatalf("first session should have scrolled off the top:\n%s", atBottom)
	}
	if !strings.Contains(atBottom, "↑") {
		t.Fatalf("expected upward scroll indicator at bottom:\n%s", atBottom)
	}

	// Move back up to top with k: agent-01 becomes visible again.
	for range len(sessions) - 1 {
		letter(m, 'k')
	}
	if m.selected != "s01" {
		t.Fatalf("selected = %q, want s01", m.selected)
	}
	backTop := ansi.Strip(m.Render())
	if !strings.Contains(backTop, "› 1 agent-01") || m.sessionTop != 0 {
		t.Fatalf("did not scroll back to top (sessionTop=%d):\n%s", m.sessionTop, backTop)
	}

	// End/G jumps to bottom, Home jumps back to top.
	letter(m, 'G')
	if m.selected != "s10" || !strings.Contains(ansi.Strip(m.Render()), "› 10 agent-10") {
		t.Fatalf("G did not jump and scroll to last session (selected=%q)", m.selected)
	}
	key(m, tea.KeyHome)
	if m.selected != "s01" || !strings.Contains(ansi.Strip(m.Render()), "› 1 agent-01") {
		t.Fatalf("Home did not jump and scroll to first session (selected=%q)", m.selected)
	}
}
