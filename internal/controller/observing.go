package controller

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

// Member is one active membership with what an observer needs.
type Member struct {
	ControllerID          string     `json:"controller_id"`
	Ref                   SessionRef `json:"session"`
	Provider              string     `json:"provider"`
	Binding               Binding    `json:"binding"`
	Cursor                string     `json:"cursor,omitempty"`
	ReceiveConversationID string     `json:"receive_conversation_id,omitempty"`
	Alias                 string     `json:"alias,omitempty"`
	Tower                 string     `json:"tower,omitempty"` // its name
}

// ActiveMembers lists every active membership of towers that are not deleted.
func (s *Service) ActiveMembers(ctx context.Context) ([]Member, error) {
	var list []Member
	err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT s.controller_id, m.session_id, m.epoch, s.provider, coalesce(m.observe_cursor, ''), coalesce(m.receive_conversation_id, ''), s.alias, c.name
FROM memberships m JOIN sessions s ON s.session_id = m.session_id JOIN controllers c ON c.controller_id = s.controller_id
WHERE m.state = 'active' AND c.deleted_at IS NULL ORDER BY s.created_at, m.session_id`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var m Member
			if err := rows.Scan(&m.ControllerID, &m.Ref.SessionID, &m.Ref.Epoch, &m.Provider, &m.Cursor, &m.ReceiveConversationID, &m.Alias, &m.Tower); err != nil {
				rows.Close()
				return err
			}
			list = append(list, m)
		}
		rows.Close()
		for i := range list {
			if list[i].Binding, err = recordedBinding(tx, list[i].Ref); err != nil {
				return err
			}
		}
		return nil
	})
	return list, err
}

// SetObserveCursor stores where the observer of an active membership stopped.
func (s *Service) SetObserveCursor(ctx context.Context, controllerID string, ref SessionRef, cursor string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, controllerID, ref); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE memberships SET observe_cursor = ? WHERE session_id = ? AND epoch = ?", cursor, ref.SessionID, ref.Epoch)
		return err
	})
}

// BindNativeConversation attaches a verified native conversation ID to an active membership when it is
// currently unset (used when Antigravity's transcript is uniquely matched after invite).
func (s *Service) BindNativeConversation(ctx context.Context, controllerID string, ref SessionRef, nativeID string) error {
	if nativeID == "" {
		return fmt.Errorf("%w: native conversation ID is required", ErrInvalid)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, controllerID, ref); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE memberships SET native_conversation_id = ?
WHERE session_id = ? AND epoch = ? AND coalesce(native_conversation_id, '') = ''`, nativeID, ref.SessionID, ref.Epoch)
		return err
	})
}

