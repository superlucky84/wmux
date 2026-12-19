package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/templates"
)

type templateForm struct {
	loading           bool
	submitting        bool
	err               string
	list              []templates.Template
	cursor            int
	confirmName       string
	confirmVars       map[string]string
	confirmLaunch     []templates.SessionSpec
	confirmSkipped    []string
	confirmHasActions bool
}

type templatesLoadedMsg struct {
	form *templateForm
	list []templates.Template
	err  error
}

type templatePreparedMsg struct {
	towerID  string
	tmpl     templates.Template
	vars     map[string]string
	toLaunch []templates.SessionSpec
	skipped  []string
	err      error
}

type templateLaunchedMsg struct {
	form       *templateForm
	towerID    string
	name       string
	vars       map[string]string
	hasActions bool
	launched   int
	skipped    int
	pairings   []string
	failed     []string
	err        error
}

type templateProposedMsg struct {
	towerID  string
	name     string
	proposal controller.Proposal
	pairings []string
	err      error
}

// parseTemplateRunArgs parses `/run <name> [key=value ...]` supporting quoted values and unquoted trailing values
// for a single key=value pair (e.g. `/run impl-review-docs topic=로그인 리팩터링`).
func parseTemplateRunArgs(rest string) (name string, vars map[string]string, err error) {
	tokens, err := splitShellLike(rest)
	if err != nil {
		return "", nil, err
	}
	if len(tokens) == 0 {
		return "", nil, nil
	}
	name = tokens[0]
	if err := templates.ValidateName(name); err != nil {
		return "", nil, err
	}
	vars = map[string]string{}
	argTokens := tokens[1:]
	if len(argTokens) == 0 {
		return name, vars, nil
	}
	// Convenience: if only the first argument contains '=' and subsequent tokens do not,
	// treat the rest of the line as part of that variable's value so users don't have to quote spaces.
	if strings.Contains(argTokens[0], "=") {
		anyLaterEq := false
		for _, tok := range argTokens[1:] {
			if strings.Contains(tok, "=") {
				anyLaterEq = true
				break
			}
		}
		if !anyLaterEq && len(argTokens) > 1 {
			k, v, _ := strings.Cut(argTokens[0], "=")
			k = strings.TrimSpace(k)
			if k == "" {
				return "", nil, fmt.Errorf("사용법: /run <프리셋> [변수=값 ...]")
			}
			vars[k] = strings.TrimSpace(v + " " + strings.Join(argTokens[1:], " "))
			return name, vars, nil
		}
	}
	for _, tok := range argTokens {
		k, v, ok := strings.Cut(tok, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			return "", nil, fmt.Errorf("프리셋 변수는 key=value 형식으로 입력하세요: %q", tok)
		}
		vars[k] = v
	}
	return name, vars, nil
}

