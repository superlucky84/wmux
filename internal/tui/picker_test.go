package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

func TestPickerListsTowersThenSessionsAndSearchesWithSlash(t *testing.T) {
	p, _, _, _ := newTestPicker(t)
	screen := ansi.Strip(p.Render())
	for _, want := range []string{"▾ 로그인 기능", "메인 Codex / 모델 불명", "2 세션 · 주의 1", "A  Claude  대기", "B  Codex  권한 대기", "▾ 기술 조사"} {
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
