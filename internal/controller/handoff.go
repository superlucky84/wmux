package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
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
	// Promoted marks a handoff or report the user made from the holder's last reply (`p`). The holder's own later
	// `wmux report --for` then replaces a promoted report once instead of being refused (DC-61).
	Promoted bool `json:"promoted,omitempty"`
	// Relayed marks an instruction created by token-exhaustion auto-relay (DC-70).
	Relayed bool `json:"relayed,omitempty"`
	// RelayID identifies the relay_runs record that created this relayed instruction.
	RelayID string `json:"relay_id,omitempty"`
	// SupersededBy names the replacement instruction created when this instruction was emergency-relayed (DC-73).
	SupersededBy string `json:"superseded_by,omitempty"`
}

func (in Instruction) AwaitingHandoff() bool {
	return in.Handoff != nil && in.Handoff.Next == "" && in.Handoff.Report == "" && in.Handoff.SupersededBy == "" && (in.State == "accepted" || in.State == "started")
}

func (in Instruction) HandoffStatus() string {
	h := in.Handoff
	switch {
	case h == nil:
		return ""
	case h.SupersededBy != "":
		return "자동 릴레이 이관 · " + h.SupersededBy
	case h.Next != "":
		if len(h.Steps) > 0 {
			return "인계 등록 → " + h.Steps[0].Target + " · " + h.Next
		}
		return "인계 등록 · " + h.Next
	case h.Report != "":
		return "최종 보고 · " + h.Report
	case !in.AwaitingHandoff():
		if h.Relayed {
			return "자동 릴레이 작업"
		}
		return "인계 작업"
	case len(h.Steps) > 0:
		return "인계 대기 → " + h.Steps[0].Target
	default:
		return "최종 보고 대기"
	}
}

func (h Handoff) prompt(id string) string {
	if len(h.Steps) == 0 {
		return "작업을 마치면 관제탑에 최종 결과를 보고하세요. 셸 명령: wmux report --for " + id + " '결과 요약' (여러 줄은 --stdin 또는 --body-file 파일)"
	}
	return fmt.Sprintf("작업을 마치면 %s에게 인계하세요. 다음 작업: %s\n셸 명령: wmux handoff --for %s '결과와 참고사항' (여러 줄은 --stdin 또는 --body-file 파일)", h.Steps[0].Target, h.Steps[0].Body, id)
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

func (s *Service) finishHandoff(tx *sql.Tx, cid string, in Instruction, promotedReplyID string) error {
	return s.finishHandoffAs(tx, cid, in, promotedReplyID, false)
}

// finishHandoffAs stores the handoff and its event; replaced marks the holder's own report taking the place of one
// the user promoted earlier.
func (s *Service) finishHandoffAs(tx *sql.Tx, cid string, in Instruction, promotedReplyID string, replaced bool) error {
	return s.finishHandoffKind(tx, cid, in, promotedReplyID, replaced, "")
}

func (s *Service) finishHandoffKind(tx *sql.Tx, cid string, in Instruction, promotedReplyID string, replaced bool, overrideKind string) error {
	if promotedReplyID != "" {
		in.Handoff.Promoted = true
	}
	data, err := json.Marshal(in.Handoff)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE instructions SET handoff=?, updated_at=? WHERE instruction_id=?", string(data), s.stamp(), in.ID); err != nil {
		return err
	}
	kind := overrideKind
	if kind == "" {
		kind = "handoff.registered"
		if in.Handoff.Report != "" {
			kind = "handoff.reported"
		}
	}
	payload := map[string]string{"instruction_id": in.ID, "next": in.Handoff.Next}
	if promotedReplyID != "" {
		payload["promoted_reply_id"] = promotedReplyID
	}
	if replaced {
		payload["replaced_promoted"] = "true"
	}
	if overrideKind == "handoff.auto_promoted" {
		payload["source_session_id"] = in.Target.SessionID
		payload["from_alias"] = aliasOfTx(tx, in.Target.SessionID)
		if len(in.Handoff.Steps) > 0 {
			payload["to_alias"] = in.Handoff.Steps[0].Target
		} else {
			payload["report"] = "true"
		}
	}
	return s.event(tx, cid, kind, in.ID, payload)
}

