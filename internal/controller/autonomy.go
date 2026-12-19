package controller

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Autonomous talk between member sessions of one tower (DESIGN 9.1): an agent sends with `tell`, reads its inbox,
// and sees its peers, only while the tower shares and runs. A conversation is the pair of sessions; its messages
// are counted against the tower's round-trip limit.

// Peer is what an agent learns about another member: no conversation content.
type Peer struct {
	Alias     string   `json:"alias"`
	Role      string   `json:"role,omitempty"`
	Provider  string   `json:"provider"`
	Activity  Activity `json:"activity"`
	TaskState string   `json:"current_task_state,omitempty"`
}

// InboxMessage is an autonomous message an agent took from its inbox.
type InboxMessage struct {
	InstructionID string `json:"instruction_id"`
	From          string `json:"from"`
	Body          string `json:"body"`
	SentAt        string `json:"sent_at"`
}

// AgentErrorDetail holds machine-readable recovery hints attached to agent CLI errors.
type AgentErrorDetail struct {
	Reason          string   `json:"reason,omitempty"`
	PendingIDs      []string `json:"pending_ids"`
	SuggestedAction string   `json:"suggested_action,omitempty"`
}

// AgentError wraps a sentinel controller error with a stable machine-readable code and recovery hints.
type AgentError struct {
	Sentinel        error
	ErrorCode       string
	Reason          string
	PendingIDs      []string
	SuggestedAction string
}

func (e *AgentError) Error() string {
	if e.Sentinel != nil {
		return fmt.Sprintf("%s: %s", e.Sentinel, e.Reason)
	}
	return e.Reason
}

func (e *AgentError) Unwrap() error { return e.Sentinel }
func (e *AgentError) Code() string  { return e.ErrorCode }
func (e *AgentError) Details() any {
	pending := e.PendingIDs
	if pending == nil {
		pending = []string{}
	}
	return AgentErrorDetail{
		Reason:          e.Reason,
		PendingIDs:      pending,
		SuggestedAction: e.SuggestedAction,
	}
}

// Told is the result of a tell, handoff, or report.
type Told struct {
	InstructionID  string `json:"instruction_id"`
	ConversationID string `json:"conversation_id,omitempty"`
	To             string `json:"to,omitempty"`
	Remaining      int    `json:"remaining_messages"` // -1 without a limit
	Stopped        bool   `json:"stopped"`            // this message reached the limit
}

func sharingOpen(tx *sql.Tx, controllerID string) error {
	var sharing, paused int
	if err := tx.QueryRow("SELECT sharing_enabled, automation_paused FROM controllers WHERE controller_id = ? AND deleted_at IS NULL", controllerID).
		Scan(&sharing, &paused); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: controller %q", ErrNotFound, controllerID)
		}
		return err
	}
	if sharing != 1 {
		return fmt.Errorf("%w: 이 관제탑은 공유가 꺼져 있어 에이전트끼리 정보를 주고받지 않습니다", ErrPolicy)
	}
	if paused != 0 {
		return fmt.Errorf("%w: 자동화가 일시정지되어 있습니다", ErrPolicy)
	}
	return nil
}

// agentSharingOpen enforces sharing/pause policy for agent.* commands with structured recovery hints.
func agentSharingOpen(tx *sql.Tx, controllerID string) error {
	var sharing, paused int
	if err := tx.QueryRow("SELECT sharing_enabled, automation_paused FROM controllers WHERE controller_id = ? AND deleted_at IS NULL", controllerID).
		Scan(&sharing, &paused); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: controller %q", ErrNotFound, controllerID)
		}
		return err
	}
	if sharing != 1 {
		return &AgentError{
			Sentinel:        ErrPolicy,
			ErrorCode:       "sharing_disabled",
			Reason:          "이 관제탑은 공유가 꺼져 있어 에이전트끼리 정보를 주고받지 않습니다",
			SuggestedAction: fmt.Sprintf("사용자에게 관제탑에서 공유를 켜 달라고 요청하세요 (TUI Ctrl+K → 공유 켜기 또는 wmux sharing on --tower %s)", controllerID),
		}
	}
	if paused != 0 {
		return &AgentError{
			Sentinel:        ErrPolicy,
			ErrorCode:       "automation_paused",
			Reason:          "자동화가 일시정지되어 있습니다",
			SuggestedAction: fmt.Sprintf("사용자에게 자동 전달 재개를 요청하세요 (TUI /pause 또는 wmux automation resume --tower %s)", controllerID),
		}
	}
	return nil
}

