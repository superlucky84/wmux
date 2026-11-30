package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/proc"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/antigravity"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/tmux"
	"github.com/superlucky84/wmux/internal/transport"
)

var (
	// errNotInsideAgent reports a join request that did not come from a process running inside the pane's agent CLI.
	errNotInsideAgent = codedError{code: "not_in_agent", err: errors.New("join must run inside the agent CLI of that pane")}
	// errNoAgent reports a pane without a supported agent CLI.
	errNoAgent = codedError{code: "no_agent", err: errors.New("no supported agent CLI runs in that pane")}
)

type sessionParams struct {
	ControllerID    string              `json:"controller_id"`
	TmuxSocket      string              `json:"tmux_socket"`
	PaneID          string              `json:"pane_id"`
	Alias           string              `json:"alias"`
	SessionID       string              `json:"session_id"` // rejoin an excluded session
	NativeEnv       map[string]string   `json:"native_env"`
	Code            string              `json:"code"` // pairing code issued by an invite
	ExpectedBinding *controller.Binding `json:"expected_binding"`
}

// AttachResult is the answer to an invite or a join. A pairing code means the conversation is still unknown: run
// `wmux join --code CODE` inside that pane's CLI. Pending means a claim waits for confirmation from the record.
type AttachResult struct {
	controller.SessionRef
	PairingCode string `json:"pairing_code,omitempty"`
	Pending     bool   `json:"pending,omitempty"`
}

// Candidate describes a tmux pane using metadata only.
type Candidate struct {
	tmux.Pane
	Provider        tmux.Provider       `json:"provider,omitempty"`
	AgentPID        int                 `json:"agent_pid,omitempty"`
	Problem         string              `json:"problem,omitempty"`
	JoinedSessionID string              `json:"joined_session_id,omitempty"`
	Binding         *controller.Binding `json:"binding,omitempty"`
	Status          string              `json:"status,omitempty"`
}

// towerSocket returns the tmux server of the tower. A request naming a different server is refused.
func (h *handler) towerSocket(ctx context.Context, controllerID, requested string) (string, error) {
	towers, err := h.d.svc.Towers(ctx)
	if err != nil {
		return "", err
	}
	for _, t := range towers {
		if t.ID != controllerID {
			continue
		}
		switch {
		case t.TmuxServer != "" && requested != "" && !tmux.SameSocket(requested, t.TmuxServer):
			return "", fmt.Errorf("%w: the tower uses tmux server %s", controller.ErrInvalid, t.TmuxServer)
		case t.TmuxServer != "":
			return t.TmuxServer, nil
		case requested != "":
			return requested, nil
		}
		return "", fmt.Errorf("%w: no tmux server set for the tower", controller.ErrInvalid)
	}
	return "", fmt.Errorf("%w: controller %q", controller.ErrNotFound, controllerID)
}

type boundPane struct {
	binding controller.Binding
	pane    tmux.Pane
	agent   tmux.AgentProcess
	table   proc.Table
}

func paneBinding(server string, pane tmux.Pane, agent tmux.AgentProcess) controller.Binding {
	return controller.Binding{TmuxServer: server, PaneID: pane.ID, PanePID: pane.PID, PaneStarted: pane.Started,
		AgentPID: agent.Process.PID, AgentStarted: agent.Process.Started}
}

// bindPane reads the server, the pane and the agent CLI in it. The pane and agent start times guard against reuse.
func bindPane(ctx context.Context, socket, paneID string) (boundPane, error) {
	client := tmux.Client{Socket: socket}
	server, err := client.Server(ctx)
	if err != nil {
		return boundPane{}, err
	}
	pane, err := client.Pane(ctx, paneID)
	if err != nil {
		return boundPane{}, err
	}
	table, err := proc.Snapshot(ctx)
	if err != nil {
		return boundPane{}, err
	}
	if table[pane.PID].Started != pane.Started {
		return boundPane{}, tmux.ErrPaneGone
	}
	agent, ok, err := tmux.Detect(table, pane)
	if err != nil {
		return boundPane{}, err
	}
	if !ok {
		return boundPane{}, errNoAgent
	}
	return boundPane{pane: pane, agent: agent, table: table, binding: paneBinding(server.Key(), pane, agent)}, nil
}

// nativeID reads the conversation of the agent from evidence that cannot belong to another pane: Claude's PID
// registry, or the environment a join command inherited from its CLI. Without such evidence the ID stays unknown.
func (h *handler) nativeID(ctx context.Context, b boundPane, env map[string]string, joining bool) (string, error) {
	switch b.agent.Provider {
	case tmux.Claude:
		identity, err := claude.ReadIdentity(ctx, h.d.claudeRoot(), b.agent.Process, b.pane.CWD)
		if err != nil {
			return "", codedError{code: "identity", err: err}
		}
		return identity.SessionID, nil
	case tmux.Codex:
		if !joining {
			return "", nil
		}
		id, err := codex.ThreadFromEnv(env)
		if err != nil {
			return "", codedError{code: "identity", err: err}
		}
		return id, nil
	case tmux.Antigravity:
		// The conversation ID is taken only when the CLI gave it; 1.5.19 does not, so it stays unknown.
		if id, err := antigravity.ConversationFromEnv(env); joining && err == nil {
			return id, nil
		}
		return "", nil
	}
	return "", errNoAgent
}

