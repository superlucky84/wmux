package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The main agent's plans (DESIGN 10.2). A plan is checked against the live state, kept as a proposal, and only a
// user's confirmation registers it, all at once, with the proposal as the user's delegation.

// PlanAction is one step of a main plan, as the model writes it.
type PlanAction struct {
	Attach        []string      `json:"attach,omitempty"`
	Handoffs      []HandoffStep `json:"handoffs,omitempty"`
	Type          string        `json:"type"` // send, cancel, ask
	Target        string        `json:"target,omitempty"`
	Body          string        `json:"body,omitempty"`
	When          string        `json:"when,omitempty"` // now, after_response, after_completion
	Source        string        `json:"source,omitempty"`
	InstructionID string        `json:"instruction_id,omitempty"`
	Question      string        `json:"question,omitempty"`
}

// Plan is the main agent's whole answer.
type Plan struct {
	Reply   string       `json:"reply"`
	Actions []PlanAction `json:"actions"`
}

// Limits of one plan.
const (
	MaxPlanActions = 5
	MaxPlanBody    = 8 * 1024
)

// ResolvedAction is a step checked against the state: aliases are memberships, the source is a task.
type ResolvedAction struct {
	Attachments   []Attachment   `json:"attachments,omitempty"`
	Handoffs      []ResolvedStep `json:"handoffs,omitempty"`
	Type          string         `json:"type"`
	Target        SessionRef     `json:"target,omitempty"`
	TargetAlias   string         `json:"target_alias,omitempty"`
	Body          string         `json:"body,omitempty"`
	Condition     ConditionKind  `json:"condition,omitempty"`
	SourceAlias   string         `json:"source_alias,omitempty"`
	SourceTask    string         `json:"source_task_run_id,omitempty"`
	InstructionID string         `json:"instruction_id,omitempty"`
	Revision      int            `json:"revision,omitempty"`
}

// Proposal is a checked plan waiting for the user.
type Proposal struct {
	ID           string           `json:"proposal_id"`
	ControllerID string           `json:"controller_id"`
	State        string           `json:"state"`
	Actions      []ResolvedAction `json:"actions"`
	Reason       string           `json:"reason,omitempty"`
	Instructions []string         `json:"instructions,omitempty"`
	CreatedAt    string           `json:"created_at"`
}

// PlanOutcome is what a plan turned into.
type PlanOutcome struct {
	Proposal *Proposal `json:"proposal,omitempty"`
	Question string    `json:"question,omitempty"`
	Problems []string  `json:"problems,omitempty"`
}

var whenConditions = map[string]ConditionKind{"": Immediate, "now": Immediate, "after_response": AfterResponse,
	"after_completion": AfterTaskCompletion}

func memberByAliasTx(tx *sql.Tx, controllerID, alias string) (SessionRef, error) {
	var ref SessionRef
	var epoch sql.NullInt64
	err := tx.QueryRow(`SELECT s.session_id, m.epoch FROM sessions s LEFT JOIN memberships m ON m.session_id = s.session_id AND m.state = 'active'
WHERE s.controller_id = ? AND s.alias = ? AND s.retired_at IS NULL`, controllerID, alias).Scan(&ref.SessionID, &epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return ref, fmt.Errorf("별칭 %q인 세션이 없습니다", alias)
	}
	if err != nil {
		return ref, err
	}
	if !epoch.Valid {
		return ref, fmt.Errorf("%s는 지금 관제 대상이 아닙니다(제외됨)", alias)
	}
	ref.Epoch = int(epoch.Int64)
	return ref, nil
}

