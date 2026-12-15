package controller

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

// Adapter is what the dispatcher needs from a provider adapter.
type Adapter interface {
	providers.Submitter
	providers.ReadyChecker
}

// Dispatcher is the single sender: for each target it hands at most one instruction to the provider at a time.
type Dispatcher struct {
	svc      *Service
	adapters map[string]Adapter
	// Timeout bounds one Submit call. A timeout leaves the outcome unknown.
	Timeout time.Duration
	// ReceiveWaiting reports whether a membership is actively waiting inside `wmux receive` right now.
	// When nil, any opted-in receiver yields to `wmux receive`; when set, only actively-waiting receivers
	// yield so idle Antigravity sessions can fall back to guarded direct delivery.
	ReceiveWaiting func(SessionRef) bool
}

// NewDispatcher binds adapters by provider name (sessions.provider).
func (s *Service) NewDispatcher(adapters map[string]Adapter) *Dispatcher {
	return &Dispatcher{svc: s, adapters: adapters, Timeout: 30 * time.Second}
}

// Attempt is the result of one dispatch attempt.
type Attempt struct {
	AttemptID     string `json:"attempt_id"`
	InstructionID string `json:"instruction_id"`
	SessionID     string `json:"session_id"`
	State         string `json:"state"`
	ReceiptID     string `json:"receipt_id,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

// DispatchReport lists what one pass did and why other ready instructions waited.
type DispatchReport struct {
	Attempts []Attempt         `json:"attempts"`
	Waiting  map[string]string `json:"waiting"` // instruction ID -> reason
}

type candidate struct {
	attachmentBlocked bool
	// routed is a step of a handoff route the user approved (Handoff.Approved).
	routed bool
	// busyOK lets a routed immediate instruction go to a target that is mid-turn, when its adapter can hold it
	// (providers.BusyReadyChecker); whileBusy records that this attempt goes that way.
	busyOK, whileBusy                                                                                         bool
	instructionID, controllerID, sessionID, provider, body, material, nativeID, origin, condition, delegation string
	confirmed, confirmRequested                                                                               string
	towerName, targetAlias, sourceAlias, senderAlias                                                          string
	sharingEnabled                                                                                            bool
	epoch, revision                                                                                           int
	// userNowOnly is set when only what the user sends now may go to this target (paused tower or limited path);
	// since, while paused, is the start of the pause: only what the user sent after it goes.
	userNowOnly bool
	since       string
}

// directOnly reports whether a limited delivery path may carry this instruction: only what the user sends right now
// (a direct instruction, a reply the user picked to relay, or an immediate step of a main plan the user confirmed).
// Conditional, rule and autonomous deliveries need a verified path (DESIGN 5.10, 10.2).
// An instruction the user confirmed with "send now" after its condition was met is also what the user sends now (DC-48).
func (c candidate) directOnly() bool {
	userNow := c.origin == "user_direct" || c.origin == "user_relay" || (c.origin == "main_plan" && c.delegation != "")
	return (userNow && c.condition == "immediate") || c.confirmed != ""
}

// routedNow reports an immediate step of a handoff route the user approved. A limited path carries it too: the user
// confirmed the whole route, and each step is an explicit handoff by the previous agent (`wmux handoff`), not an
// unattended message.
func (c candidate) routedNow() bool { return c.routed && c.condition == "immediate" }

const userNowCond = `((i.condition_kind = 'immediate' AND (i.origin IN ('user_direct', 'user_relay') OR (i.origin = 'main_plan' AND i.delegation_id IS NOT NULL))) OR i.confirmed_at IS NOT NULL)`

// userNowSQL selects what the user sends now, in SQL (the same set as directOnly).
const userNowSQL = ` AND ` + userNowCond

// limitedSQL selects what a limited path carries: what the user sends now, or an immediate step of an approved route.
const limitedSQL = ` AND (` + userNowCond + ` OR (i.condition_kind = 'immediate' AND ` + approvedRouteSQL + `))`

// approvedRouteSQL is a step of a route the user approved (Handoff.Approved).
const approvedRouteSQL = `coalesce(json_extract(i.handoff, '$.approved'), 0) = 1`

// queueFilter narrows the queue to what may go now.
type queueFilter int

const (
	queueAll     queueFilter = iota
	queueUserNow             // paused tower: only what the user sends now
	queueLimited             // limited path: what the user sends now, or an approved route step
)

func (f queueFilter) sql() string {
	switch f {
	case queueUserNow:
		return userNowSQL
	case queueLimited:
		return limitedSQL
	}
	return ""
}

// sentAtSQL is when the user sent an instruction: its confirmation, or its registration.
const sentAtSQL = `coalesce(i.confirmed_at, i.created_at)`

// submitLevel is the delivery capability of a provider's adapter ("" when the adapter does not describe itself:
// treated as verified, as the Phase 1 contract does).
func (d *Dispatcher) submitLevel(provider string) (providers.Level, bool) {
	adapter, ok := d.adapters[provider]
	if !ok {
		return "", false
	}
	if described, ok := adapter.(providers.Described); ok {
		return providers.LevelOf(described, providers.CapSubmit), true
	}
	return providers.Verified, true
}

var errNotReady = errors.New("not ready")

// RunOnce makes one pass over all targets. It never resubmits an attempt whose outcome is unknown.
func (d *Dispatcher) RunOnce(ctx context.Context) (DispatchReport, error) {
	report := DispatchReport{Waiting: map[string]string{}}
	list, err := d.candidates(ctx, report.Waiting)
	if err != nil {
		return report, err
	}
	for _, c := range list {
		adapter := d.adapters[c.provider]
		target := providers.Target{SessionID: c.sessionID, Epoch: c.epoch, NativeID: c.nativeID}
		ready, reason, err := adapter.Ready(ctx, target)
		c.whileBusy = false
		if busy, ok := adapter.(providers.BusyReadyChecker); ok && err == nil && c.busyOK {
			// A user-approved handoff may go mid-turn: the CLI holds it and runs it right after the current turn.
			// The mid-turn delivery path is taken only when its own check passed, since that path checks the screen
			// differently (an Antigravity draft); an idle target whose mid-turn check fails gets the ordinary path,
			// and the claim still stops it if the stored observation says it is working.
			if !ready {
				var busyReason string
				if ready, busyReason, err = busy.ReadyWhileBusy(ctx, target); err == nil && !ready && busyReason != "" {
					reason += " · " + busyReason
				}
				c.whileBusy = ready
			} else if ok, _, err := busy.ReadyWhileBusy(ctx, target); err == nil && ok {
				c.whileBusy = true // the stored observation can still say working when the CLI is idle
			}
		}
		if err != nil || !ready {
			if err != nil {
				reason = "readiness unknown: " + err.Error()
			}
			report.Waiting[c.instructionID] = "target not ready: " + reason
			continue
		}
		request, err := d.claim(ctx, c)
		if errors.Is(err, errNotReady) {
			report.Waiting[c.instructionID] = "changed before claim"
			continue
		}
		if err != nil {
			return report, err
		}
		attempt := d.submit(ctx, adapter, request)
		attempt.SessionID = c.sessionID
		if err := d.settle(ctx, c.controllerID, attempt); err != nil {
			// The attempt stays dispatching; recovery will mark it unknown. It is never resubmitted.
			return report, fmt.Errorf("record outcome of %s: %w", attempt.AttemptID, err)
		}
		report.Attempts = append(report.Attempts, attempt)
	}
	return report, nil
}

// candidates picks, per active membership, the first instruction that may go now, in queue order. While the tower
// is paused, or the provider's delivery is limited, only what the user sends now may go (9.1, IC-17); the items
// ahead of it wait with the reason, and nothing goes where delivery is unknown or unsupported.
func (d *Dispatcher) candidates(ctx context.Context, waiting map[string]string) ([]candidate, error) {
	var list []candidate
	err := d.svc.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT m.session_id, m.epoch, s.provider, s.controller_id, coalesce(m.native_conversation_id, ''), c.automation_paused,
coalesce(c.paused_at, ''), c.name, s.alias, c.sharing_enabled, m.receive_conversation_id IS NOT NULL, ` + pairingPendingSQL + ` FROM memberships m JOIN sessions s ON s.session_id = m.session_id JOIN controllers c ON c.controller_id = s.controller_id
WHERE m.state = 'active' AND c.deleted_at IS NULL ORDER BY s.created_at, m.session_id`)
		if err != nil {
			return err
		}
		type target struct {
			sessionID, provider, controllerID, nativeID, pausedAt, towerName, targetAlias string
			epoch, paused, sharing                                                        int
			receives, pairingPending                                                      bool
		}
		var targets []target
		for rows.Next() {
			var t target
			if err := rows.Scan(&t.sessionID, &t.epoch, &t.provider, &t.controllerID, &t.nativeID, &t.paused, &t.pausedAt,
				&t.towerName, &t.targetAlias, &t.sharing, &t.receives, &t.pairingPending); err != nil {
				rows.Close()
				return err
			}
			targets = append(targets, t)
		}
		rows.Close()
		for _, t := range targets {
			ref := SessionRef{SessionID: t.sessionID, Epoch: t.epoch}
			first, found, err := nextInstruction(tx, ref, false, "")
			if err != nil {
				return err
			}
			if !found {
				continue
			}
			if first.attachmentBlocked {
				waiting[first.instructionID] = "첨부 자료가 누락되거나 변경되어 전송을 보류했습니다"
				continue
			}
			if t.receives && (d.ReceiveWaiting == nil || d.ReceiveWaiting(ref)) {
				waiting[first.instructionID] = "Antigravity 대화에서 wmux receive 수신 대기"
				continue
			}
			level, ok := d.submitLevel(t.provider)
			switch {
			case !ok:
				waiting[first.instructionID] = "no adapter for provider " + t.provider
				continue
			case level != providers.Verified && level != providers.Limited:
				waiting[first.instructionID] = "delivery is " + string(level) + " for " + t.provider
				continue
			}
			userNowOnly := t.paused != 0 || level == providers.Limited
			since := ""
			if t.paused != 0 {
				since = t.pausedAt
			}
			c := first
			if userNowOnly {
				if c, found, err = nextQueued(tx, ref, onlyFilter(t.paused != 0), since); err != nil {
					return err
				}
				if !found || c.instructionID != first.instructionID {
					switch {
					case t.paused != 0:
						waiting[first.instructionID] = "automation paused: only what the user sends after the pause is delivered"
					case first.origin == "user_rule" || first.origin == "main_plan":
						// DC-48: the condition is met; the user may send it now. Ask once.
						waiting[first.instructionID] = ConfirmReason
						if first.confirmRequested == "" {
							if err := d.svc.requestConfirm(tx, t.controllerID, first); err != nil {
								return err
							}
						}
					default:
						waiting[first.instructionID] = "delivery to " + t.provider + " is limited: only instructions the user sends now are delivered"
					}
				}
				if !found {
					continue
				}
			}
			if c.attachmentBlocked {
				waiting[c.instructionID] = "첨부 자료를 확인할 수 없습니다"
				continue
			}
			if t.pairingPending {
				waiting[c.instructionID] = PairingWaitReason
				continue
			}
			c.busyOK = c.routedNow() && t.paused == 0 && d.canHoldMidTurn(t.provider)
			if ok, _, err := targetReadyFor(tx, ref, c.busyOK); err != nil || !ok {
				if err != nil {
					return err
				}
				continue
			}
			c.provider, c.controllerID, c.nativeID, c.userNowOnly, c.since = t.provider, t.controllerID, t.nativeID, userNowOnly, since
			c.towerName, c.targetAlias, c.sharingEnabled = t.towerName, t.targetAlias, t.sharing == 1
			list = append(list, c)
		}
		return nil
	})
	return list, err
}

