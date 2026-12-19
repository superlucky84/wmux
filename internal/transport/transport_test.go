package transport

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func shortHome(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "wmux-t-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	os.Chmod(dir, 0o700)
	return dir
}

// memHandler keeps events in memory and answers hello like the daemon: resume when nothing is missing.
type memHandler struct {
	mu     sync.Mutex
	events []EventData
}

func (h *memHandler) add(n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := 0; i < n; i++ {
		seq := int64(len(h.events) + 1)
		body, _ := json.Marshal(map[string]int64{"n": seq})
		h.events = append(h.events, EventData{Seq: seq, Body: body})
	}
}

func (h *memHandler) Hello(ctx context.Context, hello Hello) (HelloResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	max := int64(len(h.events))
	if hello.LastSeq > 0 && hello.LastSeq <= max {
		return HelloResult{Mode: "resume", Seq: hello.LastSeq}, nil
	}
	return HelloResult{Mode: "snapshot", Seq: max, Snapshot: json.RawMessage(`{"seq":` + strings.TrimSpace(string(rune('0'+max))) + `}`)}, nil
}

type codeErr string

func (c codeErr) Error() string { return string(c) }
func (c codeErr) Code() string  { return string(c) }

type detailErr struct {
	code    string
	message string
	details any
}

func (e detailErr) Error() string { return e.message }
func (e detailErr) Code() string  { return e.code }
func (e detailErr) Details() any  { return e.details }

func (h *memHandler) Call(ctx context.Context, method string, params json.RawMessage) (any, error) {
	if method == "echo" {
		return params, nil
	}
	if method == "whoami" {
		peer, ok := PeerFrom(ctx)
		return map[string]any{"ok": ok, "pid": peer.PID, "uid": peer.UID}, nil
	}
	if method == "detailed_err" {
		return nil, detailErr{
			code:    "wrong_command",
			message: "use handoff instead of report",
			details: map[string]any{"pending_ids": []string{"ins_1"}, "suggested_action": "wmux handoff --for ins_1 --stdin"},
		}
	}
	return nil, codeErr("unknown_method")
}

func (h *memHandler) EventsAfter(ctx context.Context, after int64, limit int) ([]EventData, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []EventData
	for _, e := range h.events {
		if e.Seq > after && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, nil
}

func serve(t *testing.T, home string, h Handler, configure ...func(*Server)) *Server {
	t.Helper()
	s, err := Listen(home, h)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range configure {
		c(s)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return s
}

func TestSocketPathMustFitAUnixAddress(t *testing.T) {
	if _, err := SocketPath("/" + strings.Repeat("d", 100)); !errors.Is(err, ErrSocketPathTooLong) {
		t.Fatalf("long path: %v", err)
	}
	if _, err := SocketPath("/tmp/wmux"); err != nil {
		t.Fatal(err)
	}
}

func TestSocketIsPrivateAndOnlyOneDaemonListens(t *testing.T) {
	home := shortHome(t)
	s := serve(t, home, &memHandler{})
	info, err := os.Stat(s.Path())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v %v", info.Mode(), err)
	}
	if _, err := Listen(home, &memHandler{}); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second daemon: %v", err)
	}
}

func TestStaleSocketIsReplacedButOtherFilesAreNot(t *testing.T) {
	home := shortHome(t)
	path := filepath.Join(home, SocketName)
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	stale.Close()
	s, err := Listen(home, &memHandler{})
	if err != nil {
		t.Fatalf("stale socket: %v", err)
	}
	s.Close()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("socket left after close")
	}
	os.WriteFile(path, []byte("not a socket"), 0o600)
	if _, err := Listen(home, &memHandler{}); !errors.Is(err, ErrUnsafeSocket) {
		t.Fatalf("regular file at the socket path: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "not a socket" {
		t.Fatal("file at the socket path was replaced")
	}
}

func rawRequest(t *testing.T, conn net.Conn, reader *bufio.Reader, frame string) Frame {
	t.Helper()
	conn.Write([]byte(frame + "\n"))
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var f Frame
	json.Unmarshal(line, &f)
	return f
}

