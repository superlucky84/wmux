package controller

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Activity is what a session is observed doing (DESIGN section 7).
type Activity string

const (
	ActivityUnknown           Activity = "unknown"
	ActivityIdle              Activity = "idle"
	ActivityWorking           Activity = "working"
	ActivityWaitingInput      Activity = "waiting_input"
	ActivityWaitingPermission Activity = "waiting_permission"
	ActivityError             Activity = "error"
	ActivityDisconnected      Activity = "disconnected"
	ActivityExited            Activity = "exited"
)

// TaskState is the wmux state of one task run (DESIGN section 7).
type TaskState string

const (
	TaskQueued              TaskState = "queued"
	TaskActive              TaskState = "active"
	TaskNeedsInput          TaskState = "needs_input"
	TaskCompletionPending   TaskState = "completion_pending"
	TaskCompleted           TaskState = "completed"
	TaskFailed              TaskState = "failed"
	TaskCancelled           TaskState = "cancelled"
	TaskNeedsReconciliation TaskState = "needs_reconciliation"
)

// CompletionBasis is the evidence that ends a task: a completion report bound to it, or an explicit user decision.
type CompletionBasis string

const (
	BasisReport           CompletionBasis = "report"
	BasisUserConfirmation CompletionBasis = "user_confirmation"
)

var (
	// ErrObservationConflict reports a source event ID seen before with different content. Nothing is applied.
	ErrObservationConflict = errors.New("same source event with different content")
	// ErrReplyConflict reports a reply ID captured before with different content.
	ErrReplyConflict = errors.New("same reply with different content")
	// ErrTransition reports a task state change that the state rules do not allow.
	ErrTransition = errors.New("task state change not allowed")
	// ErrCompletionEvidence reports a completion request without the evidence completion needs.
	ErrCompletionEvidence = errors.New("completion evidence missing")
)

// taskTransitions lists the allowed changes; completed, failed and cancelled are final.
var taskTransitions = map[TaskState][]TaskState{
	TaskQueued:              {TaskActive, TaskCancelled},
	TaskActive:              {TaskNeedsInput, TaskCompletionPending, TaskFailed, TaskCancelled, TaskNeedsReconciliation},
	TaskNeedsInput:          {TaskActive, TaskFailed, TaskCancelled, TaskNeedsReconciliation},
	TaskCompletionPending:   {TaskCompleted, TaskActive, TaskNeedsInput, TaskFailed, TaskCancelled, TaskNeedsReconciliation},
	TaskNeedsReconciliation: {TaskActive, TaskCompletionPending, TaskFailed, TaskCancelled},
}

func allowed(from, to TaskState) bool {
	for _, next := range taskTransitions[from] {
		if next == to {
			return true
		}
	}
	return false
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type taskRow struct {
	id, sessionID, controllerID string
	epoch                       int
	state                       TaskState
}

func loadTask(tx *sql.Tx, controllerID, taskRunID string) (taskRow, error) {
	row := taskRow{id: taskRunID}
	err := tx.QueryRow(`SELECT t.session_id, t.membership_epoch, t.state, s.controller_id FROM task_runs t
JOIN sessions s ON s.session_id = t.session_id WHERE t.task_run_id = ?`, taskRunID).Scan(&row.sessionID, &row.epoch, &row.state, &row.controllerID)
	if errors.Is(err, sql.ErrNoRows) {
		return row, fmt.Errorf("%w: task %q", ErrNotFound, taskRunID)
	}
	if err != nil {
		return row, err
	}
	if row.controllerID != controllerID {
		return row, ErrOutOfScope
	}
	return row, nil
}

func (s *Service) moveTask(tx *sql.Tx, task taskRow, to TaskState, reason string) error {
	if !allowed(task.state, to) {
		return fmt.Errorf("%w: %s -> %s", ErrTransition, task.state, to)
	}
	if _, err := tx.Exec("UPDATE task_runs SET state = ?, updated_at = ? WHERE task_run_id = ?", to, s.stamp(), task.id); err != nil {
		return err
	}
	if err := s.event(tx, task.controllerID, "task.state", task.id,
		map[string]any{"task_run_id": task.id, "from": task.state, "to": to, "reason": reason}); err != nil {
		return err
	}
	if to == TaskFailed || to == TaskCancelled {
		return s.conditionsUnreachable(tx, task, to)
	}
	return nil
}

// StartTask records a task run of the active membership.
func (s *Service) StartTask(ctx context.Context, controllerID string, ref SessionRef, nativeTurnID string) (string, error) {
	id := s.newID("run")
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, controllerID, ref); err != nil {
			return err
		}
		now := s.stamp()
		if _, err := tx.Exec(`INSERT INTO task_runs (task_run_id, session_id, membership_epoch, native_turn_id, state, created_at, updated_at)
VALUES (?, ?, ?, ?, 'active', ?, ?)`, id, ref.SessionID, ref.Epoch, nullable(nativeTurnID), now, now); err != nil {
			return err
		}
		return s.event(tx, controllerID, "task.started", id, map[string]any{"task_run_id": id, "session": ref, "native_turn_id": nativeTurnID})
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// SetTaskState applies an explicit, allowed change such as failed or cancelled.
func (s *Service) SetTaskState(ctx context.Context, controllerID, taskRunID string, to TaskState, reason string) error {
	if to == TaskCompleted {
		return fmt.Errorf("%w: use Complete for completion", ErrTransition)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		task, err := loadTask(tx, controllerID, taskRunID)
		if err != nil {
			return err
		}
		return s.moveTask(tx, task, to, reason)
	})
}

