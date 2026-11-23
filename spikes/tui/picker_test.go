package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestPopupPickerReturnsStableIntentWithoutSubmittingDraft(t *testing.T) {
	m := newModel(110, 34)
	m.pickerOnce = true
	m.input.SetValue("작성 중인 초안")
	count := len(m.entries)
	m.openPicker()
	press(m, tea.KeyDown)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || m.pickerIntent == nil || m.pickerIntent.Kind != "session" || m.pickerIntent.TowerID != "auth" || m.pickerIntent.SessionID != "auth-claude" {
		t.Fatal("popup selection did not produce an exact session intent")
	}
	if m.input.Value() != "작성 중인 초안" || len(m.entries) != count {
		t.Fatal("popup selection submitted or previewed the draft")
	}
	path := filepath.Join(t.TempDir(), "intent.json")
	if err := writePickerIntent(path, m.pickerIntent); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("selection file is not private")
	}
	var intent pickerIntent
	body, _ := os.ReadFile(path)
	if err := json.Unmarshal(body, &intent); err != nil || intent != *m.pickerIntent {
		t.Fatal("selection file changed the stable target")
	}
	if err := writePickerIntent(path, &pickerIntent{Version: 1, Kind: "cancel"}); err == nil {
		t.Fatal("existing selection file was overwritten")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(body) {
		t.Fatal("failed output changed the original selection")
	}
}

