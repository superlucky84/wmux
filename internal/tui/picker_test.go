package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/tmux"
)

type fakeMover struct {
	plans   []tmux.MoveRequest
	results []error
	enabled []string
}

func (f *fakeMover) Plan(ctx context.Context, r tmux.MoveRequest) (tmux.Plan, error) {
	f.plans = append(f.plans, r)
	if len(f.results) > 0 {
		err := f.results[0]
		f.results = f.results[1:]
		if err != nil {
			return tmux.Plan{}, err
		}
	}
	return tmux.Plan{Kind: "single_window", Command: "if-shell -F 'ok' 'select-pane -t %7'\n"}, nil
}
func (f *fakeMover) EnableActivePane(ctx context.Context, c string) error {
	f.enabled = append(f.enabled, c)
	return nil
}
func (f *fakeMover) Run(ctx context.Context, args ...string) (string, error) { return "", nil }
func (f *fakeMover) Server(ctx context.Context) (tmux.Server, error) {
	return tmux.Server{}, os.ErrNotExist
}

func newTestPicker(t *testing.T) (*Picker, *fakeBackend, *fakeMover, string) {
	t.Helper()
	home := t.TempDir()
	os.Chmod(home, 0o700)
	snap := towerSnapshot(1)
	snap.Towers = append(snap.Towers, controller.TowerSummary{Controller: controller.Controller{ID: "c2", Name: "기술 조사"},
		Sessions: []controller.SessionSummary{{SessionID: "sc", Alias: "C", Provider: "antigravity", Epoch: 1, Activity: controller.ActivityIdle}}})
	f := &fakeBackend{snap: snap, replies: map[string][]controller.ReplyRecord{}, fail: map[string]error{}}
	m := &fakeMover{}
	route := filepath.Join(home, "routes", "route-42.conf")
	p := NewPicker(f, m, PickerConfig{Home: home, CallerName: "/dev/ttys9", CallerPID: 42, RoutePath: route}, 100, 30)
	runPicker(p, p.Init()())
	return p, f, m, route
}

func runPicker(p *Picker, msg tea.Msg) {
	queue := []tea.Msg{msg}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		if next == nil {
			continue
		}
		if _, ok := next.(tea.QuitMsg); ok {
			continue
		}
		if _, cmd := p.Update(next); cmd != nil {
			queue = append(queue, cmd())
		}
	}
}

func pkey(p *Picker, code rune) { runPicker(p, tea.KeyPressMsg{Code: code}) }
func ptext(p *Picker, text string) {
	for _, r := range text {
		runPicker(p, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestPickerCreatesAndSelectsATowerInItsTmuxServer(t *testing.T) {
	p, f, _, _ := newTestPicker(t)
	p.cfg.Socket = "/tmp/popup.sock"
	f.snap.Towers = nil
	runPicker(p, p.Init()())
	if screen := ansi.Strip(p.Render()); !strings.Contains(screen, "n 새 관제탑") {
		t.Fatalf("missing creation shortcut in the empty list:\n%s", screen)
	}
	ptext(p, "n")
	pkey(p, tea.KeyEnter)
	if len(f.called("tower.create")) != 0 {
		t.Fatal("created a tower with an empty name")
	}
	runPicker(p, tea.PasteMsg{Content: "취소할 이름"})
	pkey(p, tea.KeyEscape)
	if p.done || p.create != nil || len(f.called("tower.create")) != 0 {
		t.Fatal("cancelling creation closed the popup or created a tower")
	}
	ptext(p, "n")
	runPicker(p, tea.PasteMsg{Content: "  새 프로젝트  "})
	_, submit := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, duplicate := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); duplicate != nil {
		t.Fatal("a second Enter started another creation")
	}
	runPicker(p, submit())
	calls := f.called("tower.create")
	if len(calls) != 1 || calls[0].params["name"] != "새 프로젝트" || calls[0].params["tmux_server"] != p.cfg.Socket {
		t.Fatalf("create requests %+v", calls)
	}
	if screen := ansi.Strip(p.Render()); p.cursor != "tower:new" || p.done || !strings.Contains(screen, "› ▾ 새 프로젝트") {
		t.Fatalf("new tower was not selected:\n%s", screen)
	}
}

func TestPickerListsTowersThenSessionsAndSearchesWithSlash(t *testing.T) {
	p, _, _, _ := newTestPicker(t)
	screen := ansi.Strip(p.Render())
	for _, want := range []string{"▾ 로그인 기능", "메인 없음", "2 세션 · 주의 1", "A  Claude  대기", "B  Codex  권한 대기", "▾ 기술 조사"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("list lacks %q:\n%s", want, screen)
		}
	}
	pkey(p, tea.KeyLeft) // fold the first tower
	if strings.Contains(ansi.Strip(p.Render()), "A  Claude") {
		t.Fatal("fold did not hide sessions")
	}
	ptext(p, "/권한")
	screen = ansi.Strip(p.Render())
	if !strings.Contains(screen, "B  Codex") || strings.Contains(screen, "A  Claude") || strings.Contains(screen, "기술 조사") {
		t.Fatalf("search:\n%s", screen)
	}
	pkey(p, tea.KeyEscape) // clears the search, folds come back
	if screen := ansi.Strip(p.Render()); strings.Contains(screen, "B  Codex") || !strings.Contains(screen, "기술 조사") {
		t.Fatalf("after clearing:\n%s", screen)
	}
	again := NewPicker(&fakeBackend{snap: p.snap}, &fakeMover{}, p.cfg, 100, 30)
	if !again.collapsed["c1"] {
		t.Fatal("fold not kept in the state folder")
	}
	if info, err := os.Stat(again.foldPath()); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("fold file %v %v", info, err)
	}
}