// Observation is one normalized event from a provider adapter.
type Observation struct {
	Ref           SessionRef
	SourceEventID string
	Activity      Activity
	TaskRunID     string
	Body          []byte
	// NewInput marks a direct input seen in the original CLI. It starts a new observation generation, so a reply
	// captured before it can no longer complete a task.
	NewInput bool
}

// RecordObservation stores an observation once. An exact duplicate has no effect; the same source event with other
// content is refused. A task bound to the observation follows the activity: new work reopens it, a question or a
// permission prompt needs input, and an error or a lost connection needs reconciliation. Nothing is assumed done.
func (s *Service) RecordObservation(ctx context.Context, controllerID string, o Observation) (applied bool, err error) {
	hash := digest(o.Body)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, controllerID, o.Ref); err != nil {
			return err
		}
		var previous string
		err := tx.QueryRow("SELECT body_sha256 FROM observations WHERE session_id = ? AND membership_epoch = ? AND source_event_id = ?",
			o.Ref.SessionID, o.Ref.Epoch, o.SourceEventID).Scan(&previous)
		switch {
		case err == nil && previous == hash:
			return nil
		case err == nil:
			return fmt.Errorf("%w: %s", ErrObservationConflict, o.SourceEventID)
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		var task taskRow
		if o.TaskRunID != "" {
			if task, err = loadTask(tx, controllerID, o.TaskRunID); err != nil {
				return err
			}
			if task.sessionID != o.Ref.SessionID || task.epoch != o.Ref.Epoch {
				return fmt.Errorf("%w: task %s belongs to another membership", ErrInvalid, o.TaskRunID)
			}
		}
		generation, err := currentGeneration(tx, o.Ref)
		if err != nil {
			return err
		}
		if o.NewInput {
			generation++
		}
		result, err := tx.Exec(`INSERT INTO observations (session_id, membership_epoch, generation, source_event_id, activity, task_run_id,
body_sha256, observed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, o.Ref.SessionID, o.Ref.Epoch, generation, o.SourceEventID, o.Activity,
			nullable(o.TaskRunID), hash, s.stamp())
		if err != nil {
			return err
		}
		seq, _ := result.LastInsertId()
		applied = true
		if err := s.event(tx, controllerID, "session.observed", o.Ref.SessionID, map[string]any{"session": o.Ref,
			"observation_seq": seq, "activity": o.Activity, "generation": generation, "task_run_id": o.TaskRunID}); err != nil {
			return err
		}
		if o.TaskRunID == "" {
			return nil
		}
		if to, ok := followActivity(task.state, o.Activity); ok {
			return s.moveTask(tx, task, to, "observed "+string(o.Activity))
		}
		return nil
	})
	return applied, err
}

func followActivity(state TaskState, activity Activity) (TaskState, bool) {
	var to TaskState
	switch activity {
	case ActivityWorking:
		to = TaskActive
	case ActivityWaitingInput, ActivityWaitingPermission:
		to = TaskNeedsInput
	case ActivityError, ActivityDisconnected, ActivityUnknown, ActivityExited:
		to = TaskNeedsReconciliation
	default:
		return "", false
	}
	if to == state || !allowed(state, to) {
		return "", false
	}
	return to, true
}

func currentGeneration(tx *sql.Tx, ref SessionRef) (int, error) {
	var generation sql.NullInt64
	err := tx.QueryRow("SELECT max(generation) FROM observations WHERE session_id = ? AND membership_epoch = ?", ref.SessionID, ref.Epoch).Scan(&generation)
	if err != nil || !generation.Valid {
		return 1, err
	}
	return int(generation.Int64), nil
}

type latestObservation struct {
	seq        int64
	activity   Activity
	generation int
}

func latest(tx *sql.Tx, ref SessionRef) (latestObservation, bool, error) {
	var o latestObservation
	err := tx.QueryRow(`SELECT seq, activity, generation FROM observations WHERE session_id = ? AND membership_epoch = ?
ORDER BY seq DESC LIMIT 1`, ref.SessionID, ref.Epoch).Scan(&o.seq, &o.activity, &o.generation)
	if errors.Is(err, sql.ErrNoRows) {
		return o, false, nil
	}
	return o, err == nil, err
}

// Reply is the public answer that ended a response.
type Reply struct {
	ID           string
	NativeTurnID string
	Content      string
	Truncated    bool
}

// CaptureReply fixes the answer of a response as an immutable snapshot and marks the task completion_pending: the
// response ended, but the task is not complete until Complete accepts evidence for it. Rules waiting for "the next
// response" of this task are satisfied with this exact snapshot in the same transaction.
func (s *Service) CaptureReply(ctx context.Context, controllerID, taskRunID string, r Reply) (string, error) {
	if r.ID == "" {
		r.ID = s.newID("rep")
	}
	hash := digest([]byte(r.Content))
	err := s.tx(ctx, func(tx *sql.Tx) error {
		task, err := loadTask(tx, controllerID, taskRunID)
		if err != nil {
			return err
		}
		var previous, owner string
		err = tx.QueryRow("SELECT content_sha256, task_run_id FROM reply_snapshots WHERE reply_id = ?", r.ID).Scan(&previous, &owner)
		switch {
		case err == nil && previous == hash && owner == taskRunID:
			return nil
		case err == nil:
			return fmt.Errorf("%w: %s", ErrReplyConflict, r.ID)
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := requireActive(tx, controllerID, SessionRef{SessionID: task.sessionID, Epoch: task.epoch}); err != nil {
			return err
		}
		ref := SessionRef{SessionID: task.sessionID, Epoch: task.epoch}
		obs, _, err := latest(tx, ref)
		if err != nil {
			return err
		}
		generation, err := currentGeneration(tx, ref)
		if err != nil {
			return err
		}
		truncated := 0
		if r.Truncated {
			truncated = 1
		}
		if _, err := tx.Exec(`INSERT INTO reply_snapshots (reply_id, task_run_id, native_turn_id, content, content_sha256, truncated,
observation_seq, generation, captured_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.ID, taskRunID, nullable(r.NativeTurnID), r.Content,
			hash, truncated, obs.seq, generation, s.stamp()); err != nil {
			return err
		}
		if err := s.event(tx, controllerID, "task.response_ready", taskRunID,
			map[string]any{"task_run_id": taskRunID, "reply_id": r.ID, "content_sha256": hash, "truncated": r.Truncated}); err != nil {
			return err
		}
		if task.state != TaskCompletionPending {
			if err := s.moveTask(tx, task, TaskCompletionPending, "response ended"); err != nil {
				return err
			}
		}
		return s.fireConditions(tx, controllerID, taskRunID, "after_response", r.ID)
	})
	if err != nil {
		return "", err
	}
	return r.ID, nil
}

