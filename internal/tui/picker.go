package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
)

// Mover is the tmux side of the list layer (an interface so tests can stand in for a server).
type Mover interface {
	Plan(ctx context.Context, r tmux.MoveRequest) (tmux.Plan, error)
	EnableActivePane(ctx context.Context, client string) error
	Run(ctx context.Context, args ...string) (string, error)
	Server(ctx context.Context) (tmux.Server, error)
}

// PickerConfig is the popup's context: who pressed the key, on which server, and where the route goes.
type PickerConfig struct {
	Home       string
	CallerName string
	CallerPID  int
	CallerPane string
	RoutePath  string
	Binary     string // wmux, for opening a tower screen that is not running
	Socket     string // the popup's tmux server
	// Select is a session to select first (left by GoTo for this client; DC-48 "copy and go").
	Select string
	// AutoJump is a row ID ("session:<id>" or "tower:<id>") to immediately attempt moving to on load
	// (used when a direct 1-step jump hit a safety hold and opened the popup to show the confirmation).
	AutoJump string
}

// StoredView is a caller's view as kept in tmux-views.json, with the server it lives on.
type StoredView struct {
	Socket string    `json:"socket"`
	View   tmux.View `json:"view"`
}

// CleanupViews removes empty views that are still exactly wmux's (DESIGN 11.1: while a tower screen runs, on its
// refresh; otherwise at the next popup). A view that is in use, changed or whose original is gone is kept.
func CleanupViews(ctx context.Context, home string) (removed int) {
	path := filepath.Join(home, "tmux-views.json")
	views := map[string]StoredView{}
	if found, err := store.ReadPrivateJSON(path, &views); err != nil || !found {
		return 0
	}
	changed := false
	for key, v := range views {
		if v.Socket == "" {
			continue
		}
		switch (tmux.Client{Socket: v.Socket}).ReleaseView(ctx, v.View) {
		case "removed":
			removed++
			fallthrough
		case "already_absent":
			delete(views, key)
			changed = true
		}
	}
	if changed {
		store.WritePrivateJSON(path, views)
	}
	return removed
}

// Picker is the list layer (DESIGN 11.1): towers, then their sessions.
type Picker struct {
	backend Backend
	mover   Mover
	cfg     PickerConfig

	width, height int
	snap          controller.Snapshot
	loaded        bool
	refreshing    bool
	panes         map[string]string // session_id -> "server|pane"
	agents        *agentList
	server        string // key of this popup's tmux server
	currentRow    string // row id of the calling pane, if any
	lastTower     string // tower_id last entered by the user (restored on reopen)
	cursor        string // row id
	query         string
	searching     bool
	attentionOnly bool // the attention list (DC-37): sessions waiting for a question, permission or an error
	collapsed     map[string]bool
	hold          *tmux.Hold
	holdFor       pickerRow
	preview       []string
	notice        string
	create        *towerCreateForm
	deleting      *pickerDeleteState
	done          bool
	Result        string // what happened, for the caller of the program
}

type pickerDeleteState struct {
	towerID     string
	sessionID   string // empty when deleting a tower
	name        string
	activeCount int
	busy        bool
	err         string
}

type pickerDeletedMsg struct {
	towerID   string
	sessionID string
	err       error
}

type pickerRow struct {
	id, towerID, sessionID string
	label                  string
	header, foreign        bool
	session                *controller.SessionSummary
	agent                  *agentTarget
	attention              int
}

type pickerLoadedMsg struct {
	snap   controller.Snapshot
	panes  map[string]string
	server string
	err    error
}

type planMsg struct {
	row  pickerRow
	plan tmux.Plan
	err  error
}

var mainProviderOptions = []struct {
	id, label string
}{
	{"", "없음"},
	{"claude", "Claude"},
	{"codex", "Codex"},
	{"antigravity", "Antigravity"},
}

type modelChoice struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

type modelListResult struct {
	Provider string        `json:"provider"`
	Listed   bool          `json:"listed"`
	Models   []modelChoice `json:"models"`
	Login    string        `json:"login"`
	Detail   string        `json:"detail,omitempty"`
}

type towerCreateModelsMsg struct {
	form     *towerCreateForm
	provider string
	list     modelListResult
	err      error
}

type towerCreateForm struct {
	name        textinput.Model
	focus       int // 0: name, 1: main provider, 2: main model
	providerIdx int // index into mainProviderOptions
	modelIdx    int // 0: CLI 기본값, 1..: models[provider].Models
	models      map[string]modelListResult
	modelErr    map[string]string
	loadingProv map[string]bool
	busy        bool
	err         string
}

func newTowerCreateForm(width int) *towerCreateForm {
	return &towerCreateForm{
		name:        promptInput(max(1, width-14), "이름  ", "예: 프로젝트 이름"),
		models:      map[string]modelListResult{},
		modelErr:    map[string]string{},
		loadingProv: map[string]bool{},
	}
}

func (f *towerCreateForm) selectedProvider() string {
	if f.providerIdx < 0 || f.providerIdx >= len(mainProviderOptions) {
		return ""
	}
	return mainProviderOptions[f.providerIdx].id
}

func (f *towerCreateForm) modelChoices() []string {
	prov := f.selectedProvider()
	if prov == "" {
		return nil
	}
	choices := []string{""} // "" = CLI 기본값
	if list, ok := f.models[prov]; ok {
		for _, m := range list.Models {
			if m.ID != "" {
				choices = append(choices, m.ID)
			}
		}
	}
	return choices
}

func (f *towerCreateForm) selectedModel() string {
	choices := f.modelChoices()
	if len(choices) == 0 || f.modelIdx < 0 || f.modelIdx >= len(choices) {
		return ""
	}
	return choices[f.modelIdx]
}

type towerCreatedMsg struct {
	tower controller.Controller
	err   error
}

