package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/proc"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/providers/lines"
	"github.com/superlucky84/wmux/internal/tmux"
)

// observe makes one pass over active memberships: it notices an agent CLI that is gone and applies the new records
// of providers that can be read. It reports whether anything was recorded.
func (d *Daemon) observe(ctx context.Context) (bool, error) {
	changed, err := d.settlePairings(ctx)
	if err != nil {
		return changed, err
	}
	members, err := d.svc.ActiveMembers(ctx)
	if err != nil {
		return changed, err
	}
	for _, m := range members {
		did, err := d.observeMember(ctx, m)
		if errors.Is(err, controller.ErrStaleMembership) {
			continue // the membership ended during this pass (exclude, resume or restart): nothing more to record for it
		}
		if err != nil {
			return changed, err
		}
		changed = changed || did
	}
	return changed, nil
}

// observeMember records what changed for one active membership.
func (d *Daemon) observeMember(ctx context.Context, m controller.Member) (bool, error) {
	if m.Binding.AgentPID > 0 {
		// Only a process known to be gone (or replaced) ends the session: a failed ps says nothing, and recording
		// "gone" from it would also hide the real exit later (the same source event ID is applied once).
		started, found, err := proc.StartTime(ctx, m.Binding.AgentPID)
		if err == nil && (!found || started != m.Binding.AgentStarted) {
			return d.svc.RecordObservation(ctx, m.ControllerID, controller.Observation{Ref: m.Ref,
				SourceEventID: "agent-gone:" + m.Binding.AgentStarted, Activity: controller.ActivityExited,
				Body: []byte(fmt.Sprintf("agent %d started %s is gone", m.Binding.AgentPID, m.Binding.AgentStarted))})
		}
		if err != nil {
			return false, nil // look again on the next pass
		}
	}
	switch m.Provider {
	case "claude":
		if adapter, ok := d.Adapters["claude"].(*claude.Adapter); ok {
			return d.observeClaude(ctx, adapter, m)
		}
	case "codex":
		if adapter, ok := d.Adapters["codex"].(*codex.Adapter); ok {
			return d.observeCodex(ctx, adapter, m)
		}
	}
	return false, nil
}

