package tmux

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// This file is the product form of the Phase 0 move candidate (spikes/tmux/grouped_window_probe.py, DESIGN 11.1).
// A move never changes what another client sees: within the caller's session it selects a pane or window only when
// no other client is affected; otherwise the caller gets its own view session grouped with the original. Every
// route is a guarded `if-shell -F` command run in the caller's own key-binding queue, so tmux re-checks the
// caller, the target pane and the conditions at the moment of the move.

// ClientInfo is one attached tmux client.
type ClientInfo struct {
	Name        string `json:"name"` // tty
	PID         int    `json:"pid"`
	Created     string `json:"created"`
	SessionID   string `json:"session_id"`
	SessionName string `json:"session_name"`
	WindowID    string `json:"window_id"`
	Flags       string `json:"flags"`
}

// HasFlag reports a client flag such as active-pane.
func (c ClientInfo) HasFlag(flag string) bool {
	return slices.Contains(strings.Split(c.Flags, ","), flag)
}

// Clients lists the attached clients.
func (c Client) Clients(ctx context.Context) ([]ClientInfo, error) {
	out, err := c.run(ctx, "list-clients", "-F",
		"#{client_name}\t#{client_pid}\t#{client_created}\t#{session_id}\t#{client_session}\t#{window_id}\t#{client_flags}")
	if err != nil {
		return nil, err
	}
	var list []ClientInfo
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 7 {
			continue
		}
		pid, _ := strconv.Atoi(f[1])
		list = append(list, ClientInfo{Name: f[0], PID: pid, Created: f[2], SessionID: f[3], SessionName: f[4], WindowID: f[5], Flags: f[6]})
	}
	return list, nil
}

// SessionInfo is the part of a tmux session the move checks.
type SessionInfo struct {
	ID, Name, Group, Owner, WindowID string
	GroupSize, Attached              int
}

const viewOwnerOption = "@wmux_view_owner"

var idPatterns = map[byte]*regexp.Regexp{'$': regexp.MustCompile(`^\$\d+$`), '@': regexp.MustCompile(`^@\d+$`), '%': regexp.MustCompile(`^%\d+$`)}

func checkedID(value string, prefix byte) (string, error) {
	if !idPatterns[prefix].MatchString(value) {
		return "", fmt.Errorf("invalid tmux id %q", value)
	}
	return value, nil
}

// ErrSessionMissing reports a session that no longer exists.
var ErrSessionMissing = fmt.Errorf("tmux session missing")

// SessionOf reads a session by ID.
func (c Client) SessionOf(ctx context.Context, id string) (SessionInfo, error) {
	if _, err := checkedID(id, '$'); err != nil {
		return SessionInfo{}, err
	}
	ids, err := c.run(ctx, "list-sessions", "-F", "#{session_id}")
	if err != nil {
		return SessionInfo{}, err
	}
	if !slices.Contains(strings.Fields(ids), id) {
		return SessionInfo{}, ErrSessionMissing
	}
	out, err := c.run(ctx, "display-message", "-p", "-t", id,
		"#{session_id}\t#{session_name}\t#{session_group}\t#{session_group_size}\t#{session_attached}\t#{"+viewOwnerOption+"}\t#{window_id}")
	if err != nil {
		return SessionInfo{}, err
	}
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if len(f) != 7 || f[0] != id {
		return SessionInfo{}, fmt.Errorf("session %s changed identity", id)
	}
	size, _ := strconv.Atoi(f[3])
	attached, _ := strconv.Atoi(f[4])
	return SessionInfo{ID: f[0], Name: f[1], Group: f[2], GroupSize: size, Attached: attached, Owner: f[5], WindowID: f[6]}, nil
}

func (c Client) windowsOf(ctx context.Context, session string) (string, error) {
	out, err := c.run(ctx, "list-windows", "-t", session, "-F", "#{window_id}")
	if err != nil {
		return "", err
	}
	list := strings.Fields(out)
	slices.Sort(list)
	return strings.Join(list, ","), nil
}

