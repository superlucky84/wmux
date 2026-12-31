package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/superlucky84/wmux/internal/store"
)

func TestEventCreationIsSeparate(t *testing.T) {
	p, b, _, _ := newTestPicker(t)
	p.cfg.Binary = filepath.Join(p.cfg.Home, "wmux")
	if err := os.WriteFile(p.cfg.Binary+"-duo", []byte("test"), 0700); err != nil {
		t.Fatal(err)
	}
	ptext(p, "n")
	pkey(p, tea.KeyF2)
	if !strings.Contains(ansi.Strip(p.Render()), "이벤트 협업") {
		t.Fatal(p.Render())
	}
	pkey(p, tea.KeyEscape)
	if len(store.EventTowers(p.cfg.Home)) != 0 {
		t.Fatal("created on cancel")
	}
	ptext(p, "n")
	pkey(p, tea.KeyF2)
	pkey(p, tea.KeyF2)
	ptext(p, "테스트")
	pkey(p, tea.KeyEnter)
	records := store.EventTowers(p.cfg.Home)
	if len(records) != 1 || !records[0].Demo || len(b.called("tower.create")) != 0 {
		t.Fatalf("%+v", records)
	}
	runPicker(p, p.Init()())
	if !strings.Contains(ansi.Strip(p.Render()), "테스트") {
		t.Fatal(p.Render())
	}
}

func TestEventRoleSelection(t *testing.T) {
	p, b, _, _ := newTestPicker(t)
	p.cfg.Binary = filepath.Join(p.cfg.Home, "wmux")
	if e := os.WriteFile(p.cfg.Binary+"-duo", []byte("test"), 0700); e != nil {
		t.Fatal(e)
	}
	ptext(p, "n")
	pkey(p, tea.KeyF2)
	ptext(p, "custom")
	p.create.project.SetValue(t.TempDir())
	for _, k := range []rune{tea.KeyTab, tea.KeyTab, tea.KeyRight, tea.KeyTab, tea.KeyRight, tea.KeyRight, tea.KeyTab, tea.KeyTab, tea.KeyTab, tea.KeyRight} {
		pkey(p, k)
	}
	first, second := p.create.roles[0], p.create.roles[1]
	if first.selectedProvider() != "claude" || first.selectedModel() != "opus" || second.selectedProvider() != "claude" || second.selectedModel() != "sonnet" {
		t.Fatal(p.Render())
	}
	pkey(p, tea.KeyUp)
	pkey(p, tea.KeyLeft)
	if second.selectedModel() != "" {
		t.Fatal("old model retained")
	}
	pkey(p, tea.KeyTab)
	pkey(p, tea.KeyRight)
	pkey(p, tea.KeyEnter)
	records := store.EventTowers(p.cfg.Home)
	want := store.EventTeam{Designer: store.EventModel{Provider: "claude", Model: "opus"}, Reviewer: store.EventModel{Provider: "codex", Model: "gpt-5.4"}}
	if len(records) != 1 || records[0].Team != want || len(b.called("tower.create")) != 0 {
		t.Fatalf("%+v", records)
	}
}

func TestAntigravityForBothRoles(t *testing.T) {
	p, _, _, _ := newTestPicker(t)
	p.cfg.Binary = filepath.Join(p.cfg.Home, "wmux")
	if err := os.WriteFile(p.cfg.Binary+"-duo", []byte("test"), 0700); err != nil {
		t.Fatal(err)
	}
	ptext(p, "n")
	pkey(p, tea.KeyF2)
	ptext(p, "Antigravity")
	p.create.project.SetValue(t.TempDir())
	for _, key := range []rune{tea.KeyTab, tea.KeyTab, tea.KeyLeft, tea.KeyTab, tea.KeyRight, tea.KeyTab, tea.KeyTab, tea.KeyRight, tea.KeyTab, tea.KeyRight} {
		pkey(p, key)
	}
	if strings.Count(ansi.Strip(p.Render()), "gemini-fixture") != 2 {
		t.Fatal(p.Render())
	}
	pkey(p, tea.KeyEnter)
	got := store.EventTowers(p.cfg.Home)
	model := store.EventModel{Provider: "antigravity", Model: "gemini-fixture"}
	if len(got) != 1 || got[0].Team.Designer != model || got[0].Team.Reviewer != model {
		t.Fatal(got)
	}
}

