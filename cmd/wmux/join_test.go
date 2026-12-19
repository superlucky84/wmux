package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

// TestMain lets copies of this test binary play an agent CLI in a tmux pane, or the wmux CLI itself.
func TestMain(m *testing.M) {
	if os.Getenv("WMUX_AS_CLI") == "1" {
		if err := runWithIO(os.Args[1:], os.Stdin, os.Stdout); err != nil {
			if !isReportedError(err) {
				fmt.Fprintln(os.Stdout, "wmux:", err)
			}
			os.Exit(1)
		}
		os.Exit(0)
	}
	switch os.Getenv("WMUX_FAKE_AGENT") {
	case "":
		os.Exit(m.Run())
	case "join":
		// Like `!wmux join` typed in the CLI: a child of the agent process inherits TMUX, TMUX_PANE and the thread ID.
		child := exec.Command(os.Args[0], "join", "--tower", os.Getenv("WMUX_TOWER"), "--alias", os.Getenv("WMUX_ALIAS"))
		child.Env = append(os.Environ(), "WMUX_AS_CLI=1", "WMUX_FAKE_AGENT=")
		if os.Getenv("WMUX_STRIP_TMUX") == "1" {
			// A CLI whose commands get no TMUX or TMUX_PANE.
			child.Env = append(child.Env, "TMUX=", "TMUX_PANE=")
		}
		out, _ := child.CombinedOutput()
		os.WriteFile(os.Getenv("WMUX_RESULT"), out, 0o600)
	case "serve":
		// An agent that runs wmux commands as its own children, as an agent's shell tool does: the test writes
		// cmd-N (one argument per line) into WMUX_AGENT_DIR and reads out-N.
		dir := os.Getenv("WMUX_AGENT_DIR")
		for i := 1; ; i++ {
			path := filepath.Join(dir, fmt.Sprintf("cmd-%d", i))
			var data []byte
			for deadline := time.Now().Add(2 * time.Minute); ; {
				var err error
				if data, err = os.ReadFile(path); err == nil {
					break
				}
				if time.Now().After(deadline) {
					os.Exit(0)
				}
				time.Sleep(20 * time.Millisecond)
			}
			child := exec.Command(os.Args[0], strings.Split(strings.TrimSpace(string(data)), "\n")...)
			child.Env = append(os.Environ(), "WMUX_AS_CLI=1", "WMUX_FAKE_AGENT=")
			if stdinData, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("stdin-%d", i))); err == nil {
				child.Stdin = bytes.NewReader(stdinData)
			}
			out, runErr := child.CombinedOutput()
			exitCode := "0"
			if runErr != nil {
				var ee *exec.ExitError
				if errors.As(runErr, &ee) {
					exitCode = fmt.Sprint(ee.ExitCode())
				} else {
					exitCode = "1"
				}
			}
			os.WriteFile(filepath.Join(dir, fmt.Sprintf("exit-%d", i)), []byte(exitCode), 0o600)
			os.WriteFile(filepath.Join(dir, fmt.Sprintf("out-%d", i))+".tmp", out, 0o600)
			os.Rename(filepath.Join(dir, fmt.Sprintf("out-%d", i))+".tmp", filepath.Join(dir, fmt.Sprintf("out-%d", i)))
		}
	case "claude":
		listener, err := net.Listen("unix", os.Getenv("WMUX_CLAUDE_SOCK"))
		if err != nil {
			os.Exit(3)
		}
		defer listener.Close()
		cwd, _ := os.Getwd()
		entry, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionId": os.Getenv("WMUX_CLAUDE_SESSION"), "cwd": cwd,
			"peerProtocol": 1, "messagingSocketPath": os.Getenv("WMUX_CLAUDE_SOCK"), "status": "idle"})
		dir := filepath.Join(os.Getenv("WMUX_CLAUDE_ROOT"), "sessions")
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", os.Getpid())), entry, 0o600)
	}
	time.Sleep(2 * time.Minute)
	os.Exit(0)
}

type joinWorld struct {
	t      *testing.T
	dir    string
	home   string
	socket string
	tower  string
	d      *daemon.Daemon
	stop   func()
	setup  func(*daemon.Daemon)
}

