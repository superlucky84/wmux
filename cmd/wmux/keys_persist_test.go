package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
)

func TestKeysPersistDaemonAutoRestoreAndRemoveOptOut(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wmux-kp-")
	if err != nil {
		t.Fatal(err)
	}
	dir, _ = filepath.EvalSymlinks(dir)
	t.Cleanup(func() { os.RemoveAll(dir) })

	// Include spaces in WMUX_HOME to verify quoted source-file guidance and persistence.
	home := filepath.Join(dir, "Application Support", "wmux")
	if err := os.MkdirAll(filepath.Dir(home), 0o755); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "tmux.sock")
	tmuxConf := filepath.Join(dir, ".tmux.conf")
	os.WriteFile(tmuxConf, []byte("set -g status on\n"), 0o600)

	t.Setenv(store.HomeEnv, home)
	t.Setenv("WMUX_TMUX_CONFIG_FILES", tmuxConf)
	t.Setenv("TMUX", "")

	startTmux := func() {
		t.Helper()
		if out, err := exec.Command("tmux", "-S", sock, "-f", "/dev/null", "new-session", "-d", "-s", "base", "/bin/sleep", "120").CombinedOutput(); err != nil {
			t.Fatalf("tmux start: %v %s", err, out)
		}
	}
	stopTmux := func() {
		exec.Command("tmux", "-S", sock, "kill-server").Run()
	}
	startTmux()
	t.Cleanup(stopTmux)

	var out strings.Builder
	// 0. Invalid/empty keys and invalid --persist combinations are rejected cleanly.
	for _, badArgs := range [][]string{
		{"keys", "install", "--socket", sock, "--key", ""},
		{"keys", "install", "--socket", sock, "--key", "v; run-shell id"},
		{"keys", "status", "--socket", sock, "--persist"},
		{"keys", "remove", "--socket", sock, "--persist"},
		{"keys", "unknown"},
	} {
		out.Reset()
		if err := run(badArgs, &out); err == nil {
			t.Fatalf("expected error for %v, got nil (%s)", badArgs, out.String())
		}
	}

	// 1. Manual install (without --persist) prints properly quoted source-file -q hint.
	out.Reset()
	if err := run([]string{"keys", "install", "--socket", sock, "--key", "F11"}, &out); err != nil {
		t.Fatalf("keys install: %v %s", err, out.String())
	}
	wantHint := tmux.SourceLine(tmux.PopupConfPath(home))
	if !strings.Contains(out.String(), wantHint) {
		t.Fatalf("keys install hint missing %q:\n%s", wantHint, out.String())
	}

	// 1b. --persist must still refuse if user's tmux config already binds the same key even when live binding is ours.
	conflictConf := filepath.Join(dir, "conflict.tmux.conf")
	os.WriteFile(conflictConf, []byte("bind-key -T prefix F11 run-shell 'user-tool'\n"), 0o600)
	t.Setenv("WMUX_TMUX_CONFIG_FILES", conflictConf)
	out.Reset()
	if err := run([]string{"keys", "install", "--socket", sock, "--key", "F11", "--persist"}, &out); err == nil {
		t.Fatalf("expected --persist to refuse config-file binding conflict, got nil (%s)", out.String())
	}
	t.Setenv("WMUX_TMUX_CONFIG_FILES", tmuxConf)

	// 2. --persist writes managed line to tmuxConf without touching user lines.
	out.Reset()
	if err := run([]string{"keys", "install", "--socket", sock, "--key", "F11", "--persist"}, &out); err != nil {
		t.Fatalf("keys install --persist: %v %s", err, out.String())
	}
	rawConf, _ := os.ReadFile(tmuxConf)
	if !strings.Contains(string(rawConf), "set -g status on") || !strings.Contains(string(rawConf), wantHint+" # "+tmux.KeyMarker) {
		t.Fatalf("tmuxConf after --persist:\n%s", string(rawConf))
	}

	// 3. Simulate reboot: kill tmux server and start a fresh empty tmux server on the same socket.
	stopTmux()
	startTmux()
	if line, _ := (keyTool{socket: sock, key: "F11"}).binding(); line != "" {
		t.Fatalf("expected empty key after fresh tmux start, got %q", line)
	}

	// Start daemon with AutoBindBin & AutoBindSockets -> restores prefix+F11 automatically!
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	d := &daemon.Daemon{
		Home:            home,
		Interval:        20 * time.Millisecond,
		AutoBindBin:     self,
		AutoBindSockets: []string{sock},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	<-d.Ready()

	deadline := time.Now().Add(5 * time.Second)
	restored := false
	for time.Now().Before(deadline) {
		if line, err := (keyTool{socket: sock, key: "F11"}).binding(); err == nil && tmux.IsPopupBinding(line) {
			restored = true
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !restored {
		t.Fatalf("daemon did not auto-restore prefix+F11 after tmux restart")
	}

	// 4. keys remove unbinds live key, strips managed line from tmuxConf, and disables auto-bind.
	out.Reset()
	if err := run([]string{"keys", "remove", "--socket", sock}, &out); err != nil {
		t.Fatalf("keys remove: %v %s", err, out.String())
	}
	rawAfter, _ := os.ReadFile(tmuxConf)
	if strings.Contains(string(rawAfter), tmux.KeyMarker) || !strings.Contains(string(rawAfter), "set -g status on") {
		t.Fatalf("tmuxConf after remove:\n%s", string(rawAfter))
	}
	ks, found, err := store.LoadKeySettings(home)
	if err != nil || !found || ks.AutoBindEnabled() {
		t.Fatalf("expected auto_bind=false after remove, got (%+v, %v, %v)", ks, found, err)
	}
	// Verify keys status reflects auto_bind disabled.
	out.Reset()
	if err := run([]string{"keys", "status", "--socket", sock}, &out); err != nil {
		t.Fatalf("keys status: %v", err)
	}
	if !strings.Contains(out.String(), "자동 복구: 끔") {
		t.Fatalf("keys status missing auto_bind off line:\n%s", out.String())
	}

	// 5. keys remove works cleanly even when no tmux server is running (e.g. uninstall after reboot).
	out.Reset()
	if err := run([]string{"keys", "install", "--socket", sock, "--key", "F11", "--persist"}, &out); err != nil {
		t.Fatalf("re-install --persist: %v", err)
	}
	stopTmux()
	out.Reset()
	if err := run([]string{"keys", "remove", "--socket", sock}, &out); err != nil {
		t.Fatalf("keys remove with stopped tmux server failed: %v %s", err, out.String())
	}
	rawStopped, _ := os.ReadFile(tmuxConf)
	if strings.Contains(string(rawStopped), tmux.KeyMarker) {
		t.Fatalf("managed line not removed when tmux stopped:\n%s", string(rawStopped))
	}
	if ks, _, err := store.LoadKeySettings(home); err != nil || ks.AutoBindEnabled() {
		t.Fatalf("expected auto_bind=false after offline remove, got (%+v, %v)", ks, err)
	}
}
