package probe

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

const maxFrameBytes = 1 << 20

type frame struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code int `json:"code"`
	} `json:"error"`
}

type incoming struct {
	frame frame
	err   error
}

// RPC is intentionally restricted to metadata methods for the Phase 0 probe.
// It does not expose thread, turn, process, shell, queue, or authentication writes.
type RPC struct {
	ctx      context.Context
	writer   *json.Encoder
	messages <-chan incoming
	nextID   int
}

func NewRPC(ctx context.Context, input io.Writer, output io.Reader) *RPC {
	messages := make(chan incoming)
	go func() {
		defer close(messages)
		emit := func(value incoming) bool {
			select {
			case messages <- value:
				return true
			case <-ctx.Done():
				return false
			}
		}
		scanner := bufio.NewScanner(output)
		scanner.Buffer(make([]byte, 4096), maxFrameBytes)
		for scanner.Scan() {
			var value frame
			if err := json.Unmarshal(scanner.Bytes(), &value); err != nil {
				emit(incoming{err: errors.New("invalid_json_frame")})
				return
			}
			if !emit(incoming{frame: value}) {
				return
			}
		}
		if err := scanner.Err(); err != nil {
			emit(incoming{err: errors.New("frame_read_failed_or_oversized")})
		}
	}()
	return &RPC{ctx: ctx, writer: json.NewEncoder(input), messages: messages}
}

// Call is serial: the caller waits for each response before issuing another call.
func (c *RPC) Call(method string, params any) (json.RawMessage, error) {
	if method != "initialize" && method != "model/list" {
		return nil, errors.New("method_not_allowed")
	}
	c.nextID++
	id := c.nextID
	if err := c.writer.Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, errors.New("request_write_failed")
	}
	for {
		select {
		case <-c.ctx.Done():
			return nil, c.ctx.Err()
		case message, ok := <-c.messages:
			if !ok {
				return nil, errors.New("stream_ended_before_response")
			}
			if message.err != nil {
				return nil, message.err
			}
			value := message.frame
			if value.Method != "" {
				if len(value.ID) > 0 && string(value.ID) != "null" {
					if err := c.writer.Encode(map[string]any{"id": value.ID, "error": map[string]any{"code": -32601, "message": "metadata-only client"}}); err != nil {
						return nil, errors.New("server_request_reply_failed")
					}
				}
				continue // Never retain or print unsolicited notification contents.
			}
			var responseID int
			if err := json.Unmarshal(value.ID, &responseID); err != nil || responseID != id {
				return nil, errors.New("unexpected_response_id")
			}
			if value.Error != nil {
				return nil, fmt.Errorf("rpc_error_%d", value.Error.Code)
			}
			if len(value.Result) == 0 {
				return nil, errors.New("response_missing_result")
			}
			return value.Result, nil
		}
	}
}

func (c *RPC) Initialized() error {
	return c.writer.Encode(map[string]any{"method": "initialized"})
}

type ProtocolReport struct {
	SchemaVersion     int      `json:"schema_version"`
	Provider          string   `json:"provider"`
	Transport         string   `json:"transport"`
	Status            string   `json:"status"`
	Initialized       bool     `json:"initialized"`
	ModelsListed      bool     `json:"models_listed"`
	ModelIDs          []string `json:"model_ids,omitempty"`
	ErrorClass        string   `json:"error_class,omitempty"`
	EnvironmentIssue  string   `json:"environment_issue,omitempty"`
	AutomaticDelivery string   `json:"automatic_delivery"`
	ModelCalls        int      `json:"model_calls"`
}

func CodexMetadata(ctx context.Context, transport string) (report ProtocolReport) {
	report = ProtocolReport{SchemaVersion: 1, Provider: "codex", Transport: transport, Status: "blocked", AutomaticDelivery: "unverified"}
	if transport != "stdio" {
		report.ErrorClass = "unsupported_transport"
		return report
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "codex", "app-server", "--stdio")
	stderr := &limitedBuffer{limit: 16 << 10}
	cmd.Stderr = stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		report.ErrorClass = "stdin_unavailable"
		return report
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		report.ErrorClass = "stdout_unavailable"
		return report
	}
	if err = cmd.Start(); err != nil {
		report.ErrorClass = "process_start_failed"
		return report
	}
	defer func() {
		input.Close()
		cancel()
		_ = cmd.Wait()
		if report.Status == "blocked" {
			report.EnvironmentIssue = environmentIssue(stderr.String())
		}
	}()
	client := NewRPC(ctx, input, output)
	_, err = client.Call("initialize", map[string]any{
		"clientInfo":   map[string]string{"name": "wmux_phase0", "version": "0.0.0"},
		"capabilities": map[string]any{"experimentalApi": false, "explicitGatewayOauth": true},
	})
	if err != nil {
		report.ErrorClass = protocolError(err)
		return report
	}
	report.Initialized = true
	if err = client.Initialized(); err != nil {
		report.ErrorClass = "initialized_write_failed"
		return report
	}
	result, err := client.Call("model/list", map[string]any{"limit": 50, "includeHidden": false})
	if err != nil {
		report.ErrorClass = protocolError(err)
		return report
	}
	var models struct {
		Data *[]struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(result, &models); err != nil || models.Data == nil {
		report.ErrorClass = "invalid_model_list"
		return report
	}
	for _, model := range *models.Data {
		if model.ID != "" && !strings.ContainsAny(model.ID, "\r\n\t") && len(model.ID) <= 200 {
			report.ModelIDs = append(report.ModelIDs, model.ID)
		}
	}
	report.ModelsListed, report.Status = true, "metadata_verified"
	return report
}

func environmentIssue(stderr string) string {
	message := strings.ToLower(stderr)
	switch {
	case strings.Contains(message, "operation not permitted"), strings.Contains(message, "permission denied"):
		return "permission_denied"
	case strings.Contains(message, "no such host"), strings.Contains(message, "could not resolve"):
		return "network_resolution_failed"
	case strings.Contains(message, "no such file or directory"):
		return "required_path_unavailable"
	default:
		return ""
	}
}

func protocolError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return err.Error() // Only fixed protocol errors, never raw provider messages.
}
