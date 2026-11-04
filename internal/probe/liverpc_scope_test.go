package probe

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSharedRPCBlocksUnboundReadsWritesAndArchives(t *testing.T) {
	conn := newFakeConn()
	client := NewScopedLiveRPC(conn, "thread/read", "thread/queue/add", "thread/archive", "thread/loaded/list")
	defer close(conn.incoming)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, phase := range []string{"before-binding", "after-binding"} {
		if phase == "after-binding" {
			client.AllowThread("our-fixture")
		}
		for _, method := range []string{"thread/read", "thread/queue/add", "thread/archive"} {
			if _, err := client.Call(ctx, method, map[string]string{"threadId": "unrelated-user-session"}); err == nil || err.Error() != "thread_outside_scope" {
				t.Fatalf("%s %s reached another session: %v", phase, method, err)
			}
		}
	}
	if _, err := client.Call(ctx, "thread/loaded/list", map[string]any{}); err == nil {
		t.Fatal("unscoped inventory query was allowed")
	}
	if len(conn.written) != 0 {
		t.Fatal("blocked operation was written to the provider")
	}
	done := make(chan error, 1)
	go func() {
		_, err := client.Call(ctx, "thread/read", map[string]string{"threadId": "our-fixture"})
		done <- err
	}()
	request := <-conn.written
	if !strings.Contains(request, "our-fixture") {
		t.Fatal("bound fixture could not be read")
	}
	conn.incoming <- `{"id":1,"result":{"thread":{"id":"our-fixture"}}}`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestSharedRPCDoesNotAnswerOrRetainUnrelatedRequests(t *testing.T) {
	conn := newFakeConn()
	client := NewScopedLiveRPC(conn)
	defer close(conn.incoming)
	client.AllowThread("our-fixture")
	conn.incoming <- `{"id":"other","method":"item/commandExecution/requestApproval","params":{"threadId":"other","command":"PRIVATE"}}`
	conn.incoming <- `{"id":"unknown","method":"item/commandExecution/requestApproval","params":{"command":"PRIVATE"}}`
	conn.incoming <- `{"id":"conflict","method":"item/commandExecution/requestApproval","params":{"threadId":"our-fixture","thread":{"id":"other"}}}`
	conn.incoming <- `{"method":"item/completed","params":{"threadId":"other","text":"PRIVATE"}}`
	conn.incoming <- `{"method":"account/rateLimits/updated","params":{"text":"PRIVATE"}}`
	conn.incoming <- `{"method":"thread/status/changed","params":{"threadId":"our-fixture"}}`
	select {
	case event := <-client.Notifications:
		if event.Method != "thread/status/changed" || strings.Contains(string(event.Params), "PRIVATE") {
			t.Fatal("unrelated data was retained")
		}
	case <-time.After(time.Second):
		t.Fatal("fixture event was not delivered")
	}
	if len(conn.written) != 0 {
		t.Fatal("observer answered an approval outside its fixture")
	}
	conn.incoming <- `{"id":"ours","method":"item/commandExecution/requestApproval","params":{"threadId":"our-fixture"}}`
	select {
	case response := <-conn.written:
		if !strings.Contains(response, `"id":"ours"`) || !strings.Contains(response, `"error"`) {
			t.Fatalf("fixture approval was not declined: %s", response)
		}
	case <-time.After(time.Second):
		t.Fatal("fixture approval was not handled")
	}
	<-client.Notifications // fixture decline
	client.AllowThread("second-fixture")
	conn.incoming <- `{"method":"thread/started","params":{"thread":{"id":"second-fixture"}}}`
	if event := <-client.Notifications; event.Method != "thread/started" {
		t.Fatal("newly bound fixture event was lost")
	}
}
