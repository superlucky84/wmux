package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	"github.com/superlucky84/wmux/internal/tmux"
	"github.com/superlucky84/wmux/internal/transport"
)

var launchProviders = []struct {
	id    string
	label string
}{
	{id: "claude", label: "Claude"},
	{id: "codex", label: "Codex"},
	{id: "antigravity", label: "Antigravity"},
}

var placementOptions = []struct {
	id    string
	label string
}{
	{id: "window", label: "새 창"},
	{id: "split", label: "분할"},
}

// currentPanePath reads the current tmux pane's working directory when running inside tmux.
// Tests override this so unit tests never invoke external tmux commands.
var currentPanePath = func() string {
	socket, pane := CurrentPane()
	if socket == "" || pane == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := tmux.Client{Socket: socket}.Run(ctx, "display-message", "-p", "-t", pane, "#{pane_current_path}")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func normalizeLaunchProvider(raw string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "claude":
		return 0, true
	case "codex":
		return 1, true
	case "antigravity", "agy":
		return 2, true
	default:
		return 0, false
	}
}

func expandHomePath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, strings.TrimPrefix(p, "~/"))
		}
	}
	return filepath.Clean(p)
}

func suggestLaunchAlias(projectRoot string, existing []controller.SessionSummary) string {
	used := map[string]bool{}
	for _, s := range existing {
		used[s.Alias] = true
	}
	base := sanitizeAlias(filepath.Base(strings.TrimSpace(projectRoot)))
	if base != "" && base != "." && base != "/" {
		if !used[base] {
			return base
		}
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

func (t *Tower) defaultLaunchRoot() string {
	if s, ok := t.session(t.selected); ok && strings.TrimSpace(s.ProjectRoot) != "" {
		return s.ProjectRoot
	}
	for _, s := range t.sessions() {
		if strings.TrimSpace(s.ProjectRoot) != "" {
			return s.ProjectRoot
		}
	}
	if p := currentPanePath(); p != "" {
		return p
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		return wd
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return ""
}

type launchForm struct {
	tower, socket string
	focus         int // 0: provider, 1: projectRoot, 2: alias, 3: placement
	providerIdx   int
	projectRoot   textinput.Model
	alias         textinput.Model
	placementIdx  int
	submitting    bool
	launchedID    string
	launchedAlias string
	pairingCode   string
	err           string
}

type launchedMsg struct {
	form      *launchForm
	alias     string
	provider  string
	sessionID string
	epoch     int
	code      string
	err       error
}

func (f *launchForm) selectedProvider() string {
	if f.providerIdx < 0 || f.providerIdx >= len(launchProviders) {
		return launchProviders[0].id
	}
	return launchProviders[f.providerIdx].id
}

func (f *launchForm) selectedPlacement() string {
	if f.placementIdx < 0 || f.placementIdx >= len(placementOptions) {
		return placementOptions[0].id
	}
	return placementOptions[f.placementIdx].id
}

func (f *launchForm) setFocus(idx int) tea.Cmd {
	f.focus = (idx%4 + 4) % 4
	f.projectRoot.Blur()
	f.alias.Blur()
	switch f.focus {
	case 1:
		return f.projectRoot.Focus()
	case 2:
		return f.alias.Focus()
	default:
		return nil
	}
}

func (t *Tower) openLaunch(provider string) tea.Cmd {
	if !t.loaded || t.fatal != "" {
		return nil
	}
	root := t.defaultLaunchRoot()
	inputW := max(16, min(64, t.width-24))
	rootInput := promptInput(inputW, "경로  ", "/절대/프로젝트/경로")
	rootInput.SetValue(root)
	rootInput.CursorEnd()
	rootInput.Blur()

	suggested := suggestLaunchAlias(root, t.sessions())
	aliasInput := promptInput(max(12, min(40, t.width-24)), "별칭  ", "공백 없는 별칭")
	aliasInput.SetValue(suggested)
	aliasInput.CursorEnd()
	aliasInput.Blur()

	provIdx := 0
	initialFocus := 0
	if idx, ok := normalizeLaunchProvider(provider); ok {
		provIdx = idx
		initialFocus = 2
	}
	f := &launchForm{
		tower:       t.towerID,
		providerIdx: provIdx,
		projectRoot: rootInput,
		alias:       aliasInput,
	}
	if t.tower.TmuxServer == "" {
		f.socket, _ = CurrentPane()
	}
	cmd := f.setFocus(initialFocus)
	t.launch = f
	return cmd
}

func (t *Tower) launchKey(msg tea.Msg) tea.Cmd {
	f := t.launch
	if f == nil || f.submitting {
		return nil
	}
	if f.pairingCode != "" {
		key, ok := msg.(tea.KeyPressMsg)
		if !ok {
			return nil
		}
		s := commandKey(key)
		joinCmd := "!wmux join --code " + f.pairingCode
		switch s {
		case "enter", "esc", "q":
			t.launch = nil
		case "c":
			return copyPairingCmd(f.launchedAlias, joinCmd)
		case "g":
			sessionID, alias := f.launchedID, f.launchedAlias
			t.launch = nil
			return copyAndJump(joinCmd, alias, sessionID, t.Home)
		}
		return nil
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		s := commandKey(key)
		switch s {
		case "esc":
			t.launch = nil
			return nil
		case "tab", "down":
			return f.setFocus(f.focus + 1)
		case "shift+tab", "up":
			return f.setFocus(f.focus - 1)
		case "enter":
			return t.submitLaunch()
		}
		switch f.focus {
		case 0:
			switch s {
			case "left", "h":
				f.providerIdx = (f.providerIdx + len(launchProviders) - 1) % len(launchProviders)
				f.err = ""
			case "right", "l", " ", "space":
				f.providerIdx = (f.providerIdx + 1) % len(launchProviders)
				f.err = ""
			case "1", "2", "3":
				f.providerIdx = int(s[0] - '1')
				f.err = ""
			}
			return nil
		case 3:
			switch s {
			case "left", "h":
				f.placementIdx = (f.placementIdx + len(placementOptions) - 1) % len(placementOptions)
				f.err = ""
			case "right", "l", " ", "space":
				f.placementIdx = (f.placementIdx + 1) % len(placementOptions)
				f.err = ""
			case "1", "2":
				f.placementIdx = int(s[0] - '1')
				f.err = ""
			}
			return nil
		}
	}
	var cmd tea.Cmd
	switch f.focus {
	case 1:
		f.projectRoot, cmd = f.projectRoot.Update(msg)
	case 2:
		f.alias, cmd = f.alias.Update(msg)
	}
	return cmd
}

func (t *Tower) splitTargetPane() string {
	curSocket, curPane := CurrentPane()
	if curPane == "" {
		return ""
	}
	if t.tower.TmuxServer != "" && !tmux.SameSocket(curSocket, t.tower.TmuxServer) {
		return ""
	}
	return curPane
}

func (t *Tower) submitLaunch() tea.Cmd {
	f := t.launch
	if f == nil {
		return nil
	}
	root := expandHomePath(f.projectRoot.Value())
	if root == "" || !filepath.IsAbs(root) {
		f.err = "프로젝트 경로는 절대 경로로 입력하세요 (예: ~/project/app)."
		return f.setFocus(1)
	}
	alias := strings.TrimSpace(f.alias.Value())
	if alias == "" || strings.ContainsFunc(alias, unicode.IsSpace) {
		f.err = "공백 없는 별칭을 입력하세요."
		return f.setFocus(2)
	}
	provider := f.selectedProvider()
	placement := f.selectedPlacement()
	target := ""
	if placement == "split" {
		target = t.splitTargetPane()
	}
	f.submitting, f.err = true, ""
	params := map[string]any{
		"controller_id": f.tower,
		"provider":      provider,
		"project_root":  root,
		"alias":         alias,
		"placement":     placement,
		"target":        target,
		"tmux_socket":   f.socket,
	}
	return func() tea.Msg {
		var res struct {
			SessionID   string `json:"session_id"`
			Epoch       int    `json:"epoch"`
			PairingCode string `json:"pairing_code"`
		}
		err := call(t.backend, time.Minute, "session.launch", params, &res)
		return launchedMsg{
			form:      f,
			alias:     alias,
			provider:  provider,
			sessionID: res.SessionID,
			epoch:     res.Epoch,
			code:      res.PairingCode,
			err:       err,
		}
	}
}

func (t *Tower) launchText() string {
	f := t.launch
	if f == nil {
		return ""
	}
	width := max(24, t.width-10)
	if f.pairingCode != "" {
		cmd := "!wmux join --code " + f.pairingCode
		return fmt.Sprintf("새 세션 %s을(를) 실행했습니다.\nCodex 대화 연결을 위해 15분 안에 아래 명령을 실행하세요.\n\n%s\n\n%s",
			lipgloss.NewStyle().Foreground(text).Bold(true).Render(f.launchedAlias),
			lipgloss.NewStyle().Foreground(accent).Bold(true).Render(cmd),
			keyHint("c", "명령 복사", "g", "복사 후 해당 pane 바로 이동", "Enter/Esc", "닫기"))
	}
	rowPrefix := func(idx int) string {
		if f.focus == idx {
			return lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ")
		}
		return "  "
	}
	provChoices := make([]string, 0, len(launchProviders))
	for i, opt := range launchProviders {
		label := fmt.Sprintf("%d.%s", i+1, opt.label)
		if i == f.providerIdx {
			provChoices = append(provChoices, pill(label, accent, surfaceActive, true))
		} else {
			provChoices = append(provChoices, dim(" "+label+" "))
		}
	}
	placeChoices := make([]string, 0, len(placementOptions))
	for i, opt := range placementOptions {
		label := fmt.Sprintf("%d.%s", i+1, opt.label)
		if i == f.placementIdx {
			placeChoices = append(placeChoices, pill(label, accent, surfaceActive, true))
		} else {
			placeChoices = append(placeChoices, dim(" "+label+" "))
		}
	}
	tight := t.height < 22
	appendSection := func(lines []string, line string) []string {
		if !tight {
			lines = append(lines, "")
		}
		return append(lines, ansi.Truncate(line, width, "…"))
	}
	lines := []string{
		ansi.Truncate(rowPrefix(0)+lipgloss.NewStyle().Foreground(keyText).Bold(f.focus == 0).Render("서비스  ")+strings.Join(provChoices, " "), width, "…"),
	}
	lines = appendSection(lines, rowPrefix(1)+f.projectRoot.View())
	lines = append(lines, ansi.Truncate(rowPrefix(2)+f.alias.View(), width, "…"))
	lines = appendSection(lines, rowPrefix(3)+lipgloss.NewStyle().Foreground(keyText).Bold(f.focus == 3).Render("배치    ")+strings.Join(placeChoices, " "))
	if !tight {
		lines = append(lines, "", ansi.Truncate(dim("• 기존 launch 기록과 @wmux_launch 마크로 실행하며 사용자 CLI/tmux 설정은 수정하지 않습니다."), width, "…"))
	}
	if f.submitting {
		lines = appendSection(lines, dim("새 에이전트 세션을 실행하고 결합하는 중… (최대 1분)"))
	} else {
		lines = appendSection(lines, keyHint("↑↓/Tab", "항목 이동", "←→/Space", "옵션 선택", "Enter", "실행", "Esc", "취소"))
	}
	if f.err != "" {
		lines = appendSection(lines, lipgloss.NewStyle().Foreground(red).Render("✕ "+f.err))
	}
	return strings.Join(lines, "\n")
}

func (t *Tower) pruneLaunchPairing() {
	f := t.launch
	if f == nil || f.pairingCode == "" || f.launchedID == "" {
		return
	}
	if s, ok := t.session(f.launchedID); ok && !s.PairingPending {
		t.launch = nil
		t.setNotice(s.Alias+" 대화 연결이 완료됐습니다.", false)
	}
}

type continueForm struct {
	tower, socket string
	sessionID     string
	alias         string
	provider      string
	epoch         int
	activity      controller.Activity
	restart         bool // false: session.resume, true: session.restart (requires explicit confirmation)
	hasRecordedRoot bool
	recordedRoot    string
	focus           int // 0: projectRoot (only when !hasRecordedRoot), 1: placement / confirm
	projectRoot   textinput.Model
	placementIdx  int
	submitting    bool
	pairingCode   string
	newEpoch      int
	err           string
	errCode       string
}

type continuedMsg struct {
	form      *continueForm
	sessionID string
	alias     string
	provider  string
	restart   bool
	epoch     int
	code      string
	err       error
}

func (f *continueForm) selectedPlacement() string {
	if f.placementIdx < 0 || f.placementIdx >= len(placementOptions) {
		return placementOptions[0].id
	}
	return placementOptions[f.placementIdx].id
}

func (f *continueForm) setFocus(idx int) tea.Cmd {
	if f.hasRecordedRoot {
		f.focus = 1
		f.projectRoot.Blur()
		return nil
	}
	f.focus = (idx%2 + 2) % 2
	if f.focus == 0 {
		return f.projectRoot.Focus()
	}
	f.projectRoot.Blur()
	return nil
}

func (t *Tower) openContinue(sessionID string, restart bool) tea.Cmd {
	if !t.loaded || t.fatal != "" {
		return nil
	}
	if sessionID == "" {
		sessionID = t.selected
	}
	s, ok := t.session(sessionID)
	if !ok {
		t.setNotice("대상 세션을 먼저 고르세요.", true)
		return nil
	}
	if restart && s.Epoch == 0 {
		t.setNotice(s.Alias+"는 제외된 세션이라 재시작할 수 없습니다. /resume(재개)으로 원래 대화를 다시 여세요.", true)
		return nil
	}
	recordedRoot := strings.TrimSpace(s.ProjectRoot)
	root := recordedRoot
	initialFocus := 1
	if root == "" {
		root = t.defaultLaunchRoot()
		if !restart {
			initialFocus = 0
		}
	}
	rootInput := promptInput(max(16, min(64, t.width-24)), "경로  ", "/절대/프로젝트/경로")
	rootInput.SetValue(root)
	rootInput.CursorEnd()
	rootInput.Blur()

	f := &continueForm{
		tower:           t.towerID,
		sessionID:       s.SessionID,
		alias:           s.Alias,
		provider:        s.Provider,
		epoch:           s.Epoch,
		activity:        s.Activity,
		restart:         restart,
		hasRecordedRoot: recordedRoot != "",
		recordedRoot:    recordedRoot,
		projectRoot:     rootInput,
	}
	if t.tower.TmuxServer == "" {
		f.socket, _ = CurrentPane()
	}
	cmd := f.setFocus(initialFocus)
	t.cont = f
	return cmd
}

func (t *Tower) continueKey(msg tea.Msg) tea.Cmd {
	f := t.cont
	if f == nil || f.submitting {
		return nil
	}
	if f.pairingCode != "" {
		key, ok := msg.(tea.KeyPressMsg)
		if !ok {
			return nil
		}
		s := commandKey(key)
		joinCmd := "!wmux join --code " + f.pairingCode
		switch s {
		case "enter", "esc", "q":
			t.cont = nil
		case "c":
			return copyPairingCmd(f.alias, joinCmd)
		case "g":
			sessionID, alias := f.sessionID, f.alias
			t.cont = nil
			return copyAndJump(joinCmd, alias, sessionID, t.Home)
		}
		return nil
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		s := commandKey(key)
		switch s {
		case "esc":
			t.cont = nil
			t.setNotice("취소했습니다.", false)
			return nil
		case "tab", "down":
			return f.setFocus(f.focus + 1)
		case "shift+tab", "up":
			return f.setFocus(f.focus - 1)
		case "enter":
			return t.submitContinue()
		}
		if f.focus == 1 {
			switch s {
			case "y":
				if f.restart {
					return t.submitContinue()
				}
			case "n", "q":
				t.cont = nil
				t.setNotice("취소했습니다.", false)
				return nil
			case "r", "R":
				if !f.restart && f.errCode == "agent_running" && f.epoch > 0 {
					f.restart, f.err, f.errCode = true, "", ""
					return nil
				}
			case "u", "U":
				if f.restart && f.errCode == "agent_gone" {
					f.restart, f.err, f.errCode = false, "", ""
					return nil
				}
			case "left", "h":
				f.placementIdx = (f.placementIdx + len(placementOptions) - 1) % len(placementOptions)
				f.err, f.errCode = "", ""
			case "right", "l", " ", "space":
				f.placementIdx = (f.placementIdx + 1) % len(placementOptions)
				f.err, f.errCode = "", ""
			case "1", "2":
				f.placementIdx = int(s[0] - '1')
				f.err, f.errCode = "", ""
			}
			return nil
		}
	}
	if f.focus == 0 {
		var cmd tea.Cmd
		f.projectRoot, cmd = f.projectRoot.Update(msg)
		return cmd
	}
	return nil
}

func (t *Tower) submitContinue() tea.Cmd {
	f := t.cont
	if f == nil {
		return nil
	}
	root := ""
	if !f.hasRecordedRoot {
		root = expandHomePath(f.projectRoot.Value())
		if root == "" || !filepath.IsAbs(root) {
			f.err, f.errCode = "프로젝트 경로는 절대 경로로 입력하세요.", ""
			return f.setFocus(0)
		}
	}
	placement := f.selectedPlacement()
	target := ""
	if placement == "split" {
		target = t.splitTargetPane()
	}
	method := "session.resume"
	if f.restart {
		method = "session.restart"
	}
	f.submitting, f.err, f.errCode = true, "", ""
	params := map[string]any{
		"controller_id": f.tower,
		"session_id":    f.sessionID,
		"project_root":  root,
		"placement":     placement,
		"target":        target,
		"confirm":       f.restart,
		"tmux_socket":   f.socket,
	}
	restart := f.restart
	return func() tea.Msg {
		var res struct {
			SessionID   string `json:"session_id"`
			Epoch       int    `json:"epoch"`
			PairingCode string `json:"pairing_code"`
		}
		err := call(t.backend, time.Minute, method, params, &res)
		return continuedMsg{
			form:      f,
			sessionID: f.sessionID,
			alias:     f.alias,
			provider:  f.provider,
			restart:   restart,
			epoch:     res.Epoch,
			code:      res.PairingCode,
			err:       err,
		}
	}
}

func (t *Tower) continueTitle() string {
	if t.cont != nil && t.cont.restart {
		return "세션 CLI 재시작 확인"
	}
	return "세션 대화 재개"
}

func (t *Tower) continueText() string {
	f := t.cont
	if f == nil {
		return ""
	}
	width := max(24, t.width-10)
	if f.pairingCode != "" {
		cmd := "!wmux join --code " + f.pairingCode
		verb := "재개"
		if f.restart {
			verb = "재시작"
		}
		return fmt.Sprintf("%s 세션의 대화를 %s했습니다 (가입 세대 %d).\nCodex 대화 연결을 위해 15분 안에 아래 명령을 실행하세요.\n\n%s\n\n%s",
			lipgloss.NewStyle().Foreground(text).Bold(true).Render(f.alias),
			verb, f.newEpoch,
			lipgloss.NewStyle().Foreground(accent).Bold(true).Render(cmd),
			keyHint("c", "명령 복사", "g", "복사 후 해당 pane 바로 이동", "Enter/Esc", "닫기"))
	}
	stateLabel := "제외됨"
	if f.epoch > 0 {
		stateLabel = fmt.Sprintf("가입 세대 %d · %s", f.epoch, activityLabel(f.activity))
	}
	rowPrefix := func(idx int) string {
		if f.focus == idx {
			return lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ")
		}
		return "  "
	}
	placeChoices := make([]string, 0, len(placementOptions))
	for i, opt := range placementOptions {
		label := fmt.Sprintf("%d.%s", i+1, opt.label)
		if i == f.placementIdx {
			placeChoices = append(placeChoices, pill(label, accent, surfaceActive, true))
		} else {
			placeChoices = append(placeChoices, dim(" "+label+" "))
		}
	}
	tight := t.height < 22
	appendSection := func(lines []string, line string) []string {
		if !tight {
			lines = append(lines, "")
		}
		return append(lines, ansi.Truncate(line, width, "…"))
	}
	lines := []string{
		ansi.Truncate(fmt.Sprintf("대상 세션: %s (%s · %s)",
			lipgloss.NewStyle().Foreground(text).Bold(true).Render(f.alias),
			providerLabel(f.provider), stateLabel), width, "…"),
	}
	if f.restart {
		lines = appendSection(lines, lipgloss.NewStyle().Foreground(gold).Bold(true).Render("▲ 실행 중인 CLI에 종료 신호(SIGTERM)를 보낸 뒤 같은 대화로 다시 시작합니다."))
		if !tight {
			lines = append(lines,
				ansi.Truncate(dim("• 유휴(idle) 상태에서만 실행되며, 이전 세대의 미전달 지시는 보류됩니다."), width, "…"),
				ansi.Truncate(dim("• CLI가 pane의 직접 프로세스면 같은 자리에서 다시 띄우고, 사용자 설정은 수정하지 않습니다."), width, "…"))
		}
		if f.activity != controller.ActivityIdle {
			lines = append(lines, ansi.Truncate(lipgloss.NewStyle().Foreground(gold).Render("▲ 현재 상태가 '대기'가 아닙니다("+activityLabel(f.activity)+"). 작업 중이면 거절됩니다."), width, "…"))
		}
	} else {
		lines = appendSection(lines, dim("• 종료·제외된 세션의 원래 대화를 새 pane에서 다시 열어 새 가입 세대로 복구합니다."))
		if !tight {
			lines = append(lines, ansi.Truncate(dim("• 이전 세대의 미전달 지시는 보류되며, 사용자 CLI/tmux 설정은 수정하지 않습니다."), width, "…"))
		}
	}
	if f.hasRecordedRoot {
		lines = appendSection(lines, dim("  경로    "+tildePath(f.recordedRoot)+" (기록된 경로 사용)"))
	} else {
		lines = appendSection(lines, rowPrefix(0)+f.projectRoot.View())
	}
	lines = append(lines, ansi.Truncate(rowPrefix(1)+lipgloss.NewStyle().Foreground(keyText).Bold(f.focus == 1).Render("배치    ")+strings.Join(placeChoices, " "), width, "…"))
	if f.submitting {
		verb := "재개하는 중… (최대 1분)"
		if f.restart {
			verb = "CLI를 종료하고 재시작하는 중… (최대 1분)"
		}
		lines = appendSection(lines, dim(verb))
	} else if f.restart {
		if f.hasRecordedRoot {
			lines = appendSection(lines, keyHint("Enter/y", "종료 후 재시작 확인", "←→/Space", "배치 선택", "Esc/n", "취소"))
		} else {
			lines = appendSection(lines, keyHint("Enter/y", "종료 후 재시작 확인", "←→/Space", "배치 선택", "↑↓/Tab", "경로 편집", "Esc/n", "취소"))
		}
	} else {
		if f.hasRecordedRoot {
			lines = appendSection(lines, keyHint("Enter", "대화 재개", "←→/Space", "배치 선택", "Esc", "취소"))
		} else {
			lines = appendSection(lines, keyHint("Enter", "대화 재개", "←→/Space", "배치 선택", "↑↓/Tab", "항목 이동", "Esc", "취소"))
		}
	}
	if f.err != "" {
		lines = appendSection(lines, lipgloss.NewStyle().Foreground(red).Render("✕ "+f.err))
		if !f.restart && f.errCode == "agent_running" && f.epoch > 0 {
			lines = append(lines, ansi.Truncate(lipgloss.NewStyle().Foreground(gold).Render("→ R 키로 실행 중인 CLI 재시작(restart) 확인 화면으로 전환할 수 있습니다."), width, "…"))
		} else if f.restart && f.errCode == "agent_gone" {
			lines = append(lines, ansi.Truncate(lipgloss.NewStyle().Foreground(gold).Render("→ u 키로 종료된 세션 재개(resume) 화면으로 전환할 수 있습니다."), width, "…"))
		}
	}
	return strings.Join(lines, "\n")
}

func (t *Tower) pruneContinuePairing() {
	f := t.cont
	if f == nil || f.pairingCode == "" || f.sessionID == "" || f.newEpoch <= 0 {
		return
	}
	// Only auto-close once the snapshot reflects the new epoch created by resume/restart,
	// so an in-flight snapshot from the previous epoch never dismisses the pairing screen early.
	if s, ok := t.session(f.sessionID); ok && s.Epoch >= f.newEpoch && !s.PairingPending {
		t.cont = nil
		t.setNotice(s.Alias+" 대화 연결이 완료됐습니다.", false)
	}
}

func transportErrorCode(err error) string {
	var protoErr *transport.Error
	if errors.As(err, &protoErr) {
		return protoErr.Code
	}
	return ""
}
