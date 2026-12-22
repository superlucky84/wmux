package controller

import (
	"database/sql"
	"errors"
	"strings"
)

// askPhrases are endings that hand the next move back to the user: a confirmation question or a request to choose.
// They are checked only in the reply's last two lines, so a question quoted earlier in a report does not count.
// Polite closings such as "let me know if…" or "필요하면 알려 주세요" are left out: a finished report often ends so.
var askPhrases = []string{
	"할까요", "될까요", "드릴까요", "볼까요", "갈까요", "올까요", "줄까요", "괜찮을까요", "좋을까요",
	"하시겠어요", "하시겠습니까", "원하시나요", "골라 주세요", "골라주세요", "선택해 주세요", "선택해주세요",
	"확인 후 진행", "확인을 받고", "확인받고", "승인해 주시면", "승인해주시면",
	"should i ", "shall i ", "would you like", "do you want", "please confirm", "confirm whether",
}

// ReplyAsksUser reports whether a reply ends by asking the user something: its last line ends with a question mark,
// or one of its last two lines asks for a confirmation or a choice. It reads only the reply's ending (DC-61).
func ReplyAsksUser(content string) bool {
	var tail []string
	lines := strings.Split(strings.TrimSpace(content), "\n")
	for i := len(lines) - 1; i >= 0 && len(tail) < 2; i-- {
		line := strings.Trim(strings.TrimSpace(lines[i]), "*_`>~ )]」』\"'")
		if line == "" || strings.HasPrefix(line, "```") {
			continue
		}
		tail = append(tail, line)
	}
	if len(tail) == 0 {
		return false
	}
	if strings.HasSuffix(tail[0], "?") || strings.HasSuffix(tail[0], "？") {
		return true
	}
	for _, line := range tail {
		lower := strings.ToLower(line) + " "
		for _, p := range askPhrases {
			if strings.Contains(lower, p) {
				return true
			}
		}
	}
	return false
}

// handoffWait says why an awaiting handoff or report is not moving: the agent seems to have missed it, or it ended
// its turn asking the user, so the user's answer comes first.
type handoffWait int

const (
	handoffWaitNone handoffWait = iota
	handoffWaitMissed
	handoffWaitAsking
)

// classifyHandoff reads the latest reply of an idle target only when the instruction counts as missed and that
// reply came after the instruction last changed. Only the yes/no result leaves this function.
func classifyHandoff(tx *sql.Tx, in Instruction, s SessionSummary) (handoffWait, error) {
	if !isMissedHandoff(in, s) {
		return handoffWaitNone, nil
	}
	if s.LastReplyID == "" || s.LastReplyAt <= in.UpdatedAt {
		return handoffWaitMissed, nil
	}
	var content string
	err := tx.QueryRow(`SELECT content FROM reply_snapshots WHERE reply_id = ?`, s.LastReplyID).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return handoffWaitMissed, nil
	}
	if err != nil {
		return handoffWaitNone, err
	}
	if ReplyAsksUser(content) {
		return handoffWaitAsking, nil
	}
	return handoffWaitMissed, nil
}

// markHandoffWait sets the instruction's flags from classifyHandoff.
func markHandoffWait(tx *sql.Tx, in *Instruction, s SessionSummary) error {
	w, err := classifyHandoff(tx, *in, s)
	if err != nil {
		return err
	}
	in.MissedHandoff = w == handoffWaitMissed
	in.HandoffAsking = w == handoffWaitAsking
	return nil
}
