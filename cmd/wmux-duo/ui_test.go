//go:build duo

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/superlucky84/wmux/internal/store"
)

func TestEventScreen(t *testing.T) {
	dir := t.TempDir()
	m := newEventUI(t.Context(), store.EventTower{Demo: true, Project: dir, Name: "sample"}, nil)
	key := func(code rune) {
		t.Helper()
		_, cmd := m.Update(tea.KeyPressMsg{Code: code})
		for cmd != nil {
			_, cmd = m.Update(cmd())
		}
	}
	key(tea.KeyEnter)
	m.input.SetValue("인사말")
	key(tea.KeyEnter)
	if m.flow.pending.ID != "" {
		t.Fatal("sent before confirmation")
	}
	key('y')
	if m.flow.ticket == "" || strings.Contains(m.View().Content, m.flow.ticket) {
		t.Fatal(m.View().Content)
	}
	key(tea.KeyEnter)
	if m.page != "files" {
		t.Fatal(m.page)
	}
	key(tea.KeyEnter)
	if m.page != "confirm" {
		t.Fatal(m.page)
	}
	key('y')
	if m.flow.ticket == "" || m.flow.revisions != 1 {
		t.Fatal(m.View().Content)
	}
	if b, e := os.ReadFile(filepath.Join(dir, "hello.txt")); e != nil || string(b) != "안녕하세요!\n" {
		t.Fatal(e, string(b))
	}
}