func (c Client) groupMembers(ctx context.Context, group string) ([]string, error) {
	out, err := c.run(ctx, "list-sessions", "-F", "#{session_id}\t#{session_group}")
	if err != nil {
		return nil, err
	}
	var members []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if id, g, ok := strings.Cut(line, "\t"); ok && g == group {
			members = append(members, id)
		}
	}
	slices.Sort(members)
	return members, nil
}

// VersionNumbers reads the server's major and minor version.
func (c Client) VersionNumbers(ctx context.Context) (int, int, error) {
	out, err := c.run(ctx, "display-message", "-p", "#{version}")
	if err != nil {
		return 0, 0, err
	}
	return ParseVersion(out)
}

// Hook is a hook that runs because a view is created, entered or removed. The command is shown on the hold screen;
// only the scope, name and hash are stored or logged.
type Hook struct {
	Scope   string `json:"scope"`
	Name    string `json:"hook"`
	Command string `json:"command,omitempty"`
	SHA256  string `json:"command_sha256"`
}

// Key identifies an approved hook.
func (h Hook) Key() string { return h.Scope + "|" + h.Name + "|" + h.SHA256 }

var viewHookNames = []string{"session-created", "session-closed", "client-session-changed",
	"after-new-session", "after-set-option", "after-switch-client", "after-kill-session"}

func (c Client) viewHooks(ctx context.Context, original string) ([]Hook, error) {
	var found []Hook
	for _, scope := range []struct {
		name string
		args []string
	}{{"global", []string{"-g"}}, {"session", []string{"-t", original}}} {
		out, err := c.run(ctx, append([]string{"show-hooks"}, scope.args...)...)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(out, "\n") {
			name, command, _ := strings.Cut(line, " ")
			name, _, _ = strings.Cut(name, "[")
			command = strings.TrimSpace(command)
			if command == "" || !slices.Contains(viewHookNames, name) {
				continue
			}
			sum := sha256.Sum256([]byte(command))
			found = append(found, Hook{Scope: scope.name, Name: name, Command: command, SHA256: hex.EncodeToString(sum[:])})
		}
	}
	slices.SortFunc(found, func(a, b Hook) int { return strings.Compare(a.Key(), b.Key()) })
	return found, nil
}

// Allow is the user's tmux allow list (DESIGN 11.1): joining an existing group, and hooks approved by hash.
type Allow struct {
	JoinExistingGroup bool   `json:"join_existing_tmux_group"`
	ApprovedHooks     []Hook `json:"approved_view_hooks"`
}

func (a Allow) approved(h Hook) bool {
	return slices.ContainsFunc(a.ApprovedHooks, func(x Hook) bool { return x.Key() == h.Key() })
}

// Group is an existing tmux session group, shown on the hold screen and granted "once" exactly as shown.
type Group struct {
	Name    string   `json:"group"`
	Members []string `json:"members"`
}

// View is a caller's own session grouped with the original, created by wmux.
type View struct {
	Original  string   `json:"original"`
	View      string   `json:"view"`
	Marker    string   `json:"marker"`
	Group     string   `json:"group"`
	Members   []string `json:"members"`
	GroupJoin string   `json:"group_join,omitempty"` // "setting" or "once" when the original was already grouped
}

// Hold is a move wmux did not make, with the reason the user sees.
type Hold struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Group   *Group `json:"group,omitempty"`
	Hooks   []Hook `json:"hooks,omitempty"`
	Client  string `json:"client,omitempty"` // another client's tty, when it is the reason
}

func (h *Hold) Error() string { return h.Code + ": " + h.Message }

func hold(code, message string) *Hold { return &Hold{Code: code, Message: message} }

// Target is the pane to move to, as the daemon located it.
type Target struct {
	SessionID string // the tmux session that holds the pane
	WindowID  string
	PaneID    string
	PanePID   int
}

