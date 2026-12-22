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
	PaneID             string              `json:"pane_id"`
	SessionName        string              `json:"session_name,omitempty"`
	WindowName         string              `json:"window_name,omitempty"`
	Provider           string              `json:"provider"`
	CWD                string              `json:"cwd"`
	JoinedSessionID    string              `json:"joined_session_id"`
	JoinedControllerID string              `json:"joined_controller_id,omitempty"`
	JoinedTowerName    string              `json:"joined_tower_name,omitempty"`
	JoinedAlias        string              `json:"joined_alias,omitempty"`
	JoinedPendingCount int                 `json:"joined_pending_count,omitempty"`
	Binding            *controller.Binding `json:"binding"`
	Status             string              `json:"status"`
}

func (c inviteCandidate) isOtherTower() bool {
	return c.JoinedControllerID != ""
}

type pairingItem struct {
	paneID    string
	alias     string
	sessionID string
	code      string
	copied    bool
}

type inviteForm struct {
	tower, socket string
	candidates    []inviteCandidate
	index         int
	selected      map[string]bool
	fresh         map[string]bool // pane IDs suggested as new agents (suggest.go)
	// preselected is set after the first candidate load: a reload (r, or Esc after an error) keeps what the user
	// selected and only labels new agents, so a suggestion arriving mid-flow cannot switch it to a batch invite.
	preselected  bool
	alias        *textinput.Model
	suggested    string
	loading      bool
	submitting   bool
	pairingCode  string
	invitedID    string
	invitedAlias string
	pairings     []pairingItem
	pairingIdx   int
	copiedNote   string
	err          string
}

func (f *inviteForm) selectedCount() int {
	if f == nil || len(f.selected) == 0 {
		return 0
	}
	n := 0
	for _, c := range f.candidates {
		if f.selected[c.PaneID] {
			n++
		}
	}
	return n
}

type inviteCandidatesMsg struct {
	form *inviteForm
	list []inviteCandidate
	err  error
}

type invitedMsg struct {
	alias, sessionID, code, fromTower string
	err                               error
}

type batchInviteResult struct {
	paneID, provider, alias, sessionID, code string
	err                                      error
}

type batchInvitedMsg struct {
	results []batchInviteResult
}

