package controller

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/superlucky84/wmux/internal/providers"
)

// Event is one committed state change, in commit order.
type Event struct {
	Seq          int64           `json:"seq"`
	ControllerID string          `json:"controller_id,omitempty"`
	Kind         string          `json:"kind"`
	Subject      string          `json:"subject_id,omitempty"`
	Body         json.RawMessage `json:"body"`
	CreatedAt    string          `json:"created_at"`
}

// SessionSort controls how a tower orders and groups its member sessions.
type SessionSort string

const (
	SessionSortCreated SessionSort = "created"
	SessionSortTmux    SessionSort = "tmux"
	SessionSortProject SessionSort = "project"
	SessionSortRecent  SessionSort = "recent" // what waits for the user, new replies, then the newest reply first
	SessionSortManual  SessionSort = "manual"
)

// ValidSessionSort reports whether mode is a supported session list sort mode.
func ValidSessionSort(mode SessionSort) bool {
	switch mode {
	case SessionSortCreated, SessionSortTmux, SessionSortProject, SessionSortRecent, SessionSortManual:
		return true
	}
	return false
}

// TowerSummary is one tower in the list layer: its settings and the minimum metadata of its member sessions.
type TowerSummary struct {
	Controller
	AutomationPaused     bool             `json:"automation_paused"`
	PausedReason         string           `json:"paused_reason,omitempty"`
	SharingEnabled       bool             `json:"sharing_enabled"`
	MainReadReplies      bool             `json:"main_read_replies,omitempty"`
	AutoComplete         bool             `json:"auto_complete,omitempty"`
	AutoCompleteAfterSec int              `json:"auto_complete_after_sec,omitempty"`
	AutoCompleteSince    string           `json:"auto_complete_since,omitempty"`
	AutoRelay            bool             `json:"auto_relay,omitempty"`
	RelayThresholdPct    int              `json:"relay_threshold_pct,omitempty"`
	RelayHaltedReason    string           `json:"relay_halted_reason,omitempty"`
	RelayDraining        int              `json:"relay_draining,omitempty"`
	AutoPromote          bool             `json:"auto_promote,omitempty"`
	AutoPromoteAfterSec  int              `json:"auto_promote_after_sec,omitempty"`
	SessionSort          SessionSort      `json:"session_sort,omitempty"`
	PolicyGeneration     int              `json:"policy_generation"`
	Sessions             []SessionSummary `json:"sessions"`
	Attention            int              `json:"attention"`
	Unread               int              `json:"unread,omitempty"`
}

// SessionSummary is what the list layer shows for a session. It carries no conversation content.
type SessionSummary struct {
	SessionID string `json:"session_id"`
	// Number is what `!N`, the 1-9 keys and the main agent call this session. It follows the shown order, except in
	// the recent order, which changes by itself: there it stays the invite order, so a number keeps its session.
	Number                  int       `json:"number,omitempty"`
	Alias                   string    `json:"alias"`
	Role                    string    `json:"role,omitempty"`
	Provider                string    `json:"provider"`
	ProjectRoot             string    `json:"project_root,omitempty"`
	GitBranch               string    `json:"git_branch,omitempty"`
	GitWorktree             bool      `json:"git_worktree,omitempty"`
	TmuxSession             string    `json:"tmux_session,omitempty"`
	SortOrder               int       `json:"sort_order,omitempty"`
	Epoch                   int       `json:"epoch,omitempty"` // 0 when not a member
	Activity                Activity  `json:"activity"`
	IdleSince               string    `json:"idle_since,omitempty"`
	TaskState               TaskState `json:"task_state,omitempty"`
	TaskCompletionEstimated bool      `json:"task_completion_estimated,omitempty"`
	// PairingPending marks a Codex membership whose issued code has not been verified yet.
	PairingPending bool `json:"pairing_pending,omitempty"`
	// PairingCode holds the active one-time join code while PairingPending is true, cleared once verified.
	PairingCode string `json:"pairing_code,omitempty"`
	// LastReplyID and LastReplyAt identify the latest reply snapshot captured for the active membership.
	LastReplyID string `json:"last_reply_id,omitempty"`
	LastReplyAt string `json:"last_reply_at,omitempty"`
	// UnreadReply is true when the active idle session has a newer reply than what the user has seen.
	UnreadReply bool `json:"unread_reply,omitempty"`
	// PendingHandoffIDs lists active instructions awaiting handoff/report from this session.
	PendingHandoffIDs []string `json:"pending_handoff_ids,omitempty"`
	// MissedHandoff marks that the session returned to idle after finishing a turn without calling wmux handoff/report.
	MissedHandoff    bool     `json:"missed_handoff,omitempty"`
	MissedHandoffIDs []string `json:"missed_handoff_ids,omitempty"`
	// MissedHandoffTo names the next holder of the first missed handoff; empty when the first missed one is a final
	// report, so the card can say which signal is missing (DC-61).
	MissedHandoffTo string `json:"missed_handoff_to,omitempty"`
	// HandoffAsking marks a session that ended its turn asking the user while a handoff or report waits on it.
	HandoffAsking    bool     `json:"handoff_asking,omitempty"`
	HandoffAskingIDs []string `json:"handoff_asking_ids,omitempty"`
	// Attention counts what needs the user: a wait for input or permission, an unknown delivery, a missed handoff, and so on.
	Attention int `json:"attention"`
}