// targetReady requires no in-flight or unknown delivery to the target and an idle observation newer than the last
// accepted delivery, so an unverified idle never releases the next instruction.
func targetReady(tx *sql.Tx, ref SessionRef) (bool, error) {
	ok, _, err := targetReadyFor(tx, ref, false)
	return ok, err
}

// targetReadyFor is targetReady that, with allowBusy, also takes a working observation (never a question or a
// permission prompt) newer than the last accepted delivery; busy reports that the target was mid-turn.
func targetReadyFor(tx *sql.Tx, ref SessionRef, allowBusy bool) (ready, busy bool, err error) {
	var blocking int
	if err := tx.QueryRow(`SELECT count(*) FROM instructions WHERE target_session_id = ? AND state IN ('dispatching', 'delivery_unknown')`,
		ref.SessionID).Scan(&blocking); err != nil {
		return false, false, err
	}
	if blocking > 0 {
		return false, false, nil
	}
	obs, seen, err := latest(tx, ref)
	if err != nil || !seen {
		return false, false, err
	}
	busy = obs.activity == ActivityWorking
	if obs.activity != ActivityIdle && !(allowBusy && busy) {
		return false, false, nil
	}
	var lastAccepted int64
	if err := tx.QueryRow(`SELECT coalesce(max(a.observation_seq), -1) FROM dispatch_attempts a JOIN instructions i ON i.instruction_id = a.instruction_id
WHERE i.target_session_id = ? AND a.state = 'accepted'`, ref.SessionID).Scan(&lastAccepted); err != nil {
		return false, false, err
	}
	return obs.seq > lastAccepted, busy, nil
}

