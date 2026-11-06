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

func TestSubmitKeysPreserveKoreanMessageAndDoNotSubmitTwice(t *testing.T) {
	keys := map[string]tea.KeyPressMsg{
		"function key":     {Code: tea.KeyF5},
		"latin control":    {Code: 's', Mod: tea.ModCtrl},
		"logical latin":    {Code: 's', BaseCode: 'j', Mod: tea.ModCtrl},
		"korean consonant": {Code: 'ㄴ', Mod: tea.ModCtrl},
		"korean leading":   {Code: 'ᄂ', Mod: tea.ModCtrl},
		"physical key":     {Code: 'ㄴ', BaseCode: 's', Mod: tea.ModCtrl},
		"control enter":    {Code: tea.KeyEnter, Mod: tea.ModCtrl},
	}
	for name, key := range keys {
		t.Run(name, func(t *testing.T) {
			m := newModel(110, 34)
			draft := "한글 입력 상태\n두 번째 줄도 보존"
			m.input.SetValue(draft)
			before := len(m.entries)
			m.Update(key)
			if m.input.Value() != "" || len(m.entries) != before+2 || m.entries[before] != "사용자  ·  "+draft {
				t.Fatal("submit did not append the original draft exactly once and clear the editor")
			}
			m.Update(key)
			if len(m.entries) != before+2 {
				t.Fatal("repeated submit appended an empty message")
			}
		})
	}
}

func TestKoreanTypingAndPasteAreNeverSubmitShortcuts(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{
		{Code: 'ㄴ', Text: "ㄴ"}, {Code: 'ᄂ', Text: "ᄂ"}, {Code: 's', Text: "s"},
		{Code: 'ㄴ', Mod: tea.ModAlt}, {Code: 'ㄴ', BaseCode: 'j', Mod: tea.ModCtrl},
		{Code: tea.KeyF5, Mod: tea.ModCtrl}, {Code: tea.KeyEnter},
	} {
		m := newModel(110, 34)
		m.input.SetValue("작성 중")
		before := len(m.entries)
		m.Update(key)
		if len(m.entries) != before {
			t.Fatalf("typing or editing key unexpectedly submitted: %+v", key)
		}
	}
	m := newModel(110, 34)
	before := len(m.entries)
	m.Update(tea.PasteMsg{Content: "ㄴᄂs\n한글"})
	if m.input.Value() != "ㄴᄂs\n한글" || len(m.entries) != before {
		t.Fatal("paste changed or submitted Korean text")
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
