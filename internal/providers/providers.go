// Package providers defines the common adapter contract (DESIGN section 5.1). Each responsibility is its own small
// interface so an adapter declares only what it can actually do, and reports a capability level for each.
package providers

import "context"

// Level is how far a capability has been verified for an adapter version.
type Level string

const (
	Verified    Level = "verified"
	Limited     Level = "limited"
	Unsupported Level = "unsupported"
	Unknown     Level = "unknown"
)

// Capability names one responsibility of the contract.
type Capability string

const (
	CapProbe         Capability = "probe"
	CapBind          Capability = "bind"
	CapObserve       Capability = "observe"
	CapReadReplies   Capability = "readReplies"
	CapSubmit        Capability = "submit"
	CapInterrupt     Capability = "interrupt"
	CapResume        Capability = "resume"
	CapRestart       Capability = "restart"
	CapListModels    Capability = "listModels"
	CapReceiptLookup Capability = "receiptLookup"
	// CapMainPlan is running as a tower's main agent: one headless call, tools off, a structured plan back.
	CapMainPlan Capability = "mainPlan"
)

// Support is the evidence behind a capability level.
type Support struct {
	Level      Level  `json:"level"`
	Version    string `json:"version,omitempty"`
	VerifiedOn string `json:"verified_on,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// Described adapters report their capabilities. A capability that is absent is Unknown, never assumed.
type Described interface {
	Capabilities() map[Capability]Support
}

// LevelOf reads one capability, treating a missing entry as Unknown.
func LevelOf(d Described, c Capability) Level {
	if s, ok := d.Capabilities()[c]; ok {
		return s.Level
	}
	return Unknown
}

// Target is the membership a request is bound to, with the native conversation recorded for it (empty when the
// conversation is not known).
type Target struct {
	SessionID string `json:"session_id"`
	Epoch     int    `json:"epoch"`
	NativeID  string `json:"native_id,omitempty"`
}

// DeliveryMeta describes who sent a message and how the receiving session should reply (DESIGN 11.4).
// All fields are optional so legacy adapters and tests continue to work without them.
type DeliveryMeta struct {
	TowerName      string `json:"tower_name,omitempty"`
	Origin         string `json:"origin,omitempty"`
	Condition      string `json:"condition,omitempty"`
	TargetAlias    string `json:"target_alias,omitempty"`
	SourceAlias    string `json:"source_alias,omitempty"`
	SenderAlias    string `json:"sender_alias,omitempty"`
	SharingEnabled bool   `json:"sharing_enabled,omitempty"`
}

// SubmitRequest is one dispatch attempt. The attempt is committed before Submit is called.
type SubmitRequest struct {
	AttemptID     string       `json:"attempt_id"`
	InstructionID string       `json:"instruction_id"`
	Revision      int          `json:"revision"`
	Target        Target       `json:"target"`
	Payload       string       `json:"payload"`
	PayloadSHA256 string       `json:"payload_sha256"`
	Meta          DeliveryMeta `json:"meta,omitempty"`
	// WhileBusy marks a delivery made while the target is mid-turn (a user-approved handoff, see BusyReadyChecker).
	// Adapters that check for idle before writing accept a busy target only when it is set.
	WhileBusy bool `json:"while_busy,omitempty"`
}

// Outcome is what an adapter knows about a submission.
type Outcome string

const (
	// Accepted means the provider took the input and returned an observable receipt for it.
	Accepted Outcome = "accepted"
	// NotSent means the input was blocked before it could reach the provider, or the provider refused it explicitly.
	NotSent Outcome = "not_sent"
	// OutcomeUnknown means the input may or may not have reached the provider.
	OutcomeUnknown Outcome = "unknown"
)

// SubmitResult is the adapter's answer. A process exit code alone is never Accepted.
type SubmitResult struct {
	Outcome   Outcome `json:"outcome"`
	ReceiptID string  `json:"receipt_id,omitempty"`
	Reason    string  `json:"reason,omitempty"`
}

// Submitter hands one input to the target. Any error means the outcome is unknown.
type Submitter interface {
	Submit(ctx context.Context, r SubmitRequest) (SubmitResult, error)
}

// ReadyChecker reports whether the target can take input now without colliding with the user: for example no draft
// in the original CLI's input box and no prompt waiting for an answer.
type ReadyChecker interface {
	Ready(ctx context.Context, t Target) (ready bool, reason string, err error)
}

// HeldReason is the outcome reason of a mid-turn handoff the CLI holds without a receipt yet: its own record shows
// it only when its turn starts, and the daemon then settles it by its exact ID.
const HeldReason = "작업 중에 전달함 · 지금 작업이 끝나 다음 턴이 시작되면 접수를 확인합니다"

// HeldExpiredReason replaces HeldReason when the target stopped working and the held message never started: the
// outcome is then an ordinary unknown for the user to decide.
const HeldExpiredReason = "작업 중에 맡겼지만 다음 턴에서 시작되지 않았습니다 · 원래 CLI에서 확인한 뒤 받음/안 받음을 정해 주세요"

// BusyReadyChecker is implemented by adapters whose CLI holds a message that arrives during a turn and runs it as the
// next turn once the current one ends (verified live per provider). The dispatcher uses it only for user-approved
// handoffs, so an agent learns where its result goes while it is still working. It must still refuse while the CLI
// waits for a question or a permission answer, where a message would be folded into the current turn.
type BusyReadyChecker interface {
	ReadyWhileBusy(ctx context.Context, t Target) (ready bool, reason string, err error)
}

// ReceiptLookup finds the receipt of an earlier attempt in the provider's own records. found=false is not proof that
// the input never arrived.
type ReceiptLookup interface {
	LookupReceipt(ctx context.Context, r SubmitRequest) (receiptID string, found bool, err error)
}
