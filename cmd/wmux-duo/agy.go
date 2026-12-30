//go:build duo

package main

import (
	"encoding/json"
	"errors"
	"strings"
)

func agyInput(prompt string) string {
	data, _ := json.Marshal(map[string]any{"event": "user", "message": map[string]string{"content": prompt}})
	return string(data) + "\n"
}

// Only a single, completed, tool-free turn can reach the role-specific JSON decoder.
func agyResult(stream string) (string, error) {
	var response, conversation string
	invalid := errors.New("Antigravity 단일 성공 응답을 확인하지 못했습니다")
	for line := range strings.SplitSeq(stream, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var event struct {
			Event        string
			Conversation string `json:"conversation_id"`
			Init         struct {
				Permission string `json:"permission_mode"`
			}
			Step struct {
				Type         string          `json:"step_type"`
				Tool         string          `json:"tool_name"`
				ToolInfo     json.RawMessage `json:"tool_info"`
				Conversation string          `json:"conversation_id"`
			} `json:"step_update"`
			Result struct {
				Status, Response string
				Conversation     string `json:"conversation_id"`
			}
		}
		if response != "" || json.Unmarshal([]byte(line), &event) != nil {
			return "", invalid
		}
		switch event.Event {
		case "init":
			if event.Init.Permission != "strict" {
				return "", errors.New("Antigravity 엄격한 도구 권한을 확인하지 못했습니다")
			}
			if conversation != "" || event.Conversation == "" {
				return "", invalid
			}
			conversation = event.Conversation
		case "step_update":
			if conversation == "" || event.Step.Conversation != conversation {
				return "", invalid
			}
			if len(event.Step.ToolInfo) > 0 || event.Step.Tool != "" || event.Step.Type == "tool" {
				return "", errors.New("Antigravity 도구 사용 감지 · 결과 거부")
			}
			switch event.Step.Type {
			case "user_input", "agent_response", "checkpoint":
			default:
				return "", invalid
			}
		case "result":
			if conversation == "" || event.Result.Conversation != conversation || event.Result.Status != "SUCCESS" {
				return "", invalid
			}
			response = event.Result.Response
			if strings.TrimSpace(response) == "" {
				return "", invalid
			}
		default:
			return "", invalid
		}
	}
	if response == "" {
		return "", invalid
	}
	return response, nil
}
