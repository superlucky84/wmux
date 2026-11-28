package claude

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/lines"
)

const session = "229c7920-1111-4222-8333-444455556666"

type world struct {
	t          *testing.T
	root       string
	adapter    *Adapter
	transcript string
	frames     chan map[string]any
	status     string
}

// newWorld writes a registry entry and key for a pretend Claude process and serves its messaging socket. A frame
// that authenticates is appended to the transcript the way Claude records a peer message.
func newWorld(t *testing.T, status string) *world {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "wmux-cla-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	w := &world{t: t, root: dir, frames: make(chan map[string]any, 4), status: status}
	w.adapter = &Adapter{Root: dir, ReceiptWait: 3 * time.Second, login: &providers.LoginCache{TTL: time.Hour,
		Check: func(context.Context) (providers.LoginState, string) { return providers.LoggedIn, "test" }}}
	os.MkdirAll(filepath.Join(dir, "sessions"), 0o700)
	os.MkdirAll(filepath.Join(dir, "projects", "-tmp-proj"), 0o700)
	w.transcript = filepath.Join(dir, "projects", "-tmp-proj", session+".jsonl")
	os.WriteFile(w.transcript, nil, 0o600)
	socket := filepath.Join(dir, "m.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	pid := 4242
	w.writeRegistry(pid, socket)
	digest := sha256.Sum256([]byte(socket))
	os.WriteFile(filepath.Join(dir, "sessions", strconv.Itoa(pid)+"."+hex.EncodeToString(digest[:])+".key"),
		[]byte(`{"peerToken":"0123456789abcdef0123456789abcdef"}`), 0o600)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			scanner := bufio.NewScanner(conn)
			var auth, frame map[string]any
			if scanner.Scan() {
				json.Unmarshal(scanner.Bytes(), &auth)
			}
			if scanner.Scan() {
				json.Unmarshal(scanner.Bytes(), &frame)
			}
			conn.Close()
			if auth["token"] == "0123456789abcdef0123456789abcdef" && frame != nil {
				w.frames <- frame
				w.append(fmt.Sprintf(`{"type":"user","uuid":"rec-%v","origin":{"kind":"peer","msg_id":%q},"message":{"role":"user","content":%q}}`,
					frame["msg_id"], frame["msg_id"], (frame["message"].(map[string]any))["content"]))
			}
		}
	}()
	return w
}

func (w *world) writeRegistry(pid int, socket string) {
	data, _ := json.Marshal(map[string]any{"pid": pid, "sessionId": session, "status": w.status, "statusUpdatedAt": 7, "peerProtocol": 1,
		"messagingSocketPath": socket, "cwd": "/tmp"})
	os.WriteFile(filepath.Join(w.root, "sessions", strconv.Itoa(pid)+".json"), data, 0o600)
}

func (w *world) append(line string) {
	f, err := os.OpenFile(w.transcript, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		w.t.Fatal(err)
	}
	defer f.Close()
	f.WriteString(line + "\n")
}

func submitRequest(attempt string) providers.SubmitRequest {
	return providers.SubmitRequest{AttemptID: attempt, InstructionID: "ins", Payload: "한글 지시",
		Target: providers.Target{SessionID: "s", Epoch: 1, NativeID: session}}
}

func TestIdlePeerDeliveryIsAcceptedOnlyWithItsTranscriptRecord(t *testing.T) {
	w := newWorld(t, "idle")
	ctx := context.Background()
	if ready, reason, _ := w.adapter.Ready(ctx, providers.Target{NativeID: session}); !ready {
		t.Fatalf("idle session not ready: %s", reason)
	}
	result, err := w.adapter.Submit(ctx, submitRequest("att_1"))
	if err != nil || result.Outcome != providers.Accepted || result.ReceiptID != "claude-transcript:rec-"+MessageID("att_1") {
		t.Fatalf("submit %+v %v", result, err)
	}
	frame := <-w.frames
	if frame["msg_id"] != MessageID("att_1") || frame["session_id"] != session || frame["from"] != "wmux" || frame["priority"] != "next" {
		t.Fatalf("frame %+v", frame)
	}
	if receipt, found, _ := w.adapter.LookupReceipt(ctx, submitRequest("att_1")); !found || !strings.HasSuffix(receipt, MessageID("att_1")) {
		t.Fatalf("lookup %s %v", receipt, found)
	}
	if _, found, _ := w.adapter.LookupReceipt(ctx, submitRequest("att_2")); found {
		t.Fatal("another attempt matched")
	}
}

