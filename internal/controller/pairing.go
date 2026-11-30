package controller

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// PairingTTL bounds how long an issued code can be claimed.
const PairingTTL = 15 * time.Minute

// PairingWaitReason explains why a registered instruction has not been attempted.
const PairingWaitReason = "대화 연결 대기"

const pairingPendingSQL = `(m.pairing_issued IS NOT NULL AND coalesce(m.native_conversation_id, '') = '')`

var (
	// ErrPairing reports an unknown, expired, used or mismatched pairing code.
	ErrPairing = errors.New("pairing code not valid")
)

const pairingAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func pairingCode() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = pairingAlphabet[int(b[i])%len(pairingAlphabet)]
	}
	return string(b[:])
}

// IssuePairing gives an active membership without a known conversation a one-time code.
func (s *Service) IssuePairing(ctx context.Context, controllerID string, ref SessionRef) (string, error) {
	code := pairingCode()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, controllerID, ref); err != nil {
			return err
		}
		b, err := recordedBinding(tx, ref)
		if err != nil {
			return err
		}
		if b.NativeConversationID != "" {
			return fmt.Errorf("%w: the conversation is already bound", ErrInvalid)
		}
		if _, err := tx.Exec("UPDATE memberships SET pairing_code = ?, pairing_issued = ?, pairing_claim = NULL WHERE session_id = ? AND epoch = ?",
			code, s.stamp(), ref.SessionID, ref.Epoch); err != nil {
			return err
		}
		return s.event(tx, controllerID, "session.pairing_issued", ref.SessionID, map[string]any{"session": ref})
	})
	return code, err
}

// Pairing is a claim waiting for confirmation.
type Pairing struct {
	ControllerID string     `json:"controller_id"`
	Ref          SessionRef `json:"session"`
	Code         string     `json:"code"`
	Issued       time.Time  `json:"issued"`
	Claim        string     `json:"claim,omitempty"`
	Provider     string     `json:"provider"`
	Binding      Binding    `json:"binding"`
}

// ClaimPairing records the conversation a command in the CLI named for the code. It is not bound until confirmed.
func (s *Service) ClaimPairing(ctx context.Context, code, nativeID string) (Pairing, error) {
	var p Pairing
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var issued string
		var claim sql.NullString
		err := tx.QueryRow(`SELECT s.controller_id, m.session_id, m.epoch, m.pairing_issued, m.pairing_claim, s.provider FROM memberships m
JOIN sessions s ON s.session_id = m.session_id WHERE m.pairing_code = ? AND m.state = 'active'`, code).
			Scan(&p.ControllerID, &p.Ref.SessionID, &p.Ref.Epoch, &issued, &claim, &p.Provider)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPairing
		}
		if err != nil {
			return err
		}
		p.Code = code
		p.Issued, _ = time.Parse(time.RFC3339Nano, issued)
		if claim.Valid || s.now().Sub(p.Issued) > PairingTTL {
			return fmt.Errorf("%w: already used or expired", ErrPairing)
		}
		if _, err := tx.Exec("UPDATE memberships SET pairing_claim = ? WHERE session_id = ? AND epoch = ?", nativeID, p.Ref.SessionID, p.Ref.Epoch); err != nil {
			return err
		}
		p.Claim = nativeID
		return s.event(tx, p.ControllerID, "session.pairing_claimed", p.Ref.SessionID, map[string]any{"session": p.Ref})
	})
	return p, err
}

// PendingPairings lists claims waiting for confirmation.
func (s *Service) PendingPairings(ctx context.Context) ([]Pairing, error) {
	var list []Pairing
	err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT s.controller_id, m.session_id, m.epoch, m.pairing_code, m.pairing_issued, m.pairing_claim, s.provider
FROM memberships m JOIN sessions s ON s.session_id = m.session_id WHERE m.state = 'active' AND m.pairing_claim IS NOT NULL`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var p Pairing
			var issued string
			if err := rows.Scan(&p.ControllerID, &p.Ref.SessionID, &p.Ref.Epoch, &p.Code, &issued, &p.Claim, &p.Provider); err != nil {
				rows.Close()
				return err
			}
			p.Issued, _ = time.Parse(time.RFC3339Nano, issued)
			list = append(list, p)
		}
		rows.Close()
		for i := range list {
			if list[i].Binding, err = recordedBinding(tx, list[i].Ref); err != nil {
				return err
			}
		}
		return nil
	})
	return list, err
}

// SettlePairing binds the claimed conversation once the provider's record confirmed it, or drops the claim (and the
// code) when the record contradicts it. Either way the code cannot be used again.
func (s *Service) SettlePairing(ctx context.Context, p Pairing, confirmed bool, reason string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := requireActive(tx, p.ControllerID, p.Ref); err != nil {
			return err
		}
		var claim sql.NullString
		if err := tx.QueryRow("SELECT pairing_claim FROM memberships WHERE session_id = ? AND epoch = ? AND pairing_code = ?",
			p.Ref.SessionID, p.Ref.Epoch, p.Code).Scan(&claim); err != nil || claim.String != p.Claim {
			return fmt.Errorf("%w: the claim changed", ErrPairing)
		}
		update := "UPDATE memberships SET pairing_code = NULL, pairing_claim = NULL WHERE session_id = ? AND epoch = ?"
		args := []any{p.Ref.SessionID, p.Ref.Epoch}
		if confirmed {
			update = "UPDATE memberships SET native_conversation_id = ?, pairing_code = NULL, pairing_claim = NULL WHERE session_id = ? AND epoch = ?"
			args = append([]any{p.Claim}, args...)
		}
		if _, err := tx.Exec(update, args...); err != nil {
			return err
		}
		kind := "session.paired"
		if !confirmed {
			kind = "session.pairing_rejected"
		}
		return s.event(tx, p.ControllerID, kind, p.Ref.SessionID, map[string]any{"session": p.Ref, "reason": reason})
	})
}