func TestEnterOnASessionWritesTheRouteForTheCaller(t *testing.T) {
	p, f, m, route := newTestPicker(t)
	pkey(p, tea.KeyDown) // A
	pkey(p, tea.KeyEnter)
	if len(f.called("session.locate")) != 1 || len(m.plans) != 1 || m.plans[0].Target.PaneID != "%7" || m.plans[0].CallerPID != 42 {
		t.Fatalf("plan %+v", m.plans)
	}
	data, err := os.ReadFile(route)
	if err != nil || !strings.Contains(string(data), "select-pane") || !p.done || p.Result != "moved:single_window" {
		t.Fatalf("route %q %v %s", data, err, p.Result)
	}
}

func TestPickerRefreshesTaskStatusAndKeepsTheSelectedSession(t *testing.T) {
	p, f, _, _ := newTestPicker(t)
	origNow := nowFunc
	fixedNow := time.Date(2026, 12, 3, 18, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return fixedNow }
	t.Cleanup(func() { nowFunc = origNow })

	pkey(p, tea.KeyDown)
	for _, step := range []struct {
		activity controller.Activity
		task     controller.TaskState
		unread   bool
		replyAt  string
		label    string
		header   string
	}{
		{controller.ActivityWorking, controller.TaskActive, false, "", "작업 중", ""},
		{controller.ActivityIdle, controller.TaskCompletionPending, true, fixedNow.Add(-20 * time.Second).Format(time.RFC3339Nano), "새 응답 · 방금", "새 응답 1"},
		{controller.ActivityIdle, controller.TaskCompletionPending, false, fixedNow.Add(-12 * time.Minute).Format(time.RFC3339Nano), "대기 · 12분 전", ""},
		{controller.ActivityIdle, controller.TaskCompleted, false, "", "작업 완료", ""},
		{controller.ActivityWaitingPermission, controller.TaskCompleted, false, "", "권한 대기", ""},
	} {
		s := &f.snap.Towers[0].Sessions[0]
		s.Activity, s.TaskState, s.UnreadReply, s.LastReplyAt = step.activity, step.task, step.unread, step.replyAt
		ptext(p, "r")
		screen := ansi.Strip(p.Render())
		if p.cursor != "session:sa" || !strings.Contains(screen, "A  Claude  "+step.label) {
			t.Fatalf("missing refreshed status %q or selection moved:\n%s", step.label, screen)
		}
		if step.header != "" && !strings.Contains(screen, step.header) {
			t.Fatalf("missing tower unread header %q:\n%s", step.header, screen)
		}
	}
}

