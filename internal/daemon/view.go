package daemon

import (
	"context"
	"fmt"
	"strings"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/tmux"
)

// Location is where a member session's CLI runs now, after its binding was checked again (DESIGN 11.1 선택 계약).
type Location struct {
	controller.SessionRef
	Alias      string `json:"alias"`
	TmuxSocket string `json:"tmux_socket"`
	ServerKey  string `json:"server_key"`
	PaneID     string `json:"pane_id"`
	PanePID    int    `json:"pane_pid"`
	WindowID   string `json:"window_id"`
	TmuxSess   string `json:"tmux_session_id"`
}

// locateAgent checks that the discovered CLI still runs in the same pane before allowing navigation.
func locateAgent(ctx context.Context, socket string, provider tmux.Provider, expected controller.Binding) (Location, error) {
	if socket == "" || provider == "" || expected.PaneID == "" {
		return Location{}, fmt.Errorf("%w: tmux socket, provider and pane binding are required", controller.ErrInvalid)
	}
	bound, err := bindPane(ctx, socket, expected.PaneID)
	if err != nil {
		return Location{}, codedError{code: "binding_changed", err: err}
	}
	if bound.binding != expected || bound.agent.Provider != provider {
		return Location{}, codedError{code: "binding_changed", err: controller.ErrBindingChanged}
	}
	return Location{TmuxSocket: socket, ServerKey: bound.binding.TmuxServer,
		PaneID: bound.pane.ID, PanePID: bound.pane.PID, WindowID: bound.pane.WindowID, TmuxSess: bound.pane.SessionID}, nil
}

// locate checks the membership and its recorded binding against the pane as it is now. A pane reused by another
// process, a restarted server or another CLI is refused, never re-bound.
func (h *handler) locate(ctx context.Context, controllerID string, ref controller.SessionRef) (Location, error) {
	if err := h.d.svc.Verify(ctx, controllerID, ref, nil); err != nil {
		return Location{}, err
	}
	recorded, err := h.d.svc.RecordedBinding(ctx, ref)
	if err != nil {
		return Location{}, err
	}
	// The server recorded with the pane, not the tower's: the default tower has none of its own.
	socket := socketPathOf(recorded.TmuxServer)
	if socket == "" {
		return Location{}, codedError{code: "binding_changed", err: controller.ErrBindingChanged}
	}
	bound, err := bindPane(ctx, socket, recorded.PaneID)
	if err != nil {
		return Location{}, codedError{code: "binding_changed", err: fmt.Errorf("pane %s: %w", recorded.PaneID, err)}
	}
	bound.binding.NativeConversationID = recorded.NativeConversationID
	if err := h.d.svc.Verify(ctx, controllerID, ref, &bound.binding); err != nil {
		return Location{}, err
	}
	return Location{SessionRef: ref, Alias: h.aliasOf(ctx, controllerID, ref.SessionID), TmuxSocket: socket,
		ServerKey: bound.binding.TmuxServer, PaneID: bound.pane.ID, PanePID: bound.pane.PID, WindowID: bound.pane.WindowID,
		TmuxSess: bound.pane.SessionID}, nil
}

// Preview is the end of a member pane's screen, read on request. It is not stored.
type Preview struct {
	Location
	Lines []string `json:"lines"`
}

func (h *handler) preview(ctx context.Context, controllerID string, ref controller.SessionRef, lines int) (Preview, error) {
	if lines <= 0 || lines > 200 {
		lines = 40
	}
	loc, err := h.locate(ctx, controllerID, ref)
	if err != nil {
		return Preview{}, err
	}
	out, err := tmux.Client{Socket: loc.TmuxSocket}.Run(ctx, "capture-pane", "-p", "-J", "-t", loc.PaneID, "-S", fmt.Sprint(-lines))
	if err != nil {
		return Preview{}, err
	}
	text := strings.TrimRight(out, "\n ")
	all := strings.Split(text, "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return Preview{Location: loc, Lines: all}, nil
}

// memberPanes maps each active member of the towers to the pane its binding records (not re-checked: used only to
// pick the first row of the list layer).
func (h *handler) memberPanes(ctx context.Context) (map[string]string, error) {
	members, err := h.d.svc.ActiveMembers(ctx)
	if err != nil {
		return nil, err
	}
	panes := map[string]string{}
	for _, m := range members {
		panes[m.Ref.SessionID] = m.Binding.TmuxServer + "|" + m.Binding.PaneID
	}
	return panes, nil
}

// memberScreen reads the visible part of a member's pane (no scrollback) after checking that the pane still runs the
// recorded process. It only confirms, before a Codex delivery, that the CLI shows the joined conversation (DC-47,
// DESIGN 5.10); nothing is stored and no key is sent.
func (d *Daemon) memberScreen(ctx context.Context, t providers.Target) (string, error) {
	ref := controller.SessionRef{SessionID: t.SessionID, Epoch: t.Epoch}
	recorded, err := d.svc.RecordedBinding(ctx, ref)
	if err != nil {
		return "", err
	}
	socket := strings.SplitN(recorded.TmuxServer, "|", 2)[0]
	bound, err := bindPane(ctx, socket, recorded.PaneID)
	if err != nil {
		return "", err
	}
	bound.binding.NativeConversationID = recorded.NativeConversationID
	if bound.binding != recorded {
		return "", controller.ErrBindingChanged
	}
	return tmux.Client{Socket: socket}.Run(ctx, "capture-pane", "-p", "-J", "-t", recorded.PaneID)
}
