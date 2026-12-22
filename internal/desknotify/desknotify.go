// Package desknotify posts desktop notifications. On macOS it prefers wmux-notifier.app, which posts as wmux (its own
// name, icon and entry in System Settings > Notifications), and falls back to osascript, whose notices macOS shows
// as Script Editor's. On Linux it uses notify-send when installed (docs/notifications/DESIGN.md).
package desknotify

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// EnvNotifier names a wmux-notifier executable to use instead of the one installed next to wmux.
const EnvNotifier = "WMUX_NOTIFIER"

// Backend is how a notice was posted.
type Backend string

const (
	BackendApp        Backend = "app"         // wmux-notifier.app
	BackendOSAScript  Backend = "osascript"   // shown as Script Editor
	BackendNotifySend Backend = "notify-send" // Linux
	BackendNone       Backend = ""
)

// Exit codes of wmux-notifier (notifier/main.swift).
const (
	exitNotAllowed = 2
	exitTimeout    = 4
)

// ErrNotAllowed means macOS did not allow wmux's notifications (denied in System Settings, or not answered yet).
var ErrNotAllowed = errors.New("notifications are not allowed for wmux")

// ErrNoBackend means this system has no way to post a desktop notice.
var ErrNoBackend = errors.New("no desktop notification backend")

// AppWait bounds how long a detached wmux-notifier may run: the first run waits for the permission answer.
const AppWait = 150 * time.Second

// NotifierPath finds the wmux-notifier executable: WMUX_NOTIFIER, else the app next to the running wmux
// (Homebrew: bin/wmux and libexec/wmux-notifier.app; a development build: bin/wmux-notifier.app). Empty if none.
func NotifierPath() string {
	if p := os.Getenv(EnvNotifier); p != "" {
		if isExecutable(p) {
			return p
		}
		return ""
	}
	if runtime.GOOS != "darwin" {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return notifierNear(exe)
}

func notifierNear(exe string) string {
	dir := filepath.Dir(exe)
	inner := filepath.Join("wmux-notifier.app", "Contents", "MacOS", "wmux-notifier")
	for _, p := range []string{filepath.Join(dir, "..", "libexec", inner), filepath.Join(dir, inner)} {
		if isExecutable(p) {
			return filepath.Clean(p)
		}
	}
	return ""
}

func isExecutable(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

// Describe names the backend Send would use, for status output.
func Describe() (Backend, string) {
	switch runtime.GOOS {
	case "darwin":
		if p := NotifierPath(); p != "" {
			return BackendApp, p
		}
		return BackendOSAScript, ""
	case "linux":
		if p, err := exec.LookPath("notify-send"); err == nil {
			return BackendNotifySend, p
		}
	}
	return BackendNone, ""
}

func appArgs(title, body, thread string) []string {
	args := []string{"--title", title, "--body", body}
	if thread != "" {
		args = append(args, "--thread", thread)
	}
	return args
}

// Send posts one notice without waiting for wmux-notifier: its first run waits for the permission answer, and the
// daemon must not. thread groups notices (for example per tower). ctx bounds the osascript and notify-send fallbacks.
func Send(ctx context.Context, title, body, thread string) (Backend, error) {
	backend, path := Describe()
	switch backend {
	case BackendApp:
		cmd := exec.Command(path, appArgs(title, body, thread)...)
		if err := cmd.Start(); err == nil {
			timer := time.AfterFunc(AppWait, func() { cmd.Process.Kill() })
			go func() { cmd.Wait(); timer.Stop() }()
			return BackendApp, nil
		}
		return osascript(ctx, title, body)
	case BackendOSAScript:
		return osascript(ctx, title, body)
	case BackendNotifySend:
		return BackendNotifySend, exec.CommandContext(ctx, path, "--", title, body).Run()
	}
	return BackendNone, ErrNoBackend
}

// SendWait posts one notice and waits for the result, for `wmux notify test`. With wmux-notifier it reports
// ErrNotAllowed when macOS refuses, and waits for the permission answer on the first run.
func SendWait(ctx context.Context, title, body, thread string) (Backend, error) {
	backend, path := Describe()
	if backend != BackendApp {
		return Send(ctx, title, body, thread)
	}
	out, err := exec.CommandContext(ctx, path, appArgs(title, body, thread)...).CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return BackendApp, nil
	case errors.As(err, &exit) && (exit.ExitCode() == exitNotAllowed || exit.ExitCode() == exitTimeout):
		return BackendApp, ErrNotAllowed
	case ctx.Err() != nil:
		return BackendApp, ErrNotAllowed
	}
	return BackendApp, fmt.Errorf("wmux-notifier: %v %s", err, out)
}

func osascript(ctx context.Context, title, body string) (Backend, error) {
	// Arguments, not string interpolation: safe for quotes, newlines and other characters in the notice.
	return BackendOSAScript, exec.CommandContext(ctx, "osascript",
		"-e", "on run argv",
		"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
		"-e", "end run",
		"--", title, body,
	).Run()
}
