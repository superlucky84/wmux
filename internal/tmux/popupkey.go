package tmux

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const DefaultPopupKey = "v"

// IsPopupBinding reports whether a `list-keys` line is the list-layer binding that `wmux keys install` adds.
func IsPopupBinding(line string) bool {
	return strings.Contains(line, " popup --socket ") && strings.Contains(line, "route-#{client_pid}.conf")
}

// PopupKey is the prefix-table key bound to the wmux list layer, or "" when none is installed.
func (c Client) PopupKey(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "list-keys", "-T", "prefix")
	if err != nil {
		return "", err
	}
	fallback := ""
	for _, line := range strings.Split(out, "\n") {
		if !IsPopupBinding(line) {
			continue
		}
		f := strings.Fields(line)
		for i := 0; i+2 < len(f); i++ {
			if f[i] == "-T" && f[i+1] == "prefix" {
				key := f[i+2]
				if key == DefaultPopupKey {
					return key, nil
				}
				if fallback == "" {
					fallback = key
				}
				break
			}
		}
	}
	return fallback, nil
}

// ViewerOf is the attached client that shows pane in its current window, the most recently active one when several
// do ("" when none).
func (c Client) ViewerOf(ctx context.Context, pane string) (ClientInfo, error) {
	out, err := c.run(ctx, "list-clients", "-F", "#{client_name}\t#{client_pid}\t#{pane_id}\t#{client_activity}")
	if err != nil {
		return ClientInfo{}, err
	}
	var best ClientInfo
	bestActivity := ""
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 || f[2] != pane {
			continue
		}
		if best.Name == "" || f[3] > bestActivity {
			var pid int
			fmt.Sscan(f[1], &pid)
			best, bestActivity = ClientInfo{Name: f[0], PID: pid}, f[3]
		}
	}
	return best, nil
}

// PressKeys makes a client handle keys as if typed (`send-keys -K`, tmux 3.4 or newer), so they go through that
// client's key bindings and key queue. A bound command can keep send-keys waiting (tmux 3.8 waits while the popup
// it opened is open), so it is not waited for: an error within a second is reported, a command still running then
// is left to finish on its own.
func (c Client) PressKeys(ctx context.Context, client string, keys ...string) error {
	if c.Socket == "" || !filepath.IsAbs(c.Socket) {
		return fmt.Errorf("tmux server socket must be an absolute path: %q", c.Socket)
	}
	cmd := exec.Command("tmux", append([]string{"-S", c.Socket, "send-keys", "-K", "-c", client}, keys...)...)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "TMUX=") && !strings.HasPrefix(v, "TMUX_PANE=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("tmux send-keys: %w: %s", err, strings.TrimSpace(out.String()))
		}
		return nil
	case <-time.After(time.Second):
		return nil
	case <-ctx.Done():
		return nil // pressed; the bound command goes on
	}
}

// Prefix is the server's global prefix key.
func (c Client) Prefix(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "show-options", "-gv", "prefix")
	return strings.TrimSpace(out), err
}