func (h *handler) candidates(ctx context.Context, p sessionParams) ([]Candidate, error) {
	socket, err := h.towerSocket(ctx, p.ControllerID, p.TmuxSocket)
	if err != nil {
		return nil, err
	}
	list, serverKey, err := scanCandidates(ctx, socket)
	if err != nil {
		return nil, err
	}
	for i := range list {
		c := &list[i]
		if _, ref, found, err := h.d.svc.ActiveByPane(ctx, serverKey, c.ID); err == nil && found {
			c.JoinedSessionID = ref.SessionID
		}
	}
	return list, nil
}

func scanCandidates(ctx context.Context, socket string) ([]Candidate, string, error) {
	client := tmux.Client{Socket: socket}
	server, err := client.Server(ctx)
	if err != nil {
		return nil, "", err
	}
	table, err := proc.Snapshot(ctx)
	if err != nil {
		return nil, "", err
	}
	panes, err := client.Panes(ctx, table)
	if err != nil {
		return nil, "", err
	}
	list := make([]Candidate, 0, len(panes))
	serverKey := server.Key()
	for _, pane := range panes {
		c := Candidate{Pane: pane}
		if agent, ok, err := tmux.Detect(table, pane); err != nil {
			c.Problem = err.Error()
		} else if ok {
			c.Provider, c.AgentPID = agent.Provider, agent.Process.PID
			binding := paneBinding(serverKey, pane, agent)
			c.Binding = &binding
		}
		list = append(list, c)
	}
	return list, serverKey, nil
}

// discoverAgents lists supported agents on one tmux server independently of tower membership.
func (h *handler) discoverAgents(ctx context.Context, socket string) ([]Candidate, error) {
	if socket == "" {
		return nil, fmt.Errorf("%w: tmux socket is required", controller.ErrInvalid)
	}
	candidates, _, err := scanCandidates(ctx, socket)
	if err != nil {
		return nil, err
	}
	members, err := h.d.svc.ActiveMembers(ctx)
	if err != nil {
		return nil, err
	}
	joined := make(map[controller.Binding]controller.Member, len(members))
	for _, member := range members {
		binding := member.Binding
		binding.NativeConversationID = ""
		joined[binding] = member
	}
	list := make([]Candidate, 0, len(candidates))
	seen := map[string]bool{}
	statusCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	for _, c := range candidates {
		if c.Binding == nil || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		if member := joined[*c.Binding]; member.Provider == string(c.Provider) {
			c.JoinedSessionID = member.Ref.SessionID
		} else if c.Provider == tmux.Claude && statusCtx.Err() == nil {
			agent := proc.Process{PID: c.AgentPID, Started: c.Binding.AgentStarted}
			if identity, err := claude.ReadIdentity(statusCtx, h.d.claudeRoot(), agent, c.CWD); err == nil {
				switch identity.Status {
				case "busy", "idle", "waiting":
					c.Status = identity.Status
				}
			}
		}
		list = append(list, c)
	}
	return list, nil
}

// attach invites the pane, or rejoins an excluded session, after checking that no live membership owns the pane.
func (h *handler) attach(ctx context.Context, p sessionParams, joining bool) (controller.SessionRef, error) {
	socket, err := h.towerSocket(ctx, p.ControllerID, p.TmuxSocket)
	if err != nil {
		return controller.SessionRef{}, err
	}
	if joining && p.PaneID == "" {
		// A CLI may drop TMUX_PANE from its commands (seen around Antigravity 1.5.16): find the pane whose agent the caller runs below.
		if p.PaneID, err = paneOfCaller(ctx, socket); err != nil {
			return controller.SessionRef{}, err
		}
	}
	bound, err := bindPane(ctx, socket, p.PaneID)
	if err != nil {
		return controller.SessionRef{}, err
	}
	if p.ExpectedBinding != nil && *p.ExpectedBinding != bound.binding {
		return controller.SessionRef{}, codedError{code: "binding_changed", err: controller.ErrBindingChanged}
	}
	if joining {
		peer, ok := transport.PeerFrom(ctx)
		if !ok || !bound.table.IsDescendant(peer.PID, bound.agent.Process) {
			return controller.SessionRef{}, errNotInsideAgent
		}
	}
	if err := h.requireLogin(ctx, string(bound.agent.Provider)); err != nil {
		return controller.SessionRef{}, err
	}
	native, err := h.nativeID(ctx, bound, p.NativeEnv, joining)
	if err != nil {
		return controller.SessionRef{}, err
	}
	bound.binding.NativeConversationID = native
	owner, existing, found, err := h.d.svc.ActiveByPane(ctx, bound.binding.TmuxServer, bound.pane.ID)
	if err != nil {
		return controller.SessionRef{}, err
	}
	if found {
		recorded, err := h.d.svc.RecordedBinding(ctx, existing)
		if err == nil && owner == p.ControllerID && recorded == bound.binding && h.aliasOf(ctx, owner, existing.SessionID) == p.Alias {
			return existing, nil // the same request again
		}
		return controller.SessionRef{}, codedError{code: "pane_taken",
			err: fmt.Errorf("pane %s is bound to session %s; exclude it first", bound.pane.ID, existing.SessionID)}
	}
	var ref controller.SessionRef
	if p.SessionID != "" {
		ref, err = h.d.svc.Rejoin(ctx, p.ControllerID, p.SessionID, bound.binding)
	} else {
		ref, err = h.d.svc.Invite(ctx, p.ControllerID, p.Alias, string(bound.agent.Provider), bound.binding)
	}
	if err != nil {
		return controller.SessionRef{}, err
	}
	return ref, h.d.svc.SetProjectRoot(ctx, ref.SessionID, bound.pane.CWD)
}

