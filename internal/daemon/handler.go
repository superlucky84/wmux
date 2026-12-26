package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/templates"
	"github.com/superlucky84/wmux/internal/tmux"
	"github.com/superlucky84/wmux/internal/transport"
)

type handler struct{ d *Daemon }

// Status describes the daemon itself; it is part of every snapshot.
type Status struct {
	Version  string                                                `json:"version"`
	Main     string                                                `json:"main"`
	Adapters map[string]map[providers.Capability]providers.Support `json:"adapters"`
	Recovery controller.RecoveryReport                             `json:"recovery"`
}

// SnapshotView is the snapshot sent to clients.
type SnapshotView struct {
	controller.Snapshot
	Daemon Status `json:"daemon"`
}

func (h *handler) status() Status {
	s := Status{Version: h.d.Version, Main: h.d.Main(), Adapters: map[string]map[providers.Capability]providers.Support{},
		Recovery: h.d.recovery}
	names := make([]string, 0, len(h.d.Adapters))
	for name := range h.d.Adapters {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if described, ok := h.d.Adapters[name].(providers.Described); ok {
			s.Adapters[name] = described.Capabilities()
		} else {
			s.Adapters[name] = map[providers.Capability]providers.Support{}
		}
	}
	return s
}

// annotate fills what the screen shows beside an instruction's state: why it waits, or that a mid-turn handoff is held
// by the CLI for its next turn (an unknown outcome that settles on its own, not a lost delivery).
func (h *handler) annotate(ctx context.Context, in *controller.Instruction) {
	in.WaitReason = h.d.WaitReason(in.ID)
	if in.State != "delivery_unknown" {
		return
	}
	if list, err := h.d.svc.Attempts(ctx, in.ControllerID, in.ID); err == nil && len(list) > 0 && list[len(list)-1].Reason == providers.HeldReason {
		in.WaitReason = providers.HeldReason
	}
}

func (h *handler) snapshot(ctx context.Context) (SnapshotView, error) {
	snap, err := h.d.svc.Snapshot(ctx)
	if err != nil {
		return SnapshotView{}, err
	}
	h.d.enrichTowersGit(snap.Towers)
	for i := range snap.Instructions {
		h.annotate(ctx, &snap.Instructions[i])
	}
	return SnapshotView{Snapshot: snap, Daemon: h.status()}, nil
}

// Hello resumes after LastSeq when every later event is still stored; otherwise the client gets a snapshot.
func (h *handler) Hello(ctx context.Context, hello transport.Hello) (transport.HelloResult, error) {
	view, err := h.snapshot(ctx)
	if err != nil {
		return transport.HelloResult{}, err
	}
	if hello.LastSeq > 0 && hello.LastSeq <= view.Seq {
		next, err := h.d.svc.EventsAfter(ctx, hello.LastSeq, 1)
		if err != nil {
			return transport.HelloResult{}, err
		}
		if len(next) == 0 || next[0].Seq == hello.LastSeq+1 {
			return transport.HelloResult{Mode: "resume", Seq: hello.LastSeq, Version: h.d.Version}, nil
		}
	}
	data, err := json.Marshal(view)
	if err != nil {
		return transport.HelloResult{}, err
	}
	return transport.HelloResult{Mode: "snapshot", Seq: view.Seq, Snapshot: data, Version: h.d.Version}, nil
}

func (h *handler) EventsAfter(ctx context.Context, after int64, limit int) ([]transport.EventData, error) {
	events, err := h.d.svc.EventsAfter(ctx, after, limit)
	if err != nil {
		return nil, err
	}
	out := make([]transport.EventData, len(events))
	for i, e := range events {
		data, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		out[i] = transport.EventData{Seq: e.Seq, Body: data}
	}
	return out, nil
}

type towerParams struct {
	ControllerID string `json:"controller_id"`
}

type instructionParams struct {
	ControllerID    string                   `json:"controller_id"`
	Target          controller.SessionRef    `json:"target"`
	Condition       controller.ConditionKind `json:"condition"`
	SourceTaskRunID string                   `json:"source_task_run_id"`
	// SourceSession names "the current task of this membership" when the client does not know task IDs (rules).
	SourceSession   controller.SessionRef `json:"source_session"`
	MaterialReplyID string                `json:"material_reply_id"`
	Body            string                `json:"body"`
}

