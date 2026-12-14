package controller

import (
	"context"
	"database/sql"
	"fmt"
)

// deliveryProblem checks the route for this membership, including its opt-in receiver.
func deliveryProblem(tx *sql.Tx, ref SessionRef, blocked func(string) string) (string, error) {
	if blocked == nil {
		return "", nil
	}
	var provider, alias string
	var receives bool
	err := tx.QueryRow(`SELECT s.provider, s.alias, m.receive_conversation_id IS NOT NULL
FROM sessions s JOIN memberships m USING (session_id) WHERE s.session_id = ? AND m.epoch = ?`, ref.SessionID, ref.Epoch).Scan(&provider, &alias, &receives)
	if err != nil || receives {
		return "", err
	}
	if reason := blocked(provider); reason != "" {
		return fmt.Sprintf("%s (%s): %s", alias, provider, reason), nil
	}
	return "", nil
}

// Received is one item claimed by a model-run receiver. Only its acknowledgement confirms the handoff.
type Received struct {
	Target    SessionRef `json:"target"`
	AttemptID string     `json:"attempt_id,omitempty"`
	Payload   string     `json:"payload,omitempty"`
}

// Receive opts in the current Antigravity conversation and claims one released instruction in queue order.
// A lost socket response or failed output leaves the delivery unknown and blocks further handoffs.
func (s *Service) Receive(ctx context.Context, tower string, ref SessionRef, cid, ack string) (Received, error) {
	result := Received{Target: ref}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, tower, ref); err != nil {
			return err
		}
		var provider, native, receiver, pausedAt string
		var paused bool
		if err := tx.QueryRow(`SELECT s.provider, coalesce(m.native_conversation_id,''), coalesce(m.receive_conversation_id,''),
c.automation_paused, coalesce(c.paused_at,'') FROM memberships m JOIN sessions s USING(session_id) JOIN controllers c USING(controller_id)
WHERE m.session_id=? AND m.epoch=?`, ref.SessionID, ref.Epoch).Scan(&provider, &native, &receiver, &paused, &pausedAt); err != nil {
			return err
		}
		if provider != "antigravity" || cid == "" || (native != "" && native != cid) || (receiver != "" && receiver != cid) {
			return fmt.Errorf("%w: 현재 Antigravity 대화와 수신 대상이 일치하지 않습니다", ErrBindingChanged)
		}
		if ack != "" {
			if receiver == "" {
				return ErrBindingChanged
			}
			return s.ackReceive(tx, tower, ref, ack)
		}
		if receiver == "" {
			if _, err := tx.Exec("UPDATE memberships SET receive_conversation_id=? WHERE session_id=? AND epoch=?", cid, ref.SessionID, ref.Epoch); err != nil {
				return err
			}
			if err := s.event(tx, tower, "session.receive_enabled", ref.SessionID, ref); err != nil {
				return err
			}
		}
		var blocked bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM instructions WHERE target_session_id=?
AND state IN ('delivery_unknown','dispatching'))`, ref.SessionID).Scan(&blocked); err != nil || blocked {
			return err
		}
		if !paused {
			pausedAt = ""
		}
		item, found, err := nextInstruction(tx, ref, paused, pausedAt)
		if err != nil || !found {
			return err
		}
		if item.attachmentBlocked {
			return fmt.Errorf("%w: 첨부 자료를 확인할 수 없습니다", ErrInvalid)
		}
		if item.origin == string(OriginAutonomous) {
			if err := sharingOpen(tx, tower); err != nil {
				return err
			}
		}
		result.Payload = PayloadWithSource(item.body, item.material, item.sourceAlias)
		result.AttemptID = s.newID("att")
		now := s.stamp()
		a := Attempt{AttemptID: result.AttemptID, InstructionID: item.instructionID, SessionID: ref.SessionID,
			State: "delivery_unknown", Reason: "wmux receive 출력 확인 대기"}
		if _, err := tx.Exec(`INSERT INTO dispatch_attempts (attempt_id,instruction_id,instruction_revision,membership_epoch,payload_sha256,
method,state,reason,started_at,finished_at) VALUES (?,?,?,?,?,'receive','delivery_unknown',?,?,?)`,
			a.AttemptID, a.InstructionID, item.revision, ref.Epoch, digest([]byte(result.Payload)), a.Reason, now, now); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE instructions SET state='delivery_unknown', updated_at=? WHERE instruction_id=?", now, a.InstructionID); err != nil {
			return err
		}
		return s.event(tx, tower, "dispatch.receive_claimed", a.InstructionID, a)
	})
	return result, err
}

func (s *Service) ackReceive(tx *sql.Tx, tower string, ref SessionRef, attempt string) error {
	a := Attempt{AttemptID: attempt, SessionID: ref.SessionID, State: "accepted", ReceiptID: "receive:" + attempt}
	var state string
	err := tx.QueryRow(`SELECT i.instruction_id,a.state FROM dispatch_attempts a JOIN instructions i USING(instruction_id)
WHERE a.attempt_id=? AND a.method='receive' AND i.target_session_id=? AND i.target_epoch=?`, attempt, ref.SessionID, ref.Epoch).Scan(&a.InstructionID, &state)
	if err != nil {
		return err
	}
	if state == "accepted" {
		return nil
	}
	if state != "delivery_unknown" {
		return ErrTransition
	}
	now := s.stamp()
	if _, err := tx.Exec(`UPDATE dispatch_attempts SET state='accepted', receipt_id=?, reason=NULL, finished_at=? WHERE attempt_id=?`, a.ReceiptID, now, attempt); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE instructions SET state='accepted', updated_at=? WHERE instruction_id=? AND state='delivery_unknown'", now, a.InstructionID); err != nil {
		return err
	}
	return s.event(tx, tower, "dispatch.settled", a.InstructionID, a)
}
