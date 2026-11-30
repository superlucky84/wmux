package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

type inviteCandidate struct {
	PaneID          string              `json:"pane_id"`
	SessionName     string              `json:"session_name,omitempty"`
	WindowName      string              `json:"window_name,omitempty"`
	Provider        string              `json:"provider"`
	CWD             string              `json:"cwd"`
	JoinedSessionID string              `json:"joined_session_id"`
	Binding         *controller.Binding `json:"binding"`
	Status          string              `json:"status"`
}

type inviteForm struct {
	tower, socket string
	candidates    []inviteCandidate
	index         int
	alias         *textinput.Model
	suggested     string
	loading       bool
	submitting    bool
	pairingCode   string
	invitedID     string
	invitedAlias  string
	copiedNote    string
	err           string
}

type inviteCandidatesMsg struct {
	form *inviteForm
	list []inviteCandidate
	err  error
}

type invitedMsg struct {
	alias, sessionID, code string
	err                    error
}

func (t *Tower) openInvite() tea.Cmd {
	if !t.loaded || t.fatal != "" {
		return nil
	}
	t.invite = &inviteForm{tower: t.towerID}
	if t.tower.TmuxServer == "" {
		t.invite.socket, _ = CurrentPane()
	}
	return t.loadInviteCandidates()
}

func (t *Tower) loadInviteCandidates() tea.Cmd {
	f := t.invite
	f.loading, f.err = true, ""
	params := map[string]any{"controller_id": f.tower, "tmux_socket": f.socket}
	return func() tea.Msg {
		var list []inviteCandidate
		err := call(t.backend, 10*time.Second, "session.candidates", params, &list)
		return inviteCandidatesMsg{form: f, list: list, err: err}
	}
}

func suggestAlias(c inviteCandidate, existing []controller.SessionSummary) string {
	used := map[string]bool{}
	for _, s := range existing {
		used[s.Alias] = true
	}
	base := sanitizeAlias(filepath.Base(strings.TrimSpace(c.CWD)))
	if base != "" && base != "." && base != "/" && !used[base] {
		return base
	}
	if base != "" && base != "." && base != "/" {
		for n := 2; n <= 99; n++ {
			cand := base + "-" + strconv.Itoa(n)
			if !used[cand] {
				return cand
			}
		}
	}
	for ch := 'A'; ch <= 'Z'; ch++ {
		cand := string(ch)
		if !used[cand] {
			return cand
		}
	}
	return "S" + strconv.Itoa(len(existing)+1)
}

func sanitizeAlias(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= 20 {
			break
		}
	}
	return b.String()
}

func (t *Tower) inviteKey(msg tea.Msg) tea.Cmd {
	f := t.invite
	if f.submitting {
		return nil
	}
	key, _ := msg.(tea.KeyPressMsg)
	s := commandKey(key)
	switch {
	case f.pairingCode != "":
		joinCmd := "!wmux join --code " + f.pairingCode
		switch s {
		case "enter", "esc", "q":
			t.invite = nil
		case "c":
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				where, err := Copier(ctx, joinCmd)
				if err != nil {
					return doneMsg{notice: "코드를 복사하지 못했습니다", err: err}
				}
				return doneMsg{notice: "연결 명령을 복사했습니다(" + where + "): " + joinCmd}
			}
		case "g":
			sessionID := f.invitedID
			alias := f.invitedAlias
			t.invite = nil
			return copyAndJump(joinCmd, alias, sessionID, t.Home)
		}
	case f.alias != nil:
		switch key.String() {
		case "esc":
			f.alias, f.err = nil, ""
			return t.loadInviteCandidates()
		case "tab":
			if f.alias.Value() == "" && f.suggested != "" {
				f.alias.SetValue(f.suggested)
				f.alias.CursorEnd()
			}
			return nil
		case "enter":
			alias := strings.TrimSpace(f.alias.Value())
			if alias == "" || strings.ContainsFunc(alias, unicode.IsSpace) {
				f.err = "공백 없는 별칭을 입력하세요."
				return nil
			}
			f.submitting, f.err = true, ""
			candidate := f.candidates[f.index]
			params := map[string]any{"controller_id": f.tower, "tmux_socket": f.socket, "pane_id": candidate.PaneID,
				"alias": alias, "expected_binding": candidate.Binding}
			return func() tea.Msg {
				var result struct {
					SessionID   string `json:"session_id"`
					PairingCode string `json:"pairing_code"`
				}
				err := call(t.backend, 10*time.Second, "session.invite", params, &result)
				return invitedMsg{alias: alias, sessionID: result.SessionID, code: result.PairingCode, err: err}
			}
		default:
			var cmd tea.Cmd
			*f.alias, cmd = f.alias.Update(msg)
			return cmd
		}
	case s == "esc" || s == "q":
		t.invite = nil
	case !f.loading:
		switch s {
		case "up", "k":
			f.index = max(0, f.index-1)
		case "down", "j":
			f.index = max(0, min(len(f.candidates)-1, f.index+1))
		case "r":
			return t.loadInviteCandidates()
		case "enter":
			if len(f.candidates) > 0 {
				suggested := suggestAlias(f.candidates[f.index], t.sessions())
				placeholder := "예: " + suggested + " (Tab 자동입력)"
				alias := promptInput(max(1, t.width-20), "별칭  ", placeholder)
				f.alias, f.suggested, f.err = &alias, suggested, ""
			}
		}
	}
	return nil
}