// Snapshot is the full state a client needs, consistent with the events up to Seq.
type Snapshot struct {
	Seq          int64          `json:"seq"`
	Towers       []TowerSummary `json:"towers"`
	Instructions []Instruction  `json:"instructions"`
}

// Towers lists every tower with its sessions ordered by each tower's session_sort mode. Towers with the same name
// or project are never merged.
func (s *Service) Towers(ctx context.Context) ([]TowerSummary, error) {
	var towers []TowerSummary
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		towers, err = towersTx(tx)
		return err
	})
	return towers, err
}

func towersTx(tx *sql.Tx) ([]TowerSummary, error) {
	rows, err := tx.Query(`SELECT controller_id, name, coalesce(main_provider, ''), coalesce(main_model, ''), coalesce(tmux_server, ''),
automation_paused, coalesce(paused_reason, ''), sharing_enabled, main_read_replies, auto_complete, auto_complete_after_sec,
coalesce(auto_complete_enabled_at, ''), auto_relay, relay_threshold_pct, coalesce(relay_halted_reason, ''),
(SELECT count(*) FROM relay_runs r WHERE r.controller_id = controllers.controller_id AND r.state = 'draining'),
auto_promote, auto_promote_after_sec, coalesce(session_sort, 'created'), policy_generation FROM controllers WHERE deleted_at IS NULL
ORDER BY created_at, controller_id`)
	if err != nil {
		return nil, err
	}
	var towers []TowerSummary
	for rows.Next() {
		var t TowerSummary
		var paused, sharing, mainRead, autoComplete, autoRelay, autoPromote int
		var sortMode string
		if err := rows.Scan(&t.ID, &t.Name, &t.MainProvider, &t.MainModel, &t.TmuxServer, &paused, &t.PausedReason, &sharing,
			&mainRead, &autoComplete, &t.AutoCompleteAfterSec, &t.AutoCompleteSince,
			&autoRelay, &t.RelayThresholdPct, &t.RelayHaltedReason, &t.RelayDraining, &autoPromote, &t.AutoPromoteAfterSec,
			&sortMode, &t.PolicyGeneration); err != nil {
			rows.Close()
			return nil, err
		}
		t.AutomationPaused, t.SharingEnabled = paused == 1, sharing == 1
		t.MainReadReplies, t.AutoComplete = mainRead == 1, autoComplete == 1
		t.AutoRelay, t.AutoPromote = autoRelay == 1, autoPromote == 1
		t.SessionSort = SessionSort(sortMode)
		if !ValidSessionSort(t.SessionSort) {
			t.SessionSort = SessionSortCreated
		}
		t.Sessions = []SessionSummary{}
		towers = append(towers, t)
	}
	rows.Close()
	for i := range towers {
		sessions, err := tx.Query(`SELECT s.session_id, s.alias, coalesce(s.role, ''), s.provider, coalesce(s.project_root, ''),
coalesce(s.tmux_session, ''), s.sort_order, coalesce(m.epoch, 0),
coalesce((SELECT o.activity FROM observations o WHERE o.session_id = s.session_id AND o.membership_epoch = m.epoch ORDER BY o.seq DESC LIMIT 1), 'unknown'),
coalesce((SELECT o.observed_at FROM observations o WHERE o.session_id = s.session_id AND o.membership_epoch = m.epoch AND o.activity = 'idle'
 AND o.seq > coalesce((SELECT max(o2.seq) FROM observations o2 WHERE o2.session_id = s.session_id AND o2.membership_epoch = m.epoch AND o2.activity != 'idle'), 0)
 ORDER BY o.seq ASC LIMIT 1), ''),
coalesce((SELECT t.state FROM task_runs t WHERE t.session_id = s.session_id AND t.membership_epoch = m.epoch
 ORDER BY t.created_at DESC, t.rowid DESC LIMIT 1), ''),
coalesce((SELECT t.completion_estimated FROM task_runs t WHERE t.session_id = s.session_id AND t.membership_epoch = m.epoch
 ORDER BY t.created_at DESC, t.rowid DESC LIMIT 1), 0),
(s.provider = 'codex' AND `+pairingPendingSQL+`),
CASE WHEN (s.provider = 'codex' AND `+pairingPendingSQL+`) THEN coalesce(m.pairing_code, '') ELSE '' END,
coalesce((SELECT r.reply_id FROM reply_snapshots r JOIN task_runs t ON t.task_run_id = r.task_run_id
 WHERE t.session_id = s.session_id AND t.membership_epoch = m.epoch
 ORDER BY r.captured_at DESC, r.reply_id DESC LIMIT 1), ''),
coalesce((SELECT r.captured_at FROM reply_snapshots r JOIN task_runs t ON t.task_run_id = r.task_run_id
 WHERE t.session_id = s.session_id AND t.membership_epoch = m.epoch
 ORDER BY r.captured_at DESC, r.reply_id DESC LIMIT 1), ''),
coalesce(s.seen_reply_id, ''),
(SELECT count(*) FROM instructions i WHERE i.target_session_id = s.session_id AND ((i.state IN ('delivery_unknown', 'not_sent')
 AND NOT EXISTS (SELECT 1 FROM dispatch_attempts a WHERE a.instruction_id = i.instruction_id AND a.state = 'delivery_unknown' AND a.reason = ?))
 OR (i.state = 'registered' AND i.confirm_requested_at IS NOT NULL AND i.confirmed_at IS NULL)))
FROM sessions s LEFT JOIN memberships m ON m.session_id = s.session_id AND m.state = 'active'
WHERE s.controller_id = ? AND s.retired_at IS NULL ORDER BY s.created_at, s.session_id`, providers.HeldReason, towers[i].ID)
		if err != nil {
			return nil, err
		}
		for sessions.Next() {
			var item SessionSummary
			var seenReplyID string
			var taskEstimated int
			if err := sessions.Scan(&item.SessionID, &item.Alias, &item.Role, &item.Provider, &item.ProjectRoot,
				&item.TmuxSession, &item.SortOrder, &item.Epoch,
				&item.Activity, &item.IdleSince, &item.TaskState, &taskEstimated, &item.PairingPending, &item.PairingCode,
				&item.LastReplyID, &item.LastReplyAt, &seenReplyID, &item.Attention); err != nil {
				sessions.Close()
				return nil, err
			}
			item.TaskCompletionEstimated = taskEstimated == 1
			if item.Epoch == 0 {
				item.Activity = ActivityUnknown
			}
			if item.Activity != ActivityIdle {
				item.IdleSince = ""
			}
			if item.Epoch > 0 && item.Activity == ActivityIdle && item.LastReplyID != "" && item.LastReplyID != seenReplyID {
				item.UnreadReply = true
				towers[i].Unread++
			}
			if item.Activity == ActivityWaitingInput || item.Activity == ActivityWaitingPermission || item.Activity == ActivityError {
				item.Attention++
			}
			towers[i].Attention += item.Attention
			towers[i].Sessions = append(towers[i].Sessions, item)
		}
		sessions.Close()
		if err := enrichTowerHandoffsTx(tx, &towers[i]); err != nil {
			return nil, err
		}
		if towers[i].SessionSort == SessionSortRecent {
			numberSessions(towers[i].Sessions)
			sortTowerSessions(towers[i].SessionSort, towers[i].Sessions)
		} else {
			sortTowerSessions(towers[i].SessionSort, towers[i].Sessions)
			numberSessions(towers[i].Sessions)
		}
	}
	return towers, nil
}

