package desknotify

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeExe(t *testing.T, path, script string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestNotifierIsFoundInLibexecOrNextToTheBinary(t *testing.T) {
	inner := filepath.Join("wmux-notifier.app", "Contents", "MacOS", "wmux-notifier")
	brew := t.TempDir() // Homebrew: Cellar/wmux/V/bin/wmux and Cellar/wmux/V/libexec/wmux-notifier.app
	writeExe(t, filepath.Join(brew, "libexec", inner), "exit 0\n")
	if got := notifierNear(filepath.Join(brew, "bin", "wmux")); got != filepath.Join(brew, "libexec", inner) {
		t.Fatalf("brew layout: %q", got)
	}
	dev := t.TempDir() // make build && make notifier: bin/wmux and bin/wmux-notifier.app
	writeExe(t, filepath.Join(dev, "bin", inner), "exit 0\n")
	if got := notifierNear(filepath.Join(dev, "bin", "wmux")); got != filepath.Join(dev, "bin", inner) {
		t.Fatalf("development layout: %q", got)
	}
	if got := notifierNear(filepath.Join(t.TempDir(), "bin", "wmux")); got != "" {
		t.Fatalf("nothing installed, got %q", got)
	}
	plain := t.TempDir() // not executable: not used
	os.MkdirAll(filepath.Join(plain, "libexec", filepath.Dir(inner)), 0o755)
	os.WriteFile(filepath.Join(plain, "libexec", inner), []byte("x"), 0o644)
	if got := notifierNear(filepath.Join(plain, "bin", "wmux")); got != "" {
		t.Fatalf("non-executable notifier used: %q", got)
	}
}

func TestSendRunsTheNotifierWithTheNoticeAsArguments(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "args")
	exe := filepath.Join(dir, "wmux-notifier")
	writeExe(t, exe, `for a in "$@"; do printf '%s\n' "$a"; done > "`+record+`"`+"\n")
	t.Setenv(EnvNotifier, exe)
	if b, p := Describe(); b != BackendApp || p != exe {
		t.Fatalf("describe %q %q", b, p)
	}
	body := "K 응답 종료 · \"따옴표\"\n둘째 줄 $(not run)"
	backend, err := Send(context.Background(), "wmux", body, "ctl_1")
	if err != nil || backend != BackendApp {
		t.Fatalf("send %q %v", backend, err)
	}
	var got string
	for i := 0; i < 500; i++ { // Send does not wait for the notifier
		data, _ := os.ReadFile(record)
		if got = string(data); strings.HasSuffix(got, "ctl_1\n") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	want := "--title\nwmux\n--body\n" + body + "\n--thread\nctl_1\n"
	if got != want {
		t.Fatalf("arguments %q, want %q", got, want)
	}
}

func TestSendWaitReportsWhenMacOSDoesNotAllowWmux(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "wmux-notifier")
	t.Setenv(EnvNotifier, exe)
	writeExe(t, exe, "exit 2\n")
	if _, err := SendWait(context.Background(), "wmux", "x", ""); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("exit 2: %v", err)
	}
	writeExe(t, exe, "exit 0\n")
	if backend, err := SendWait(context.Background(), "wmux", "x", ""); err != nil || backend != BackendApp {
		t.Fatalf("exit 0: %q %v", backend, err)
	}
	writeExe(t, exe, "echo boom >&2; exit 3\n")
	if _, err := SendWait(context.Background(), "wmux", "x", ""); err == nil || errors.Is(err, ErrNotAllowed) || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("exit 3: %v", err)
	}
}

func TestAMissingNotifierOverrideIsNotUsed(t *testing.T) {
	t.Setenv(EnvNotifier, filepath.Join(t.TempDir(), "absent"))
	if p := NotifierPath(); p != "" {
		t.Fatalf("absent override used: %q", p)
	}
}