func aliasOfTx(tx *sql.Tx, sessionID string) string {
	var alias string
	tx.QueryRow("SELECT alias FROM sessions WHERE session_id = ?", sessionID).Scan(&alias)
	return alias
}

// Peers lists the other members of the caller's tower.
func (s *Service) Peers(ctx context.Context, controllerID string, from SessionRef) ([]Peer, error) {
	var list []Peer
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, controllerID, from); err != nil {
			return err
		}
		if err := agentSharingOpen(tx, controllerID); err != nil {
			return err
		}
		towers, err := towersTx(tx)
		if err != nil {
			return err
		}
		for _, t := range towers {
			if t.ID != controllerID {
				continue
			}
			for _, m := range t.Sessions {
				if m.SessionID == from.SessionID || m.Epoch == 0 {
					continue
				}
				p := Peer{Alias: m.Alias, Role: m.Role, Provider: m.Provider, Activity: m.Activity}
				tx.QueryRow(`SELECT state FROM task_runs WHERE session_id = ? AND membership_epoch = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`,
					m.SessionID, m.Epoch).Scan(&p.TaskState)
				list = append(list, p)
			}
		}
		return nil
	})
	return list, err
}

// Tell registers an autonomous message from one member to another, within the conversation limit.
func (s *Service) Tell(ctx context.Context, controllerID string, from SessionRef, toAlias, body string) (Told, error) {
	return s.sendMessage(ctx, controllerID, from, toAlias, body, nil)
}

func (s *Service) Handoff(ctx context.Context, controllerID string, from SessionRef, toAlias, body string) (Told, error) {
	return s.sendMessage(ctx, controllerID, from, toAlias, body, &Handoff{})
}

func (s *Service) sendMessage(ctx context.Context, controllerID string, from SessionRef, toAlias, body string, route *Handoff) (Told, error) {
	var out Told
	err := s.tx(ctx, func(tx *sql.Tx) error {
		return s.messageTx(tx, controllerID, from, toAlias, strings.TrimSpace(body), "", route, &out)
	})
	if err != nil {
		return Told{}, err
	}
	return out, nil
}

