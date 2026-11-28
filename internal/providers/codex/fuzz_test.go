package codex

import (
	"testing"
	"unicode/utf8"
)

// FuzzParseLine: any line, however strange, is one event at its offset and never a panic. Only event_msg lines with a
// known payload type change the session state.
func FuzzParseLine(f *testing.F) {
	for _, seed := range []string{started("t", "user"), completed("t", "답"), userMessage("t", "c"), "", "{}", "null", "[]",
		`{"type":"event_msg","payload":null}`, `{"type":"event_msg","payload":{"type":"task_complete","error":{}}}`,
		`{"type":"event_msg","payload":{"type":"exec_approval_request"}}`, "\xff\xfe{", `{"type":"event_msg","payload":"x"}`} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		e := ParseLine(42, line)
		if e.Offset != 42 {
			t.Fatalf("offset %d", e.Offset)
		}
		switch e.Kind {
		case TurnStarted, TurnCompleted, UserInput, Waiting, Other:
		default:
			t.Fatalf("kind %q", e.Kind)
		}
		if e.Kind != Other && e.Native == "" && e.Kind != TurnCompleted {
			t.Fatalf("state change without a payload type: %+v", e)
		}
		if e.HasReply && e.Failed != "" {
			t.Fatalf("a failed turn with a reply: %+v", e)
		}
		if !utf8.ValidString(e.Reply) && utf8.Valid(line) {
			t.Fatalf("reply not valid UTF-8 from a valid line")
		}
		var s State
		s.Apply(e) // never panics
	})
}