func TestUnregisterEventOnly(t *testing.T) {
	p, b, _, _ := newTestPicker(t)
	home := p.cfg.Home
	create := func() store.EventTower {
		record, e := store.NewEventTower(home, "lost", home, false, store.EventTeam{})
		if e != nil {
			t.Fatal(e)
		}
		return record
	}
	record := create()
	runPicker(p, p.Init()())
	p.cursor = "tower:" + record.ID
	ptext(p, "d")
	if p.deleting == nil || !strings.Contains(ansi.Strip(p.Render()), "등록만 해제") {
		t.Fatal(p.Render())
	}
	pkey(p, tea.KeyEscape)
	if len(store.EventTowers(home)) != 1 {
		t.Fatal("removed on cancel")
	}
	lock, e := store.LockEventTower(home, record.ID)
	if e != nil {
		t.Fatal(e)
	}
	ptext(p, "dy")
	if p.deleting == nil || p.deleting.err == "" || len(store.EventTowers(home)) != 1 {
		t.Fatal("removed while locked")
	}
	lock.Close()
	ptext(p, "y")
	if len(store.EventTowers(home)) != 0 || len(b.called("tower.delete")) != 0 {
		t.Fatal("wrong deletion")
	}
	m, f := newTestTower(t, 130, 34)
	m.Home = home
	record = create()
	m.openList()
	m.listCursor = "tower:" + record.ID
	letter(m, 'd')
	if !strings.Contains(ansi.Strip(m.Render()), "목록 등록 해제") {
		t.Fatal(m.Render())
	}
	letter(m, 'y')
	if len(store.EventTowers(home)) != 0 || len(f.called("tower.delete")) != 0 || m.towerID != "c1" {
		t.Fatal("ordinary tower affected")
	}
}

func TestTrioSelection(t *testing.T) {
	p, b, _, _ := newTestPicker(t)
	p.cfg.Binary = filepath.Join(p.cfg.Home, "wmux")
	if err := os.WriteFile(p.cfg.Binary+"-duo", []byte("test"), 0700); err != nil {
		t.Fatal(err)
	}
	ptext(p, "n")
	ctrl := func(k rune) { runPicker(p, tea.KeyPressMsg{Code: k, Mod: tea.ModCtrl}) }
	ctrl('e')
	ctrl('t')
	ptext(p, "three")
	p.create.project.SetValue(t.TempDir())
	for _, k := range []rune{tea.KeyTab, tea.KeyTab, tea.KeyTab, tea.KeyTab, tea.KeyTab, tea.KeyLeft, tea.KeyTab, tea.KeyRight, tea.KeyTab, tea.KeyTab, tea.KeyTab, tea.KeyRight} {
		pkey(p, k)
	}
	for _, label := range []string{"3인", "개발자", "gemini-fixture", "sonnet"} {
		if !strings.Contains(ansi.Strip(p.Render()), label) {
			t.Fatal(p.Render())
		}
	}
	ctrl('t')
	if strings.Contains(ansi.Strip(p.Render()), "개발자") || p.create.focus != 0 {
		t.Fatal(p.Render())
	}
	ctrl('t')
	pkey(p, tea.KeyEnter)
	got := store.EventTowers(p.cfg.Home)
	want := store.EventTeam{Designer: store.EventModel{Provider: "codex"}, Developer: store.EventModel{Provider: "antigravity", Model: "gemini-fixture"}, Reviewer: store.EventModel{Provider: "claude", Model: "sonnet"}}
	if len(got) != 1 || got[0].Team != want || len(b.called("tower.create")) != 0 || len(eventRows(got, "개발")) != 1 {
		t.Fatal(got)
	}
}

