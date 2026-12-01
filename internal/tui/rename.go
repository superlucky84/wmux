package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type renameForm struct {
	sessionID  string
	oldAlias   string
	provider   string
	input      textinput.Model
	submitting bool
	err        string
}

type sessionRenamedMsg struct {
	sessionID string
	oldAlias  string
	newAlias  string
	err       error
}

func (t *Tower) openRename(sessionID string) tea.Cmd {
	if sessionID == "" {
		sessionID = t.selected
	}
	s, ok := t.session(sessionID)
	if !ok {
		t.setNotice("이름을 바꿀 세션을 먼저 고르세요.", true)
		return nil
	}
	input := promptInput(max(12, min(48, t.width-20)), "새 별칭  ", "공백 없는 별칭")
	input.SetValue(s.Alias)
	input.CursorEnd()
	t.rename = &renameForm{
		sessionID: s.SessionID,
		oldAlias:  s.Alias,
		provider:  s.Provider,
		input:     input,
	}
	return nil
}

func (t *Tower) renameSessionCmd(sessionID, oldAlias, newAlias string) tea.Cmd {
	towerID := t.towerID
	return func() tea.Msg {
		var result struct {
			OldAlias string `json:"old_alias"`
			Alias    string `json:"alias"`
		}
		err := call(t.backend, 10*time.Second, "session.rename", map[string]any{
			"controller_id": towerID,
			"session_id":    sessionID,
			"alias":         newAlias,
		}, &result)
		if result.OldAlias != "" {
			oldAlias = result.OldAlias
		}
		if result.Alias != "" {
			newAlias = result.Alias
		}
		return sessionRenamedMsg{sessionID: sessionID, oldAlias: oldAlias, newAlias: newAlias, err: err}
	}
}

func (t *Tower) renameKey(msg tea.Msg) tea.Cmd {
	f := t.rename
	if f == nil || f.submitting {
		return nil
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "esc":
			t.rename = nil
			t.setNotice("이름 변경을 취소했습니다.", false)
			return nil
		case "enter":
			alias := strings.TrimSpace(f.input.Value())
			if alias == "" || strings.ContainsFunc(alias, unicode.IsSpace) {
				f.err = "공백 없는 별칭을 입력하세요."
				return nil
			}
			if alias == f.oldAlias {
				t.rename = nil
				t.setNotice("별칭이 그대로입니다.", false)
				return nil
			}
			f.submitting, f.err = true, ""
			return t.renameSessionCmd(f.sessionID, f.oldAlias, alias)
		}
	}
	var cmd tea.Cmd
	f.input, cmd = f.input.Update(msg)
	return cmd
}

func (t *Tower) renameText() string {
	f := t.rename
	if f == nil {
		return ""
	}
	lines := []string{
		fmt.Sprintf("현재 세션: %s (%s)", lipgloss.NewStyle().Foreground(text).Bold(true).Render(f.oldAlias), providerLabel(f.provider)),
		"",
		f.input.View(),
		"",
		dim("• 원래 실행 중인 CLI·대화·대기열은 그대로 유지됩니다."),
		dim("• 기존 별칭은 바로 다른 세션에서 다시 쓸 수 있습니다."),
	}
	if f.submitting {
		lines = append(lines, "", dim("이름을 바꾸는 중…"))
	} else {
		lines = append(lines, "", dim("Enter 변경  ·  Ctrl+U 지우기  ·  Esc 취소"))
	}
	if f.err != "" {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(red).Render(f.err))
	}
	return strings.Join(lines, "\n")
}
