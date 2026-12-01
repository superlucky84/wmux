package controller

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Member is one active membership with what an observer needs.
type Member struct {
	ControllerID          string     `json:"controller_id"`
	Ref                   SessionRef `json:"session"`
	Provider              string     `json:"provider"`
	Binding               Binding    `json:"binding"`
	Cursor                string     `json:"cursor,omitempty"`
	ReceiveConversationID string     `json:"receive_conversation_id,omitempty"`
}

// ActiveMembers lists every active membership of towers that are not deleted.
func (s *Service) ActiveMembers(ctx context.Context) ([]Member, error) {
	var list []Member
	err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT s.controller_id, m.session_id, m.epoch, s.provider, coalesce(m.observe_cursor, ''), coalesce(m.receive_conversation_id, '')
FROM memberships m JOIN sessions s ON s.session_id = m.session_id JOIN controllers c ON c.controller_id = s.controller_id
WHERE m.state = 'active' AND c.deleted_at IS NULL ORDER BY s.created_at, m.session_id`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var m Member
			if err := rows.Scan(&m.ControllerID, &m.Ref.SessionID, &m.Ref.Epoch, &m.Provider, &m.Cursor, &m.ReceiveConversationID); err != nil {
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
