package daemon

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/proc"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/tmux"
)

type continueParams struct {
	ControllerID string `json:"controller_id"`
	SessionID    string `json:"session_id"`
	TmuxSocket   string `json:"tmux_socket"`
	ProjectRoot  string `json:"project_root"` // when the session's folder is not recorded
	Target       string `json:"target"`
	Placement    string `json:"placement"`
	// Confirm is the user's agreement to stop the running CLI (restart only).
	Confirm bool `json:"confirm"`
}

var errUnsupported = func(what, provider, reason string) error {
	return codedError{code: "unsupported", err: fmt.Errorf("%s is not supported for %s: %s", what, provider, reason)}
}

// supports reports an adapter's level for a capability; anything but verified or limited refuses.
func (h *handler) supports(provider string, capability providers.Capability, what string) error {
	described, ok := h.d.Adapters[provider].(providers.Described)
	if !ok {
		return errUnsupported(what, provider, "no adapter")
	}
	support, ok := described.Capabilities()[capability]
	if !ok || (support.Level != providers.Verified && support.Level != providers.Limited) {
		reason := "not verified"
		if ok && support.Reason != "" {
			reason = support.Reason
		}
		return errUnsupported(what, provider, reason)
	}
	return nil
}

// continueSession starts a session's conversation again in a new pane: resume when its CLI is gone, restart (stop
// the CLI at idle, with the user's confirmation, then resume) when it still runs. Exclusion is different: it only ends
// wmux's management and never touches the CLI.
func (h *handler) continueSession(ctx context.Context, p continueParams, restart bool) (AttachResult, error) {
	what, capability, how := "resume", providers.CapResume, "resumed"
	if restart {
		what, capability, how = "restart", providers.CapRestart, "restarted"
	}
	socket, err := h.towerSocket(ctx, p.ControllerID, p.TmuxSocket)
	if err != nil {
		return AttachResult{}, err
	}
	c, err := h.d.svc.SessionContinuation(ctx, p.ControllerID, p.SessionID)
	if err != nil {
		return AttachResult{}, err
	}
	if err := h.supports(c.Provider, capability, what); err != nil {
		return AttachResult{}, err
	}
	native := c.Last.NativeConversationID
	if native == "" {
		return AttachResult{}, errUnsupported(what, c.Provider, "the session's conversation is not known; join it with its conversation first")
	}
	if err := h.requireLogin(ctx, c.Provider); err != nil {
		return AttachResult{}, err
	}
	root := c.ProjectRoot
	if root == "" {
		root = p.ProjectRoot
	}
	alive := false
	if c.Last.AgentPID > 0 {
		started, found, err := proc.StartTime(ctx, c.Last.AgentPID)
		if err != nil {
			// Not knowing whether the old CLI still runs must not open the same conversation twice.
			return AttachResult{}, codedError{code: "agent_state_unknown", err: err}
		}
		alive = found && started == c.Last.AgentStarted
	}
	client := tmux.Client{Socket: socket}
	target := p.Target
	if target == "" && c.Last.PaneID != "" {
		// Open it next to where it was: the tmux session of the old pane, while that still exists.
		if out, err := client.Run(ctx, "display-message", "-p", "-t", c.Last.PaneID, "#{session_id}"); err == nil {
			target = trimLine(out)
		}
	}
	switch {
	case !restart && alive:
		return AttachResult{}, codedError{code: "agent_running",
			err: fmt.Errorf("the CLI of %s still runs in pane %s; use restart to stop and resume it", c.Alias, c.Last.PaneID)}
	case restart && !alive:
		return AttachResult{}, codedError{code: "agent_gone", err: fmt.Errorf("the CLI of %s is not running; use resume", c.Alias)}
	case restart && !p.Confirm:
		return AttachResult{}, codedError{code: "confirm", err: errors.New("restart stops the running CLI: confirm it first")}
	case restart && c.Active.Epoch == 0:
		return AttachResult{}, codedError{code: "not_member", err: errors.New("the session is excluded: join it again before restarting")}
	case restart && c.Activity != controller.ActivityIdle:
		return AttachResult{}, codedError{code: "busy", err: fmt.Errorf("the CLI is %s: restart only at idle", c.Activity)}
	}
	l, err := h.d.svc.RequestLaunch(ctx, controller.Launch{ControllerID: p.ControllerID, Provider: c.Provider, ProjectRoot: root,
		Alias: c.Alias, NativeID: native, Continues: c.Active, How: how})
	if err != nil {
		return AttachResult{}, err
	}
	pane := c.Last.PaneID
	if restart {
		// When the CLI is the pane's own process, the pane would close with it (and with it the tmux server, if it
		// was the last pane). Keep it with remain-on-exit and start the conversation again in the same place.
		inPlace := pane != "" && c.Last.PanePID == c.Last.AgentPID && paneValue(ctx, client, pane, "#{pane_pid}") == fmt.Sprint(c.Last.PanePID)
		if inPlace {
			if _, err := client.Run(ctx, "set-option", "-p", "-t", pane, "remain-on-exit", "on"); err != nil {
				inPlace = false
			}
		}
		if err := stopAgent(ctx, c.Last.AgentPID, c.Last.AgentStarted); err != nil {
			if inPlace {
				client.Run(ctx, "set-option", "-p", "-u", "-t", pane, "remain-on-exit")
			}
			l.State, l.Reason = "failed", err.Error()
			h.d.svc.UpdateLaunch(ctx, l)
			return AttachResult{}, err
		}
		if inPlace && waitDead(ctx, client, pane) {
			return h.respawn(ctx, l, socket, pane)
		}
	} else if pane != "" && p.Target == "" && paneValue(ctx, client, pane, "#{pane_dead}") == "1" {
		return h.respawn(ctx, l, socket, pane) // a pane kept after its CLI ended
	}
	if target != "" {
		if _, err := client.Run(ctx, "has-session", "-t", target); err != nil {
			target = "" // the old pane was the last one of its tmux session
		}
	}
	return h.spawn(ctx, l, socket, p.Placement, target)
}