func numberSessions(sessions []SessionSummary) {
	for i := range sessions {
		sessions[i].Number = i + 1
	}
}

// recentRank groups the recent order: what waits for the user by urgency, new replies, the rest, then excluded ones.
func recentRank(s SessionSummary) int {
	if s.Epoch == 0 {
		return math.MaxInt
	}
	if rank, _, _ := attentionPriority(s); rank > 0 {
		return rank
	}
	return math.MaxInt - 1
}

func cleanProjectRoot(root string) string {
	root = strings.TrimSpace(root)
	if root == "" {
		return ""
	}
	return filepath.Clean(root)
}

func projectSortKey(root string) string {
	clean := cleanProjectRoot(root)
	if clean == "" {
		return ""
	}
	base := filepath.Base(clean)
	if base == "." || base == "/" {
		return clean
	}
	return base
}

// sortTowerSessions orders sessions stably from their base (created_at, session_id) order according to mode.
func sortTowerSessions(mode SessionSort, sessions []SessionSummary) {
	switch mode {
	case SessionSortTmux:
		slices.SortStableFunc(sessions, func(a, b SessionSummary) int {
			aEmpty, bEmpty := a.TmuxSession == "", b.TmuxSession == ""
			if aEmpty != bEmpty {
				if aEmpty {
					return 1
				}
				return -1
			}
			if c := strings.Compare(strings.ToLower(a.TmuxSession), strings.ToLower(b.TmuxSession)); c != 0 {
				return c
			}
			return strings.Compare(a.TmuxSession, b.TmuxSession)
		})
	case SessionSortProject:
		slices.SortStableFunc(sessions, func(a, b SessionSummary) int {
			aClean, bClean := cleanProjectRoot(a.ProjectRoot), cleanProjectRoot(b.ProjectRoot)
			aKey, bKey := projectSortKey(aClean), projectSortKey(bClean)
			aEmpty, bEmpty := aKey == "", bKey == ""
			if aEmpty != bEmpty {
				if aEmpty {
					return 1
				}
				return -1
			}
			if c := strings.Compare(strings.ToLower(aKey), strings.ToLower(bKey)); c != 0 {
				return c
			}
			return strings.Compare(aClean, bClean)
		})
	case SessionSortRecent:
		slices.SortStableFunc(sessions, func(a, b SessionSummary) int {
			if c := cmp.Compare(recentRank(a), recentRank(b)); c != 0 {
				return c
			}
			return strings.Compare(b.LastReplyAt, a.LastReplyAt) // fixed-width stamps; no reply yet comes last
		})
	case SessionSortManual:
		slices.SortStableFunc(sessions, func(a, b SessionSummary) int {
			aSet, bSet := a.SortOrder > 0, b.SortOrder > 0
			if aSet != bSet {
				if aSet {
					return -1
				}
				return 1
			}
			return cmp.Compare(a.SortOrder, b.SortOrder)
		})
	}
}