// canHoldMidTurn reports whether the provider's adapter can take a handoff while its CLI is mid-turn.
func (d *Dispatcher) canHoldMidTurn(provider string) bool {
	_, ok := d.adapters[provider].(providers.BusyReadyChecker)
	return ok
}

func onlyFilter(paused bool) queueFilter {
	if paused {
		return queueUserNow
	}
	return queueLimited
}

// nextInstruction is the first registered instruction of the membership in queue order; with userNowOnly, the first
// one the user sends now, and with since, the first such one registered at or after it.
func nextInstruction(tx *sql.Tx, ref SessionRef, userNowOnly bool, since string) (candidate, bool, error) {
	if userNowOnly {
		return nextQueued(tx, ref, queueUserNow, since)
	}
	return nextQueued(tx, ref, queueAll, since)
}

// nextQueued is nextInstruction with an explicit filter.
func nextQueued(tx *sql.Tx, ref SessionRef, f queueFilter, since string) (candidate, bool, error) {
	c := candidate{sessionID: ref.SessionID, epoch: ref.Epoch}
	var material sql.NullString
	var count int
	filter := f.sql()
	args := []any{ref.SessionID, ref.Epoch}
	if since != "" {
		filter += " AND " + sentAtSQL + " >= ?"
		args = append(args, since)
	}
	err := tx.QueryRow(`SELECT i.instruction_id, i.revision, i.body, r.content, i.origin, i.condition_kind, coalesce(i.delegation_id, ''),
coalesce(i.confirmed_at, ''), coalesce(i.confirm_requested_at, ''),
coalesce(src_s.alias, mat_s.alias, ''), coalesce(snd_s.alias, ''),i.attachment_count, `+approvedRouteSQL+` FROM instructions i
LEFT JOIN reply_snapshots r ON r.reply_id = i.material_reply_id
LEFT JOIN task_runs mat_t ON mat_t.task_run_id = r.task_run_id
LEFT JOIN sessions mat_s ON mat_s.session_id = mat_t.session_id
LEFT JOIN task_runs src_t ON src_t.task_run_id = i.source_task_run_id
LEFT JOIN sessions src_s ON src_s.session_id = src_t.session_id
LEFT JOIN sessions snd_s ON snd_s.session_id = i.sender_session_id
WHERE i.target_session_id = ? AND i.target_epoch = ? AND i.state = 'registered'`+filter+` ORDER BY i.queue_position, i.created_at, i.instruction_id LIMIT 1`,
		args...).Scan(&c.instructionID, &c.revision, &c.body, &material, &c.origin, &c.condition, &c.delegation,
		&c.confirmed, &c.confirmRequested, &c.sourceAlias, &c.senderAlias, &count, &c.routed)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err == nil && count > 0 {
		var valid bool
		c.body, valid, err = attachedPayload(tx, c.instructionID, c.body, count)
		c.attachmentBlocked = !valid
	}
	c.material = material.String
	return c, err == nil, err
}

