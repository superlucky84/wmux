package probe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestMetadataHandshakeIgnoresNotificationsAndRejectsServerActions(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	frames := strings.Join([]string{
		`{"method":"thread/started","params":{"private":"must-not-be-retained"}}`,
		`{"id":"server-request","method":"item/commandExecution/requestApproval","params":{}}`,
		`{"id":1,"result":{"userAgent":"test"}}`,
		`{"id":2,"result":{"data":[{"id":"fixture-model"}]}}`,
	}, "\n")
	var writes bytes.Buffer
	client := NewRPC(ctx, &writes, strings.NewReader(frames))
	if _, err := client.Call("initialize", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if err := client.Initialized(); err != nil {
		t.Fatal(err)
	}
	result, err := client.Call("model/list", map[string]any{})
	if err != nil || !strings.Contains(string(result), "fixture-model") {
		t.Fatalf("model list: %s, %v", result, err)
	}
	if !strings.Contains(writes.String(), `"code":-32601`) {
		t.Fatal("unexpected server action was not explicitly rejected")
	}
	if strings.Contains(writes.String(), "must-not-be-retained") {
		t.Fatal("unsolicited session content was echoed")
	}
}

func TestProbeCannotSubmitWorkOrAuthenticate(t *testing.T) {
	for _, method := range []string{"thread/start", "turn/start", "turn/steer", "thread/shellCommand", "account/login/start", "thread/queue/add"} {
		t.Run(method, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var writes bytes.Buffer
			client := NewRPC(ctx, &writes, strings.NewReader(""))
			if _, err := client.Call(method, nil); err == nil || err.Error() != "method_not_allowed" {
				t.Fatalf("unexpected result: %v", err)
			}
			if writes.Len() != 0 {
				t.Fatal("rejected operation reached the provider")
			}
		})
	}
}

func TestUnverifiedProxyTransportIsRejectedBeforeStartingProvider(t *testing.T) {
	report := CodexMetadata(context.Background(), "proxy")
	if report.ErrorClass != "unsupported_transport" || report.Initialized || report.ModelCalls != 0 {
		t.Fatalf("unverified transport was accepted: %+v", report)
	}
}

func TestMalformedAndFailedResponsesAreNeverSuccess(t *testing.T) {
	cases := []struct{ name, frame, want string }{
		{"invalid_json", "not json\n", "invalid_json_frame"},
		{"missing_result", `{"id":1}` + "\n", "response_missing_result"},
		{"wrong_response", `{"id":2,"result":{}}` + "\n", "unexpected_response_id"},
		{"rpc_error", `{"id":1,"error":{"code":-32001,"message":"private-provider-error"}}` + "\n", "rpc_error_-32001"},
		{"closed_stream", "", "stream_ended_before_response"},
		{"oversized_frame", strings.Repeat("x", maxFrameBytes+1) + "\n", "frame_read_failed_or_oversized"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var writes bytes.Buffer
			client := NewRPC(ctx, &writes, strings.NewReader(tc.frame))
			_, err := client.Call("initialize", nil)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}

func TestStalledProviderRespectsDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	var writes bytes.Buffer
	client := NewRPC(ctx, &writes, reader)
	if _, err := client.Call("initialize", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}

func TestEnvironmentDiagnosticsDoNotEchoProviderOutput(t *testing.T) {
	if got := environmentIssue("error creating temporary/test.sock (Operation not permitted)"); got != "permission_denied" {
		t.Fatalf("got %q", got)
	}
	if got := environmentIssue("unknown error: bearer private-example"); got != "" {
		t.Fatalf("provider details should not be echoed: %q", got)
	}
}
