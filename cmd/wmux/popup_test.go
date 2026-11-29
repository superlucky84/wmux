package main

import (
	"context"
	"errors"
	"github.com/superlucky84/wmux/internal/tui"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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