func paneValue(ctx context.Context, client tmux.Client, pane, format string) string {
	out, err := client.Run(ctx, "display-message", "-p", "-t", pane, format)
	if err != nil {
		return ""
	}
	return trimLine(out)
}

func waitDead(ctx context.Context, client tmux.Client, pane string) bool {
	for i := 0; i < 50; i++ {
		if paneValue(ctx, client, pane, "#{pane_dead}") == "1" {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// stopAgent asks the verified CLI process to exit and waits for it. It never escalates to SIGKILL.
func stopAgent(ctx context.Context, pid int, started string) error {
	gone := func() (bool, error) {
		now, found, err := proc.StartTime(ctx, pid)
		return err == nil && (!found || now != started), err
	}
	if done, err := gone(); err != nil {
		return codedError{code: "agent_state_unknown", err: err}
	} else if done {
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return fmt.Errorf("stop the CLI: %w", err)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if done, _ := gone(); done { // an unanswered ps is not an exit: keep waiting
			return nil
		}
	}
	return codedError{code: "agent_running", err: errors.New("the CLI did not exit within 10s; it was left running")}
}

func trimLine(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	return s
}

// ProviderStatus is what a provider's adapter reports: each capability with its level and reason, and the login.
type ProviderStatus struct {
	Provider     string                                     `json:"provider"`
	Capabilities map[providers.Capability]providers.Support `json:"capabilities"`
	Login        providers.LoginState                       `json:"login"`
	LoginDetail  string                                     `json:"login_detail,omitempty"`
}

func (h *handler) providerStatus(ctx context.Context) []ProviderStatus {
	var list []ProviderStatus
	for _, name := range []string{"codex", "claude", "antigravity"} {
		adapter, ok := h.d.Adapters[name]
		if !ok {
			continue
		}
		status := ProviderStatus{Provider: name, Login: providers.LoginUnknown}
		if described, ok := adapter.(providers.Described); ok {
			status.Capabilities = described.Capabilities()
		}
		if checker, ok := adapter.(providers.LoginChecker); ok {
			status.Login, status.LoginDetail = checker.Login(ctx)
		}
		list = append(list, status)
	}
	return list
}