// resolvePlan checks every step against the state. A problem in any step refuses the whole plan.
func resolvePlan(tx *sql.Tx, controllerID string, plan Plan, undeliverable func(string) string) (actions []ResolvedAction, question string, problems []string, err error) {
	for _, a := range plan.Actions {
		if a.Type == "ask" {
			if q := strings.TrimSpace(a.Question); q != "" {
				return nil, q, nil, nil
			}
			problems = append(problems, "되묻는 질문이 비어 있습니다")
		}
	}
	total := len(plan.Actions)
	for _, a := range plan.Actions {
		total += len(a.Handoffs)
	}
	if total > MaxPlanActions {
		return nil, "", []string{fmt.Sprintf("한 번에 %d개까지만 받습니다(%d개)", MaxPlanActions, total)}, nil
	}
	seen := map[string]bool{}
	for i, a := range plan.Actions {
		step := fmt.Sprintf("%d번째 동작: ", i+1)
		if len(a.Attach) > 0 && (a.Type != "send" || whenConditions[a.When] != Immediate || len(a.Handoffs) > 0) {
			problems = append(problems, step+"첨부는 인계 없는 즉시 지시에만 사용할 수 있습니다")
			continue
		}
		if len(a.Handoffs) > 0 && (a.Type != "send" || whenConditions[a.When] != Immediate) {
			problems = append(problems, step+"인계는 지금 보내는 지시에서만 시작합니다")
			continue
		}
		var r ResolvedAction
		switch a.Type {
		case "ask":
			continue
		case "send":
			body := strings.TrimSpace(a.Body)
			condition, ok := whenConditions[a.When]
			switch {
			case body == "":
				problems = append(problems, step+"보낼 내용이 비어 있습니다")
				continue
			case len(body) > MaxPlanBody:
				problems = append(problems, step+fmt.Sprintf("내용이 %d바이트를 넘습니다", MaxPlanBody))
				continue
			case !ok:
				problems = append(problems, step+"시점 "+a.When+"을 모릅니다")
				continue
			}
			target, e := memberByAliasTx(tx, controllerID, a.Target)
			if e != nil {
				problems = append(problems, step+e.Error())
				continue
			}
			reason, e := deliveryProblem(tx, target, undeliverable)
			if e != nil {
				return nil, "", nil, e
			}
			if reason != "" {
				problems = append(problems, step+reason)
				continue
			}
			r = ResolvedAction{Type: "send", Target: target, TargetAlias: a.Target, Body: body, Condition: condition}
			if len(a.Handoffs) > 0 {
				r.Handoffs, e = resolveSteps(tx, controllerID, target, a.Handoffs)
				if e != nil {
					problems = append(problems, step+e.Error())
					continue
				}
			}
			if len(a.Attach) > 0 {
				r.Attachments, e = resolveAttachments(tx, controllerID, body, a.Attach)
				if e != nil {
					problems = append(problems, step+e.Error())
					continue
				}
			}
			if condition != Immediate {
				alias := a.Source
				if alias == "" {
					alias = a.Target
				}
				source, e := memberByAliasTx(tx, controllerID, alias)
				if e != nil {
					problems = append(problems, step+"기준 세션: "+e.Error())
					continue
				}
				var task, state string
				e = tx.QueryRow(`SELECT task_run_id, state FROM task_runs WHERE session_id = ? AND membership_epoch = ?
ORDER BY created_at DESC, rowid DESC LIMIT 1`, source.SessionID, source.Epoch).Scan(&task, &state)
				if errors.Is(e, sql.ErrNoRows) {
					problems = append(problems, step+alias+"에 아직 작업이 없어 조건을 걸 수 없습니다")
					continue
				}
				if e != nil {
					return nil, "", nil, e
				}
				switch {
				case state == string(TaskFailed) || state == string(TaskCancelled):
					problems = append(problems, step+alias+"의 현재 작업이 "+state+"라 조건을 이룰 수 없습니다")
					continue
				case state == string(TaskCompleted) && condition == AfterResponse:
					problems = append(problems, step+alias+"의 현재 작업은 이미 끝나 더 응답하지 않습니다")
					continue
				}
				r.SourceAlias, r.SourceTask = alias, task
			}
		case "cancel":
			var state string
			var revision int
			e := tx.QueryRow("SELECT state, revision FROM instructions WHERE instruction_id = ? AND controller_id = ?", a.InstructionID,
				controllerID).Scan(&state, &revision)
			if errors.Is(e, sql.ErrNoRows) {
				problems = append(problems, step+"지시 "+a.InstructionID+"가 없습니다")
				continue
			}
			if e != nil {
				return nil, "", nil, e
			}
			if state != "registered" && state != "waiting_condition" && state != "waiting_target" {
				problems = append(problems, step+"지시 "+a.InstructionID+"는 "+state+" 상태라 취소할 수 없습니다")
				continue
			}
			r = ResolvedAction{Type: "cancel", InstructionID: a.InstructionID, Revision: revision}
		default:
			problems = append(problems, step+"동작 "+a.Type+"을 모릅니다")
			continue
		}
		key, _ := json.Marshal(r)
		if seen[string(key)] {
			continue // the same step twice is one step
		}
		seen[string(key)] = true
		actions = append(actions, r)
	}
	if len(problems) > 0 {
		return nil, "", problems, nil
	}
	return actions, "", nil, nil
}