func TestProtocolNeedsHelloAndTheSameVersion(t *testing.T) {
	home := shortHome(t)
	s := serve(t, home, &memHandler{})
	conn, err := net.Dial("unix", s.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	if f := rawRequest(t, conn, reader, `{"v":1,"type":"request","id":"1","method":"echo"}`); f.Error == nil || f.Error.Code != "hello_required" {
		t.Fatalf("before hello: %+v", f)
	}
	if f := rawRequest(t, conn, reader, `{"v":1,"type":"request","id":"2","method":"hello","params":{}}`); f.Error != nil {
		t.Fatalf("hello: %+v", f.Error)
	}
	if f := rawRequest(t, conn, reader, `{"v":1,"type":"request","id":"3","method":"nope"}`); f.Error == nil || f.Error.Code != "unknown_method" {
		t.Fatalf("unknown method: %+v", f)
	}
	if f := rawRequest(t, conn, reader, `{"v":2,"type":"request","id":"4","method":"echo"}`); f.Error == nil || f.Error.Code != "unsupported_version" {
		t.Fatalf("other version: %+v", f)
	}
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := reader.ReadBytes('\n'); err == nil {
		t.Fatal("connection stayed open after a version mismatch")
	}
}

func TestOtherUsersAreRefused(t *testing.T) {
	home := shortHome(t)
	// Pretend the daemon belongs to someone else.
	serve(t, home, &memHandler{}, func(s *Server) { s.uid = os.Getuid() + 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if c, _, err := Dial(ctx, home, 0, "test"); err == nil {
		c.Close()
		t.Fatal("connection from another user accepted")
	}
}

func collect(t *testing.T, c *Client, n int) []int64 {
	t.Helper()
	var seqs []int64
	timeout := time.After(5 * time.Second)
	for len(seqs) < n {
		select {
		case e := <-c.Events:
			seqs = append(seqs, e.Seq)
		case <-timeout:
			t.Fatalf("got %v, want %d events", seqs, n)
		}
	}
	return seqs
}

func TestClientReplacesItsStateWhenAnEventIsMissing(t *testing.T) {
	home := shortHome(t)
	h := &memHandler{}
	s := serve(t, home, h, func(s *Server) { s.dropSeq = 3 })
	c, hello, err := Dial(context.Background(), home, 0, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if hello.Mode != "snapshot" || hello.Seq != 0 {
		t.Fatalf("hello %+v", hello)
	}
	h.add(5)
	s.Notify()
	if got := collect(t, c, 2); got[0] != 1 || got[1] != 2 {
		t.Fatalf("before the gap: %v", got)
	}
	select {
	case resync := <-c.Resyncs:
		if resync.Mode != "snapshot" || resync.Seq != 5 {
			t.Fatalf("resync %+v", resync)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("gap not detected")
	}
	h.add(1)
	s.Notify()
	if got := collect(t, c, 1); got[0] != 6 {
		t.Fatalf("after the resync: %v (events covered by the snapshot must not repeat)", got)
	}
}

func TestReconnectResumesAfterTheLastAppliedEvent(t *testing.T) {
	home := shortHome(t)
	h := &memHandler{}
	h.add(4)
	serve(t, home, h)
	c, hello, err := Dial(context.Background(), home, 2, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if hello.Mode != "resume" || hello.Seq != 2 {
		t.Fatalf("hello %+v", hello)
	}
	if got := collect(t, c, 2); got[0] != 3 || got[1] != 4 {
		t.Fatalf("resumed events %v", got)
	}
}

func TestRequestsCarryThePeerProcess(t *testing.T) {
	home := shortHome(t)
	serve(t, home, &memHandler{})
	c, _, err := Dial(context.Background(), home, 0, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var who struct {
		OK  bool `json:"ok"`
		PID int  `json:"pid"`
		UID int  `json:"uid"`
	}
	if err := c.Call(context.Background(), "whoami", struct{}{}, &who); err != nil {
		t.Fatal(err)
	}
	if !who.OK || who.PID != os.Getpid() || who.UID != os.Getuid() {
		t.Fatalf("peer %+v, want pid %d uid %d", who, os.Getpid(), os.Getuid())
	}
}

func TestAnOversizedOrBrokenRequestEndsOnlyThatConnection(t *testing.T) {
	home := shortHome(t)
	s := serve(t, home, &memHandler{})
	conn, err := net.Dial("unix", s.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	go func() {
		conn.Write([]byte(`{"v":1,"type":"request","id":"1","method":"hello","params":{"client":"`))
		chunk := bytes.Repeat([]byte("x"), 1<<20)
		for i := 0; i < 10; i++ {
			if _, err := conn.Write(chunk); err != nil {
				return
			}
		}
	}()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := reader.ReadBytes('\n')
	var f Frame
	if err != nil || json.Unmarshal(line, &f) != nil || f.Error == nil || f.Error.Code != "frame_too_large" {
		t.Fatalf("oversized: %q %v", line, err)
	}
	for _, broken := range []string{"not json", "\xff\xfe", `{"v":1,"type":"request","id":`} {
		c, err := net.Dial("unix", s.Path())
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte(broken + "\n"))
		c.SetReadDeadline(time.Now().Add(2 * time.Second))
		r := bufio.NewReader(c)
		line, _ := r.ReadBytes('\n')
		if json.Unmarshal(line, &f) != nil || f.Error == nil || f.Error.Code != "bad_frame" {
			t.Errorf("%q: %q", broken, line)
		}
		c.Close()
	}
	// The daemon still serves a well-formed client.
	good, err := net.Dial("unix", s.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer good.Close()
	if f := rawRequest(t, good, bufio.NewReader(good), `{"v":1,"type":"request","id":"9","method":"hello","params":{}}`); f.Error != nil {
		t.Fatalf("hello after the broken clients: %+v", f.Error)
	}
}

func TestDetailedErrorsRoundTripStructuredDetails(t *testing.T) {
	home := shortHome(t)
	serve(t, home, &memHandler{})
	c, _, err := Dial(context.Background(), home, 0, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	err = c.Call(context.Background(), "detailed_err", struct{}{}, nil)
	var protoErr *Error
	if !errors.As(err, &protoErr) {
		t.Fatalf("expected *Error, got %v", err)
	}
	if protoErr.Code != "wrong_command" || protoErr.Message != "use handoff instead of report" {
		t.Fatalf("unexpected error: %+v", protoErr)
	}
	var details struct {
		PendingIDs      []string `json:"pending_ids"`
		SuggestedAction string   `json:"suggested_action"`
	}
	if err := json.Unmarshal(protoErr.Details, &details); err != nil {
		t.Fatalf("unmarshal details: %v (%s)", err, string(protoErr.Details))
	}
	if len(details.PendingIDs) != 1 || details.PendingIDs[0] != "ins_1" || details.SuggestedAction != "wmux handoff --for ins_1 --stdin" {
		t.Fatalf("unexpected details: %+v", details)
	}

	// Non-detailed errors omit details cleanly.
	err = c.Call(context.Background(), "no_such_method", struct{}{}, nil)
	var plainErr *Error
	if !errors.As(err, &plainErr) || plainErr.Code != "unknown_method" || len(plainErr.Details) != 0 {
		t.Fatalf("unexpected plain error: %+v", plainErr)
	}
}
