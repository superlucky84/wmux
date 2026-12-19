// Package transport is the local client protocol (DESIGN section 12.2): newline-delimited JSON frames over a Unix
// socket in the private state directory, accepted only from the same OS user.
package transport

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Version is the protocol version carried in every frame.
const Version = 1

// SocketName is the daemon socket inside the state directory.
const SocketName = "wmuxd.sock"

// maxSocketPath is the macOS sun_path size (104 bytes including the terminating NUL).
const maxSocketPath = 103

var (
	// ErrSocketPathTooLong reports a state directory too deep for a Unix socket path.
	ErrSocketPathTooLong = errors.New("socket path too long")
	// ErrAlreadyRunning reports a live daemon on the socket.
	ErrAlreadyRunning = errors.New("a wmux daemon is already running")
	// ErrUnsafeSocket reports a socket path occupied by something that is not this user's stale socket.
	ErrUnsafeSocket = errors.New("socket path is not a socket owned by this user")
)

// Frame is one protocol message. Type is "request", "response" or "event".
type Frame struct {
	V      int             `json:"v"`
	Type   string          `json:"type"`
	ID     string          `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
	Seq    int64           `json:"seq,omitempty"`
	Event  json.RawMessage `json:"event,omitempty"`
}

// Error is a request failure. Code is stable for clients; Message is for people.
type Error struct {
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Details json.RawMessage `json:"details,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// SocketPath returns the socket path for a state directory, refusing one that does not fit a Unix socket address.
func SocketPath(home string) (string, error) {
	path := filepath.Join(home, SocketName)
	if len(path) > maxSocketPath {
		return "", fmt.Errorf("%w: %d bytes (limit %d): %s", ErrSocketPathTooLong, len(path), maxSocketPath, path)
	}
	return path, nil
}

// Hello is the first request of every connection.
type Hello struct {
	LastSeq int64  `json:"last_seq"`
	Client  string `json:"client,omitempty"`
}

// HelloResult tells the client whether it resumes after LastSeq or must replace its state with Snapshot.
type HelloResult struct {
	Mode     string          `json:"mode"` // "resume" or "snapshot"
	Seq      int64           `json:"seq"`
	Snapshot json.RawMessage `json:"snapshot,omitempty"`
	// Version is the daemon's wmux version; a client of another version warns (same protocol) after an update.
	Version string `json:"version,omitempty"`
}

// Handler serves requests. Events are read from the handler by each connection from its own position, so a client
// sees every committed event exactly in order or learns that it must take a new snapshot.
type Handler interface {
	Hello(ctx context.Context, h Hello) (HelloResult, error)
	Call(ctx context.Context, method string, params json.RawMessage) (any, error)
	EventsAfter(ctx context.Context, after int64, limit int) ([]EventData, error)
}

// EventData is one committed event as stored.
type EventData struct {
	Seq  int64
	Body json.RawMessage
}

// Server accepts connections on the daemon socket.
type Server struct {
	handler  Handler
	listener *net.UnixListener
	path     string
	uid      int

	mu     sync.Mutex
	wake   chan struct{}
	conns  map[*serverConn]struct{}
	closed bool
	wg     sync.WaitGroup

	// dropSeq makes connections skip one event; tests use it to exercise the client's gap detection.
	dropSeq int64
}

// Listen opens the daemon socket. A stale socket of this user is replaced; a live daemon or any other file there
// is refused.
func Listen(home string, handler Handler) (*Server, error) {
	path, err := SocketPath(home)
	if err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if info.Mode()&fs.ModeSocket == 0 || !ok || int(stat.Uid) != os.Getuid() {
			return nil, fmt.Errorf("%w: %s", ErrUnsafeSocket, path)
		}
		if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
			conn.Close()
			return nil, ErrAlreadyRunning
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	listener.SetUnlinkOnClose(true)
	if err := os.Chmod(path, 0o600); err != nil {
		listener.Close()
		return nil, err
	}
	return &Server{handler: handler, listener: listener, path: path, uid: os.Getuid(), wake: make(chan struct{}),
		conns: map[*serverConn]struct{}{}}, nil
}

// Path is the socket path.
func (s *Server) Path() string { return s.path }

// Notify wakes every connection to read newly committed events.
func (s *Server) Notify() {
	s.mu.Lock()
	defer s.mu.Unlock()
	close(s.wake)
	s.wake = make(chan struct{})
}

func (s *Server) waiter() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wake
}

// Serve accepts connections until ctx ends or Close is called.
func (s *Server) Serve(ctx context.Context) error {
	go func() {
		<-ctx.Done()
		s.Close()
	}()
	for {
		conn, err := s.listener.AcceptUnix()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return nil
			}
			return err
		}
		peer, err := peerOf(conn)
		if err != nil || peer.UID != s.uid {
			conn.Close()
			continue
		}
		c := &serverConn{server: s, conn: conn, writer: bufio.NewWriter(conn), peer: peer}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			conn.Close()
			return nil
		}
		s.conns[c] = struct{}{}
		s.wg.Add(1)
		s.mu.Unlock()
		go c.run(ctx)
	}
}

// Close stops accepting, closes every connection and removes the socket.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	conns := make([]*serverConn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	err := s.listener.Close()
	for _, c := range conns {
		c.conn.Close()
	}
	s.wg.Wait()
	return err
}

// Peer is the process on the other end of a connection, read from the kernel at accept time.
type Peer struct {
	UID int
	PID int
}