func (t Target) path(session string) string { return session + ":" + t.WindowID + "." + t.PaneID }

// MoveRequest is one move asked from a popup.
type MoveRequest struct {
	CallerName string
	CallerPID  int
	Target     Target
	Allow      Allow
	// Once grants, for this move only, joining exactly this group and running exactly these hooks.
	JoinOnce  *Group
	HooksOnce []Hook
	// View is the caller's view of this original from an earlier move, if any. ViewFor, when set, is asked instead,
	// after the original is known (a pane shared with a wmux view may report the view as its session).
	View    *View
	ViewFor func(original string) *View
}

// Plan is a guarded route ready to run in the caller's key-binding queue.
type Plan struct {
	Kind    string `json:"kind"`
	Command string `json:"command"`
	// View is the caller's view after this plan (nil when none is kept); Released reports an earlier view removed.
	View     *View  `json:"view,omitempty"`
	Released string `json:"released,omitempty"`
	original string
}

// Plan decides the route. It returns a *Hold when the move must not happen.
func (c Client) Plan(ctx context.Context, r MoveRequest) (Plan, error) {
	t := r.Target
	for _, check := range []struct {
		v string
		p byte
	}{{t.SessionID, '$'}, {t.WindowID, '@'}, {t.PaneID, '%'}} {
		if _, err := checkedID(check.v, check.p); err != nil {
			return Plan{}, err
		}
	}
	if t.PanePID <= 1 {
		return Plan{}, fmt.Errorf("invalid pane pid %d", t.PanePID)
	}
	clients, err := c.Clients(ctx)
	if err != nil {
		return Plan{}, err
	}
	var caller *ClientInfo
	for i := range clients {
		if clients[i].Name == r.CallerName && clients[i].PID == r.CallerPID {
			caller = &clients[i]
		}
	}
	if caller == nil {
		return Plan{}, hold("caller_gone", "이동을 요청한 화면(client)을 찾지 못했습니다.")
	}
	major, minor, err := c.VersionNumbers(ctx)
	if err != nil {
		return Plan{}, err
	}
	// Without its own pane selection (no active-pane flag, or tmux 3.8+ which removed it) the caller shares the
	// window's selection: the move goes ahead only where no other client is affected (2026-11-28 decision A+C).
	mode := "client"
	flagAvailable := major < 3 || (major == 3 && minor < 8)
	if !caller.HasFlag("active-pane") {
		mode = "shared"
	}
	out, err := c.run(ctx, "display-message", "-p", "-t", t.path(t.SessionID),
		"#{session_id}\t#{window_id}\t#{pane_id}\t#{pane_pid}\t#{pane_dead}\t#{window_modal_pane}\t#{pane_active}")
	if err != nil {
		return Plan{}, hold("pane_changed", "대상 pane을 찾지 못했습니다. 목록을 새로 고쳐 주세요.")
	}
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if len(f) != 7 || f[0] != t.SessionID || f[1] != t.WindowID || f[2] != t.PaneID || f[3] != strconv.Itoa(t.PanePID) || f[4] != "0" {
		return Plan{}, hold("pane_changed", "대상 pane이 바뀌었습니다(다른 프로세스나 위치). 목록을 새로 고쳐 주세요.")
	}
	if f[5] != "" && f[5] != t.PaneID {
		return Plan{}, hold("modal_pane", "대상 window에 modal pane이 떠 있어 다른 pane을 고를 수 없습니다. 그 창을 닫은 뒤 다시 시도하세요.")
	}
	if mode == "shared" && f[6] != "1" {
		for _, other := range clients {
			if other.PID == caller.PID || other.WindowID != t.WindowID {
				continue
			}
			if flagAvailable {
				// Before 3.8 the caller can get its own selection: offer that instead of a plain hold.
				return Plan{}, &Hold{Code: "active_pane_missing", Client: other.Name, Message: "이동하지 않았습니다. 이 pane이 있는 window를 다른 화면(" +
					other.Name + ")이 보고 있어, 지금 옮기면 그 화면의 입력 대상도 함께 바뀝니다. 이 화면에 active-pane을 켜면 그 화면은 그대로 두고 옮길 수 있습니다(이 화면이 떨어질 때까지 유지)."}
			}
			return Plan{}, &Hold{Code: "shared_pane", Client: other.Name, Message: "이동하지 않았습니다. 이 pane이 있는 window를 다른 화면(" + other.Name +
				")이 보고 있습니다. tmux 3.8부터는 window마다 선택된 pane이 하나라서, 지금 옮기면 그 화면의 입력 대상도 함께 바뀝니다. 그 화면이 다른 window로 가면 다시 시도하세요."}
		}
	}
	// A window shared with a wmux view can report the view as the pane's session: use the view's original.
	if info, err := c.SessionOf(ctx, t.SessionID); err == nil && info.Owner != "" && info.Group != "" {
		if members, err := c.groupMembers(ctx, info.Group); err == nil {
			for _, m := range members {
				if mi, err := c.SessionOf(ctx, m); err == nil && mi.Owner == "" {
					t.SessionID = m
					break
				}
			}
		}
		if t.SessionID == info.ID {
			return Plan{}, hold("pane_changed", "대상 pane이 wmux 보조 session에만 남아 있습니다(원본 session이 사라짐). 이동하지 않았습니다.")
		}
	}
	original := t.SessionID
	if r.ViewFor != nil {
		r.View = r.ViewFor(original)
	}
	plan := Plan{View: r.View, original: original}
	approved := r.Allow
	approved.ApprovedHooks = append(slices.Clone(approved.ApprovedHooks), r.HooksOnce...)
	if r.View != nil && r.View.Original != original {
		return Plan{}, fmt.Errorf("view of %s used for %s", r.View.Original, original)
	}
	if r.View != nil && caller.SessionID != r.View.View {
		// The caller left its view: remove it if it is empty and still ours, before deciding anew.
		plan.Released = c.ReleaseView(ctx, *r.View)
		if plan.Released != "removed" && plan.Released != "already_absent" {
			return Plan{}, hold("view_"+plan.Released, "이전에 만든 보조 session을 정리하지 못해 이동하지 않았습니다("+plan.Released+").")
		}
		plan.View = nil
	}
	attached := 0
	for _, other := range clients {
		if other.SessionID == original && other.PID != caller.PID {
			attached++
		}
	}
	originalInfo, err := c.SessionOf(ctx, original)
	if err != nil {
		return Plan{}, err
	}
	switch {
	case plan.View != nil:
		plan.Kind = "owned_view"
	case caller.SessionID == original && caller.WindowID == t.WindowID:
		plan.Kind = "same_window"
	case caller.SessionID == original && attached == 0:
		plan.Kind = "single_window"
	case caller.SessionID != original && attached == 0:
		plan.Kind = "switch_session"
	case caller.SessionID != original && originalInfo.WindowID == t.WindowID:
		plan.Kind = "switch_session_window"
	default:
		plan.Kind = "create_view"
	}
	if plan.Kind == "owned_view" {
		// Entering the view again runs the same hooks: the exact approval is checked again.
		if pending, err := c.unapproved(ctx, original, approved); err != nil || len(pending) > 0 {
			if err != nil {
				return Plan{}, err
			}
			return Plan{}, &Hold{Code: "view_hooks", Hooks: pending, Message: "보조 session에 들어갈 때 실행될 hook이 허용 목록에 없습니다."}
		}
	}
	if plan.Kind == "create_view" {
		view, err := c.createView(ctx, original, approved, r.JoinOnce)
		if err != nil {
			return Plan{}, err
		}
		plan.View = &view
	}
	if plan.View != nil {
		if err := c.validateView(ctx, *plan.View, caller.PID); err != nil {
			return Plan{}, err
		}
		plan.Command, err = viewRoute(*caller, *plan.View, t, mode)
	} else {
		plan.Command, err = directRoute(*caller, original, t, plan.Kind, mode)
	}
	return plan, err
}