// TaskByNativeTurn finds the task run of a native turn in a membership.
func (s *Service) TaskByNativeTurn(ctx context.Context, ref SessionRef, turnID string) (string, bool, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT task_run_id FROM task_runs WHERE session_id = ? AND membership_epoch = ? AND native_turn_id = ?
ORDER BY created_at LIMIT 1`, ref.SessionID, ref.Epoch, turnID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return id, err == nil, err
}

// AcceptedAttempt is an attempt the provider took whose instruction has not been seen starting yet.
type AcceptedAttempt struct {
	AttemptID     string `json:"attempt_id"`
	InstructionID string `json:"instruction_id"`
}

// AcceptedAttempts lists accepted attempts of a membership waiting for their start to be observed.
func (s *Service) AcceptedAttempts(ctx context.Context, ref SessionRef) ([]AcceptedAttempt, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.attempt_id, a.instruction_id FROM dispatch_attempts a
JOIN instructions i ON i.instruction_id = a.instruction_id
WHERE i.target_session_id = ? AND a.membership_epoch = ? AND a.state = 'accepted' AND i.state = 'accepted'`, ref.SessionID, ref.Epoch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []AcceptedAttempt
	for rows.Next() {
		var a AcceptedAttempt
		if err := rows.Scan(&a.AttemptID, &a.InstructionID); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

// UnknownAttempts lists attempts of a membership whose outcome is still unknown, so a receipt that shows up later in
// the provider's own record (a handoff held for the next turn) can settle them.
func (s *Service) UnknownAttempts(ctx context.Context, ref SessionRef) ([]AcceptedAttempt, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.attempt_id, a.instruction_id FROM dispatch_attempts a
JOIN instructions i ON i.instruction_id = a.instruction_id
WHERE i.target_session_id = ? AND a.membership_epoch = ? AND a.state = 'delivery_unknown' AND i.state = 'delivery_unknown'`, ref.SessionID, ref.Epoch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []AcceptedAttempt
	for rows.Next() {
		var a AcceptedAttempt
		if err := rows.Scan(&a.AttemptID, &a.InstructionID); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

// SettleLateReceipt accepts an attempt left unknown once the provider's own record carries exactly its ID, the same
// proof Recover uses after a restart. Nothing is resubmitted.
func (s *Service) SettleLateReceipt(ctx context.Context, controllerID string, a AcceptedAttempt, receiptID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var state string
		if err := tx.QueryRow("SELECT state FROM dispatch_attempts WHERE attempt_id = ?", a.AttemptID).Scan(&state); err != nil {
			return err
		}
		if state != "delivery_unknown" {
			return nil // the user already decided
		}
		return s.acceptUnknownTx(tx, controllerID, a, receiptID, "제공자 기록에서 이 전달의 ID를 확인함")
	})
}

// acceptUnknownTx settles one unknown attempt as accepted on exact evidence.
func (s *Service) acceptUnknownTx(tx *sql.Tx, controllerID string, a AcceptedAttempt, receiptID, reason string) error {
	now := s.stamp()
	if _, err := tx.Exec(`UPDATE dispatch_attempts SET state = 'accepted', receipt_id = ?, reason = ?, finished_at = coalesce(finished_at, ?)
WHERE attempt_id = ? AND state = 'delivery_unknown'`, receiptID, reason, now, a.AttemptID); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE instructions SET state = 'accepted', updated_at = ? WHERE instruction_id = ? AND state = 'delivery_unknown'",
		now, a.InstructionID); err != nil {
		return err
	}
	return s.event(tx, controllerID, "dispatch.recovered", a.InstructionID, Attempt{AttemptID: a.AttemptID, InstructionID: a.InstructionID,
		State: "accepted", ReceiptID: receiptID, Reason: reason})
}

// acceptByAgentTx settles an instruction's unknown attempts as accepted because its recipient acted on its ID.
func (s *Service) acceptByAgentTx(tx *sql.Tx, controllerID, instructionID string) error {
	rows, err := tx.Query("SELECT attempt_id FROM dispatch_attempts WHERE instruction_id = ? AND state = 'delivery_unknown'", instructionID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := s.acceptUnknownTx(tx, controllerID, AcceptedAttempt{AttemptID: id, InstructionID: instructionID},
			"agent-ack:"+instructionID, "받은 에이전트가 이 지시 ID로 인계·보고를 실행함"); err != nil {
			return err
		}
	}
	return nil
}

// HeldGrace is how long a target may stay out of a turn before a handoff it holds counts as not started.
const HeldGrace = 30 * time.Second

// ExpireHeld turns held handoffs (providers.HeldReason) into ordinary unknown outcomes once their target has been
// neither working nor waiting on a prompt for HeldGrace, or left the tower: the CLI held the message for its next
// turn, and that turn did not come. Nothing is resubmitted; the user decides as for any unknown outcome.
func (s *Service) ExpireHeld(ctx context.Context, now time.Time) (int, error) {
	expired := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT a.attempt_id, i.instruction_id, i.controller_id, i.target_session_id, i.target_epoch,
coalesce((SELECT o.activity FROM observations o WHERE o.session_id = i.target_session_id AND o.membership_epoch = i.target_epoch ORDER BY o.seq DESC LIMIT 1), ''),
coalesce((SELECT o.observed_at FROM observations o WHERE o.session_id = i.target_session_id AND o.membership_epoch = i.target_epoch ORDER BY o.seq DESC LIMIT 1), ''),
EXISTS (SELECT 1 FROM memberships m WHERE m.session_id = i.target_session_id AND m.epoch = i.target_epoch AND m.state = 'active')
FROM dispatch_attempts a JOIN instructions i ON i.instruction_id = a.instruction_id
WHERE a.state = 'delivery_unknown' AND i.state = 'delivery_unknown' AND a.reason = ?`, providers.HeldReason)
		if err != nil {
			return err
		}
		type held struct {
			attempt, instruction, controller, activity, at string
			active                                         bool
		}
		var list []held
		for rows.Next() {
			var h held
			var session string
			var epoch int
			if err := rows.Scan(&h.attempt, &h.instruction, &h.controller, &session, &epoch, &h.activity, &h.at, &h.active); err != nil {
				rows.Close()
				return err
			}
			list = append(list, h)
		}
		rows.Close()
		for _, h := range list {
			if h.active {
				switch Activity(h.activity) {
				case ActivityWorking, ActivityWaitingInput, ActivityWaitingPermission:
					continue // the turn the message waits behind has not ended
				}
				if at, err := time.Parse(time.RFC3339Nano, h.at); err == nil && now.Sub(at) < HeldGrace {
					continue
				}
			}
			if _, err := tx.Exec("UPDATE dispatch_attempts SET reason = ? WHERE attempt_id = ? AND state = 'delivery_unknown'",
				providers.HeldExpiredReason, h.attempt); err != nil {
				return err
			}
			if err := s.event(tx, h.controller, "dispatch.held_expired", h.instruction, Attempt{AttemptID: h.attempt,
				InstructionID: h.instruction, State: "delivery_unknown", Reason: providers.HeldExpiredReason}); err != nil {
				return err
			}
			expired++
		}
		return nil
	})
	return expired, err
}

