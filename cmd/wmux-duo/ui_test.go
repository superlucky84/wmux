//go:build duo

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/superlucky84/wmux/internal/daemon"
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

func TestExactPathsAndTestGate(t *testing.T) {
	dir := t.TempDir()
	for path, data := range map[string]string{"IMPLEMENT.md": "## Phase 1 — first\n## Phase 2 — second", " report.txt ": "wanted", "report.txt": "private"} {
		if e := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	m := newEventUI(t.Context(), store.EventTower{Project: dir, Demo: true}, nil)
	if err := m.flow.plan("IMPLEMENT.md"); err != nil {
		t.Fatal(err)
	}
	m.choose(option{action: "phase", value: "1"})
	m.selected = nil
	for _, item := range m.items {
		if item.action == "file" && item.value == " report.txt " {
			m.choose(item)
			break
		}
	}
	m.choose(option{action: "submit"})
	if !strings.Contains(m.View().Content, `" report.txt "`) {
		t.Fatal(m.View().Content)
	}
	cmd := m.confirmNow()
	if !strings.Contains(m.flow.prompt(), "wanted") || strings.Contains(m.flow.prompt(), "private") {
		t.Fatal(m.flow.prompt())
	}
	for cmd != nil {
		_, cmd = m.Update(cmd())
	}
	for name, want := range map[string]string{" report.txt ": "안녕하세요!\n", "report.txt": "private"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(b) != want {
			t.Fatal(name, string(b), err)
		}
	}
	if m.items[0].action != "tested" || strings.Contains(m.View().Content, "Phase 2") {
		t.Fatal(m.items)
	}
	m.choose(m.items[0])
	m.confirmNow()
	if m.items[0].action != "phase" || m.items[0].value != "2" {
		t.Fatal(m.items)
	}
	m.confirm("revise", "retry")
	for cmd = m.confirmNow(); cmd != nil; {
		_, cmd = m.Update(cmd())
	}
	if m.flow.canAdvance() {
		t.Fatal("revised content requires retest")
	}
}

func TestErrorDetailsAndRecovery(t *testing.T) {
	home := t.TempDir()
	record, err := store.NewEventTower(home, "demo", "", true, store.EventTeam{})
	if err != nil {
		t.Fatal(err)
	}
	record.TeamHome = filepath.Join(home, "missing")
	record.Project = record.TeamHome
	if _, err = openEventTeam(t.Context(), home, &record); err == nil {
		t.Fatal("lost team opened")
	}
	m := newEventUI(t.Context(), record, nil)
	m.width, m.height = 38, 15
	msg := strings.Repeat("partial write failure ", 25) + "applied.txt"
	m.flow.pending = request{ID: "one"}
	m.Update(result{event: m.flow.pending, err: errors.New(msg)})
	if m.page != "read" || m.preview != msg {
		t.Fatal(m.preview)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.choose(m.items[0])
	if m.preview != msg {
		t.Fatal("lost error details")
	}
	m.recovery = true
	m.home = home
	m.menu()
	for _, item := range m.items {
		if item.action == "goal" || item.action == "stop" {
			t.Fatal(item)
		}
	}
	m.choose(m.items[len(m.items)-1])
	if len(store.EventTowers(home)) != 1 {
		t.Fatal("forgot without confirmation")
	}
	m.confirmNow()
	if len(store.EventTowers(home)) != 0 {
		t.Fatal("bookmark still present")
	}
}

func TestTrioReadiness(t *testing.T) {
	team := store.EventTeam{}.Defaults()
	team.Developer = team.Designer
	m := newEventUI(t.Context(), store.EventTower{Team: team}, nil)
	for i, role := range team.Roles() {
		m.roles = append(m.roles, daemon.DuoRole{Role: role.Role, Connected: i != 2})
		if m.connected() {
			t.Fatal("partial team ready")
		}
	}
	m.roles[2].Connected = true
	if !m.connected() || !m.flow.trio || !strings.Contains(m.View().Content, "개발자") {
		t.Fatal(m.View().Content)
	}
}