type pendingHandoff struct {
	ID         string
	NextTarget string // "" when final report is expected
}

// pendingHandoffsTx lists only settled (accepted/started) instructions awaiting handoff or report.
// delivery_unknown instructions are intentionally excluded so the daemon never discloses an unconfirmed
// instruction ID that Advance relies on as proof of delivery (agent-ack, DESIGN 16.5).
func pendingHandoffsTx(tx *sql.Tx, cid string, from SessionRef) []pendingHandoff {
	rows, err := tx.Query(`SELECT instruction_id, handoff FROM instructions
WHERE controller_id = ? AND target_session_id = ? AND target_epoch = ?
  AND handoff IS NOT NULL AND state IN ('accepted', 'started')
ORDER BY queue_position, created_at`, cid, from.SessionID, from.Epoch)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var list []pendingHandoff
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return list
		}
		var h Handoff
		if err := json.Unmarshal([]byte(raw), &h); err != nil {
			continue
		}
		if h.Next != "" || h.Report != "" || h.SupersededBy != "" {
			continue
		}
		item := pendingHandoff{ID: id}
		if len(h.Steps) > 0 {
			item.NextTarget = h.Steps[0].Target
		}
		list = append(list, item)
	}
	return list
}

func pendingIDs(list []pendingHandoff) []string {
	ids := make([]string, 0, len(list))
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	return ids
}

func suggestForPending(list []pendingHandoff) string {
	switch len(list) {
	case 0:
		return "현재 이 세션에 인계 또는 보고 대기 중인 지시가 없습니다"
	case 1:
		p := list[0]
		if p.NextTarget != "" {
			return fmt.Sprintf("wmux handoff --for %s --stdin", p.ID)
		}
		return fmt.Sprintf("wmux report --for %s --stdin", p.ID)
	default:
		first := list[0]
		cmd := "report"
		if first.NextTarget != "" {
			cmd = "handoff"
		}
		return fmt.Sprintf("pending_ids 중 완료한 지시 ID를 골라 다시 실행하세요 (예: wmux %s --for %s --stdin)", cmd, first.ID)
	}
}