func TestCrossReviewSelection(t *testing.T) {
	p, b, _, _ := newTestPicker(t)
	p.cfg.Binary = filepath.Join(p.cfg.Home, "wmux")
	if err := os.WriteFile(p.cfg.Binary+"-duo", []byte("test"), 0700); err != nil {
		t.Fatal(err)
	}
	ptext(p, "n")
	ctrl := func(k rune) { runPicker(p, tea.KeyPressMsg{Code: k, Mod: tea.ModCtrl}) }
	ctrl('e')
	ctrl('r')
	ptext(p, "cross")
	p.create.project.SetValue(t.TempDir())
	for _, k := range []rune{tea.KeyTab, tea.KeyTab, tea.KeyTab, tea.KeyRight, tea.KeyTab, tea.KeyTab, tea.KeyRight, tea.KeyTab, tea.KeyRight} {
		pkey(p, k)
	}
	for _, label := range []string{"교차 리뷰", "A 설계·구현 리뷰", "B 구현·설계 리뷰", "gemini-fixture"} {
		if !strings.Contains(ansi.Strip(p.Render()), label) {
			t.Fatal(p.Render())
		}
	}
	ctrl('r')
	if p.create.eventMode != store.EventPair {
		t.Fatal(p.Render())
	}
	ctrl('r')
	pkey(p, tea.KeyEnter)
	got := store.EventTowers(p.cfg.Home)
	want := store.EventTeam{CrossReview: true, Designer: store.EventModel{Provider: "codex", Model: "gpt-5.4"}, Developer: store.EventModel{Provider: "antigravity", Model: "gemini-fixture"}}
	if len(got) != 1 || got[0].Team != want || len(b.called("tower.create")) != 0 || len(eventRows(got, "교차 리뷰")) != 1 {
		t.Fatal(got)
	}
}

func TestEventEffortSelection(t *testing.T) {
	p, _, _, _ := newTestPicker(t)
	p.cfg.Binary = filepath.Join(p.cfg.Home, "wmux")
	if err := os.WriteFile(p.cfg.Binary+"-duo", []byte("#!/bin/sh\necho unsupported >&2; exit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ptext(p, "n")
	pkey(p, tea.KeyF2)
	ptext(p, "effort")
	p.create.project.SetValue(t.TempDir())
	for range 4 {
		pkey(p, tea.KeyTab)
	}
	pkey(p, tea.KeyLeft)
	if !strings.Contains(ansi.Strip(p.Render()), "추론 xhigh") {
		t.Fatal(p.Render())
	}
	pkey(p, tea.KeyUp)
	pkey(p, tea.KeyRight)
	if eventSelection(p.create.roles[0]).Effort != "" {
		t.Fatal("effort survived model change")
	}
	pkey(p, tea.KeyTab)
	pkey(p, tea.KeyLeft)
	for range 3 {
		pkey(p, tea.KeyTab)
	}
	pkey(p, tea.KeyRight)
	pkey(p, tea.KeyEnter)
	if p.create == nil || p.create.busy || !strings.Contains(p.create.err, "unsupported") || len(store.EventTowers(p.cfg.Home)) != 0 {
		t.Fatal("failed preflight must leave form editable")
	}
	if err := os.WriteFile(p.cfg.Binary+"-duo", []byte("#!/bin/sh\ntest \"$1\" = check-team\n"), 0700); err != nil {
		t.Fatal(err)
	}
	pkey(p, tea.KeyEnter)
	got := store.EventTowers(p.cfg.Home)
	if len(got) != 1 || got[0].Team.Designer.Effort != "xhigh" || got[0].Team.Reviewer.Effort != "low" {
		t.Fatal(got)
	}
}

func TestEventModelLevels(t *testing.T) {
	c := eventChooser("codex")
	c.models["codex"] = modelListResult{Models: []modelChoice{{ID: "limited", Efforts: []string{"low", "high"}}}}
	c.modelIdx = 1
	if got := strings.Join(eventLevels(c), ","); got != ",low,high" {
		t.Fatal(got)
	}
}