// Completion is the evidence offered to complete a task.
type Completion struct {
	Rule    *RuleSelection
	Basis   CompletionBasis
	ReplyID string
	// BackgroundClear asserts that no background or scheduled work of the task is known to remain.
	BackgroundClear bool
}

// Complete marks the task completed with the given reply as its result. A completion report needs an idle observation
// after the reply was captured, no new direct input since, and no known background work. A user confirmation is
// refused while a known wait, failure or running work is observed, but is accepted with an unknown or lost
// observation; that uncertainty is recorded with it. Rules waiting for the completion get the exact reply snapshot in
// the same transaction.
func (s *Service) Complete(ctx context.Context, controllerID, taskRunID string, c Completion) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if c.Rule != nil {
			if c.Basis != BasisUserConfirmation || c.Rule.Source != taskRunID || c.Rule.Reply != c.ReplyID {
				return ErrInvalid
			}
			if _, err := c.Rule.checked(tx, controllerID); err != nil {
				return err
			}
		}
		task, err := loadTask(tx, controllerID, taskRunID)
		if err != nil {
			return err
		}
		if task.state != TaskCompletionPending {
			return fmt.Errorf("%w: %s -> completed", ErrTransition, task.state)
		}
		var replySeq int64
		var replyGeneration int
		var owner string
		err = tx.QueryRow("SELECT task_run_id, observation_seq, generation FROM reply_snapshots WHERE reply_id = ?", c.ReplyID).
			Scan(&owner, &replySeq, &replyGeneration)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != taskRunID) {
			return fmt.Errorf("%w: reply %q is not a reply of this task", ErrCompletionEvidence, c.ReplyID)
		}
		if err != nil {
			return err
		}
		obs, seen, err := latest(tx, SessionRef{SessionID: task.sessionID, Epoch: task.epoch})
		if err != nil {
			return err
		}
		uncertain := !seen || obs.activity == ActivityUnknown || obs.activity == ActivityDisconnected
		switch c.Basis {
		case BasisReport:
			if !c.BackgroundClear {
				return fmt.Errorf("%w: background work not known to be clear", ErrCompletionEvidence)
			}
			if !seen || obs.activity != ActivityIdle || obs.seq <= replySeq {
				return fmt.Errorf("%w: no idle observation after the reply", ErrCompletionEvidence)
			}
			if obs.generation != replyGeneration {
				return fmt.Errorf("%w: new direct input after the reply", ErrCompletionEvidence)
			}
		case BasisUserConfirmation:
			if seen && !uncertain && obs.activity != ActivityIdle && obs.activity != ActivityExited {
				return fmt.Errorf("%w: session is observed %s", ErrCompletionEvidence, obs.activity)
			}
		default:
			return fmt.Errorf("%w: completion basis %q", ErrInvalid, c.Basis)
		}
		if _, err := tx.Exec("UPDATE task_runs SET state = 'completed', completion_basis = ?, completion_reply = ?, updated_at = ? WHERE task_run_id = ?",
			c.Basis, c.ReplyID, s.stamp(), taskRunID); err != nil {
			return err
		}
		if c.Basis == BasisUserConfirmation && c.ReplyID != "" {
			if err := markSessionSeenTx(tx, task.sessionID, c.ReplyID); err != nil {
				return err
			}
		}
		if err := s.event(tx, controllerID, "task.completed", taskRunID, map[string]any{"task_run_id": taskRunID, "basis": c.Basis,
			"reply_id": c.ReplyID, "observation_uncertain": uncertain && c.Basis == BasisUserConfirmation}); err != nil {
			return err
		}
		return s.fireConditions(tx, controllerID, taskRunID, "after_task_completion", c.ReplyID)
	})
}

