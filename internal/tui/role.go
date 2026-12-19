package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/superlucky84/wmux/internal/controller"
)

type roleForm struct {
	sessionID  string
	alias      string
	oldRole    string
	provider   string
	input      textinput.Model
	submitting bool
	err        string
}

type sessionRoleMsg struct {
	sessionID string
	alias     string
	role      string
	err       error
}

func (t *Tower) openRole(sessionID string) tea.Cmd {
	if sessionID == "" {
		sessionID = t.selected
	}
	s, ok := t.session(sessionID)
	if !ok {
		t.setNotice("역할을 설정할 세션을 먼저 고르세요.", true)
		return nil
	}
	input := promptInput(max(16, min(56, t.width-20)), "역할 태그  ", "예: backend, reviewer, docs (비우면 해제)")
	input.SetValue(s.Role)
	input.CursorEnd()
	t.role = &roleForm{
		sessionID: s.SessionID,
		alias:     s.Alias,
		oldRole:   s.Role,
		provider:  s.Provider,
		input:     input,
	}
	return nil
}

func (t *Tower) setSessionRoleCmd(sessionID, alias, role string) tea.Cmd {
	backend, towerID := t.backend, t.towerID
	return func() tea.Msg {
		var result struct {
			Alias string `json:"alias"`
			Role  string `json:"role"`
		}
		err := call(backend, 10*time.Second, "session.role", map[string]any{
			"controller_id": towerID,
			"session_id":    sessionID,
			"role":          role,
		}, &result)
		if result.Alias != "" {
			alias = result.Alias
		}
		if err == nil {
			role = result.Role
		}
		return sessionRoleMsg{sessionID: sessionID, alias: alias, role: role, err: err}
	}
}

func (t *Tower) roleKey(msg tea.Msg) tea.Cmd {
	f := t.role
	if f == nil || f.submitting {
		return nil
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "esc":
			t.role = nil
			t.setNotice("역할 설정을 취소했습니다.", false)
			return nil
		case "enter":
			normalized := strings.Join(strings.Fields(f.input.Value()), " ")
			if strings.ContainsFunc(normalized, unicode.IsControl) {
				f.err = "역할 태그에는 제어 문자를 포함할 수 없습니다."
				return nil
			}
			if utf8.RuneCountInString(normalized) > controller.MaxSessionRoleLen {
				f.err = fmt.Sprintf("역할 태그는 %d자 이내로 입력하세요.", controller.MaxSessionRoleLen)
				return nil
			}
			if normalized == f.oldRole {
				t.role = nil
				t.setNotice("역할이 그대로입니다.", false)
				return nil
			}
			f.submitting, f.err = true, ""
			return t.setSessionRoleCmd(f.sessionID, f.alias, normalized)
		}
	}
	var cmd tea.Cmd
	f.input, cmd = f.input.Update(msg)
	return cmd
}

func (t *Tower) roleText() string {
	f := t.role
	if f == nil {
		return ""
	}
	lines := []string{
		fmt.Sprintf("세션: %s (%s)", lipgloss.NewStyle().Foreground(text).Bold(true).Render(f.alias), providerLabel(f.provider)),
		"",
		f.input.View(),
		"",
		dim("• 메인 에이전트가 역할 기반 자연어(예: \"백엔드 끝나면 리뷰어에게\")를 해석할 때 참고합니다."),
		dim("• 세션 카드와 wmux peers에도 함께 표시됩니다. 빈 값으로 저장하면 역할을 해제합니다."),
	}
	if f.submitting {
		lines = append(lines, "", dim("역할을 저장하는 중…"))
	} else {
		lines = append(lines, "", dim("Enter 저장  ·  Ctrl+U 지우기  ·  Esc 취소"))
	}
	if f.err != "" {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(red).Render(f.err))
	}
	return strings.Join(lines, "\n")
}
