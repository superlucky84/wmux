// Package controller holds the control-plane rules: towers, sessions, memberships, and (in later steps) tasks,
// instructions and dispatch. Every state change is one database transaction that also appends an event.
package controller

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	// ErrNotFound reports an unknown tower or session.
	ErrNotFound = errors.New("not found")
	// ErrOutOfScope reports a request that names a session of another tower.
	ErrOutOfScope = errors.New("session belongs to another controller")
	// ErrStaleMembership reports a request bound to a membership epoch that is no longer active.
	ErrStaleMembership = errors.New("membership epoch is not active")
	// ErrAlreadyActive reports a rejoin for a session that is still a member.
	ErrAlreadyActive = errors.New("session already has an active membership")
	// ErrAliasInUse reports an alias that already names a live session of the same tower.
	ErrAliasInUse = errors.New("alias already names a live session of this controller")
	// ErrBindingChanged reports that the observed pane or conversation differs from the recorded binding.
	ErrBindingChanged = errors.New("pane or native conversation binding changed")
	// ErrInvalid reports a malformed request.
	ErrInvalid = errors.New("invalid request")
	// ErrUndeliverable reports an instruction for a session whose CLI nothing can be delivered to (DC-48).
	ErrUndeliverable = errors.New("nothing can be delivered to this session from the tower")
)

// Service applies control-plane changes to the product database.
type Service struct {
	db    *sql.DB
	now   func() time.Time
	newID func(prefix string) string
	// Undeliverable, when set (by the daemon), names why nothing can be delivered to a provider's running CLI
	// ("" when something can). A user's instruction to such a session is refused at registration (DC-48).
	Undeliverable func(provider string) string
}

// New wraps an open product database (store.Store.DB()).
func New(db *sql.DB) *Service {
	return &Service{db: db, now: time.Now, newID: randomID}
}

// SetNow overrides the clock used for timestamps (tests).
func (s *Service) SetNow(fn func() time.Time) {
	if fn != nil {
		s.now = fn
	}
}

func randomID(prefix string) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

// StampFormat is how times are stored: fixed width, so text order is time order (RFC3339Nano drops trailing zeros,
// which put "…00.1Z" after "…00.123Z"). It still parses as RFC3339Nano.
const StampFormat = "2006-01-02T15:04:05.000000000Z"

func (s *Service) stamp() string { return s.now().UTC().Format(StampFormat) }

// tx runs fn in one transaction. fn must not talk to providers: external acceptance is never part of a commit.
func (s *Service) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) event(tx *sql.Tx, controllerID, kind, subject string, body any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO events (controller_id, kind, subject_id, body, created_at) VALUES (?, ?, ?, ?, ?)",
		nullable(controllerID), kind, nullable(subject), string(encoded), s.stamp())
	return err
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// Controller is a tower: the unit that owns sessions, instructions and the automation/sharing policy.
type Controller struct {
	ID           string `json:"controller_id"`
	Name         string `json:"name"`
	MainProvider string `json:"main_provider,omitempty"`
	MainModel    string `json:"main_model,omitempty"`
	TmuxServer   string `json:"tmux_server,omitempty"`
}

