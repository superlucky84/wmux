package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/tmux"
	"github.com/superlucky84/wmux/internal/tui"
)

// popupClient is a tmux client attached through `script`, so keys reach its own queue and popups open on it.
type popupClient struct {
	stdin io.WriteCloser
	pid   int
	name  string
}

func (w *joinWorld) attachClient(session string) *popupClient {
	w.t.Helper()
	before := w.tmux("list-clients", "-F", "#{client_name}")
	// An ordinary attach, as a user's terminal does: no active-pane flag.
	cmd := exec.Command("script", "-q", "/dev/null", "tmux", "-S", w.socket, "attach", "-t", session)
	// A terminal type of its own: CI runners have no TERM, and tmux refuses to attach without one.
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	stdin, _ := cmd.StdinPipe()
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { stdin.Close(); cmd.Process.Kill(); cmd.Wait() })
	for i := 0; i < 100; i++ {
		for _, line := range strings.Split(w.tmux("list-clients", "-F", "#{client_name} #{client_pid}"), "\n") {
			f := strings.Fields(line)
			if len(f) == 2 && !strings.Contains(before, f[0]) {
				pid, _ := strconv.Atoi(f[1])
				time.Sleep(time.Second) // a prefix sent right after attaching can be lost (Phase 0 fixture finding)
				return &popupClient{stdin: stdin, pid: pid, name: f[0]}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	w.t.Fatal("client did not attach")
	return nil
}

func (c *popupClient) keys(s string) {
	io.WriteString(c.stdin, s)
	time.Sleep(150 * time.Millisecond)
}

func TestLetterShortcutsCreateTowerAndInvitePane(t *testing.T) {
	w := newJoinWorld(t)
	binary := filepath.Join(w.dir, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	for _, extra := range [][]string{{"--key", "F12"}, nil} {
		keys := exec.Command(binary, append([]string{"keys", "install", "--socket", w.socket}, extra...)...)
		keys.Env = append(os.Environ(), "WMUX_TMUX_CONFIG_FILES=")
		if out, err := keys.CombinedOutput(); err != nil {
			t.Fatalf("keys install %v: %v %s", extra, err, out)
		}
	}
	client := tmux.Client{Socket: w.socket}
	if key, err := client.PopupKey(context.Background()); err != nil || key != "v" {
		t.Fatalf("default popup key %q: %v", key, err)
	}
	legacy := keyTool{socket: w.socket, key: "F12"}
	if keys, err := legacy.binding(); err != nil || !tmux.IsPopupBinding(keys) {
		t.Fatalf("the old binding changed: %s (%v)", keys, err)
	}

	wait := func(label string, ready func() bool) {
		t.Helper()
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(40 * time.Millisecond) {
			if ready() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s", label)
	}
	findTower := func(name string) controller.TowerSummary {
		towers, err := w.d.Service().Towers(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, tower := range towers {
			if tower.Name == name {
				return tower
			}
		}
		return controller.TowerSummary{}
	}
	agyPane := w.agent("agy", "WMUX_FAKE_AGENT=idle")
	caller := w.attachClient("base")
	clientPane := func() string {
		for _, line := range strings.Split(w.tmux("list-clients", "-F", "#{client_pid} #{pane_id}"), "\n") {
			if pid, pane, ok := strings.Cut(line, " "); ok && pid == strconv.Itoa(caller.pid) {
				return pane
			}
		}
		return ""
	}
	caller.keys("\x02v")
	time.Sleep(1500 * time.Millisecond) // let the popup attach before sending its own keys
	caller.keys("n")
	caller.keys("Shortcut tower")
	caller.keys("\r")
	var towerID string
	wait("the new tower", func() bool {
		towerID = findTower("Shortcut tower").ID
		return towerID != ""
	})
	caller.keys("\r")
	var towerPane string
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("client at %s", clientPane())
			if towerPane != "" {
				t.Logf("tower screen (%s):\n%s", towerPane, w.tmux("capture-pane", "-p", "-t", towerPane))
			}
			route, _ := os.ReadFile(routePath(w.home, caller.pid))
			t.Logf("caller route:\n%s", route)
			t.Logf("panes:\n%s", w.tmux("list-panes", "-a", "-F", "#{session_name}:#{window_name} #{pane_id} #{pane_current_command} #{@wmux_tower}"))
		}
	})
	wait("the selected tower's screen", func() bool {
		towerPane = clientPane()
		return towerPane != "" && w.tmux("display-message", "-p", "-t", towerPane, "#{@wmux_tower}") == towerID &&
			strings.Contains(w.tmux("capture-pane", "-p", "-t", towerPane), "Ctrl+K")
	})
	capture := func(want string) {
		t.Helper()
		wait(want, func() bool { return strings.Contains(w.tmux("capture-pane", "-p", "-t", towerPane), want) })
	}
	agyWindow := w.tmux("display-message", "-p", "-t", agyPane, "#{window_id}")
	w.tmux("new-session", "-d", "-s", "agents", "/bin/sleep", "120")
	w.tmux("move-window", "-s", agyWindow, "-t", "agents:")
	clientRPC, err := connect(w.home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { clientRPC.Close() })
	var original daemon.Candidate
	wait("the discovered agent in another tmux session", func() bool {
		var agents []daemon.Candidate
		if err := callDaemon(clientRPC, "sessions.discover", map[string]string{"tmux_socket": w.socket}, &agents); err != nil {
			t.Fatal(err)
		}
		if len(agents) == 1 && agents[0].ID == agyPane && agents[0].SessionName == "agents" && agents[0].JoinedSessionID == "" {
			original = agents[0]
			return true
		}
		return false
	})
	caller.keys("\x0c")
	capture("Shortcut tower")
	if strings.Contains(w.tmux("capture-pane", "-p", "-t", towerPane), "미참여") {
		t.Fatalf("tower list overlay should not clutter with unjoined agents")
	}
	caller.keys("q") // close list overlay
	capture("대상 없음")
	// The agent joins no tower yet, so the screen suggests it (RQ-53) and the invite screen opens with it selected.
	// Waiting for the suggestion keeps this deterministic; Space then leaves the single invite with an alias.
	capture("새 에이전트 1개")
	caller.keys("\x07i")
	capture("[x] " + agyPane + "  Antigravity")
	caller.keys(" ")
	capture("Enter 별칭 입력")
	caller.keys("\r")
	capture("Enter 초대")
	caller.keys("A")
	fixture, err := filepath.Glob(filepath.Join(w.dir, "bin-*", "agy"))
	if err != nil || len(fixture) != 1 {
		t.Fatalf("agy fixture %v: %v", fixture, err)
	}
	w.tmux("respawn-pane", "-k", "-t", agyPane, "env", "WMUX_FAKE_AGENT=idle", fixture[0])
	wait("the replacement agy", func() bool {
		out, err := w.cli("session", "candidates", "--tower", towerID)
		return err == nil && strings.Contains(out, "antigravity")
	})
	err = callDaemon(clientRPC, "pane.locate", map[string]any{
		"tmux_socket": w.socket, "provider": original.Provider, "binding": original.Binding,
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "binding_changed") {
		t.Fatalf("the old discovery binding located a replacement agent: %v", err)
	}
	caller.keys("\r")
	capture("binding_changed")
	if tower := findTower("Shortcut tower"); len(tower.Sessions) != 0 {
		t.Fatalf("invited a replacement pane: %+v", tower.Sessions)
	}
	caller.keys("\x1b")
	capture("Enter 별칭 입력")
	caller.keys("\r")
	capture("Enter 초대")
	caller.keys("A")
	caller.keys("\r")
	wait("the Antigravity membership", func() bool {
		sessions := findTower("Shortcut tower").Sessions
		return len(sessions) == 1 && sessions[0].Alias == "A" && sessions[0].Provider == "antigravity"
	})
	var agents []daemon.Candidate
	if err := callDaemon(clientRPC, "sessions.discover", map[string]string{"tmux_socket": w.socket}, &agents); err != nil ||
		len(agents) != 1 || agents[0].JoinedSessionID == "" {
		t.Fatalf("joined agent discovery: %+v, %v", agents, err)
	}
	caller.keys("\x02v")
	time.Sleep(1500 * time.Millisecond)
	caller.keys("j") // from this tower's header to the newly invited session
	caller.keys("\r")
	wait("the original agy pane", func() bool {
		return clientPane() == agyPane
	})
	// Outside the tower (on agyPane), pressing prefix+v returns straight to the last entered tower without a popup.
	caller.keys("\x02v")
	wait("1-step return to the last tower", func() bool {
		got := clientPane()
		return strings.TrimSpace(w.tmux("display-message", "-p", "-t", got, "#{@wmux_tower}")) == towerID
	})
	// Close the tower with Ctrl+C, then press prefix+v again -> reopens and returns directly to that same tower.
	caller.keys("\x03")
	wait("tower pane closed", func() bool {
		got := clientPane()
		return strings.TrimSpace(w.tmux("display-message", "-p", "-t", got, "#{@wmux_tower}")) == ""
	})
	caller.keys("\x02v")
	wait("reopened last tower directly", func() bool {
		got := clientPane()
		return strings.TrimSpace(w.tmux("display-message", "-p", "-t", got, "#{@wmux_tower}")) == towerID
	})
}

func TestPopupKeyMovesTheCallingClientToTheChosenSession(t *testing.T) {
	w := newJoinWorld(t)
	binary := filepath.Join(w.dir, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	pane := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", "A"); err != nil {
		t.Fatalf("invite: %v %s", err, out)
	}
	ctxFile := filepath.Join(w.dir, "ctx")
	w.tmux("bind-key", "-T", "prefix", "q", "run-shell", "echo '#{pane_id}' > "+ctxFile)
	keys := exec.Command(binary, "keys", "install", "--socket", w.socket, "--key", "F11")
	keys.Env = append(os.Environ(), "WMUX_TMUX_CONFIG_FILES=")
	if out, err := keys.CombinedOutput(); err != nil || !strings.Contains(string(out), "등록했습니다") {
		t.Fatalf("keys install: %v %s", err, out)
	}
	status := exec.Command(binary, "keys", "status", "--socket", w.socket, "--key", "F11")
	if out, _ := status.CombinedOutput(); !strings.Contains(string(out), "wmux 목록 레이어") {
		t.Fatalf("keys status: %s", out)
	}
	same := exec.Command(binary, "keys", "install", "--socket", w.socket, "--key", "F11")
	same.Env = keys.Env
	if out, err := same.CombinedOutput(); err != nil || !strings.Contains(string(out), "이미 wmux 목록 레이어") {
		t.Fatalf("reinstall from the same binary: %v %s", err, out)
	}
	// A binding left by another binary (a dev build before a Homebrew install) is refreshed, without --yes.
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(w.dir, "moved", "wmux")
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moved, data, 0o755); err != nil {
		t.Fatal(err)
	}
	refresh := exec.Command(moved, "keys", "install", "--socket", w.socket, "--key", "F11")
	refresh.Env = keys.Env
	if out, err := refresh.CombinedOutput(); err != nil || !strings.Contains(string(out), "지금 실행 파일로 바꿨습니다") {
		t.Fatalf("stale binding not refreshed: %v %s", err, out)
	}
	if line, err := (keyTool{socket: w.socket, key: "F11"}).binding(); err != nil || !strings.Contains(line, moved) {
		t.Fatalf("binding after refresh: %s (%v)", line, err)
	}
	again := exec.Command(binary, "keys", "install", "--socket", w.socket, "--key", "q")
	again.Env = keys.Env
	if out, err := again.CombinedOutput(); err == nil || !strings.Contains(string(out), "다른 명령이 씁니다") {
		t.Fatalf("a used key was taken without --yes: %s", out)
	}

	caller := w.attachClient("base")
	where := func() string {
		os.Remove(ctxFile)
		caller.keys("\x02q")
		for i := 0; i < 60; i++ {
			if data, err := os.ReadFile(ctxFile); err == nil && len(data) > 0 {
				return strings.TrimSpace(string(data))
			}
			time.Sleep(50 * time.Millisecond)
		}
		return ""
	}
	start := where()
	caller.keys("\x02\x1b[23~") // prefix + F11 opens the list layer in a popup on this client
	time.Sleep(1500 * time.Millisecond)
	caller.keys("\x1b[B") // from the tower header down to A
	caller.keys("\r")
	time.Sleep(time.Second)
	if got := where(); got != pane {
		route, _ := os.ReadFile(filepath.Join(w.home, "routes", "route-"+strconv.Itoa(caller.pid)+".conf"))
		t.Fatalf("client at %s (started %s), want %s; route %q", got, start, pane, route)
	}
	// Esc closes the layer without moving.
	caller.keys("\x02\x1b[23~")
	time.Sleep(1500 * time.Millisecond)
	caller.keys("\x1b")
	time.Sleep(800 * time.Millisecond)
	if got := where(); got != pane {
		t.Fatalf("cancel moved the client to %s", got)
	}
	remove := exec.Command(binary, "keys", "remove", "--socket", w.socket, "--key", "F11")
	if out, err := remove.CombinedOutput(); err != nil || !strings.Contains(string(out), "지웠습니다") {
		t.Fatalf("keys remove: %v %s", err, out)
	}
}

func TestKeysNeverReplaceABindingFromTheUsersConfig(t *testing.T) {
	w := newJoinWorld(t)
	conf := filepath.Join(w.dir, "tmux.conf.local")
	// The developer setup (DESIGN 11.1): ccmux holds prefix + C-p in the user's config file.
	os.WriteFile(conf, []byte("bind-key -T prefix C-p run-shell 'ccmux popup'\n"), 0o600)
	t.Setenv("WMUX_TMUX_CONFIG_FILES", conf)
	w.tmux("bind-key", "-T", "prefix", "C-p", "run-shell", "ccmux popup")
	before := w.tmux("list-keys", "-T", "prefix")
	for _, args := range [][]string{{"keys", "install", "--socket", w.socket, "--key", "C-p"},
		{"keys", "install", "--socket", w.socket, "--key", "C-p", "--yes"}, {"keys", "remove", "--socket", w.socket, "--key", "C-p"}} {
		if out, err := w.cli(args...); err == nil {
			t.Fatalf("%v accepted: %s", args, out)
		}
	}
	if w.tmux("list-keys", "-T", "prefix") != before {
		t.Fatal("the user's binding changed")
	}
	if data, _ := os.ReadFile(conf); string(data) != "bind-key -T prefix C-p run-shell 'ccmux popup'\n" {
		t.Fatal("the user's config file changed")
	}
}

// DC-48 "copy and go": GoTo presses the installed wmux key for the client that shows a pane, the list opens with the
// session selected, and the user's Enter moves that client there through the usual guarded route.
func TestGoToOpensTheListWithTheSessionSelected(t *testing.T) {
	w := newJoinWorld(t)
	binary := filepath.Join(w.dir, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	paneA := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	paneB := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	for alias, pane := range map[string]string{"A": paneA, "B": paneB} {
		if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", alias); err != nil {
			t.Fatalf("invite %s: %v %s", alias, err, out)
		}
	}
	keys := exec.Command(binary, "keys", "install", "--socket", w.socket, "--key", "F11")
	keys.Env = append(os.Environ(), "WMUX_TMUX_CONFIG_FILES=")
	if out, err := keys.CombinedOutput(); err != nil {
		t.Fatalf("keys install: %v %s", err, out)
	}
	ctxFile := filepath.Join(w.dir, "ctx")
	w.tmux("bind-key", "-T", "prefix", "q", "run-shell", "echo '#{pane_id}' > "+ctxFile)
	caller := w.attachClient("base")
	where := func() string {
		os.Remove(ctxFile)
		caller.keys("\x02q")
		for i := 0; i < 60; i++ {
			if data, err := os.ReadFile(ctxFile); err == nil && len(data) > 0 {
				return strings.TrimSpace(string(data))
			}
			time.Sleep(50 * time.Millisecond)
		}
		return ""
	}
	start := where()
	sb, _ := w.session("B")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := tui.GoTo(ctx, w.socket, start, w.home, sb.SessionID); err != nil {
		t.Fatalf("goto: %v", err)
	}
	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(tui.SelectHintPath(w.home, caller.pid)); err == nil {
		t.Fatal("the list did not take the selection hint")
	}
	caller.keys("\r")
	time.Sleep(time.Second)
	if got := where(); got != paneB {
		t.Fatalf("client at %s (started %s), want B's pane %s", got, start, paneB)
	}
	// Without the key installed GoTo says so and presses nothing.
	w.tmux("unbind-key", "-T", "prefix", "F11")
	if err := tui.GoTo(ctx, w.socket, paneB, w.home, sb.SessionID); !errors.Is(err, tui.ErrNoPopupKey) {
		t.Fatalf("goto without the key: %v", err)
	}
}

// DC-50 1-step direct jump: JumpTo moves the calling client directly to the target session's pane through the
// installed wmux key binding without opening a popup or needing a second Enter, and pressing 't' in the popup
// returns straight to the session's tower screen.
func TestDirectJumpMovesWithoutPopupAndTowerShortcutReturns(t *testing.T) {
	w := newJoinWorld(t)
	binary := filepath.Join(w.dir, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	paneA := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	paneB := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	for alias, pane := range map[string]string{"A": paneA, "B": paneB} {
		if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", alias); err != nil {
			t.Fatalf("invite %s: %v %s", alias, err, out)
		}
	}
	keys := exec.Command(binary, "keys", "install", "--socket", w.socket)
	keys.Env = append(os.Environ(), "WMUX_TMUX_CONFIG_FILES=")
	if out, err := keys.CombinedOutput(); err != nil {
		t.Fatalf("keys install: %v %s", err, out)
	}
	caller := w.attachClient("base")
	waitPane := func(label string, want func(string) bool) string {
		t.Helper()
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(40 * time.Millisecond) {
			if got := strings.TrimSpace(w.tmux("display-message", "-p", "-c", caller.name, "#{pane_id}")); want(got) {
				return got
			}
		}
		got := strings.TrimSpace(w.tmux("display-message", "-p", "-c", caller.name, "#{pane_id}"))
		t.Fatalf("timed out waiting for %s (current pane %s)", label, got)
		return got
	}
	start := strings.TrimSpace(w.tmux("display-message", "-p", "-c", caller.name, "#{pane_id}"))
	sb, _ := w.session("B")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// 1-step JumpTo: ZERO extra Enter keys pressed, client lands straight on paneB.
	if err := tui.JumpTo(ctx, w.socket, start, w.home, "session:"+sb.SessionID); err != nil {
		t.Fatalf("jumpTo: %v", err)
	}
	waitPane("direct jump to B's pane", func(got string) bool { return got == paneB })
	if _, err := os.Stat(tui.JumpHintPath(w.home, caller.pid)); err == nil {
		t.Fatal("jump hint was not consumed")
	}
	// From B's pane, open popup (prefix+v) and press 't' to jump straight to B's tower screen.
	caller.keys("\x02v")
	time.Sleep(1500 * time.Millisecond)
	caller.keys("t")
	waitPane("tower screen via 't'", func(got string) bool {
		return strings.TrimSpace(w.tmux("display-message", "-p", "-t", got, "#{@wmux_tower}")) == w.tower
	})
}
