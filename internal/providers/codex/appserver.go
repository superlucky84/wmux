package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
)

// allowedMethods are the only app-server requests wmux sends. Everything else (turn/start, steer, interrupt,
// config writes) is refused on this side so a bug cannot run a turn or change settings.
var allowedMethods = map[string]bool{"initialize": true, "thread/queue/add": true, "thread/queue/list": true,
	"account/rateLimits/read": true, "model/list": true}

// RPCError is an explicit error answer from the app-server.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string { return fmt.Sprintf("app-server error %d: %s", e.Code, e.Message) }

// ErrClosed reports a call on a stopped app-server.
var ErrClosed = errors.New("codex app-server stopped")

// AppServer is an owned `codex app-server` speaking JSON-RPC over stdio. It never loads a thread for a turn: it only
// adds to and lists a thread's native queue, which the TUI that owns the thread consumes.
type AppServer struct {
	cmd     *exec.Cmd
	in      io.WriteCloser
	writeM  sync.Mutex
	mu      sync.Mutex
	nextID  int
	pending map[int]chan rpcMessage
	done    chan struct{}
}

type rpcMessage struct {
	ID     *int            `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *RPCError       `json:"error,omitempty"`
}

// StartAppServer runs `<binary> app-server` and negotiates the experimental API (the queue methods are experimental).
func StartAppServer(ctx context.Context, binary, dir string) (*AppServer, error) {
	cmd := exec.Command(binary, "app-server")
	cmd.Dir = dir
	cmd.Env = os.Environ()
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	a := &AppServer{cmd: cmd, in: in, pending: map[int]chan rpcMessage{}, done: make(chan struct{})}
	go a.read(out)
	var init json.RawMessage
	if err := a.Call(ctx, "initialize", map[string]any{"clientInfo": map[string]string{"name": "wmux", "version": "phase2"},
		"capabilities": map[string]any{"experimentalApi": true}}, &init); err != nil {
		a.Close()
		return nil, fmt.Errorf("initialize: %w", err)
	}
	if err := a.send(map[string]any{"jsonrpc": "2.0", "method": "initialized"}); err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}

func (a *AppServer) send(message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	a.writeM.Lock()
	defer a.writeM.Unlock()
	_, err = a.in.Write(append(data, '\n'))
	return err
}

func (a *AppServer) read(out io.Reader) {
	defer func() {
		a.mu.Lock()
		for id, ch := range a.pending {
			close(ch)
			delete(a.pending, id)
		}
		a.mu.Unlock()
		close(a.done)
	}()
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		var m rpcMessage
		if json.Unmarshal(scanner.Bytes(), &m) != nil {
			continue
		}
		switch {
		case m.ID != nil && m.Method != "":
			// A request from the server (an approval, for example): this client answers nothing on a user's behalf.
			a.send(map[string]any{"jsonrpc": "2.0", "id": *m.ID, "error": map[string]any{"code": -32601,
				"message": "wmux does not answer server requests"}})
		case m.ID != nil:
			a.mu.Lock()
			ch, ok := a.pending[*m.ID]
			delete(a.pending, *m.ID)
			a.mu.Unlock()
			if ok {
				ch <- m
			}
		}
	}
}

// Call sends one allowed request. An RPCError is an explicit refusal; any other error leaves the outcome unknown.
func (a *AppServer) Call(ctx context.Context, method string, params, out any) error {
	if !allowedMethods[method] {
		return fmt.Errorf("method %s is not allowed for wmux", method)
	}
	a.mu.Lock()
	select {
	case <-a.done:
		a.mu.Unlock()
		return ErrClosed
	default:
	}
	a.nextID++
	id := a.nextID
	reply := make(chan rpcMessage, 1)
	a.pending[id] = reply
	a.mu.Unlock()
	if err := a.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		a.mu.Lock()
		delete(a.pending, id)
		a.mu.Unlock()
		return ctx.Err()
	case m, ok := <-reply:
		if !ok {
			return ErrClosed
		}
		if m.Error != nil {
			return m.Error
		}
		if out != nil {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	}
}

// Close stops the app-server.
func (a *AppServer) Close() error {
	a.in.Close()
	if a.cmd.Process != nil {
		a.cmd.Process.Kill()
	}
	a.cmd.Wait()
	<-a.done
	return nil
}

// Alive reports whether the process is still running.
func (a *AppServer) Alive() bool {
	select {
	case <-a.done:
		return false
	default:
		return true
	}
}
