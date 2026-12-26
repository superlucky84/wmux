package daemon

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/proc"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/antigravity"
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
	if synced := d.syncTmuxSessionNames(ctx, members); synced {
		changed = true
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

// syncTmuxSessionNames refreshes cached tmux session names for active memberships in one batched query per tmux
// server so upgraded sessions and renamed tmux sessions stay accurately grouped when session_sort is "tmux".
func (d *Daemon) syncTmuxSessionNames(ctx context.Context, members []controller.Member) bool {
	if len(members) == 0 {
		return false
	}
	now := d.now()
	if !d.lastTmuxSync.IsZero() && now.Sub(d.lastTmuxSync) < 2*time.Second {
		return false
	}
	d.lastTmuxSync = now
	bySocket := map[string][]controller.Member{}
	for _, m := range members {
		if m.Binding.TmuxServer == "" || m.Binding.PaneID == "" {
			continue
		}
		socket := strings.SplitN(m.Binding.TmuxServer, "|", 2)[0]
		if socket == "" {
			continue
		}
		bySocket[socket] = append(bySocket[socket], m)
	}
	type paneMeta struct {
		pid     int
		session string
	}
	changed := false
	for socket, list := range bySocket {
		tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		out, err := tmux.Client{Socket: socket}.Run(tctx, "list-panes", "-a", "-F", "#{pane_id}\t#{pane_pid}\t#{session_name}")
		cancel()
		if err != nil {
			continue
		}
		panes := map[string]paneMeta{}
		for _, line := range strings.Split(strings.TrimRight(out, "\r\n"), "\n") {
			parts := strings.SplitN(line, "\t", 3)
			if len(parts) != 3 || parts[0] == "" || parts[2] == "" {
				continue
			}
			pid, err := strconv.Atoi(parts[1])
			if err != nil {
				continue
			}
			panes[parts[0]] = paneMeta{pid: pid, session: parts[2]}
		}
		for _, m := range list {
			meta, ok := panes[m.Binding.PaneID]
			if !ok || meta.session == "" {
				continue
			}
			if m.Binding.PanePID > 0 && meta.pid != m.Binding.PanePID {
				continue
			}
			if updated, err := d.svc.SetSessionTmuxName(ctx, m.ControllerID, m.Ref.SessionID, meta.session); err == nil && updated {
				changed = true
			}
		}
	}
	return changed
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
	case "antigravity":
		if adapter, ok := d.Adapters["antigravity"].(*antigravity.Adapter); ok {
			return d.observeAntigravity(ctx, adapter, m)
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
		// No rollout yet (a thread writes its record after the first turn): everything it later holds is new.
		return d.noRecordYet(ctx, m)
	}
	if m.Cursor == noRecordCursor {
		path, _, _ := codex.ParseCursor(next) // the rollout that just appeared: read it from the start
		if events, next, err = a.EventsFrom(thread, codex.Cursor(path, 0)); err != nil {
			return false, nil
		}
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
				d.observeLimitError(ref, e.Failed)
				if err := record(source, controller.ActivityError, task, false); err != nil {
					return changed, err
				}
				continue
			}
			if task != "" && e.HasReply {
				d.observeLimitBanner(ref, e.Reply)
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
	if err := d.codexApproval(ctx, a, m, next, record); err != nil {
		return changed, err
	}
	return changed, nil
}

// codexApproval shows an open Codex approval prompt as waiting_permission (DC-58). The rollout holds nothing while
// the prompt waits, so only a working session's screen is read, and a wait recorded from the screen ends (back to
// working) when the prompt is gone. Turn events from the rollout still win: they are recorded first, in the same pass.
func (d *Daemon) codexApproval(ctx context.Context, a *codex.Adapter, m controller.Member, next string,
	record func(source string, activity controller.Activity, task string, newInput bool) error) error {
	if a.Screen == nil {
		return nil
	}
	last, ok, err := d.svc.LatestObservation(ctx, m.Ref)
	if err != nil || !ok {
		return err
	}
	fromScreen := strings.HasPrefix(last.Source, codexApprovalSource)
	if last.Activity != controller.ActivityWorking && !(last.Activity == controller.ActivityWaitingPermission && fromScreen) {
		return nil
	}
	screen, err := a.Screen(ctx, providers.Target{SessionID: m.Ref.SessionID, Epoch: m.Ref.Epoch, NativeID: m.Binding.NativeConversationID})
	if err != nil {
		return nil // look again on the next pass
	}
	shown := codex.ApprovalShown(screen)
	// The latest observation's seq keeps each wait and its end distinct even when the rollout has not moved.
	tag := fmt.Sprintf("%s:%d", next, last.Seq)
	switch {
	case shown && last.Activity == controller.ActivityWorking:
		return record(codexApprovalSource+tag, controller.ActivityWaitingPermission, last.Task, false)
	case !shown && fromScreen:
		return record("codex:approval-done:"+tag, controller.ActivityWorking, last.Task, false)
	}
	return nil
}

const codexApprovalSource = "codex:approval:"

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
	recordRegistry := func(cursorOffset int64, sawPrompt bool) error {
		status, at, regErr := a.Status(session)
		if regErr != nil {
			return nil
		}
		source := fmt.Sprintf("claude-registry:%s:%d", status, at)
		activity := controller.ActivityUnknown
		switch status {
		case "idle", "shell":
			// "shell": the turn ended but a background shell it started is still running (prompt open).
			activity = controller.ActivityIdle
			// Reconcile stale working states after transcript lines have been consumed without flashing idle
			// on the same pass a fresh user prompt was just written before the registry flips to busy.
			if !sawPrompt && cursorOffset >= 0 {
				source += fmt.Sprintf(":%d", cursorOffset)
			}
		case "busy":
			activity = controller.ActivityWorking
		case "waiting":
			activity = controller.Activity(a.WaitingKind(session))
			// A prompt read later in this pass can supersede this observation. Recheck the
			// same wait after consuming it, even when the registry timestamp hasn't changed.
			if cursorOffset >= 0 {
				source += fmt.Sprintf(":%d:%s", cursorOffset, activity)
			}
		}
		return record(source, activity, "", false)
	}
	if err != nil {
		if regErr := recordRegistry(-1, false); regErr != nil {
			return changed, regErr
		}
		// No transcript yet (a new session writes it with its first message): everything it later holds is new.
		did, err := d.noRecordYet(ctx, m)
		return changed || did, err
	}
	offset := int64(-1)
	if stored, at, ok := codex.ParseCursor(m.Cursor); ok && stored == path {
		offset = at
	}
	if m.Cursor == noRecordCursor {
		offset = 0
	}
	if offset < 0 {
		// After the join: history is not new work.
		end, err := a.End(session)
		if err != nil {
			_ = recordRegistry(-1, false)
			return changed, nil
		}
		if err := recordRegistry(end, false); err != nil {
			return changed, err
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
		_ = recordRegistry(offset, false)
		return changed, nil
	}
	textByMsg := map[string]string{}
	sawPrompt := false
	for _, rec := range records {
		source := fmt.Sprintf("claude:%d", rec.Offset)
		if rec.Type == "assistant" && rec.Text != "" && rec.MessageID != "" {
			if prev := textByMsg[rec.MessageID]; prev != "" {
				textByMsg[rec.MessageID] = prev + "\n" + rec.Text
			} else {
				textByMsg[rec.MessageID] = rec.Text
			}
		}
		switch {
		case rec.Type == "user" && (rec.Prompt || rec.PeerMessageID != ""):
			sawPrompt = true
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
				// A handoff written mid-turn is recorded only when its own turn starts: settle it by its exact msg_id.
				unknown, err := svc.UnknownAttempts(ctx, ref)
				if err != nil {
					return changed, err
				}
				for _, at := range unknown {
					if claude.MessageID(at.AttemptID) == rec.PeerMessageID {
						if err := svc.SettleLateReceipt(ctx, cid, at, "claude-transcript:"+rec.UUID); err != nil {
							return changed, err
						}
					}
				}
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
			sawPrompt = false
			task, err := svc.LatestTask(ctx, ref)
			if err != nil {
				return changed, err
			}
			replyText := rec.Text
			if replyText == "" && rec.MessageID != "" {
				replyText = textByMsg[rec.MessageID]
			}
			if task != "" && replyText != "" {
				d.observeLimitBanner(ref, replyText)
				_, err := svc.CaptureReply(ctx, cid, task, controller.Reply{ID: "claude:" + rec.UUID, NativeTurnID: rec.UUID, Content: replyText})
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
	if err := recordRegistry(end, sawPrompt); err != nil {
		return changed, err
	}
	return changed, nil
}

// observeAntigravity applies new transcript.jsonl records (and optional in-memory ConversationService
// runState checks) once `wmux receive` or join has bound the conversation ID.
func (d *Daemon) observeAntigravity(ctx context.Context, a *antigravity.Adapter, m controller.Member) (bool, error) {
	svc, cid, ref := d.svc, m.ControllerID, m.Ref
	changed := false
	record := func(source string, activity controller.Activity, task string, newInput bool) error {
		applied, err := svc.RecordObservation(ctx, cid, controller.Observation{
			Ref: ref, SourceEventID: source, Activity: activity,
			TaskRunID: task, Body: []byte(source + "|" + string(activity)), NewInput: newInput,
		})
		changed = changed || applied
		return err
	}
	convID := m.ReceiveConversationID
	if convID == "" {
		convID = m.Binding.NativeConversationID
	}
	if convID == "" {
		// Before `wmux receive` binds the conversation ID, inspect the verified Antigravity pane's visible screen:
		// if a single local transcript uniquely matches the screen, bind it automatically so full reply capture
		// and task-completion tracking work immediately; otherwise report coarse screen activity.
		if m.Binding.PaneID == "" || m.Binding.TmuxServer == "" {
			return false, nil
		}
		socket, bound, _, err := d.verifyAntigravityPane(ctx, ref)
		if err != nil {
			return false, nil
		}
		screen, err := tmux.Client{Socket: socket}.Run(ctx, "capture-pane", "-p", "-J", "-t", bound.pane.ID)
		if err != nil {
			return false, nil
		}
		if matched, ok := a.MatchScreen(screen, d.boundAntigravityConversations(ctx, ref)); ok {
			if err := svc.BindNativeConversation(ctx, cid, ref, matched); err == nil {
				convID = matched
				changed = true
			}
		}
		if convID == "" {
			sum := sha1.Sum([]byte(strings.TrimSpace(screen)))
			tag := hex.EncodeToString(sum[:6])
			reason := antigravity.ScreenBusyReason(screen)
			activity := controller.ActivityIdle
			switch {
			case strings.Contains(reason, "권한"):
				activity = controller.ActivityWaitingPermission
			case reason != "":
				activity = controller.ActivityWorking
			}
			// Always record transitions (and fresh idle screens so targetReady advances),
			// but avoid spamming a new working row on every 500ms spinner tick.
			if activity == controller.ActivityIdle || d.agyScreenChanged(ref, activity) {
				if activity == controller.ActivityIdle {
					d.agyScreenChanged(ref, activity)
				}
				if err := record(fmt.Sprintf("antigravity-screen:%s:%s", activity, tag), activity, "", false); err != nil {
					return changed, err
				}
			}
			return changed, nil
		}
	}
	path, err := a.TranscriptPath(convID)
	if err != nil {
		did, err := d.noRecordYet(ctx, m)
		return changed || did, err
	}
	offset := int64(-1)
	if stored, at, ok := codex.ParseCursor(m.Cursor); ok && stored == path {
		offset = at
	}
	if m.Cursor == noRecordCursor {
		offset = 0
	}
	if offset < 0 {
		st, end, err := a.CurrentState(convID)
		if err != nil {
			return changed, nil
		}
		activity := controller.ActivityUnknown
		switch {
		case d.isAgyReceiveWaiting(ref) || st.ReceiveWait:
			activity = controller.ActivityIdle
		case st.WaitingInput:
			activity = controller.ActivityWaitingInput
		case st.Working:
			activity = controller.ActivityWorking
		case st.Seen:
			activity = controller.ActivityIdle
		}
		if !d.isAgyReceiveWaiting(ref) && !st.WaitingInput {
			if ep, ok := d.agyEndpoint(ref); ok {
				if runState, err := antigravity.QueryRunState(ctx, ep, convID); err == nil {
					switch runState {
					case "RUN_STATE_IDLE":
						activity = controller.ActivityIdle
					case "RUN_STATE_RUNNING":
						activity = controller.ActivityWorking
					}
				}
			}
		}
		next := codex.Cursor(path, end)
		// If a tmux-delivered instruction was already accepted while convID was unknown, link it to a task now
		// (and capture its reply if it already finished before this pass).
		if attempts, err := svc.AcceptedAttempts(ctx, ref); err == nil && len(attempts) > 0 {
			stepTurn := fmt.Sprintf("step:%d", st.LastStep)
			task, found, err := svc.TaskByNativeTurn(ctx, ref, stepTurn)
			if err == nil && !found {
				task, err = svc.StartTask(ctx, cid, ref, stepTurn)
			}
			if err == nil && task != "" {
				for _, at := range attempts {
					_ = svc.MarkStarted(ctx, cid, at.InstructionID, task)
				}
				if !st.Working && strings.TrimSpace(st.LastReply) != "" {
					replyText := st.LastReply
					if st.LastReplyTrun {
						replyText = antigravity.FullContent(path, st.LastReplyStep, replyText)
					}
					_, _ = svc.CaptureReply(ctx, cid, task, controller.Reply{
						ID:           fmt.Sprintf("antigravity:%s:%d", convID, st.LastReplyStep),
						NativeTurnID: fmt.Sprintf("step:%d", st.LastReplyStep),
						Content:      replyText,
					})
				}
			}
		}
		if err := record("antigravity:join:"+next, activity, "", false); err != nil {
			return changed, err
		}
		return true, svc.SetObserveCursor(ctx, cid, ref, next)
	}
	recs, end, err := a.Records(convID, offset)
	if errors.Is(err, lines.ErrRewound) {
		at, endErr := a.End(convID)
		if endErr != nil {
			return changed, nil
		}
		did, err := d.rewound(ctx, m, "antigravity", codex.Cursor(path, at), record)
		return changed || did, err
	}
	if err != nil {
		return changed, nil
	}
	ensureTask := func(turn string) (string, error) {
		id, found, err := svc.TaskByNativeTurn(ctx, ref, turn)
		if err != nil || found {
			return id, err
		}
		return svc.StartTask(ctx, cid, ref, turn)
	}
	sawWaitingInput := false
	for _, rec := range recs {
		source := fmt.Sprintf("antigravity:%d", rec.Offset)
		stepTurn := fmt.Sprintf("step:%d", rec.StepIndex)
		switch {
		case rec.Type == "USER_INPUT":
			d.markAgyReceiveWaiting(ref, false)
			task, err := ensureTask(stepTurn)
			if err != nil {
				return changed, err
			}
			ours := false
			if attempts, err := svc.AcceptedAttempts(ctx, ref); err == nil && len(attempts) > 0 {
				ours = true
				for _, at := range attempts {
					_ = svc.MarkStarted(ctx, cid, at.InstructionID, task)
				}
			}
			if err := record(source, controller.ActivityWorking, task, !ours); err != nil {
				return changed, err
			}
		case rec.Type == "PLANNER_RESPONSE" && rec.HasToolCalls:
			switch {
			case rec.AskQuestion:
				sawWaitingInput = true
				if err := record(source, controller.ActivityWaitingInput, "", false); err != nil {
					return changed, err
				}
			case rec.ReceiveTool && d.isAgyReceiveWaiting(ref):
				if err := record(source, controller.ActivityIdle, "", false); err != nil {
					return changed, err
				}
			case !rec.ReceiveTool:
				task, err := svc.LatestTask(ctx, ref)
				if err != nil {
					return changed, err
				}
				if task == "" {
					if task, err = ensureTask(stepTurn); err != nil {
						return changed, err
					}
				}
				if err := record(source, controller.ActivityWorking, task, false); err != nil {
					return changed, err
				}
			}
		case rec.IsFinalReply():
			d.markAgyReceiveWaiting(ref, false)
			replyText := rec.Content
			if rec.TruncatedContent {
				replyText = antigravity.FullContent(path, rec.StepIndex, replyText)
			}
			task, err := svc.LatestTask(ctx, ref)
			if err != nil {
				return changed, err
			}
			if task != "" && strings.TrimSpace(replyText) != "" {
				d.observeLimitBanner(ref, replyText)
				_, err := svc.CaptureReply(ctx, cid, task, controller.Reply{
					ID:           fmt.Sprintf("antigravity:%s:%d", convID, rec.StepIndex),
					NativeTurnID: stepTurn,
					Content:      replyText,
				})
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
	if d.isAgyReceiveWaiting(ref) {
		if err := record(fmt.Sprintf("antigravity:receive-wait:%d", end), controller.ActivityIdle, "", false); err != nil {
			return changed, err
		}
	} else if !sawWaitingInput {
		if ep, ok := d.agyEndpoint(ref); ok {
			if runState, err := antigravity.QueryRunState(ctx, ep, convID); err == nil && runState == "RUN_STATE_IDLE" {
				if err := record(fmt.Sprintf("antigravity-ls:idle:%d", end), controller.ActivityIdle, "", false); err != nil {
					return changed, err
				}
			}
		}
	}
	if err := d.agyApproval(ctx, m, codex.Cursor(path, end), record); err != nil {
		return changed, err
	}
	return changed, nil
}

// agyApproval shows an open Antigravity permission or trust prompt as waiting_permission (DC-62). While the prompt
// waits, the transcript holds only the pending tool call and the language server still says RUN_STATE_RUNNING, so
// like Codex (DC-58) only a working session's screen is read, and a wait read from the screen ends (back to working)
// when the prompt is gone. Transcript records are recorded first in the same pass, so they still win.
func (d *Daemon) agyApproval(ctx context.Context, m controller.Member, next string,
	record func(source string, activity controller.Activity, task string, newInput bool) error) error {
	last, ok, err := d.svc.LatestObservation(ctx, m.Ref)
	if err != nil || !ok {
		return err
	}
	fromScreen := strings.HasPrefix(last.Source, agyApprovalSource)
	if last.Activity != controller.ActivityWorking && !(last.Activity == controller.ActivityWaitingPermission && fromScreen) {
		return nil
	}
	if m.Binding.PaneID == "" || m.Binding.TmuxServer == "" {
		return nil
	}
	socket, bound, _, err := d.verifyAntigravityPane(ctx, m.Ref)
	if err != nil {
		return nil // look again on the next pass
	}
	screen, err := tmux.Client{Socket: socket}.Run(ctx, "capture-pane", "-p", "-J", "-t", bound.pane.ID)
	if err != nil {
		return nil
	}
	shown := antigravity.ApprovalShown(screen)
	// The latest observation's seq keeps each wait and its end distinct even when the transcript has not moved.
	tag := fmt.Sprintf("%s:%d", next, last.Seq)
	switch {
	case shown && last.Activity == controller.ActivityWorking:
		return record(agyApprovalSource+tag, controller.ActivityWaitingPermission, last.Task, false)
	case !shown && fromScreen:
		return record("antigravity:approval-done:"+tag, controller.ActivityWorking, last.Task, false)
	}
	return nil
}

const agyApprovalSource = "antigravity:approval:"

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

// noRecordCursor marks a membership whose CLI had written no record file when it was first observed: the file that
// appears later is read from its start, since nothing in it predates the join. Without it the first look at the new
// file would start at its end and skip the first delivered message and its reply (found in Phase 8 with a Claude
// session invited before its first message).
const noRecordCursor = "no-record-yet|0"

func (d *Daemon) noRecordYet(ctx context.Context, m controller.Member) (bool, error) {
	if m.Cursor != "" {
		return false, nil
	}
	return true, d.svc.SetObserveCursor(ctx, m.ControllerID, m.Ref, noRecordCursor)
}

// RefreshSessions immediately re-reads live provider state for active members of controllerID
// (or one session when sessionID != "") and records fresh observations so any stale activity reconciles.
func (d *Daemon) RefreshSessions(ctx context.Context, controllerID, sessionID string) (int, error) {
	members, err := d.svc.ActiveMembers(ctx)
	if err != nil {
		return 0, err
	}
	var targets []controller.Member
	for _, m := range members {
		if controllerID != "" && m.ControllerID != controllerID {
			continue
		}
		if sessionID != "" && m.Ref.SessionID != sessionID {
			continue
		}
		targets = append(targets, m)
	}
	refreshed := 0
	for _, m := range targets {
		if _, err := d.observeMember(ctx, m); errors.Is(err, controller.ErrStaleMembership) {
			continue
		}
		latest := m
		if updated, err := d.svc.ActiveMembers(ctx); err == nil {
			found := false
			for _, u := range updated {
				if u.Ref == m.Ref {
					latest = u
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		activity, ok := d.probeLiveActivity(ctx, latest)
		if !ok {
			continue
		}
		source := fmt.Sprintf("manual-refresh:%d:%s", time.Now().UnixNano(), activity)
		applied, err := d.svc.RecordObservation(ctx, latest.ControllerID, controller.Observation{
			Ref: latest.Ref, SourceEventID: source, Activity: activity,
			Body: []byte(source),
		})
		if err != nil {
			if errors.Is(err, controller.ErrStaleMembership) {
				continue
			}
			return refreshed, err
		}
		if applied {
			refreshed++
		}
	}
	if refreshed > 0 {
		d.Notify()
	}
	return refreshed, nil
}

func (d *Daemon) probeLiveActivity(ctx context.Context, m controller.Member) (controller.Activity, bool) {
	if m.Binding.AgentPID > 0 {
		started, found, err := proc.StartTime(ctx, m.Binding.AgentPID)
		if err == nil && (!found || started != m.Binding.AgentStarted) {
			return controller.ActivityExited, true
		}
	}
	switch m.Provider {
	case "claude":
		adapter, ok := d.Adapters["claude"].(*claude.Adapter)
		if !ok || m.Binding.NativeConversationID == "" {
			return "", false
		}
		status, _, err := adapter.Status(m.Binding.NativeConversationID)
		if err != nil {
			return "", false
		}
		switch status {
		case "idle", "shell": // shell: turn ended, a background shell still runs
			return controller.ActivityIdle, true
		case "busy":
			return controller.ActivityWorking, true
		case "waiting":
			return controller.Activity(adapter.WaitingKind(m.Binding.NativeConversationID)), true
		default:
			return controller.ActivityUnknown, true
		}
	case "codex":
		adapter, ok := d.Adapters["codex"].(*codex.Adapter)
		if !ok || m.Binding.NativeConversationID == "" {
			return "", false
		}
		st, err := adapter.State(m.Binding.NativeConversationID)
		if err != nil {
			return "", false
		}
		switch {
		case st.Waiting && st.Input:
			return controller.ActivityWaitingInput, true
		case st.Waiting:
			return controller.ActivityWaitingPermission, true
		case st.Working:
			return controller.ActivityWorking, true
		case st.Seen:
			return controller.ActivityIdle, true
		default:
			return controller.ActivityUnknown, true
		}
	case "antigravity":
		if d.isAgyReceiveWaiting(m.Ref) {
			return controller.ActivityIdle, true
		}
		convID := m.ReceiveConversationID
		if convID == "" {
			convID = m.Binding.NativeConversationID
		}
		if convID != "" {
			if ep, ok := d.agyEndpoint(m.Ref); ok {
				if runState, err := antigravity.QueryRunState(ctx, ep, convID); err == nil {
					switch runState {
					case "RUN_STATE_IDLE":
						return controller.ActivityIdle, true
					case "RUN_STATE_RUNNING":
						return controller.ActivityWorking, true
					}
				}
			}
			if adapter, ok := d.Adapters["antigravity"].(*antigravity.Adapter); ok {
				if st, _, err := adapter.CurrentState(convID); err == nil {
					switch {
					case st.ReceiveWait:
						return controller.ActivityIdle, true
					case st.WaitingInput:
						return controller.ActivityWaitingInput, true
					case st.Working:
						return controller.ActivityWorking, true
					case st.Seen:
						return controller.ActivityIdle, true
					}
				}
			}
		}
		if m.Binding.PaneID != "" && m.Binding.TmuxServer != "" {
			if socket, bound, _, err := d.verifyAntigravityPane(ctx, m.Ref); err == nil {
				if screen, err := (tmux.Client{Socket: socket}).Run(ctx, "capture-pane", "-p", "-J", "-t", bound.pane.ID); err == nil {
					reason := antigravity.ScreenBusyReason(screen)
					switch {
					case strings.Contains(reason, "권한"):
						return controller.ActivityWaitingPermission, true
					case reason != "":
						return controller.ActivityWorking, true
					default:
						return controller.ActivityIdle, true
					}
				}
			}
		}
	}
	return "", false
}
