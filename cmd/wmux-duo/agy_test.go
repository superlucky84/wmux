//go:build duo

package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/store"
)

func TestAgyProtocol(t *testing.T) {
	prompt := "one\n{\"event\":\"user\"}\n두 번째 줄"
	input := agyInput(prompt)
	var req struct {
		Event   string
		Message struct{ Content string }
	}
	if strings.Count(input, "\n") != 1 || json.Unmarshal([]byte(input), &req) != nil || req.Event != "user" || req.Message.Content != prompt {
		t.Fatal(input)
	}
	init := `{"event":"init","conversation_id":"test","init":{"permission_mode":"strict"}}` + "\n"
	step := `{"event":"step_update","step_update":{"conversation_id":"test","step_type":"agent_response"}}` + "\n"
	result := `{"event":"result","result":{"conversation_id":"test","status":"SUCCESS","response":"{\"body\":\"test\"}"}}` + "\n"
	if got, e := agyResult(init + step + result); e != nil || got != `{"body":"test"}` {
		t.Fatal(got, e)
	}
	for _, bad := range []string{
		init, result, init + result + result, init + "invalid\n" + result,
		strings.Replace(init, "strict", "auto", 1) + result,
		init + strings.Replace(step, "agent_response", "tool", 1) + result,
		init + strings.Replace(result, "SUCCESS", "FAILED", 1),
		init + strings.Replace(result, "test", "other", 1),
	} {
		if _, e := agyResult(bad); e == nil {
			t.Fatal(bad)
		}
	}
}

func TestInstalledAgyFlags(t *testing.T) {
	if os.Getenv("WMUX_DUO_CHECK_TOOLS") != "1" {
		t.Skip("local CLI check")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	m := store.EventModel{Provider: "antigravity", Model: "selected"}
	if err := checkTeam(ctx, store.EventTeam{Designer: m, Reviewer: m}); err != nil {
		t.Fatal(err)
	}
}
