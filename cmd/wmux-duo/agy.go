//go:build duo

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"
)

func agyInput(prompt string) string {
	data, _ := json.Marshal(map[string]any{"event": "user", "message": map[string]string{"content": prompt}})
	return string(data) + "\n"
}

// Only a single, completed, tool-free turn can reach the role-specific JSON decoder.
func readAgy(stream io.Reader, send func() error) (string, error) {
	var response, conversation string
	invalid := errors.New("Antigravity 단일 성공 응답을 확인하지 못했습니다")
	limit := &io.LimitedReader{R: stream, N: maxText*4 + 1}
	scanner := bufio.NewScanner(limit)
	scanner.Buffer(nil, maxText*4+1)
	for scanner.Scan() {
		line := scanner.Text()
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
			if err := send(); err != nil {
				return "", err
			}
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
	if scanner.Err() != nil || limit.N == 0 || response == "" {
		return "", invalid
	}
	return response, nil
}

// Keep stdin open but empty until this process confirms its effective permissions.
// Read concurrently with the write so a tool event can stop even a blocked writer.
func runAgy(ctx context.Context, cmd *exec.Cmd, prompt string) (string, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return "", err
	}
	closeReader := func() { _ = out.Close() }
	stop := context.AfterFunc(ctx, closeReader)
	defer stop()
	timer := time.AfterFunc(20*time.Second, closeReader)
	sent := make(chan error, 1)
	started := false
	answer, readErr := readAgy(out, func() error {
		if !timer.Stop() {
			return errors.New("Antigravity 초기화 시간 초과")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		started = true
		go func() {
			_, err := io.WriteString(in, agyInput(prompt))
			if e := in.Close(); err == nil {
				err = e
			}
			if err != nil {
				closeReader()
			}
			sent <- err
		}()
		return nil
	})
	if !started && !timer.Stop() {
		readErr = errors.New("Antigravity 초기화 시간 초과")
	}
	if readErr != nil {
		_ = cmd.Cancel()
		_ = in.Close()
	}
	waitErr := cmd.Wait()
	if started {
		if err := <-sent; err != nil && readErr == nil {
			readErr = err
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if readErr != nil {
		return "", readErr
	}
	if waitErr != nil {
		return "", waitErr
	}
	return answer, nil
}
