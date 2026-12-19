package daemon

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/tmux"
)

// LaunchCommand builds the command line of a session's CLI. For a new session nativeID is the conversation ID wmux
// chose, if the CLI accepts one; with resume it is the conversation to open again.
type LaunchCommand func(provider, nativeID string, resume bool) []string

func defaultLaunch(provider, nativeID string, resume bool) []string {
	switch {
	case provider == "claude" && resume:
		return []string{"claude", "--resume", nativeID}
	case provider == "claude":
		return []string{"claude", "--session-id", nativeID}
	case provider == "codex" && resume:
		return []string{"codex", "resume", nativeID}
	case provider == "codex":
		return []string{"codex"}
	default:
		return []string{"agy"}
	}
}

type launchParams struct {
	ControllerID string `json:"controller_id"`
	Provider     string `json:"provider"`
	ProjectRoot  string `json:"project_root"`
	Alias        string `json:"alias"`
	TmuxSocket   string `json:"tmux_socket"`
	// Target is a tmux session for a new window, or a pane to split. Placement is "window" (default) or "split".
	Target    string `json:"target"`
	Placement string `json:"placement"`
}

const launchOption = "@wmux_launch"

func newUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// launch starts a session: the intent is stored first, then the pane is created and marked, then bound.
func (h *handler) launch(ctx context.Context, p launchParams) (AttachResult, error) {
	socket, err := h.towerSocket(ctx, p.ControllerID, p.TmuxSocket)
	if err != nil {
		return AttachResult{}, err
	}
	if err := h.requireLogin(ctx, p.Provider); err != nil {
		return AttachResult{}, err
	}
	native := ""
	if p.Provider == "claude" {
		native = newUUID()
	}
	l, err := h.d.svc.RequestLaunch(ctx, controller.Launch{ControllerID: p.ControllerID, Provider: p.Provider, ProjectRoot: p.ProjectRoot,
		Alias: p.Alias, NativeID: native})
	if err != nil {
		return AttachResult{}, err
	}
	return h.spawn(ctx, l, socket, p.Placement, p.Target)
}

func (h *handler) command(l controller.Launch) []string {
	command := h.d.Launch
	if command == nil {
		command = defaultLaunch
	}
	return command(l.Provider, l.NativeID, l.How != "")
}

// respawn starts a recorded launch in a dead pane (kept by remain-on-exit), so a restart keeps the pane's place.
// It never uses -k: a pane whose process still runs is not replaced.
func (h *handler) respawn(ctx context.Context, l controller.Launch, socket, pane string) (AttachResult, error) {
	client := tmux.Client{Socket: socket}
	_, err := client.Run(ctx, append([]string{"respawn-pane", "-t", pane, "-c", l.ProjectRoot}, h.command(l)...)...)
	client.Run(ctx, "set-option", "-p", "-u", "-t", pane, "remain-on-exit")
	if err != nil {
		l.State, l.Reason = "failed", err.Error()
		h.d.svc.UpdateLaunch(ctx, l)
		return AttachResult{}, err
	}
	l.PaneID = pane
	return h.markAndBind(ctx, l, socket)
}

// spawn creates the pane of a recorded launch, marks it, and binds it.
func (h *handler) spawn(ctx context.Context, l controller.Launch, socket, placement, target string) (AttachResult, error) {
	args := []string{"new-window", "-d", "-P", "-F", "#{pane_id}", "-c", l.ProjectRoot}
	if placement == "split" {
		args = []string{"split-window", "-d", "-P", "-F", "#{pane_id}", "-c", l.ProjectRoot}
	}
	if target != "" {
		args = append(args, "-t", target)
	}
	client := tmux.Client{Socket: socket}
	out, err := client.Run(ctx, append(args, h.command(l)...)...)
	if err != nil {
		h.d.svc.UpdateLaunch(ctx, controller.Launch{ID: l.ID, ControllerID: l.ControllerID, State: "failed", Reason: err.Error()})
		return AttachResult{}, err
	}
	l.PaneID = strings.TrimSpace(out)
	return h.markAndBind(ctx, l, socket)
}

func (h *handler) markAndBind(ctx context.Context, l controller.Launch, socket string) (AttachResult, error) {
	client := tmux.Client{Socket: socket}
	// The mark lets a restart find this pane. If the daemon stops before it is set, the launch is marked failed on
	// restart and the pane is left to the user: a second copy is never started.
	if _, err := client.Run(ctx, "set-option", "-p", "-t", l.PaneID, launchOption, l.ID); err != nil {
		l.State, l.Reason = "failed", "could not mark the new pane: "+err.Error()
		h.d.svc.UpdateLaunch(ctx, l)
		return AttachResult{}, err
	}
	l.State = "spawned"
	if err := h.d.svc.UpdateLaunch(ctx, l); err != nil {
		return AttachResult{}, err
	}
	return h.finishLaunch(ctx, l, socket)
}

