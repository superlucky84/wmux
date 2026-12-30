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