// CreateController registers a new tower. Sharing starts off and automation starts running.
func (s *Service) CreateController(ctx context.Context, c Controller) (Controller, error) {
	if c.Name == "" {
		return Controller{}, fmt.Errorf("%w: controller name is empty", ErrInvalid)
	}
	c.ID = s.newID("ctl")
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO controllers (controller_id, name, main_provider, main_model, tmux_server, created_at)
VALUES (?, ?, ?, ?, ?, ?)`, c.ID, c.Name, nullable(c.MainProvider), nullable(c.MainModel), nullable(c.TmuxServer), s.stamp()); err != nil {
			return err
		}
		return s.event(tx, c.ID, "controller.created", c.ID, c)
	})
	if err != nil {
		return Controller{}, err
	}
	return c, nil
}

// Binding is what tied a membership to a pane and a native conversation when it was made.
type Binding struct {
	TmuxServer           string `json:"tmux_server,omitempty"`
	PaneID               string `json:"pane_id,omitempty"`
	PanePID              int    `json:"pane_pid,omitempty"`
	PaneStarted          string `json:"pane_started,omitempty"`
	AgentPID             int    `json:"agent_pid,omitempty"`
	AgentStarted         string `json:"agent_started,omitempty"`
	NativeConversationID string `json:"native_conversation_id,omitempty"`
}

// SessionRef names one membership of a session. Requests carry it so that a stale epoch can be refused.
type SessionRef struct {
	SessionID string `json:"session_id"`
	Epoch     int    `json:"epoch"`
}

// Invite registers a session with an immutable ID under a tower and starts membership epoch 1.
func (s *Service) Invite(ctx context.Context, controllerID, alias, provider string, binding Binding) (SessionRef, error) {
	if alias == "" {
		return SessionRef{}, fmt.Errorf("%w: alias is empty", ErrInvalid)
	}
	ref := SessionRef{SessionID: s.newID("ses"), Epoch: 1}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		var live int
		if err := tx.QueryRow("SELECT count(*) FROM sessions WHERE controller_id = ? AND alias = ? AND retired_at IS NULL",
			controllerID, alias).Scan(&live); err != nil {
			return err
		}
		if live > 0 {
			return fmt.Errorf("%w: %q", ErrAliasInUse, alias)
		}
		now := s.stamp()
		if _, err := tx.Exec("INSERT INTO sessions (session_id, controller_id, alias, provider, created_at) VALUES (?, ?, ?, ?, ?)",
			ref.SessionID, controllerID, alias, provider, now); err != nil {
			return err
		}
		if err := insertMembership(tx, ref, binding, now); err != nil {
			return err
		}
		return s.event(tx, controllerID, "session.invited", ref.SessionID,
			map[string]any{"session": ref, "alias": alias, "provider": provider, "binding": binding})
	})
	if err != nil {
		return SessionRef{}, err
	}
	return ref, nil
}

func insertMembership(tx *sql.Tx, ref SessionRef, b Binding, now string) error {
	positive := func(n int) any {
		if n > 0 {
			return n
		}
		return nil
	}
	_, err := tx.Exec(`INSERT INTO memberships (session_id, epoch, state, tmux_server, pane_id, pane_pid, pane_started,
agent_pid, agent_started, native_conversation_id, joined_at) VALUES (?, ?, 'active', ?, ?, ?, ?, ?, ?, ?, ?)`, ref.SessionID, ref.Epoch,
		nullable(b.TmuxServer), nullable(b.PaneID), positive(b.PanePID), nullable(b.PaneStarted), positive(b.AgentPID),
		nullable(b.AgentStarted), nullable(b.NativeConversationID), now)
	return err
}

// RecordedBinding returns the binding stored with a membership.
func (s *Service) RecordedBinding(ctx context.Context, ref SessionRef) (Binding, error) {
	var b Binding
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		b, err = recordedBinding(tx, ref)
		return err
	})
	return b, err
}

func recordedBinding(tx *sql.Tx, ref SessionRef) (Binding, error) {
	var server, pane, started, agentStarted, native sql.NullString
	var pid, agentPID sql.NullInt64
	err := tx.QueryRow(`SELECT tmux_server, pane_id, pane_pid, pane_started, agent_pid, agent_started, native_conversation_id
FROM memberships WHERE session_id = ? AND epoch = ?`, ref.SessionID, ref.Epoch).Scan(&server, &pane, &pid, &started, &agentPID,
		&agentStarted, &native)
	if errors.Is(err, sql.ErrNoRows) {
		return Binding{}, fmt.Errorf("%w: membership %s/%d", ErrNotFound, ref.SessionID, ref.Epoch)
	}
	return Binding{TmuxServer: server.String, PaneID: pane.String, PanePID: int(pid.Int64), PaneStarted: started.String,
		AgentPID: int(agentPID.Int64), AgentStarted: agentStarted.String, NativeConversationID: native.String}, err
}

func requireController(tx *sql.Tx, controllerID string) error {
	var n int
	if err := tx.QueryRow("SELECT count(*) FROM controllers WHERE controller_id = ? AND deleted_at IS NULL", controllerID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: controller %q", ErrNotFound, controllerID)
	}
	return nil
}

// sessionScope checks that the session exists, is not retired, and belongs to controllerID.
func sessionScope(tx *sql.Tx, controllerID, sessionID string) error {
	var owner string
	var retired sql.NullString
	err := tx.QueryRow("SELECT controller_id, retired_at FROM sessions WHERE session_id = ?", sessionID).Scan(&owner, &retired)
	if errors.Is(err, sql.ErrNoRows) || retired.Valid {
		return fmt.Errorf("%w: session %q", ErrNotFound, sessionID)
	}
	if err != nil {
		return err
	}
	if owner != controllerID {
		return ErrOutOfScope
	}
	return nil
}

// activeEpoch returns the session's active epoch, or 0 when it is not a member.
func activeEpoch(tx *sql.Tx, sessionID string) (int, error) {
	var epoch int
	err := tx.QueryRow("SELECT epoch FROM memberships WHERE session_id = ? AND state = 'active'", sessionID).Scan(&epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return epoch, err
}

// requireActive refuses a reference whose epoch is not the session's active membership.
func requireActive(tx *sql.Tx, controllerID string, ref SessionRef) error {
	if err := sessionScope(tx, controllerID, ref.SessionID); errors.Is(err, ErrNotFound) {
		// A removed session has no active membership either. Saying so keeps a daemon pass that was looking at it
		// from failing (it stops the daemon on any other error); clients still get "not_found".
		return fmt.Errorf("%w (%w)", err, ErrStaleMembership)
	} else if err != nil {
		return err
	}
	epoch, err := activeEpoch(tx, ref.SessionID)
	if err != nil {
		return err
	}
	if epoch == 0 || epoch != ref.Epoch {
		return fmt.Errorf("%w: session %s epoch %d (active %d)", ErrStaleMembership, ref.SessionID, ref.Epoch, epoch)
	}
	return nil
}

// Exclude ends the membership: wmux stops managing the session but the agent keeps running (IC-12). Ready instructions
// for that membership are held as waiting_target; rules still waiting for their condition keep waiting and are held
// when it is met. A later rejoin is a new epoch, so none of them is resumed by it.
func (s *Service) Exclude(ctx context.Context, controllerID string, ref SessionRef, reason string) (held int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, controllerID, ref); err != nil {
			return err
		}
		now := s.stamp()
		if _, err := tx.Exec("UPDATE memberships SET state = 'excluded', ended_at = ? WHERE session_id = ? AND epoch = ?",
			now, ref.SessionID, ref.Epoch); err != nil {
			return err
		}
		// An agent's messages to or from the excluded session are not held for a rejoin: they are cancelled (9.1).
		if _, err := tx.Exec(`UPDATE instructions SET state = 'cancelled', updated_at = ? WHERE origin = 'autonomous'
AND state IN ('registered', 'waiting_condition', 'waiting_target', 'not_sent') AND (target_session_id = ? OR sender_session_id = ?)`,
			now, ref.SessionID, ref.SessionID); err != nil {
			return err
		}
		result, err := tx.Exec(`UPDATE instructions SET state = 'waiting_target', updated_at = ?
WHERE target_session_id = ? AND target_epoch = ? AND state = 'registered'`, now, ref.SessionID, ref.Epoch)
		if err != nil {
			return err
		}
		n, _ := result.RowsAffected()
		held = int(n)
		return s.event(tx, controllerID, "session.excluded", ref.SessionID,
			map[string]any{"session": ref, "reason": reason, "held_instructions": held})
	})
	return held, err
}

// RenameSession changes the alias of a live session in a tower without affecting its immutable session_id,
// membership, or queued instructions. The old alias becomes immediately reusable by other sessions.
func (s *Service) RenameSession(ctx context.Context, controllerID, sessionID, newAlias string) (oldAlias string, err error) {
	newAlias = strings.TrimSpace(newAlias)
	if newAlias == "" || strings.ContainsFunc(newAlias, unicode.IsSpace) {
		return "", fmt.Errorf("%w: 공백 없는 별칭을 입력하세요", ErrInvalid)
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		var owner string
		var retired sql.NullString
		err := tx.QueryRow("SELECT controller_id, alias, retired_at FROM sessions WHERE session_id = ?", sessionID).Scan(&owner, &oldAlias, &retired)
		if errors.Is(err, sql.ErrNoRows) || retired.Valid {
			return fmt.Errorf("%w: session %q", ErrNotFound, sessionID)
		}
		if err != nil {
			return err
		}
		if owner != controllerID {
			return ErrOutOfScope
		}
		if oldAlias == newAlias {
			return nil
		}
		var conflict int
		if err := tx.QueryRow("SELECT count(*) FROM sessions WHERE controller_id = ? AND alias = ? AND retired_at IS NULL AND session_id != ?",
			controllerID, newAlias, sessionID).Scan(&conflict); err != nil {
			return err
		}
		if conflict > 0 {
			return fmt.Errorf("%w: %q", ErrAliasInUse, newAlias)
		}
		if _, err := tx.Exec("UPDATE sessions SET alias = ? WHERE session_id = ?", newAlias, sessionID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "session.renamed", sessionID, map[string]any{
			"session_id": sessionID,
			"old_alias":  oldAlias,
			"alias":      newAlias,
		})
	})
	return oldAlias, err
}

// MaxSessionRoleLen bounds the rune length of a session's short role tag/note.
const MaxSessionRoleLen = 80

// SetSessionRole sets or clears (empty string) a live session's short role tag/note without affecting its
// membership, native conversation binding, or queue.
func (s *Service) SetSessionRole(ctx context.Context, controllerID, sessionID, role string) (alias, normalized string, err error) {
	normalized = strings.Join(strings.Fields(role), " ")
	if strings.ContainsFunc(normalized, unicode.IsControl) {
		return "", "", fmt.Errorf("%w: 역할 태그에는 제어 문자를 포함할 수 없습니다", ErrInvalid)
	}
	if utf8.RuneCountInString(normalized) > MaxSessionRoleLen {
		return "", "", fmt.Errorf("%w: 역할 태그는 %d자 이내로 입력하세요", ErrInvalid, MaxSessionRoleLen)
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		var owner string
		var oldRole, retired sql.NullString
		err := tx.QueryRow("SELECT controller_id, alias, role, retired_at FROM sessions WHERE session_id = ?", sessionID).Scan(&owner, &alias, &oldRole, &retired)
		if errors.Is(err, sql.ErrNoRows) || retired.Valid {
			return fmt.Errorf("%w: session %q", ErrNotFound, sessionID)
		}
		if err != nil {
			return err
		}
		if owner != controllerID {
			return ErrOutOfScope
		}
		if oldRole.String == normalized {
			return nil
		}
		if _, err := tx.Exec("UPDATE sessions SET role = ? WHERE session_id = ?", nullable(normalized), sessionID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "session.role_updated", sessionID, map[string]any{
			"session_id": sessionID,
			"alias":      alias,
			"role":       normalized,
		})
	})
	return alias, normalized, err
}

// SetSessionTmuxName caches the live tmux session name for a session when it changes (no timeline noise).
func (s *Service) SetSessionTmuxName(ctx context.Context, controllerID, sessionID, tmuxSession string) (bool, error) {
	tmuxSession = strings.TrimSpace(tmuxSession)
	changed := false
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := sessionScope(tx, controllerID, sessionID); err != nil {
			return err
		}
		var current sql.NullString
		if err := tx.QueryRow("SELECT tmux_session FROM sessions WHERE session_id = ?", sessionID).Scan(&current); err != nil {
			return err
		}
		if current.String == tmuxSession {
			return nil
		}
		if _, err := tx.Exec("UPDATE sessions SET tmux_session = ? WHERE session_id = ?", nullable(tmuxSession), sessionID); err != nil {
			return err
		}
		changed = true
		return s.event(tx, controllerID, "session.tmux_updated", sessionID, map[string]any{
			"session_id":   sessionID,
			"tmux_session": tmuxSession,
		})
	})
	return changed, err
}

func loadLiveTowerSessionsTx(tx *sql.Tx, controllerID string) (SessionSort, []SessionSummary, error) {
	var sortMode string
	err := tx.QueryRow("SELECT coalesce(session_sort, 'created') FROM controllers WHERE controller_id = ? AND deleted_at IS NULL",
		controllerID).Scan(&sortMode)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, fmt.Errorf("%w: controller %q", ErrNotFound, controllerID)
	}
	if err != nil {
		return "", nil, err
	}
	mode := SessionSort(sortMode)
	if !ValidSessionSort(mode) {
		mode = SessionSortCreated
	}
	if mode == SessionSortRecent {
		// This order depends on activity and replies, which only the full summary has.
		towers, err := towersTx(tx)
		if err != nil {
			return "", nil, err
		}
		for _, t := range towers {
			if t.ID == controllerID {
				return mode, t.Sessions, nil
			}
		}
		return "", nil, fmt.Errorf("%w: controller %q", ErrNotFound, controllerID)
	}
	rows, err := tx.Query(`SELECT session_id, alias, coalesce(project_root, ''), coalesce(tmux_session, ''), sort_order
FROM sessions WHERE controller_id = ? AND retired_at IS NULL ORDER BY created_at, session_id`, controllerID)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	var list []SessionSummary
	for rows.Next() {
		var item SessionSummary
		if err := rows.Scan(&item.SessionID, &item.Alias, &item.ProjectRoot, &item.TmuxSession, &item.SortOrder); err != nil {
			return "", nil, err
		}
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return "", nil, err
	}
	sortTowerSessions(mode, list)
	return mode, list, nil
}

// SetSessionSort updates how a tower orders and groups its session list. Switching into manual mode for the first
// time seeds dense sort_order values from the current displayed order so the list does not jump; if a manual order
// already exists, it is preserved and newly invited sessions are appended at the end.
func (s *Service) SetSessionSort(ctx context.Context, controllerID string, mode SessionSort) error {
	if !ValidSessionSort(mode) {
		return fmt.Errorf("%w: 지원하지 않는 정렬 모드입니다: %q (created, tmux, project, recent, manual)", ErrInvalid, mode)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		curMode, list, err := loadLiveTowerSessionsTx(tx, controllerID)
		if err != nil {
			return err
		}
		if curMode == mode {
			return nil
		}
		if mode == SessionSortManual {
			maxOrder := 0
			for _, item := range list {
				if item.SortOrder > maxOrder {
					maxOrder = item.SortOrder
				}
			}
			if maxOrder == 0 {
				// First time entering manual mode: seed 1..N from the current displayed order so the list does not jump.
				for i, item := range list {
					if _, err := tx.Exec("UPDATE sessions SET sort_order = ? WHERE session_id = ?", i+1, item.SessionID); err != nil {
						return err
					}
				}
			} else {
				// Preserve existing manual order and append only newly invited sessions without a sort_order yet.
				next := maxOrder + 1
				for _, item := range list {
					if item.SortOrder <= 0 {
						if _, err := tx.Exec("UPDATE sessions SET sort_order = ? WHERE session_id = ?", next, item.SessionID); err != nil {
							return err
						}
						next++
					}
				}
			}
		}
		if _, err := tx.Exec("UPDATE controllers SET session_sort = ? WHERE controller_id = ?", string(mode), controllerID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "controller.session_sort", controllerID, map[string]any{"session_sort": mode})
	})
}

// MoveSession repositions a live session to 0-based index within its tower and switches the tower to manual sort.
func (s *Service) MoveSession(ctx context.Context, controllerID, sessionID string, index int) (alias string, newIndex int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := sessionScope(tx, controllerID, sessionID); err != nil {
			return err
		}
		curMode, list, err := loadLiveTowerSessionsTx(tx, controllerID)
		if err != nil {
			return err
		}
		from := -1
		for i, item := range list {
			if item.SessionID == sessionID {
				from = i
				alias = item.Alias
				break
			}
		}
		if from < 0 {
			return fmt.Errorf("%w: session %q", ErrNotFound, sessionID)
		}
		if index < 0 {
			index = 0
		}
		if index >= len(list) {
			index = len(list) - 1
		}
		newIndex = index
		if from == index && curMode == SessionSortManual {
			return nil
		}
		moved := list[from]
		without := append(append([]SessionSummary{}, list[:from]...), list[from+1:]...)
		reordered := make([]SessionSummary, 0, len(list))
		reordered = append(reordered, without[:index]...)
		reordered = append(reordered, moved)
		reordered = append(reordered, without[index:]...)
		for i, item := range reordered {
			if _, err := tx.Exec("UPDATE sessions SET sort_order = ? WHERE session_id = ?", i+1, item.SessionID); err != nil {
				return err
			}
		}
		if curMode != SessionSortManual {
			if _, err := tx.Exec("UPDATE controllers SET session_sort = 'manual' WHERE controller_id = ?", controllerID); err != nil {
				return err
			}
		}
		return s.event(tx, controllerID, "session.moved", sessionID, map[string]any{
			"session_id": sessionID,
			"alias":      alias,
			"index":      index,
		})
	})
	return alias, newIndex, err
}

// TransferSession atomically excludes and retires an active session from fromControllerID and invites the
// same live pane into toControllerID as a new session. If any precondition fails (dispatching instruction in
// flight, target alias already in use, stale membership), the transaction rolls back and the source tower is untouched.
func (s *Service) TransferSession(ctx context.Context, fromControllerID string, fromRef SessionRef,
	toControllerID, alias, provider string, binding Binding) (SessionRef, error) {
	alias = strings.TrimSpace(alias)
	if alias == "" || strings.ContainsFunc(alias, unicode.IsSpace) {
		return SessionRef{}, fmt.Errorf("%w: 공백 없는 별칭을 입력하세요", ErrInvalid)
	}
	if fromControllerID == "" || toControllerID == "" || fromControllerID == toControllerID {
		return SessionRef{}, fmt.Errorf("%w: 같은 관제탑으로는 옮길 수 없습니다", ErrInvalid)
	}
	newRef := SessionRef{SessionID: s.newID("ses"), Epoch: 1}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, fromControllerID); err != nil {
			return err
		}
		if err := requireController(tx, toControllerID); err != nil {
			return err
		}
		if err := requireActive(tx, fromControllerID, fromRef); err != nil {
			return err
		}
		var oldAlias string
		var retired sql.NullString
		if err := tx.QueryRow("SELECT alias, retired_at FROM sessions WHERE session_id = ?", fromRef.SessionID).Scan(&oldAlias, &retired); err != nil {
			return err
		}
		if retired.Valid {
			return fmt.Errorf("%w: session %q", ErrNotFound, fromRef.SessionID)
		}
		var inFlight int
		if err := tx.QueryRow("SELECT count(*) FROM instructions WHERE target_session_id = ? AND state = 'dispatching'", fromRef.SessionID).Scan(&inFlight); err != nil {
			return err
		}
		if inFlight > 0 {
			return fmt.Errorf("%w: 전송 중인 지시가 있어 지금 다른 관제탑으로 옮길 수 없습니다", ErrInvalid)
		}
		var live int
		if err := tx.QueryRow("SELECT count(*) FROM sessions WHERE controller_id = ? AND alias = ? AND retired_at IS NULL",
			toControllerID, alias).Scan(&live); err != nil {
			return err
		}
		if live > 0 {
			return fmt.Errorf("%w: %q", ErrAliasInUse, alias)
		}
		now := s.stamp()
		if _, err := tx.Exec("UPDATE memberships SET state = 'excluded', ended_at = ? WHERE session_id = ? AND epoch = ?",
			now, fromRef.SessionID, fromRef.Epoch); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE instructions SET state = 'cancelled', updated_at = ? WHERE origin = 'autonomous'
AND state IN ('registered', 'waiting_condition', 'waiting_target', 'not_sent') AND (target_session_id = ? OR sender_session_id = ?)`,
			now, fromRef.SessionID, fromRef.SessionID); err != nil {
			return err
		}
		cancelledRes, err := tx.Exec(`UPDATE instructions SET state = 'cancelled', updated_at = ?
WHERE target_session_id = ? AND state IN ('registered', 'waiting_condition', 'waiting_target', 'not_sent')`,
			now, fromRef.SessionID)
		if err != nil {
			return err
		}
		cancelled, _ := cancelledRes.RowsAffected()
		if _, err := tx.Exec("UPDATE sessions SET retired_at = ? WHERE session_id = ?", now, fromRef.SessionID); err != nil {
			return err
		}
		if err := s.event(tx, fromControllerID, "session.excluded", fromRef.SessionID, map[string]any{
			"session":           fromRef,
			"reason":            "transferred",
			"held_instructions": int(cancelled),
			"transferred_to":    toControllerID,
		}); err != nil {
			return err
		}
		if err := s.event(tx, fromControllerID, "session.retired", fromRef.SessionID, map[string]any{
			"session_id":     fromRef.SessionID,
			"alias":          oldAlias,
			"transferred_to": toControllerID,
		}); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO sessions (session_id, controller_id, alias, provider, created_at) VALUES (?, ?, ?, ?, ?)",
			newRef.SessionID, toControllerID, alias, provider, now); err != nil {
			return err
		}
		if err := insertMembership(tx, newRef, binding, now); err != nil {
			return err
		}
		return s.event(tx, toControllerID, "session.invited", newRef.SessionID, map[string]any{
			"session":          newRef,
			"alias":            alias,
			"provider":         provider,
			"binding":          binding,
			"transferred_from": fromControllerID,
		})
	})
	if err != nil {
		return SessionRef{}, err
	}
	return newRef, nil
}

