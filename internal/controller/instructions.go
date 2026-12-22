package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Origin is decided by the daemon from the request path, never taken from a request body (DESIGN section 9).
type Origin string

const (
	OriginUserDirect Origin = "user_direct"
	OriginUserRelay  Origin = "user_relay"
	OriginUserRule   Origin = "user_rule"
	OriginMainPlan   Origin = "main_plan"
	OriginAutonomous Origin = "autonomous"
)

// ConditionKind says when an instruction may be delivered. "After the task completes" is never shortened to "after
// the current response" (DESIGN section 8).
type ConditionKind string

const (
	Immediate           ConditionKind = "immediate"
	AfterResponse       ConditionKind = "after_response"
	AfterTaskCompletion ConditionKind = "after_task_completion"
)

var (
	// ErrPolicy reports a request that the sharing policy does not allow.
	ErrPolicy = errors.New("not allowed by the sharing policy")
	// ErrRevisionConflict reports an edit or cancel based on an older revision.
	ErrRevisionConflict = errors.New("instruction changed since it was read")
	// ErrAlreadyHanded reports a change to an instruction that is being or has been handed to the provider.
	ErrAlreadyHanded = errors.New("instruction already handed to the provider")
)

// pendingStates are the instruction states that wmux still fully controls.
var pendingStates = []string{"registered", "waiting_condition", "waiting_target", "not_sent"}

func isPending(state string) bool {
	for _, p := range pendingStates {
		if p == state {
			return true
		}
	}
	return false
}

// InstructionRequest registers work for one session.
type InstructionRequest struct {
	handoff         *Handoff
	Origin          Origin
	Target          SessionRef
	Condition       ConditionKind
	SourceTaskRunID string
	// MaterialReplyID is a reply the user picked to relay with an immediate instruction (user_relay only).
	MaterialReplyID string
	Body            string
	// DelegationID is the confirmed proposal a main_plan instruction comes from (required for main_plan).
	DelegationID string
	// SenderSessionID and ConversationID name the member and conversation an autonomous message comes from.
	SenderSessionID string
	ConversationID  string
}

// Instruction is the stored state of one registered instruction.
type Instruction struct {
	AttachmentCount int           `json:"attachment_count,omitempty"`
	Source          *RuleSource   `json:"rule_source,omitempty"`
	Handoff         *Handoff      `json:"handoff,omitempty"`
	CreatedAt       string        `json:"created_at"`
	UpdatedAt       string        `json:"updated_at,omitempty"`
	ID              string        `json:"instruction_id"`
	ControllerID    string        `json:"controller_id"`
	Origin          Origin        `json:"origin"`
	Target          SessionRef    `json:"target"`
	Condition       ConditionKind `json:"condition"`
	SourceTaskRunID string        `json:"source_task_run_id,omitempty"`
	MaterialReplyID string        `json:"material_reply_id,omitempty"`
	Body            string        `json:"body"`
	Revision        int           `json:"revision"`
	Position        int           `json:"position"`
	State           string        `json:"state"`
	// WaitReason is filled by the daemon from its last dispatch pass (why it was not sent); it is not stored.
	WaitReason string `json:"wait_reason,omitempty"`
	// MissedHandoff is true when an awaiting handoff/report target returned to idle after finishing a turn without calling wmux handoff/report.
	MissedHandoff bool `json:"missed_handoff,omitempty"`
	// HandoffAsking is true instead of MissedHandoff when the target's latest reply ends by asking the user something:
	// the user's answer comes before the handoff or report (DC-61).
	HandoffAsking bool `json:"handoff_asking,omitempty"`
	// ConfirmedAt is when the user confirmed "send now"; ConfirmRequested is set once the dispatcher asked for it.
	ConfirmedAt string `json:"confirmed_at,omitempty"`
	ConfirmRequested bool   `json:"confirm_requested,omitempty"`
}

// ConfirmReason is why a rule waits on a limited path until the user confirms it (DC-48).
const ConfirmReason = "조건이 맞았습니다. 이 서비스에는 자동으로 보내지 않습니다: 대기열에서 s(지금 보내기)로 확인하면 보냅니다"