func TestPopupCancelAndMissingTargetDoNotRetarget(t *testing.T) {
	m := newModel(110, 34)
	m.pickerOnce = true
	m.openPicker()
	press(m, tea.KeyDown)
	m.agents = m.agents[1:]
	press(m, tea.KeyEnter)
	if m.pickerIntent != nil {
		t.Fatal("removed selection produced another target")
	}
	typeText(m, "/검색")
	press(m, tea.KeyEscape)
	if m.pickerIntent != nil {
		t.Fatal("leaving search cancelled the popup")
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd == nil || m.pickerIntent == nil || m.pickerIntent.Kind != "cancel" {
		t.Fatal("popup cancellation was not explicit")
	}
}

func press(m *model, code rune) { m.Update(tea.KeyPressMsg{Code: code}) }
func typeText(m *model, text string) {
	for _, r := range text {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestPickerPreservesDraftCursorFocusAndHistory(t *testing.T) {
	for _, listFocus := range []bool{false, true} {
		m := newModel(110, 34)
		draft := "한글 작성 중\n아직 전송하지 않은 두 번째 줄"
		m.input.SetValue(draft)
		if listFocus {
			press(m, tea.KeyTab)
		}
		line, column := m.input.Line(), m.input.Column()
		m.appendEntry(strings.Repeat("한글 기록과 English 한 행\n", 35))
		press(m, tea.KeyPgUp)
		if m.history.top == nil {
			t.Fatal("could not scroll before opening the picker")
		}
		historyTop := *m.history.top
		press(m, tea.KeyF3)
		press(m, tea.KeyDown)
		typeText(m, "/Codex")
		m.Update(tea.PasteMsg{Content: " 검색용 붙여넣기"})
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		m.Update(tea.KeyPressMsg{Code: 'ㄴ', Mod: tea.ModCtrl})
		m.Update(tea.KeyPressMsg{Code: tea.KeyF5})
		m.ticks = 7
		m.Update(tickMsg(time.Now()))
		m.Update(tea.WindowSizeMsg{Width: 50, Height: 20})
		press(m, tea.KeyEscape)
		press(m, tea.KeyEscape)
		if m.picker.open || m.input.Value() != draft || m.input.Line() != line || m.input.Column() != column {
			t.Fatal("picker changed the draft, cursor, or failed to close")
		}
		if m.input.Focused() == listFocus || m.listFocus != listFocus {
			t.Fatal("picker did not restore the original focus")
		}
		if m.history.top == nil || *m.history.top != historyTop {
			t.Fatal("picker or status update moved the history anchor")
		}
		for _, entry := range m.entries {
			if strings.HasPrefix(entry, "사용자") {
				t.Fatal("picker controls submitted a message")
			}
		}
	}
}

func TestPickerSearchKeepsTowerIdentityAndRevealsFoldedMatches(t *testing.T) {
	m := newModel(110, 34)
	m.agents[2].alias, m.agents[2].detail = "A", m.agents[0].detail
	press(m, tea.KeyF3)
	press(m, tea.KeyLeft)
	if strings.Contains(m.renderPicker(), "로그인 기능 구현") {
		t.Fatal("folded tower still shows its sessions")
	}
	typeText(m, "/feature/auth")
	view := m.renderPicker()
	for _, want := range []string{"로그인 기능", "기술 조사", "로그인 기능 구현", "의존성 조사"} {
		if !strings.Contains(view, want) {
			t.Fatalf("search lost tower or matching child: %s", want)
		}
	}
	if !m.picker.collapsed["auth"] {
		t.Fatal("search changed the saved fold state")
	}
	press(m, tea.KeyDown)
	press(m, tea.KeyEnter)
	if m.picker.open || !strings.Contains(m.entries[len(m.entries)-1], "auth / session:auth-claude → 원래 CLI") {
		t.Fatal("selection preview did not retain the stable tower/session identity")
	}
	if m.selected != 0 || m.sharing || m.paused {
		t.Fatal("navigation preview changed the target or automation policy")
	}
}

func TestPickerNeverRetargetsDisappearedSelection(t *testing.T) {
	m := newModel(110, 34)
	press(m, tea.KeyF3)
	press(m, tea.KeyDown)
	initialEntries := len(m.entries)
	m.agents = m.agents[1:]
	press(m, tea.KeyEnter)
	if !m.picker.open || len(m.entries) != initialEntries || !strings.Contains(m.renderPicker(), "대상이 사라졌습니다") {
		t.Fatal("missing selection was silently replaced with another row")
	}
	press(m, tea.KeyDown)
	press(m, tea.KeyEnter)
	if m.picker.open || !strings.Contains(m.entries[len(m.entries)-1], "관제 화면") {
		t.Fatal("explicit reselection could not open a tower preview")
	}
}

func TestPickerFitsSmallScreensAndScrollsToSelection(t *testing.T) {
	for _, size := range [][2]int{{110, 34}, {80, 24}, {50, 20}, {36, 17}, {25, 10}} {
		m := newModel(size[0], size[1])
		for i := 0; i < 30; i++ {
			m.agents = append(m.agents, agent{id: fmt.Sprintf("extra-%d", i), tower: "auth", alias: fmt.Sprintf("Z%d", i), provider: "Codex", state: "진행 중"})
		}
		press(m, tea.KeyF3)
		for i := 0; i < 20; i++ {
			press(m, tea.KeyDown)
		}
		view := m.render()
		if lipgloss.Width(view) > size[0] || lipgloss.Height(view) > size[1] {
			t.Fatalf("picker exceeds %dx%d: got %dx%d", size[0], size[1], lipgloss.Width(view), lipgloss.Height(view))
		}
		if size[0] >= 36 && size[1] >= 17 && !strings.Contains(view, "Z17") {
			t.Fatal("selected row was scrolled out of view")
		}
	}
}

func TestPickerEmptyResultsUnicodeEditingAndEmptyTower(t *testing.T) {
	m := newModel(110, 34)
	m.picker.towers = append(m.picker.towers, tower{"empty", "빈 관제탑", "미선택"})
	press(m, tea.KeyF3)
	if !strings.Contains(m.renderPicker(), "0 세션") {
		t.Fatal("empty tower was not shown")
	}
	typeText(m, "/없는한글")
	press(m, tea.KeyBackspace)
	if m.picker.query != "없는한" {
		t.Fatal("backspace corrupted a Korean search query")
	}
	initialEntries := len(m.entries)
	press(m, tea.KeyDown)
	press(m, tea.KeyEnter)
	if len(m.entries) != initialEntries || !m.picker.open || !strings.Contains(m.renderPicker(), "일치하는") {
		t.Fatal("empty search result activated a target")
	}
	m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if m.picker.query != "" || !strings.Contains(m.renderPicker(), "로그인 기능") {
		t.Fatal("search reset did not restore the list")
	}
}

func TestPickerDoesNotActivateAnInvisibleRow(t *testing.T) {
	m := newModel(25, 10)
	press(m, tea.KeyF3)
	count := len(m.entries)
	press(m, tea.KeyEnter)
	if !m.picker.open || len(m.entries) != count {
		t.Fatal("undersized terminal activated an invisible row")
	}
	press(m, tea.KeyEscape)
	if m.picker.open || !m.input.Focused() {
		t.Fatal("undersized terminal could not cancel the picker")
	}
}