// Advance accepts exactly one explicit handoff or final report for a received instruction.
func (s *Service) Advance(ctx context.Context, cid string, from SessionRef, id, body string, report bool) (Told, error) {
	var out Told
	id = strings.TrimSpace(id)
	body = strings.TrimSpace(body)
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, cid, from); err != nil {
			return err
		}
		if err := agentSharingOpen(tx, cid); err != nil {
			return err
		}
		pending := pendingHandoffsTx(tx, cid, from)
		ids := pendingIDs(pending)
		if id == "" {
			return &AgentError{
				Sentinel:        ErrInvalid,
				ErrorCode:       "missing_instruction_id",
				Reason:          "대상 지시 ID(--for)가 지정되지 않았습니다",
				PendingIDs:      ids,
				SuggestedAction: suggestForPending(pending),
			}
		}
		in, err := loadInstruction(tx, cid, id)
		if err != nil {
			switch {
			case errors.Is(err, ErrNotFound):
				return &AgentError{
					Sentinel:        ErrNotFound,
					ErrorCode:       "instruction_not_found",
					Reason:          fmt.Sprintf("지시 %q을(를) 찾을 수 없습니다", id),
					PendingIDs:      ids,
					SuggestedAction: suggestForPending(pending),
				}
			case errors.Is(err, ErrOutOfScope):
				return &AgentError{
					Sentinel:        ErrOutOfScope,
					ErrorCode:       "out_of_scope",
					Reason:          "해당 지시는 이 관제탑의 소속이 아닙니다",
					PendingIDs:      ids,
					SuggestedAction: suggestForPending(pending),
				}
			default:
				return err
			}
		}
		if in.Target != from {
			return &AgentError{
				Sentinel:        ErrOutOfScope,
				ErrorCode:       "out_of_scope",
				Reason:          "해당 지시는 이 세션의 담당이 아닙니다",
				PendingIDs:      ids,
				SuggestedAction: suggestForPending(pending),
			}
		}
		if in.State == "delivery_unknown" {
			// The recipient names this instruction's ID, which only the delivered text carries: it arrived. A handoff
			// held mid-turn is often recorded only after its turn started, so settle it here instead of refusing.
			if err := s.acceptByAgentTx(tx, cid, id); err != nil {
				return err
			}
			in.State = "accepted"
		}
		// A report the user promoted from an earlier reply gives way, once, to the holder's own report.
		replacing := report && in.Handoff != nil && in.Handoff.Promoted && in.Handoff.Report != "" &&
			in.Handoff.SupersededBy == "" && len(in.Handoff.Steps) == 0 && (in.State == "accepted" || in.State == "started")
		if !in.AwaitingHandoff() && !replacing {
			if in.Handoff != nil && in.Handoff.SupersededBy != "" {
				action := "한도 소진으로 이미 다른 세션으로 자동 인계된 지시이므로 다시 인계하거나 보고할 필요가 없습니다"
				if len(pending) > 0 {
					action = suggestForPending(pending)
				}
				return &AgentError{
					Sentinel:        ErrTransition,
					ErrorCode:       "already_relayed",
					Reason:          fmt.Sprintf("이미 자동 릴레이(%s)로 이관된 지시입니다", in.Handoff.SupersededBy),
					PendingIDs:      ids,
					SuggestedAction: action,
				}
			}
			if in.Handoff != nil && (in.Handoff.Next != "" || in.Handoff.Report != "") {
				action := "이미 인계 또는 보고가 완료된 지시이므로 다시 실행할 필요가 없습니다"
				if in.Handoff.Promoted && in.Handoff.Next != "" {
					action = fmt.Sprintf("사용자가 관제탑에서 당신의 마지막 답변으로 %s에게 이미 인계했습니다. 그 뒤에 더 전할 내용이 있으면 wmux tell %s '추가 내용'으로 보내세요", in.Handoff.Steps[0].Target, in.Handoff.Steps[0].Target)
				}
				if len(pending) > 0 {
					action = suggestForPending(pending)
				}
				return &AgentError{
					Sentinel:        ErrTransition,
					ErrorCode:       "already_completed",
					Reason:          "이미 인계 또는 보고가 완료된 지시입니다",
					PendingIDs:      ids,
					SuggestedAction: action,
				}
			}
			action := suggestForPending(pending)
			if len(pending) == 0 && in.State == "registered" {
				action = "아직 전달되지 않은 지시입니다. wmux inbox --json 으로 수신함을 먼저 확인하세요"
			}
			return &AgentError{
				Sentinel:        ErrTransition,
				ErrorCode:       "not_awaiting_handoff",
				Reason:          "인계 또는 보고 대기 중인 지시가 아닙니다",
				PendingIDs:      ids,
				SuggestedAction: action,
			}
		}
		switch {
		case body == "":
			return &AgentError{
				Sentinel:        ErrInvalid,
				ErrorCode:       "empty_body",
				Reason:          fmt.Sprintf("결과는 1~%d바이트로 작성하세요", MaxPlanBody),
				PendingIDs:      ids,
				SuggestedAction: "비어 있지 않은 결과를 --stdin 또는 --body-file로 전달해 다시 실행하세요",
			}
		case len(body) > MaxPlanBody:
			return &AgentError{
				Sentinel:        ErrInvalid,
				ErrorCode:       "body_too_large",
				Reason:          fmt.Sprintf("결과는 1~%d바이트로 작성하세요 (현재 %d바이트)", MaxPlanBody, len(body)),
				PendingIDs:      ids,
				SuggestedAction: fmt.Sprintf("핵심 요약만 남겨 %d바이트 이하로 줄인 뒤 다시 실행하세요", MaxPlanBody),
			}
		}
		h := in.Handoff
		if report != (len(h.Steps) == 0) {
			if report {
				return &AgentError{
					Sentinel:        ErrInvalid,
					ErrorCode:       "wrong_command",
					Reason:          fmt.Sprintf("지시 %s은(는) 최종 보고가 아니라 %s에게 인계해야 하는 지시입니다", id, h.Steps[0].Target),
					PendingIDs:      ids,
					SuggestedAction: fmt.Sprintf("wmux handoff --for %s --stdin", id),
				}
			}
			return &AgentError{
				Sentinel:        ErrInvalid,
				ErrorCode:       "wrong_command",
				Reason:          fmt.Sprintf("지시 %s은(는) 다음 인계 대상이 없는 최종 보고 지시입니다", id),
				PendingIDs:      ids,
				SuggestedAction: fmt.Sprintf("wmux report --for %s --stdin", id),
			}
		}
		if report {
			h.Report = body
			h.Promoted = false
			out.InstructionID = id
			if replacing {
				return s.finishHandoffAs(tx, cid, in, "", true)
			}
		} else {
			next := h.Steps[0]
			if err := checkSteps(tx, cid, h.Steps[:1]); err != nil {
				if errors.Is(err, ErrProposalChanged) {
					return &AgentError{
						Sentinel:        ErrProposalChanged,
						ErrorCode:       "proposal_changed",
						Reason:          fmt.Sprintf("인계 대상 %s가 바뀌었습니다", next.Target),
						PendingIDs:      ids,
						SuggestedAction: "다음 담당자 세션이 변경되었습니다. 사용자에게 관제탑에서 대상 세션 상태를 확인해 달라고 요청하세요",
					}
				}
				return err
			}
			if err := s.messageTx(tx, cid, from, next.Target, body, next.Body, &Handoff{Steps: h.Steps[1:], Approved: h.Approved}, &out); err != nil {
				var aErr *AgentError
				if errors.As(err, &aErr) && len(aErr.PendingIDs) == 0 && len(ids) > 0 {
					aErr.PendingIDs = ids
				}
				return err
			}
			h.Next = out.InstructionID
		}
		return s.finishHandoff(tx, cid, in, "")
	})
	if err != nil {
		return Told{}, err
	}
	return out, nil
}

