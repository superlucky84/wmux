package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type tower struct{ id, name, main string }

type sessionPicker struct {
	open, searching, returnInput bool
	query, cursor, notice        string
	collapsed                    map[string]bool
	towers                       []tower
}

type pickerRow struct {
	id, towerID, sessionID, label string
}

type pickerIntent struct {
	Version   int    `json:"schema_version"`
	Kind      string `json:"kind"`
	TowerID   string `json:"tower_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

func writePickerIntent(path string, intent *pickerIntent) error {
	if intent == nil || intent.Version != 1 || (intent.Kind != "cancel" && intent.Kind != "tower" && intent.Kind != "session") {
		return fmt.Errorf("picker selection was not confirmed")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(file).Encode(intent); err != nil {
		file.Close()
		os.Remove(path)
		return err
	}
	return file.Close()
}

func newSessionPicker() sessionPicker {
	return sessionPicker{
		collapsed: map[string]bool{},
		towers: []tower{
			{"auth", "로그인 기능", "Codex"},
			{"research", "기술 조사", "Claude"},
		},
	}
}

func (m *model) openPicker() {
	m.picker.open = true
	m.picker.returnInput = m.input.Focused()
	m.picker.notice = ""
	m.input.Blur()
	if m.picker.cursor == "" {
		m.pickerFirst()
	}
}

func (m *model) closePicker() tea.Cmd {
	m.picker.open, m.picker.searching = false, false
	if m.picker.returnInput {
		return m.input.Focus()
	}
	return nil
}

func (m *model) pickerRows() []pickerRow {
	var rows []pickerRow
	query := strings.ToLower(m.picker.query)
	for _, t := range m.picker.towers {
		groupMatch := strings.Contains(strings.ToLower(t.name+" "+t.main), query)
		var children []pickerRow
		count, attention := 0, 0
		for _, a := range m.agents {
			if a.tower != t.id {
				continue
			}
			count++
			if a.state == "확인 대기" {
				attention++
			}
			label := fmt.Sprintf("    %s  %s · %s · %s · %s", a.alias, a.provider, a.state, a.task, a.detail)
			if groupMatch || strings.Contains(strings.ToLower(label), query) {
				children = append(children, pickerRow{"session:" + a.id, t.id, a.id, label})
			}
		}
		if !groupMatch && len(children) == 0 {
			continue
		}
		// Searching temporarily reveals matching children without changing folds.
		folded := m.picker.collapsed[t.id] && query == ""
		arrow := "▾"
		if folded {
			arrow = "▸"
		}
		label := fmt.Sprintf("%s %s · 메인 %s / 모델 미확인 · %d 세션 · 주의 %d", arrow, t.name, t.main, count, attention)
		rows = append(rows, pickerRow{"tower:" + t.id, t.id, "", label})
		if !folded {
			rows = append(rows, children...)
		}
	}
	return rows
}

func (m *model) pickerFirst() {
	m.picker.cursor = ""
	if rows := m.pickerRows(); len(rows) > 0 {
		m.picker.cursor = rows[0].id
	}
}

func (m *model) updatePicker(key tea.KeyPressMsg) tea.Cmd {
	p := &m.picker
	name := key.String()
	if name == "f3" || (name == "esc" && !p.searching) {
		if m.pickerOnce {
			m.pickerIntent = &pickerIntent{Version: 1, Kind: "cancel"}
			return tea.Quit
		}
		return m.closePicker()
	}
	if name == "esc" {
		p.searching = false
		return nil
	}
	if m.width < 36 || m.height < 17 {
		return nil
	}
	if name == "up" || name == "down" || (!p.searching && (name == "j" || name == "k")) {
		rows := m.pickerRows()
		if len(rows) == 0 {
			return nil
		}
		index := -1
		for i, row := range rows {
			if row.id == p.cursor {
				index = i
			}
		}
		delta := 1
		if name == "up" || name == "k" {
			delta = -1
		}
		if index < 0 {
			index = 0
		} else {
			index = (index + delta + len(rows)) % len(rows)
		}
		p.cursor, p.notice = rows[index].id, ""
		return nil
	}
	if name == "enter" || (!p.searching && (name == "left" || name == "right" || name == "h" || name == "l" || name == "space")) {
		for _, row := range m.pickerRows() {
			if row.id != p.cursor {
				continue
			}
			if name != "enter" {
				if p.query != "" {
					return nil
				}
				fold := !p.collapsed[row.towerID]
				if name == "left" || name == "h" {
					fold = true
				} else if name == "right" || name == "l" {
					fold = false
				}
				p.collapsed[row.towerID] = fold
				p.cursor = "tower:" + row.towerID
				return nil
			}
			if m.pickerOnce {
				kind := "tower"
				if row.sessionID != "" {
					kind = "session"
				}
				m.pickerIntent = &pickerIntent{Version: 1, Kind: kind, TowerID: row.towerID, SessionID: row.sessionID}
				return tea.Quit
			}
			// Only record navigation intent. Never change a live target or pane.
			destination := "관제 화면"
			if row.sessionID != "" {
				destination = "원래 CLI"
			}
			m.appendEntry(fmt.Sprintf("선택 미리보기 · %s / %s → %s. 실제 이동 없음.", row.towerID, row.id, destination))
			return m.closePicker()
		}
		p.notice = "대상이 사라졌습니다. ↑↓로 다시 선택하세요."
		return nil
	}
	if !p.searching && name == "/" {
		p.searching = true
		return nil
	}
	if p.searching {
		switch name {
		case "backspace":
			chars := []rune(p.query)
			if len(chars) > 0 {
				p.query = string(chars[:len(chars)-1])
			}
		case "ctrl+u":
			p.query = ""
		default:
			p.query += key.Text
		}
		m.pickerFirst()
	}
	return nil
}

func (m *model) renderPicker() string {
	width := m.width - 10
	rows := m.pickerRows()
	selected := -1
	for i, row := range rows {
		if row.id == m.picker.cursor {
			selected = i
		}
	}
	capacity := max(1, m.height-14)
	start := max(0, selected-capacity+1)
	end := min(len(rows), start+capacity)
	lines := []string{
		"관제탑 · 세션 선택",
		dim("화면 실증 · 실제 에이전트 미연결 · Enter는 이동 미리보기"),
		"검색: " + m.picker.query,
		"",
	}
	if m.pickerOnce {
		lines[1] = dim("tmux 팝업 실증 · 합성 대상 선택 · Enter 선택 / Esc 취소")
	}
	for _, row := range rows[start:end] {
		label := "  " + row.label
		if row.id == m.picker.cursor {
			label = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› " + row.label)
		}
		lines = append(lines, ansi.Truncate(label, width, "…"))
	}
	if len(rows) == 0 {
		lines = append(lines, "일치하는 관제탑·세션이 없습니다.")
	}
	lines = append(lines, "", fmt.Sprintf("%d–%d / %d행  ·  %s", min(len(rows), start+1), end, len(rows), m.picker.notice))
	if m.picker.searching {
		lines = append(lines, "검색 중 · Ctrl+U 지우기 · Esc 검색 마침")
	} else {
		lines = append(lines, "↑↓ 선택  ←→ 접기/펼치기  / 검색  Enter 열기  Esc 닫기")
	}
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width, "…")
	}
	popup := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(accent).
		Padding(1, 2).Width(width + 6).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, popup)
}