// requestConfirm records, once, that a held instruction waits for the user's "send now" (an attention item).
func (s *Service) requestConfirm(tx *sql.Tx, controllerID string, c candidate) error {
	now := s.stamp()
	result, err := tx.Exec(`UPDATE instructions SET confirm_requested_at = ? WHERE instruction_id = ? AND confirm_requested_at IS NULL
AND confirmed_at IS NULL AND state = 'registered'`, now, c.instructionID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return nil
	}
	return s.event(tx, controllerID, "instruction.confirm_needed", c.instructionID, map[string]any{"instruction_id": c.instructionID,
		"target": SessionRef{SessionID: c.sessionID, Epoch: c.epoch}, "origin": c.origin, "condition": c.condition})
}

// ConfirmNow is the user's "send now" for a registered instruction (its condition met) at the revision the user saw.
// From then on it counts as what the user sends now: a limited path carries it, and a pause that began before it does
// not hold it (DC-48). An agent's message and an instruction already handed to the provider cannot be confirmed.
func (s *Service) ConfirmNow(ctx context.Context, controllerID, id string, revision int) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var state, origin, owner string
		var current int
		err := tx.QueryRow("SELECT state, origin, controller_id, revision FROM instructions WHERE instruction_id = ?", id).
			Scan(&state, &origin, &owner, &current)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("%w: instruction %q", ErrNotFound, id)
		case err != nil:
			return err
		case owner != controllerID:
			return ErrOutOfScope
		case current != revision:
			return fmt.Errorf("%w: seen revision %d, now %d", ErrRevisionConflict, revision, current)
		case origin == string(OriginAutonomous):
			return fmt.Errorf("%w: an agent's message is taken with wmux inbox, not confirmed", ErrPolicy)
		case state == "waiting_condition":
			return fmt.Errorf("%w: its condition is not met yet", ErrTransition)
		case state != "registered":
			return fmt.Errorf("%w: the instruction is %s", ErrAlreadyHanded, state)
		}
		now := s.stamp()
		if _, err := tx.Exec("UPDATE instructions SET confirmed_at = ?, updated_at = ? WHERE instruction_id = ?", now, now, id); err != nil {
			return err
		}
		return s.event(tx, controllerID, "instruction.confirmed", id, map[string]any{"instruction_id": id, "revision": revision})
	})
}

