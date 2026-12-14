// Package fake is a scriptable provider for control-plane tests. It never talks to a real agent CLI.
package fake

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/superlucky84/wmux/internal/providers"
)

// Step is the scripted behaviour of one Submit call.
type Step string

const (
	// Accept takes the input and returns a receipt.
	Accept Step = "accept"
	// Refuse rejects the input explicitly; it is known not to have arrived.
	Refuse Step = "refuse"
	// Unknown answers that the outcome is unknown.
	Unknown Step = "unknown"
	// Fail returns an error before the input reached the provider's records.
	Fail Step = "fail"
	// TakeThenFail records the input as received, then loses the answer (the dangerous case for retries).
	TakeThenFail Step = "take_then_fail"
	// Hang blocks until the context ends, then reports the context error.
	Hang Step = "hang"
	// AcceptWithoutReceipt claims acceptance but gives no receipt.
	AcceptWithoutReceipt Step = "accept_without_receipt"
	// Held takes the input mid-turn and reports it held for the next turn (providers.HeldReason).
	Held Step = "held"
)

// ScriptHeld queues one Held step.
func (p *Provider) ScriptHeld() { p.Script(Held) }

// Provider records every Submit and follows a script; with Lookup enabled it can confirm what it received.
type Provider struct {
	mu       sync.Mutex
	script   []Step
	received map[string]providers.SubmitRequest // attempt ID -> request, only for inputs that reached the provider
	calls    []providers.SubmitRequest
	notReady map[string]string
	prompt   map[string]string
	// HoldMidTurn makes the provider hold a message that arrives mid-turn (providers.BusyReadyChecker).
	HoldMidTurn bool
	// Lookup enables the receiptLookup capability.
	Lookup bool
	// SubmitLevel overrides the reported submit capability (default verified).
	SubmitLevel providers.Level
}

// New returns a provider that accepts every submission unless scripted otherwise.
func New() *Provider {
	return &Provider{received: map[string]providers.SubmitRequest{}, notReady: map[string]string{}, prompt: map[string]string{}}
}

// Script queues behaviours for the next Submit calls; after the script runs out every call is accepted.
func (p *Provider) Script(steps ...Step) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.script = append(p.script, steps...)
}

// SetReady marks a session ready or busy (for example a draft in the original CLI input box).
func (p *Provider) SetReady(sessionID string, ready bool, reason string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ready {
		delete(p.notReady, sessionID)
	} else {
		p.notReady[sessionID] = reason
	}
}

// SetPrompt marks a session waiting for a question or permission answer ("" clears it); nothing goes then.
func (p *Provider) SetPrompt(sessionID, reason string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if reason == "" {
		delete(p.prompt, sessionID)
	} else {
		p.prompt[sessionID] = reason
	}
}

// ReadyWhileBusy implements providers.BusyReadyChecker.
func (p *Provider) ReadyWhileBusy(ctx context.Context, t providers.Target) (bool, string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case !p.HoldMidTurn:
		return false, "cannot hold a message mid-turn", nil
	case p.prompt[t.SessionID] != "":
		return false, p.prompt[t.SessionID], nil
	}
	return true, "", nil
}

// Calls is every Submit request in order, including ones that did not reach the provider.
func (p *Provider) Calls() []providers.SubmitRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]providers.SubmitRequest(nil), p.calls...)
}

// Received is how many inputs reached the provider.
func (p *Provider) Received() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.received)
}

// Capabilities implements providers.Described.
func (p *Provider) Capabilities() map[providers.Capability]providers.Support {
	caps := map[providers.Capability]providers.Support{
		providers.CapSubmit: {Level: providers.Verified, Version: "fake", Reason: "scripted test double"},
	}
	if p.SubmitLevel != "" {
		caps[providers.CapSubmit] = providers.Support{Level: p.SubmitLevel, Version: "fake"}
	}
	if p.Lookup {
		caps[providers.CapReceiptLookup] = providers.Support{Level: providers.Verified, Version: "fake"}
	} else {
		caps[providers.CapReceiptLookup] = providers.Support{Level: providers.Unsupported, Version: "fake"}
	}
	return caps
}

func receipt(r providers.SubmitRequest) string { return "fake-receipt-" + r.AttemptID }

// Submit implements providers.Submitter.
func (p *Provider) Submit(ctx context.Context, r providers.SubmitRequest) (providers.SubmitResult, error) {
	p.mu.Lock()
	p.calls = append(p.calls, r)
	step := Accept
	if len(p.script) > 0 {
		step, p.script = p.script[0], p.script[1:]
	}
	take := func() { p.received[r.AttemptID] = r }
	switch step {
	case Accept:
		take()
		p.mu.Unlock()
		return providers.SubmitResult{Outcome: providers.Accepted, ReceiptID: receipt(r)}, nil
	case AcceptWithoutReceipt:
		take()
		p.mu.Unlock()
		return providers.SubmitResult{Outcome: providers.Accepted}, nil
	case Refuse:
		p.mu.Unlock()
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: "refused by fake provider"}, nil
	case Unknown:
		take()
		p.mu.Unlock()
		return providers.SubmitResult{Outcome: providers.OutcomeUnknown, Reason: "fake provider lost track"}, nil
	case Held:
		take()
		p.mu.Unlock()
		return providers.SubmitResult{Outcome: providers.OutcomeUnknown, Reason: providers.HeldReason}, nil
	case Fail:
		p.mu.Unlock()
		return providers.SubmitResult{}, errors.New("fake transport failure")
	case TakeThenFail:
		take()
		p.mu.Unlock()
		return providers.SubmitResult{}, errors.New("fake connection lost after write")
	case Hang:
		p.mu.Unlock()
		<-ctx.Done()
		return providers.SubmitResult{}, ctx.Err()
	}
	p.mu.Unlock()
	return providers.SubmitResult{}, fmt.Errorf("unknown fake step %q", step)
}

// Ready implements providers.ReadyChecker.
func (p *Provider) Ready(ctx context.Context, t providers.Target) (bool, string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if reason, busy := p.notReady[t.SessionID]; busy {
		return false, reason, nil
	}
	if reason := p.prompt[t.SessionID]; reason != "" {
		return false, reason, nil
	}
	return true, "", nil
}

// LookupReceipt implements providers.ReceiptLookup. It matches the attempt, target membership and payload exactly.
func (p *Provider) LookupReceipt(ctx context.Context, r providers.SubmitRequest) (string, bool, error) {
	if !p.Lookup {
		return "", false, errors.New("receipt lookup not supported")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	got, ok := p.received[r.AttemptID]
	if !ok || got.Target != r.Target || got.PayloadSHA256 != r.PayloadSHA256 || got.InstructionID != r.InstructionID {
		return "", false, nil
	}
	return receipt(got), true, nil
}