// Propose checks a plan and keeps it as a proposal. Nothing is registered.
func (s *Service) Propose(ctx context.Context, controllerID string, plan Plan) (PlanOutcome, error) {
	var out PlanOutcome
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		actions, question, problems, err := resolvePlan(tx, controllerID, plan, s.Undeliverable)
		if err != nil {
			return err
		}
		out.Question, out.Problems = question, problems
		if question != "" || len(problems) > 0 || len(actions) == 0 {
			return nil
		}
		encoded, err := json.Marshal(actions)
		if err != nil {
			return err
		}
		p := Proposal{ID: s.newID("prp"), ControllerID: controllerID, State: "proposed", Actions: actions, CreatedAt: s.stamp()}
		if _, err := tx.Exec(`INSERT INTO proposals (proposal_id, controller_id, state, actions, created_at) VALUES (?, ?, 'proposed', ?, ?)`,
			p.ID, controllerID, string(encoded), p.CreatedAt); err != nil {
			return err
		}
		out.Proposal = &p
		return s.event(tx, controllerID, "main.proposed", p.ID, map[string]any{"proposal_id": p.ID, "actions": len(actions)})
	})
	return out, err
}

func loadProposal(tx *sql.Tx, controllerID, id string) (Proposal, error) {
	p := Proposal{ID: id}
	var actions string
	var reason, instructions sql.NullString
	err := tx.QueryRow("SELECT controller_id, state, actions, reason, instructions, created_at FROM proposals WHERE proposal_id = ?", id).
		Scan(&p.ControllerID, &p.State, &actions, &reason, &instructions, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && p.ControllerID != controllerID) {
		return p, fmt.Errorf("%w: proposal %s", ErrNotFound, id)
	}
	if err != nil {
		return p, err
	}
	p.Reason = reason.String
	if err := json.Unmarshal([]byte(actions), &p.Actions); err != nil {
		return p, err
	}
	if instructions.Valid {
		json.Unmarshal([]byte(instructions.String), &p.Instructions)
	}
	return p, nil
}

// ActionOverride selects one action from a pending proposal and optionally replaces its send body before confirming.
type ActionOverride struct {
	Index    int    `json:"index"`
	EditBody bool   `json:"edit_body,omitempty"`
	Body     string `json:"body,omitempty"`
}

// ErrProposalChanged reports a proposal that no longer matches the state; nothing of it was registered.
var ErrProposalChanged = errors.New("the proposal no longer matches the current state")

// ConfirmProposal registers every step of a proposal in one transaction, after checking each again against the
// state: the memberships and source tasks must be the ones the user saw. Any failure registers nothing.
func (s *Service) ConfirmProposal(ctx context.Context, controllerID, id string) ([]string, error) {
	return s.ConfirmProposalWith(ctx, controllerID, id, nil)
}