// Register stores an instruction and returns its registration ID. An immediate instruction is ready at once. A rule
// on another task waits for the condition; if the task already completed, its completion reply is fixed as the
// material now.
func (s *Service) Register(ctx context.Context, controllerID string, r InstructionRequest) (string, error) {
	var id string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = s.registerTx(tx, controllerID, r)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// registerTx stores one instruction inside the caller's transaction.
func (s *Service) registerTx(tx *sql.Tx, controllerID string, r InstructionRequest) (string, error) {
	id := s.newID("ins")
	err := func() error {
		if err := requireActive(tx, controllerID, r.Target); err != nil {
			return err
		}
		if err := checkOrigin(tx, controllerID, r.Origin); err != nil {
			return err
		}
		if (r.Origin == OriginMainPlan) != (r.DelegationID != "") {
			return fmt.Errorf("%w: a main plan instruction needs the user's confirmed proposal, and only it carries one", ErrPolicy)
		}
		if (r.Origin == OriginAutonomous) != (r.ConversationID != "" && r.SenderSessionID != "") {
			return fmt.Errorf("%w: only an agent's message carries a sender and a conversation, and it needs both", ErrPolicy)
		}
		if r.Origin != OriginAutonomous {
			reason, err := deliveryProblem(tx, r.Target, s.Undeliverable)
			if err != nil {
				return err
			}
			if reason != "" {
				return fmt.Errorf("%w: %s", ErrUndeliverable, reason)
			}
		}
		state, material := "registered", ""
		if r.MaterialReplyID != "" && (r.Origin != OriginUserRelay || r.Condition != Immediate) {
			return fmt.Errorf("%w: only an immediate relay carries a picked reply", ErrInvalid)
		}
		switch r.Condition {
		case Immediate:
			if r.SourceTaskRunID != "" {
				return fmt.Errorf("%w: an immediate instruction has no source task", ErrInvalid)
			}
			if r.MaterialReplyID != "" {
				var task string
				err := tx.QueryRow("SELECT task_run_id FROM reply_snapshots WHERE reply_id = ?", r.MaterialReplyID).Scan(&task)
				if errors.Is(err, sql.ErrNoRows) {
					return fmt.Errorf("%w: reply %q", ErrNotFound, r.MaterialReplyID)
				}
				if err != nil {
					return err
				}
				if _, err := loadTask(tx, controllerID, task); err != nil {
					return err
				}
				material = r.MaterialReplyID
			}
		case AfterResponse, AfterTaskCompletion:
			source, err := loadTask(tx, controllerID, r.SourceTaskRunID)
			if err != nil {
				return err
			}
			switch {
			case source.state == TaskFailed || source.state == TaskCancelled:
				return fmt.Errorf("%w: source task is %s", ErrInvalid, source.state)
			case source.state == TaskCompleted && r.Condition == AfterResponse:
				return fmt.Errorf("%w: source task already completed; it gives no further response", ErrInvalid)
			case source.state == TaskCompleted:
				if err := tx.QueryRow("SELECT completion_reply FROM task_runs WHERE task_run_id = ?", source.id).Scan(&material); err != nil {
					return err
				}
			default:
				state = "waiting_condition"
			}
		default:
			return fmt.Errorf("%w: condition %q", ErrInvalid, r.Condition)
		}
		var position int
		if err := tx.QueryRow("SELECT coalesce(max(queue_position), 0) + 1 FROM instructions WHERE target_session_id = ?",
			r.Target.SessionID).Scan(&position); err != nil {
			return err
		}
		now := s.stamp()
		var route any
		if r.handoff != nil {
			data, err := json.Marshal(r.handoff)
			if err != nil {
				return err
			}
			route = string(data)
			r.Body += "\n\n" + r.handoff.prompt(id)
		}
		if _, err := tx.Exec(`INSERT INTO instructions (instruction_id, controller_id, origin, target_session_id, target_epoch, condition_kind,
source_task_run_id, material_reply_id, body, queue_position, state, created_at, updated_at, delegation_id, sender_session_id, conversation_id, handoff)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, controllerID, r.Origin, r.Target.SessionID, r.Target.Epoch, r.Condition, nullable(r.SourceTaskRunID), nullable(material),
			r.Body, position, state, now, now, nullable(r.DelegationID), nullable(r.SenderSessionID), nullable(r.ConversationID), route); err != nil {
			return err
		}
		if r.Origin == OriginUserDirect || r.Origin == OriginUserRelay {
			if err := markSessionSeenTx(tx, r.Target.SessionID, ""); err != nil {
				return err
			}
		}
		return s.event(tx, controllerID, "instruction.registered", id, map[string]any{"instruction_id": id, "origin": r.Origin,
			"target": r.Target, "condition": r.Condition, "source_task_run_id": r.SourceTaskRunID, "state": state, "position": position,
			"delegation_id": r.DelegationID})
	}()
	if err != nil {
		return "", err
	}
	return id, nil
}

func checkOrigin(tx *sql.Tx, controllerID string, origin Origin) error {
	switch origin {
	case OriginUserDirect, OriginUserRelay, OriginUserRule, OriginMainPlan:
		return nil
	case OriginAutonomous:
		var sharing int
		if err := tx.QueryRow("SELECT sharing_enabled FROM controllers WHERE controller_id = ?", controllerID).Scan(&sharing); err != nil {
			return err
		}
		if sharing != 1 {
			return fmt.Errorf("%w: sharing is off for autonomous messages", ErrPolicy)
		}
		return nil
	default:
		return fmt.Errorf("%w: origin %q", ErrInvalid, origin)
	}
}

// fireConditions satisfies rules waiting on a task with the exact reply that met the condition. A rule whose target
// membership has ended is fixed but held as waiting_target, so a later rejoin does not resume it.
func (s *Service) fireConditions(tx *sql.Tx, controllerID, taskRunID string, kind ConditionKind, replyID string) error {
	rows, err := tx.Query(`SELECT i.instruction_id, CASE WHEN m.state = 'active' THEN 'registered' ELSE 'waiting_target' END
FROM instructions i JOIN memberships m ON m.session_id = i.target_session_id AND m.epoch = i.target_epoch
WHERE i.source_task_run_id = ? AND i.condition_kind = ? AND i.state = 'waiting_condition' ORDER BY i.queue_position`, taskRunID, kind)
	if err != nil {
		return err
	}
	type fired struct{ id, state string }
	var list []fired
	for rows.Next() {
		var f fired
		if err := rows.Scan(&f.id, &f.state); err != nil {
			rows.Close()
			return err
		}
		list = append(list, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, f := range list {
		if _, err := tx.Exec("UPDATE instructions SET state = ?, material_reply_id = ?, updated_at = ? WHERE instruction_id = ?",
			f.state, replyID, s.stamp(), f.id); err != nil {
			return err
		}
		if err := s.event(tx, controllerID, "instruction.condition_met", f.id, map[string]any{"instruction_id": f.id,
			"source_task_run_id": taskRunID, "material_reply_id": replyID, "state": f.state}); err != nil {
			return err
		}
	}
	return nil
}

// conditionsUnreachable reports rules whose source task ended without the awaited event. They stay waiting for the
// user to edit or cancel; nothing is delivered in their place.
func (s *Service) conditionsUnreachable(tx *sql.Tx, task taskRow, outcome TaskState) error {
	rows, err := tx.Query("SELECT instruction_id FROM instructions WHERE source_task_run_id = ? AND state = 'waiting_condition'", task.id)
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
		if err := s.event(tx, task.controllerID, "instruction.condition_unreachable", id,
			map[string]any{"instruction_id": id, "source_task_run_id": task.id, "source_outcome": outcome}); err != nil {
			return err
		}
	}
	return rows.Err()
}

func loadInstruction(tx *sql.Tx, controllerID, id string) (Instruction, error) {
	var in Instruction
	var source, material sql.NullString
	var requested, route sql.NullString
	err := tx.QueryRow(`SELECT instruction_id, controller_id, origin, target_session_id, target_epoch, condition_kind, source_task_run_id,
material_reply_id, body, revision, queue_position, state, coalesce(confirmed_at, ''), confirm_requested_at, handoff, created_at, updated_at, attachment_count FROM instructions WHERE instruction_id = ?`, id).Scan(&in.ID, &in.ControllerID,
		&in.Origin, &in.Target.SessionID, &in.Target.Epoch, &in.Condition, &source, &material, &in.Body, &in.Revision, &in.Position, &in.State,
		&in.ConfirmedAt, &requested, &route, &in.CreatedAt, &in.UpdatedAt, &in.AttachmentCount)
	in.ConfirmRequested = requested.Valid
	if errors.Is(err, sql.ErrNoRows) {
		return in, fmt.Errorf("%w: instruction %q", ErrNotFound, id)
	}
	if err != nil {
		return in, err
	}
	if in.ControllerID != controllerID {
		return in, ErrOutOfScope
	}
	if route.Valid {
		if err := json.Unmarshal([]byte(route.String), &in.Handoff); err != nil {
			return in, err
		}
	}
	in.SourceTaskRunID, in.MaterialReplyID = source.String, material.String
	if source.Valid {
		in.Source, err = readSource(tx, controllerID, source.String)
	}
	return in, err
}

func requireEditable(in Instruction, revision int) error {
	if !isPending(in.State) {
		return fmt.Errorf("%w: %s", ErrAlreadyHanded, in.State)
	}
	if in.Revision != revision {
		return fmt.Errorf("%w: revision %d, current %d", ErrRevisionConflict, revision, in.Revision)
	}
	return nil
}

// Edit replaces the body of an instruction that has not been handed to the provider. The revision guards against
// editing a version the user did not see; a dispatch claim records the revision it took.
func (s *Service) Edit(ctx context.Context, controllerID, id string, revision int, body string) (int, error) {
	next := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		in, err := loadInstruction(tx, controllerID, id)
		if err != nil {
			return err
		}
		if err := requireEditable(in, revision); err != nil {
			return err
		}
		if in.AttachmentCount > 0 {
			return fmt.Errorf("%w: 첨부 지시는 취소 후 다시 등록해 주세요", ErrPolicy)
		}
		if in.Handoff != nil {
			return fmt.Errorf("%w: 인계 지시는 취소 후 다시 등록해 주세요", ErrPolicy)
		}
		next = in.Revision + 1
		// A confirmation was for the text the user saw: an edit asks again (DC-48).
		if _, err := tx.Exec(`UPDATE instructions SET body = ?, revision = ?, updated_at = ?, confirmed_at = NULL, confirm_requested_at = NULL
WHERE instruction_id = ?`, body, next, s.stamp(), id); err != nil {
			return err
		}
		return s.event(tx, controllerID, "instruction.edited", id, map[string]any{"instruction_id": id, "revision": next})
	})
	return next, err
}

// Cancel withdraws an instruction that has not been handed to the provider.
func (s *Service) Cancel(ctx context.Context, controllerID, id string, revision int) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return s.cancelTx(tx, controllerID, id, revision) })
}

func (s *Service) cancelTx(tx *sql.Tx, controllerID, id string, revision int) error {
	in, err := loadInstruction(tx, controllerID, id)
	if err != nil {
		return err
	}
	if err := requireEditable(in, revision); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE instructions SET state = 'cancelled', updated_at = ? WHERE instruction_id = ?", s.stamp(), id); err != nil {
		return err
	}
	return s.event(tx, controllerID, "instruction.cancelled", id, map[string]any{"instruction_id": id, "revision": in.Revision})
}

// Move places a pending instruction at index among the pending instructions of the same target (0 is first).
// Handed instructions keep their places.
func (s *Service) Move(ctx context.Context, controllerID, id string, index int) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		in, err := loadInstruction(tx, controllerID, id)
		if err != nil {
			return err
		}
		if !isPending(in.State) {
			return fmt.Errorf("%w: %s", ErrAlreadyHanded, in.State)
		}
		queue, err := pendingQueue(tx, in.Target.SessionID)
		if err != nil {
			return err
		}
		if index < 0 || index >= len(queue) {
			return fmt.Errorf("%w: index %d of %d", ErrInvalid, index, len(queue))
		}
		positions := make([]int, len(queue))
		order := make([]string, 0, len(queue))
		for i, item := range queue {
			positions[i] = item.Position
			if item.ID != id {
				order = append(order, item.ID)
			}
		}
		order = append(order[:index], append([]string{id}, order[index:]...)...)
		for i, item := range order {
			if _, err := tx.Exec("UPDATE instructions SET queue_position = ?, updated_at = ? WHERE instruction_id = ?", positions[i], s.stamp(), item); err != nil {
				return err
			}
		}
		return s.event(tx, controllerID, "instruction.moved", id, map[string]any{"instruction_id": id, "index": index, "order": order})
	})
}

func pendingQueue(tx *sql.Tx, sessionID string) ([]Instruction, error) {
	rows, err := tx.Query(`SELECT instruction_id, queue_position FROM instructions WHERE target_session_id = ?
AND state IN ('registered', 'waiting_condition', 'waiting_target', 'not_sent') ORDER BY queue_position, created_at, instruction_id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Instruction
	for rows.Next() {
		var in Instruction
		if err := rows.Scan(&in.ID, &in.Position); err != nil {
			return nil, err
		}
		list = append(list, in)
	}
	return list, rows.Err()
}

// Queue lists the instructions of one target in delivery order, including handed ones, for display.
func (s *Service) Queue(ctx context.Context, controllerID, sessionID string) ([]Instruction, error) {
	var list []Instruction
	err := s.tx(ctx, func(tx *sql.Tx) error {
		query, arg := `SELECT instruction_id FROM instructions WHERE target_session_id = ? ORDER BY queue_position, created_at, instruction_id`, sessionID
		if sessionID == "" {
			// The whole tower: every session's queue, session by session.
			if err := requireController(tx, controllerID); err != nil {
				return err
			}
			query, arg = `SELECT instruction_id FROM instructions WHERE controller_id = ? ORDER BY target_session_id, queue_position, created_at, instruction_id`, controllerID
		} else if err := sessionScope(tx, controllerID, sessionID); err != nil {
			return err
		}
		rows, err := tx.Query(query, arg)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			rows.Scan(&id)
			ids = append(ids, id)
		}
		rows.Close()
		hasAwaiting := false
		for _, id := range ids {
			in, err := loadInstruction(tx, controllerID, id)
			if err != nil {
				return err
			}
			if in.AwaitingHandoff() {
				hasAwaiting = true
			}
			list = append(list, in)
		}
		if hasAwaiting {
			towers, err := towersTx(tx)
			if err != nil {
				return err
			}
			sessByID := map[string]SessionSummary{}
			for _, tw := range towers {
				if tw.ID != controllerID {
					continue
				}
				for _, sess := range tw.Sessions {
					sessByID[sess.SessionID] = sess
				}
			}
			for i := range list {
				if s, ok := sessByID[list[i].Target.SessionID]; ok {
					if err := markHandoffWait(tx, &list[i], s); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	return list, err
}