func (d *Daemon) observeCodex(ctx context.Context, a *codex.Adapter, m controller.Member) (bool, error) {
	thread := m.Binding.NativeConversationID
	if thread == "" {
		return false, nil
	}
	events, next, err := a.EventsFrom(thread, m.Cursor)
	svc, cid, ref := d.svc, m.ControllerID, m.Ref
	changed := false
	record := func(source string, activity controller.Activity, task string, newInput bool) error {
		applied, err := svc.RecordObservation(ctx, cid, controller.Observation{Ref: ref, SourceEventID: source, Activity: activity,
			TaskRunID: task, Body: []byte(source + "|" + string(activity)), NewInput: newInput})
		changed = changed || applied
		return err
	}
	if errors.Is(err, lines.ErrRewound) {
		return d.rewound(ctx, m, "codex", next, record)
	}
	if err != nil {
		return false, nil // no rollout yet: nothing to observe
	}
	if m.Cursor == "" {
		// First look after the join: record the current state; earlier turns are history, not new work.
		state, err := a.State(thread)
		if err != nil {
			return false, nil
		}
		activity := controller.ActivityIdle
		switch {
		case state.Waiting && state.Input:
			activity = controller.ActivityWaitingInput
		case state.Waiting:
			activity = controller.ActivityWaitingPermission
		case state.Working || !state.Seen:
			activity = controller.ActivityWorking
			if !state.Seen {
				activity = controller.ActivityUnknown
			}
		}
		if err := record("codex:join:"+next, activity, "", false); err != nil {
			return changed, err
		}
	}
	taskFor := func(turn string) (string, error) {
		if turn == "" {
			return "", nil
		}
		id, found, err := svc.TaskByNativeTurn(ctx, ref, turn)
		if err != nil || found {
			return id, err
		}
		return svc.StartTask(ctx, cid, ref, turn)
	}
	for _, e := range events {
		source := fmt.Sprintf("codex:%d", e.Offset)
		switch e.Kind {
		case codex.TurnStarted:
			task, err := taskFor(e.TurnID)
			if err != nil {
				return changed, err
			}
			if err := record(source, controller.ActivityWorking, task, false); err != nil {
				return changed, err
			}
		case codex.UserInput:
			task, err := taskFor(e.TurnID)
			if err != nil {
				return changed, err
			}
			ours, err := d.markStarted(ctx, m, e.ClientID, task)
			if err != nil {
				return changed, err
			}
			// Input that is not one of wmux's deliveries was typed in the CLI: a new observation generation.
			if err := record(source, controller.ActivityWorking, task, !ours); err != nil {
				return changed, err
			}
		case codex.Waiting:
			task, err := taskFor(e.TurnID)
			if err != nil {
				return changed, err
			}
			activity := controller.ActivityWaitingPermission
			if e.WaitInput {
				activity = controller.ActivityWaitingInput
			}
			if err := record(source, activity, task, false); err != nil {
				return changed, err
			}
		case codex.TurnCompleted:
			task, err := taskFor(e.TurnID)
			if err != nil {
				return changed, err
			}
			if e.Failed != "" {
				// A failed turn (usage limit, provider error) is not a response: no snapshot, and the task needs a look.
				if err := record(source, controller.ActivityError, task, false); err != nil {
					return changed, err
				}
				continue
			}
			if task != "" && e.HasReply {
				_, err := svc.CaptureReply(ctx, cid, task, controller.Reply{ID: "codex:" + e.TurnID, NativeTurnID: e.TurnID, Content: e.Reply})
				if err != nil && !errors.Is(err, controller.ErrTransition) {
					return changed, err
				}
			}
			if err := record(source, controller.ActivityIdle, "", false); err != nil {
				return changed, err
			}
		}
	}
	if next != m.Cursor {
		if err := svc.SetObserveCursor(ctx, cid, ref, next); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// markStarted links a user message carrying one of this membership's accepted attempts to the task it started.
func (d *Daemon) markStarted(ctx context.Context, m controller.Member, clientID, task string) (bool, error) {
	if clientID == "" || task == "" {
		return false, nil
	}
	attempts, err := d.svc.AcceptedAttempts(ctx, m.Ref)
	if err != nil {
		return false, err
	}
	for _, a := range attempts {
		if codex.ClientMessageID(a.AttemptID) == clientID {
			return true, d.svc.MarkStarted(ctx, m.ControllerID, a.InstructionID, task)
		}
	}
	return false, nil
}

// settlePairings confirms pairing claims from the provider's own record, or drops them when the record contradicts
// them or the code expired unconfirmed.
func (d *Daemon) settlePairings(ctx context.Context) (bool, error) {
	pending, err := d.svc.PendingPairings(ctx)
	if err != nil {
		return false, err
	}
	changed := false
	// A claim whose membership ended, or that changed, during this pass is left alone.
	settle := func(p controller.Pairing, confirmed bool, reason string) error {
		err := d.svc.SettlePairing(ctx, p, confirmed, reason)
		if errors.Is(err, controller.ErrStaleMembership) || errors.Is(err, controller.ErrPairing) {
			return nil
		}
		changed = changed || err == nil
		return err
	}
	for _, p := range pending {
		adapter, ok := d.Adapters["codex"].(*codex.Adapter)
		if p.Provider != "codex" || !ok {
			continue
		}
		cwd, err := paneCWD(ctx, p.Binding)
		if err != nil {
			if err := settle(p, false, "pane not readable: "+err.Error()); err != nil {
				return changed, err
			}
			continue
		}
		err = codex.VerifyPairing(adapter.Home, p.Claim, p.Code, cwd, p.Issued)
		switch {
		case err == nil:
			if err := settle(p, true, "pairing command found in the thread record"); err != nil {
				return changed, err
			}
		case errors.Is(err, codex.ErrNotYet) && time.Since(p.Issued) < controller.PairingTTL+time.Minute:
			// The command record is written when the command ends; look again on the next pass.
		default:
			if err := settle(p, false, err.Error()); err != nil {
				return changed, err
			}
		}
	}
	return changed, nil
}

// paneCWD reads the working directory of the bound pane from the server recorded in the binding.
func paneCWD(ctx context.Context, b controller.Binding) (string, error) {
	socket := strings.SplitN(b.TmuxServer, "|", 2)[0]
	pane, err := tmux.Client{Socket: socket}.Pane(ctx, b.PaneID)
	if err != nil {
		return "", err
	}
	return pane.CWD, nil
}

// observeClaude applies the registry status and new transcript records of a joined Claude Code session.
func (d *Daemon) observeClaude(ctx context.Context, a *claude.Adapter, m controller.Member) (bool, error) {
	session := m.Binding.NativeConversationID
	if session == "" {
		return false, nil
	}
	path, err := a.TranscriptPath(session)
	svc, cid, ref := d.svc, m.ControllerID, m.Ref
	changed := false
	record := func(source string, activity controller.Activity, task string, newInput bool) error {
		applied, err := svc.RecordObservation(ctx, cid, controller.Observation{Ref: ref, SourceEventID: source, Activity: activity,
			TaskRunID: task, Body: []byte(source + "|" + string(activity)), NewInput: newInput})
		changed = changed || applied
		return err
	}
	if status, at, err := a.Status(session); err == nil {
		activity := controller.ActivityUnknown
		switch status {
		case "idle":
			activity = controller.ActivityIdle
		case "busy":
			activity = controller.ActivityWorking
		}
		if err := record(fmt.Sprintf("claude-status:%s:%d", status, at), activity, "", false); err != nil {
			return changed, err
		}
	}
	if err != nil {
		return changed, nil // no transcript yet
	}
	offset := int64(-1)
	if stored, at, ok := codex.ParseCursor(m.Cursor); ok && stored == path {
		offset = at
	}
	if offset < 0 {
		// After the join: history is not new work.
		end, err := a.End(session)
		if err != nil {
			return changed, nil
		}
		return true, svc.SetObserveCursor(ctx, cid, ref, codex.Cursor(path, end))
	}
	records, end, err := a.Records(session, offset)
	if errors.Is(err, lines.ErrRewound) {
		at, endErr := a.End(session)
		if endErr != nil {
			return changed, nil
		}
		did, err := d.rewound(ctx, m, "claude", codex.Cursor(path, at), record)
		return changed || did, err
	}
	if err != nil {
		return changed, nil
	}
	for _, rec := range records {
		source := fmt.Sprintf("claude:%d", rec.Offset)
		switch {
		case rec.Type == "user" && (rec.Prompt || rec.PeerMessageID != ""):
			task, found, err := svc.TaskByNativeTurn(ctx, ref, rec.UUID)
			if err != nil {
				return changed, err
			}
			if !found {
				if task, err = svc.StartTask(ctx, cid, ref, rec.UUID); err != nil {
					return changed, err
				}
			}
			ours := false
			if rec.PeerMessageID != "" {
				attempts, err := svc.AcceptedAttempts(ctx, ref)
				if err != nil {
					return changed, err
				}
				for _, at := range attempts {
					if claude.MessageID(at.AttemptID) == rec.PeerMessageID {
						ours = true
						if err := svc.MarkStarted(ctx, cid, at.InstructionID, task); err != nil {
							return changed, err
						}
					}
				}
			}
			if err := record(source, controller.ActivityWorking, task, !ours); err != nil {
				return changed, err
			}
		case rec.Type == "assistant" && rec.StopReason == "end_turn":
			task, err := svc.LatestTask(ctx, ref)
			if err != nil {
				return changed, err
			}
			if task != "" && rec.Text != "" {
				_, err := svc.CaptureReply(ctx, cid, task, controller.Reply{ID: "claude:" + rec.UUID, NativeTurnID: rec.UUID, Content: rec.Text})
				if err != nil && !errors.Is(err, controller.ErrTransition) {
					return changed, err
				}
			}
			if err := record(source, controller.ActivityIdle, "", false); err != nil {
				return changed, err
			}
		}
	}
	if next := codex.Cursor(path, end); next != m.Cursor {
		if err := svc.SetObserveCursor(ctx, cid, ref, next); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// rewound handles a record file that became shorter than the stored position (replaced or cut): nothing after the old
// position can be trusted, so the activity becomes unknown (no delivery until a fresh idle is seen) and observation
// continues from the new end without replaying it.
func (d *Daemon) rewound(ctx context.Context, m controller.Member, provider, next string,
	record func(string, controller.Activity, string, bool) error) (bool, error) {
	if err := record(provider+":rewound:"+next, controller.ActivityUnknown, "", false); err != nil {
		return false, err
	}
	return true, d.svc.SetObserveCursor(ctx, m.ControllerID, m.Ref, next)
}
