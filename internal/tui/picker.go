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
	panes         map[string]string // session_id -> "server|pane"
	server        string            // key of this popup's tmux server
	cursor        string            // row id
	query         string
	searching     bool
	attentionOnly bool // the attention list (DC-37): sessions waiting for a question, permission or an error
	collapsed     map[string]bool
	hold          *tmux.Hold
	holdFor       pickerRow
	preview       []string
	notice        string
	done          bool
	Result        string // what happened, for the caller of the program
}

type pickerRow struct {
	id, towerID, sessionID string
	label                  string
	header, foreign        bool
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

// NewPicker builds the list layer. Folds are read from the state folder.
func NewPicker(b Backend, m Mover, cfg PickerConfig, width, height int) *Picker {
	p := &Picker{backend: b, mover: m, cfg: cfg, width: width, height: height, collapsed: map[string]bool{}}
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

// rows are the visible rows: towers in creation order with their sessions; search shows matching sessions inside
// folded towers without changing the folds.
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
		attention := 0
		for _, s := range t.Sessions {
			state := activityLabel(s.Activity)
			if s.Epoch == 0 {
				state = "제외됨"
			}
			if needsAttention(s.Activity) || s.Attention > 0 {
				attention++
			}
			label := fmt.Sprintf("    %s  %s  %s", s.Alias, providerLabel(s.Provider), state)
			if s.Attention > 0 {
				label += fmt.Sprintf("  주의 %d", s.Attention)
			}
			needs := needsAttention(s.Activity) || s.Attention > 0
			if p.attentionOnly && !needs {
				continue
			}
			if groupMatch || strings.Contains(strings.ToLower(label), query) {
				children = append(children, pickerRow{id: "session:" + s.SessionID, towerID: t.ID, sessionID: s.SessionID, label: label})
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
		if foreign {
			label += "  (다른 tmux 서버)"
		}
		rows = append(rows, pickerRow{id: "tower:" + t.ID, towerID: t.ID, label: label, header: true, foreign: foreign})
		if !folded {
			for i := range children {
				children[i].foreign = foreign
			}
			rows = append(rows, children...)
		}
	}
	return rows
}

func (p *Picker) index(rows []pickerRow) int {
	for i, r := range rows {
		if r.id == p.cursor {
			return i
		}
	}
	return 0
}

func (p *Picker) firstRow() {
	rows := p.rows()
	p.cursor = ""
	if len(rows) > 0 {
		p.cursor = rows[0].id
	}
	// The calling pane's own row comes first: a member session, or a tower's screen.
	for id, pane := range p.panes {
		if pane == p.server+"|"+p.cfg.CallerPane {
			p.cursor = "session:" + id
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if p.cfg.CallerPane != "" {
		if out, err := p.mover.Run(ctx, "display-message", "-p", "-t", p.cfg.CallerPane, "#{@wmux_tower}"); err == nil && strings.TrimSpace(out) != "" {
			p.cursor = "tower:" + strings.TrimSpace(out)
		}
	}
	if p.cfg.Select != "" && slices.ContainsFunc(rows, func(r pickerRow) bool { return r.id == "session:"+p.cfg.Select }) {
		p.cursor = "session:" + p.cfg.Select
	}
	if !slices.ContainsFunc(rows, func(r pickerRow) bool { return r.id == p.cursor }) && len(rows) > 0 {
		p.cursor = rows[0].id
	}
}

func (p *Picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
	case pickerLoadedMsg:
		if msg.err != nil {
			p.notice = "데몬에서 목록을 읽지 못했습니다: " + msg.err.Error() + " (wmux daemon run)"
			return p, nil
		}
		p.snap, p.panes, p.server, p.loaded = msg.snap, msg.panes, msg.server, true
		p.firstRow()
	case planMsg:
		return p, p.planned(msg)
	case previewMsg:
		p.preview = msg.lines
		if msg.err != nil {
			p.preview = []string{"미리보기를 읽지 못했습니다: " + msg.err.Error()}
		}
	case tea.PasteMsg:
		if p.searching {
			p.query += strings.Join(strings.Fields(msg.Content), " ")
			p.firstRow()
		}
	case tea.KeyPressMsg:
		return p, p.key(msg)
	}
	return p, nil
}

func (p *Picker) finish(result string) tea.Cmd {
	p.done, p.Result = true, result
	return tea.Quit
}

func (p *Picker) key(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if s == "ctrl+c" {
		return p.finish("cancelled")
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
	i := p.index(rows)
	switch s {
	case "/":
		p.searching = true
	case "a":
		p.attentionOnly = !p.attentionOnly
		p.firstRow()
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
	case "left", "right":
		if len(rows) == 0 {
			return nil
		}
		r := rows[i]
		fold := s == "left"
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

// targetOf is the pane a row stands for: a member's verified pane, or the tower's screen (started when missing).
func (p *Picker) targetOf(ctx context.Context, r pickerRow) (tmux.Target, error) {
	if r.header {
		out, err := p.mover.Run(ctx, "list-panes", "-a", "-F", "#{pane_id}\t#{@wmux_tower}")
		if err != nil {
			return tmux.Target{}, err
		}
		pane := ""
		for _, line := range strings.Split(out, "\n") {
			if id, tower, ok := strings.Cut(line, "\t"); ok && tower == r.towerID {
				pane = id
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
	var loc struct {
		ServerKey string `json:"server_key"`
		PaneID    string `json:"pane_id"`
		PanePID   int    `json:"pane_pid"`
		WindowID  string `json:"window_id"`
		TmuxSess  string `json:"tmux_session_id"`
	}
	if err := call(p.backend, 10*time.Second, "session.locate", map[string]any{"controller_id": r.towerID, "session": ref}, &loc); err != nil {
		return tmux.Target{}, &tmux.Hold{Code: "binding_changed", Message: "이 세션의 pane을 다시 확인하지 못해 이동하지 않았습니다: " + err.Error()}
	}
	if p.server != "" && loc.ServerKey != p.server {
		return tmux.Target{}, &tmux.Hold{Code: "other_server", Message: "이 세션은 다른 tmux 서버에 있어 이 화면에서 옮길 수 없습니다."}
	}
	return tmux.Target{SessionID: loc.TmuxSess, WindowID: loc.WindowID, PaneID: loc.PaneID, PanePID: loc.PanePID}, nil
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
	return p.finish("moved:" + msg.plan.Kind)
}

func (p *Picker) holdOptions() []string {
	switch p.hold.Code {
	case "group_join", "group_and_hooks", "view_hooks":
		return []string{"이번만 허용", "항상 허용(설정 켜기)", "취소"}
	case "shared_pane":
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
	return v
}

// Render draws the layer; the hold screen replaces the list until the user chooses.
func (p *Picker) Render() string {
	w := max(20, p.width-4)
	title := lipgloss.NewStyle().Foreground(accent).Bold(true).Render("관제탑 · 세션 선택")
	search := ""
	if p.attentionOnly {
		search += "   [주의 목록]"
	}
	if p.searching || p.query != "" {
		search = "   검색: " + p.query
		if p.searching {
			search += "▏"
		}
	}
	lines := []string{title + dim(search), ""}
	if p.hold != nil {
		lines = append(lines, lipgloss.NewStyle().Foreground(gold).Render("이동하지 않았습니다"), "")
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
		lines = append(lines, "", strings.Join(options, "  "), dim("Enter 첫 항목 · Esc 마지막 항목"))
	} else {
		rows := p.rows()
		switch {
		case !p.loaded && p.notice == "":
			lines = append(lines, dim("불러오는 중…"))
		case p.loaded && len(p.snap.Towers) == 0:
			lines = append(lines, dim("관제탑이 없습니다. wmux tower create NAME"))
		case p.loaded && len(rows) == 0:
			lines = append(lines, dim("일치하는 항목이 없습니다."))
		}
		for _, r := range rows {
			style := lipgloss.NewStyle().Foreground(text)
			marker := "  "
			if r.id == p.cursor {
				marker, style = "› ", style.Foreground(accent).Bold(true)
			}
			if r.foreign {
				style = style.Foreground(muted)
			}
			lines = append(lines, style.Render(ansi.Truncate(marker+r.label, w, "…")))
		}
		lines = append(lines, "", dim("↑↓ 선택  ←→ 접기/펼치기  / 검색  a 주의 목록  Enter 열기(탑: 관제 화면, 세션: 원래 pane)  Esc 닫기"))
	}
	if p.notice != "" {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(red).Render(ansi.Truncate(p.notice, w, "…")))
	}
	return lipgloss.NewStyle().Padding(1, 2).MaxWidth(p.width).MaxHeight(p.height).Render(strings.Join(lines, "\n"))
}