func (t *Tower) openInvite() tea.Cmd {
	if !t.loaded || t.fatal != "" {
		return nil
	}
	t.invite = &inviteForm{tower: t.towerID, selected: map[string]bool{}}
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
	if prev := strings.TrimSpace(c.JoinedAlias); prev != "" && !strings.ContainsFunc(prev, unicode.IsSpace) && !used[prev] {
		return prev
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

func (t *Tower) submitBatchInvite() tea.Cmd {
	f := t.invite
	existing := append([]controller.SessionSummary(nil), t.sessions()...)
	type item struct {
		candidate inviteCandidate
		alias     string
	}
	var batch []item
	for _, c := range f.candidates {
		if !f.selected[c.PaneID] {
			continue
		}
		alias := suggestAlias(c, existing)
		existing = append(existing, controller.SessionSummary{Alias: alias})
		batch = append(batch, item{candidate: c, alias: alias})
	}
	if len(batch) == 0 {
		return nil
	}
	f.submitting, f.err = true, ""
	tower, socket := f.tower, f.socket
	return func() tea.Msg {
		results := make([]batchInviteResult, 0, len(batch))
		for _, it := range batch {
			params := map[string]any{
				"controller_id":    tower,
				"tmux_socket":      socket,
				"pane_id":          it.candidate.PaneID,
				"alias":            it.alias,
				"expected_binding": it.candidate.Binding,
			}
			if it.candidate.isOtherTower() {
				params["transfer"] = true
			}
			var res struct {
				SessionID   string `json:"session_id"`
				PairingCode string `json:"pairing_code"`
			}
			err := call(t.backend, 15*time.Second, "session.invite", params, &res)
			results = append(results, batchInviteResult{
				paneID:    it.candidate.PaneID,
				provider:  it.candidate.Provider,
				alias:     it.alias,
				sessionID: res.SessionID,
				code:      res.PairingCode,
				err:       err,
			})
		}
		return batchInvitedMsg{results: results}
	}
}

func (t *Tower) inviteKey(msg tea.Msg) tea.Cmd {
	f := t.invite
	if f.submitting {
		return nil
	}
	key, _ := msg.(tea.KeyPressMsg)
	s := commandKey(key)
	switch {
	case len(f.pairings) > 0:
		idx := min(max(0, f.pairingIdx), len(f.pairings)-1)
		cur := f.pairings[idx]
		joinCmd := "!wmux join --code " + cur.code
		switch s {
		case "enter", "esc", "q":
			t.invite = nil
		case "up", "k":
			f.pairingIdx = max(0, f.pairingIdx-1)
		case "down", "j":
			f.pairingIdx = min(len(f.pairings)-1, f.pairingIdx+1)
		case "c":
			f.pairings[idx].copied = true
			return copyPairingCmd(cur.alias, joinCmd)
		case "g":
			// Keep the batch pairing list open so the user can return and connect remaining Codex sessions.
			f.pairings[idx].copied = true
			f.pairingIdx = nextPairingIndex(f.pairings, idx)
			return copyAndJump(joinCmd, cur.alias, cur.sessionID, t.Home)
		}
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
			if candidate.isOtherTower() {
				params["transfer"] = true
			}
			fromTower := candidate.JoinedTowerName
			return func() tea.Msg {
				var result struct {
					SessionID   string `json:"session_id"`
					PairingCode string `json:"pairing_code"`
				}
				err := call(t.backend, 15*time.Second, "session.invite", params, &result)
				return invitedMsg{alias: alias, sessionID: result.SessionID, code: result.PairingCode, fromTower: fromTower, err: err}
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
		case "n":
			t.invite = nil
			return t.openLaunch("")
		case "up", "k":
			f.index = max(0, f.index-1)
		case "down", "j":
			f.index = max(0, min(len(f.candidates)-1, f.index+1))
		case "space":
			if len(f.candidates) > 0 {
				if f.selected == nil {
					f.selected = map[string]bool{}
				}
				paneID := f.candidates[f.index].PaneID
				if f.selected[paneID] {
					delete(f.selected, paneID)
				} else {
					f.selected[paneID] = true
				}
				if f.index+1 < len(f.candidates) {
					f.index++
				}
			}
		case "a":
			if len(f.candidates) > 0 {
				if f.selected == nil {
					f.selected = map[string]bool{}
				}
				// Select-all only targets unjoined panes so other-tower sessions are never moved by accident.
				var unjoined []string
				selectedUnjoined := 0
				for _, c := range f.candidates {
					if c.isOtherTower() {
						continue
					}
					unjoined = append(unjoined, c.PaneID)
					if f.selected[c.PaneID] {
						selectedUnjoined++
					}
				}
				if len(unjoined) > 0 && selectedUnjoined == len(unjoined) {
					for _, pid := range unjoined {
						delete(f.selected, pid)
					}
				} else {
					for _, pid := range unjoined {
						f.selected[pid] = true
					}
				}
			}
		case "r":
			return t.loadInviteCandidates()
		case "enter":
			if len(f.candidates) > 0 {
				if f.selectedCount() > 0 {
					return t.submitBatchInvite()
				}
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
	case len(f.pairings) > 0:
		var lines []string
		lines = append(lines, "일괄 초대 중 일부 Codex 세션은 15분 안에 연결 명령 실행이 필요합니다.", "")
		for i, item := range f.pairings {
			selected := i == f.pairingIdx
			marker := "  "
			if selected {
				marker = "› "
			}
			status := ""
			if item.copied {
				status = "  [복사함]"
			}
			cmd := "!wmux join --code " + item.code
			line := fmt.Sprintf("%s%s (%s)  %s%s", marker, item.alias, item.paneID, cmd, status)
			rowW := max(10, t.width-8)
			line = ansi.Truncate(line, rowW, "…")
			if selected {
				line = lipgloss.NewStyle().Foreground(accent).Background(surface).Bold(true).Width(rowW).Render(line)
			} else if item.copied {
				line = lipgloss.NewStyle().Foreground(muted).Render(line)
			}
			lines = append(lines, line)
		}
		lines = append(lines, "",
			dim("g로 이동해도 이 목록은 닫히지 않으며, 연결이 끝난 세션은 자동으로 사라집니다."),
			keyHint("j/k", "항목 선택", "c", "명령 복사", "g", "복사 후 pane 바로 이동", "Enter/Esc", "닫기"))
		return strings.Join(lines, "\n")
	case f.pairingCode != "":
		pane := f.candidates[f.index].PaneID
		cmd := "!wmux join --code " + f.pairingCode
		return "초대했습니다. " + pane + "의 Codex에서\n15분 안에 아래 명령을 실행하세요.\n\n" +
			lipgloss.NewStyle().Foreground(accent).Bold(true).Render(cmd) + "\n\n" +
			keyHint("c", "명령 복사", "g", "복사 후 해당 pane 바로 이동", "Enter/Esc", "닫기")
	case f.loading:
		return dim("초대할 pane을 불러오는 중…  Esc 닫기")
	case f.submitting:
		return dim("선택한 세션을 초대하는 중…")
	case f.alias != nil:
		candidate := f.candidates[f.index]
		status := "Enter 초대  ·  Tab 추천 별칭 입력  ·  Esc 후보 목록"
		loc := candidateLocation(candidate)
		meta := candidate.PaneID + "  " + providerLabel(candidate.Provider)
		if loc != "" {
			meta += "  " + dim(loc)
		}
		if candidate.CWD != "" {
			meta += "  " + dim(tildePath(candidate.CWD))
		}
		transferNote := ""
		if candidate.isOtherTower() {
			fromName := candidate.JoinedTowerName
			if fromName == "" {
				fromName = candidate.JoinedControllerID
			}
			extra := "원래 CLI·대화는 유지"
			if candidate.JoinedPendingCount > 0 {
				extra += fmt.Sprintf(" · 대기 지시 %d개 취소", candidate.JoinedPendingCount)
			}
			transferNote = "\n\n" + lipgloss.NewStyle().Foreground(gold).Bold(true).Render(
				fmt.Sprintf("▲ '%s'에서 자동 제외·삭제 후 이 관제탑으로 옮깁니다 (%s)", fromName, extra))
			status = "Enter 옮겨 초대  ·  Tab 추천 별칭 입력  ·  Esc 후보 목록"
		}
		errLine := ""
		if f.err != "" {
			errLine = "\n" + lipgloss.NewStyle().Foreground(red).Render(f.err)
		}
		return fmt.Sprintf("%s%s\n\n%s\n\n%s%s", meta, transferNote, f.alias.View(), dim(status), errLine)
	case f.err != "":
		return lipgloss.NewStyle().Foreground(red).Render(f.err) + "\n\n" + keyHint("n", "새 세션 실행", "r", "새로 고침", "Esc", "닫기")
	case len(f.candidates) == 0:
		return "초대할 pane이 없습니다.\n\n" + dim("지원 CLI(Claude·Codex·Antigravity)가 실행 중인 미참가 pane만 표시됩니다.") + "\n\n" + keyHint("n", "새 세션 실행", "r", "새로 고침", "Esc", "닫기")
	}
	visible := max(1, t.height-11)
	start := max(0, f.index-visible+1)
	selCount := f.selectedCount()
	transferSel := 0
	for _, c := range f.candidates {
		if f.selected[c.PaneID] && c.isOtherTower() {
			transferSel++
		}
	}
	headerHint := keyHint("Space", "선택", "a", "미참여 전체 선택", "Enter", "별칭 입력", "n", "새 세션 실행", "r", "새로 고침", "Esc", "닫기")
	if selCount > 0 {
		badge := fmt.Sprintf("%d개 선택됨", selCount)
		if transferSel > 0 {
			badge += fmt.Sprintf(" (다른 탑 이동 %d)", transferSel)
		}
		headerHint = pill(badge, accent, surfaceActive, true) + "  " +
			keyHint("Enter", "일괄 초대(자동 별칭)", "Space", "해제", "a", "미참여 토글")
	}
	lines := []string{ansi.Truncate(headerHint, max(10, t.width-8), "…"), ""}
	rowW := max(10, t.width-8)
	for i, candidate := range f.candidates[start:min(len(f.candidates), start+visible)] {
		selected := start+i == f.index
		checked := f.selected[candidate.PaneID]
		marker := "  "
		if selected {
			marker = "› "
		}
		box := "[ ] "
		if checked {
			box = "[x] "
		}
		loc := candidateLocation(candidate)
		path := tildePath(candidate.CWD)
		var line string
		if loc != "" {
			line = fmt.Sprintf("%s%s%s  %s  [%s]  %s", marker, box, candidate.PaneID, providerLabel(candidate.Provider), loc, path)
		} else {
			line = fmt.Sprintf("%s%s%s  %s  %s", marker, box, candidate.PaneID, providerLabel(candidate.Provider), path)
		}
		if f.fresh[candidate.PaneID] {
			line += "  [새로 감지]"
		}
		if candidate.isOtherTower() {
			fromName := candidate.JoinedTowerName
			if fromName == "" {
				fromName = candidate.JoinedControllerID
			}
			tag := "다른 탑: " + fromName
			if candidate.JoinedAlias != "" {
				tag += " · " + candidate.JoinedAlias
			}
			line += "  [" + tag + "]"
		}
		line = ansi.Truncate(line, rowW, "…")
		switch {
		case selected:
			line = lipgloss.NewStyle().Foreground(accent).Background(surface).Bold(true).Width(rowW).Render(line)
		case checked:
			line = lipgloss.NewStyle().Foreground(green).Render(line)
		case candidate.isOtherTower():
			line = lipgloss.NewStyle().Foreground(gold).Render(line)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func nextPairingIndex(items []pairingItem, current int) int {
	n := len(items)
	if n <= 1 {
		return 0
	}
	for step := 1; step < n; step++ {
		i := (current + step) % n
		if !items[i].copied {
			return i
		}
	}
	return (current + 1) % n
}

func copyPairingCmd(alias, joinCmd string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		where, err := Copier(ctx, joinCmd)
		if err != nil {
			return doneMsg{notice: "코드를 복사하지 못했습니다", err: err}
		}
		prefix := "연결 명령을 복사했습니다"
		if alias != "" {
			prefix = alias + " " + prefix
		}
		return doneMsg{notice: prefix + "(" + where + "): " + joinCmd}
	}
}

func (t *Tower) pruneInvitePairings() {
	f := t.invite
	if f == nil {
		return
	}
	if len(f.pairings) > 0 {
		prevID := ""
		if f.pairingIdx >= 0 && f.pairingIdx < len(f.pairings) {
			prevID = f.pairings[f.pairingIdx].sessionID
		}
		remaining := make([]pairingItem, 0, len(f.pairings))
		pruned := 0
		for _, item := range f.pairings {
			if s, ok := t.session(item.sessionID); ok && !s.PairingPending {
				pruned++
				continue
			}
			remaining = append(remaining, item)
		}
		if pruned == 0 {
			return
		}
		f.pairings = remaining
		if len(remaining) == 0 {
			t.invite = nil
			t.setNotice("모든 Codex 세션의 대화 연결이 완료됐습니다.", false)
			return
		}
		// Keep focus on the same item if it still needs pairing; otherwise move to the first uncopied item.
		newIdx := -1
		for i, item := range remaining {
			if item.sessionID == prevID {
				newIdx = i
				break
			}
		}
		if newIdx < 0 {
			for i, item := range remaining {
				if !item.copied {
					newIdx = i
					break
				}
			}
		}
		if newIdx < 0 {
			newIdx = min(f.pairingIdx, len(remaining)-1)
		}
		f.pairingIdx = max(0, newIdx)
		return
	}
	if f.pairingCode != "" && f.invitedID != "" {
		if s, ok := t.session(f.invitedID); ok && !s.PairingPending {
			t.invite = nil
			t.setNotice(s.Alias+" 대화 연결이 완료됐습니다.", false)
		}
	}
}