// NewPicker builds the list layer. Folds and the last entered tower are read from the state folder.
func NewPicker(b Backend, m Mover, cfg PickerConfig, width, height int) *Picker {
	p := &Picker{backend: b, mover: m, cfg: cfg, width: width, height: height,
		collapsed: map[string]bool{}, lastTower: LoadLastTower(cfg.Home)}
	store.ReadPrivateJSON(p.foldPath(), &p.collapsed)
	return p
}

func (p *Picker) foldPath() string  { return filepath.Join(p.cfg.Home, "picker-folds.json") }
func (p *Picker) allowPath() string { return filepath.Join(p.cfg.Home, "tmux-allow.json") }
func (p *Picker) viewPath() string  { return filepath.Join(p.cfg.Home, "tmux-views.json") }

func (p *Picker) Init() tea.Cmd {
	return func() tea.Msg {
		var msg pickerLoadedMsg
		if msg.err = call(p.backend, 10*time.Second, "snapshot", struct{}{}, &msg.snap); msg.err != nil {
			return msg
		}
		call(p.backend, 10*time.Second, "sessions.panes", struct{}{}, &msg.panes)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if server, err := p.mover.Server(ctx); err == nil {
			msg.server = server.Key()
		}
		return msg
	}
}

func (p *Picker) towerOnThisServer(t controller.TowerSummary) bool {
	if p.server == "" {
		return true
	}
	for _, s := range t.Sessions {
		if pane, ok := p.panes[s.SessionID]; ok {
			return strings.HasPrefix(pane, p.server+"|")
		}
	}
	return true // no member to tell; moving to its screen is checked when chosen
}

// rows lists tower sessions and any additional running agents. Search includes folded tower sessions.
func (p *Picker) rows() []pickerRow {
	var rows []pickerRow
	query := strings.ToLower(strings.TrimSpace(p.query))
	for _, t := range p.snap.Towers {
		main := "메인 없음"
		if t.MainProvider != "" {
			model := t.MainModel
			if model == "" {
				model = "모델 불명"
			}
			main = "메인 " + providerLabel(t.MainProvider) + " / " + model
		}
		groupMatch := query == "" || strings.Contains(strings.ToLower(t.Name+" "+main), query)
		var children []pickerRow
		attention, unread := 0, 0
		for _, s := range t.Sessions {
			sess := s
			state := sessionActivityDisplay(s)
			if needsAttention(s.Activity) || s.Attention > 0 {
				attention++
			}
			if isUnreadReply(s) {
				unread++
			}
			icon, _ := activityStyle(s)
			label := fmt.Sprintf("    %s %s  %s  %s", icon, s.Alias, providerLabel(s.Provider), state)
			if proj := shortProject(s.ProjectRoot); proj != "" {
				label += "  " + proj
			}
			if s.Attention > 0 {
				label += fmt.Sprintf("  주의 %d", s.Attention)
			}
			needs := needsAttention(s.Activity) || s.Attention > 0 || isUnreadReply(s)
			if p.attentionOnly && !needs {
				continue
			}
			if groupMatch || strings.Contains(strings.ToLower(label), query) {
				children = append(children, pickerRow{id: "session:" + s.SessionID, towerID: t.ID, sessionID: s.SessionID,
					label: label, session: &sess, attention: s.Attention})
			}
		}
		if (!groupMatch || p.attentionOnly) && len(children) == 0 {
			continue
		}
		folded := p.collapsed[t.ID] && query == "" && !p.attentionOnly
		arrow := "▾"
		if folded {
			arrow = "▸"
		}
		foreign := !p.towerOnThisServer(t)
		label := fmt.Sprintf("%s %s  [%s]  %d 세션 · 주의 %d", arrow, t.Name, main, len(t.Sessions), attention)
		if unread > 0 {
			label += fmt.Sprintf(" · 새 응답 %d", unread)
		}
		if foreign {
			label += "  (다른 tmux 서버)"
		}
		rows = append(rows, pickerRow{id: "tower:" + t.ID, towerID: t.ID, label: label, header: true, foreign: foreign, attention: attention})
		if !folded {
			for i := range children {
				children[i].foreign = foreign
			}
			rows = append(rows, children...)
		}
	}
	return rows
}

// allRows ignores folds so a direct jump can find a session even inside a collapsed tower.
func (p *Picker) allRows() []pickerRow {
	saved := p.collapsed
	p.collapsed = map[string]bool{}
	rows := p.rows()
	p.collapsed = saved
	return rows
}