// PromoteResult describes the outcome of promoting a session's latest captured reply into a handoff or final report.
type PromoteResult struct {
	InstructionID     string `json:"instruction_id"`
	NextInstructionID string `json:"next_instruction_id,omitempty"`
	ReplyID           string `json:"reply_id"`
	FromAlias         string `json:"from_alias"`
	ToAlias           string `json:"to_alias,omitempty"`
	Report            bool   `json:"report"`
	Truncated         bool   `json:"truncated,omitempty"`
}

// TruncateUTF8Bytes truncates s to at most maxBytes on a valid UTF-8 boundary, appending suffix when truncated.
func TruncateUTF8Bytes(s string, maxBytes int, suffix string) (string, bool) {
	return truncateUTF8Bytes(s, maxBytes, suffix)
}

func truncateUTF8Bytes(s string, maxBytes int, suffix string) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	budget := maxBytes - len(suffix)
	if budget <= 0 {
		cut := min(len(suffix), maxBytes)
		for cut > 0 && cut < len(suffix) && !utf8.RuneStart(suffix[cut]) {
			cut--
		}
		return suffix[:cut], true
	}
	cut := budget
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], " \t\r\n") + suffix, true
}

// PromotePreview is what promoting would send, shown to the user before it is confirmed (DC-61).
type PromotePreview struct {
	InstructionID string `json:"instruction_id"`
	ReplyID       string `json:"reply_id"`
	CapturedAt    string `json:"captured_at"`
	FromAlias     string `json:"from_alias"`
	ToAlias       string `json:"to_alias,omitempty"`
	Report        bool   `json:"report"`
	// Asking is true when the reply ends by asking the user something: it is probably not the finished result.
	Asking    bool   `json:"asking,omitempty"`
	Body      string `json:"body"`
	Bytes     int    `json:"bytes"`
	Truncated bool   `json:"truncated,omitempty"`
}

