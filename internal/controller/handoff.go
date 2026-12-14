package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// HandoffStep is the next assignment in a user-approved sequence.
type HandoffStep struct {
	Target string `json:"target"`
	Body   string `json:"body"`
}

type ResolvedStep struct {
	HandoffStep
	Member SessionRef `json:"member"`
}

// Handoff tracks an explicit decision by the recipient, independent of task_runs.
type Handoff struct {
	Steps  []ResolvedStep `json:"steps,omitempty"`
	Next   string         `json:"next,omitempty"`
	Report string         `json:"report,omitempty"`
	// Approved marks a route the user confirmed in a main proposal, and each step handed along it. An agent's own
	// `wmux handoff` without --for is not approved.
	Approved bool `json:"approved,omitempty"`
}

func (in Instruction) AwaitingHandoff() bool {
	return in.Handoff != nil && in.Handoff.Next == "" && in.Handoff.Report == "" && (in.State == "accepted" || in.State == "started")
}

func (in Instruction) HandoffStatus() string {
	h := in.Handoff
	switch {
	case h == nil:
		return ""
	case h.Next != "":
		return "인계 등록 → " + h.Steps[0].Target + " · " + h.Next
	case h.Report != "":
		return "최종 보고 · " + h.Report
	case !in.AwaitingHandoff():
		return "인계 작업"
	case len(h.Steps) > 0:
		return "인계 대기 → " + h.Steps[0].Target
	default:
		return "최종 보고 대기"
	}
}

func (h Handoff) prompt(id string) string {
	if len(h.Steps) == 0 {
		return "작업을 마치면 관제탑에 최종 결과를 보고하세요. 셸 명령: wmux report --for " + id + " '결과 요약'"
	}
	return fmt.Sprintf("작업을 마치면 %s에게 인계하세요. 다음 작업: %s\n셸 명령: wmux handoff --for %s '결과와 참고사항'", h.Steps[0].Target, h.Steps[0].Body, id)
}

func resolveSteps(tx *sql.Tx, cid string, first SessionRef, steps []HandoffStep) ([]ResolvedStep, error) {
	if err := sharingOpen(tx, cid); err != nil {
		return nil, err
	}
	var out []ResolvedStep
	prev := first
	for _, step := range steps {
		ref, err := memberByAliasTx(tx, cid, step.Target)
		if err != nil {
			return nil, err
		}
		step.Body = strings.TrimSpace(step.Body)
		if ref == prev || step.Body == "" || len(step.Body) > MaxPlanBody {
			return nil, fmt.Errorf("%w: 다음 담당자와 작업 내용을 확인해 주세요", ErrInvalid)
		}
		out = append(out, ResolvedStep{step, ref})
		prev = ref
	}
	return out, nil
}

func checkSteps(tx *sql.Tx, cid string, steps []ResolvedStep) error {
	if err := sharingOpen(tx, cid); err != nil {
		return err
	}
	for _, step := range steps {
		ref, err := memberByAliasTx(tx, cid, step.Target)
		if err != nil || ref != step.Member {
			return fmt.Errorf("%w: 인계 대상 %s가 바뀌었습니다", ErrProposalChanged, step.Target)
		}
	}
	return nil
}

func (s *Service) finishHandoff(tx *sql.Tx, cid string, in Instruction) error {
	data, err := json.Marshal(in.Handoff)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE instructions SET handoff=?, updated_at=? WHERE instruction_id=?", string(data), s.stamp(), in.ID); err != nil {
		return err
	}
	kind := "handoff.registered"
	if in.Handoff.Report != "" {
		kind = "handoff.reported"
	}
	return s.event(tx, cid, kind, in.ID, map[string]string{"instruction_id": in.ID, "next": in.Handoff.Next})
}

// Advance accepts exactly one explicit handoff or final report for a received instruction.
func (s *Service) Advance(ctx context.Context, cid string, from SessionRef, id, body string, report bool) (Told, error) {
	var out Told
	body = strings.TrimSpace(body)
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, cid, from); err != nil {
			return err
		}
		if err := sharingOpen(tx, cid); err != nil {
			return err
		}
		in, err := loadInstruction(tx, cid, id)
		if err != nil {
			return err
		}
		if in.Target != from {
			return ErrOutOfScope
		}
		if in.State == "delivery_unknown" {
			// The recipient names this instruction's ID, which only the delivered text carries: it arrived. A handoff
			// held mid-turn is often recorded only after its turn started, so settle it here instead of refusing.
			if err := s.acceptByAgentTx(tx, cid, id); err != nil {
				return err
			}
			in.State = "accepted"
		}
		if !in.AwaitingHandoff() {
			return fmt.Errorf("%w: 인계 또는 보고 대기 중인 지시가 아닙니다", ErrTransition)
		}
		if body == "" || len(body) > MaxPlanBody {
			return fmt.Errorf("%w: 결과는 1~%d바이트로 작성하세요", ErrInvalid, MaxPlanBody)
		}
		h := in.Handoff
		if report != (len(h.Steps) == 0) {
			return fmt.Errorf("%w: 지시의 인계 또는 보고 명령을 확인하세요", ErrInvalid)
		}
		if report {
			h.Report = body
			out.InstructionID = id
		} else {
			next := h.Steps[0]
			if err := checkSteps(tx, cid, h.Steps[:1]); err != nil {
				return err
			}
			if err := s.messageTx(tx, cid, from, next.Target, body, next.Body, &Handoff{Steps: h.Steps[1:], Approved: h.Approved}, &out); err != nil {
				return err
			}
			h.Next = out.InstructionID
		}
		return s.finishHandoff(tx, cid, in)
	})
	if err != nil {
		return Told{}, err
	}
	return out, nil
}

// Remind requests the missing signal without resubmitting the assigned work.
func (s *Service) Remind(ctx context.Context, cid, id string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		in, err := loadInstruction(tx, cid, id)
		if err != nil {
			return err
		}
		if !in.AwaitingHandoff() {
			return ErrTransition
		}
		if err := checkSteps(tx, cid, in.Handoff.Steps); err != nil {
			return err
		}
		_, err = s.registerTx(tx, cid, InstructionRequest{Origin: OriginUserDirect, Target: in.Target, Condition: Immediate, Body: "기존 지시 " + id + "의 진행 상황을 확인해 주세요. 이미 처리했다면 반복하지 마세요. " + in.Handoff.prompt(id)})
		return err
	})
}
