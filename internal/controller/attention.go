package controller

// AttentionMatch identifies the highest-priority session needing operator attention or review.
type AttentionMatch struct {
	Tower   TowerSummary
	Session SessionSummary
	Reason  string
	Kind    string // waiting_permission, waiting_input, error, missed_handoff, handoff_asking, attention, unread
}

// attentionPriority returns a lower number for higher urgency (0 = not needing attention).
// Priority order (issue #7): waiting_permission -> waiting_input -> error -> missed_handoff/other attention -> unread reply.
func attentionPriority(s SessionSummary) (rank int, kind, reason string) {
	if s.Epoch == 0 {
		return 0, "", ""
	}
	switch {
	case s.Activity == ActivityWaitingPermission:
		return 1, "waiting_permission", "권한 대기"
	case s.Activity == ActivityWaitingInput:
		return 2, "waiting_input", "질문 대기"
	case s.Activity == ActivityError:
		return 3, "error", "세션 오류"
	case s.MissedHandoff && s.MissedHandoffTo != "":
		return 4, "missed_handoff", "인계 누락? → " + s.MissedHandoffTo
	case s.MissedHandoff:
		return 4, "missed_handoff", "보고 누락?"
	case s.HandoffAsking:
		return 4, "handoff_asking", "응답 대기?"
	case s.Attention > 0:
		return 5, "attention", "주의 필요"
	case s.UnreadReply && s.Activity == ActivityIdle && !s.PairingPending:
		return 6, "unread", "새 응답"
	}
	return 0, "", ""
}

// PickAttentionSession chooses the single highest-priority session needing operator attention across towers
// (or within towerID when non-empty). Ties follow tower order and each tower's SessionSort display order.
func PickAttentionSession(towers []TowerSummary, towerID string) (AttentionMatch, bool) {
	var best AttentionMatch
	bestRank := 0
	for _, tw := range towers {
		if towerID != "" && tw.ID != towerID {
			continue
		}
		for _, s := range tw.Sessions {
			rank, kind, reason := attentionPriority(s)
			if rank == 0 {
				continue
			}
			if bestRank == 0 || rank < bestRank {
				bestRank = rank
				best = AttentionMatch{
					Tower:   tw,
					Session: s,
					Kind:    kind,
					Reason:  reason,
				}
			}
		}
	}
	return best, bestRank > 0
}
