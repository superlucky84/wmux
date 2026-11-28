package claude

import "testing"

// FuzzParseRecord: only user and assistant records with a message are kept, at their offset, and nothing panics.
func FuzzParseRecord(f *testing.F) {
	for _, seed := range []string{`{"type":"user","uuid":"u","message":{"role":"user","content":"a"}}`,
		`{"type":"assistant","uuid":"a","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"답"}]}}`,
		`{"type":"user","origin":{"msg_id":"m"},"message":{"content":[{"type":"tool_result"}]}}`, `{"type":"user"}`, "null", "{}",
		`{"type":"assistant","message":{"content":7}}`, "\xff"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		rec, ok := parseRecord(7, line)
		if !ok {
			return
		}
		if rec.Offset != 7 || (rec.Type != "user" && rec.Type != "assistant") {
			t.Fatalf("record %+v", rec)
		}
		if rec.Prompt && rec.Type != "user" {
			t.Fatalf("assistant record taken as a prompt: %+v", rec)
		}
	})
}
