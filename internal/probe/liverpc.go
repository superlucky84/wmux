package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Notification is one server notification observed by a live client.
type Notification struct {
	Method string
	Params json.RawMessage
}

// RPCError keeps the server message for verbose logs only; reports use Error().
type RPCError struct {
	Code    int
	Message string
}

func (e *RPCError) Error() string { return fmt.Sprintf("rpc_error_%d", e.Code) }

type rpcReply struct {
	result json.RawMessage
	err    error
}

// messageConn carries one JSON-RPC message per call (WebSocket text frames).
type messageConn interface {
	WriteText([]byte) error
	ReadText(limit int) ([]byte, error)
	Close() error
}

// LiveRPC is a concurrent JSON-RPC client for the live Codex probe.
// Only methods in its allow-list may be called. Private-server requests are
// declined; a scoped client ignores requests outside its bound fixtures.
type LiveRPC struct {
	conn          messageConn
	allowed       map[string]bool
	threadScope   map[string]bool // nil for a private server, empty until bound on a shared server
	mu            sync.Mutex
	nextID        int
	pending       map[int]chan rpcReply
	Notifications chan Notification
	done          chan struct{}
	readErr       error
}

func NewLiveRPC(conn messageConn, allowed ...string) *LiveRPC {
	return newLiveRPC(conn, false, allowed...)
}

// NewScopedLiveRPC neither reads thread events nor answers server requests
// until a fixture's independently verified thread ID has been allowed.
func NewScopedLiveRPC(conn messageConn, allowed ...string) *LiveRPC {
	return newLiveRPC(conn, true, allowed...)
}

func newLiveRPC(conn messageConn, scoped bool, allowed ...string) *LiveRPC {
	client := &LiveRPC{
		conn:          conn,
		allowed:       map[string]bool{},
		pending:       map[int]chan rpcReply{},
		Notifications: make(chan Notification, 4096),
		done:          make(chan struct{}),
	}
	if scoped {
		client.threadScope = map[string]bool{}
	}
	for _, method := range allowed {
		client.allowed[method] = true
	}
	go client.readLoop()
	return client
}

// AllowThread must only be called with an ID obtained from our own fixture.
func (c *LiveRPC) AllowThread(threadID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.threadScope != nil && threadID != "" {
		c.threadScope[threadID] = true
	}
}

func scopedThreadID(params json.RawMessage) string {
	var value struct {
		ThreadID string `json:"threadId"`
		Thread   struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(params, &value) != nil {
		return ""
	}
	if value.ThreadID != "" && value.Thread.ID != "" && value.ThreadID != value.Thread.ID {
		return ""
	}
	if value.ThreadID != "" {
		return value.ThreadID
	}
	return value.Thread.ID
}

func (c *LiveRPC) inScope(params json.RawMessage) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.threadScope == nil || c.threadScope[scopedThreadID(params)]
}

func (c *LiveRPC) readLoop() {
	defer close(c.done)
	defer close(c.Notifications)
	for {
		data, err := c.conn.ReadText(maxFrameBytes * 8)
		if err != nil {
			c.fail(errors.New("stream_ended"))
			return
		}
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(data, &message); err != nil {
			c.fail(errors.New("invalid_json_frame"))
			return
		}
		hasID := len(message.ID) > 0 && string(message.ID) != "null"
		switch {
		case message.Method != "" && hasID: // server request: never approve
			if !c.inScope(message.Params) {
				continue // Do not interfere with another session's approval.
			}
			reply, _ := json.Marshal(map[string]any{"id": message.ID, "error": map[string]any{"code": -32601, "message": "wmux probe observer declines server requests"}})
			_ = c.conn.WriteText(reply)
			select {
			case c.Notifications <- Notification{Method: "wmux/serverRequestDeclined:" + message.Method, Params: message.Params}:
			default:
			}
		case message.Method != "":
			if !c.inScope(message.Params) {
				continue
			}
			select {
			case c.Notifications <- Notification{Method: message.Method, Params: message.Params}:
			default: // full buffer: drop rather than block the reader
			}
		default:
			var id int
			if json.Unmarshal(message.ID, &id) != nil {
				continue
			}
			c.mu.Lock()
			waiter := c.pending[id]
			delete(c.pending, id)
			c.mu.Unlock()
			if waiter == nil {
				continue
			}
			switch {
			case message.Error != nil:
				waiter <- rpcReply{err: &RPCError{Code: message.Error.Code, Message: message.Error.Message}}
			case len(message.Result) == 0:
				waiter <- rpcReply{err: errors.New("response_missing_result")}
			default:
				waiter <- rpcReply{result: message.Result}
			}
		}
	}
}

func (c *LiveRPC) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readErr = err
	for id, waiter := range c.pending {
		waiter <- rpcReply{err: err}
		delete(c.pending, id)
	}
}

func (c *LiveRPC) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if !c.allowed[method] {
		return nil, errors.New("method_not_allowed")
	}
	encodedParams, err := json.Marshal(params)
	if err != nil {
		return nil, errors.New("invalid_rpc_params")
	}
	if strings.HasPrefix(method, "thread/") && !c.inScope(encodedParams) {
		return nil, errors.New("thread_outside_scope")
	}
	waiter := make(chan rpcReply, 1)
	c.mu.Lock()
	if c.readErr != nil {
		c.mu.Unlock()
		return nil, c.readErr
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = waiter
	c.mu.Unlock()
	payload, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err := c.conn.WriteText(payload); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, errors.New("request_write_failed")
	}
	select {
	case reply := <-waiter:
		return reply.result, reply.err
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (c *LiveRPC) Notify(method string) error {
	c.mu.Lock()
	scoped := c.threadScope != nil
	c.mu.Unlock()
	if scoped && method != "initialized" {
		return errors.New("method_not_allowed")
	}
	payload, _ := json.Marshal(map[string]any{"method": method})
	return c.conn.WriteText(payload)
}

func (c *LiveRPC) Close() error { return c.conn.Close() }