func (c Client) unapproved(ctx context.Context, original string, allow Allow) ([]Hook, error) {
	hooks, err := c.viewHooks(ctx, original)
	if err != nil {
		return nil, err
	}
	var pending []Hook
	for _, h := range hooks {
		if !allow.approved(h) {
			pending = append(pending, h)
		}
	}
	return pending, nil
}

type groupState struct{ windows, selected, clients, sizes string }

func (c Client) stateOf(ctx context.Context, members []string) (groupState, error) {
	var s groupState
	var err error
	if s.windows, err = c.windowsOf(ctx, members[0]); err != nil {
		return s, err
	}
	var selected []string
	for _, m := range members {
		out, err := c.run(ctx, "display-message", "-p", "-t", m, "#{window_id}")
		if err != nil {
			return s, err
		}
		selected = append(selected, m+"="+strings.TrimSpace(out))
	}
	s.selected = strings.Join(selected, ",")
	clients, err := c.run(ctx, "list-clients", "-F", "#{client_pid}|#{session_id}")
	if err != nil {
		return s, err
	}
	// tmux sizes windows lazily, so only windows that clients show are compared.
	sizes, err := c.run(ctx, "list-clients", "-F", "#{client_pid}|#{window_id}|#{window_width}x#{window_height}")
	if err != nil {
		return s, err
	}
	sortLines := func(text string) string {
		lines := strings.Fields(text)
		slices.Sort(lines)
		return strings.Join(lines, ",")
	}
	s.clients, s.sizes = sortLines(clients), sortLines(sizes)
	return s, nil
}

