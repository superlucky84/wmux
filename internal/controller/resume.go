package controller

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Continuation is what wmux needs to start a session's conversation again (RQ-29).
type Continuation struct {
	SessionID   string     `json:"session_id"`
	Alias       string     `json:"alias"`
	Provider    string     `json:"provider"`
	ProjectRoot string     `json:"project_root,omitempty"`
	Active      SessionRef `json:"active"` // epoch 0 when not a member
	Last        Binding    `json:"last"`   // binding of the latest epoch
	LastEpoch   int        `json:"last_epoch"`
	Activity    Activity   `json:"activity"` // latest observation of the active epoch
}

// SessionContinuation reads a session's latest binding and state.
func (s *Service) SessionContinuation(ctx context.Context, controllerID, sessionID string) (Continuation, error) {
	c := Continuation{SessionID: sessionID, Activity: ActivityUnknown}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := sessionScope(tx, controllerID, sessionID); err != nil {
			return err
		}
		var root sql.NullString
		if err := tx.QueryRow("SELECT alias, provider, project_root FROM sessions WHERE session_id = ?", sessionID).Scan(&c.Alias, &c.Provider,
			&root); err != nil {
			return err
		}
		c.ProjectRoot = root.String
		if err := tx.QueryRow("SELECT max(epoch) FROM memberships WHERE session_id = ?", sessionID).Scan(&c.LastEpoch); err != nil {
			return err
		}
		active, err := activeEpoch(tx, sessionID)
		if err != nil {
			return err
		}
		c.Active = SessionRef{SessionID: sessionID, Epoch: active}
		if c.Last, err = recordedBinding(tx, SessionRef{SessionID: sessionID, Epoch: c.LastEpoch}); err != nil {
			return err
		}
		if active != 0 {
			obs, seen, err := latest(tx, c.Active)
			if err != nil {
				return err
			}
			if seen {
				c.Activity = obs.activity
			}
		}
		return nil
	})
	return c, err
}

// SetProjectRoot records the folder a session's CLI runs in, so it can be started there again.
func (s *Service) SetProjectRoot(ctx context.Context, sessionID, root string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE sessions SET project_root = ? WHERE session_id = ?", nullable(root), sessionID)
	return err
}

// Continue moves a session to a new CLI process of the same conversation (resume or restart): the active membership,
// if any, ends and its ready instructions are held, then the next epoch starts with the new binding. Nothing from the
// earlier epoch is sent by the new one.
func (s *Service) Continue(ctx context.Context, controllerID string, from SessionRef, binding Binding, how string) (SessionRef, int, error) {
	if how != "resumed" && how != "restarted" {
		return SessionRef{}, 0, fmt.Errorf("%w: continuation %q", ErrInvalid, how)
	}
	var ref SessionRef
	held := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := sessionScope(tx, controllerID, from.SessionID); err != nil {
			return err
		}
		active, err := activeEpoch(tx, from.SessionID)
		if err != nil {
			return err
		}
		if active != from.Epoch {
			return fmt.Errorf("%w: %s/%d (active %d)", ErrStaleMembership, from.SessionID, from.Epoch, active)
		}
		now := s.stamp()
		if active != 0 {
			if _, err := tx.Exec("UPDATE memberships SET state = 'excluded', ended_at = ? WHERE session_id = ? AND epoch = ?", now,
				from.SessionID, active); err != nil {
				return err
			}
			result, err := tx.Exec(`UPDATE instructions SET state = 'waiting_target', updated_at = ?
WHERE target_session_id = ? AND target_epoch = ? AND state = 'registered'`, now, from.SessionID, active)
			if err != nil {
				return err
			}
			n, _ := result.RowsAffected()
			held = int(n)
		}
		var last int
		if err := tx.QueryRow("SELECT max(epoch) FROM memberships WHERE session_id = ?", from.SessionID).Scan(&last); err != nil {
			return err
		}
		ref = SessionRef{SessionID: from.SessionID, Epoch: last + 1}
		if err := insertMembership(tx, ref, binding, now); err != nil {
			return err
		}
		return s.event(tx, controllerID, "session."+how, from.SessionID,
			map[string]any{"session": ref, "previous_epoch": active, "binding": binding, "held_instructions": held})
	})
	if errors.Is(err, sql.ErrNoRows) {
		err = fmt.Errorf("%w: session %s", ErrNotFound, from.SessionID)
	}
	return ref, held, err
}
