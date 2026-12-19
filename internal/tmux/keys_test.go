package tmux

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestValidatePopupKeyRejectsEmptyFlagsAndInjection(t *testing.T) {
	for _, valid := range []string{"v", "F12", "C-p", "M-v", "Space", "BTab"} {
		if err := ValidatePopupKey(valid); err != nil {
			t.Errorf("ValidatePopupKey(%q) unexpected error: %v", valid, err)
		}
	}
	for _, bad := range []string{"", " ", "-n", "v; run-shell id", "v\nrun-shell id", "v{a}", "v#x", "v'x", `v"x`, "v$HOME", "v\\x"} {
		if err := ValidatePopupKey(bad); err == nil {
			t.Errorf("ValidatePopupKey(%q) expected error, got nil", bad)
		}
	}
}

func TestSourceLineHandlesSpacesAndQuotes(t *testing.T) {
	p := "/Users/demo/Library/Application Support/wmux/tmux-keys.conf"
	got := SourceLine(p)
	want := "source-file -q '/Users/demo/Library/Application Support/wmux/tmux-keys.conf'"
	if got != want {
		t.Fatalf("SourceLine = %q, want %q", got, want)
	}
	pQuote := "/Users/o'neil/Application Support/wmux/tmux-keys.conf"
	gotQ := SourceLine(pQuote)
	if !strings.HasPrefix(gotQ, `source-file -q "`) || !strings.Contains(gotQ, "o'neil") {
		t.Fatalf("SourceLine with apostrophe = %q", gotQ)
	}
}

func TestPersistAndRemoveConfigLine(t *testing.T) {
	dir := t.TempDir()
	confFile := filepath.Join(dir, ".tmux.conf")
	t.Setenv("WMUX_TMUX_CONFIG_FILES", confFile)
	if err := os.WriteFile(confFile, []byte("set -g mouse on\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	keysConf := filepath.Join(dir, "Application Support", "wmux", "tmux-keys.conf")
	target, changed, err := PersistConfigLine(keysConf)
	if err != nil || !changed || target != confFile {
		t.Fatalf("first persist = (%q, %v, %v)", target, changed, err)
	}
	// Idempotent second call reports changed=false.
	_, changed2, err := PersistConfigLine(keysConf)
	if err != nil || changed2 {
		t.Fatalf("second persist = (changed=%v, err=%v), want false/nil", changed2, err)
	}
	raw, _ := os.ReadFile(confFile)
	if !strings.Contains(string(raw), "set -g mouse on\n") || !strings.Contains(string(raw), SourceLine(keysConf)+" # "+KeyMarker) {
		t.Fatalf("unexpected persisted config:\n%s", string(raw))
	}

	// Updating path replaces the existing managed line without duplicating.
	keysConf2 := filepath.Join(dir, "Other Dir", "tmux-keys.conf")
	if _, changed, err := PersistConfigLine(keysConf2); err != nil || !changed {
		t.Fatalf("update persist = (%v, %v)", changed, err)
	}
	raw2, _ := os.ReadFile(confFile)
	if strings.Count(string(raw2), "# "+KeyMarker) != 1 || !strings.Contains(string(raw2), keysConf2) {
		t.Fatalf("expected single updated managed line:\n%s", string(raw2))
	}

	// Verify existing 0644 permissions are preserved on update.
	if fi, err := os.Stat(confFile); err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("existing file perm = %o (err=%v), want 0644", fi.Mode().Perm(), err)
	}

	// RemovePersistedConfigLines strips only wmux's managed line and keeps user lines.
	cleaned, errs := RemovePersistedConfigLines()
	if len(errs) != 0 || len(cleaned) != 1 || cleaned[0] != confFile {
		t.Fatalf("RemovePersistedConfigLines = (%v, %v), want ([%s], nil)", cleaned, errs, confFile)
	}
	raw3, _ := os.ReadFile(confFile)
	if string(raw3) != "set -g mouse on\n" {
		t.Fatalf("after remove = %q, want %q", string(raw3), "set -g mouse on\n")
	}

	// New file created by PersistConfigLine gets 0600 permissions.
	newConf := filepath.Join(dir, "fresh.tmux.conf")
	t.Setenv("WMUX_TMUX_CONFIG_FILES", newConf)
	if _, changed, err := PersistConfigLine(keysConf); err != nil || !changed {
		t.Fatalf("persist new file = (%v, %v)", changed, err)
	}
	if fi, err := os.Stat(newConf); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("new file perm = %o (err=%v), want 0600", fi.Mode().Perm(), err)
	}

	// Symlink config file must be refused.
	realConf := filepath.Join(dir, "dotfiles-tmux.conf")
	os.WriteFile(realConf, []byte("set -g mouse on\n"), 0o644)
	linkConf := filepath.Join(dir, "link.tmux.conf")
	if err := os.Symlink(realConf, linkConf); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WMUX_TMUX_CONFIG_FILES", linkConf)
	if _, _, err := PersistConfigLine(keysConf); err == nil || !strings.Contains(err.Error(), "심볼릭 링크") {
		t.Fatalf("expected symlink refusal, got %v", err)
	}

	// FIFO target must be refused without blocking in both PersistConfigLine and RemovePersistedConfigLines.
	fifoConf := filepath.Join(dir, "fifo.tmux.conf")
	if err := syscall.Mkfifo(fifoConf, 0o600); err == nil {
		t.Setenv("WMUX_TMUX_CONFIG_FILES", fifoConf)
		if _, _, err := PersistConfigLine(keysConf); err == nil || !strings.Contains(err.Error(), "일반 파일") {
			t.Fatalf("expected FIFO refusal in PersistConfigLine, got %v", err)
		}
		if cleaned, errs := RemovePersistedConfigLines(); len(cleaned) != 0 || len(errs) != 0 {
			t.Fatalf("expected FIFO skipped in RemovePersistedConfigLines, got (%v, %v)", cleaned, errs)
		}
	}

	// Newline in confPath must be rejected.
	t.Setenv("WMUX_TMUX_CONFIG_FILES", newConf)
	if _, _, err := PersistConfigLine("/tmp/bad\npath/tmux-keys.conf"); err == nil {
		t.Fatalf("expected newline path rejection")
	}
}