// RetireSession removes an already-excluded session from the tower's list and frees its alias for reuse.
// Historical records remain intact for audit integrity and the underlying CLI process is never touched.
func (s *Service) RetireSession(ctx context.Context, controllerID, sessionID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		var owner, alias string
		var retired sql.NullString
		err := tx.QueryRow("SELECT controller_id, alias, retired_at FROM sessions WHERE session_id = ?", sessionID).Scan(&owner, &alias, &retired)
		if errors.Is(err, sql.ErrNoRows) || retired.Valid {
			return fmt.Errorf("%w: session %q", ErrNotFound, sessionID)
		}
		if err != nil {
			return err
		}
		if owner != controllerID {
			return ErrOutOfScope
		}
		active, err := activeEpoch(tx, sessionID)
		if err != nil {
			return err
		}
		if active != 0 {
			return fmt.Errorf("%w: 먼저 세션을 관제에서 제외한 뒤 삭제하세요", ErrAlreadyActive)
		}
		var inFlight int
		if err := tx.QueryRow("SELECT count(*) FROM instructions WHERE target_session_id = ? AND state = 'dispatching'", sessionID).Scan(&inFlight); err != nil {
			return err
		}
		if inFlight > 0 {
			return fmt.Errorf("%w: 전송 중인 지시가 있어 지금 삭제할 수 없습니다", ErrInvalid)
		}
		now := s.stamp()
		if _, err := tx.Exec(`UPDATE instructions SET state = 'cancelled', updated_at = ?
WHERE target_session_id = ? AND state IN ('registered', 'waiting_condition', 'waiting_target', 'not_sent')`, now, sessionID); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE sessions SET retired_at = ? WHERE session_id = ?", now, sessionID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "session.retired", sessionID, map[string]any{"session_id": sessionID, "alias": alias})
	})
}