// Payload is the exact text a provider receives for an instruction with this body and material (also what the
// tower screen copies when it cannot deliver, DC-48).
func Payload(body, material string) string { return payloadWithSource(body, material, "") }

// PayloadWithSource formats an instruction with fixed reply material and its source session alias (DESIGN 11.4).
func PayloadWithSource(body, material, sourceAlias string) string {
	return payloadWithSource(body, material, sourceAlias)
}

func payloadWithSource(body, material, sourceAlias string) string {
	if material == "" {
		return body
	}
	sep := "\n\n---\n"
	if sourceAlias != "" {
		sep = "\n\n--- " + sourceAlias + "의 답변 ---\n"
	}
	return body + sep + material
}

// claim re-checks everything inside one transaction and commits the attempt before anything is submitted.
func (d *Dispatcher) claim(ctx context.Context, c candidate) (providers.SubmitRequest, error) {
	request := providers.SubmitRequest{AttemptID: d.svc.newID("att"), InstructionID: c.instructionID, Revision: c.revision,
		Target: providers.Target{SessionID: c.sessionID, Epoch: c.epoch, NativeID: c.nativeID},
		Meta: providers.DeliveryMeta{TowerName: c.towerName, Origin: c.origin, Condition: c.condition,
			TargetAlias: c.targetAlias, SourceAlias: c.sourceAlias, SenderAlias: c.senderAlias, SharingEnabled: c.sharingEnabled},
		WhileBusy: c.whileBusy}
	request.Payload = payloadWithSource(c.body, c.material, c.sourceAlias)
	request.PayloadSHA256 = digest([]byte(request.Payload))
	err := d.svc.tx(ctx, func(tx *sql.Tx) error {
		var paused int
		var pausedAt string
		if err := tx.QueryRow("SELECT automation_paused, coalesce(paused_at, '') FROM controllers WHERE controller_id = ?", c.controllerID).
			Scan(&paused, &pausedAt); err != nil {
			return err
		}
		ref := SessionRef{SessionID: c.sessionID, Epoch: c.epoch}
		since := ""
		if paused != 0 {
			since = pausedAt
			if !c.directOnly() || (c.since != "" && c.since != pausedAt) {
				return errNotReady // paused, or paused again, since the pass began
			}
		}
		if err := requireActive(tx, c.controllerID, ref); err != nil {
			return errNotReady
		}
		ok, busy, err := targetReadyFor(tx, ref, c.busyOK && paused == 0)
		if err != nil {
			return err
		}
		if !ok || (busy && !c.whileBusy) {
			return errNotReady // the target became busy after the adapter said it was idle
		}
		filter := queueAll
		if c.userNowOnly || paused != 0 {
			filter = onlyFilter(paused != 0)
		}
		next, found, err := nextQueued(tx, ref, filter, since)
		if err != nil {
			return err
		}
		if !found || next.attachmentBlocked || next.instructionID != c.instructionID || next.revision != c.revision || payloadWithSource(next.body, next.material, next.sourceAlias) != request.Payload {
			return errNotReady
		}
		obs, _, err := latest(tx, ref)
		if err != nil {
			return err
		}
		now := d.svc.stamp()
		if _, err := tx.Exec(`INSERT INTO dispatch_attempts (attempt_id, instruction_id, instruction_revision, membership_epoch, payload_sha256,
method, observation_seq, state, started_at) VALUES (?, ?, ?, ?, ?, 'submit', ?, 'dispatching', ?)`, request.AttemptID, c.instructionID,
			c.revision, c.epoch, request.PayloadSHA256, obs.seq, now); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE instructions SET state = 'dispatching', updated_at = ? WHERE instruction_id = ?", now, c.instructionID); err != nil {
			return err
		}
		return d.svc.event(tx, c.controllerID, "dispatch.started", c.instructionID, map[string]any{"attempt_id": request.AttemptID,
			"instruction_id": c.instructionID, "revision": c.revision, "target": ref, "payload_sha256": request.PayloadSHA256})
	})
	return request, err
}

