package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// ReplyRecord is one captured reply of a session, for picking it to copy or relay.
type ReplyRecord struct {
	ReplyID             string    `json:"reply_id"`
	TaskRunID           string    `json:"task_run_id"`
	SessionID           string    `json:"session_id,omitempty"`
	Epoch               int       `json:"epoch"`
	TaskState           TaskState `json:"task_state"`
	CompletionEstimated bool      `json:"completion_estimated,omitempty"`
	Content             string    `json:"content"`
	Truncated           bool      `json:"truncated"`
	CapturedAt          string    `json:"captured_at"`
}

// RecentReplies lists a session's latest reply snapshots, newest first. When sessionID is empty, it returns the
// latest reply snapshots across the entire tower.
func (s *Service) RecentReplies(ctx context.Context, controllerID, sessionID string, limit int) ([]ReplyRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	var list []ReplyRecord
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var rows *sql.Rows
		var err error
		if sessionID == "" {
			if err := requireController(tx, controllerID); err != nil {
				return err
			}
			rows, err = tx.Query(`SELECT r.reply_id, r.task_run_id, t.session_id, t.membership_epoch, t.state, t.completion_estimated, r.content, r.truncated, r.captured_at
FROM reply_snapshots r JOIN task_runs t ON t.task_run_id = r.task_run_id JOIN sessions s ON s.session_id = t.session_id
WHERE s.controller_id = ? ORDER BY r.captured_at DESC, r.reply_id DESC LIMIT ?`, controllerID, limit)
		} else {
			if err := sessionScope(tx, controllerID, sessionID); err != nil {
				return err
			}
			rows, err = tx.Query(`SELECT r.reply_id, r.task_run_id, t.session_id, t.membership_epoch, t.state, t.completion_estimated, r.content, r.truncated, r.captured_at
FROM reply_snapshots r JOIN task_runs t ON t.task_run_id = r.task_run_id WHERE t.session_id = ?
ORDER BY r.captured_at DESC, r.reply_id DESC LIMIT ?`, sessionID, limit)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r ReplyRecord
			var estimated, truncated int
			if err := rows.Scan(&r.ReplyID, &r.TaskRunID, &r.SessionID, &r.Epoch, &r.TaskState, &estimated, &r.Content, &truncated, &r.CapturedAt); err != nil {
				return err
			}
			r.CompletionEstimated = estimated == 1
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

func markSessionSeenTx(tx *sql.Tx, sessionID, replyID string) error {
	if replyID == "" {
		err := tx.QueryRow(`SELECT r.reply_id FROM reply_snapshots r JOIN task_runs t ON t.task_run_id = r.task_run_id
WHERE t.session_id = ? ORDER BY r.captured_at DESC, r.reply_id DESC LIMIT 1`, sessionID).Scan(&replyID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	if replyID == "" {
		return nil
	}
	_, err := tx.Exec("UPDATE sessions SET seen_reply_id = ? WHERE session_id = ?", replyID, sessionID)
	return err
}

// MarkSessionSeen records that the user has viewed a session's reply (or its latest reply when replyID is empty).
func (s *Service) MarkSessionSeen(ctx context.Context, controllerID, sessionID, replyID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := sessionScope(tx, controllerID, sessionID); err != nil {
			return err
		}
		return markSessionSeenTx(tx, sessionID, replyID)
	})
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

// AttemptRecord is one delivery attempt of an instruction, for the delivery history.
type AttemptRecord struct {
	AttemptID  string `json:"attempt_id"`
	State      string `json:"state"`
	Receipt    string `json:"receipt,omitempty"` // the receipt kind only (e.g. claude-transcript)
	Reason     string `json:"reason,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

// Attempts lists an instruction's delivery attempts, oldest first.
func (s *Service) Attempts(ctx context.Context, controllerID, instructionID string) ([]AttemptRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.attempt_id, a.state, coalesce(a.receipt_id, ''), coalesce(a.reason, ''), a.started_at,
coalesce(a.finished_at, '') FROM dispatch_attempts a JOIN instructions i ON i.instruction_id = a.instruction_id
WHERE a.instruction_id = ? AND i.controller_id = ? ORDER BY a.started_at, a.attempt_id`, instructionID, controllerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []AttemptRecord
	for rows.Next() {
		var a AttemptRecord
		if err := rows.Scan(&a.AttemptID, &a.State, &a.Receipt, &a.Reason, &a.StartedAt, &a.FinishedAt); err != nil {
			return nil, err
		}
		a.Receipt, _, _ = strings.Cut(a.Receipt, ":")
		list = append(list, a)
	}
	return list, rows.Err()
}

// CurrentTaskState is the state of a membership's latest task ("" when it has none).
func (s *Service) CurrentTaskState(ctx context.Context, ref SessionRef) (string, string, error) {
	var id, state string
	err := s.db.QueryRowContext(ctx, `SELECT task_run_id, state FROM task_runs WHERE session_id = ? AND membership_epoch = ?
ORDER BY created_at DESC, rowid DESC LIMIT 1`, ref.SessionID, ref.Epoch).Scan(&id, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return id, state, err
}

// LatestMembershipReply returns the latest captured reply snapshot for an active membership of controllerID.
func (s *Service) LatestMembershipReply(ctx context.Context, controllerID string, ref SessionRef) (ReplyRecord, bool, error) {
	var r ReplyRecord
	var found bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, controllerID, ref); err != nil {
			return err
		}
		var estimated, truncated int
		err := tx.QueryRow(`SELECT r.reply_id, r.task_run_id, t.session_id, t.membership_epoch, t.state, t.completion_estimated, r.content, r.truncated, r.captured_at
FROM reply_snapshots r JOIN task_runs t ON t.task_run_id = r.task_run_id
WHERE t.session_id = ? AND t.membership_epoch = ?
ORDER BY r.captured_at DESC, r.reply_id DESC LIMIT 1`, ref.SessionID, ref.Epoch).Scan(
			&r.ReplyID, &r.TaskRunID, &r.SessionID, &r.Epoch, &r.TaskState, &estimated, &r.Content, &truncated, &r.CapturedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		r.CompletionEstimated = estimated == 1
		r.Truncated = truncated == 1
		found = true
		return nil
	})
	return r, found, err
}