func splitShellLike(s string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inToken := false
	var quote rune
	escaped := false
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			inToken = true
			continue
		}
		if quote != 0 {
			if r == '\\' && quote == '"' {
				escaped = true
				continue
			}
			if r == quote {
				quote = 0
				continue
			}
			cur.WriteRune(r)
			continue
		}
		switch {
		case r == '"' || r == '\'':
			quote = r
			inToken = true
		case unicode.IsSpace(r):
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("닫히지 않은 따옴표가 있습니다")
	}
	if escaped {
		cur.WriteByte('\\')
		inToken = true
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

func (t *Tower) openTemplates() tea.Cmd {
	f := &templateForm{loading: true}
	t.tmpl = f
	backend := t.backend
	projDir := t.defaultLaunchRoot()
	return func() tea.Msg {
		var list []templates.Template
		err := call(backend, 5*time.Second, "template.list", map[string]any{"project_dir": projDir}, &list)
		return templatesLoadedMsg{form: f, list: list, err: err}
	}
}

func (t *Tower) runTemplate(name string, vars map[string]string) tea.Cmd {
	backend, towerID := t.backend, t.towerID
	projDir := t.defaultLaunchRoot()
	varsCopy := map[string]string{}
	for k, v := range vars {
		varsCopy[k] = v
	}
	t.setNotice(fmt.Sprintf("프리셋 '%s' 준비 중…", name), false)
	return func() tea.Msg {
		var tmpl templates.Template
		if err := call(backend, 5*time.Second, "template.get", map[string]any{
			"name":        name,
			"project_dir": projDir,
		}, &tmpl); err != nil {
			return templatePreparedMsg{towerID: towerID, err: err}
		}
		var toLaunch []templates.SessionSpec
		var skipped []string
		if len(tmpl.Sessions) > 0 {
			var dry struct {
				ToLaunch []templates.SessionSpec `json:"to_launch"`
				Skipped  []string                `json:"skipped"`
			}
			if err := call(backend, 10*time.Second, "template.launch_sessions", map[string]any{
				"controller_id": towerID,
				"name":          name,
				"project_dir":   projDir,
				"default_root":  projDir,
				"vars":          varsCopy,
				"dry_run":       true,
			}, &dry); err != nil {
				return templatePreparedMsg{towerID: towerID, err: err}
			}
			toLaunch, skipped = dry.ToLaunch, dry.Skipped
		}
		return templatePreparedMsg{
			towerID:  towerID,
			tmpl:     tmpl,
			vars:     varsCopy,
			toLaunch: toLaunch,
			skipped:  skipped,
		}
	}
}

func (t *Tower) proposeTemplateCmd(name string, vars map[string]string, pairings []string) tea.Cmd {
	backend, towerID := t.backend, t.towerID
	projDir := t.defaultLaunchRoot()
	varsCopy := map[string]string{}
	for k, v := range vars {
		varsCopy[k] = v
	}
	pairingsCopy := append([]string(nil), pairings...)
	return func() tea.Msg {
		var prop controller.Proposal
		err := call(backend, 15*time.Second, "template.propose", map[string]any{
			"controller_id": towerID,
			"name":          name,
			"project_dir":   projDir,
			"vars":          varsCopy,
		}, &prop)
		return templateProposedMsg{towerID: towerID, name: name, proposal: prop, pairings: pairingsCopy, err: err}
	}
}

func (t *Tower) launchTemplateSessionsCmd(f *templateForm) tea.Cmd {
	backend, towerID := t.backend, t.towerID
	projDir := t.defaultLaunchRoot()
	name := f.confirmName
	hasActions := f.confirmHasActions
	varsCopy := map[string]string{}
	for k, v := range f.confirmVars {
		varsCopy[k] = v
	}
	timeout := time.Duration(len(f.confirmLaunch)+1) * 35 * time.Second
	socket := ""
	if t.tower.TmuxServer == "" {
		socket, _ = CurrentPane()
	}
	return func() tea.Msg {
		var out struct {
			Launched []struct {
				Alias       string `json:"alias"`
				PairingCode string `json:"pairing_code"`
			} `json:"launched"`
			Skipped []string `json:"skipped"`
			Failed  []string `json:"failed"`
		}
		err := call(backend, timeout, "template.launch_sessions", map[string]any{
			"controller_id": towerID,
			"name":          name,
			"project_dir":   projDir,
			"default_root":  projDir,
			"tmux_socket":   socket,
			"vars":          varsCopy,
			"dry_run":       false,
		}, &out)
		var pairings []string
		for _, l := range out.Launched {
			if l.PairingCode != "" {
				pairings = append(pairings, fmt.Sprintf("%s: !wmux join --code %s", l.Alias, l.PairingCode))
			}
		}
		return templateLaunchedMsg{
			form:       f,
			towerID:    towerID,
			name:       name,
			vars:       varsCopy,
			hasActions: hasActions,
			launched:   len(out.Launched),
			skipped:    len(out.Skipped),
			pairings:   pairings,
			failed:     out.Failed,
			err:        err,
		}
	}
}

func (t *Tower) templateKey(k tea.KeyPressMsg) tea.Cmd {
	f := t.tmpl
	if f == nil {
		return nil
	}
	s := commandKey(k)
	if f.submitting {
		return nil
	}
	if f.confirmName != "" {
		switch s {
		case "esc", "q", "n":
			t.tmpl = nil
			t.setNotice("프리셋 세션 실행을 취소했습니다.", false)
			return nil
		case "enter", "y":
			f.submitting = true
			f.err = ""
			return t.launchTemplateSessionsCmd(f)
		}
		return nil
	}
	switch s {
	case "esc", "q":
		t.tmpl = nil
		return nil
	case "up", "k":
		if len(f.list) > 0 {
			f.cursor = (f.cursor + len(f.list) - 1) % len(f.list)
		}
	case "down", "j":
		if len(f.list) > 0 {
			f.cursor = (f.cursor + 1) % len(f.list)
		}
	case "enter":
		if len(f.list) == 0 {
			t.tmpl = nil
			return nil
		}
		chosen := f.list[min(max(0, f.cursor), len(f.list)-1)]
		var reqVars []string
		for _, v := range chosen.Vars {
			if v.Required && v.Default == "" {
				reqVars = append(reqVars, v.Name+"=")
			}
		}
		t.tmpl = nil
		if len(reqVars) > 0 {
			prefill := "/run " + chosen.Name + " " + strings.Join(reqVars, " ")
			t.input.SetValue(prefill)
			t.setCursorOffset(len([]rune(prefill)))
			t.completion = nil
			t.resetInputHistoryNav()
			t.restored = false
			t.draftDirty = time.Now()
			t.focus = focusInput
			if t.narrow() {
				t.tab = 0
			}
			t.setNotice(fmt.Sprintf("프리셋 '%s'의 필수 변수를 입력한 뒤 Enter를 누르세요.", chosen.Name), false)
			return t.input.Focus()
		}
		return t.runTemplate(chosen.Name, nil)
	}
	return nil
}

func (t *Tower) templateText() string {
	f := t.tmpl
	if f == nil {
		return ""
	}
	width := max(20, t.width-10)
	if f.confirmName != "" {
		var lines []string
		lines = append(lines, lipgloss.NewStyle().Foreground(text).Bold(true).Render(fmt.Sprintf("프리셋 '%s' 세션을 실행할까요?", f.confirmName)), "")
		for _, spec := range f.confirmLaunch {
			role := ""
			if spec.Role != "" {
				role = " [" + spec.Role + "]"
			}
			lines = append(lines, fmt.Sprintf("  + %s (%s%s) · %s · %s", spec.Alias, providerLabel(spec.Provider), role, spec.Placement, tildePath(spec.ProjectRoot)))
		}
		if len(f.confirmSkipped) > 0 {
			lines = append(lines, "", dim("이미 참여 중이라 건너뜀: "+strings.Join(f.confirmSkipped, ", ")))
		}
		if f.confirmHasActions {
			lines = append(lines, "", dim("세션 실행 후 워크플로우 제안 창이 이어서 열립니다(승인 전 자동 실행 안 함)."))
		}
		if f.submitting {
			lines = append(lines, "", lipgloss.NewStyle().Foreground(cyan).Render("세션을 실행하는 중…"))
		} else if f.err != "" {
			lines = append(lines, "", lipgloss.NewStyle().Foreground(red).Render(f.err))
		}
		lines = append(lines, "", dim("Enter / y 실행  ·  Esc / n 취소"))
		return strings.Join(lines, "\n")
	}
	if f.loading {
		return dim("프리셋 목록을 불러오는 중…")
	}
	if f.err != "" {
		return lipgloss.NewStyle().Foreground(red).Render("프리셋을 불러오지 못했습니다: " + f.err)
	}
	if len(f.list) == 0 {
		return dim("등록된 프리셋이 없습니다.\nwmux template save --file preset.json 으로 추가할 수 있습니다.")
	}
	var lines []string
	cur := min(max(0, f.cursor), len(f.list)-1)
	for i, item := range f.list {
		prefix := "  "
		nameSt := lipgloss.NewStyle().Foreground(text)
		if i == cur {
			prefix = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ")
			nameSt = lipgloss.NewStyle().Foreground(accent).Bold(true)
		}
		var meta []string
		meta = append(meta, item.Source)
		if len(item.Sessions) > 0 {
			meta = append(meta, fmt.Sprintf("세션 %d", len(item.Sessions)))
		}
		if len(item.Actions) > 0 {
			meta = append(meta, fmt.Sprintf("작업 %d", len(item.Actions)))
		}
		if len(item.Vars) > 0 {
			var vn []string
			for _, v := range item.Vars {
				vn = append(vn, v.Name)
			}
			meta = append(meta, "변수:"+strings.Join(vn, ","))
		}
		row := prefix + nameSt.Render(item.Name) + "  " + lipgloss.NewStyle().Foreground(cyan).Render("["+strings.Join(meta, " · ")+"]")
		if item.Description != "" {
			row += "  " + dim(item.Description)
		}
		lines = append(lines, ansi.Truncate(row, width, "…"))
	}
	lines = append(lines, "", dim("↑↓ 선택  ·  Enter 실행(필수 변수가 있으면 /run 입력창 자동 채움)  ·  Esc 닫기"))
	return strings.Join(lines, "\n")
}
