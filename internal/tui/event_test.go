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
	for _, k := range []rune{tea.KeyTab, tea.KeyTab, tea.KeyRight, tea.KeyTab, tea.KeyRight, tea.KeyRight, tea.KeyTab, tea.KeyTab, tea.KeyRight} {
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
	for _, key := range []rune{tea.KeyTab, tea.KeyTab, tea.KeyLeft, tea.KeyTab, tea.KeyRight, tea.KeyTab, tea.KeyRight, tea.KeyTab, tea.KeyRight} {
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