func (d *Dispatcher) submit(ctx context.Context, adapter Adapter, request providers.SubmitRequest) Attempt {
	attempt := Attempt{AttemptID: request.AttemptID, InstructionID: request.InstructionID}
	submitCtx, cancel := context.WithTimeout(ctx, d.Timeout)
	defer cancel()
	result, err := adapter.Submit(submitCtx, request)
	switch {
	case err != nil:
		attempt.State, attempt.Reason = "delivery_unknown", "submit error: "+err.Error()
	case result.Outcome == providers.Accepted && result.ReceiptID != "":
		attempt.State, attempt.ReceiptID = "accepted", result.ReceiptID
	case result.Outcome == providers.Accepted:
		attempt.State, attempt.Reason = "delivery_unknown", "accepted without an observable receipt"
	case result.Outcome == providers.NotSent:
		attempt.State, attempt.Reason = "not_sent", result.Reason
	default:
		attempt.State, attempt.Reason = "delivery_unknown", result.Reason
	}
	return attempt
}

func (d *Dispatcher) settle(ctx context.Context, controllerID string, a Attempt) error {
	// Use a fresh context: the outcome must be recorded even when the caller's context ended during Submit.
	return d.svc.tx(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
		return d.svc.settleAttempt(tx, controllerID, a, "dispatch.settled")
	})
}

