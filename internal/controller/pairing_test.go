package controller

import (
	"errors"
	"testing"
	"time"
)

func TestPairingCodeIsUsedOnceAndBindsOnlyWhenConfirmed(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref, err := f.svc.Invite(f.ctx, auth, "C", "codex", Binding{TmuxServer: "srv", PaneID: "%3", PanePID: 300, PaneStarted: "s3"})
	if err != nil {
		t.Fatal(err)
	}
	code, err := f.svc.IssuePairing(f.ctx, auth, ref)
	if err != nil || len(code) != 8 {
		t.Fatalf("issue %q %v", code, err)
	}
	if _, err := f.svc.ClaimPairing(f.ctx, "NOTACODE", "thread-1"); !errors.Is(err, ErrPairing) {
		t.Fatalf("unknown code: %v", err)
	}
	claim, err := f.svc.ClaimPairing(f.ctx, code, "thread-1")
	if err != nil || claim.Ref != ref {
		t.Fatalf("claim %+v %v", claim, err)
	}
	if _, err := f.svc.ClaimPairing(f.ctx, code, "thread-2"); !errors.Is(err, ErrPairing) {
		t.Fatalf("second claim: %v", err)
	}
	if b, _ := f.svc.RecordedBinding(f.ctx, ref); b.NativeConversationID != "" {
		t.Fatal("bound before confirmation")
	}
	pending, err := f.svc.PendingPairings(f.ctx)
	if err != nil || len(pending) != 1 || pending[0].Claim != "thread-1" {
		t.Fatalf("pending %+v %v", pending, err)
	}
	if err := f.svc.SettlePairing(f.ctx, pending[0], true, "test"); err != nil {
		t.Fatal(err)
	}
	if b, _ := f.svc.RecordedBinding(f.ctx, ref); b.NativeConversationID != "thread-1" {
		t.Fatalf("confirmed binding %+v", b)
	}
	if _, err := f.svc.ClaimPairing(f.ctx, code, "thread-1"); !errors.Is(err, ErrPairing) {
		t.Fatalf("code reused after confirmation: %v", err)
	}
	if _, err := f.svc.IssuePairing(f.ctx, auth, ref); err == nil {
		t.Fatal("code issued for a bound conversation")
	}

	// An expired code is refused; a rejected claim leaves the conversation unknown.
	late, _ := f.svc.Invite(f.ctx, auth, "D", "codex", Binding{TmuxServer: "srv", PaneID: "%4", PanePID: 400, PaneStarted: "s4"})
	old, _ := f.svc.IssuePairing(f.ctx, auth, late)
	now := f.svc.now
	f.svc.now = func() time.Time { return now().Add(PairingTTL + time.Minute) }
	if _, err := f.svc.ClaimPairing(f.ctx, old, "thread-3"); !errors.Is(err, ErrPairing) {
		t.Fatalf("expired code: %v", err)
	}
	f.svc.now = now
	fresh, _ := f.svc.IssuePairing(f.ctx, auth, late)
	claim, _ = f.svc.ClaimPairing(f.ctx, fresh, "thread-4")
	if err := f.svc.SettlePairing(f.ctx, claim, false, "record contradicts the claim"); err != nil {
		t.Fatal(err)
	}
	if b, _ := f.svc.RecordedBinding(f.ctx, late); b.NativeConversationID != "" {
		t.Fatalf("rejected claim bound %+v", b)
	}
}

func TestSnapshotExposesPairingCodeUntilSettled(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref, err := f.svc.Invite(f.ctx, auth, "C", "codex", Binding{TmuxServer: "srv", PaneID: "%3", PanePID: 300, PaneStarted: "s3"})
	if err != nil {
		t.Fatal(err)
	}
	code, err := f.svc.IssuePairing(f.ctx, auth, ref)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := f.svc.Snapshot(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := snap.Towers[0].Sessions[0]
	if !got.PairingPending || got.PairingCode != code {
		t.Fatalf("expected pending pairing code %q, got pending=%v code=%q", code, got.PairingPending, got.PairingCode)
	}
	claim, err := f.svc.ClaimPairing(f.ctx, code, "thread-snap")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SettlePairing(f.ctx, claim, true, "verified"); err != nil {
		t.Fatal(err)
	}
	snap, err = f.svc.Snapshot(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	got = snap.Towers[0].Sessions[0]
	if got.PairingPending || got.PairingCode != "" {
		t.Fatalf("expected pairing cleared after settle, got pending=%v code=%q", got.PairingPending, got.PairingCode)
	}
}
