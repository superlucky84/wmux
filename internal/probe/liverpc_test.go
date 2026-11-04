package probe

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// fakeConn feeds server messages from a channel and records client writes.
type fakeConn struct {
	incoming chan string
	written  chan string
}

func newFakeConn() *fakeConn {
	return &fakeConn{incoming: make(chan string, 16), written: make(chan string, 16)}
}

func (f *fakeConn) WriteText(data []byte) error { f.written <- string(data); return nil }
func (f *fakeConn) ReadText(int) ([]byte, error) {
	message, ok := <-f.incoming
	if !ok {
		return nil, io.EOF
	}
	return []byte(message), nil
}
func (f *fakeConn) Close() error { return nil }

func TestLiveRPCAllowListAndDeclinedServerRequests(t *testing.T) {
	conn := newFakeConn()
	client := NewLiveRPC(conn, "thread/read")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := client.Call(ctx, "turn/start", nil); err == nil || err.Error() != "method_not_allowed" {
		t.Fatalf("turn/start must be blocked: %v", err)
	}
	conn.incoming <- `{"id":"srv-1","method":"item/commandExecution/requestApproval","params":{}}`
	reply := <-conn.written
	if !strings.Contains(reply, `"srv-1"`) || !strings.Contains(reply, `"error"`) || strings.Contains(reply, "accept") {
		t.Fatalf("server request must be declined, got %s", reply)
	}
	event := <-client.Notifications
	if event.Method != "wmux/serverRequestDeclined:item/commandExecution/requestApproval" {
		t.Fatalf("declined request not recorded: %s", event.Method)
	}
}

func TestLiveRPCRoutesResponsesAndErrors(t *testing.T) {
	conn := newFakeConn()
	client := NewLiveRPC(conn, "thread/read")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	results := make(chan error, 2)
	go func() {
		_, err := client.Call(ctx, "thread/read", map[string]string{"threadId": "a"})
		results <- err
	}()
	first := <-conn.written
	go func() {
		_, err := client.Call(ctx, "thread/read", map[string]string{"threadId": "b"})
		results <- err
	}()
	second := <-conn.written
	var a, b struct {
		ID int `json:"id"`
	}
	json.Unmarshal([]byte(first), &a)
	json.Unmarshal([]byte(second), &b)
	// Answer out of order: the second call fails, the first succeeds.
	conn.incoming <- `{"method":"thread/status/changed","params":{"threadId":"a"}}`
	conn.incoming <- `{"id":` + itoa(b.ID) + `,"error":{"code":-32600,"message":"no rollout"}}`
	conn.incoming <- `{"id":` + itoa(a.ID) + `,"result":{"ok":true}}`
	var failures, successes int
	for range 2 {
		err := <-results
		var rpcErr *RPCError
		switch {
		case err == nil:
			successes++
		case errors.As(err, &rpcErr) && rpcErr.Code == -32600 && err.Error() == "rpc_error_-32600":
			failures++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("successes=%d failures=%d", successes, failures)
	}
	if event := <-client.Notifications; event.Method != "thread/status/changed" {
		t.Fatalf("notification lost: %s", event.Method)
	}
}

func TestLiveRPCFailsPendingCallsWhenStreamEnds(t *testing.T) {
	conn := newFakeConn()
	client := NewLiveRPC(conn, "thread/read")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := client.Call(ctx, "thread/read", nil)
		done <- err
	}()
	<-conn.written
	close(conn.incoming)
	if err := <-done; err == nil || err.Error() != "stream_ended" {
		t.Fatalf("pending call after EOF: %v", err)
	}
	if _, err := client.Call(ctx, "thread/read", nil); err == nil {
		t.Fatal("call after stream end must fail")
	}
}

func TestComposerContainsOnlyReadsTheInputArea(t *testing.T) {
	screen := strings.Join([]string{
		"› Reply with exactly WMUX_A",
		"• WMUX_A",
		"", "", "", "", "", "", "", "", "", "",
		"› 사용자 작성 중 WMUX_DRAFT_1",
		"",
		"  model · ~/proj",
		"", "",
	}, "\n")
	if !composerContains(screen, "WMUX_DRAFT_1") {
		t.Fatal("draft in composer not detected")
	}
	if composerContains(screen, "WMUX_A") {
		t.Fatal("transcript text must not count as the composer")
	}
}

func TestEventLogWaitsFromMark(t *testing.T) {
	source := make(chan Notification, 4)
	log := &eventLog{}
	go log.pump(source)
	source <- Notification{Method: "turn/started", Params: json.RawMessage(`{"threadId":"t","turn":{"id":"old"}}`)}
	time.Sleep(100 * time.Millisecond)
	mark := log.mark()
	source <- Notification{Method: "turn/started", Params: json.RawMessage(`{"threadId":"t","turn":{"id":"new"}}`)}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	event, err := log.waitFor(ctx, mark, turnEvent("turn/started", "t"))
	if err != nil || eventTurnID(event) != "new" {
		t.Fatalf("got %q %v", eventTurnID(event), err)
	}
	close(source)
}

func itoa(value int) string { b, _ := json.Marshal(value); return string(b) }