func (s *Service) settleAttempt(tx *sql.Tx, controllerID string, a Attempt, kind string) error {
	now := s.stamp()
	if _, err := tx.Exec(`UPDATE dispatch_attempts SET state = ?, receipt_id = ?, reason = ?, finished_at = ? WHERE attempt_id = ? AND state = 'dispatching'`,
		a.State, nullable(a.ReceiptID), nullable(a.Reason), now, a.AttemptID); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE instructions SET state = ?, updated_at = ? WHERE instruction_id = ? AND state = 'dispatching'",
		a.State, now, a.InstructionID); err != nil {
		return err
	}
	return s.event(tx, controllerID, kind, a.InstructionID, a)
}

// RecoveryReport is what Recover found after a restart.
type RecoveryReport struct {
	PausedControllers int       `json:"paused_controllers"`
	Attempts          []Attempt `json:"attempts"`
}

// Recover runs before anything is dispatched after a start. It pauses automation of every tower (IC-14) and settles
// attempts left dispatching by a stop or crash: accepted only when the provider's own record matches the attempt
// exactly, otherwise delivery_unknown. Nothing is submitted again.
func (s *Service) Recover(ctx context.Context, adapters map[string]Adapter) (RecoveryReport, error) {
	var report RecoveryReport
	type open struct {
		request                providers.SubmitRequest
		controllerID, provider string
	}
	var pending []open
	err := s.tx(ctx, func(tx *sql.Tx) error {
		result, err := tx.Exec("UPDATE controllers SET automation_paused = 1, paused_reason = 'restart', paused_at = ? WHERE deleted_at IS NULL", s.stamp())
		if err != nil {
			return err
		}
		n, _ := result.RowsAffected()
		report.PausedControllers = int(n)
		if err := s.event(tx, "", "daemon.recovered", "", map[string]any{"paused_controllers": n}); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT a.attempt_id, a.instruction_id, a.instruction_revision, a.membership_epoch, a.payload_sha256,
i.target_session_id, i.controller_id, s.provider, coalesce(m.native_conversation_id, '') FROM dispatch_attempts a
JOIN instructions i ON i.instruction_id = a.instruction_id JOIN sessions s ON s.session_id = i.target_session_id
LEFT JOIN memberships m ON m.session_id = i.target_session_id AND m.epoch = a.membership_epoch
WHERE a.state = 'dispatching' ORDER BY a.started_at`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var o open
			if err := rows.Scan(&o.request.AttemptID, &o.request.InstructionID, &o.request.Revision, &o.request.Target.Epoch,
				&o.request.PayloadSHA256, &o.request.Target.SessionID, &o.controllerID, &o.provider, &o.request.Target.NativeID); err != nil {
				return err
			}
			pending = append(pending, o)
		}
		return rows.Err()
	})
	if err != nil {
		return report, err
	}
	for _, o := range pending {
		attempt := Attempt{AttemptID: o.request.AttemptID, InstructionID: o.request.InstructionID, SessionID: o.request.Target.SessionID,
			State: "delivery_unknown", Reason: "interrupted before the outcome was recorded"}
		if lookup, ok := adapters[o.provider].(providers.ReceiptLookup); ok {
			receipt, found, err := lookup.LookupReceipt(ctx, o.request)
			switch {
			case err != nil:
				attempt.Reason += "; receipt lookup failed: " + err.Error()
			case found && receipt != "":
				attempt.State, attempt.ReceiptID, attempt.Reason = "accepted", receipt, "matched the provider record after restart"
			default:
				attempt.Reason += "; no matching provider record (not proof of non-delivery)"
			}
		}
		if err := s.tx(ctx, func(tx *sql.Tx) error { return s.settleAttempt(tx, o.controllerID, attempt, "dispatch.recovered") }); err != nil {
			return report, err
		}
		report.Attempts = append(report.Attempts, attempt)
	}
	return report, nil
}

// Resolution is the user's decision about a delivery whose outcome was unknown.
type Resolution string

const (
	// ResolvedReceived records that the user saw the input arrive; it is not sent again.
	ResolvedReceived Resolution = "received"
	// ResolvedNotReceived records that the user confirmed it did not arrive; the instruction can then be retried.
	ResolvedNotReceived Resolution = "not_received"
)

// ResolveUnknown applies the user's decision to an instruction in delivery_unknown.
func (s *Service) ResolveUnknown(ctx context.Context, controllerID, instructionID string, r Resolution) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		in, err := loadInstruction(tx, controllerID, instructionID)
		if err != nil {
			return err
		}
		if in.State != "delivery_unknown" {
			return fmt.Errorf("%w: instruction is %s", ErrInvalid, in.State)
		}
		state, receipt := "", any(nil)
		switch r {
		case ResolvedReceived:
			state, receipt = "accepted", "user-confirmed:"+instructionID
		case ResolvedNotReceived:
			state = "not_sent"
		default:
			return fmt.Errorf("%w: resolution %q", ErrInvalid, r)
		}
		now := s.stamp()
		if _, err := tx.Exec(`UPDATE dispatch_attempts SET state = ?, receipt_id = coalesce(receipt_id, ?), reason = 'resolved by user: ' || ?
WHERE instruction_id = ? AND state = 'delivery_unknown'`, state, receipt, string(r), instructionID); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE instructions SET state = ?, updated_at = ? WHERE instruction_id = ?", state, now, instructionID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "dispatch.resolved", instructionID, map[string]any{"instruction_id": instructionID, "resolution": r})
	})
}

// Retry makes a not_sent instruction ready again. It is always an explicit request; not_sent is never retried
// automatically.
func (s *Service) Retry(ctx context.Context, controllerID, instructionID string, revision int) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		in, err := loadInstruction(tx, controllerID, instructionID)
		if err != nil {
			return err
		}
		if in.State != "not_sent" {
			return fmt.Errorf("%w: instruction is %s", ErrInvalid, in.State)
		}
		if in.Revision != revision {
			return ErrRevisionConflict
		}
		if _, err := tx.Exec("UPDATE instructions SET state = 'registered', updated_at = ? WHERE instruction_id = ?", s.stamp(), instructionID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "instruction.retry", instructionID, map[string]any{"instruction_id": instructionID})
	})
}