func newMarker() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// createView makes the caller's own session grouped with the original. An original already grouped with others is
// joined only with the user's setting or a one-time grant for exactly that group; hooks run by the view must be
// approved by hash. Any change to the group, the windows, the clients or the shown sizes undoes the view.
func (c Client) createView(ctx context.Context, original string, allow Allow, once *Group) (View, error) {
	source, err := c.SessionOf(ctx, original)
	if err != nil {
		return View{}, err
	}
	members := []string{original}
	if source.Group != "" {
		if members, err = c.groupMembers(ctx, source.Group); err != nil {
			return View{}, err
		}
	}
	var pendingGroup *Group
	if !slices.Equal(members, []string{original}) {
		g := Group{Name: source.Group, Members: members}
		if !allow.JoinExistingGroup && (once == nil || once.Name != g.Name || !slices.Equal(once.Members, g.Members)) {
			pendingGroup = &g
		}
	}
	pending, err := c.unapproved(ctx, original, allow)
	if err != nil {
		return View{}, err
	}
	if pendingGroup != nil || len(pending) > 0 {
		h := &Hold{Code: "view_hooks", Group: pendingGroup, Hooks: pending}
		switch {
		case pendingGroup != nil && len(pending) > 0:
			h.Code, h.Message = "group_and_hooks", "이 session은 이미 다른 session과 묶여 있고, 보조 session을 만들 때 실행될 hook도 있습니다."
		case pendingGroup != nil:
			h.Code, h.Message = "group_join", "이 session은 이미 다른 session과 묶여 있습니다(tmux group). 다른 화면이 보고 있어 보조 session을 그 group에 더해야 합니다."
		default:
			h.Message = "보조 session을 만들 때 실행될 hook이 있습니다."
		}
		return View{}, h
	}
	before, err := c.stateOf(ctx, members)
	if err != nil {
		return View{}, err
	}
	marker := newMarker()
	name := "wmux-view-" + marker[:12]
	size, _ := c.run(ctx, "show-options", "-t", original, "-v", "default-size")
	if size = strings.TrimSpace(size); size == "" {
		size, _ = c.run(ctx, "show-options", "-g", "-v", "default-size")
		size = strings.TrimSpace(size)
	}
	width, height, ok := strings.Cut(size, "x")
	if _, e1 := strconv.Atoi(width); !ok || e1 != nil {
		return View{}, fmt.Errorf("default-size of %s unknown: %q", original, size)
	}
	if _, e2 := strconv.Atoi(height); e2 != nil {
		return View{}, fmt.Errorf("default-size of %s unknown: %q", original, size)
	}
	destroy, err := c.run(ctx, "show-options", "-g", "-v", "destroy-unattached")
	if err != nil {
		return View{}, err
	}
	destroy = strings.TrimSpace(destroy)
	if !slices.Contains([]string{"off", "on", "keep-last", "keep-group"}, destroy) {
		return View{}, fmt.Errorf("destroy-unattached %q unknown", destroy)
	}
	args := []string{"new-session", "-d", "-t", original, "-s", name, "-x", width, "-y", height, "-P", "-F", "#{session_id}"}
	if destroy != "off" {
		// The detached view would be destroyed before the caller enters it: override only on the view, in the
		// same command list, so the server loop cannot run in between.
		args = append(args, ";", "set-option", "-t", "="+name+":", "destroy-unattached", "off")
	}
	out, err := c.run(ctx, args...)
	if err != nil {
		return View{}, err
	}
	id := strings.TrimSpace(strings.Split(out, "\n")[0])
	if _, err := c.run(ctx, "set-option", "-t", id, viewOwnerOption, marker); err != nil {
		return View{}, err
	}
	info, err := c.SessionOf(ctx, id)
	if err != nil {
		return View{}, err
	}
	view := View{Original: original, View: id, Marker: marker, Group: info.Group, Members: append(slices.Clone(members), id)}
	slices.Sort(view.Members)
	if len(members) > 1 {
		view.GroupJoin = "once"
		if allow.JoinExistingGroup {
			view.GroupJoin = "setting"
		}
	}
	// Approved hooks have run by now. Hooks added after the check, or approved hooks that changed the group, cannot
	// be undone: hold the move and remove only the view.
	after, err := c.unapproved(ctx, original, allow)
	if err != nil {
		return View{}, err
	}
	now, err := c.stateOf(ctx, members)
	if err != nil {
		return View{}, err
	}
	if len(after) > 0 || now != before {
		hooks, _ := c.viewHooks(ctx, original)
		return View{}, &Hold{Code: "view_changed_group", Hooks: hooks, Message: "보조 session을 만드는 동안 group이나 화면 상태가 바뀌어 되돌렸습니다(" +
			c.ReleaseView(ctx, view) + "). 허용했던 hook의 허용을 철회합니다."}
	}
	got, err := c.groupMembers(ctx, info.Group)
	if err != nil {
		return View{}, err
	}
	w1, _ := c.windowsOf(ctx, original)
	w2, _ := c.windowsOf(ctx, id)
	if !slices.Equal(got, view.Members) || w1 != w2 {
		c.ReleaseView(ctx, view)
		return View{}, fmt.Errorf("view group not exact")
	}
	return view, nil
}