func TestEnsureAutoPopupKeyRespectsUserBindingsAndSpaces(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	dir, err := os.MkdirTemp("/tmp", "wmux-ak-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	if out, err := exec.Command("tmux", "-S", sock, "-f", "/dev/null", "new-session", "-d", "-s", "base", "/bin/sleep", "120").CombinedOutput(); err != nil {
		t.Fatalf("tmux start: %v %s", err, out)
	}
	t.Cleanup(func() { exec.Command("tmux", "-S", sock, "kill-server").Run() })

	// Place home inside a directory with spaces (like macOS "Application Support").
	home := filepath.Join(dir, "Application Support", "wmux")
	binPath := filepath.Join(dir, "wmux-fake")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	userConf := filepath.Join(dir, "user.tmux.conf")
	os.WriteFile(userConf, []byte("bind-key -T prefix C-p run-shell 'other'\n"), 0o600)
	t.Setenv("WMUX_TMUX_CONFIG_FILES", userConf)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Unbound default key "v" is automatically installed.
	installed, err := EnsureAutoPopupKey(ctx, KeyConfig{Socket: sock, Home: home, Key: "v", Binary: binPath})
	if err != nil || !installed {
		t.Fatalf("first auto-bind = (%v, %v), want (true, nil)", installed, err)
	}
	// Idempotent second call is a no-op.
	installed, err = EnsureAutoPopupKey(ctx, KeyConfig{Socket: sock, Home: home, Key: "v", Binary: binPath})
	if err != nil || installed {
		t.Fatalf("second auto-bind = (%v, %v), want (false, nil)", installed, err)
	}

	// 2. Verify tmux parses SourceLine(PopupConfPath(home)) with spaces in a real config file!
	testCfg := filepath.Join(dir, "load.conf")
	os.WriteFile(testCfg, []byte(SourceLine(PopupConfPath(home))+"\n"), 0o600)
	if out, err := exec.Command("tmux", "-S", sock, "source-file", testCfg).CombinedOutput(); err != nil {
		t.Fatalf("tmux source-file with spaces failed: %v %s", err, out)
	}

	// 3. Key bound in user's tmux config is NEVER overwritten.
	if installed, err := EnsureAutoPopupKey(ctx, KeyConfig{Socket: sock, Home: home, Key: "C-p", Binary: binPath}); err != nil || installed {
		t.Fatalf("user config key should be skipped: (%v, %v)", installed, err)
	}

	// 4. Key already bound in live tmux to a non-wmux command is NEVER overwritten.
	exec.Command("tmux", "-S", sock, "bind-key", "-T", "prefix", "q", "run-shell", "echo hi").Run()
	if installed, err := EnsureAutoPopupKey(ctx, KeyConfig{Socket: sock, Home: home, Key: "q", Binary: binPath}); err != nil || installed {
		t.Fatalf("non-wmux live key should be skipped: (%v, %v)", installed, err)
	}

	// 5. Stale refresh: while old binary exists, another binary does NOT hijack; once old binary is deleted, AllowStaleRefresh updates it.
	bin2 := filepath.Join(dir, "wmux-new")
	os.WriteFile(bin2, []byte("#!/bin/sh\n"), 0o755)
	if installed, err := EnsureAutoPopupKey(ctx, KeyConfig{Socket: sock, Home: home, Key: "v", Binary: bin2, AllowStaleRefresh: true}); err != nil || installed {
		t.Fatalf("should not hijack while old binary still exists: (%v, %v)", installed, err)
	}
	os.Remove(binPath)
	if installed, err := EnsureAutoPopupKey(ctx, KeyConfig{Socket: sock, Home: home, Key: "v", Binary: bin2, AllowStaleRefresh: true}); err != nil || !installed {
		t.Fatalf("should refresh when old binary was deleted: (%v, %v)", installed, err)
	}
	line, err := KeyBinding(ctx, sock, "v")
	if err != nil || !strings.Contains(line, bin2) {
		t.Fatalf("refreshed binding = %q (%v), want %s", line, err, bin2)
	}
}