// promoteSourceTx finds the reply promoting would use: the target's latest reply in the instruction's membership,
// captured after the instruction was registered.
func promoteSourceTx(tx *sql.Tx, cid string, in Instruction) (replyID, content, capturedAt string, err error) {
	if !in.AwaitingHandoff() {
		return "", "", "", fmt.Errorf("%w: 인계 또는 보고 대기 중인 지시가 아닙니다", ErrTransition)
	}
	if err := requireActive(tx, cid, in.Target); err != nil {
		return "", "", "", err
	}
	if err := sharingOpen(tx, cid); err != nil {
		return "", "", "", err
	}
	err = tx.QueryRow(`SELECT r.reply_id, r.content, r.captured_at FROM reply_snapshots r
JOIN task_runs t ON t.task_run_id = r.task_run_id
WHERE t.session_id = ? AND t.membership_epoch = ?
ORDER BY r.captured_at DESC, r.reply_id DESC LIMIT 1`, in.Target.SessionID, in.Target.Epoch).Scan(&replyID, &content, &capturedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", fmt.Errorf("%w: 승격할 마지막 답변이 아직 없습니다", ErrNotFound)
	}
	if err != nil {
		return "", "", "", err
	}
	if in.CreatedAt != "" && capturedAt < in.CreatedAt {
		return "", "", "", fmt.Errorf("%w: 이 인계 지시 이후에 도착한 새 답변이 아직 없습니다", ErrNotFound)
	}
	if strings.TrimSpace(content) == "" {
		return "", "", "", fmt.Errorf("%w: 마지막 답변이 비어 있어 승격할 수 없습니다", ErrInvalid)
	}
	return replyID, content, capturedAt, nil
}

// PreviewPromote shows the reply PromoteReply would send and where, without changing anything.
func (s *Service) PreviewPromote(ctx context.Context, cid, id string) (PromotePreview, error) {
	var p PromotePreview
	err := s.tx(ctx, func(tx *sql.Tx) error {
		in, err := loadInstruction(tx, cid, id)
		if err != nil {
			return err
		}
		replyID, content, capturedAt, err := promoteSourceTx(tx, cid, in)
		if err != nil {
			return err
		}
		body, truncated := truncateUTF8Bytes(strings.TrimSpace(content), MaxPlanBody, "\n…(잘림)")
		p = PromotePreview{
			InstructionID: in.ID, ReplyID: replyID, CapturedAt: capturedAt,
			FromAlias: aliasOfTx(tx, in.Target.SessionID), Report: len(in.Handoff.Steps) == 0,
			Asking: ReplyAsksUser(content), Body: body, Bytes: len(body), Truncated: truncated,
		}
		if !p.Report {
			p.ToAlias = in.Handoff.Steps[0].Target
		}
		return nil
	})
	return p, err
}

// PromoteHandoff lets the operator promote a session's latest captured reply directly into a pending handoff or final
// report with one action when the agent finished its turn without calling `wmux handoff/report`.
func (s *Service) PromoteHandoff(ctx context.Context, cid, id string) (PromoteResult, error) {
	return s.PromoteReply(ctx, cid, id, "")
}