// ConfirmProposalWith registers either all steps (when overrides is nil) or the selected/edited subset of a proposal
// in one atomic transaction, preserving all live-state, attachment, and handoff checks.
func (s *Service) ConfirmProposalWith(ctx context.Context, controllerID, id string, overrides []ActionOverride) ([]string, error) {
	var registered []string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		p, err := loadProposal(tx, controllerID, id)
		if err != nil {
			return err
		}
		if p.State != "proposed" {
			return fmt.Errorf("%w: proposal is %s", ErrInvalid, p.State)
		}
		total := len(p.Actions)
		type selectedAction struct {
			origIndex  int
			action     ResolvedAction
			bodyEdited bool
		}
		chosen := make([]selectedAction, 0, total)
		edited := false
		if overrides == nil {
			for i, a := range p.Actions {
				chosen = append(chosen, selectedAction{origIndex: i, action: a})
			}
		} else {
			if len(overrides) == 0 {
				return fmt.Errorf("%w: 승인할 동작을 하나 이상 선택해 주세요", ErrInvalid)
			}
			ordered := slices.Clone(overrides)
			slices.SortFunc(ordered, func(a, b ActionOverride) int { return a.Index - b.Index })
			seenIdx := map[int]bool{}
			for _, ov := range ordered {
				if ov.Index < 0 || ov.Index >= total {
					return fmt.Errorf("%w: 잘못된 동작 번호입니다(%d)", ErrInvalid, ov.Index+1)
				}
				if seenIdx[ov.Index] {
					return fmt.Errorf("%w: 중복된 동작 번호입니다(%d)", ErrInvalid, ov.Index+1)
				}
				seenIdx[ov.Index] = true
				a := p.Actions[ov.Index]
				bodyEdited := false
				if ov.EditBody || ov.Body != "" {
					if a.Type != "send" {
						return fmt.Errorf("%w: %d번째 동작(%s)의 본문은 수정할 수 없습니다", ErrInvalid, ov.Index+1, a.Type)
					}
					body := strings.TrimSpace(ov.Body)
					if body == "" {
						return fmt.Errorf("%w: %d번째 동작의 본문이 비어 있습니다", ErrInvalid, ov.Index+1)
					}
					if len(body) > MaxPlanBody {
						return fmt.Errorf("%w: %d번째 동작의 본문이 %d바이트를 넘습니다", ErrInvalid, ov.Index+1, MaxPlanBody)
					}
					if body != a.Body {
						a.Body = body
						bodyEdited = true
						edited = true
					}
				}
				chosen = append(chosen, selectedAction{origIndex: ov.Index, action: a, bodyEdited: bodyEdited})
			}
		}
		storedActions := make([]ResolvedAction, 0, len(chosen))
		for _, item := range chosen {
			a := item.action
			storedActions = append(storedActions, a)
			step := fmt.Sprintf("%d번째 동작", item.origIndex+1)
			switch a.Type {
			case "send":
				now, err := memberByAliasTx(tx, controllerID, a.TargetAlias)
				if err != nil || now != a.Target {
					return fmt.Errorf("%w: %s의 대상 %s가 바뀌었습니다", ErrProposalChanged, step, a.TargetAlias)
				}
				var route *Handoff
				if len(a.Handoffs) > 0 {
					if err := checkSteps(tx, controllerID, a.Handoffs); err != nil {
						return err
					}
					route = &Handoff{Steps: a.Handoffs, Approved: true}
				}
				origin := OriginMainPlan
				instruction, err := s.registerTx(tx, controllerID, InstructionRequest{Origin: origin, Target: a.Target, Condition: a.Condition,
					SourceTaskRunID: a.SourceTask, Body: a.Body, DelegationID: p.ID, handoff: route})
				if err != nil {
					return fmt.Errorf("%w: %s: %v", ErrProposalChanged, step, err)
				}
				if err := storeAttachments(tx, controllerID, instruction, a, item.bodyEdited); err != nil {
					return err
				}
				registered = append(registered, instruction)
			case "cancel":
				var revision int
				var state string
				if err := tx.QueryRow("SELECT state, revision FROM instructions WHERE instruction_id = ?", a.InstructionID).Scan(&state, &revision); err != nil {
					return err
				}
				if revision != a.Revision || (state != "registered" && state != "waiting_condition" && state != "waiting_target") {
					return fmt.Errorf("%w: %s의 지시 %s가 바뀌었습니다", ErrProposalChanged, step, a.InstructionID)
				}
				if err := s.cancelTx(tx, controllerID, a.InstructionID, revision); err != nil {
					return fmt.Errorf("%w: %s: %v", ErrProposalChanged, step, err)
				}
			}
		}
		encoded, _ := json.Marshal(registered)
		actionsJSON, _ := json.Marshal(storedActions)
		if _, err := tx.Exec("UPDATE proposals SET state = 'confirmed', actions = ?, instructions = ?, decided_at = ? WHERE proposal_id = ?",
			string(actionsJSON), string(encoded), s.stamp(), id); err != nil {
			return err
		}
		body := map[string]any{"proposal_id": id, "instructions": registered}
		if len(chosen) < total || edited {
			body["selected_count"] = len(chosen)
			body["total_count"] = total
			body["edited"] = edited
		}
		return s.event(tx, controllerID, "main.confirmed", id, body)
	})
	if err != nil {
		return nil, err
	}
	return registered, nil
}

