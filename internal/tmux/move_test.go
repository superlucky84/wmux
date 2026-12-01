package tmux

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// moveWorld is an own tmux server (-f /dev/null) with clients attached through `script`, so key presses reach each
// client's own command queue as on a real terminal.
type moveWorld struct {
	t   *testing.T
	dir string
	c   Client
}

type attached struct {
	w     *moveWorld
	info  ClientInfo
	stdin io.WriteCloser
	cmd   *exec.Cmd
}

func newMoveWorld(t *testing.T) *moveWorld {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "wmux-mv-")
	if err != nil {
		t.Fatal(err)
	}
	dir, _ = filepath.EvalSymlinks(dir)
	w := &moveWorld{t: t, dir: dir, c: Client{Socket: filepath.Join(dir, "s")}}
	t.Cleanup(func() {
		exec.Command("tmux", "-S", w.c.Socket, "kill-server").Run()
		os.RemoveAll(dir)
	})
	w.run("-f", "/dev/null", "new-session", "-d", "-s", "A", "-x", "120", "-y", "40", "/bin/sleep", "600")
	w.run("set-option", "-g", "default-size", "120x40")
	// prefix+r runs this client's route; prefix+q records this client's own key context.
	w.run("bind-key", "-T", "prefix", "r", "source-file", "-q", "-F", filepath.Join(dir, "route-#{client_pid}.conf"))
	w.run("bind-key", "-T", "prefix", "q", "run-shell", "echo '#{session_id} #{window_id} #{pane_id}' > "+filepath.Join(dir, "ctx-#{client_pid}"))
	return w
}