func isMissedHandoff(in Instruction, s SessionSummary) bool {
	if !in.AwaitingHandoff() || s.Epoch == 0 || s.Epoch != in.Target.Epoch || s.Activity != ActivityIdle {
		return false
	}
	return in.State == "started" || (s.LastReplyID != "" && s.LastReplyAt > in.UpdatedAt)
}

func enrichTowerHandoffsTx(tx *sql.Tx, tower *TowerSummary) error {
	bySess := make(map[string]*SessionSummary, len(tower.Sessions))
	for i := range tower.Sessions {
		bySess[tower.Sessions[i].SessionID] = &tower.Sessions[i]
	}
	rows, err := tx.Query(`SELECT instruction_id, target_session_id, target_epoch, state, handoff, updated_at
FROM instructions
WHERE controller_id = ? AND handoff IS NOT NULL AND state IN ('accepted', 'started')
ORDER BY queue_position, created_at, instruction_id`, tower.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	// Replies are read after the rows are drained: one transaction cannot run a second query while this one is open.
	type awaiting struct {
		in Instruction
		s  *SessionSummary
	}
	var pending []awaiting
	for rows.Next() {
		var in Instruction
		var raw string
		if err := rows.Scan(&in.ID, &in.Target.SessionID, &in.Target.Epoch, &in.State, &raw, &in.UpdatedAt); err != nil {
			return err
		}
		if json.Unmarshal([]byte(raw), &in.Handoff) != nil || !in.AwaitingHandoff() {
			continue
		}
		s := bySess[in.Target.SessionID]
		if s == nil || s.Epoch == 0 || s.Epoch != in.Target.Epoch {
			continue
		}
		s.PendingHandoffIDs = append(s.PendingHandoffIDs, in.ID)
		pending = append(pending, awaiting{in, s})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, a := range pending {
		in, s := a.in, a.s
		w, err := classifyHandoff(tx, in, *s)
		if err != nil {
			return err
		}
		switch w {
		case handoffWaitMissed:
			if !s.MissedHandoff && len(in.Handoff.Steps) > 0 {
				s.MissedHandoffTo = in.Handoff.Steps[0].Target
			}
			s.MissedHandoff = true
			s.MissedHandoffIDs = append(s.MissedHandoffIDs, in.ID)
		case handoffWaitAsking:
			s.HandoffAsking = true
			s.HandoffAskingIDs = append(s.HandoffAskingIDs, in.ID)
		default:
			continue
		}
		s.Attention++
		tower.Attention++
	}
	return nil
}

// Snapshot reads towers, sessions and instructions and the event sequence they correspond to, in one transaction.
func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	var snap Snapshot
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRow("SELECT coalesce(max(seq), 0) FROM events").Scan(&snap.Seq); err != nil {
			return err
		}
		var err error
		if snap.Towers, err = towersTx(tx); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT i.instruction_id, i.controller_id FROM instructions i
JOIN controllers c ON c.controller_id = i.controller_id
JOIN sessions s ON s.session_id = i.target_session_id
WHERE c.deleted_at IS NULL AND s.retired_at IS NULL
ORDER BY i.target_session_id, i.queue_position, i.created_at, i.instruction_id`)
		if err != nil {
			return err
		}
		type key struct{ id, controller string }
		var keys []key
		for rows.Next() {
			var k key
			rows.Scan(&k.id, &k.controller)
			keys = append(keys, k)
		}
		rows.Close()
		snap.Instructions = []Instruction{}
		sessByID := map[string]SessionSummary{}
		for _, tw := range snap.Towers {
			for _, sess := range tw.Sessions {
				sessByID[sess.SessionID] = sess
			}
		}
		for _, k := range keys {
			in, err := loadInstruction(tx, k.controller, k.id)
			if err != nil {
				return err
			}
			if s, ok := sessByID[in.Target.SessionID]; ok {
				if err := markHandoffWait(tx, &in, s); err != nil {
					return err
				}
			}
			snap.Instructions = append(snap.Instructions, in)
		}
		return nil
	})
	return snap, err
}

// EventsAfter returns up to limit events with seq > after, oldest first.
func (s *Service) EventsAfter(ctx context.Context, after int64, limit int) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq, coalesce(controller_id, ''), kind, coalesce(subject_id, ''), body, created_at
FROM events WHERE seq > ? ORDER BY seq LIMIT ?`, after, limit)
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
