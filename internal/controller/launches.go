package controller

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
)

// Launch is a new session wmux starts in a pane.
type Launch struct {
	ID           string `json:"launch_id"`
	ControllerID string `json:"controller_id"`
	Provider     string `json:"provider"`
	ProjectRoot  string `json:"project_root"`
	Alias        string `json:"alias"`
	NativeID     string `json:"native_id,omitempty"` // chosen by wmux when the CLI accepts one (claude --session-id)
	State        string `json:"state"`
	PaneID       string `json:"pane_id,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	Reason       string `json:"reason,omitempty"`
	// Continues is the membership a resume or restart replaces (epoch 0 when none is active); How is "resumed" or
	// "restarted". Both are empty for a new session.
	Continues SessionRef `json:"continues,omitempty"`
	How       string     `json:"how,omitempty"`
}

// RequestLaunch records the intent before any pane exists. The alias must be free and the project root an existing
// directory.
func (s *Service) RequestLaunch(ctx context.Context, l Launch) (Launch, error) {
	if !filepath.IsAbs(l.ProjectRoot) {
		return Launch{}, fmt.Errorf("%w: project root must be an absolute path", ErrInvalid)
	}
	if info, err := os.Stat(l.ProjectRoot); err != nil || !info.IsDir() {
		return Launch{}, fmt.Errorf("%w: project root is not a directory: %s", ErrInvalid, l.ProjectRoot)
	}
	switch l.Provider {
	case "codex", "claude", "antigravity":
	default:
		return Launch{}, fmt.Errorf("%w: provider %q", ErrInvalid, l.Provider)
	}
	if l.Alias == "" {
		return Launch{}, fmt.Errorf("%w: alias is empty", ErrInvalid)
	}
	l.ID, l.State = s.newID("lch"), "requested"
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, l.ControllerID); err != nil {
			return err
		}
		var used int
		if l.How == "" {
			if err := tx.QueryRow(`SELECT (SELECT count(*) FROM sessions WHERE controller_id = ? AND alias = ? AND retired_at IS NULL)
+ (SELECT count(*) FROM launches WHERE controller_id = ? AND alias = ? AND state IN ('requested', 'spawned'))`,
				l.ControllerID, l.Alias, l.ControllerID, l.Alias).Scan(&used); err != nil {
				return err
			}
			if used > 0 {
				return fmt.Errorf("%w: %q", ErrAliasInUse, l.Alias)
			}
		} else {
			if err := sessionScope(tx, l.ControllerID, l.Continues.SessionID); err != nil {
				return err
			}
			if err := tx.QueryRow(`SELECT count(*) FROM launches WHERE continues_session = ? AND state IN ('requested', 'spawned')`,
				l.Continues.SessionID).Scan(&used); err != nil {
				return err
			}
			if used > 0 {
				return fmt.Errorf("%w: session %s is already being started again", ErrInvalid, l.Continues.SessionID)
			}
		}
		now := s.stamp()
		var continues, epoch, how any
		if l.How != "" {
			continues, epoch, how = l.Continues.SessionID, l.Continues.Epoch, l.How
		}
		if _, err := tx.Exec(`INSERT INTO launches (launch_id, controller_id, provider, project_root, alias, native_id, state, continues_session,
continues_epoch, continuation, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 'requested', ?, ?, ?, ?, ?)`, l.ID, l.ControllerID, l.Provider,
			l.ProjectRoot, l.Alias, nullable(l.NativeID), continues, epoch, how, now, now); err != nil {
			return err
		}
		return s.event(tx, l.ControllerID, "launch.requested", l.ID, l)
	})
	return l, err
}

// UpdateLaunch moves a launch forward: spawned (pane known), bound (session made) or failed (with a reason).
func (s *Service) UpdateLaunch(ctx context.Context, l Launch) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE launches SET state = ?, pane_id = coalesce(?, pane_id), session_id = coalesce(?, session_id), reason = ?,
updated_at = ? WHERE launch_id = ? AND state IN ('requested', 'spawned')`, l.State, nullable(l.PaneID), nullable(l.SessionID),
			nullable(l.Reason), s.stamp(), l.ID); err != nil {
			return err
		}
		return s.event(tx, l.ControllerID, "launch."+l.State, l.ID, l)
	})
}

// OpenLaunches lists launches that did not finish (after a restart).
func (s *Service) OpenLaunches(ctx context.Context) ([]Launch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT launch_id, controller_id, provider, project_root, alias, coalesce(native_id, ''), state,
coalesce(pane_id, ''), coalesce(continues_session, ''), coalesce(continues_epoch, 0), coalesce(continuation, '')
FROM launches WHERE state IN ('requested', 'spawned') ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Launch
	for rows.Next() {
		var l Launch
		if err := rows.Scan(&l.ID, &l.ControllerID, &l.Provider, &l.ProjectRoot, &l.Alias, &l.NativeID, &l.State, &l.PaneID,
			&l.Continues.SessionID, &l.Continues.Epoch, &l.How); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return list, rows.Err()
}
