package main

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestDraftSurvivesUpdatesResizeAndFocusChanges(t *testing.T) {
	m := newModel(110, 34)
	draft := "한글 초안과 English\n두 번째 줄은 아직 보내지 않습니다"
	m.input.SetValue(draft)
	line, column := m.input.Line(), m.input.Column()
	m.ticks = 7
	m.Update(tickMsg(time.Now()))
	if m.input.Line() != line || m.input.Column() != column {
		t.Fatal("status update moved the input cursor")
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 60, Height: 24}, {Width: 110, Height: 34}, {Width: 25, Height: 10}, {Width: 100, Height: 30}} {
		m.Update(size)
		if got := m.input.Value(); got != draft {
			t.Fatalf("resize lost draft: %q", got)
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.input.Value() != draft || !m.input.Focused() {
		t.Fatal("focus change lost draft or focus")
	}
}

func TestMultilineBracketedPasteDoesNotSubmit(t *testing.T) {
	m := newModel(110, 34)
	initialEntries := len(m.entries)
	content := strings.Repeat("한글과 English 123\n", 300)
	m.Update(tea.PasteMsg{Content: content})
	if got := m.input.Value(); got != content {
		t.Fatalf("paste changed content: got %d bytes, want %d", len(got), len(content))
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.input.Value() != content+"\n" {
		t.Fatal("long paste could not be edited with an additional newline")
	}
	if len(m.entries) != initialEntries {
		t.Fatal("paste unexpectedly submitted the message")
	}
}

func TestHistoryAnchorIsPreservedWhenNewEntryArrives(t *testing.T) {
	m := newModel(110, 34)
	m.logOffset = 2
	oldEnd := len(m.entries) - m.logOffset
	m.appendEntry("new status event")
	if end := len(m.entries) - m.logOffset; end != oldEnd {
		t.Fatal("new event moved the user's history anchor")
	}
}

func TestSnapshotsFitTerminalAndIdentifyDemoMode(t *testing.T) {
	for _, size := range [][2]int{{110, 34}, {80, 24}, {50, 20}, {25, 10}} {
		m := newModel(size[0], size[1])
		view := m.render()
		if lipgloss.Width(view) > size[0] || lipgloss.Height(view) > size[1] {
			t.Errorf("view exceeds terminal %dx%d: got %dx%d", size[0], size[1], lipgloss.Width(view), lipgloss.Height(view))
		}
		if size[0] >= 36 && size[1] >= 17 && !strings.Contains(view, "실제 에이전트 미연결") {
			t.Fatal("prototype is not clearly distinguished from live agents")
		}
	}
}