func TestBusySessionIsNotWrittenTo(t *testing.T) {
	w := newWorld(t, "busy")
	if ready, _, _ := w.adapter.Ready(context.Background(), providers.Target{NativeID: session}); ready {
		t.Fatal("busy session ready")
	}
	result, err := w.adapter.Submit(context.Background(), submitRequest("att_1"))
	if err != nil || result.Outcome != providers.NotSent {
		t.Fatalf("submit to a busy session: %+v %v", result, err)
	}
	select {
	case f := <-w.frames:
		t.Fatalf("frame written: %+v", f)
	default:
	}
}

func TestWrittenFrameWithoutARecordIsUnknown(t *testing.T) {
	w := newWorld(t, "idle")
	w.adapter.ReceiptWait = 300 * time.Millisecond
	w.adapter.Root = w.root
	// A registry entry whose key does not authenticate: the frame is written but never recorded.
	digest := sha256.Sum256([]byte(filepath.Join(w.root, "m.sock")))
	os.WriteFile(filepath.Join(w.root, "sessions", "4242."+hex.EncodeToString(digest[:])+".key"),
		[]byte(`{"peerToken":"ffffffffffffffffffffffffffffffff"}`), 0o600)
	result, err := w.adapter.Submit(context.Background(), submitRequest("att_1"))
	if err != nil || result.Outcome != providers.OutcomeUnknown {
		t.Fatalf("unrecorded write: %+v %v", result, err)
	}
}

func TestTranscriptRecordsKeepPromptsRepliesAndPeerIDs(t *testing.T) {
	w := newWorld(t, "idle")
	w.append(`{"type":"user","uuid":"u1","message":{"role":"user","content":"직접 입력"}}`)
	w.append(`{"type":"user","uuid":"u2","isMeta":true,"message":{"role":"user","content":"meta"}}`)
	w.append(`{"type":"user","uuid":"u3","message":{"role":"user","content":[{"type":"tool_result","content":"x"}]}}`)
	w.append(`{"type":"assistant","uuid":"a1","parentUuid":"u1","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":" 답변 "}]}}`)
	w.append(`{"type":"system","uuid":"s1"}`)
	records, end, err := w.adapter.Records(session, 0)
	if err != nil || len(records) != 4 || end == 0 {
		t.Fatalf("records %+v %v", records, err)
	}
	if !records[0].Prompt || records[1].Prompt || records[2].Prompt {
		t.Fatalf("prompt flags %+v", records[:3])
	}
	if r := records[3]; r.Type != "assistant" || r.StopReason != "end_turn" || r.Text != "답변" || r.ParentUUID != "u1" {
		t.Fatalf("reply %+v", r)
	}
	if again, _, _ := w.adapter.Records(session, end); len(again) != 0 {
		t.Fatal("records repeated after the offset")
	}
	status, at, err := w.adapter.Status(session)
	if err != nil || status != "idle" || at != 7 {
		t.Fatalf("status %s %d %v", status, at, err)
	}
}

// /clear keeps the process and its messaging socket but gives the registry entry a new session ID. The joined session
// is then gone from the registry: nothing is written, so the new conversation never receives what was meant for the
// old one (IC-05). The transcript reader also handles a transcript that was cut or replaced.
func TestAClearedConversationIsNotWrittenTo(t *testing.T) {
	w := newWorld(t, "idle")
	ctx := context.Background()
	if ready, _, _ := w.adapter.Ready(ctx, providers.Target{NativeID: session}); !ready {
		t.Fatal("not ready before /clear")
	}
	data, _ := json.Marshal(map[string]any{"pid": 4242, "sessionId": "9f0e1d2c-1111-4222-8333-444455556666", "status": "idle",
		"statusUpdatedAt": 9, "peerProtocol": 1, "messagingSocketPath": filepath.Join(w.root, "m.sock"), "cwd": "/tmp"})
	os.WriteFile(filepath.Join(w.root, "sessions", "4242.json"), data, 0o600)
	if ready, reason, _ := w.adapter.Ready(ctx, providers.Target{NativeID: session}); ready || !strings.Contains(reason, "no running registry entry") {
		t.Fatalf("ready after /clear: %v %s", ready, reason)
	}
	result, err := w.adapter.Submit(ctx, submitRequest("att_1"))
	if err != nil || result.Outcome != providers.NotSent {
		t.Fatalf("submit after /clear: %+v %v", result, err)
	}
	select {
	case f := <-w.frames:
		t.Fatalf("frame written to the new conversation: %+v", f)
	case <-time.After(100 * time.Millisecond):
	}
	w.append(`{"type":"user","uuid":"u1","message":{"role":"user","content":"a"}}`)
	_, end, _ := w.adapter.Records(session, 0)
	os.WriteFile(w.transcript, nil, 0o600)
	if _, _, err := w.adapter.Records(session, end); !errors.Is(err, lines.ErrRewound) {
		t.Fatalf("cut transcript: %v", err)
	}
}