func (s *Service) messageTx(tx *sql.Tx, controllerID string, from SessionRef, toAlias, body, assignment string, route *Handoff, out *Told) error {
	if err := requireActive(tx, controllerID, from); err != nil {
		return err
	}
	if err := agentSharingOpen(tx, controllerID); err != nil {
		return err
	}
	switch {
	case body == "":
		return &AgentError{
			Sentinel:        ErrInvalid,
			ErrorCode:       "empty_body",
			Reason:          "보낼 내용이 비어 있습니다",
			SuggestedAction: "비어 있지 않은 내용을 위치 인자, --stdin, 또는 --body-file로 전달하세요",
		}
	case len(body) > MaxPlanBody:
		return &AgentError{
			Sentinel:        ErrInvalid,
			ErrorCode:       "body_too_large",
			Reason:          fmt.Sprintf("내용이 %d바이트를 넘습니다 (현재 %d바이트)", MaxPlanBody, len(body)),
			SuggestedAction: fmt.Sprintf("핵심 요약만 남겨 %d바이트 이하로 줄인 뒤 다시 실행하세요", MaxPlanBody),
		}
	}
	to, err := memberByAliasTx(tx, controllerID, toAlias)
	if err != nil {
		return &AgentError{
			Sentinel:        ErrInvalid,
			ErrorCode:       "peer_not_found",
			Reason:          err.Error(),
			SuggestedAction: "wmux peers --json 으로 현재 관제탑의 동료 별칭을 확인한 뒤 다시 실행하세요",
		}
	}
	if to.SessionID == from.SessionID {
		return &AgentError{
			Sentinel:        ErrInvalid,
			ErrorCode:       "self_target",
			Reason:          "자기 자신에게는 보낼 수 없습니다",
			SuggestedAction: "wmux peers --json 으로 다른 대상 별칭을 확인해 지정하세요",
		}
	}
	low, high := from.SessionID, to.SessionID
	if high < low {
		low, high = high, low
	}
	var limit int
	if err := tx.QueryRow("SELECT autonomy_limit FROM controllers WHERE controller_id = ?", controllerID).Scan(&limit); err != nil {
		return err
	}
	now := s.stamp()
	var messages int
	var stopped sql.NullString
	err = tx.QueryRow("SELECT conversation_id, messages, stopped_at FROM conversations WHERE controller_id = ? AND session_low = ? AND session_high = ?",
		controllerID, low, high).Scan(&out.ConversationID, &messages, &stopped)
	if errors.Is(err, sql.ErrNoRows) {
		out.ConversationID = s.newID("cnv")
		if _, err := tx.Exec(`INSERT INTO conversations (conversation_id, controller_id, session_low, session_high, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)`, out.ConversationID, controllerID, low, high, now, now); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if stopped.Valid || (limit > 0 && messages >= 2*limit) {
		return &AgentError{
			Sentinel:        ErrPolicy,
			ErrorCode:       "conversation_limit",
			Reason:          fmt.Sprintf("%s와 %s의 자율 대화가 왕복 한도(%d)에 이르러 멈췄습니다. 사용자가 다시 열어야 합니다", aliasOfTx(tx, from.SessionID), toAlias, limit),
			SuggestedAction: fmt.Sprintf("사용자에게 자율 대화를 다시 열어 달라고 요청하세요 (wmux sharing reset --tower %s)", controllerID),
		}
	}
	messages++
	out.To = toAlias
	out.Remaining = -1
	if limit > 0 {
		out.Remaining = 2*limit - messages
		out.Stopped = out.Remaining == 0
	}
	sender := aliasOfTx(tx, from.SessionID)
	var towerName string
	tx.QueryRow("SELECT name FROM controllers WHERE controller_id = ?", controllerID).Scan(&towerName)
	header := "[wmux · 세션 " + sender + " → " + toAlias + "]"
	if towerName != "" {
		header = "[wmux 관제탑 \"" + towerName + "\" · 세션 " + sender + " → " + toAlias + "]"
	}
	delivered := header + "\n" + body +
		"\n\n※ 답장 방법: 셸에서 `wmux tell " + sender + " \"내용\"` 실행 (여러 줄은 `--stdin`/`--body-file`, 동료: `wmux peers`, 수신함: `wmux inbox`)." +
		"\n※ CLI 내장 피어 도구(SendMessage 등)가 아니라 wmux 관제탑 메시지입니다."
	if route != nil {
		if assignment != "" {
			body = "다음 작업: " + assignment + "\n\n이전 담당자의 결과 (참고 자료):\n" + body
		}
		delivered = header + " [작업 인계]\n" + body
	}
	id, err := s.registerTx(tx, controllerID, InstructionRequest{Origin: OriginAutonomous, Target: to, Condition: Immediate, Body: delivered, handoff: route,
		SenderSessionID: from.SessionID, ConversationID: out.ConversationID})
	if err != nil {
		return err
	}
	out.InstructionID = id
	if _, err := tx.Exec("UPDATE conversations SET messages = ?, updated_at = ?, stopped_at = ?, stop_reason = ? WHERE conversation_id = ?",
		messages, now, nullIf(out.Stopped, now), nullIf(out.Stopped, "limit"), out.ConversationID); err != nil {
		return err
	}
	if out.Stopped {
		if err := s.event(tx, controllerID, "conversation.stopped", out.ConversationID, map[string]any{"conversation_id": out.ConversationID,
			"sessions": []string{low, high}, "reason": "limit", "limit": limit}); err != nil {
			return err
		}
	}
	return nil
}

func nullIf(set bool, value string) any {
	if set {
		return value
	}
	return nil
}

// Inbox hands the caller its waiting autonomous messages. Taking them is their receipt: each gets an accepted
// attempt by "inbox" in the same transaction, so the dispatcher can never deliver one again.
func (s *Service) Inbox(ctx context.Context, controllerID string, to SessionRef) ([]InboxMessage, error) {
	var list []InboxMessage
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, controllerID, to); err != nil {
			return err
		}
		if err := agentSharingOpen(tx, controllerID); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT instruction_id, revision, body, coalesce(sender_session_id, ''), created_at FROM instructions
WHERE target_session_id = ? AND target_epoch = ? AND origin = 'autonomous' AND state = 'registered' ORDER BY queue_position, created_at`,
			to.SessionID, to.Epoch)
		if err != nil {
			return err
		}
		type item struct {
			InboxMessage
			revision int
			sender   string
		}
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.InstructionID, &it.revision, &it.Body, &it.sender, &it.SentAt); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		rows.Close()
		now := s.stamp()
		for _, it := range items {
			attempt := s.newID("att")
			a := Attempt{AttemptID: attempt, InstructionID: it.InstructionID, SessionID: to.SessionID, State: "accepted", ReceiptID: "inbox:" + attempt}
			if _, err := tx.Exec(`INSERT INTO dispatch_attempts (attempt_id, instruction_id, instruction_revision, membership_epoch, payload_sha256, method,
state, receipt_id, started_at, finished_at) VALUES (?, ?, ?, ?, ?, 'inbox', 'accepted', ?, ?, ?)`, attempt, it.InstructionID, it.revision, to.Epoch,
				digest([]byte(it.Body)), a.ReceiptID, now, now); err != nil {
				return err
			}
			if _, err := tx.Exec("UPDATE instructions SET state = 'accepted', updated_at = ? WHERE instruction_id = ?", now, it.InstructionID); err != nil {
				return err
			}
			if err := s.event(tx, controllerID, "dispatch.settled", it.InstructionID, a); err != nil {
				return err
			}
			it.From = aliasOfTx(tx, it.sender)
			list = append(list, it.InboxMessage)
		}
		return nil
	})
	return list, err
}

// SetAutonomyLimit sets the tower's round-trip limit (0: no limit).
func (s *Service) SetAutonomyLimit(ctx context.Context, controllerID string, limit int) error {
	if limit < 0 {
		return fmt.Errorf("%w: limit %d", ErrInvalid, limit)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE controllers SET autonomy_limit = ? WHERE controller_id = ?", limit, controllerID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "controller.autonomy_limit", controllerID, map[string]any{"limit": limit})
	})
}

// ResetConversations reopens the tower's stopped conversations and starts their counts again.
func (s *Service) ResetConversations(ctx context.Context, controllerID string) (int, error) {
	n := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireController(tx, controllerID); err != nil {
			return err
		}
		result, err := tx.Exec("UPDATE conversations SET messages = 0, stopped_at = NULL, stop_reason = NULL, updated_at = ? WHERE controller_id = ?",
			s.stamp(), controllerID)
		if err != nil {
			return err
		}
		affected, _ := result.RowsAffected()
		n = int(affected)
		return s.event(tx, controllerID, "conversation.reset", controllerID, map[string]any{"conversations": n})
	})
	return n, err
}
