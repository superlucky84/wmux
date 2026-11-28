package planner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// FuzzAsk: whatever a main CLI prints, Ask returns either a plan with no tool use or an error class with a short
// detail, never both, and never the raw output (Parse alone may see both; Ask decides).
func FuzzAsk(f *testing.F) {
	for _, seed := range []string{"", "\n\n", `{"type":"result","subtype":"success","is_error":false,"structured_output":{"reply":"r","actions":[]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash"}]}}` + "\n" +
			`{"type":"result","subtype":"success","is_error":false,"structured_output":{"reply":"r","actions":[]}}`,
		`{"type":"item.completed","item":{"type":"agent_message","text":"{\"reply\":\"x\",\"actions\":[]}"}}` + "\n" + `{"type":"turn.completed"}`,
		`{"event":"result","result":{"status":"SUCCESS","response":"{\"reply\":\"x\",\"actions\":[]}"}}`, "null\n[]\n7", "\xff\xfe",
		"Error: not logged in", "usage limit reached"} {
		for _, provider := range []string{"claude", "codex", "antigravity"} {
			f.Add(provider, seed, 0)
			f.Add(provider, seed, 1)
		}
	}
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, provider, stdout string, exit int) {
		if provider != "claude" && provider != "codex" && provider != "antigravity" {
			return
		}
		run := func(context.Context, string, []string) ([]byte, []byte, int, error) {
			return []byte(stdout), nil, exit, nil
		}
		r := Ask(context.Background(), run, Request{Provider: provider, Dir: dir, Text: "x"})
		switch {
		case r.Plan != nil && (r.ToolUses > 0 || r.Error != ""):
			t.Fatalf("a plan with tool use or an error: %+v", r)
		case r.Plan == nil && r.Error == "":
			t.Fatalf("neither a plan nor an error class: %+v", r)
		case len(stdout) > 40 && strings.Contains(r.Detail, stdout):
			t.Fatal("raw output in the detail")
		}
	})
}

// Phase 4 regression: Gemini (Antigravity) rejects a schema whose enum holds an empty string, and every provider gets
// the same schema, so no enum may contain one.
func TestTheSchemaHasNoEmptyEnumValue(t *testing.T) {
	var schema any
	if err := json.Unmarshal([]byte(Schema), &schema); err != nil {
		t.Fatal(err)
	}
	enums := 0
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if values, ok := x["enum"].([]any); ok {
				enums++
				for _, value := range values {
					if value == "" {
						t.Fatalf("empty enum value in %v", x)
					}
				}
			}
			for _, y := range x {
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		}
	}
	walk(schema)
	if enums == 0 {
		t.Fatal("no enum found: the check would pass vacuously")
	}
}