// AutoCompleteReady completes eligible completion_pending tasks for towers that explicitly opted into auto_complete
// (DESIGN 16.2). It never runs on paused towers, never retroactively completes replies captured before auto_complete
// was enabled, requires an unbroken post-reply idle observation of at least auto_complete_after_sec in the same input
// generation (and observed since daemonStartedAt when provided), leaves user read-tracking untouched, and marks the
// completion as estimated (completion_estimated = 1) because native background-work proof is unavailable (IC-21).
func (s *Service) AutoCompleteReady(ctx context.Context, now time.Time, daemonStartedAt string) (int, error) {
	type candidate struct {
		controllerID string
		sessionID    string
		epoch        int
		taskRunID    string
		afterSec     int
		enabledAt    string
	}
	completed := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT c.controller_id, t.session_id, t.membership_epoch, t.task_run_id,
c.auto_complete_after_sec, c.auto_complete_enabled_at
FROM task_runs t
JOIN sessions s ON s.session_id = t.session_id
JOIN memberships m ON m.session_id = t.session_id AND m.epoch = t.membership_epoch
JOIN controllers c ON c.controller_id = s.controller_id
WHERE c.deleted_at IS NULL AND c.auto_complete = 1 AND c.automation_paused = 0
  AND c.auto_complete_enabled_at IS NOT NULL
  AND s.retired_at IS NULL AND m.state = 'active'
  AND t.state = 'completion_pending'
  AND t.task_run_id = (
    SELECT t2.task_run_id FROM task_runs t2
    WHERE t2.session_id = m.session_id AND t2.membership_epoch = m.epoch
    ORDER BY t2.created_at DESC, t2.rowid DESC LIMIT 1
  )`)
		if err != nil {
			return err
		}
		var list []candidate
		for rows.Next() {
			var cand candidate
			if err := rows.Scan(&cand.controllerID, &cand.sessionID, &cand.epoch, &cand.taskRunID, &cand.afterSec, &cand.enabledAt); err != nil {
				rows.Close()
				return err
			}
			list = append(list, cand)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for _, cand := range list {
			var replyID, capturedAt string
			var replySeq int64
			var replyGen int
			err := tx.QueryRow(`SELECT reply_id, observation_seq, generation, captured_at
FROM reply_snapshots WHERE task_run_id = ? ORDER BY captured_at DESC, reply_id DESC LIMIT 1`,
				cand.taskRunID).Scan(&replyID, &replySeq, &replyGen, &capturedAt)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			// Never retroactively complete a reply captured before auto_complete was turned on.
			if capturedAt < cand.enabledAt {
				continue
			}
			var obsSeq int64
			var obsActivity Activity
			var obsGen int
			var obsAt string
			err = tx.QueryRow(`SELECT seq, activity, generation, observed_at FROM observations
WHERE session_id = ? AND membership_epoch = ? ORDER BY seq DESC LIMIT 1`,
				cand.sessionID, cand.epoch).Scan(&obsSeq, &obsActivity, &obsGen, &obsAt)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if obsActivity != ActivityIdle || obsSeq <= replySeq || obsGen != replyGen {
				continue
			}
			if daemonStartedAt != "" && obsAt < daemonStartedAt {
				continue
			}
			var interrupted int
			if err := tx.QueryRow(`SELECT count(*) FROM observations
WHERE session_id = ? AND membership_epoch = ? AND seq > ? AND activity != 'idle'`,
				cand.sessionID, cand.epoch, replySeq).Scan(&interrupted); err != nil {
				return err
			}
			if interrupted > 0 {
				continue
			}
			var idleSince string
			if daemonStartedAt != "" {
				err = tx.QueryRow(`SELECT observed_at FROM observations
WHERE session_id = ? AND membership_epoch = ? AND seq > ? AND activity = 'idle' AND observed_at >= ?
ORDER BY seq ASC LIMIT 1`, cand.sessionID, cand.epoch, replySeq, daemonStartedAt).Scan(&idleSince)
			} else {
				err = tx.QueryRow(`SELECT observed_at FROM observations
WHERE session_id = ? AND membership_epoch = ? AND seq > ? AND activity = 'idle'
ORDER BY seq ASC LIMIT 1`, cand.sessionID, cand.epoch, replySeq).Scan(&idleSince)
			}
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			idleTime, err := time.Parse(time.RFC3339Nano, idleSince)
			if err != nil {
				continue
			}
			afterSec := cand.afterSec
			if afterSec <= 0 {
				afterSec = DefaultAutoCompleteAfterSec
			}
			elapsed := now.UTC().Sub(idleTime.UTC())
			if elapsed < time.Duration(afterSec)*time.Second {
				continue
			}
			res, err := tx.Exec(`UPDATE task_runs
SET state = 'completed', completion_basis = ?, completion_reply = ?, completion_estimated = 1, updated_at = ?
WHERE task_run_id = ? AND state = 'completion_pending'`, BasisReport, replyID, s.stamp(), cand.taskRunID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				continue
			}
			if err := s.event(tx, cand.controllerID, "task.completed", cand.taskRunID, map[string]any{
				"task_run_id":           cand.taskRunID,
				"basis":                 BasisReport,
				"reply_id":              replyID,
				"auto_completed":        true,
				"estimated":             true,
				"idle_seconds":          int(elapsed.Seconds()),
				"observation_uncertain": false,
			}); err != nil {
				return err
			}
			if err := s.fireConditions(tx, cand.controllerID, cand.taskRunID, AfterTaskCompletion, replyID); err != nil {
				return err
			}
			completed++
		}
		return nil
	})
	return completed, err
}