// finishLaunch waits for the CLI in the pane and binds it. A launch that cannot be bound is marked failed; it is
// never started again.
func (h *handler) finishLaunch(ctx context.Context, l controller.Launch, socket string) (AttachResult, error) {
	fail := func(err error) (AttachResult, error) {
		l.State, l.Reason = "failed", err.Error()
		h.d.svc.UpdateLaunch(ctx, l)
		return AttachResult{}, err
	}
	var bound boundPane
	var err error
	deadline := time.Now().Add(h.d.launchWait())
	for {
		if bound, err = bindPane(ctx, socket, l.PaneID); err == nil && string(bound.agent.Provider) == l.Provider {
			break
		}
		if errors.Is(err, tmux.ErrPaneGone) || time.Now().After(deadline) {
			if err == nil {
				err = fmt.Errorf("pane %s runs %s, not %s", l.PaneID, bound.agent.Provider, l.Provider)
			}
			return fail(err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if l.Provider == "codex" {
		h.waitCodexLaunchReady(ctx, socket, bound, deadline)
		if l.How != "" && l.NativeID != "" {
			if matched := h.autoMatchCodex(ctx, bound, true); matched == l.NativeID {
				bound.binding.NativeConversationID = matched
			}
		}
	}
	if l.Provider == "claude" {
		for {
			identity, err := claude.ReadIdentity(ctx, h.d.claudeRoot(), bound.agent.Process, bound.pane.CWD)
			if err == nil && identity.SessionID == l.NativeID {
				bound.binding.NativeConversationID = identity.SessionID
				break
			}
			if time.Now().After(deadline) {
				break // bound without the conversation; it can be paired later
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
	var ref controller.SessionRef
	owner, existing, found, err := h.d.svc.ActiveByPane(ctx, bound.binding.TmuxServer, bound.pane.ID)
	if err != nil {
		return AttachResult{}, err
	}
	switch recorded, _ := h.d.svc.RecordedBinding(ctx, existing); {
	case found && owner == l.ControllerID && recorded == bound.binding:
		ref = existing // bound before a stop, recorded as bound only now
	case found && l.How == "":
		return fail(fmt.Errorf("pane %s is already bound to session %s", bound.pane.ID, existing.SessionID))
	case l.How != "":
		ref, _, err = h.d.svc.Continue(ctx, l.ControllerID, l.Continues, bound.binding, l.How)
	default:
		ref, err = h.d.svc.Invite(ctx, l.ControllerID, l.Alias, l.Provider, bound.binding)
	}
	if err != nil {
		return fail(err)
	}
	if err := h.d.svc.SetProjectRoot(ctx, ref.SessionID, l.ProjectRoot); err != nil {
		return AttachResult{}, err
	}
	l.State, l.SessionID = "bound", ref.SessionID
	if err := h.d.svc.UpdateLaunch(ctx, l); err != nil {
		return AttachResult{}, err
	}
	return h.attachResult(ctx, l.ControllerID, ref, bound)
}

// recoverLaunches finishes launches interrupted by a stop: the pane is found by its launch option. A launch whose
// pane is not found is marked failed and not started again, so a restart never runs a second copy.
func (h *handler) recoverLaunches(ctx context.Context) error {
	open, err := h.d.svc.OpenLaunches(ctx)
	if err != nil {
		return err
	}
	for _, l := range open {
		socket, err := h.towerSocket(ctx, l.ControllerID, "")
		if err != nil {
			l.State, l.Reason = "failed", err.Error()
			h.d.svc.UpdateLaunch(ctx, l)
			continue
		}
		// Only the mark counts: a recorded pane ID may belong to another pane after a tmux restart.
		l.PaneID = ""
		out, _ := tmux.Client{Socket: socket}.Run(ctx, "list-panes", "-a", "-F", "#{pane_id}\t#{"+launchOption+"}")
		for _, line := range strings.Split(out, "\n") {
			if fields := strings.SplitN(line, "\t", 2); len(fields) == 2 && fields[1] == l.ID {
				l.PaneID = fields[0]
			}
		}
		if l.PaneID == "" {
			l.State, l.Reason = "failed", "no pane carries this launch after a restart; it was not started again"
			h.d.svc.UpdateLaunch(ctx, l)
			continue
		}
		h.finishLaunch(ctx, l, socket)
	}
	return nil
}