// PromoteReply promotes like PromoteHandoff. A non-empty replyID is the reply the user saw in the preview: when a
// newer reply has arrived since, nothing is promoted and the user looks again.
func (s *Service) PromoteReply(ctx context.Context, cid, id, replyID string) (PromoteResult, error) {
	var res PromoteResult
	err := s.tx(ctx, func(tx *sql.Tx) error {
		in, err := loadInstruction(tx, cid, id)
		if err != nil {
			return err
		}
		latest, content, _, err := promoteSourceTx(tx, cid, in)
		if err != nil {
			return err
		}
		if replyID != "" && latest != replyID {
			return fmt.Errorf("%w: 확인한 뒤 새 답변이 도착했습니다. 다시 확인해 주세요", ErrRevisionConflict)
		}
		replyID = latest
		body, truncated := truncateUTF8Bytes(strings.TrimSpace(content), MaxPlanBody, "\n…(잘림)")
		h := in.Handoff
		res = PromoteResult{
			InstructionID: in.ID,
			ReplyID:       replyID,
			FromAlias:     aliasOfTx(tx, in.Target.SessionID),
			Report:        len(h.Steps) == 0,
			Truncated:     truncated,
		}
		if res.Report {
			h.Report = body
		} else {
			next := h.Steps[0]
			if err := checkSteps(tx, cid, h.Steps[:1]); err != nil {
				return err
			}
			var told Told
			if err := s.messageTx(tx, cid, in.Target, next.Target, body, next.Body, &Handoff{Steps: h.Steps[1:], Approved: h.Approved}, &told); err != nil {
				return err
			}
			h.Next = told.InstructionID
			res.NextInstructionID = told.InstructionID
			res.ToAlias = next.Target
		}
		return s.finishHandoff(tx, cid, in, replyID)
	})
	if err != nil {
		return PromoteResult{}, err
	}
	return res, nil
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

// AutoPromoteReady promotes approved handoff/report instructions whose holder finished with a non-asking reply
// and stayed continuously idle for at least auto_promote_after_sec (DC-72).
// Each candidate runs in its own transaction (so a failed messageTx rolls back cleanly) and at most one
// instruction per session is promoted per pass (H6).
func (s *Service) AutoPromoteReady(ctx context.Context, now time.Time, daemonStartedAt string) (int, error) {
	type cand struct {
		controllerID  string
		instructionID string
		sessionID     string
		epoch         int
		afterSec      int
		enabledAt     string
	}
	var list []cand
	if err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT c.controller_id, i.instruction_id, i.target_session_id, i.target_epoch,
c.auto_promote_after_sec, c.auto_promote_enabled_at
FROM instructions i
JOIN controllers c ON c.controller_id = i.controller_id
JOIN sessions s ON s.session_id = i.target_session_id
JOIN memberships m ON m.session_id = i.target_session_id AND m.epoch = i.target_epoch
WHERE c.deleted_at IS NULL AND c.auto_promote = 1 AND c.sharing_enabled = 1 AND c.automation_paused = 0
  AND c.auto_promote_enabled_at IS NOT NULL
  AND s.retired_at IS NULL AND m.state = 'active'
  AND i.handoff IS NOT NULL AND i.state IN ('accepted', 'started')
ORDER BY i.created_at ASC, i.rowid ASC`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c cand
			if err := rows.Scan(&c.controllerID, &c.instructionID, &c.sessionID, &c.epoch, &c.afterSec, &c.enabledAt); err != nil {
				return err
			}
			list = append(list, c)
		}
		return rows.Err()
	}); err != nil {
		return 0, err
	}

	promoted := 0
	promotedSessions := map[string]bool{}
	var errSkipPromote = errors.New("skip promote")
	for _, c := range list {
		if promotedSessions[c.sessionID] {
			continue
		}
		did := false
		err := s.tx(ctx, func(tx *sql.Tx) error {
			var autoPromote, sharing, paused int
			var enabledAt sql.NullString
			if err := tx.QueryRow(`SELECT auto_promote, sharing_enabled, automation_paused, auto_promote_enabled_at
FROM controllers WHERE controller_id = ? AND deleted_at IS NULL`, c.controllerID).Scan(&autoPromote, &sharing, &paused, &enabledAt); err != nil {
				return errSkipPromote
			}
			if autoPromote != 1 || sharing != 1 || paused != 0 || !enabledAt.Valid || enabledAt.String == "" {
				return errSkipPromote
			}
			in, err := loadInstruction(tx, c.controllerID, c.instructionID)
			if err != nil || !in.AwaitingHandoff() || !in.Handoff.Approved {
				return errSkipPromote
			}
			var replyID, content, capturedAt string
			var replySeq int64
			var replyGen int
			err = tx.QueryRow(`SELECT r.reply_id, r.content, r.captured_at, r.observation_seq, r.generation
FROM reply_snapshots r
JOIN task_runs t ON t.task_run_id = r.task_run_id
WHERE t.session_id = ? AND t.membership_epoch = ?
ORDER BY r.captured_at DESC, r.reply_id DESC LIMIT 1`,
				c.sessionID, c.epoch).Scan(&replyID, &content, &capturedAt, &replySeq, &replyGen)
			if errors.Is(err, sql.ErrNoRows) {
				return errSkipPromote
			}
			if err != nil {
				return err
			}
			if strings.TrimSpace(content) == "" {
				return errSkipPromote
			}
			if in.CreatedAt != "" && capturedAt < in.CreatedAt {
				return errSkipPromote
			}
			if capturedAt < enabledAt.String {
				return errSkipPromote
			}
			if ReplyAsksUser(content) {
				return errSkipPromote
			}

			var obsSeq int64
			var obsActivity Activity
			var obsGen int
			var obsAt string
			err = tx.QueryRow(`SELECT seq, activity, generation, observed_at FROM observations
WHERE session_id = ? AND membership_epoch = ? ORDER BY seq DESC LIMIT 1`,
				c.sessionID, c.epoch).Scan(&obsSeq, &obsActivity, &obsGen, &obsAt)
			if errors.Is(err, sql.ErrNoRows) {
				return errSkipPromote
			}
			if err != nil {
				return err
			}
			if obsActivity != ActivityIdle || obsSeq <= replySeq || obsGen != replyGen {
				return errSkipPromote
			}
			if daemonStartedAt != "" && obsAt < daemonStartedAt {
				return errSkipPromote
			}
			var interrupted int
			if err := tx.QueryRow(`SELECT count(*) FROM observations
WHERE session_id = ? AND membership_epoch = ? AND seq > ? AND activity != 'idle'`,
				c.sessionID, c.epoch, replySeq).Scan(&interrupted); err != nil {
				return err
			}
			if interrupted > 0 {
				return errSkipPromote
			}
			var idleSince string
			if daemonStartedAt != "" {
				err = tx.QueryRow(`SELECT observed_at FROM observations
WHERE session_id = ? AND membership_epoch = ? AND seq > ? AND activity = 'idle' AND observed_at >= ?
ORDER BY seq ASC LIMIT 1`, c.sessionID, c.epoch, replySeq, daemonStartedAt).Scan(&idleSince)
			} else {
				err = tx.QueryRow(`SELECT observed_at FROM observations
WHERE session_id = ? AND membership_epoch = ? AND seq > ? AND activity = 'idle'
ORDER BY seq ASC LIMIT 1`, c.sessionID, c.epoch, replySeq).Scan(&idleSince)
			}
			if errors.Is(err, sql.ErrNoRows) {
				return errSkipPromote
			}
			if err != nil {
				return err
			}
			sinceTime, err := time.Parse(time.RFC3339Nano, idleSince)
			if err != nil {
				return errSkipPromote
			}
			after := time.Duration(c.afterSec) * time.Second
			if after <= 0 {
				after = time.Duration(DefaultAutoPromoteAfterSec) * time.Second
			}
			if now.UTC().Sub(sinceTime) < after {
				return errSkipPromote
			}

			body, _ := truncateUTF8Bytes(strings.TrimSpace(content), MaxPlanBody, "\n…(잘림)")
			h := in.Handoff
			if len(h.Steps) == 0 {
				h.Report = body
			} else {
				next := h.Steps[0]
				if err := checkSteps(tx, c.controllerID, h.Steps[:1]); err != nil {
					return errSkipPromote
				}
				var told Told
				if err := s.messageTx(tx, c.controllerID, in.Target, next.Target, body, next.Body, &Handoff{Steps: h.Steps[1:], Approved: h.Approved}, &told); err != nil {
					// Return error to roll back any conversation row inserted before messageTx failed (H6).
					return errSkipPromote
				}
				h.Next = told.InstructionID
			}
			if err := s.finishHandoffKind(tx, c.controllerID, in, replyID, false, "handoff.auto_promoted"); err != nil {
				return err
			}
			did = true
			return nil
		})
		if err != nil && !errors.Is(err, errSkipPromote) {
			return promoted, err
		}
		if did {
			promotedSessions[c.sessionID] = true
			promoted++
		}
	}
	return promoted, nil
}
