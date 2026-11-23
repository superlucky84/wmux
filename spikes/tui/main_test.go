package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func assertCursorOnText(t *testing.T, m *model, marker string) {
	t.Helper()
	v := m.View()
	if v.Cursor == nil {
		t.Fatal("focused visible editor has no real terminal cursor")
	}
	for y, line := range strings.Split(ansi.Strip(v.Content), "\n") {
		if index := strings.Index(line, marker); index >= 0 {
			x := lipgloss.Width(line[:index])
			if v.Cursor.X != x || v.Cursor.Y != y {
				t.Fatalf("cursor (%d,%d) does not match rendered edit position (%d,%d)", v.Cursor.X, v.Cursor.Y, x, y)
			}
			if x < 0 || y < 0 || x >= m.width || y >= m.height {
				t.Fatal("cursor is outside the terminal")
			}
			return
		}
	}
	t.Fatalf("edit position %q was clipped out of the screen", marker)
}

func TestRealCursorTracksRenderedKoreanWrappedAndScrolledInput(t *testing.T) {
	for _, size := range [][2]int{{110, 34}, {110, 24}, {96, 17}, {80, 24}, {50, 20}, {36, 17}} {
		for name, prefix := range map[string]string{
			"middle":   "한글과 ab",
			"wrapped":  strings.Repeat("한글abc ", 30),
			"scrolled": strings.Repeat("앞줄 한글\n", 20) + "끝줄 ab",
		} {
			t.Run(fmt.Sprintf("%dx%d/%s", size[0], size[1], name), func(t *testing.T) {
				m := newModel(size[0], size[1])
				m.Update(tea.PasteMsg{Content: prefix + "界tail"})
				for i := 0; i < 5; i++ {
					press(m, tea.KeyLeft)
				}
				assertCursorOnText(t, m, "界")
				m.ticks = 7
				m.Update(tickMsg(time.Now()))
				press(m, tea.KeyF1)
				assertCursorOnText(t, m, "界")
				for _, resized := range [][2]int{{80, 24}, {36, 17}, {110, 34}} {
					m.Update(tea.WindowSizeMsg{Width: resized[0], Height: resized[1]})
					assertCursorOnText(t, m, "界")
				}
				for _, key := range []rune{tea.KeyF3, tea.KeyTab} {
					press(m, key)
					m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
					if m.View().Cursor != nil {
						t.Fatal("resize restored cursor while the editor was hidden or blurred")
					}
					press(m, key)
					assertCursorOnText(t, m, "界")
				}
			})
		}
		m := newModel(size[0], size[1])
		assertCursorOnText(t, m, "!A")
	}
}

func TestRealCursorHidesAndRestoresAcrossPickerFocusAndResize(t *testing.T) {
	m := newModel(110, 34)
	m.Update(tea.PasteMsg{Content: "한글과 ab界tail"})
	for i := 0; i < 5; i++ {
		press(m, tea.KeyLeft)
	}
	assertCursorOnText(t, m, "界")
	for _, key := range []rune{tea.KeyF3, tea.KeyTab} {
		before := m.View().Cursor.Position
		press(m, key)
		if m.View().Cursor != nil {
			t.Fatal("cursor remained visible outside editor focus")
		}
		press(m, key)
		assertCursorOnText(t, m, "界")
		if m.View().Cursor.Position != before {
			t.Fatal("focus roundtrip moved the real cursor")
		}
	}
	for _, size := range [][2]int{{25, 10}, {110, 16}, {35, 34}, {80, 24}, {36, 17}, {110, 34}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if size[0] < 36 || size[1] < 17 {
			if m.View().Cursor != nil {
				t.Fatal("cursor remained visible on the small-window notice")
			}
		} else {
			assertCursorOnText(t, m, "界")
		}
	}
}

func TestMinimumScreenShowsTargetSharingAndAutomation(t *testing.T) {
	m := newModel(36, 17)
	m.selected = 2
	for mainIndex := 0; mainIndex < 3; mainIndex++ {
		for _, sharing := range []bool{false, true} {
			for _, paused := range []bool{false, true} {
				m.mainIndex, m.sharing, m.paused = mainIndex, sharing, paused
				view := ansi.Strip(m.View().Content)
				share, automation := "공유끔", "실행"
				if sharing {
					share = "공유켬"
				}
				if paused {
					automation = "정지"
				}
				for _, want := range []string{[]string{"Codex", "Claude", "Antigravity"}[mainIndex], "선택 C", share, automation} {
					if !strings.Contains(view, want) {
						t.Fatalf("minimum screen clipped required state %q", want)
					}
				}
			}
		}
	}
}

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
	m.appendEntry(strings.Repeat("한글과 English 한 행 ", 100))
	press(m, tea.KeyPgUp)
	if m.history.top == nil {
		t.Fatal("history did not enter a scrolled position")
	}
	anchor := *m.history.top
	before := m.conversation(6)
	m.appendEntry("new status event")
	if *m.history.top != anchor || m.conversation(6) != before {
		t.Fatal("new event moved the user's history anchor")
	}
	for _, width := range []int{55, 98, 80, 110} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		first := m.history.visible(1)[0]
		if first.position.entry != anchor.entry || first.position.offset > anchor.offset ||
			first.position.offset+len(first.text) <= anchor.offset {
			t.Fatalf("width %d lost source byte %d from the top row: %+v", width, anchor.offset, first)
		}
	}
}

func TestHistoryShowsLatestPreviewTailAndCanScrollWithinIt(t *testing.T) {
	m := newModel(80, 24)
	preview := "WMUX_PREVIEW_START\n" + strings.Repeat("긴 줄 한글과 English\n", 40) + "WMUX_PREVIEW_TAIL"
	m.Update(tea.PasteMsg{Content: preview})
	press(m, tea.KeyF5)
	latest := ansi.Strip(m.View().Content)
	if !strings.Contains(latest, "WMUX_PREVIEW_TAIL") || strings.Contains(latest, "WMUX_PREVIEW_START") {
		t.Fatal("latest page should show the end of a long preview")
	}
	press(m, tea.KeyPgUp)
	older := ansi.Strip(m.View().Content)
	if !strings.Contains(older, "긴 줄 한글과 English") || strings.Contains(older, "WMUX_PREVIEW_TAIL") {
		t.Fatal("PgUp should move within a single long preview")
	}
	press(m, tea.KeyPgDown)
	if !strings.Contains(ansi.Strip(m.View().Content), "WMUX_PREVIEW_TAIL") {
		t.Fatal("PgDown did not return to the end of the latest preview")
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