func (c Client) validateView(ctx context.Context, v View, callerPID int) error {
	source, err := c.SessionOf(ctx, v.Original)
	if err != nil {
		return err
	}
	view, err := c.SessionOf(ctx, v.View)
	if err != nil {
		return err
	}
	if view.Owner != v.Marker {
		return hold("view_owner_changed", "보조 session의 소유 표식이 바뀌어 이동하지 않았습니다.")
	}
	members, err := c.groupMembers(ctx, v.Group)
	if err != nil {
		return err
	}
	w1, _ := c.windowsOf(ctx, v.Original)
	w2, _ := c.windowsOf(ctx, v.View)
	if source.Group != v.Group || view.Group != v.Group || !slices.Equal(members, v.Members) || w1 != w2 {
		return hold("view_group_changed", "보조 session의 group이 바뀌어 이동하지 않았습니다.")
	}
	clients, err := c.Clients(ctx)
	if err != nil {
		return err
	}
	for _, other := range clients {
		if other.SessionID == v.View && other.PID != callerPID {
			return &Hold{Code: "view_foreign_client", Client: other.Name, Message: "다른 화면(" + other.Name + ")이 wmux 보조 session에 들어와 있어(detach-on-destroy) 이동하지 않았습니다. " +
				"그 화면을 다른 session으로 옮기거나 떼면 다시 쓸 수 있습니다. wmux는 그 화면을 옮기거나 떼지 않습니다."}
		}
	}
	return nil
}