func (w *joinWorld) tmux(args ...string) string {
	w.t.Helper()
	out, err := exec.Command("tmux", append([]string{"-S", w.socket}, args...)...).CombinedOutput()
	if err != nil {
		w.t.Fatalf("tmux %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// agent starts a copy of the test binary named like an agent CLI in a new pane and returns the pane ID.
func (w *joinWorld) agent(name string, env ...string) string {
	w.t.Helper()
	self, _ := os.Executable()
	data, _ := os.ReadFile(self)
	path := filepath.Join(w.dir, "bin-"+fmt.Sprint(time.Now().UnixNano()), name)
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, data, 0o755); err != nil {
		w.t.Fatal(err)
	}
	command := strings.Join(append(env, "WMUX_HOME="+w.home, "exec", path), " ")
	return w.tmux("new-window", "-d", "-c", w.dir, "-P", "-F", "#{pane_id}", "/bin/sh", "-c", command)
}

func (w *joinWorld) cli(args ...string) (string, error) {
	var out bytes.Buffer
	err := run(args, &out)
	return out.String(), err
}

func newJoinWorld(t *testing.T) *joinWorld { return newJoinWorldWith(t, nil) }

// start runs a daemon on the world's state folder (again after restart).
func (w *joinWorld) start() {
	w.d = &daemon.Daemon{Home: w.home, Adapters: map[string]controller.Adapter{}, Interval: 20 * time.Millisecond, Version: version,
		ClaudeRoot: filepath.Join(w.dir, "claude")}
	if w.setup != nil {
		w.setup(w.d)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.d.Run(ctx) }()
	w.stop = func() { cancel(); <-done }
	<-w.d.Ready()
}

func newJoinWorldWith(t *testing.T, setup func(*daemon.Daemon)) *joinWorld {
	dir, err := os.MkdirTemp("/tmp", "wmux-j-")
	if err != nil {
		t.Fatal(err)
	}
	dir, _ = filepath.EvalSymlinks(dir)
	w := &joinWorld{t: t, dir: dir, home: filepath.Join(dir, "home"), socket: filepath.Join(dir, "tmux.sock"), setup: setup}
	t.Cleanup(func() {
		exec.Command("tmux", "-S", w.socket, "kill-server").Run()
		os.RemoveAll(dir)
	})
	t.Setenv(store.HomeEnv, w.home)
	t.Setenv("TMUX", "")
	w.tmux("-f", "/dev/null", "new-session", "-d", "-s", "base", "-c", dir, "/bin/sleep", "120")
	w.start()
	t.Cleanup(func() { w.stop() })
	out, err := w.cli("tower", "create", "auth", "--tmux-socket", w.socket)
	if err != nil {
		t.Fatal(err)
	}
	w.tower = strings.Fields(out)[0]
	return w
}

func waitFile(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			return string(data)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no result in %s", path)
	return ""
}

func (w *joinWorld) session(alias string) (controller.SessionSummary, controller.Binding) {
	w.t.Helper()
	towers, err := w.d.Service().Towers(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	for _, s := range towers[0].Sessions {
		if s.Alias == alias {
			b, err := w.d.Service().RecordedBinding(context.Background(), controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch})
			if err != nil {
				w.t.Fatal(err)
			}
			return s, b
		}
	}
	w.t.Fatalf("no session %s", alias)
	return controller.SessionSummary{}, controller.Binding{}
}

const threadID = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"

func TestJoinFromInsideTheAgentBindsItsConversation(t *testing.T) {
	w := newJoinWorld(t)
	result := filepath.Join(w.dir, "join.txt")
	pane := w.agent("codex", "WMUX_FAKE_AGENT=join", "CODEX_THREAD_ID="+threadID, "WMUX_TOWER="+w.tower, "WMUX_ALIAS=A",
		"WMUX_RESULT="+result)
	if out := waitFile(t, result); !strings.Contains(out, "참여했습니다") {
		t.Fatalf("join output %q", out)
	}
	session, binding := w.session("A")
	panePID := 0
	fmt.Sscan(w.tmux("display-message", "-p", "-t", pane, "#{pane_pid}"), &panePID)
	if session.Provider != "codex" || binding.NativeConversationID != threadID || binding.PaneID != pane || binding.AgentPID != panePID ||
		binding.AgentStarted == "" || !strings.HasPrefix(binding.TmuxServer, w.socket+"|") {
		t.Fatalf("session %+v binding %+v", session, binding)
	}
	// The same request from a process outside the agent is refused, whatever it claims.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, _, err := transport.Dial(ctx, w.home, 0, "outsider")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	err = client.Call(ctx, "session.join", map[string]any{"controller_id": w.tower, "alias": "X", "tmux_socket": w.socket,
		"pane_id": pane, "native_env": map[string]string{"CODEX_THREAD_ID": threadID}}, nil)
	var protoErr *transport.Error
	if !errors.As(err, &protoErr) || protoErr.Code != "not_in_agent" {
		t.Fatalf("join from outside the agent: %v", err)
	}
}