func TestHoldScreensOfferOnlyTheDecidedChoices(t *testing.T) {
	p, f, m, route := newTestPicker(t)
	group := &tmux.Group{Name: "A", Members: []string{"$1", "$2"}}
	hook := tmux.Hook{Scope: "global", Name: "session-created", Command: "run-shell 'notify'", SHA256: strings.Repeat("a", 64)}
	m.results = []error{&tmux.Hold{Code: "group_and_hooks", Message: "묶여 있음", Group: group, Hooks: []tmux.Hook{hook}}, nil}
	pkey(p, tea.KeyDown)
	pkey(p, tea.KeyEnter)
	screen := ansi.Strip(p.Render())
	for _, want := range []string{"이동하지 않았습니다", "group A: $1, $2", "run-shell 'notify'", "[1 이번만 허용]", "[2 항상 허용(설정 켜기)]", "[3 취소]"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("hold lacks %q:\n%s", want, screen)
		}
	}
	ptext(p, "1")
	if len(m.plans) != 2 || m.plans[1].JoinOnce != group || len(m.plans[1].HooksOnce) != 1 {
		t.Fatalf("once grant %+v", m.plans)
	}
	if _, err := os.Stat(route); err != nil {
		t.Fatal("approved move wrote no route")
	}

	p, f, m, _ = newTestPicker(t)
	m.results = []error{&tmux.Hold{Code: "group_join", Message: "묶여 있음", Group: group, Hooks: []tmux.Hook{hook}}, nil}
	pkey(p, tea.KeyDown)
	pkey(p, tea.KeyEnter)
	ptext(p, "2")
	var allow tmux.Allow
	data, _ := os.ReadFile(p.allowPath())
	if !strings.Contains(string(data), `"join_existing_tmux_group": true`) || strings.Contains(string(data), "notify") || !strings.Contains(string(data), hook.SHA256) {
		t.Fatalf("allow file keeps the setting and hashes only: %s", data)
	}
	_ = allow

	p, f, m, _ = newTestPicker(t)
	m.results = []error{&tmux.Hold{Code: "shared_pane", Message: "다른 화면이 봄", Client: "/dev/ttys3"}}
	pkey(p, tea.KeyDown)
	pkey(p, tea.KeyEnter)
	if screen := ansi.Strip(p.Render()); !strings.Contains(screen, "[1 미리보기]") || strings.Contains(screen, "그래도 이동") {
		t.Fatalf("shared hold:\n%s", screen)
	}
	ptext(p, "1")
	if len(f.called("session.preview")) != 1 || !strings.Contains(ansi.Strip(p.Render()), "원래 화면") || len(m.plans) != 1 {
		t.Fatal("preview on the shared hold")
	}

	p, _, m, _ = newTestPicker(t)
	m.results = []error{&tmux.Hold{Code: "active_pane_missing", Message: "flag 없음"}, nil}
	pkey(p, tea.KeyDown)
	pkey(p, tea.KeyEnter)
	ptext(p, "1")
	if len(m.enabled) != 1 || m.enabled[0] != "/dev/ttys9" || len(m.plans) != 2 {
		t.Fatalf("enable active-pane %+v %+v", m.enabled, m.plans)
	}
}

func TestEscClosesWithoutARoute(t *testing.T) {
	p, _, m, route := newTestPicker(t)
	pkey(p, tea.KeyEscape)
	if !p.done || p.Result != "cancelled" || len(m.plans) != 0 {
		t.Fatal("esc")
	}
	if _, err := os.Stat(route); err == nil {
		t.Fatal("cancel wrote a route")
	}
}

func TestAttentionListShowsOnlySessionsWaitingForTheUser(t *testing.T) {
	p, _, _, _ := newTestPicker(t)
	ptext(p, "a")
	screen := ansi.Strip(p.Render())
	if !strings.Contains(screen, "[주의 목록]") || !strings.Contains(screen, "B  Codex  권한 대기") || strings.Contains(screen, "A  Claude") ||
		strings.Contains(screen, "기술 조사") {
		t.Fatalf("attention list:\n%s", screen)
	}
	ptext(p, "a")
	if !strings.Contains(ansi.Strip(p.Render()), "A  Claude") {
		t.Fatal("attention filter did not turn off")
	}
}

