package daemon

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

func TestMain(m *testing.M) {
	if script := os.Getenv("WMUX_SIM_CODEX_SCRIPT"); script != "" {
		cmd := exec.Command("python3", script)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCodexAutoPairCommand(t *testing.T) {
	stdHome, err := store.ResolveHome("", os.UserConfigDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := codexAutoPairCommand(stdHome, "wmux", "ABCD1234"); got != "wmux join --code ABCD1234" {
		t.Fatalf("standard home command = %q", got)
	}
	if got := codexAutoPairCommand("/tmp/my home", "/opt/bin/wmux", "ABCD1234"); got != "WMUX_HOME='/tmp/my home' /opt/bin/wmux join --code ABCD1234" {
		t.Fatalf("custom home command = %q", got)
	}
}

// TestCodexAutoPairInvitePairsEmptyPaneAndFallsBackWhenUnsafe exercises the real tmux send-keys + capture-pane
// auto-pairing path against a simulated Codex TUI script (no model calls):
//   - an empty idle Codex TUI enters `!` shell mode, runs `wmux join --code`, writes its rollout, and returns no PairingCode;
//   - a Codex TUI with a user draft receives zero keys and falls back to returning a PairingCode.
func TestCodexAutoPairInvitePairsEmptyPaneAndFallsBackWhenUnsafe(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	dir, err := os.MkdirTemp("/tmp", "wmux-ap-")
	if err != nil {
		t.Fatal(err)
	}
	dir, _ = filepath.EvalSymlinks(dir)
	defer os.RemoveAll(dir)

	home := filepath.Join(dir, "home")
	codexHome := filepath.Join(dir, "codex-home")
	socket := filepath.Join(dir, "tmux.sock")
	project := filepath.Join(dir, "proj")
	os.MkdirAll(project, 0o700)
	os.MkdirAll(codexHome, 0o700)

	tmuxRun := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-S", socket}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	defer exec.Command("tmux", "-S", socket, "kill-server").Run()
	tmuxRun("-f", "/dev/null", "new-session", "-d", "-s", "base", "-x", "120", "-y", "35", "-c", project, "/bin/sleep", "120")

	// Fake `wmux` CLI invoked by the simulated Codex `!` shell command: dials the daemon socket and submits session.join --code.
	fakeWmux := filepath.Join(dir, "wmux-cli.py")
	fakeWmuxSrc := `#!/usr/bin/env python3
import json, os, socket, sys
args = sys.argv[1:]
code = args[args.index("--code") + 1]
home = os.environ["WMUX_HOME"]
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.connect(os.path.join(home, "wmuxd.sock"))
f = s.makefile("rw", encoding="utf-8", newline="\n")
f.write(json.dumps({"v": 1, "type": "request", "id": "1", "method": "hello", "params": {"last_seq": 0, "client": "fake-join"}}) + "\n")
f.flush()
f.readline()
f.write(json.dumps({"v": 1, "type": "request", "id": "2", "method": "session.join", "params": {
    "code": code,
    "native_env": {"CODEX_THREAD_ID": os.environ["CODEX_THREAD_ID"]},
}}) + "\n")
f.flush()
resp = f.readline()
s.close()
print("확인 중입니다:", resp.strip())
`
	if err := os.WriteFile(fakeWmux, []byte(fakeWmuxSrc), 0o755); err != nil {
		t.Fatal(err)
	}

	// Simulated Codex TUI: copy the test binary as "codex" so tmux.Detect identifies it, and run the PTY TUI script under it.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	selfBytes, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	fakeCodex := filepath.Join(dir, "codex")
	if err := os.WriteFile(fakeCodex, selfBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	simScript := filepath.Join(dir, "sim_codex.py")
	fakeCodexSrc := `import datetime, json, os, subprocess, sys, termios, tty

thread_id = os.environ["SIM_THREAD_ID"]
codex_home = os.environ["SIM_CODEX_HOME"]
draft = os.environ.get("SIM_DRAFT", "")
cwd = os.getcwd()
div = "─" * 80

def draw(shell_mode=False, buf=""):
    sys.stdout.write("\x1b[2J\x1b[H")
    sys.stdout.write("  >_ OpenAI Codex (v0.178.0)\n")
    sys.stdout.write("     " + cwd + "\n\n")
    sys.stdout.write(div + "\n")
    if shell_mode:
        line = "!" if buf == "" else "! " + buf
        sys.stdout.write(line + "\n")
    elif buf != "":
        sys.stdout.write("\x1b[1m\x1b[39m›\x1b[0m " + buf + "\n")
    else:
        sys.stdout.write("\x1b[1m\x1b[39m›\x1b[0m \x1b[2mAsk Codex to do anything\x1b[0m\n")
    sys.stdout.write(div + "\n")
    sys.stdout.write("  GPT-6.3-Astra medium · " + cwd + " · Standard · Context 0% used\n")
    if shell_mode:
        sys.stdout.write("                                                                     Shell mode\n")
    else:
        sys.stdout.write("  ← for agents · ? for shortcuts\n")
    sys.stdout.flush()

fd = sys.stdin.fileno()
old = termios.tcgetattr(fd)
tty.setraw(fd)
try:
    shell_mode = False
    buf = draft
    draw(shell_mode, buf)
    while True:
        ch = sys.stdin.read(1)
        if not ch:
            break
        if ch in ("\x03", "\x04"):
            break
        if not shell_mode and buf == "" and ch == "!":
            shell_mode = True
            draw(shell_mode, buf)
            continue
        if shell_mode and ch in ("\r", "\n"):
            cmd = buf.strip()
            env = os.environ.copy()
            env["CODEX_THREAD_ID"] = thread_id
            res = subprocess.run(["/bin/sh", "-c", cmd], env=env, capture_output=True, text=True)
            roll_dir = os.path.join(codex_home, "sessions", "2026", "12", "18")
            os.makedirs(roll_dir, exist_ok=True)
            roll_path = os.path.join(roll_dir, f"rollout-2026-12-18T10-00-00-{thread_id}.jsonl")
            now = datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")
            with open(roll_path, "w") as rf:
                rf.write(json.dumps({"timestamp": now, "type": "session_meta", "payload": {"id": thread_id, "cwd": cwd}}) + "\n")
                rf.write(json.dumps({"timestamp": now, "type": "event_msg", "payload": {"type": "task_started", "turn_id": "t1"}}) + "\n")
                rf.write(json.dumps({"timestamp": now, "type": "response_item", "payload": {
                    "type": "message", "role": "user", "content": [{"text": f"<user_shell_command>\n<command>\n{cmd}\n</command>\n<result>\n{res.stdout}\n</result>\n</user_shell_command>"}]
                }}) + "\n")
                rf.write(json.dumps({"timestamp": now, "type": "event_msg", "payload": {"type": "task_complete", "turn_id": "t1"}}) + "\n")
            shell_mode = False
            buf = ""
            draw(shell_mode, buf)
            continue
        if ch not in ("\r", "\n"):
            buf += ch
            draw(shell_mode, buf)
finally:
    termios.tcsetattr(fd, termios.TCSADRAIN, old)
`
	if err := os.WriteFile(simScript, []byte(fakeCodexSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeLoginBin := filepath.Join(dir, "codex-login.sh")
	if err := os.WriteFile(fakeLoginBin, []byte("#!/bin/sh\nif [ \"$1\" = \"login\" ]; then echo \"Logged in\"; exit 0; fi\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	adapter := &codex.Adapter{Binary: fakeLoginBin, Home: codexHome, Dir: project}
	d := &Daemon{
		Home:          home,
		Version:       "test",
		Interval:      50 * time.Millisecond,
		SkipTmuxCheck: true,
		AutoPairBin:   fakeWmux,
		Adapters:      map[string]controller.Adapter{"codex": adapter},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	defer func() { cancel(); <-done }()
	<-d.Ready()

	client, _, err := transport.Dial(ctx, home, 0, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	var created controller.Controller
	if err := client.Call(ctx, "tower.create", controller.Controller{Name: "t", TmuxServer: socket}, &created); err != nil {
		t.Fatal(err)
	}

	const emptyThread = "019ab000-0000-7000-8000-00000000a001"
	const draftThread = "019ab000-0000-7000-8000-00000000a002"

	emptyPane := tmuxRun("new-window", "-d", "-P", "-F", "#{pane_id}", "-c", project,
		"env", "WMUX_SIM_CODEX_SCRIPT="+simScript, "SIM_THREAD_ID="+emptyThread, "SIM_CODEX_HOME="+codexHome, fakeCodex)
	draftPane := tmuxRun("new-window", "-d", "-P", "-F", "#{pane_id}", "-c", project,
		"env", "WMUX_SIM_CODEX_SCRIPT="+simScript, "SIM_THREAD_ID="+draftThread, "SIM_CODEX_HOME="+codexHome, "SIM_DRAFT=unfinished user prompt", fakeCodex)

	waitPane := func(paneID, substr string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if strings.Contains(tmuxRun("capture-pane", "-p", "-t", paneID), substr) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("pane %s never showed %q:\n%s", paneID, substr, tmuxRun("capture-pane", "-p", "-t", paneID))
	}
	waitPane(emptyPane, "Ask Codex to do anything")
	waitPane(draftPane, "unfinished user prompt")

	// 1) Empty Codex pane should auto-pair cleanly with no manual PairingCode returned.
	var emptyRes AttachResult
	if err := client.Call(ctx, "session.invite", map[string]any{
		"controller_id": created.ID,
		"pane_id":       emptyPane,
		"alias":         "fresh",
	}, &emptyRes); err != nil {
		t.Fatalf("invite empty pane: %v", err)
	}
	if emptyRes.PairingCode != "" {
		t.Fatalf("expected auto-pair to clear PairingCode, got %q", emptyRes.PairingCode)
	}
	rec, err := d.Service().RecordedBinding(ctx, emptyRes.SessionRef)
	if err != nil || rec.NativeConversationID != emptyThread {
		t.Fatalf("empty pane binding = %+v (err=%v), want thread %s", rec, err, emptyThread)
	}
	if obs, ok, err := d.Service().LatestObservation(ctx, emptyRes.SessionRef); err != nil || !ok || obs.Activity != controller.ActivityIdle {
		t.Fatalf("empty pane observation = %+v ok=%v err=%v, want idle", obs, ok, err)
	}

	// 2) Codex pane with an unsent draft must NOT receive any keys and must fall back to manual PairingCode.
	var draftRes AttachResult
	if err := client.Call(ctx, "session.invite", map[string]any{
		"controller_id": created.ID,
		"pane_id":       draftPane,
		"alias":         "drafting",
	}, &draftRes); err != nil {
		t.Fatalf("invite draft pane: %v", err)
	}
	if draftRes.PairingCode == "" {
		t.Fatalf("expected PairingCode fallback for pane with draft")
	}
	if rec, err := d.Service().RecordedBinding(ctx, draftRes.SessionRef); err != nil || rec.NativeConversationID != "" {
		t.Fatalf("draft pane should remain unbound, got %+v (err=%v)", rec, err)
	}
	draftScreen := tmuxRun("capture-pane", "-p", "-t", draftPane)
	if !strings.Contains(draftScreen, "unfinished user prompt") || strings.Contains(draftScreen, draftRes.PairingCode) || strings.Contains(draftScreen, "Shell mode") {
		t.Fatalf("draft pane was unexpectedly modified:\n%s", draftScreen)
	}
	_ = fmt.Sprintf("verified empty=%s draft=%s", emptyRes.SessionID, draftRes.SessionID)
}