// RejectProposal drops a proposal (the user declined it, or it could not be confirmed).
func (s *Service) RejectProposal(ctx context.Context, controllerID, id, reason string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		p, err := loadProposal(tx, controllerID, id)
		if err != nil {
			return err
		}
		if p.State != "proposed" {
			return fmt.Errorf("%w: proposal is %s", ErrInvalid, p.State)
		}
		if _, err := tx.Exec("UPDATE proposals SET state = 'rejected', reason = ?, decided_at = ? WHERE proposal_id = ?", nullable(reason),
			s.stamp(), id); err != nil {
			return err
		}
		return s.event(tx, controllerID, "main.rejected", id, map[string]any{"proposal_id": id, "reason": reason})
	})
}

// ProposalOf returns one proposal.
func (s *Service) ProposalOf(ctx context.Context, controllerID, id string) (Proposal, error) {
	var p Proposal
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		p, err = loadProposal(tx, controllerID, id)
		return err
	})
	return p, err
}

// MainMessage is one line of a tower's main conversation.
type MainMessage struct {
	Seq        int64  `json:"seq"`
	Role       string `json:"role"` // user, main, system
	Text       string `json:"text"`
	ProposalID string `json:"proposal_id,omitempty"`
	CreatedAt  string `json:"created_at"`
}

// AddMainMessage records one line of the main conversation.
func (s *Service) AddMainMessage(ctx context.Context, controllerID, role, text, proposalID string) (MainMessage, error) {
	m := MainMessage{Role: role, Text: text, ProposalID: proposalID}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		m.CreatedAt = s.stamp()
		result, err := tx.Exec("INSERT INTO main_messages (controller_id, role, text, proposal_id, created_at) VALUES (?, ?, ?, ?, ?)",
			controllerID, role, text, nullable(proposalID), m.CreatedAt)
		if err != nil {
			return err
		}
		m.Seq, _ = result.LastInsertId()
		return s.event(tx, controllerID, "main.message", controllerID, m)
	})
	return m, err
}

// MainHistory returns the latest lines of a tower's main conversation, oldest first.
func (s *Service) MainHistory(ctx context.Context, controllerID string, limit int) ([]MainMessage, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT seq, role, text, coalesce(proposal_id, ''), created_at FROM (
SELECT * FROM main_messages WHERE controller_id = ? ORDER BY seq DESC LIMIT ?) ORDER BY seq`, controllerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []MainMessage
	for rows.Next() {
		var m MainMessage
		if err := rows.Scan(&m.Seq, &m.Role, &m.Text, &m.ProposalID, &m.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}