type peerKey struct{}

// PeerFrom returns the connecting process of a request, if the request came through the socket.
func PeerFrom(ctx context.Context) (Peer, bool) {
	peer, ok := ctx.Value(peerKey{}).(Peer)
	return peer, ok
}

type serverConn struct {
	server *Server
	peer   Peer
	conn   *net.UnixConn
	writeM sync.Mutex
	writer *bufio.Writer
}

func (c *serverConn) send(f Frame) error {
	f.V = Version
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	c.writeM.Lock()
	defer c.writeM.Unlock()
	if _, err := c.writer.Write(append(data, '\n')); err != nil {
		return err
	}
	return c.writer.Flush()
}

func (c *serverConn) run(ctx context.Context) {
	defer func() {
		c.conn.Close()
		c.server.mu.Lock()
		delete(c.server.conns, c)
		c.server.mu.Unlock()
		c.server.wg.Done()
	}()
	ctx, cancel := context.WithCancel(context.WithValue(ctx, peerKey{}, c.peer))
	defer cancel()
	reader := bufio.NewReaderSize(c.conn, 64*1024)
	subscribed := false
	for {
		line, err := readLine(reader, MaxRequestBytes)
		if errors.Is(err, errFrameTooLarge) {
			c.send(Frame{Type: "response", Error: &Error{Code: "frame_too_large",
				Message: fmt.Sprintf("a request is limited to %d bytes", MaxRequestBytes)}})
			return
		}
		if err != nil {
			return
		}
		var f Frame
		if err := json.Unmarshal(line, &f); err != nil {
			c.send(Frame{Type: "response", Error: &Error{Code: "bad_frame", Message: err.Error()}})
			return
		}
		if f.V != Version {
			c.send(Frame{Type: "response", ID: f.ID, Error: &Error{Code: "unsupported_version",
				Message: fmt.Sprintf("protocol version %d, daemon speaks %d", f.V, Version)}})
			return
		}
		if f.Type != "request" {
			c.send(Frame{Type: "response", ID: f.ID, Error: &Error{Code: "bad_frame", Message: "expected a request"}})
			return
		}
		if !subscribed && f.Method != "hello" {
			c.send(Frame{Type: "response", ID: f.ID, Error: &Error{Code: "hello_required", Message: "send hello first"}})
			continue
		}
		if f.Method == "hello" {
			var h Hello
			if err := json.Unmarshal(defaultParams(f.Params), &h); err != nil {
				c.send(Frame{Type: "response", ID: f.ID, Error: &Error{Code: "invalid", Message: err.Error()}})
				continue
			}
			result, err := c.server.handler.Hello(ctx, h)
			if err != nil {
				c.send(errorFrame(f.ID, err))
				continue
			}
			data, _ := json.Marshal(result)
			if err := c.send(Frame{Type: "response", ID: f.ID, Result: data}); err != nil {
				return
			}
			if !subscribed {
				subscribed = true
				go c.stream(ctx, result.Seq)
			}
			continue
		}
		result, err := c.server.handler.Call(ctx, f.Method, defaultParams(f.Params))
		if err != nil {
			c.send(errorFrame(f.ID, err))
			continue
		}
		data, err := json.Marshal(result)
		if err != nil {
			c.send(errorFrame(f.ID, err))
			continue
		}
		c.server.Notify()
		if err := c.send(Frame{Type: "response", ID: f.ID, Result: data}); err != nil {
			return
		}
	}
}

func defaultParams(p json.RawMessage) json.RawMessage {
	if len(p) == 0 {
		return json.RawMessage("{}")
	}
	return p
}

// Coded errors carry a protocol error code.
type Coded interface{ Code() string }

// Detailed errors carry optional structured failure details alongside Code and Message.
type Detailed interface{ Details() any }

func errorFrame(id string, err error) Frame {
	code := "internal"
	var coded Coded
	if errors.As(err, &coded) {
		code = coded.Code()
	}
	var details json.RawMessage
	var detailed Detailed
	if errors.As(err, &detailed) {
		if d := detailed.Details(); d != nil {
			if raw, mErr := json.Marshal(d); mErr == nil {
				details = raw
			}
		}
	}
	return Frame{Type: "response", ID: id, Error: &Error{Code: code, Message: err.Error(), Details: details}}
}

// stream sends committed events after the connection's position, waking on Notify and at least once a second.
func (c *serverConn) stream(ctx context.Context, cursor int64) {
	for {
		wake := c.server.waiter()
		events, err := c.server.handler.EventsAfter(ctx, cursor, 256)
		if err != nil {
			c.conn.Close()
			return
		}
		for _, e := range events {
			cursor = e.Seq
			if e.Seq == c.server.dropSeq {
				continue
			}
			if err := c.send(Frame{Type: "event", Seq: e.Seq, Event: e.Body}); err != nil {
				return
			}
		}
		if len(events) == 256 {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-time.After(time.Second):
		}
	}
}

// MaxRequestBytes bounds one request frame, so a broken client cannot make the daemon hold an endless line.
const MaxRequestBytes = 8 << 20

var errFrameTooLarge = errors.New("frame too large")

// readLine reads one newline-terminated line of at most limit bytes.
func readLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(line)+len(chunk) > limit {
			return nil, errFrameTooLarge
		}
		line = append(line, chunk...)
		if err == bufio.ErrBufferFull {
			continue
		}
		return line, err
	}
}
