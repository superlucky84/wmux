package daemon

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
)

const (
	codexAutoPairTimeout      = 6 * time.Second
	codexShellModeWait        = 1200 * time.Millisecond
	codexShellCmdWait         = 1500 * time.Millisecond
	codexPasteBurstSettle     = 300 * time.Millisecond
	codexLaunchScreenWait     = 12 * time.Second
	codexAutoPairPollInterval = 80 * time.Millisecond
)

// tryAutoPairCodex attempts to complete one-time pairing automatically on an idle Codex TUI pane whose composer is
// verified empty (no draft, no trust/approval prompt, no active turn). It confirms `!` local shell mode before typing
// the join command and confirms the pairing code in the shell prompt before pressing Enter, so a race with user input
// can never submit anything to the model. Returns true only after the rollout confirms the binding; otherwise leaves
// the issued pairing code active for manual fallback.
func (h *handler) tryAutoPairCodex(ctx context.Context, tower string, ref controller.SessionRef, pane boundPane, code string) bool {
	if code == "" || h.d.server == nil {
		return false
	}
	if _, ok := h.d.Adapters["codex"].(*codex.Adapter); !ok {
		return false
	}
	socket := strings.SplitN(pane.binding.TmuxServer, "|", 2)[0]
	if socket == "" || pane.pane.ID == "" {
		return false
	}
	if !sameCodexPane(ctx, socket, pane) {
		return false
	}
	client := tmux.Client{Socket: socket}
	screen, err := client.Run(ctx, "capture-pane", "-p", "-e", "-J", "-t", pane.pane.ID)
	if err != nil || !codex.CanAutoPair(screen) {
		return false
	}

	deadline := time.Now().Add(codexAutoPairTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}

	// Stage 1: enter local `!` shell mode and verify Codex switched out of the `›` prompt.
	if _, err := client.Run(ctx, "send-keys", "-t", pane.pane.ID, "-l", "!"); err != nil {
		return false
	}
	if !waitScreen(ctx, client, pane.pane.ID, minTime(deadline, time.Now().Add(codexShellModeWait)), codex.InShellMode) {
		return false
	}

	// Stage 2: type the join command (without `!`, already in shell mode) and verify the code appears in the shell line.
	cmd := codexAutoPairCommand(h.d.Home, h.d.AutoPairBin, code)
	if _, err := client.Run(ctx, "send-keys", "-t", pane.pane.ID, "-l", cmd); err != nil {
		return false
	}
	if !waitScreen(ctx, client, pane.pane.ID, minTime(deadline, time.Now().Add(codexShellCmdWait)), func(s string) bool {
		return codex.ShellLineContains(s, code)
	}) {
		return false
	}

	// Let Codex's paste-burst detector settle so Enter submits the local shell command instead of inserting a newline.
	if !sleepCtx(ctx, codexPasteBurstSettle) {
		return false
	}
	if !sameCodexPane(ctx, socket, pane) {
		return false
	}
	if _, err := client.Run(ctx, "send-keys", "-t", pane.pane.ID, "Enter"); err != nil {
		return false
	}

	// Stage 3: wait for `wmux join --code` to claim and `settlePairings` to verify the rollout record.
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return false
		}
		_, _ = h.d.settlePairings(ctx)
		if recorded, err := h.d.svc.RecordedBinding(ctx, ref); err == nil && recorded.NativeConversationID != "" {
			h.observeCodexNow(ctx, ref)
			return true
		}
		if !sleepCtx(ctx, 120*time.Millisecond) {
			return false
		}
	}
	return false
}

// waitCodexLaunchReady waits briefly for a freshly launched or resumed Codex TUI to draw its composer so finishLaunch
// can auto-match (on resume) or auto-pair immediately without manual code entry.
func (h *handler) waitCodexLaunchReady(ctx context.Context, socket string, bound boundPane, deadline time.Time) {
	if h.d.server == nil {
		return
	}
	if _, ok := h.d.Adapters["codex"].(*codex.Adapter); !ok {
		return
	}
	waitUntil := minTime(deadline, time.Now().Add(codexLaunchScreenWait))
	client := tmux.Client{Socket: socket}
	for time.Now().Before(waitUntil) && ctx.Err() == nil {
		if !sameCodexPane(ctx, socket, bound) {
			return
		}
		screen, err := client.Run(ctx, "capture-pane", "-p", "-e", "-J", "-t", bound.pane.ID)
		if err == nil {
			if codex.BlockingPromptShown(screen) {
				return
			}
			if codex.CanAutoPair(screen) {
				sleepCtx(ctx, 300*time.Millisecond)
				return
			}
		}
		if !sleepCtx(ctx, 250*time.Millisecond) {
			return
		}
	}
}

func (h *handler) observeCodexNow(ctx context.Context, ref controller.SessionRef) {
	adapter, ok := h.d.Adapters["codex"].(*codex.Adapter)
	if !ok {
		return
	}
	members, err := h.d.svc.ActiveMembers(ctx)
	if err != nil {
		return
	}
	for _, m := range members {
		if m.Ref == ref {
			_, _ = h.d.observeCodex(ctx, adapter, m)
			return
		}
	}
}

func sameCodexPane(ctx context.Context, socket string, expected boundPane) bool {
	current, err := bindPane(ctx, socket, expected.pane.ID)
	if err != nil || current.agent.Provider != tmux.Codex {
		return false
	}
	want := expected.binding
	want.NativeConversationID = ""
	return current.binding == want
}

func waitScreen(ctx context.Context, client tmux.Client, paneID string, deadline time.Time, check func(string) bool) bool {
	for time.Now().Before(deadline) && ctx.Err() == nil {
		screen, err := client.Run(ctx, "capture-pane", "-p", "-J", "-t", paneID)
		if err == nil && check(screen) {
			return true
		}
		if !sleepCtx(ctx, codexAutoPairPollInterval) {
			return false
		}
	}
	return false
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// codexAutoPairCommand builds the shell command run inside Codex's `!` shell mode. It keeps the command concise
// (`wmux join --code CODE`) for standard installs, and includes `WMUX_HOME` or an explicit binary path only when
// the daemon uses a non-default state directory or a binary different from `wmux` on PATH.
func codexAutoPairCommand(home, explicitBin, code string) string {
	bin := resolveWmuxBin(explicitBin)
	prefix := ""
	if needsHomeEnv(home) {
		prefix = store.HomeEnv + "=" + shellQuote(home) + " "
	}
	return prefix + shellQuote(bin) + " join --code " + code
}

func resolveWmuxBin(explicit string) string {
	if explicit != "" {
		return explicit
	}
	exe, exeErr := os.Executable()
	if pathBin, err := exec.LookPath("wmux"); err == nil {
		if exeErr != nil {
			return "wmux"
		}
		fiExe, err1 := os.Stat(exe)
		fiPath, err2 := os.Stat(pathBin)
		if err1 == nil && err2 == nil && os.SameFile(fiExe, fiPath) {
			return "wmux"
		}
	}
	if exeErr == nil && filepath.Base(exe) == "wmux" {
		return exe
	}
	return "wmux"
}

func needsHomeEnv(home string) bool {
	if home == "" {
		return false
	}
	std, err := store.ResolveHome("", os.UserConfigDir)
	if err != nil {
		return true
	}
	return filepath.Clean(home) != filepath.Clean(std)
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '/' || c == '.' || c == '_' || c == '-' || c == ':' || c == '+') {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