// PlanDirectJump plans a 1-step guarded move for a picker row without opening a
// popup. When no hold is needed it updates tmux-views.json and writes cfg.RoutePath directly so the caller's
// tmux key binding can source it immediately (DESIGN 11.4, DC-50).
func PlanDirectJump(ctx context.Context, b Backend, m Mover, cfg PickerConfig, targetID string) (tmux.Plan, *tmux.Hold, error) {
	targetID = jumpRowID(targetID)
	p := NewPicker(b, m, cfg, 100, 30)
	var row pickerRow
	if strings.HasPrefix(targetID, agentRowPrefix) {
		row = agentRow(targetID)
	} else {
		if err := call(b, 10*time.Second, "snapshot", struct{}{}, &p.snap); err != nil {
			return tmux.Plan{}, nil, err
		}
		call(b, 10*time.Second, "sessions.panes", struct{}{}, &p.panes)
		if server, err := m.Server(ctx); err == nil {
			p.server = server.Key()
		}
		for _, r := range p.allRows() {
			if r.id == targetID {
				row = r
				break
			}
		}
	}
	if row.id == "" {
		return tmux.Plan{}, &tmux.Hold{Code: "not_found", Message: "이동할 대상을 찾지 못했습니다."}, nil
	}
	if row.foreign {
		return tmux.Plan{}, &tmux.Hold{Code: "other_server", Message: "이 관제탑은 다른 tmux 서버에 있어 이 화면에서 옮길 수 없습니다."}, nil
	}
	target, err := p.targetOf(ctx, row)
	var hold *tmux.Hold
	if errors.As(err, &hold) {
		return tmux.Plan{}, hold, nil
	}
	if err != nil {
		return tmux.Plan{}, nil, err
	}
	var allow tmux.Allow
	store.ReadPrivateJSON(p.allowPath(), &allow)
	views := map[string]StoredView{}
	store.ReadPrivateJSON(p.viewPath(), &views)
	req := tmux.MoveRequest{CallerName: cfg.CallerName, CallerPID: cfg.CallerPID, Target: target, Allow: allow,
		ViewFor: func(original string) *tmux.View {
			if v, ok := views[p.viewKey(original)]; ok {
				return &v.View
			}
			return nil
		}}
	plan, err := m.Plan(ctx, req)
	if errors.As(err, &hold) {
		if hold.Code == "view_changed_group" {
			allow.ApprovedHooks = slices.DeleteFunc(allow.ApprovedHooks, func(a tmux.Hook) bool {
				return slices.ContainsFunc(hold.Hooks, func(x tmux.Hook) bool { return x.Key() == a.Key() })
			})
			store.WritePrivateJSON(p.allowPath(), allow)
		}
		return tmux.Plan{}, hold, nil
	}
	if err != nil {
		return tmux.Plan{}, nil, err
	}
	key := p.viewKey(plan.ViewOriginal())
	if plan.View != nil {
		views[key] = StoredView{Socket: cfg.Socket, View: *plan.View}
	} else {
		delete(views, key)
	}
	store.WritePrivateJSON(p.viewPath(), views)
	if err := store.WritePrivateFile(cfg.RoutePath, []byte(plan.Command)); err != nil {
		return tmux.Plan{}, nil, err
	}
	if row.header && row.towerID != "" {
		SaveLastTower(cfg.Home, row.towerID)
	}
	return plan, nil, nil
}

func rowIndex(rows []pickerRow, id string) int {
	for i, r := range rows {
		if r.id == id {
			return i
		}
	}
	return 0
}