// attachWithPairing invites or joins and, when the conversation is still unknown, issues a pairing code.
func (h *handler) attachWithPairing(ctx context.Context, p sessionParams, joining bool) (AttachResult, error) {
	if joining && p.Code != "" {
		return h.claim(ctx, p)
	}
	ref, err := h.attach(ctx, p, joining)
	if err != nil {
		return AttachResult{}, err
	}
	result := AttachResult{SessionRef: ref}
	binding, err := h.d.svc.RecordedBinding(ctx, ref)
	if err != nil {
		return result, err
	}
	if binding.NativeConversationID == "" {
		if result.PairingCode, err = h.d.svc.IssuePairing(ctx, p.ControllerID, ref); err != nil {
			return result, err
		}
	}
	return result, nil
}

// claim records the conversation a command in the CLI names for a pairing code. The observer confirms it.
func (h *handler) claim(ctx context.Context, p sessionParams) (AttachResult, error) {
	native := ""
	if id, err := codex.ThreadFromEnv(p.NativeEnv); err == nil {
		native = id
	} else if id, err := antigravity.ConversationFromEnv(p.NativeEnv); err == nil {
		native = id
	}
	if native == "" {
		return AttachResult{}, codedError{code: "identity", err: errors.New("no conversation ID from the CLI: run the join inside the agent CLI")}
	}
	pairing, err := h.d.svc.ClaimPairing(ctx, p.Code, native)
	if err != nil {
		return AttachResult{}, codedError{code: "pairing", err: err}
	}
	if pairing.Provider == string(tmux.Codex) {
		if _, err := codex.ThreadFromEnv(p.NativeEnv); err != nil {
			return AttachResult{}, codedError{code: "identity", err: err}
		}
	}
	return AttachResult{SessionRef: pairing.Ref, Pending: true}, nil
}

func (h *handler) aliasOf(ctx context.Context, controllerID, sessionID string) string {
	towers, err := h.d.svc.Towers(ctx)
	if err != nil {
		return ""
	}
	for _, t := range towers {
		if t.ID != controllerID {
			continue
		}
		for _, s := range t.Sessions {
			if s.SessionID == sessionID {
				return s.Alias
			}
		}
	}
	return ""
}

// paneOfCaller finds the single pane of the server whose agent CLI the requesting process runs below.
func paneOfCaller(ctx context.Context, socket string) (string, error) {
	peer, ok := transport.PeerFrom(ctx)
	if !ok {
		return "", errNotInsideAgent
	}
	table, err := proc.Snapshot(ctx)
	if err != nil {
		return "", err
	}
	panes, err := tmux.Client{Socket: socket}.Panes(ctx, table)
	if err != nil {
		return "", err
	}
	found := ""
	for _, pane := range panes {
		agent, ok, err := tmux.Detect(table, pane)
		if err != nil || !ok || !table.IsDescendant(peer.PID, agent.Process) {
			continue
		}
		if found != "" {
			return "", errNotInsideAgent
		}
		found = pane.ID
	}
	if found == "" {
		return "", errNotInsideAgent
	}
	return found, nil
}

// requireLogin refuses a provider whose CLI reports it is logged out or not installed (RQ-43). An unknown state is
// allowed: it is shown, and delivery has its own checks.
func (h *handler) requireLogin(ctx context.Context, provider string) error {
	checker, ok := h.d.Adapters[provider].(providers.LoginChecker)
	if !ok {
		return nil
	}
	if state, detail := checker.Login(ctx); state == providers.NotLoggedIn || state == providers.NotInstalled {
		return codedError{code: string(state), err: errors.New(detail)}
	}
	return nil
}
