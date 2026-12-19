package controller

import "testing"

func TestPickAttentionSessionPriorityOrder(t *testing.T) {
	mk := func(id, alias string, mut func(*SessionSummary)) SessionSummary {
		s := SessionSummary{SessionID: id, Alias: alias, Epoch: 1, Activity: ActivityIdle}
		mut(&s)
		return s
	}
	towers := []TowerSummary{{
		Controller: Controller{ID: "c1", Name: "main"},
		Sessions: []SessionSummary{
			mk("s-excluded", "EX", func(s *SessionSummary) {
				s.Epoch = 0
				s.Activity = ActivityWaitingPermission
				s.Attention = 3
			}),
			mk("s-pairing", "PR", func(s *SessionSummary) {
				s.PairingPending = true
				s.UnreadReply = true
			}),
			mk("s-unread", "UN", func(s *SessionSummary) { s.UnreadReply = true }),
			mk("s-att", "AT", func(s *SessionSummary) { s.Attention = 1 }),
			mk("s-miss", "MH", func(s *SessionSummary) { s.MissedHandoff = true }),
			mk("s-err", "ER", func(s *SessionSummary) { s.Activity = ActivityError }),
			mk("s-inp", "IN", func(s *SessionSummary) { s.Activity = ActivityWaitingInput }),
			mk("s-perm", "PM", func(s *SessionSummary) { s.Activity = ActivityWaitingPermission }),
		},
	}}

	wantOrder := []struct {
		id   string
		kind string
	}{
		{"s-perm", "waiting_permission"},
		{"s-inp", "waiting_input"},
		{"s-err", "error"},
		{"s-miss", "missed_handoff"},
		{"s-att", "attention"},
		{"s-unread", "unread"},
	}
	for _, want := range wantOrder {
		got, ok := PickAttentionSession(towers, "")
		if !ok {
			t.Fatalf("expected match %s, got none", want.id)
		}
		if got.Session.SessionID != want.id || got.Kind != want.kind {
			t.Fatalf("got (%s, %s), want (%s, %s)", got.Session.SessionID, got.Kind, want.id, want.kind)
		}
		// Remove matched session to verify the next priority tier.
		next := make([]SessionSummary, 0, len(towers[0].Sessions)-1)
		for _, s := range towers[0].Sessions {
			if s.SessionID != want.id {
				next = append(next, s)
			}
		}
		towers[0].Sessions = next
	}
	if got, ok := PickAttentionSession(towers, ""); ok {
		t.Fatalf("expected no match left, got %+v", got)
	}
}

func TestPickAttentionSessionTowerFilterAndTieBreak(t *testing.T) {
	towers := []TowerSummary{
		{
			Controller: Controller{ID: "c1", Name: "first"},
			Sessions: []SessionSummary{
				{SessionID: "s1", Alias: "A", Epoch: 1, Activity: ActivityWaitingInput},
				{SessionID: "s2", Alias: "B", Epoch: 1, Activity: ActivityWaitingInput},
			},
		},
		{
			Controller: Controller{ID: "c2", Name: "second"},
			Sessions: []SessionSummary{
				{SessionID: "s3", Alias: "C", Epoch: 1, Activity: ActivityWaitingPermission},
			},
		},
	}

	got, ok := PickAttentionSession(towers, "")
	if !ok || got.Session.SessionID != "s3" || got.Tower.ID != "c2" {
		t.Fatalf("global pick = (%+v, %v), want c2/s3", got, ok)
	}
	gotC1, ok := PickAttentionSession(towers, "c1")
	if !ok || gotC1.Session.SessionID != "s1" || gotC1.Tower.ID != "c1" {
		t.Fatalf("c1 pick = (%+v, %v), want c1/s1 (first in display order)", gotC1, ok)
	}
	if _, ok := PickAttentionSession(towers, "missing"); ok {
		t.Fatalf("expected false for unknown tower")
	}
}
