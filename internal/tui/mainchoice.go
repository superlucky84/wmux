package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// noMainLabel marks a tower without a main agent wherever towers are named (RQ-56).
const noMainLabel = "⚠ 메인 없음"

// mainChooser is the service and model part shared by the new-tower form and the /main screen.
type mainChooser struct {
	eventEffort int // index into store.EventEfforts for event creation only
	providers   []mainProviderOption
	required    bool // no "없음" choice: the screen exists to pick one
	providerIdx int  // index into options()
	modelIdx    int  // 0: CLI 기본값, 1..: models[provider].Models
	models      map[string]modelListResult
	modelErr    map[string]string
	loadingProv map[string]bool
}

type mainModelsMsg struct {
	chooser  *mainChooser
	provider string
	list     modelListResult
	err      error
}

func newMainChooser(required bool) *mainChooser {
	return &mainChooser{
		required:    required,
		models:      map[string]modelListResult{},
		modelErr:    map[string]string{},
		loadingProv: map[string]bool{},
	}
}

func (c *mainChooser) options() []mainProviderOption {
	if c.providers != nil {
		return c.providers
	}
	if c.required {
		return mainProviderOptions[1:]
	}
	return mainProviderOptions
}

func (c *mainChooser) selectedProvider() string {
	options := c.options()
	if c.providerIdx < 0 || c.providerIdx >= len(options) {
		return ""
	}
	return options[c.providerIdx].id
}

func (c *mainChooser) modelChoices() []string {
	prov := c.selectedProvider()
	if prov == "" {
		return nil
	}
	choices := []string{""} // "" = CLI 기본값
	if list, ok := c.models[prov]; ok {
		for _, m := range list.Models {
			if m.ID != "" {
				choices = append(choices, m.ID)
			}
		}
	}
	return choices
}

func (c *mainChooser) selectedModel() string {
	choices := c.modelChoices()
	if len(choices) == 0 || c.modelIdx < 0 || c.modelIdx >= len(choices) {
		return ""
	}
	return choices[c.modelIdx]
}

// load asks for the chosen service's models once.
func (c *mainChooser) load(b Backend) tea.Cmd {
	provider := c.selectedProvider()
	if provider == "" {
		return nil
	}
	if _, loaded := c.models[provider]; loaded || c.loadingProv[provider] {
		return nil
	}
	c.loadingProv[provider] = true
	return func() tea.Msg {
		var list modelListResult
		err := call(b, 15*time.Second, "models.list", map[string]any{"provider": provider}, &list)
		return mainModelsMsg{chooser: c, provider: provider, list: list, err: err}
	}
}

func (c *mainChooser) loaded(msg mainModelsMsg) {
	delete(c.loadingProv, msg.provider)
	if msg.err != nil {
		c.modelErr[msg.provider] = msg.err.Error()
	} else {
		delete(c.modelErr, msg.provider)
		c.models[msg.provider] = msg.list
	}
	if c.selectedProvider() == msg.provider && c.modelIdx >= len(c.modelChoices()) {
		c.modelIdx = 0
	}
}

// providerKey moves the service choice with arrows, h/l, Space or its number; it reports whether it changed.
func (c *mainChooser) providerKey(s string) bool {
	n := len(c.options())
	switch s {
	case "left", "h":
		c.providerIdx = (c.providerIdx + n - 1) % n
	case "right", "l", " ", "space":
		c.providerIdx = (c.providerIdx + 1) % n
	case "1", "2", "3", "4":
		idx := int(s[0] - '1')
		if idx >= n {
			return false
		}
		c.providerIdx = idx
	default:
		return false
	}
	c.modelIdx = 0
	return true
}

func (c *mainChooser) modelKey(s string) {
	n := len(c.modelChoices())
	if n == 0 {
		return
	}
	switch s {
	case "left", "h":
		c.modelIdx = (c.modelIdx + n - 1) % n
	case "right", "l", " ", "space":
		c.modelIdx = (c.modelIdx + 1) % n
	}
}

func chooserPrefix(focused bool) string {
	if focused {
		return lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ")
	}
	return "  "
}

func chooserChip(label string, chosen, focused bool) string {
	switch {
	case !chosen:
		return dim(label)
	case focused:
		return lipgloss.NewStyle().Foreground(accent).Bold(true).Render("[" + label + "]")
	}
	return lipgloss.NewStyle().Foreground(cyan).Bold(true).Render("[" + label + "]")
}

func (c *mainChooser) providerLine(focused bool, width int) string {
	var chips []string
	for i, opt := range c.options() {
		chips = append(chips, chooserChip(opt.label, i == c.providerIdx, focused))
	}
	return ansi.Truncate(chooserPrefix(focused)+"메인  "+strings.Join(chips, "  "), width, "…")
}