// MarkStarted records that an accepted instruction started a task (RQ-35). Acceptance alone never means started.
func (s *Service) MarkStarted(ctx context.Context, controllerID, instructionID, taskRunID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		in, err := loadInstruction(tx, controllerID, instructionID)
		if err != nil {
			return err
		}
		if in.State != "accepted" {
			return fmt.Errorf("%w: instruction is %s", ErrInvalid, in.State)
		}
		task, err := loadTask(tx, controllerID, taskRunID)
		if err != nil {
			return err
		}
		if task.sessionID != in.Target.SessionID || task.epoch != in.Target.Epoch {
			return fmt.Errorf("%w: task belongs to another membership", ErrInvalid)
		}
		if _, err := tx.Exec("UPDATE instructions SET state = 'started', started_task_run_id = ?, updated_at = ? WHERE instruction_id = ?",
			taskRunID, s.stamp(), instructionID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "instruction.started", instructionID,
			map[string]any{"instruction_id": instructionID, "task_run_id": taskRunID})
	})
}

// LatestObservation is the most recent observation of a membership: its activity, source event ID and task run
// (empty when there is none).
type LatestObservation struct {
	Seq      int64
	Activity Activity
	Source   string
	Task     string
}

// LatestObservation returns the newest observation recorded for a membership; ok is false when there is none.
func (s *Service) LatestObservation(ctx context.Context, ref SessionRef) (LatestObservation, bool, error) {
	var o LatestObservation
	err := s.db.QueryRowContext(ctx, `SELECT seq, activity, source_event_id, coalesce(task_run_id, '') FROM observations
WHERE session_id = ? AND membership_epoch = ? ORDER BY seq DESC LIMIT 1`, ref.SessionID, ref.Epoch).Scan(&o.Seq, &o.Activity, &o.Source, &o.Task)
	if errors.Is(err, sql.ErrNoRows) {
		return o, false, nil
	}
	return o, err == nil, err
}

// LatestTask returns the most recently started task run of a membership, or "" when there is none.
func (s *Service) LatestTask(ctx context.Context, ref SessionRef) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT task_run_id FROM task_runs WHERE session_id = ? AND membership_epoch = ?
ORDER BY created_at DESC, rowid DESC LIMIT 1`, ref.SessionID, ref.Epoch).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}
