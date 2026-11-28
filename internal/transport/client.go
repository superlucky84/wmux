package transport

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
)

// ErrClosed reports a call on a closed client.
var ErrClosed = errors.New("connection closed")

// Client is one connection to the daemon. It checks that events arrive with consecutive sequence numbers and
// replaces its state with a fresh snapshot when one is missing.
type Client struct {
	conn    net.Conn
	writeM  sync.Mutex
	nextID  int
	pending map[string]chan Frame
	hellos  map[string]bool
	mu      sync.Mutex
	closed  bool

	// Events receives every event in order. A gap is never delivered; Resync is sent instead.
	Events chan EventData
	// Resyncs receives a new snapshot whenever the client had to replace its state.
	Resyncs chan HelloResult

	lastSeq   int64
	resyncing bool
	buffer    []EventData
}

// Dial connects and performs hello. lastSeq is the last event the caller applied (0 for none). The returned result
// is either a resume after lastSeq or a snapshot to start from.
func Dial(ctx context.Context, home string, lastSeq int64, name string) (*Client, HelloResult, error) {
	path, err := SocketPath(home)
	if err != nil {
		return nil, HelloResult{}, err
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, HelloResult{}, err
	}
	c := &Client{conn: conn, pending: map[string]chan Frame{}, hellos: map[string]bool{}, Events: make(chan EventData, 1024),
		Resyncs: make(chan HelloResult, 4)}
	go c.read()
	var result HelloResult
	if err := c.Call(ctx, "hello", Hello{LastSeq: lastSeq, Client: name}, &result); err != nil {
		c.Close()
		return nil, HelloResult{}, err
	}
	return c, result, nil
}

// Call sends one request and decodes its result into out (which may be nil).
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	data, err := json.Marshal(params)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	c.nextID++
	id := strconv.Itoa(c.nextID)
	reply := make(chan Frame, 1)
	c.pending[id] = reply
	if method == "hello" {
		c.hellos[id] = true
	}
	c.mu.Unlock()
	frame, _ := json.Marshal(Frame{V: Version, Type: "request", ID: id, Method: method, Params: data})
	c.writeM.Lock()
	_, err = c.conn.Write(append(frame, '\n'))
	c.writeM.Unlock()
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	case f, ok := <-reply:
		if !ok {
			return ErrClosed
		}
		if f.Error != nil {
			return f.Error
		}
		if out != nil {
			return json.Unmarshal(f.Result, out)
		}
		return nil
	}
}

func (c *Client) read() {
	reader := bufio.NewReaderSize(c.conn, 64*1024)
	defer c.shutdown()
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return
		}
		var f Frame
		if err := json.Unmarshal(line, &f); err != nil {
			return
		}
		switch f.Type {
		case "response":
			c.mu.Lock()
			reply, ok := c.pending[f.ID]
			delete(c.pending, f.ID)
			// The daemon starts streaming right after a hello response, so the position must be set here, in
			// order with the events, not later by the caller.
			if c.hellos[f.ID] {
				delete(c.hellos, f.ID)
				var result HelloResult
				if f.Error == nil && json.Unmarshal(f.Result, &result) == nil && result.Seq > c.lastSeq {
					c.lastSeq = result.Seq
				}
			}
			c.mu.Unlock()
			if ok {
				reply <- f
			} else if f.Error != nil && f.ID == "" {
				return
			}
		case "event":
			event := EventData{Seq: f.Seq, Body: f.Event}
			c.mu.Lock()
			if c.resyncing {
				c.buffer = append(c.buffer, event)
				c.mu.Unlock()
				continue
			}
			expected := c.lastSeq + 1
			switch {
			case f.Seq < expected:
				c.mu.Unlock()
				continue // already covered by the snapshot or an earlier event
			case f.Seq > expected:
				c.resyncing = true
				c.buffer = append(c.buffer[:0], event)
				c.mu.Unlock()
				go c.resync()
				continue
			}
			c.lastSeq = f.Seq
			c.mu.Unlock()
			c.Events <- event
		}
	}
}

// resync takes a new snapshot after a gap, then delivers the events that arrived meanwhile if they continue from the
// snapshot. The read loop buffers events until this finishes, so nothing is reordered or lost.
func (c *Client) resync() {
	for {
		var result HelloResult
		if err := c.Call(context.Background(), "hello", Hello{LastSeq: 0, Client: "resync"}, &result); err != nil {
			return
		}
		c.Resyncs <- result
		if !c.drain() {
			return
		}
	}
}

// drain delivers buffered events in order. It reports true when another gap needs a new snapshot.
func (c *Client) drain() bool {
	for {
		c.mu.Lock()
		if len(c.buffer) == 0 {
			c.resyncing = false
			c.mu.Unlock()
			return false
		}
		event := c.buffer[0]
		c.buffer = c.buffer[1:]
		if event.Seq <= c.lastSeq {
			c.mu.Unlock()
			continue
		}
		if event.Seq != c.lastSeq+1 {
			c.buffer = append([]EventData{event}, c.buffer...)
			c.mu.Unlock()
			return true
		}
		c.lastSeq = event.Seq
		c.mu.Unlock()
		c.Events <- event
	}
}

// LastSeq is the last event applied (from an event or a snapshot).
func (c *Client) LastSeq() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastSeq
}

func (c *Client) shutdown() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	for id, reply := range c.pending {
		close(reply)
		delete(c.pending, id)
	}
	c.conn.Close()
}

// Close ends the connection. The daemon keeps running.
func (c *Client) Close() error {
	c.shutdown()
	return nil
}

// String is for logs.
func (c *Client) String() string { return fmt.Sprintf("wmux client (last seq %d)", c.LastSeq()) }