func (p *Picker) firstRow() {
	rows := p.rows()
	p.cursor = ""
	p.currentRow = ""
	if len(rows) > 0 {
		p.cursor = rows[0].id
	}
	// The calling pane's own row comes first: a member session, or a tower's screen.
	for id, pane := range p.panes {
		if pane == p.server+"|"+p.cfg.CallerPane {
			p.cursor = "session:" + id
			p.currentRow = "session:" + id
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if p.cfg.CallerPane != "" {
		if out, err := p.mover.Run(ctx, "display-message", "-p", "-t", p.cfg.CallerPane, "#{@wmux_tower}"); err == nil && strings.TrimSpace(out) != "" {
			p.cursor = "tower:" + strings.TrimSpace(out)
			p.currentRow = "tower:" + strings.TrimSpace(out)
		}
	}
	// When invoked outside a tower or joined session, restore the cursor to the last entered tower.
	if p.currentRow == "" && p.lastTower != "" && slices.ContainsFunc(rows, func(r pickerRow) bool { return r.id == "tower:"+p.lastTower }) {
		p.cursor = "tower:" + p.lastTower
	}
	if p.cfg.Select != "" && slices.ContainsFunc(rows, func(r pickerRow) bool { return r.id == "session:"+p.cfg.Select }) {
		p.cursor = "session:" + p.cfg.Select
	}
	if p.cfg.AutoJump != "" {
		target := jumpRowID(p.cfg.AutoJump)
		if slices.ContainsFunc(rows, func(r pickerRow) bool { return r.id == target }) {
			p.cursor = target
		}
	}
	if !slices.ContainsFunc(rows, func(r pickerRow) bool { return r.id == p.cursor }) && len(rows) > 0 {
		p.cursor = rows[0].id
	}
}

func (p *Picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
		if p.create != nil {
			p.create.name.SetWidth(max(1, p.width-14))
		}
	case pickerLoadedMsg:
		p.refreshing = false
		if msg.err != nil {
			p.notice = "데몬에서 목록을 읽지 못했습니다: " + msg.err.Error() + " (wmux daemon run)"
			return p, nil
		}
		firstLoad := !p.loaded
		p.snap, p.panes, p.server, p.loaded = msg.snap, msg.panes, msg.server, true
		if firstLoad {
			p.firstRow()
		} else {
			p.ensureSelection()
		}
		if p.cfg.AutoJump != "" {
			target := jumpRowID(p.cfg.AutoJump)
			p.cfg.AutoJump = ""
			if strings.HasPrefix(target, agentRowPrefix) {
				if r := agentRow(target); r.agent != nil {
					return p, p.choose(r, tmux.MoveRequest{})
				}
			}
			for _, r := range p.allRows() {
				if r.id == target {
					return p, p.choose(r, tmux.MoveRequest{})
				}
			}
			p.notice = "이동할 대상을 찾지 못했습니다."
		}
		return p, nil
	case agentsLoadedMsg:
		if p.agents != nil && p.agents == msg.request {
			*p.agents = msg.list
			p.ensureSelection()
		}
	case planMsg:
		return p, p.planned(msg)
	case towerCreateModelsMsg:
		if p.create != msg.form {
			return p, nil
		}
		delete(p.create.loadingProv, msg.provider)
		if msg.err != nil {
			p.create.modelErr[msg.provider] = msg.err.Error()
		} else {
			delete(p.create.modelErr, msg.provider)
			p.create.models[msg.provider] = msg.list
		}
		if p.create.selectedProvider() == msg.provider {
			if choices := p.create.modelChoices(); p.create.modelIdx >= len(choices) {
				p.create.modelIdx = 0
			}
		}
		return p, nil
	case towerCreatedMsg:
		if msg.err != nil {
			p.create.busy, p.create.err = false, "관제탑을 만들지 못했습니다. "+msg.err.Error()
			return p, nil
		}
		p.create, p.notice = nil, ""
		p.snap.Towers = append(p.snap.Towers, controller.TowerSummary{Controller: msg.tower})
		p.searching, p.query, p.attentionOnly = false, "", false
		p.cursor = "tower:" + msg.tower.ID
	case pickerDeletedMsg:
		if p.deleting == nil {
			return p, nil
		}
		if msg.err != nil {
			p.deleting.busy = false
			p.deleting.err = "삭제하지 못했습니다: " + msg.err.Error()
			return p, nil
		}
		p.deleting = nil
		if msg.sessionID == "" {
			p.snap.Towers = slices.DeleteFunc(p.snap.Towers, func(t controller.TowerSummary) bool { return t.ID == msg.towerID })
			delete(p.collapsed, msg.towerID)
			store.WritePrivateJSON(p.foldPath(), p.collapsed)
			ClearLastTower(p.cfg.Home, msg.towerID)
			if p.lastTower == msg.towerID {
				p.lastTower = ""
			}
			p.notice = "관제탑을 삭제했습니다. 원래 CLI와 대화는 유지됩니다."
		} else {
			for i := range p.snap.Towers {
				if p.snap.Towers[i].ID == msg.towerID {
					p.snap.Towers[i].Sessions = slices.DeleteFunc(p.snap.Towers[i].Sessions, func(s controller.SessionSummary) bool {
						return s.SessionID == msg.sessionID
					})
				}
			}
			p.notice = "제외된 세션을 목록에서 삭제했습니다."
		}
		rows := p.rows()
		if !slices.ContainsFunc(rows, func(r pickerRow) bool { return r.id == p.cursor }) {
			if len(rows) > 0 {
				p.cursor = rows[0].id
			} else {
				p.cursor = ""
			}
		}
	case previewMsg:
		p.preview = msg.lines
		if msg.err != nil {
			p.preview = []string{"미리보기를 읽지 못했습니다: " + msg.err.Error()}
		}
	case tea.PasteMsg:
		if p.create != nil {
			return p, p.createKey(msg)
		}
		if p.searching {
			p.query += strings.Join(strings.Fields(msg.Content), " ")
			p.firstRow()
		}
	case tea.KeyPressMsg:
		return p, p.key(msg)
	}
	return p, nil
}

func (p *Picker) ensureSelection() {
	rows := p.rows()
	if len(rows) == 0 {
		p.cursor = ""
	} else if !slices.ContainsFunc(rows, func(r pickerRow) bool { return r.id == p.cursor }) {
		p.cursor = rows[0].id
	}
}

func (p *Picker) refreshAgents() tea.Cmd {
	if p.cfg.Socket == "" {
		return nil
	}
	request := &agentList{}
	if p.agents != nil {
		request.items = p.agents.items
	}
	p.agents = request
	return loadAgents(p.backend, p.cfg.Socket, p.agents)
}

func (p *Picker) finish(result string) tea.Cmd {
	p.done, p.Result = true, result
	return tea.Quit
}

func (p *Picker) key(k tea.KeyPressMsg) tea.Cmd {
	s := commandKey(k)
	if s == "ctrl+c" {
		return p.finish("cancelled")
	}
	if p.create != nil {
		return p.createKey(k)
	}
	if p.deleting != nil {
		return p.deleteKey(s)
	}
	if p.hold != nil {
		return p.holdKey(s)
	}
	if p.searching {
		switch s {
		case "esc":
			p.searching, p.query = false, ""
			p.firstRow()
			return nil
		case "backspace":
			if r := []rune(p.query); len(r) > 0 {
				p.query = string(r[:len(r)-1])
			}
			p.firstRow()
			return nil
		case "enter", "up", "down":
		default:
			if k.Text != "" {
				p.query += k.Text
				p.firstRow()
			}
			return nil
		}
	}
	rows := p.rows()
	i := rowIndex(rows, p.cursor)
	switch s {
	case "/":
		p.searching = true
	case "n":
		if p.loaded {
			p.create = newTowerCreateForm(p.width)
		}
	case "d", "x", "backspace", "delete":
		if p.loaded && len(rows) > 0 {
			r := rows[i]
			if r.header {
				for _, tw := range p.snap.Towers {
					if tw.ID == r.towerID {
						active := 0
						for _, s := range tw.Sessions {
							if s.Epoch > 0 {
								active++
							}
						}
						p.deleting = &pickerDeleteState{towerID: tw.ID, name: tw.Name, activeCount: active}
						p.notice = ""
						break
					}
				}
			} else if r.session != nil {
				if r.session.Epoch > 0 {
					p.notice = r.session.Alias + "는 참여 중입니다. 관제탑에서 먼저 제외(x)한 뒤 삭제하세요."
				} else {
					p.deleting = &pickerDeleteState{towerID: r.towerID, sessionID: r.sessionID, name: r.session.Alias}
					p.notice = ""
				}
			}
		}
	case "a":
		p.attentionOnly = !p.attentionOnly
		p.firstRow()
	case "r":
		if p.loaded && !p.refreshing {
			p.refreshing = true
			p.notice = ""
			return p.Init()
		}
	case "u":
		for _, r := range rows {
			if r.agent != nil {
				p.cursor = r.id
				break
			}
		}
	case "t":
		towerID := ""
		if len(rows) > 0 {
			towerID = rows[i].towerID
		} else if p.lastTower != "" {
			towerID = p.lastTower
		}
		if towerID != "" {
			for _, r := range p.allRows() {
				if r.header && r.towerID == towerID {
					return p.choose(r, tmux.MoveRequest{})
				}
			}
		}
	case "esc", "q":
		return p.finish("cancelled")
	case "up", "k":
		if len(rows) > 0 {
			p.cursor = rows[(i+len(rows)-1)%len(rows)].id
		}
	case "down", "j":
		if len(rows) > 0 {
			p.cursor = rows[(i+1)%len(rows)].id
		}
	case "left", "right", "h", "l":
		if len(rows) == 0 || rows[i].towerID == "" {
			return nil
		}
		r := rows[i]
		fold := s == "left" || s == "h"
		if p.collapsed[r.towerID] != fold {
			if fold {
				p.collapsed[r.towerID] = true
			} else {
				delete(p.collapsed, r.towerID)
			}
			store.WritePrivateJSON(p.foldPath(), p.collapsed)
		}
		p.cursor = "tower:" + r.towerID
	case "enter":
		if len(rows) > 0 {
			return p.choose(rows[i], tmux.MoveRequest{})
		}
	}
	return nil
}

func (p *Picker) loadCreateModels(f *towerCreateForm, provider string) tea.Cmd {
	if provider == "" {
		return nil
	}
	if _, loaded := f.models[provider]; loaded || f.loadingProv[provider] {
		return nil
	}
	f.loadingProv[provider] = true
	return func() tea.Msg {
		var list modelListResult
		err := call(p.backend, 15*time.Second, "models.list", map[string]any{"provider": provider}, &list)
		return towerCreateModelsMsg{form: f, provider: provider, list: list, err: err}
	}
}

func (p *Picker) createKey(msg tea.Msg) tea.Cmd {
	f := p.create
	if f.busy {
		return nil
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		s := commandKey(key)
		maxFocus := 1
		if f.selectedProvider() != "" {
			maxFocus = 2
		}
		switch s {
		case "esc":
			p.create = nil
			return nil
		case "tab", "down":
			f.focus = (f.focus + 1) % (maxFocus + 1)
			if f.focus == 0 {
				return f.name.Focus()
			}
			f.name.Blur()
			return nil
		case "shift+tab", "up":
			f.focus = (f.focus + maxFocus) % (maxFocus + 1)
			if f.focus == 0 {
				return f.name.Focus()
			}
			f.name.Blur()
			return nil
		case "enter":
			name := strings.TrimSpace(f.name.Value())
			if name == "" {
				f.focus = 0
				f.err = "관제탑 이름을 입력하세요."
				return f.name.Focus()
			}
			f.busy, f.err = true, ""
			params := controller.Controller{
				Name:         name,
				MainProvider: f.selectedProvider(),
				MainModel:    f.selectedModel(),
				TmuxServer:   p.cfg.Socket,
			}
			return func() tea.Msg {
				var created controller.Controller
				err := call(p.backend, 15*time.Second, "tower.create", params, &created)
				return towerCreatedMsg{created, err}
			}
		}
		if f.focus == 1 {
			switch s {
			case "left", "h":
				f.providerIdx = (f.providerIdx + len(mainProviderOptions) - 1) % len(mainProviderOptions)
				f.modelIdx, f.err = 0, ""
				return p.loadCreateModels(f, f.selectedProvider())
			case "right", "l", " ", "space":
				f.providerIdx = (f.providerIdx + 1) % len(mainProviderOptions)
				f.modelIdx, f.err = 0, ""
				return p.loadCreateModels(f, f.selectedProvider())
			case "1", "2", "3", "4":
				idx := int(s[0] - '1')
				if idx < len(mainProviderOptions) {
					f.providerIdx = idx
					f.modelIdx, f.err = 0, ""
					return p.loadCreateModels(f, f.selectedProvider())
				}
			}
			return nil
		}
		if f.focus == 2 {
			choices := f.modelChoices()
			if len(choices) > 0 {
				switch s {
				case "left", "h":
					f.modelIdx = (f.modelIdx + len(choices) - 1) % len(choices)
				case "right", "l", " ", "space":
					f.modelIdx = (f.modelIdx + 1) % len(choices)
				}
			}
			return nil
		}
	}
	if f.focus != 0 {
		if _, isPaste := msg.(tea.PasteMsg); isPaste {
			f.focus = 0
			f.name.Focus()
		} else {
			return nil
		}
	}
	var cmd tea.Cmd
	f.name, cmd = f.name.Update(msg)
	return cmd
}

func (p *Picker) deleteKey(s string) tea.Cmd {
	d := p.deleting
	if d == nil || d.busy {
		return nil
	}
	switch s {
	case "esc", "n", "q":
		p.deleting = nil
		return nil
	case "enter", "y":
		d.busy, d.err = true, ""
		tid, sid := d.towerID, d.sessionID
		return func() tea.Msg {
			var err error
			if sid == "" {
				err = call(p.backend, 10*time.Second, "tower.delete", map[string]any{"controller_id": tid}, nil)
			} else {
				err = call(p.backend, 10*time.Second, "session.remove", map[string]any{"controller_id": tid, "session_id": sid}, nil)
			}
			return pickerDeletedMsg{towerID: tid, sessionID: sid, err: err}
		}
	}
	return nil
}

// choose locates the row's pane (re-checking the membership and binding) and plans the move.
func (p *Picker) choose(r pickerRow, grant tmux.MoveRequest) tea.Cmd {
	if r.foreign {
		p.hold, p.holdFor = &tmux.Hold{Code: "other_server", Message: "이 관제탑은 다른 tmux 서버에 있어 이 화면에서 옮길 수 없습니다."}, r
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		target, err := p.targetOf(ctx, r)
		if err != nil {
			return planMsg{row: r, err: err}
		}
		var allow tmux.Allow
		store.ReadPrivateJSON(p.allowPath(), &allow)
		views := map[string]StoredView{}
		store.ReadPrivateJSON(p.viewPath(), &views)
		req := tmux.MoveRequest{CallerName: p.cfg.CallerName, CallerPID: p.cfg.CallerPID, Target: target, Allow: allow,
			JoinOnce: grant.JoinOnce, HooksOnce: grant.HooksOnce, ViewFor: func(original string) *tmux.View {
				if v, ok := views[p.viewKey(original)]; ok {
					return &v.View
				}
				return nil
			}}
		plan, err := p.mover.Plan(ctx, req)
		return planMsg{row: r, plan: plan, err: err}
	}
}

func (p *Picker) viewKey(original string) string {
	return p.cfg.CallerName + "|" + fmt.Sprint(p.cfg.CallerPID) + "|" + original
}

type paneLocation struct {
	ServerKey string `json:"server_key"`
	PaneID    string `json:"pane_id"`
	PanePID   int    `json:"pane_pid"`
	WindowID  string `json:"window_id"`
	TmuxSess  string `json:"tmux_session_id"`
}

func (l paneLocation) target() tmux.Target {
	return tmux.Target{SessionID: l.TmuxSess, WindowID: l.WindowID, PaneID: l.PaneID, PanePID: l.PanePID}
}

// targetOf checks the pane the row represents, starting its tower screen when needed.
func (p *Picker) targetOf(ctx context.Context, r pickerRow) (tmux.Target, error) {
	if r.agent != nil {
		var loc paneLocation
		params := struct {
			Socket string `json:"tmux_socket"`
			agentTarget
		}{p.cfg.Socket, *r.agent}
		if err := call(p.backend, 10*time.Second, "pane.locate", params, &loc); err != nil {
			return tmux.Target{}, &tmux.Hold{Code: "binding_changed", Message: "실행 중인 에이전트를 다시 확인하지 못했습니다. 목록을 새로 고쳐 주세요. " + err.Error()}
		}
		return loc.target(), nil
	}
	if r.header {
		out, err := p.mover.Run(ctx, "list-panes", "-a", "-F", "#{pane_id}\t#{@wmux_tower}\t#{pane_current_command}")
		if err != nil {
			return tmux.Target{}, err
		}
		pane := ""
		for _, line := range strings.Split(out, "\n") {
			parts := strings.SplitN(line, "\t", 3)
			if len(parts) >= 2 && parts[1] == r.towerID {
				// Ignore stale @wmux_tower tags on panes that are no longer running wmux.
				if len(parts) == 3 && parts[2] != "" && !strings.HasPrefix(strings.TrimSpace(parts[2]), "wmux") {
					continue
				}
				pane = parts[0]
			}
		}
		if pane == "" {
			// No screen of this tower runs on this server: open one in a new window of the caller's session.
			session, err := p.mover.Run(ctx, "display-message", "-p", "-t", p.cfg.CallerPane, "#{session_id}")
			if err != nil {
				return tmux.Target{}, err
			}
			args := []string{"new-window", "-d", "-P", "-F", "#{pane_id}", "-t", strings.TrimSpace(session) + ":"}
			if home := os.Getenv(store.HomeEnv); home != "" {
				args = append(args, "-e", store.HomeEnv+"="+home)
			}
			out, err := p.mover.Run(ctx, append(args, p.cfg.Binary, "ui", "--tower", r.towerID)...)
			if err != nil {
				return tmux.Target{}, err
			}
			pane = strings.TrimSpace(out)
		}
		out, err = p.mover.Run(ctx, "display-message", "-p", "-t", pane, "#{session_id} #{window_id} #{pane_id} #{pane_pid}")
		if err != nil {
			return tmux.Target{}, err
		}
		var t tmux.Target
		fmt.Sscan(out, &t.SessionID, &t.WindowID, &t.PaneID, &t.PanePID)
		return t, nil
	}
	var ref controller.SessionRef
	for _, t := range p.snap.Towers {
		for _, s := range t.Sessions {
			if s.SessionID == r.sessionID {
				ref = controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
			}
		}
	}
	if ref.Epoch == 0 {
		return tmux.Target{}, &tmux.Hold{Code: "not_member", Message: "이 세션은 지금 관제 대상이 아닙니다(제외됨). 이동하지 않았습니다."}
	}
	var loc paneLocation
	if err := call(p.backend, 10*time.Second, "session.locate", map[string]any{"controller_id": r.towerID, "session": ref}, &loc); err != nil {
		return tmux.Target{}, &tmux.Hold{Code: "binding_changed", Message: "이 세션의 pane을 다시 확인하지 못해 이동하지 않았습니다: " + err.Error()}
	}
	if p.server != "" && loc.ServerKey != p.server {
		return tmux.Target{}, &tmux.Hold{Code: "other_server", Message: "이 세션은 다른 tmux 서버에 있어 이 화면에서 옮길 수 없습니다."}
	}
	return loc.target(), nil
}

func (p *Picker) planned(msg planMsg) tea.Cmd {
	var h *tmux.Hold
	if errors.As(msg.err, &h) {
		if h.Code == "view_changed_group" {
			// The culprit cannot be told apart: every hook present loses its approval.
			var allow tmux.Allow
			store.ReadPrivateJSON(p.allowPath(), &allow)
			allow.ApprovedHooks = slices.DeleteFunc(allow.ApprovedHooks, func(a tmux.Hook) bool {
				return slices.ContainsFunc(h.Hooks, func(x tmux.Hook) bool { return x.Key() == a.Key() })
			})
			store.WritePrivateJSON(p.allowPath(), allow)
		}
		p.hold, p.holdFor, p.preview = h, msg.row, nil
		return nil
	}
	if msg.err != nil {
		p.notice = "이동하지 못했습니다: " + msg.err.Error()
		return nil
	}
	views := map[string]StoredView{}
	store.ReadPrivateJSON(p.viewPath(), &views)
	key := p.viewKey(msg.plan.ViewOriginal())
	if msg.plan.View != nil {
		views[key] = StoredView{Socket: p.cfg.Socket, View: *msg.plan.View}
	} else {
		delete(views, key)
	}
	store.WritePrivateJSON(p.viewPath(), views)
	if err := store.WritePrivateFile(p.cfg.RoutePath, []byte(msg.plan.Command)); err != nil {
		p.notice = "이동 명령을 쓰지 못했습니다: " + err.Error()
		return nil
	}
	if msg.row.header && msg.row.towerID != "" {
		SaveLastTower(p.cfg.Home, msg.row.towerID)
	}
	if !msg.row.header && msg.row.session != nil && isUnreadReply(*msg.row.session) {
		_ = call(p.backend, 2*time.Second, "session.seen", map[string]any{
			"controller_id": msg.row.towerID,
			"session_id":    msg.row.sessionID,
			"reply_id":      msg.row.session.LastReplyID,
		}, nil)
	}
	return p.finish("moved:" + msg.plan.Kind)
}

func (p *Picker) holdOptions() []string {
	switch p.hold.Code {
	case "group_join", "group_and_hooks", "view_hooks":
		return []string{"이번만 허용", "항상 허용(설정 켜기)", "취소"}
	case "shared_pane":
		if p.holdFor.agent != nil {
			return []string{"닫기"}
		}
		return []string{"미리보기", "닫기"}
	case "active_pane_missing":
		return []string{"이 화면에 켜고 이동", "닫기"}
	}
	return []string{"닫기"}
}

func (p *Picker) holdKey(s string) tea.Cmd {
	options := p.holdOptions()
	var choice string
	switch s {
	case "esc", "q":
		choice = options[len(options)-1]
	case "1", "2", "3":
		if n := int(s[0] - '1'); n < len(options) {
			choice = options[n]
		}
	case "enter":
		choice = options[0]
	}
	h, row := p.hold, p.holdFor
	switch choice {
	case "":
		return nil
	case "취소", "닫기":
		p.hold, p.preview = nil, nil
		return nil
	case "이번만 허용":
		p.hold = nil
		return p.choose(row, tmux.MoveRequest{JoinOnce: h.Group, HooksOnce: h.Hooks})
	case "항상 허용(설정 켜기)":
		var allow tmux.Allow
		store.ReadPrivateJSON(p.allowPath(), &allow)
		if h.Group != nil {
			allow.JoinExistingGroup = true
		}
		for _, hook := range h.Hooks {
			hook.Command = "" // the file keeps the name and hash only
			allow.ApprovedHooks = append(allow.ApprovedHooks, hook)
		}
		store.WritePrivateJSON(p.allowPath(), allow)
		p.hold = nil
		return p.choose(row, tmux.MoveRequest{})
	case "미리보기":
		ref := controller.SessionRef{SessionID: row.sessionID}
		for _, t := range p.snap.Towers {
			for _, s := range t.Sessions {
				if s.SessionID == row.sessionID {
					ref.Epoch = s.Epoch
				}
			}
		}
		return loadPreview(p.backend, row.towerID, ref)
	case "이 화면에 켜고 이동":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := p.mover.EnableActivePane(ctx, p.cfg.CallerName); err != nil {
			p.notice = "active-pane을 켜지 못했습니다: " + err.Error()
			return nil
		}
		p.hold = nil
		return p.choose(row, tmux.MoveRequest{})
	}
	return nil
}

func (p *Picker) View() tea.View {
	v := tea.NewView(p.Render())
	v.AltScreen = true
	v.KeyboardEnhancements.ReportAlternateKeys = true
	return v
}

// Render draws the layer; the hold screen replaces the list until the user chooses.
func (p *Picker) Render() string {
	w := max(20, p.width-8)
	page := lipgloss.NewStyle().Padding(1, 2).MaxWidth(p.width).MaxHeight(p.height)
	box := func(title, body string) string {
		bw := max(24, p.width-4)
		inner := hairline(max(1, bw-4)) + "\n" + body
		return page.Render(panel(bw, max(8, p.height-2), title, inner, true))
	}
	if f := p.create; f != nil {
		title := lipgloss.NewStyle().Foreground(accent).Bold(true).Render("◆ 새 관제탑")
		namePrefix := "  "
		if f.focus == 0 {
			namePrefix = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ")
		}
		provPrefix := "  "
		if f.focus == 1 {
			provPrefix = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ")
		}
		var chips []string
		for i, opt := range mainProviderOptions {
			label := opt.label
			if i == f.providerIdx {
				st := lipgloss.NewStyle().Foreground(accent).Bold(true)
				if f.focus == 1 {
					chips = append(chips, st.Render("["+label+"]"))
				} else {
					chips = append(chips, lipgloss.NewStyle().Foreground(cyan).Bold(true).Render("["+label+"]"))
				}
			} else {
				chips = append(chips, dim(label))
			}
		}
		provLine := provPrefix + "메인  " + strings.Join(chips, "  ")
		lines := []string{"", namePrefix + f.name.View(), "", ansi.Truncate(provLine, w, "…")}
		if prov := f.selectedProvider(); prov != "" {
			modPrefix := "  "
			if f.focus == 2 {
				modPrefix = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ")
			}
			var modView string
			switch {
			case f.loadingProv[prov]:
				modView = dim("모델 목록 확인 중…")
			case f.modelErr[prov] != "":
				modView = lipgloss.NewStyle().Foreground(gold).Render("기본값") + "  " + dim("("+f.modelErr[prov]+")")
			default:
				choices := f.modelChoices()
				var mchips []string
				for i, id := range choices {
					label := id
					if label == "" {
						label = "기본값"
					}
					if i == f.modelIdx {
						st := lipgloss.NewStyle().Foreground(cyan).Bold(true)
						if f.focus == 2 {
							st = lipgloss.NewStyle().Foreground(accent).Bold(true)
						}
						mchips = append(mchips, st.Render("["+label+"]"))
					} else {
						mchips = append(mchips, dim(label))
					}
				}
				modView = strings.Join(mchips, "  ")
				if list, ok := f.models[prov]; ok && list.Login != "" {
					switch list.Login {
					case "logged_in":
						modView += "  " + lipgloss.NewStyle().Foreground(green).Render("로그인됨")
					case "not_logged_in", "not_installed":
						modView += "  " + lipgloss.NewStyle().Foreground(red).Render(list.Login)
					}
				}
			}
			lines = append(lines, ansi.Truncate(modPrefix+"모델  "+modView, w, "…"))
		} else {
			lines = append(lines, dim("        메인 에이전트를 고르면 입력창에 자연어로 지시할 수 있습니다 (Tab/↓ 선택)"))
		}
		status := dim("Enter 만들기  ·  Tab/↑↓ 항목 이동  ·  ←→ 메인·모델 선택  ·  Esc 취소")
		if f.busy {
			status = dim("만드는 중…")
		}
		lines = append(lines, "", status)
		if f.err != "" {
			lines = append(lines, lipgloss.NewStyle().Foreground(red).Render(ansi.Truncate(f.err, w, "…")))
		}
		return box(title, strings.Join(lines, "\n"))
	}
	if d := p.deleting; d != nil {
		title := lipgloss.NewStyle().Foreground(gold).Bold(true).Render("관제탑 삭제 확인")
		var lines []string
		if d.sessionID == "" {
			lines = []string{
				"",
				fmt.Sprintf("관제탑 '%s'을(를) 삭제할까요?", d.name),
				"",
				fmt.Sprintf("• 참여 중인 세션 %d개는 관제에서 해제됩니다 (원래 CLI와 대화는 유지됩니다).", d.activeCount),
				"• 저장된 초안과 대기 중인 지시가 정리됩니다.",
			}
		} else {
			title = lipgloss.NewStyle().Foreground(gold).Bold(true).Render("제외된 세션 삭제 확인")
			lines = []string{
				"",
				fmt.Sprintf("제외된 세션 '%s'을(를) 목록에서 완전히 삭제할까요?", d.name),
				"",
				"• 원래 실행 중인 CLI와 대화 기록은 건드리지 않습니다.",
				fmt.Sprintf("• 삭제하면 별칭 '%s'을(를) 다시 사용할 수 있습니다.", d.name),
			}
		}
		status := dim("Enter / y 삭제  ·  Esc / n 취소")
		if d.busy {
			status = dim("삭제하는 중…")
		}
		lines = append(lines, "", status)
		if d.err != "" {
			lines = append(lines, lipgloss.NewStyle().Foreground(red).Render(ansi.Truncate(d.err, w, "…")))
		}
		return box(title, strings.Join(lines, "\n"))
	}
	title := lipgloss.NewStyle().Foreground(accent).Bold(true).Render("◆ wmux") + "  " +
		lipgloss.NewStyle().Foreground(text).Bold(true).Render("관제탑 · 세션 선택")
	search := ""
	if p.attentionOnly {
		search += "   " + pill("[주의 목록]", gold, surface, true)
	}
	if p.searching || p.query != "" {
		q := "검색: " + p.query
		if p.searching {
			q += "▏"
		}
		search += "   " + lipgloss.NewStyle().Foreground(cyan).Render(q)
	}
	headerTitle := title + search
	var lines []string
	if p.hold != nil {
		lines = append(lines, lipgloss.NewStyle().Foreground(gold).Bold(true).Render("이동하지 않았습니다"), "")
		lines = append(lines, strings.Split(ansi.Hardwrap(p.hold.Message, w, true), "\n")...)
		if p.hold.Group != nil {
			lines = append(lines, "", "group "+p.hold.Group.Name+": "+strings.Join(p.hold.Group.Members, ", "))
		}
		for _, hook := range p.hold.Hooks {
			lines = append(lines, "", "hook "+hook.Scope+" "+hook.Name+":", "  "+hook.Command)
		}
		if len(p.preview) > 0 {
			lines = append(lines, "", dim("미리보기 (읽기 전용)"))
			tail := p.preview
			if len(tail) > 12 {
				tail = tail[len(tail)-12:]
			}
			for _, l := range tail {
				lines = append(lines, ansi.Truncate(l, w, "…"))
			}
		}
		var options []string
		for i, o := range p.holdOptions() {
			options = append(options, fmt.Sprintf("[%d %s]", i+1, o))
		}
		lines = append(lines, "", strings.Join(options, "  "), dim("Enter 첫 항목  ·  Esc 마지막 항목"))
	} else {
		rows := p.rows()
		switch {
		case !p.loaded && p.notice == "":
			lines = append(lines, dim("불러오는 중…"))
		case p.loaded && len(rows) == 0 && len(p.snap.Towers) == 0 && p.query == "" && !p.attentionOnly:
			lines = append(lines, dim("관제탑이 없습니다. n을 눌러 만드세요."))
		case p.loaded && len(rows) == 0:
			lines = append(lines, dim("일치하는 항목이 없습니다."))
		}
		visible := max(1, p.height-11)
		start := listStart(len(rows), rowIndex(rows, p.cursor), visible)
		for _, r := range rows[start:min(len(rows), start+visible)] {
			selected := r.id == p.cursor
			marker := "  "
			if selected {
				marker = "› "
			}
			label := r.label
			if r.id == p.currentRow || (r.agent != nil && r.agent.Binding.PaneID == p.cfg.CallerPane) {
				label += "  (현재)"
			} else if r.header && r.towerID == p.lastTower {
				label += "  (최근)"
			}
			truncated := ansi.Truncate(marker+label, w, "…")
			style := lipgloss.NewStyle().Foreground(text)
			switch {
			case r.foreign:
				style = style.Foreground(muted)
			case selected:
				style = style.Foreground(accent).Background(surface).Bold(true).Width(w)
			case r.header:
				style = style.Foreground(text).Bold(true)
			case r.session != nil:
				_, c := activityStyle(*r.session)
				style = style.Foreground(c)
				if isUnreadReply(*r.session) {
					style = style.Bold(true)
				}
			}
			lines = append(lines, style.Render(truncated))
		}
		lines = append(lines, "", hairline(w),
			ansi.Truncate(keyHint("Enter", "열기/이동", "t", "소속 관제탑", "n", "새 관제탑", "d", "삭제", "Esc", "닫기"), w, "…"),
			ansi.Truncate(keyHint("j/k", "선택", "/", "검색", "r", "새로 고침", "a", "주의 목록", "h/l", "접기/펼치기"), w, "…"))
	}
	if p.notice != "" {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(red).Render(ansi.Truncate(p.notice, w, "…")))
	}
	return box(headerTitle, strings.Join(lines, "\n"))
}
