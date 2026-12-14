package planner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
)

const plan = `{"reply":"B에게 보낼게요","actions":[{"type":"send","target":"B","body":"테스트 작성","when":"after_completion","source":"A","instruction_id":"","question":""}]}`

func lines(v ...any) []byte {
	var b strings.Builder
	for _, x := range v {
		data, _ := json.Marshal(x)
		b.Write(data)
		b.WriteString("\n")
	}
	return []byte(b.String())
}

func TestSchemaAndPromptCarryOnlyTheStateWeChose(t *testing.T) {
	if !json.Valid([]byte(Schema)) {
		t.Fatal("schema is not JSON")
	}
	p := Prompt(Request{Tower: "로그인", Sessions: []SessionView{{Number: 1, Alias: "A", Provider: "claude", Member: true, Activity: "idle"}},
		Text: "A가 끝나면 B에게 테스트를 써 달라고 해", History: []controller.MainMessage{{Role: "user", Text: "안녕"}}})
	for _, want := range []string{`"attach":["A","B","C"]`, `"handoffs_enabled": false`, `"handoffs":[`, `"number": 1`, `"alias": "A"`, "1-based \"number\"", "A가 끝나면", "user: 안녕", "Never claim that something was sent"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	for _, provider := range []string{"claude", "codex", "antigravity"} {
		argv, err := Argv(Request{Provider: provider, Model: "m1"}, "/tmp/schema.json")
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(argv, " ")
		for _, want := range map[string][]string{"claude": {"--tools  ", "--restricted", "--strict-mcp-config", "--json-schema", "--no-session-persistence", "--model m1"},
			"codex":       {"--sandbox read-only", "--disable shell_tool", "--output-schema /tmp/schema.json", "--ignore-user-config", "--model m1"},
			"antigravity": {`"toolPermission":"strict"`, "--json-schema", "--model m1"}}[provider] {
			if !strings.Contains(joined, want) {
				t.Errorf("%s argv lacks %q", provider, want)
			}
		}
	}
}

func TestEachProvidersAnswerIsRead(t *testing.T) {
	claude := lines(map[string]any{"type": "system"}, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "name": "StructuredOutput"}}}},
		map[string]any{"type": "result", "subtype": "success", "is_error": false, "structured_output": json.RawMessage(plan),
			"modelUsage": map[string]any{"claude-sonnet-5-5": map[string]any{}}})
	codex := lines(map[string]any{"type": "thread.started"}, map[string]any{"type": "item.completed", "item": map[string]any{"type": "agent_message", "text": plan}},
		map[string]any{"type": "turn.completed"})
	agy := lines(map[string]any{"event": "step_update", "step_update": map[string]any{"step_type": "planner", "step_index": 1}},
		map[string]any{"event": "result", "result": map[string]any{"status": "SUCCESS", "response": plan}})
	for provider, out := range map[string][]byte{"claude": claude, "codex": codex, "antigravity": agy} {
		r := Parse(provider, out)
		if r.Plan == nil || len(r.Plan.Actions) != 1 || r.Plan.Actions[0].Target != "B" || r.ToolUses != 0 {
			t.Errorf("%s: %+v", provider, r)
		}
	}
	if r := Parse("claude", claude); r.Model != "claude-sonnet-5-5" {
		t.Errorf("model %q", r.Model)
	}
}

func fakeRun(out string, exit int, delay time.Duration) Runner {
	return func(ctx context.Context, dir string, argv []string) ([]byte, []byte, int, error) {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, nil, -1, nil
		}
		return []byte(out), nil, exit, nil
	}
}

func TestToolUseFailureAndLoginAreNotPlans(t *testing.T) {
	dir := t.TempDir()
	withTool := string(lines(map[string]any{"type": "item.completed", "item": map[string]any{"type": "command_execution"}},
		map[string]any{"type": "item.completed", "item": map[string]any{"type": "agent_message", "text": plan}}, map[string]any{"type": "turn.completed"}))
	if r := Ask(context.Background(), fakeRun(withTool, 0, 0), Request{Provider: "codex", Dir: dir}); r.Plan != nil || r.Error != "tools_used" {
		t.Fatalf("tool use: %+v", r)
	}
	if r := Ask(context.Background(), fakeRun("Error: Not logged in. Run codex login", 1, 0), Request{Provider: "codex", Dir: dir}); r.Error != "login" {
		t.Fatalf("login: %+v", r)
	}
	if r := Ask(context.Background(), fakeRun(`{"type":"result","subtype":"error","is_error":true}`, 1, 0), Request{Provider: "claude", Dir: dir}); r.Plan != nil || r.Error != "no_plan" {
		t.Fatalf("failed result: %+v", r)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if r := Ask(ctx, fakeRun(plan, 0, time.Second), Request{Provider: "claude", Dir: dir}); r.Error != "timeout" {
		t.Fatalf("timeout: %+v", r)
	}
}