// ReleaseView removes an empty view that is still exactly ours. Anything else keeps it and says why.
func (c Client) ReleaseView(ctx context.Context, v View) string {
	view, err := c.SessionOf(ctx, v.View)
	if err == ErrSessionMissing {
		return "already_absent"
	}
	if err != nil {
		return "retained_view_unavailable"
	}
	if view.Owner != v.Marker {
		return "retained_owner_marker_changed"
	}
	source, err := c.SessionOf(ctx, v.Original)
	if err == ErrSessionMissing {
		return "retained_source_missing"
	}
	if err != nil {
		return "retained_source_unavailable"
	}
	members, err := c.groupMembers(ctx, v.Group)
	if err != nil || source.Group != v.Group || view.Group != v.Group || !slices.Equal(members, v.Members) {
		return "retained_group_changed"
	}
	clients, err := c.Clients(ctx)
	if err != nil {
		return "retained_view_unavailable"
	}
	for _, other := range clients {
		if other.SessionID == v.View {
			return "retained_attached_client"
		}
	}
	w1, _ := c.windowsOf(ctx, v.Original)
	w2, _ := c.windowsOf(ctx, v.View)
	if w1 != w2 {
		return "retained_windows_not_shared"
	}
	condition := andFormat(append(ownerChecks(v), "#{==:#{session_attached},0}"))
	c.run(ctx, "if-shell", "-F", "-t", v.View, condition, "kill-session -t "+quote(v.View))
	if _, err := c.SessionOf(ctx, v.View); err == ErrSessionMissing {
		return "removed"
	}
	return "retained_native_guard"
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func modalCheck(t Target) string {
	// Versions before 3.8 expand the unknown variable to empty, so the same check holds everywhere.
	return "#{||:#{==:#{window_modal_pane},},#{==:#{window_modal_pane}," + t.PaneID + "}}"
}

func paneCheck(caller ClientInfo, t Target, mode string) string {
	if mode == "client" {
		return "#{m:*active-pane*,#{client_flags}}"
	}
	// Sessions whose current window is the target and that have a client other than the caller.
	shown := "#{S:#{?#{&&:#{==:#{window_id}," + t.WindowID + "},#{e|>:#{session_attached},#{?#{==:#{session_id}," +
		caller.SessionID + "},1,0}}},x,}}"
	return "#{||:#{==:#{pane_active},1},#{==:" + shown + ",}}"
}

func andFormat(checks []string) string {
	condition := checks[len(checks)-1]
	for i := len(checks) - 2; i >= 0; i-- {
		condition = "#{&&:" + checks[i] + "," + condition + "}"
	}
	return condition
}

var sessionNamePattern = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_./+-]+$`)

func callerChecks(caller ClientInfo) ([]string, error) {
	if caller.PID <= 1 || !regexp.MustCompile(`^\d+$`).MatchString(caller.Created) || !sessionNamePattern.MatchString(caller.SessionName) {
		return nil, fmt.Errorf("caller identity cannot be checked natively (session name %q)", caller.SessionName)
	}
	return []string{"#{==:#{client_pid}," + strconv.Itoa(caller.PID) + "}", "#{==:#{client_created}," + caller.Created + "}",
		"#{==:#{client_session}," + caller.SessionName + "}"}, nil
}

func directRoute(caller ClientInfo, original string, t Target, kind, mode string) (string, error) {
	who, err := callerChecks(caller)
	if err != nil {
		return "", err
	}
	full := t.path(original)
	checks := append([]string{"#{==:#{session_id}," + original + "}"}, who...)
	checks = append(checks, paneCheck(caller, t, mode), "#{==:#{window_id},"+t.WindowID+"}", "#{==:#{pane_pid},"+strconv.Itoa(t.PanePID)+"}",
		"#{==:#{pane_dead},0}", modalCheck(t))
	action := "select-pane -t " + quote(full)
	switch kind {
	case "same_window":
		checks = append(checks, "#{==:#{window_active},1}")
	case "single_window":
		checks = append(checks, "#{==:#{session_attached},1}")
		action = "select-window -t " + quote(original+":"+t.WindowID) + " ; " + action
	case "switch_session":
		checks = append(checks, "#{==:#{session_attached},0}")
		action = "switch-client -t " + quote(original) + " ; select-window -t " + quote(original+":"+t.WindowID) + " ; " + action
	case "switch_session_window":
		checks = append(checks, "#{==:#{window_active},1}")
		action = "switch-client -t " + quote(original) + " ; " + action
	default:
		return "", fmt.Errorf("route kind %q", kind)
	}
	return "if-shell -F -t " + quote(full) + " " + quote(andFormat(checks)) + " " + quote(action) + "\n", nil
}

func ownerChecks(v View) []string {
	source := "#{S:#{?#{&&:#{==:#{session_id}," + v.Original + "},#{==:#{session_group}," + v.Group + "}},1,}}"
	return []string{"#{==:#{session_id}," + v.View + "}", "#{==:#{" + viewOwnerOption + "}," + v.Marker + "}",
		"#{==:#{session_group}," + v.Group + "}", "#{==:#{session_group_size}," + strconv.Itoa(len(v.Members)) + "}",
		"#{==:" + source + ",1}"}
}

func viewRoute(caller ClientInfo, v View, t Target, mode string) (string, error) {
	who, err := callerChecks(caller)
	if err != nil {
		return "", err
	}
	if !sessionNamePattern.MatchString(v.Group) || len(v.Marker) != 32 {
		return "", fmt.Errorf("view identity invalid")
	}
	full := t.path(v.View)
	attached := "0"
	if caller.SessionID == v.View {
		attached = "1"
	}
	checks := append(ownerChecks(v), who...)
	checks = append(checks, paneCheck(caller, t, mode), "#{==:#{session_attached},"+attached+"}", "#{==:#{window_id},"+t.WindowID+"}",
		"#{==:#{pane_pid},"+strconv.Itoa(t.PanePID)+"}", "#{==:#{pane_dead},0}", modalCheck(t))
	if caller.SessionID == v.Original {
		// The view is needed only while another client stays on the original. Without one, leaving the original
		// could also let destroy-unattached remove it, so hold the move.
		checks = append(checks, "#{e|>=:#{S:#{?#{==:#{session_id},"+v.Original+"},#{session_attached},}},2}")
	}
	action := "switch-client -t " + quote(v.View) + " ; select-window -t " + quote(v.View+":"+t.WindowID) + " ; select-pane -t " + quote(full)
	return "if-shell -F -t " + quote(full) + " " + quote(andFormat(checks)) + " " + quote(action) + "\n", nil
}

// EnableActivePane turns on the caller's active-pane flag after the user chose it on the hold screen.
func (c Client) EnableActivePane(ctx context.Context, clientName string) error {
	_, err := c.run(ctx, "refresh-client", "-t", clientName, "-f", "active-pane")
	return err
}

// ViewOriginal is the original session the plan's view belongs to ("" without a view).
func (p Plan) ViewOriginal() string {
	if p.View != nil {
		return p.View.Original
	}
	return p.original
}