func TestInviteReadsClaudeRegistryAndLeavesOtherIDsUnknown(t *testing.T) {
	w := newJoinWorld(t)
	sock := filepath.Join(w.dir, "c.sock")
	claudePane := w.agent("claude", "WMUX_FAKE_AGENT=claude", "WMUX_CLAUDE_SOCK="+sock, "WMUX_CLAUDE_SESSION=claude-session-1",
		"WMUX_CLAUDE_ROOT="+filepath.Join(w.dir, "claude"))
	codexPane := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if entries, _ := os.ReadDir(filepath.Join(w.dir, "claude", "sessions")); len(entries) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	client, err := connect(w.home)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var discovered []daemon.Candidate
	err = callDaemon(client, "sessions.discover", map[string]string{"tmux_socket": w.socket}, &discovered)
	status := make(map[string]string, len(discovered))
	for _, agent := range discovered {
		status[agent.ID] = agent.Status
	}
	if codexStatus, found := status[codexPane]; err != nil || status[claudePane] != "idle" || !found || codexStatus != "" {
		t.Fatalf("discovered agent status: %+v (%v)", status, err)
	}
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", claudePane, "--alias", "B"); err != nil {
		t.Fatalf("invite claude: %v %s", err, out)
	}
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", codexPane, "--alias", "C"); err != nil {
		t.Fatalf("invite codex: %v %s", err, out)
	}
	if _, b := w.session("B"); b.NativeConversationID != "claude-session-1" {
		t.Fatalf("claude binding %+v", b)
	}
	if _, b := w.session("C"); b.NativeConversationID != "" {
		t.Fatalf("codex thread guessed without evidence: %+v", b)
	}
	out, err := w.cli("session", "candidates", "--tower", w.tower)
	if err != nil || strings.Count(out, "(참여 중)") != 2 || !strings.Contains(out, "claude") {
		t.Fatalf("candidates: %v %q", err, out)
	}
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", codexPane, "--alias", "C2"); err == nil {
		t.Fatalf("second invite of a bound pane: %q", out)
	}
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", "%0", "--alias", "D"); err == nil {
		t.Fatalf("pane without an agent invited: %q", out)
	}
}

func TestReusedPaneIsNotTheSameSession(t *testing.T) {
	w := newJoinWorld(t)
	pane := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	time.Sleep(200 * time.Millisecond)
	if _, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", "A"); err != nil {
		t.Fatal(err)
	}
	session, recorded := w.session("A")
	w.tmux("respawn-pane", "-k", "-t", pane, "/bin/sleep", "120")
	time.Sleep(200 * time.Millisecond)
	if _, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", "B"); err == nil {
		t.Fatal("a respawned pane without an agent was invited")
	}
	observed := recorded
	fmt.Sscan(w.tmux("display-message", "-p", "-t", pane, "#{pane_pid}"), &observed.PanePID)
	err := w.d.Service().Verify(context.Background(), w.tower, controller.SessionRef{SessionID: session.SessionID, Epoch: session.Epoch}, &observed)
	if !errors.Is(err, controller.ErrBindingChanged) {
		t.Fatalf("old binding after respawn: %v", err)
	}
}

func TestJoinWithoutTmuxVariablesFindsThePaneByAncestry(t *testing.T) {
	w := newJoinWorld(t)
	w.agent("codex", "WMUX_FAKE_AGENT=idle")
	result := filepath.Join(w.dir, "join.txt")
	pane := w.agent("codex", "WMUX_FAKE_AGENT=join", "WMUX_STRIP_TMUX=1", "CODEX_THREAD_ID="+threadID, "WMUX_TOWER="+w.tower,
		"WMUX_ALIAS=S", "WMUX_RESULT="+result)
	if out := waitFile(t, result); !strings.Contains(out, "참여했습니다") {
		t.Fatalf("join output %q", out)
	}
	if _, b := w.session("S"); b.PaneID != pane || b.NativeConversationID != threadID {
		t.Fatalf("bound %+v, want pane %s", b, pane)
	}
}