// DeleteController soft-deletes a tower: ends active memberships without touching any running CLI process,
// cancels pending/held instructions, retires its sessions, and hides the tower from lists and snapshots.
func (s *Service) DeleteController(ctx context.Context, controllerID string) (excludedSessions int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var name string
		var deleted sql.NullString
		err := tx.QueryRow("SELECT name, deleted_at FROM controllers WHERE controller_id = ?", controllerID).Scan(&name, &deleted)
		if errors.Is(err, sql.ErrNoRows) || deleted.Valid {
			return fmt.Errorf("%w: controller %q", ErrNotFound, controllerID)
		}
		if err != nil {
			return err
		}
		var inFlight int
		if err := tx.QueryRow("SELECT count(*) FROM instructions WHERE controller_id = ? AND state = 'dispatching'", controllerID).Scan(&inFlight); err != nil {
			return err
		}
		if inFlight > 0 {
			return fmt.Errorf("%w: 전송 중인 지시가 있어 지금 관제탑을 삭제할 수 없습니다", ErrInvalid)
		}
		now := s.stamp()
		res, err := tx.Exec(`UPDATE memberships SET state = 'excluded', ended_at = ?
WHERE state = 'active' AND session_id IN (SELECT session_id FROM sessions WHERE controller_id = ?)`, now, controllerID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		excludedSessions = int(n)
		if _, err := tx.Exec(`UPDATE instructions SET state = 'cancelled', updated_at = ?
WHERE controller_id = ? AND state IN ('registered', 'waiting_condition', 'waiting_target', 'not_sent')`, now, controllerID); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE sessions SET retired_at = ? WHERE controller_id = ? AND retired_at IS NULL", now, controllerID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE controllers SET deleted_at = ?, automation_paused = 1, paused_reason = 'deleted',
sharing_enabled = 0, main_read_replies = 0, auto_complete = 0, auto_complete_enabled_at = NULL,
auto_relay = 0, auto_relay_enabled_at = NULL, relay_halted_reason = '',
auto_promote = 0, auto_promote_enabled_at = NULL
WHERE controller_id = ?`, now, controllerID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "controller.deleted", controllerID,
			map[string]any{"controller_id": controllerID, "name": name, "excluded_sessions": excludedSessions})
	})
	return excludedSessions, err
}

// Rejoin starts a new membership epoch for a session that is not currently a member.
func (s *Service) Rejoin(ctx context.Context, controllerID, sessionID string, binding Binding) (SessionRef, error) {
	var ref SessionRef
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := sessionScope(tx, controllerID, sessionID); err != nil {
			return err
		}
		active, err := activeEpoch(tx, sessionID)
		if err != nil {
			return err
		}
		if active != 0 {
			return ErrAlreadyActive
		}
		var last int
		if err := tx.QueryRow("SELECT max(epoch) FROM memberships WHERE session_id = ?", sessionID).Scan(&last); err != nil {
			return err
		}
		ref = SessionRef{SessionID: sessionID, Epoch: last + 1}
		if err := insertMembership(tx, ref, binding, s.stamp()); err != nil {
			return err
		}
		return s.event(tx, controllerID, "session.rejoined", sessionID, map[string]any{"session": ref, "binding": binding})
	})
	if err != nil {
		return SessionRef{}, err
	}
	return ref, nil
}

// Verify checks a request against the active membership and, when observed is given, against the recorded binding.
// A pane reused by another process or a switched native conversation is reported as ErrBindingChanged and never
// silently re-bound.
func (s *Service) Verify(ctx context.Context, controllerID string, ref SessionRef, observed *Binding) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, controllerID, ref); err != nil {
			return err
		}
		if observed == nil {
			return nil
		}
		recorded, err := recordedBinding(tx, ref)
		if err != nil {
			return err
		}
		if recorded != *observed {
			return ErrBindingChanged
		}
		return nil
	})
}

// SetSharing turns the sharing policy on or off and advances the policy generation. Turning it off cancels
// autonomous messages that have not been handed to the provider; explicit user rules and relays are not affected.
func (s *Service) SetSharing(ctx context.Context, controllerID string, enabled bool) (cancelled int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		flag := 0
		if enabled {
			flag = 1
		}
		if _, err := tx.Exec("UPDATE controllers SET sharing_enabled = ?, policy_generation = policy_generation + 1 WHERE controller_id = ?",
			flag, controllerID); err != nil {
			return err
		}
		if !enabled {
			result, err := tx.Exec(`UPDATE instructions SET state = 'cancelled', updated_at = ? WHERE controller_id = ? AND origin = 'autonomous'
AND state IN ('registered', 'waiting_condition', 'waiting_target', 'not_sent')`, s.stamp(), controllerID)
			if err != nil {
				return err
			}
			n, _ := result.RowsAffected()
			cancelled = int(n)
		}
		return s.event(tx, controllerID, "controller.sharing", controllerID,
			map[string]any{"sharing_enabled": enabled, "cancelled_autonomous": cancelled})
	})
	return cancelled, err
}

// SetAutomationPaused pauses or resumes new automatic deliveries of a tower. Pausing does not recall anything the
// provider already took.
func (s *Service) SetAutomationPaused(ctx context.Context, controllerID string, paused bool, reason string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		flag := 0
		if paused {
			flag = 1
		}
		// paused_at keeps the start of a pause (a second pause does not move it): what the user sends after it still goes.
		if _, err := tx.Exec(`UPDATE controllers SET automation_paused = ?, paused_reason = ?,
paused_at = CASE WHEN ? = 0 THEN NULL WHEN automation_paused = 1 AND paused_at IS NOT NULL THEN paused_at ELSE ? END WHERE controller_id = ?`,
			flag, nullable(reason), flag, s.stamp(), controllerID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "controller.automation", controllerID, map[string]any{"paused": paused, "reason": reason})
	})
}

const (
	// DefaultAutoCompleteAfterSec is the default continuous post-reply idle grace before opt-in auto-completion.
	DefaultAutoCompleteAfterSec = 30
	// MinAutoCompleteAfterSec and MaxAutoCompleteAfterSec bound user-configured idle grace durations.
	MinAutoCompleteAfterSec = 5
	MaxAutoCompleteAfterSec = 3600
)

// SetMain picks the main agent of a tower that has none, or another model of the same service, so a mistyped model
// can be corrected (RQ-56). Another service is refused: what happens to the conversation is not decided yet (RQ-42).
// Setting the same main again changes nothing.
func (s *Service) SetMain(ctx context.Context, controllerID, provider, model string) error {
	if provider == "" {
		return fmt.Errorf("%w: 메인 서비스를 지정해 주세요", ErrInvalid)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		var current, currentModel string
		if err := tx.QueryRow("SELECT coalesce(main_provider, ''), coalesce(main_model, '') FROM controllers WHERE controller_id = ?",
			controllerID).Scan(&current, &currentModel); err != nil {
			return err
		}
		if current == provider && currentModel == model {
			return nil
		}
		if current != "" && current != provider {
			return fmt.Errorf("%w: 이미 메인(%s)이 있는 관제탑입니다. 다른 서비스로 바꾸는 기능은 아직 없습니다", ErrInvalid,
				strings.TrimSpace(current+" "+currentModel))
		}
		if _, err := tx.Exec("UPDATE controllers SET main_provider = ?, main_model = ? WHERE controller_id = ?",
			provider, nullable(model), controllerID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "controller.main_set", controllerID, map[string]any{"main_provider": provider, "main_model": model})
	})
}

// SetMainReadReplies toggles opt-in bounded reply sharing with the tower's main agent (default OFF; DESIGN 12.6 #4).
func (s *Service) SetMainReadReplies(ctx context.Context, controllerID string, enabled bool) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		flag := 0
		if enabled {
			flag = 1
		}
		if _, err := tx.Exec("UPDATE controllers SET main_read_replies = ?, policy_generation = policy_generation + 1 WHERE controller_id = ?",
			flag, controllerID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "controller.main_read_replies", controllerID, map[string]any{"enabled": enabled})
	})
}

// SetAutoComplete toggles opt-in estimated auto-completion after continuous post-reply idle (default OFF; DESIGN 16.2).
// When afterSec is 0, the tower's existing delay (default 30s) is kept. Enabling records auto_complete_enabled_at so
// tasks whose replies were captured before enabling are never retroactively completed.
func (s *Service) SetAutoComplete(ctx context.Context, controllerID string, enabled bool, afterSec int) (int, error) {
	if afterSec < 0 || (afterSec > 0 && (afterSec < MinAutoCompleteAfterSec || afterSec > MaxAutoCompleteAfterSec)) {
		return 0, fmt.Errorf("%w: 자동 완료 대기 시간은 %d~%d초 범위여야 합니다", ErrInvalid, MinAutoCompleteAfterSec, MaxAutoCompleteAfterSec)
	}
	var effective int
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var wasEnabled int
		var currentAfter int
		var enabledAt sql.NullString
		err := tx.QueryRow(`SELECT auto_complete, auto_complete_after_sec, auto_complete_enabled_at
FROM controllers WHERE controller_id = ? AND deleted_at IS NULL`, controllerID).Scan(&wasEnabled, &currentAfter, &enabledAt)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: controller %q", ErrNotFound, controllerID)
		}
		if err != nil {
			return err
		}
		effective = currentAfter
		if effective <= 0 {
			effective = DefaultAutoCompleteAfterSec
		}
		if afterSec > 0 {
			effective = afterSec
		}
		flag := 0
		var nextEnabledAt any
		if enabled {
			flag = 1
			if wasEnabled == 1 && enabledAt.Valid && enabledAt.String != "" {
				nextEnabledAt = enabledAt.String
			} else {
				nextEnabledAt = s.stamp()
			}
		}
		if _, err := tx.Exec(`UPDATE controllers SET auto_complete = ?, auto_complete_after_sec = ?, auto_complete_enabled_at = ?,
policy_generation = policy_generation + 1 WHERE controller_id = ?`, flag, effective, nextEnabledAt, controllerID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "controller.auto_complete", controllerID, map[string]any{
			"enabled":   enabled,
			"after_sec": effective,
		})
	})
	return effective, err
}

// ActivePaneInfo describes the active membership bound to a tmux pane across towers.
type ActivePaneInfo struct {
	ControllerID        string
	TowerName           string
	SessionRef          SessionRef
	Alias               string
	PendingInstructions int
}

// ActivePaneDetails returns the tower, alias, and pending instruction count of the active membership bound to a pane.
func (s *Service) ActivePaneDetails(ctx context.Context, serverKey, paneID string) (info ActivePaneInfo, found bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		e := tx.QueryRow(`SELECT s.controller_id, c.name, m.session_id, m.epoch, s.alias,
(SELECT count(*) FROM instructions i WHERE i.target_session_id = s.session_id
  AND i.state IN ('registered', 'waiting_condition', 'waiting_target', 'not_sent'))
FROM memberships m
JOIN sessions s ON s.session_id = m.session_id
JOIN controllers c ON c.controller_id = s.controller_id
WHERE m.state = 'active' AND m.tmux_server = ? AND m.pane_id = ? AND c.deleted_at IS NULL AND s.retired_at IS NULL`,
			serverKey, paneID).Scan(&info.ControllerID, &info.TowerName, &info.SessionRef.SessionID, &info.SessionRef.Epoch, &info.Alias, &info.PendingInstructions)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		found = e == nil
		return e
	})
	return info, found, err
}

// ActiveByPane finds the live membership bound to a pane of a tmux server, if any.
func (s *Service) ActiveByPane(ctx context.Context, serverKey, paneID string) (controllerID string, ref SessionRef, found bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		e := tx.QueryRow(`SELECT s.controller_id, m.session_id, m.epoch FROM memberships m JOIN sessions s ON s.session_id = m.session_id
WHERE m.state = 'active' AND m.tmux_server = ? AND m.pane_id = ?`, serverKey, paneID).Scan(&controllerID, &ref.SessionID, &ref.Epoch)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		found = e == nil
		return e
	})
	return controllerID, ref, found, err
}
