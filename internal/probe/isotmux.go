package probe

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// isolatedTmux addresses only its own socket. It never discovers or changes
// the user's default tmux server.
type isolatedTmux struct {
	socket string
	target string
}

func newIsolatedTmux(dir, session string) *isolatedTmux {
	return &isolatedTmux{socket: filepath.Join(dir, "tmux.sock"), target: session + ":0.0"}
}

func (t *isolatedTmux) run(ctx context.Context, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "tmux", append([]string{"-S", t.socket, "-f", "/dev/null"}, args...)...)
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "TMUX=") && !strings.HasPrefix(variable, "TMUX_PANE=") {
			command.Env = append(command.Env, variable)
		}
	}
	output, err := command.CombinedOutput()
	return string(output), err
}

// start launches argv in a detached session; the error class is empty on success.
func (t *isolatedTmux) start(ctx context.Context, width, height string, argv ...string) (errorClass, issue string) {
	session := strings.SplitN(t.target, ":", 2)[0]
	output, err := t.run(ctx, append([]string{"new-session", "-d", "-s", session, "-x", width, "-y", height}, argv...)...)
	if issue := environmentIssue(output); err != nil || issue != "" {
		return "isolated_tmux_start_failed", issue
	}
	return "", ""
}

func (t *isolatedTmux) capture(ctx context.Context) (string, error) {
	return t.run(ctx, "capture-pane", "-p", "-t", t.target)
}

// typeText sends literal text without pressing Enter.
func (t *isolatedTmux) typeText(ctx context.Context, text string) error {
	_, err := t.run(ctx, "send-keys", "-t", t.target, "-l", "--", text)
	return err
}

// pasteText marks a complete paste so a TUI's paste-burst detector cannot
// consume the following Enter as part of an unfinished keyboard burst.
// This helper is only for the isolated fixture, never for live user panes.
func (t *isolatedTmux) pasteText(ctx context.Context, text string) error {
	return t.typeText(ctx, "\x1b[200~"+text+"\x1b[201~")
}

func (t *isolatedTmux) key(ctx context.Context, key string) error {
	_, err := t.run(ctx, "send-keys", "-t", t.target, key)
	return err
}

// waitScreen polls the pane until match returns true or ctx ends.
func (t *isolatedTmux) waitScreen(ctx context.Context, match func(string) bool) (string, error) {
	for {
		screen, err := t.capture(ctx)
		if err != nil {
			return screen, err
		}
		if match(screen) {
			return screen, nil
		}
		select {
		case <-ctx.Done():
			return screen, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// waitStable returns the screen once it has not changed for the given quiet period.
func (t *isolatedTmux) waitStable(ctx context.Context, quiet time.Duration) (string, error) {
	last, since := "", time.Now()
	for {
		screen, err := t.capture(ctx)
		if err != nil {
			return last, err
		}
		if screen != last {
			last, since = screen, time.Now()
		} else if strings.TrimSpace(screen) != "" && time.Since(since) >= quiet {
			return screen, nil
		}
		select {
		case <-ctx.Done():
			return last, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (t *isolatedTmux) kill() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _ = t.run(ctx, "kill-server")
}