func (c *mainChooser) modelLine(focused bool, width int) string {
	prov := c.selectedProvider()
	var view string
	switch {
	case c.loadingProv[prov]:
		view = dim("모델 목록 확인 중…")
	case c.modelErr[prov] != "":
		view = lipgloss.NewStyle().Foreground(gold).Render("기본값") + "  " + dim("("+c.modelErr[prov]+")")
	default:
		var chips []string
		for i, id := range c.modelChoices() {
			if id == "" {
				id = "기본값"
			}
			chips = append(chips, chooserChip(id, i == c.modelIdx, focused))
		}
		view = strings.Join(chips, "  ")
		if list, ok := c.models[prov]; ok {
			switch list.Login {
			case "logged_in":
				view += "  " + lipgloss.NewStyle().Foreground(green).Render("로그인됨")
			case "not_logged_in", "not_installed":
				view += "  " + lipgloss.NewStyle().Foreground(red).Render(list.Login)
			}
		}
	}
	return ansi.Truncate(chooserPrefix(focused)+"모델  "+view, width, "…")
}

// mainForm is the /main screen: it picks the main agent of a tower that has none (RQ-56).
type mainForm struct {
	*mainChooser
	tower      string
	focus      int // 0: service, 1: model
	submitting bool
	err        string
}

type mainSetMsg struct {
	tower, provider, model string
	err                    error
}

func mainLabel(provider, model string) string {
	if model == "" {
		model = "기본값"
	}
	return providerLabel(provider) + " / " + model
}

func (t *Tower) openMain() tea.Cmd {
	if !t.loaded || t.fatal != "" {
		return nil
	}
	if t.hasMain() {
		t.setNotice("이 관제탑의 메인은 이미 "+mainLabel(t.tower.MainProvider, t.tower.MainModel)+"입니다. 모델은 wmux tower main "+t.tower.MainProvider+" --model 모델 --tower "+t.towerID+"로 바꿀 수 있습니다.", false)
		return nil
	}
	t.mainForm = &mainForm{mainChooser: newMainChooser(true), tower: t.towerID}
	return t.mainForm.load(t.backend)
}

func (t *Tower) mainFormKey(msg tea.Msg) tea.Cmd {
	f := t.mainForm
	key, ok := msg.(tea.KeyPressMsg)
	if f == nil || f.submitting || !ok {
		return nil
	}
	s := commandKey(key)
	switch s {
	case "esc", "q":
		t.mainForm = nil
		return nil
	case "tab", "down", "j", "shift+tab", "up", "k":
		f.focus = 1 - f.focus
		return nil
	case "enter":
		f.submitting, f.err = true, ""
		backend, tower, provider, model := t.backend, f.tower, f.selectedProvider(), f.selectedModel()
		return func() tea.Msg {
			err := call(backend, 40*time.Second, "tower.set_main", map[string]any{
				"controller_id": tower, "main_provider": provider, "main_model": model,
			}, nil)
			return mainSetMsg{tower: tower, provider: provider, model: model, err: err}
		}
	}
	if f.focus == 1 {
		f.modelKey(s)
		return nil
	}
	if f.providerKey(s) {
		f.err = ""
		return f.load(t.backend)
	}
	return nil
}

func (t *Tower) mainSet(msg mainSetMsg) tea.Cmd {
	if msg.tower != t.towerID {
		return nil
	}
	if msg.err != nil {
		if t.mainForm != nil {
			t.mainForm.submitting, t.mainForm.err = false, "메인을 정하지 못했습니다: "+msg.err.Error()
		} else {
			t.setNotice("메인을 정하지 못했습니다: "+msg.err.Error(), true)
		}
		return nil
	}
	t.mainForm = nil
	t.setNotice("메인을 정했습니다: "+mainLabel(msg.provider, msg.model)+" · 이제 !별칭 없이 쓴 글은 메인에게 갑니다.", false)
	return tea.Batch(loadSnapshot(t.backend), loadHistory(t.backend, t.towerID))
}

func (t *Tower) mainFormText() string {
	f := t.mainForm
	if f == nil {
		return ""
	}
	w := max(16, t.width-10)
	lines := []string{
		"", f.providerLine(f.focus == 0, w), f.modelLine(f.focus == 1, w), "",
		dim("• 메인을 정하면 입력창에 자연어로 시킬 수 있고, 메인은 계획을 제안만 합니다(확인해야 등록)."),
		dim("• 정한 뒤 !별칭 없이 쓴 글은 고른 세션이 아니라 메인에게 갑니다."),
		dim("• 메인에게 말할 때마다 고른 서비스의 사용량을 씁니다. 정한 뒤 다른 서비스로는 아직 바꿀 수 없습니다."),
		"",
	}
	if f.submitting {
		lines = append(lines, dim("메인을 확인하고 저장하는 중…"))
	} else {
		lines = append(lines, dim("Enter 저장  ·  ↑↓ 항목 이동  ·  ←→ 메인·모델 선택  ·  Esc 취소"))
	}
	if f.err != "" {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(red).Render(ansi.Hardwrap(f.err, w, true)))
	}
	return strings.Join(lines, "\n")
}