type changeParams struct {
	ControllerID  string                `json:"controller_id"`
	InstructionID string                `json:"instruction_id"`
	Revision      int                   `json:"revision"`
	Body          string                `json:"body"`
	Index         int                   `json:"index"`
	Resolution    controller.Resolution `json:"resolution"`
	// ReplyID is the reply the user saw in the promote preview (instruction.promote_handoff).
	ReplyID string `json:"reply_id"`
}

func (h *handler) Call(ctx context.Context, method string, params json.RawMessage) (any, error) {
	result, err := h.call(ctx, method, params)
	return result, coded(err)
}

func (h *handler) call(ctx context.Context, method string, params json.RawMessage) (any, error) {
	svc := h.d.svc
	switch method {
	case "snapshot":
		return h.snapshot(ctx)
	case "daemon.status":
		return h.status(), nil
	case "notify.get":
		return h.d.getNotifySettings()
	case "notify.set":
		var p NotifySettings
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return h.d.setNotifySettings(p)
	case "template.list":
		var p templateListParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return templates.List(h.d.Home, p.ProjectDir)
	case "template.get":
		var p templateGetParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return templates.Get(h.d.Home, p.ProjectDir, p.Name)
	case "template.propose":
		var p templateRunParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return h.templatePropose(ctx, p)
	case "template.launch_sessions":
		var p templateRunParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return h.templateLaunchSessions(ctx, p)
	case "tower.create":
		var p controller.Controller
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if err := h.d.checkMain(ctx, p.MainProvider, p.MainModel); err != nil {
			return nil, err
		}
		return svc.CreateController(ctx, p)
	case "models.list":
		var p struct {
			Provider string `json:"provider"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return h.d.models(ctx, p.Provider)
	case "main.ask", "main.confirm", "main.reject", "main.history", "main.proposal":
		var p struct {
			towerParams
			Text       string                      `json:"text"`
			ProposalID string                      `json:"proposal_id"`
			Limit      int                         `json:"limit"`
			Actions    []controller.ActionOverride `json:"actions,omitempty"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		switch method {
		case "main.ask":
			return h.ask(ctx, p.ControllerID, p.Text)
		case "main.confirm":
			ids, err := h.confirm(ctx, p.ControllerID, p.ProposalID, p.Actions)
			return map[string]any{"instructions": ids}, err
		case "main.reject":
			if err := svc.RejectProposal(ctx, p.ControllerID, p.ProposalID, "user declined"); err != nil {
				return nil, err
			}
			_, err := svc.AddMainMessage(ctx, p.ControllerID, "system", "제안을 취소했습니다.", p.ProposalID)
			return struct{}{}, err
		case "main.proposal":
			return svc.ProposalOf(ctx, p.ControllerID, p.ProposalID)
		default:
			messages, err := svc.MainHistory(ctx, p.ControllerID, p.Limit)
			if err != nil {
				return nil, err
			}
			h.d.main.mu.Lock()
			busy := h.d.main.busy[p.ControllerID]
			h.d.main.mu.Unlock()
			return map[string]any{"messages": messages, "busy": busy}, nil
		}
	case "instruction.source", "instruction.rebind", "instruction.confirm_source":
		var p struct {
			towerParams
			Rule controller.RuleSelection `json:"rule"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		switch method {
		case "instruction.source":
			return svc.RuleReply(ctx, p.ControllerID, p.Rule)
		case "instruction.rebind":
			return struct{}{}, svc.Rebind(ctx, p.ControllerID, p.Rule)
		default:
			return struct{}{}, svc.Complete(ctx, p.ControllerID, p.Rule.Source, controller.Completion{Basis: controller.BasisUserConfirmation, ReplyID: p.Rule.Reply, Rule: &p.Rule})
		}
	case "task.confirm":
		var p struct {
			towerParams
			TaskRunID string `json:"task_run_id"`
			ReplyID   string `json:"reply_id"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return struct{}{}, svc.Complete(ctx, p.ControllerID, p.TaskRunID, controller.Completion{Basis: controller.BasisUserConfirmation, ReplyID: p.ReplyID})
	case "instruction.attempts":
		var p struct {
			towerParams
			InstructionID string `json:"instruction_id"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return svc.Attempts(ctx, p.ControllerID, p.InstructionID)
	case "tower.list":
		towers, err := svc.Towers(ctx)
		if err != nil {
			return nil, err
		}
		h.d.enrichTowersGit(towers)
		return towers, nil
	case "tower.sort":
		var p struct {
			towerParams
			SessionSort controller.SessionSort `json:"session_sort"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if err := svc.SetSessionSort(ctx, p.ControllerID, p.SessionSort); err != nil {
			return nil, err
		}
		return map[string]any{"session_sort": p.SessionSort}, nil
	case "tower.set_main":
		var p struct {
			towerParams
			MainProvider string `json:"main_provider"`
			MainModel    string `json:"main_model"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if err := h.d.checkMain(ctx, p.MainProvider, p.MainModel); err != nil {
			return nil, err
		}
		if err := svc.SetMain(ctx, p.ControllerID, p.MainProvider, p.MainModel); err != nil {
			return nil, err
		}
		return map[string]any{"main_provider": p.MainProvider, "main_model": p.MainModel}, nil
	case "tower.delete":
		var p towerParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		excluded, err := svc.DeleteController(ctx, p.ControllerID)
		if err != nil {
			return nil, err
		}
		store.Drafts(h.d.Home).Delete(p.ControllerID)
		return map[string]any{"deleted": true, "excluded_sessions": excluded}, nil
	case "main.read_replies":
		var p struct {
			towerParams
			Enabled bool `json:"enabled"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return map[string]any{"enabled": p.Enabled}, svc.SetMainReadReplies(ctx, p.ControllerID, p.Enabled)
	case "automation.pause", "automation.resume":
		var p struct {
			towerParams
			Reason string `json:"reason"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return struct{}{}, svc.SetAutomationPaused(ctx, p.ControllerID, method == "automation.pause", p.Reason)
	case "automation.auto_complete":
		var p struct {
			towerParams
			Enabled  bool `json:"enabled"`
			AfterSec int  `json:"after_sec"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		effective, err := svc.SetAutoComplete(ctx, p.ControllerID, p.Enabled, p.AfterSec)
		return map[string]any{"enabled": p.Enabled, "after_sec": effective}, err
	case "relay.status":
		var p struct {
			towerParams
			Limit int `json:"limit"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return svc.RelayStatus(ctx, p.ControllerID, p.Limit)
	case "relay.config":
		var p struct {
			towerParams
			controller.RelayConfigPatch
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return svc.ConfigureRelay(ctx, p.ControllerID, p.RelayConfigPatch)
	case "relay.reset":
		var p towerParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return map[string]any{"reset": true}, svc.ResetRelay(ctx, p.ControllerID)
	case "agent.receive":
		return h.receive(ctx, params)
	case "agent.peers", "agent.tell", "agent.inbox", "agent.handoff", "agent.report":
		var p struct {
			InstructionID string            `json:"instruction_id"`
			To            string            `json:"to"`
			Body          string            `json:"body"`
			NativeEnv     map[string]string `json:"native_env"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		tower, from, err := h.agentCaller(ctx, p.NativeEnv)
		if err != nil {
			return nil, err
		}
		switch method {
		case "agent.peers":
			return svc.Peers(ctx, tower, from)
		case "agent.handoff", "agent.report":
			if method == "agent.handoff" && p.InstructionID == "" {
				return svc.Handoff(ctx, tower, from, p.To, p.Body)
			}
			return svc.Advance(ctx, tower, from, p.InstructionID, p.Body, method == "agent.report")
		case "agent.tell":
			return svc.Tell(ctx, tower, from, p.To, p.Body)
		default:
			return svc.Inbox(ctx, tower, from)
		}
	case "sharing.limit", "sharing.reset":
		var p struct {
			towerParams
			Limit int `json:"limit"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if method == "sharing.limit" {
			return struct{}{}, svc.SetAutonomyLimit(ctx, p.ControllerID, p.Limit)
		}
		n, err := svc.ResetConversations(ctx, p.ControllerID)
		return map[string]int{"conversations": n}, err
	case "sharing.set":
		var p struct {
			towerParams
			Enabled bool `json:"enabled"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		n, err := svc.SetSharing(ctx, p.ControllerID, p.Enabled)
		return map[string]int{"cancelled_autonomous": n}, err
	case "instruction.direct", "instruction.rule", "instruction.relay":
		var p instructionParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if method == "instruction.rule" && p.SourceTaskRunID == "" && p.SourceSession.SessionID != "" {
			if err := svc.Verify(ctx, p.ControllerID, p.SourceSession, nil); err != nil {
				return nil, err
			}
			latest, err := svc.LatestTask(ctx, p.SourceSession)
			if err != nil {
				return nil, err
			}
			if latest == "" {
				return nil, fmt.Errorf("%w: the source session has no task yet", controller.ErrInvalid)
			}
			p.SourceTaskRunID = latest
		}
		request := controller.InstructionRequest{Target: p.Target, Condition: p.Condition, SourceTaskRunID: p.SourceTaskRunID,
			MaterialReplyID: p.MaterialReplyID, Body: p.Body}
		switch method {
		case "instruction.direct":
			request.Origin, request.Condition = controller.OriginUserDirect, controller.Immediate
		case "instruction.rule":
			request.Origin = controller.OriginUserRule
		case "instruction.relay":
			request.Origin, request.Condition = controller.OriginUserRelay, controller.Immediate
		}
		id, err := svc.Register(ctx, p.ControllerID, request)
		return map[string]string{"instruction_id": id}, err
	case "instruction.remind", "instruction.promote_preview", "instruction.promote_handoff", "instruction.edit", "instruction.cancel", "instruction.move", "instruction.retry", "instruction.resolve":
		var p changeParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		switch method {
		case "instruction.remind":
			return struct{}{}, svc.Remind(ctx, p.ControllerID, p.InstructionID)
		case "instruction.promote_preview":
			return svc.PreviewPromote(ctx, p.ControllerID, p.InstructionID)
		case "instruction.promote_handoff":
			return svc.PromoteReply(ctx, p.ControllerID, p.InstructionID, p.ReplyID)
		case "instruction.edit":
			revision, err := svc.Edit(ctx, p.ControllerID, p.InstructionID, p.Revision, p.Body)
			return map[string]int{"revision": revision}, err
		case "instruction.cancel":
			return struct{}{}, svc.Cancel(ctx, p.ControllerID, p.InstructionID, p.Revision)
		case "instruction.move":
			return struct{}{}, svc.Move(ctx, p.ControllerID, p.InstructionID, p.Index)
		case "instruction.retry":
			return struct{}{}, svc.Retry(ctx, p.ControllerID, p.InstructionID, p.Revision)
		default:
			return struct{}{}, svc.ResolveUnknown(ctx, p.ControllerID, p.InstructionID, p.Resolution)
		}
	case "session.candidates", "session.invite", "session.join":
		var p sessionParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		switch method {
		case "session.candidates":
			return h.candidates(ctx, p)
		case "session.invite":
			return h.attach(ctx, p, false)
		default:
			return h.attach(ctx, p, true)
		}
	case "session.launch":
		var p launchParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return h.launch(ctx, p)
	case "session.resume", "session.restart":
		var p continueParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return h.continueSession(ctx, p, method == "session.restart")
	case "providers.status":
		return h.providerStatus(ctx), nil
	case "usage.get":
		var p usageParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return h.d.usage(ctx, p)
	case "session.locate", "session.preview":
		var p struct {
			towerParams
			Session controller.SessionRef `json:"session"`
			Lines   int                   `json:"lines"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if method == "session.locate" {
			return h.locate(ctx, p.ControllerID, p.Session)
		}
		return h.preview(ctx, p.ControllerID, p.Session, p.Lines)
	case "sessions.panes":
		return h.memberPanes(ctx)
	case "sessions.discover":
		var p struct {
			Socket string `json:"tmux_socket"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return h.discoverAgents(ctx, p.Socket)
	case "pane.locate":
		var p struct {
			Socket   string             `json:"tmux_socket"`
			Provider tmux.Provider      `json:"provider"`
			Binding  controller.Binding `json:"binding"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return locateAgent(ctx, p.Socket, p.Provider, p.Binding)
	case "replies.list":
		var p struct {
			towerParams
			SessionID string `json:"session_id"`
			Limit     int    `json:"limit"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return svc.RecentReplies(ctx, p.ControllerID, p.SessionID, p.Limit)
	case "events.recent":
		var p struct {
			towerParams
			Limit int `json:"limit"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return svc.TowerEvents(ctx, p.ControllerID, p.Limit)
	case "session.refresh":
		var p struct {
			towerParams
			SessionID string `json:"session_id"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		n, err := h.d.RefreshSessions(ctx, p.ControllerID, p.SessionID)
		return map[string]int{"refreshed": n}, err
	case "session.seen":
		var p struct {
			towerParams
			SessionID string `json:"session_id"`
			ReplyID   string `json:"reply_id"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return struct{}{}, svc.MarkSessionSeen(ctx, p.ControllerID, p.SessionID, p.ReplyID)
	case "session.rename":
		var p struct {
			towerParams
			SessionID string `json:"session_id"`
			Alias     string `json:"alias"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		oldAlias, err := svc.RenameSession(ctx, p.ControllerID, p.SessionID, p.Alias)
		if err != nil {
			return nil, err
		}
		return map[string]string{
			"session_id": p.SessionID,
			"old_alias":  oldAlias,
			"alias":      strings.TrimSpace(p.Alias),
		}, nil
	case "session.role":
		var p struct {
			towerParams
			SessionID string `json:"session_id"`
			Role      string `json:"role"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		alias, role, err := svc.SetSessionRole(ctx, p.ControllerID, p.SessionID, p.Role)
		if err != nil {
			return nil, err
		}
		return map[string]string{
			"session_id": p.SessionID,
			"alias":      alias,
			"role":       role,
		}, nil
	case "session.move":
		var p struct {
			towerParams
			SessionID string `json:"session_id"`
			Index     int    `json:"index"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		alias, index, err := svc.MoveSession(ctx, p.ControllerID, p.SessionID, p.Index)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"session_id": p.SessionID,
			"alias":      alias,
			"index":      index,
		}, nil
	case "session.exclude":
		var p struct {
			towerParams
			Session controller.SessionRef `json:"session"`
			Reason  string                `json:"reason"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		held, err := svc.Exclude(ctx, p.ControllerID, p.Session, p.Reason)
		return map[string]int{"held_instructions": held}, err
	case "session.remove":
		var p struct {
			towerParams
			SessionID    string                `json:"session_id"`
			Session      controller.SessionRef `json:"session"`
			ExcludeFirst bool                  `json:"exclude_first"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		sid := p.SessionID
		if sid == "" {
			sid = p.Session.SessionID
		}
		if p.ExcludeFirst && p.Session.SessionID != "" && p.Session.Epoch > 0 {
			if _, err := svc.Exclude(ctx, p.ControllerID, p.Session, "user"); err != nil {
				return nil, err
			}
		}
		if err := svc.RetireSession(ctx, p.ControllerID, sid); err != nil {
			return nil, err
		}
		return map[string]bool{"removed": true}, nil
	case "queue.list":
		var p struct {
			towerParams
			SessionID string `json:"session_id"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		list, err := svc.Queue(ctx, p.ControllerID, p.SessionID)
		for i := range list {
			h.annotate(ctx, &list[i])
		}
		return list, err
	case "instruction.send_now":
		// DC-48: the user's "send now" for a registered instruction at the revision the user saw.
		var p changeParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return map[string]bool{"confirmed": true}, svc.ConfirmNow(ctx, p.ControllerID, p.InstructionID, p.Revision)
	case "queue.waiting":
		// Why queued instructions of a tower are held back, for clients that refresh it (the tower screen).
		var p towerParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		list, err := svc.Queue(ctx, p.ControllerID, "")
		if err != nil {
			return nil, err
		}
		reasons := map[string]string{}
		for _, in := range list {
			if r := h.d.WaitReason(in.ID); r != "" {
				reasons[in.ID] = r
			}
		}
		return reasons, nil
	case "draft.save", "draft.load", "draft.delete":
		var p struct {
			towerParams
			Draft store.Draft `json:"draft"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if err := requireTower(ctx, svc, p.ControllerID); err != nil {
			return nil, err
		}
		drafts := store.Drafts(h.d.Home)
		switch method {
		case "draft.save":
			return struct{}{}, drafts.Save(p.ControllerID, p.Draft)
		case "draft.load":
			draft, found, err := drafts.Load(p.ControllerID)
			return map[string]any{"draft": draft, "found": found}, err
		default:
			return struct{}{}, drafts.Delete(p.ControllerID)
		}
	}
	return nil, codedError{code: "unknown_method", err: fmt.Errorf("unknown method %q", method)}
}

func requireTower(ctx context.Context, svc *controller.Service, id string) error {
	towers, err := svc.Towers(ctx)
	if err != nil {
		return err
	}
	for _, t := range towers {
		if t.ID == id {
			return nil
		}
	}
	return fmt.Errorf("%w: controller %q", controller.ErrNotFound, id)
}