func (w *moveWorld) run(args ...string) string {
	w.t.Helper()
	out, err := exec.Command("tmux", append([]string{"-S", w.c.Socket}, args...)...).CombinedOutput()
	if err != nil {
		w.t.Fatalf("tmux %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *moveWorld) pane(target string) Target {
	w.t.Helper()
	f := strings.Fields(w.run("display-message", "-p", "-t", target, "#{session_id} #{window_id} #{pane_id} #{pane_pid}"))
	pid, _ := strconv.Atoi(f[3])
	return Target{SessionID: f[0], WindowID: f[1], PaneID: f[2], PanePID: pid}
}

func (w *moveWorld) attach(session string, flags ...string) *attached {
	w.t.Helper()
	before, _ := w.c.Clients(context.Background())
	args := []string{"-q", "/dev/null", "tmux", "-S", w.c.Socket, "attach", "-t", session}
	if len(flags) > 0 {
		args = append(args, "-f", strings.Join(flags, ","))
	}
	cmd := exec.Command("script", args...)
	// A terminal type of its own: CI runners have no TERM, and tmux refuses to attach without one.
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	stdin, _ := cmd.StdinPipe()
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	a := &attached{w: w, stdin: stdin, cmd: cmd}
	w.t.Cleanup(func() { stdin.Close(); cmd.Process.Kill(); cmd.Wait() })
	for i := 0; i < 100; i++ {
		now, _ := w.c.Clients(context.Background())
		for _, c := range now {
			known := false
			for _, b := range before {
				known = known || b.Name == c.Name
			}
			if !known {
				a.info = c
				return a
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	w.t.Fatal("client did not attach")
	return nil
}

// where presses prefix+q in this client and reads its own session, window and pane.
func (a *attached) where() (string, string, string) {
	a.w.t.Helper()
	path := filepath.Join(a.w.dir, "ctx-"+strconv.Itoa(a.info.PID))
	os.Remove(path)
	io.WriteString(a.stdin, "\x02q")
	for i := 0; i < 100; i++ {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			f := strings.Fields(string(data))
			if len(f) == 3 {
				return f[0], f[1], f[2]
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	a.w.t.Fatal("no key context")
	return "", "", ""
}

// move plans and runs a move from this client's own key queue, as the popup binding does.
func (a *attached) move(r MoveRequest) (Plan, error) {
	a.w.t.Helper()
	r.CallerName, r.CallerPID = a.info.Name, a.info.PID
	plan, err := a.w.c.Plan(context.Background(), r)
	if err != nil {
		return plan, err
	}
	os.WriteFile(filepath.Join(a.w.dir, "route-"+strconv.Itoa(a.info.PID)+".conf"), []byte(plan.Command), 0o600)
	io.WriteString(a.stdin, "\x02r")
	time.Sleep(300 * time.Millisecond)
	return plan, nil
}

func (a *attached) at(t *testing.T, want Target, session string) {
	t.Helper()
	s, w, p := a.where()
	if s != session || w != want.WindowID || p != want.PaneID {
		t.Fatalf("client %s at %s %s %s, want %s %s %s", a.info.Name, s, w, p, session, want.WindowID, want.PaneID)
	}
}

// clientMode skips a test of the per-client pane selection on tmux 3.8 and later, which removed it.
func (w *moveWorld) clientMode() {
	if major, minor, _ := w.c.VersionNumbers(context.Background()); major > 3 || (major == 3 && minor >= 8) {
		w.t.Skip("tmux 3.8+ has one pane selection per window; see TestSharedSelection")
	}
}

func holdCode(err error) string {
	var h *Hold
	if errors.As(err, &h) {
		return h.Code
	}
	return fmt.Sprint(err)
}

func TestMovesWithinTheCallersSessionLeaveOtherClientsWhereTheyAre(t *testing.T) {
	w := newMoveWorld(t)
	w.clientMode()
	w.run("split-window", "-d", "-t", "A:0", "/bin/sleep", "600")
	w.run("new-window", "-d", "-t", "A", "/bin/sleep", "600")
	first, second, other := w.pane("A:0.0"), w.pane("A:0.1"), w.pane("A:1.0")
	caller := w.attach("A", "active-pane")
	watcher := w.attach("A", "active-pane")
	plan, err := caller.move(MoveRequest{Target: second})
	if err != nil || plan.Kind != "same_window" {
		t.Fatalf("same window: %+v %v", plan, err)
	}
	caller.at(t, second, first.SessionID)
	watcher.at(t, first, first.SessionID)

	// Another window while a second client watches the original: the caller gets its own view.
	plan, err = caller.move(MoveRequest{Target: other})
	if err != nil || plan.Kind != "create_view" || plan.View == nil {
		t.Fatalf("other window: %+v %v", plan, err)
	}
	caller.at(t, other, plan.View.View)
	watcher.at(t, first, first.SessionID)
	if got := w.run("display-message", "-p", "-t", first.SessionID, "#{window_id}"); got != first.WindowID {
		t.Fatalf("original's window moved to %s", got)
	}
	// Inside its view the caller moves again without a new view.
	view := plan.View
	plan, err = caller.move(MoveRequest{Target: first, View: view})
	if err != nil || plan.Kind != "owned_view" || plan.View.View != view.View {
		t.Fatalf("in view: %+v %v", plan, err)
	}
	caller.at(t, first, view.View)

	// The same pane named through the view's session id still uses this view, not a second one.
	throughView := first
	throughView.SessionID = view.View
	plan, err = caller.move(MoveRequest{Target: throughView, ViewFor: func(original string) *View {
		if original == view.Original {
			return view
		}
		return nil
	}})
	if err != nil || plan.Kind != "owned_view" || plan.View.View != view.View {
		t.Fatalf("pane named through the view: %+v %v", plan, err)
	}

	// Back on the original by hand, the next move removes the empty view first.
	w.run("switch-client", "-c", caller.info.Name, "-t", first.SessionID)
	plan, err = caller.move(MoveRequest{Target: second, View: view})
	if err != nil || plan.Released != "removed" || plan.Kind != "same_window" || plan.View != nil {
		t.Fatalf("after return: %+v %v", plan, err)
	}
	if _, err := w.c.SessionOf(context.Background(), view.View); err != ErrSessionMissing {
		t.Fatalf("view kept: %v", err)
	}
}

func TestAloneInTheSessionTheCallerChangesWindowDirectly(t *testing.T) {
	w := newMoveWorld(t)
	w.clientMode()
	w.run("new-window", "-d", "-t", "A", "/bin/sleep", "600")
	target := w.pane("A:1.0")
	caller := w.attach("A", "active-pane")
	plan, err := caller.move(MoveRequest{Target: target})
	if err != nil || plan.Kind != "single_window" {
		t.Fatalf("%+v %v", plan, err)
	}
	caller.at(t, target, target.SessionID)
}

func TestMovesToAnotherSession(t *testing.T) {
	w := newMoveWorld(t)
	w.clientMode()
	w.run("new-session", "-d", "-s", "T", "/bin/sleep", "600")
	w.run("new-window", "-d", "-t", "A", "/bin/sleep", "600")
	front, back := w.pane("A:0.0"), w.pane("A:1.0")
	caller := w.attach("T", "active-pane")
	// Nobody on A: switch and select freely.
	plan, err := caller.move(MoveRequest{Target: back})
	if err != nil || plan.Kind != "switch_session" {
		t.Fatalf("unattached: %+v %v", plan, err)
	}
	caller.at(t, back, back.SessionID)
	w.run("switch-client", "-c", caller.info.Name, "-t", "T")
	// Someone on A's window 0: the caller may join that window, but window 1 needs a view.
	w.run("select-window", "-t", "A:0")
	watcher := w.attach("A", "active-pane")
	plan, err = caller.move(MoveRequest{Target: front})
	if err != nil || plan.Kind != "switch_session_window" {
		t.Fatalf("shown window: %+v %v", plan, err)
	}
	caller.at(t, front, front.SessionID)
	w.run("switch-client", "-c", caller.info.Name, "-t", "T")
	plan, err = caller.move(MoveRequest{Target: back})
	if err != nil || plan.Kind != "create_view" {
		t.Fatalf("hidden window: %+v %v", plan, err)
	}
	caller.at(t, back, plan.View.View)
	watcher.at(t, front, front.SessionID)
}

func TestHeldMoves(t *testing.T) {
	w := newMoveWorld(t)
	w.clientMode()
	w.run("split-window", "-d", "-t", "A:0", "/bin/sleep", "600")
	w.run("new-window", "-d", "-t", "A", "/bin/sleep", "600")
	second, other := w.pane("A:0.1"), w.pane("A:1.0")
	caller := w.attach("A", "active-pane")
	w.attach("A", "active-pane")
	ctx := context.Background()

	stale := second
	stale.PanePID++
	if _, err := caller.move(MoveRequest{Target: stale}); holdCode(err) != "pane_changed" {
		t.Fatalf("replaced pane: %v", err)
	}
	if major, minor, _ := w.c.VersionNumbers(ctx); major == 3 && minor < 8 {
		plain := w.attach("A")
		if _, err := plain.move(MoveRequest{Target: second}); holdCode(err) != "active_pane_missing" {
			t.Fatalf("no active-pane flag: %v", err)
		}
		if err := w.c.EnableActivePane(ctx, plain.info.Name); err != nil {
			t.Fatal(err)
		}
		plain.info.Flags += ",active-pane"
		if plan, err := plain.move(MoveRequest{Target: second}); err != nil || plan.Kind != "same_window" {
			t.Fatalf("after enabling active-pane: %+v %v", plan, err)
		}
	}

	// A hook that a view would run is held until approved by hash; "once" covers only this move.
	w.run("set-hook", "-g", "session-created", "display-message created")
	_, err := caller.move(MoveRequest{Target: other})
	var h *Hold
	if !errors.As(err, &h) || h.Code != "view_hooks" || len(h.Hooks) != 1 || h.Hooks[0].Name != "session-created" || h.Hooks[0].Command == "" {
		t.Fatalf("hook hold: %v", err)
	}
	plan, err := caller.move(MoveRequest{Target: other, HooksOnce: h.Hooks})
	if err != nil || plan.Kind != "create_view" {
		t.Fatalf("approved once: %+v %v", plan, err)
	}
	caller.at(t, other, plan.View.View)
	w.run("set-hook", "-gu", "session-created")
}

func TestAnExistingGroupIsJoinedOnlyWhenAllowed(t *testing.T) {
	w := newMoveWorld(t)
	w.clientMode()
	w.run("new-window", "-d", "-t", "A", "/bin/sleep", "600")
	w.run("new-session", "-d", "-t", "A", "-s", "A2")
	target := w.pane("A:1.0")
	caller := w.attach("A", "active-pane")
	w.attach("A", "active-pane")
	_, err := caller.move(MoveRequest{Target: target})
	var h *Hold
	if !errors.As(err, &h) || h.Code != "group_join" || h.Group == nil || len(h.Group.Members) != 2 {
		t.Fatalf("group hold: %v", err)
	}
	wrong := *h.Group
	wrong.Members = []string{wrong.Members[0]}
	if _, err := caller.move(MoveRequest{Target: target, JoinOnce: &wrong}); holdCode(err) != "group_join" {
		t.Fatalf("grant for another group: %v", err)
	}
	plan, err := caller.move(MoveRequest{Target: target, JoinOnce: h.Group})
	if err != nil || plan.View == nil || plan.View.GroupJoin != "once" || len(plan.View.Members) != 3 {
		t.Fatalf("join once: %+v %v", plan, err)
	}
	caller.at(t, target, plan.View.View)
}

func TestRoutesCheckTheCallerAndThePaneNatively(t *testing.T) {
	caller := ClientInfo{Name: "/dev/ttys1", PID: 4242, Created: "1795860065", SessionID: "$1", SessionName: "A", Flags: "attached,active-pane"}
	target := Target{SessionID: "$1", WindowID: "@2", PaneID: "%3", PanePID: 777}
	route, err := directRoute(caller, "$1", target, "same_window", "client")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"#{client_pid},4242", "#{client_created},1795860065", "#{pane_pid},777", "#{pane_dead},0",
		"active-pane", "#{window_active},1", "select-pane -t", "$1:@2.%3"} {
		if !strings.Contains(route, want) {
			t.Errorf("route lacks %q: %s", want, route)
		}
	}
	for _, okName := range []string{"joongangscript-2-분야별홈", "feat/login+v2"} {
		c := caller
		c.SessionName = okName
		got, err := directRoute(c, "$1", target, "same_window", "client")
		if err != nil {
			t.Errorf("valid session name %q rejected: %v", okName, err)
		}
		if !strings.Contains(got, "#{client_session},"+okName+"}") {
			t.Errorf("route lacks session check for %q: %s", okName, got)
		}
	}
	for _, bad := range []string{"bad name;", "a,b", "#{foo}", "a}b", "a'b"} {
		if _, err := directRoute(ClientInfo{PID: 4242, Created: "1", SessionName: bad}, "$1", target, "same_window", "client"); err == nil {
			t.Errorf("unsafe session name %q was accepted", bad)
		}
	}
	shared, _ := directRoute(caller, "$1", target, "single_window", "shared")
	if !strings.Contains(shared, "#{pane_active},1") || !strings.Contains(shared, "#{session_attached},1") {
		t.Errorf("shared route: %s", shared)
	}
}

func TestSharedSelectionMovesOnlyWhereNoOtherClientIsAffected(t *testing.T) {
	w := newMoveWorld(t)
	if major, minor, _ := w.c.VersionNumbers(context.Background()); major == 3 && minor < 8 {
		t.Skip("needs tmux 3.8+ (run with a 3.8 tmux first on PATH)")
	}
	w.run("split-window", "-d", "-t", "A:0", "/bin/sleep", "600")
	w.run("new-window", "-d", "-t", "A", "/bin/sleep", "600")
	first, second, other := w.pane("A:0.0"), w.pane("A:0.1"), w.pane("A:1.0")
	caller := w.attach("A")
	watcher := w.attach("A")
	if _, err := caller.move(MoveRequest{Target: second}); holdCode(err) != "shared_pane" {
		t.Fatalf("pane of a window another client shows: %v", err)
	}
	plan, err := caller.move(MoveRequest{Target: other})
	if err != nil || plan.Kind != "create_view" {
		t.Fatalf("window nobody else shows: %+v %v", plan, err)
	}
	caller.at(t, other, plan.View.View)
	watcher.at(t, first, first.SessionID)
	if _, err := caller.move(MoveRequest{Target: second, View: plan.View}); holdCode(err) != "shared_pane" {
		t.Fatalf("from the view to a shown window: %v", err)
	}
	// The pane already selected in that window is allowed: nothing changes for the watcher.
	if plan, err := caller.move(MoveRequest{Target: first, View: plan.View}); err != nil || plan.Kind != "owned_view" {
		t.Fatalf("selected pane: %+v %v", plan, err)
	}
	caller.at(t, first, plan.View.View)
	watcher.at(t, first, first.SessionID)
}

func TestWithoutActivePaneTheCallerMovesWhereNobodyElseLooks(t *testing.T) {
	w := newMoveWorld(t)
	w.clientMode()
	w.run("split-window", "-d", "-t", "A:0", "/bin/sleep", "600")
	w.run("new-window", "-d", "-t", "A", "/bin/sleep", "600")
	w.run("new-session", "-d", "-s", "B", "/bin/sleep", "600")
	second, other := w.pane("A:0.1"), w.pane("A:1.0")
	plain := w.attach("A") // an ordinary attach: no active-pane flag
	plan, err := plain.move(MoveRequest{Target: second})
	if err != nil || plan.Kind != "same_window" {
		t.Fatalf("same window, nobody else: %+v %v", plan, err)
	}
	plain.at(t, second, second.SessionID)
	if plan, err = plain.move(MoveRequest{Target: other}); err != nil || plan.Kind != "single_window" {
		t.Fatalf("other window, nobody else: %+v %v", plan, err)
	}
	plain.at(t, other, other.SessionID)
	// Another client on that window: held, with the offer to give this client its own selection.
	watcher := w.attach("B")
	w.run("switch-client", "-c", watcher.info.Name, "-t", "A")
	first := w.pane("A:1.0")
	w.run("split-window", "-d", "-t", "A:1", "/bin/sleep", "600")
	split := w.pane("A:1.1")
	_, err = plain.move(MoveRequest{Target: split})
	var h *Hold
	if !errors.As(err, &h) || h.Code != "active_pane_missing" || h.Client != watcher.info.Name {
		t.Fatalf("watched window: %v", err)
	}
	if err := w.c.EnableActivePane(context.Background(), plain.info.Name); err != nil {
		t.Fatal(err)
	}
	if plan, err := plain.move(MoveRequest{Target: split}); err != nil || plan.Kind != "same_window" {
		t.Fatalf("after enabling: %+v %v", plan, err)
	}
	plain.at(t, split, split.SessionID)
	watcher.at(t, first, first.SessionID)
}

func TestMoveWorksFromUnicodeSessionName(t *testing.T) {
	w := newMoveWorld(t)
	name := "joongangscript-2-분야별홈"
	w.run("new-session", "-d", "-s", name, "-x", "120", "-y", "40", "/bin/sleep", "600")
	w.run("new-window", "-d", "-t", name, "/bin/sleep", "600")
	first, second, other := w.pane(name+":0.0"), w.pane(name+":1.0"), w.pane("A:0.0")

	caller := w.attach(name)
	// Same-session window move from a Korean-named session.
	plan, err := caller.move(MoveRequest{Target: second})
	if err != nil || plan.Kind != "single_window" {
		t.Fatalf("unicode single_window: %+v %v", plan, err)
	}
	caller.at(t, second, second.SessionID)

	// Grouped view creation when another client is attached to the Korean-named session.
	watcher := w.attach(name)
	plan, err = caller.move(MoveRequest{Target: first})
	if err != nil || plan.Kind != "create_view" || plan.View == nil {
		t.Fatalf("unicode create_view: %+v %v", plan, err)
	}
	caller.at(t, first, plan.View.View)
	watcher.at(t, second, second.SessionID)

	// Switching away to another session also works from the grouped view.
	plan, err = caller.move(MoveRequest{Target: other})
	if err != nil || plan.Kind != "switch_session" {
		t.Fatalf("unicode switch_session: %+v %v", plan, err)
	}
	caller.at(t, other, other.SessionID)
}
