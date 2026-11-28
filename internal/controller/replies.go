package controller

import (
	"context"
	"database/sql"
	"encoding/json"
)

// ReplyRecord is one captured reply of a session, for picking it to copy or relay.
type ReplyRecord struct {
	ReplyID    string    `json:"reply_id"`
	TaskRunID  string    `json:"task_run_id"`
	Epoch      int       `json:"epoch"`
	TaskState  TaskState `json:"task_state"`
	Content    string    `json:"content"`
	Truncated  bool      `json:"truncated"`
	CapturedAt string    `json:"captured_at"`
}

// RecentReplies lists a session's latest reply snapshots, newest first.
func (s *Service) RecentReplies(ctx context.Context, controllerID, sessionID string, limit int) ([]ReplyRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	var list []ReplyRecord
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := sessionScope(tx, controllerID, sessionID); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT r.reply_id, r.task_run_id, t.membership_epoch, t.state, r.content, r.truncated, r.captured_at
FROM reply_snapshots r JOIN task_runs t ON t.task_run_id = r.task_run_id WHERE t.session_id = ?
ORDER BY r.captured_at DESC, r.reply_id DESC LIMIT ?`, sessionID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r ReplyRecord
			var truncated int
			if err := rows.Scan(&r.ReplyID, &r.TaskRunID, &r.Epoch, &r.TaskState, &r.Content, &truncated, &r.CapturedAt); err != nil {
				return err
			}
			r.Truncated = truncated == 1
			list = append(list, r)
		}
		return rows.Err()
	})
	return list, err
}

// TowerEvents returns the latest events of one tower, oldest first.
func (s *Service) TowerEvents(ctx context.Context, controllerID string, limit int) ([]Event, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT seq, coalesce(controller_id, ''), kind, coalesce(subject_id, ''), body, created_at FROM (
SELECT * FROM events WHERE controller_id = ? ORDER BY seq DESC LIMIT ?) ORDER BY seq`, controllerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Event
	for rows.Next() {
		var e Event
		var body string
		if err := rows.Scan(&e.Seq, &e.ControllerID, &e.Kind, &e.Subject, &body, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Body = json.RawMessage(body)
		list = append(list, e)
	}
	return list, rows.Err()
}

// Alias returns a session's alias.
func (s *Service) Alias(ctx context.Context, sessionID string) (string, error) {
	var alias string
	err := s.db.QueryRowContext(ctx, "SELECT alias FROM sessions WHERE session_id = ?", sessionID).Scan(&alias)
	return alias, err
}

// TaskSession returns the session of a task run.
func (s *Service) TaskSession(ctx context.Context, taskRunID string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, "SELECT session_id FROM task_runs WHERE task_run_id = ?", taskRunID).Scan(&id)
	return id, err
}

// InstructionSession returns the target session of an instruction.
func (s *Service) InstructionSession(ctx context.Context, instructionID string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, "SELECT target_session_id FROM instructions WHERE instruction_id = ?", instructionID).Scan(&id)
	return id, err
}