func candidateLocation(c inviteCandidate) string {
	switch {
	case c.SessionName != "" && c.WindowName != "":
		return c.SessionName + ":" + c.WindowName
	case c.SessionName != "":
		return c.SessionName
	case c.WindowName != "":
		return c.WindowName
	default:
		return ""
	}
}

func (t *Tower) inviteText() string {
	f := t.invite
	switch {
	case f.pairingCode != "":
		pane := f.candidates[f.index].PaneID
		cmd := "!wmux join --code " + f.pairingCode
		return "초대했습니다. " + pane + "의 Codex에서\n15분 안에 아래 명령을 실행하세요.\n\n" +
			lipgloss.NewStyle().Foreground(accent).Bold(true).Render(cmd) + "\n\n" +
			dim("c 명령 복사  ·  g 복사 후 해당 pane 바로 이동  ·  Enter/Esc 닫기")
	case f.loading:
		return dim("초대할 pane을 불러오는 중…  Esc 닫기")
	case f.alias != nil:
		candidate := f.candidates[f.index]
		status := "Enter 초대  ·  Tab 추천 별칭 입력  ·  Esc 후보 목록"
		if f.submitting {
			status = "초대하는 중…"
		}
		loc := candidateLocation(candidate)
		meta := candidate.PaneID + "  " + providerLabel(candidate.Provider)
		if loc != "" {
			meta += "  " + dim(loc)
		}
		if candidate.CWD != "" {
			meta += "  " + dim(tildePath(candidate.CWD))
		}
		errLine := ""
		if f.err != "" {
			errLine = "\n" + lipgloss.NewStyle().Foreground(red).Render(f.err)
		}
		return fmt.Sprintf("%s\n\n%s\n\n%s%s", meta, f.alias.View(), dim(status), errLine)
	case f.err != "":
		return lipgloss.NewStyle().Foreground(red).Render(f.err) + "\n\n" + dim("r 새로 고침  Esc 닫기")
	case len(f.candidates) == 0:
		return "초대할 pane이 없습니다.\n\n" + dim("지원 CLI(Claude·Codex·Antigravity)가 실행 중인 미참가 pane만 표시됩니다.") + "\n\n" + dim("r 새로 고침  Esc 닫기")
	}
	visible := max(1, t.height-10)
	start := max(0, f.index-visible+1)
	lines := []string{dim("j/k 선택  ·  Enter 별칭 입력  ·  r 새로 고침  ·  Esc 닫기"), ""}
	for i, candidate := range f.candidates[start:min(len(f.candidates), start+visible)] {
		selected := start+i == f.index
		marker := "  "
		if selected {
			marker = "› "
		}
		loc := candidateLocation(candidate)
		path := tildePath(candidate.CWD)
		var line string
		if loc != "" {
			line = fmt.Sprintf("%s%s  %s  [%s]  %s", marker, candidate.PaneID, providerLabel(candidate.Provider), loc, path)
		} else {
			line = fmt.Sprintf("%s%s  %s  %s", marker, candidate.PaneID, providerLabel(candidate.Provider), path)
		}
		line = ansi.Truncate(line, max(10, t.width-8), "…")
		if selected {
			line = lipgloss.NewStyle().Foreground(accent).Bold(true).Render(line)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