func TestPickerDirectJumpAutoHoldAndTowerShortcut(t *testing.T) {
	home := t.TempDir()
	os.Chmod(home, 0o700)
	snap := towerSnapshot(1)
	snap.Towers[0].Sessions[0].ProjectRoot = "/Users/dev/my-api"
	f := &fakeBackend{snap: snap, replies: map[string][]controller.ReplyRecord{}, fail: map[string]error{}}
	m := &fakeMover{}
	route := filepath.Join(home, "routes", "route-42.conf")
	cfg := PickerConfig{Home: home, CallerName: "/dev/ttys9", CallerPID: 42, RoutePath: route}

	// Direct jump with no hold writes route directly (no popup needed).
	plan, hold, err := PlanDirectJump(context.Background(), f, m, cfg, "session:sb")
	if err != nil || hold != nil || plan.Kind != "single_window" {
		t.Fatalf("direct jump: plan=%+v hold=%+v err=%v", plan, hold, err)
	}
	if data, err := os.ReadFile(route); err != nil || !strings.Contains(string(data), "select-pane") {
		t.Fatalf("direct jump route %q %v", data, err)
	}

	// Direct jump that hits a hold returns the hold without writing a route; AutoJump opens straight to the hold screen.
	os.Remove(route)
	m.results = []error{&tmux.Hold{Code: "shared_pane", Message: "다른 화면이 봄", Client: "/dev/ttys3"}}
	_, hold, err = PlanDirectJump(context.Background(), f, m, cfg, "session:sb")
	if err != nil || hold == nil || hold.Code != "shared_pane" {
		t.Fatalf("direct jump hold: %+v %v", hold, err)
	}
	if _, err := os.Stat(route); err == nil {
		t.Fatal("held direct jump wrote a route")
	}
	m.results = []error{&tmux.Hold{Code: "shared_pane", Message: "다른 화면이 봄", Client: "/dev/ttys3"}}
	cfg.AutoJump = "session:sb"
	p := NewPicker(f, m, cfg, 100, 30)
	runPicker(p, p.Init()())
	if screen := ansi.Strip(p.Render()); p.hold == nil || !strings.Contains(screen, "이동하지 않았습니다") || !strings.Contains(screen, "[1 미리보기]") {
		t.Fatalf("AutoJump did not open directly onto hold screen:\n%s", screen)
	}

	// Pressing 't' on a session row jumps straight to that session's tower, and project folder names are shown.
	cfg.AutoJump = ""
	m.results = nil
	p2 := NewPicker(f, m, cfg, 100, 30)
	runPicker(p2, p2.Init()())
	if screen := ansi.Strip(p2.Render()); !strings.Contains(screen, "my-api") {
		t.Fatalf("project folder name missing from picker:\n%s", screen)
	}
	pkey(p2, tea.KeyDown) // A
	ptext(p2, "t")
	if !p2.done || p2.Result != "moved:single_window" {
		t.Fatalf("tower shortcut 't' did not move to tower: done=%v result=%q", p2.done, p2.Result)
	}
}

func TestPickerCreatesTowerWithMainAgentAndModel(t *testing.T) {
	p, f, _, _ := newTestPicker(t)
	p.cfg.Socket = "/tmp/popup.sock"

	// Open create form using Korean 'ㅜ' (physical 'n').
	ptext(p, "ㅜ")
	if p.create == nil {
		t.Fatal("Korean 'ㅜ' did not open tower create form")
	}
	runPicker(p, tea.PasteMsg{Content: "에이전트 탑"})
	pkey(p, tea.KeyTab) // focus -> main provider
	ptext(p, "ㅣ")       // Korean 'l' -> right -> Claude
	if p.create.selectedProvider() != "claude" {
		t.Fatalf("selected provider: %q", p.create.selectedProvider())
	}
	if screen := ansi.Strip(p.Render()); !strings.Contains(screen, "[Claude]") || !strings.Contains(screen, "sonnet") || !strings.Contains(screen, "로그인됨") {
		t.Fatalf("create form missing provider/model state:\n%s", screen)
	}
	pkey(p, tea.KeyTab) // focus -> model
	pkey(p, tea.KeyRight)
	if p.create.selectedModel() != "sonnet" {
		t.Fatalf("selected model: %q", p.create.selectedModel())
	}
	pkey(p, tea.KeyEnter)
	calls := f.called("tower.create")
	if len(calls) != 1 || calls[0].params["name"] != "에이전트 탑" || calls[0].params["main_provider"] != "claude" || calls[0].params["main_model"] != "sonnet" {
		t.Fatalf("tower.create params: %+v", calls)
	}
	if screen := ansi.Strip(p.Render()); p.cursor != "tower:new" || !strings.Contains(screen, "메인 Claude / sonnet") {
		t.Fatalf("created tower with main not shown:\n%s", screen)
	}
}

func TestPickerKoreanShortcutsAndLastTowerRestore(t *testing.T) {
	p, f, m, _ := newTestPicker(t)
	// Navigate down to c2 ("기술 조사") using Korean 'ㅓ' (j): c1 -> A -> B -> c2.
	ptext(p, "ㅓㅓㅓ")
	if p.cursor != "tower:c2" {
		t.Fatalf("Korean j navigation cursor=%q", p.cursor)
	}
	// Fold and unfold c2 with Korean 'ㅗ' (h) and 'ㅣ' (l).
	ptext(p, "ㅗ")
	if !p.collapsed["c2"] {
		t.Fatal("Korean h did not fold c2")
	}
	ptext(p, "ㅣ")
	if p.collapsed["c2"] {
		t.Fatal("Korean l did not unfold c2")
	}
	// Enter c2 -> records last-tower.json (0600).
	pkey(p, tea.KeyEnter)
	if !p.done || LoadLastTower(p.cfg.Home) != "c2" {
		t.Fatalf("last tower not saved: done=%v last=%q", p.done, LoadLastTower(p.cfg.Home))
	}
	if info, err := os.Stat(lastTowerPath(p.cfg.Home)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("last-tower.json perms: %v %v", info, err)
	}

	// Reopening the picker outside any tower/session restores cursor to last entered tower c2 with "(최근)".
	reopened := NewPicker(f, m, p.cfg, 100, 30)
	runPicker(reopened, reopened.Init()())
	if reopened.cursor != "tower:c2" {
		t.Fatalf("reopened picker did not select last tower c2: cursor=%q", reopened.cursor)
	}
	if screen := ansi.Strip(reopened.Render()); !strings.Contains(screen, "› ▾ 기술 조사") || !strings.Contains(screen, "(최근)") {
		t.Fatalf("reopened picker missing last tower highlight:\n%s", screen)
	}
	// Korean 'ㅅ' (t) jumps straight to that tower.
	ptext(reopened, "ㅅ")
	if !reopened.done || reopened.Result != "moved:single_window" {
		t.Fatalf("Korean 'ㅅ' (t) did not jump to tower: done=%v result=%q", reopened.done, reopened.Result)
	}
}

func TestPickerDeletesTowerAndExcludedSession(t *testing.T) {
	p, f, _, _ := newTestPicker(t)
	// Mark session A as excluded (Epoch=0), keep B active (Epoch=1).
	p.snap.Towers[0].Sessions[0].Epoch = 0
	SaveLastTower(p.cfg.Home, "c2")

	// Pressing 'd' on active session B refuses with guidance (must exclude first).
	pkey(p, tea.KeyDown) // A (excluded)
	pkey(p, tea.KeyDown) // B (active)
	ptext(p, "d")
	if p.deleting != nil || !strings.Contains(p.notice, "먼저 제외") {
		t.Fatalf("active session should not open delete confirm: deleting=%+v notice=%q", p.deleting, p.notice)
	}

	// Pressing 'd' on excluded session A opens confirm and Enter calls session.remove.
	pkey(p, tea.KeyUp) // A (excluded)
	ptext(p, "ㅇ")      // Korean 'd'
	if p.deleting == nil || p.deleting.sessionID != "sa" {
		t.Fatalf("excluded session confirm not opened: %+v", p.deleting)
	}
	pkey(p, tea.KeyEnter)
	if calls := f.called("session.remove"); len(calls) != 1 || calls[0].params["session_id"] != "sa" {
		t.Fatalf("session.remove calls: %+v", calls)
	}
	if strings.Contains(ansi.Strip(p.Render()), "A  Claude") {
		t.Fatal("removed session still rendered in picker")
	}

	// Move to tower c2 header and press 'd' + Enter -> deletes tower and clears last-tower.json.
	pkey(p, tea.KeyDown) // B
	pkey(p, tea.KeyDown) // c2
	ptext(p, "d")
	if p.deleting == nil || p.deleting.towerID != "c2" || p.deleting.sessionID != "" {
		t.Fatalf("tower delete confirm not opened: %+v", p.deleting)
	}
	pkey(p, tea.KeyEnter)
	if calls := f.called("tower.delete"); len(calls) != 1 || calls[0].params["controller_id"] != "c2" {
		t.Fatalf("tower.delete calls: %+v", calls)
	}
	if LoadLastTower(p.cfg.Home) != "" {
		t.Fatalf("last-tower.json not cleared after deleting c2: %q", LoadLastTower(p.cfg.Home))
	}
	if strings.Contains(ansi.Strip(p.Render()), "기술 조사") {
		t.Fatal("deleted tower still rendered in picker")
	}
}
