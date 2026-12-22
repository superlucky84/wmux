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
	content, _ := frame["message"].(map[string]any)["content"].(string)
	if !strings.Contains(content, "한글 지시") || !strings.Contains(content, "다른 Claude 세션이 보낸 피어 메시지가 아닙니다") ||
		!strings.Contains(content, "이 대화에서 평소처럼 바로 답변하세요") {
		t.Fatalf("peer content lacks sender/reply context: %q", content)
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
	w.append(`{"type":"user","uuid":"cancel","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`)
	w.append(`{"type":"user","uuid":"literal","promptSource":"user","message":{"role":"user","content":"[Request interrupted by user for tool use]"}}`)
	w.append(`{"type":"assistant","uuid":"a1","parentUuid":"u1","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":" 답변 "}]}}`)
	w.append(`{"type":"system","uuid":"s1"}`)
	records, end, err := w.adapter.Records(session, 0)
	if err != nil || len(records) != 6 || end == 0 {
		t.Fatalf("records %+v %v", records, err)
	}
	if !records[0].Prompt || records[1].Prompt || records[2].Prompt || records[3].Prompt || !records[4].Prompt {
		t.Fatalf("prompt flags %+v", records[:5])
	}
	if r := records[5]; r.Type != "assistant" || r.StopReason != "end_turn" || r.Text != "답변" || r.ParentUUID != "u1" {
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

func TestFormatPeerMessageExplainsSenderAndReplyPathForEveryOrigin(t *testing.T) {
	direct := FormatPeerMessage(providers.SubmitRequest{Payload: "내말 들려?",
		Meta: providers.DeliveryMeta{TowerName: "작업", Origin: "user_direct", TargetAlias: "A"}})
	for _, want := range []string{`wmux 관제탑 "작업"`, "사용자 직접 지시 → A", "다른 Claude 세션이 보낸 피어 메시지가 아닙니다", "SendMessage", "이 대화에서 평소처럼 바로 답변하세요", "내말 들려?"} {
		if !strings.Contains(direct, want) {
			t.Fatalf("direct message lacks %q:\n%s", want, direct)
		}
	}
	if strings.Contains(direct, "공유 ON") {
		t.Fatalf("sharing off mentioned sharing on:\n%s", direct)
	}
	sharingOn := FormatPeerMessage(providers.SubmitRequest{Payload: "B한테 물어봐",
		Meta: providers.DeliveryMeta{TowerName: "작업", Origin: "user_direct", TargetAlias: "A", SharingEnabled: true}})
	if !strings.Contains(sharingOn, "공유 ON") || !strings.Contains(sharingOn, "wmux peers") || !strings.Contains(sharingOn, "wmux tell") {
		t.Fatalf("sharing on lacks orientation:\n%s", sharingOn)
	}
	relay := FormatPeerMessage(providers.SubmitRequest{Payload: "리뷰해 줘\n\n--- A의 답변 ---\n구현 완료",
		Meta: providers.DeliveryMeta{TowerName: "작업", Origin: "user_relay", TargetAlias: "B", SourceAlias: "A"}})
	for _, want := range []string{"사용자가 A의 답변을 중계 → B", "이 대화에서 평소처럼 바로 답변하세요", "구현 완료"} {
		if !strings.Contains(relay, want) {
			t.Fatalf("relay lacks %q:\n%s", want, relay)
		}
	}
	rule := FormatPeerMessage(providers.SubmitRequest{Payload: "테스트 작성",
		Meta: providers.DeliveryMeta{TowerName: "작업", Origin: "user_rule", Condition: "after_task_completion", TargetAlias: "B", SourceAlias: "A"}})
	if !strings.Contains(rule, "사용자 예약 지시(A 완료 후) → B") {
		t.Fatalf("rule header:\n%s", rule)
	}
	auto := FormatPeerMessage(providers.SubmitRequest{Payload: "[wmux 관제탑 \"작업\" · 세션 A → B]\n스펙 확인해 줘",
		Meta: providers.DeliveryMeta{TowerName: "작업", Origin: "autonomous", TargetAlias: "B", SenderAlias: "A"}})
	if !strings.Contains(auto, "wmux tell") || !strings.Contains(auto, "세션 A → B") {
		t.Fatalf("autonomous:\n%s", auto)
	}
}

func TestWaitingKindDistinguishesQuestionFromPermissionAndParsesMessageID(t *testing.T) {
	w := newWorld(t, "waiting")
	if got := w.adapter.WaitingKind(session); got != "waiting_permission" {
		t.Fatalf("empty transcript waiting kind: %s", got)
	}
	w.append(`{"type":"assistant","uuid":"a1","message":{"id":"msg_1","role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","name":"Bash"}]}}`)
	if got := w.adapter.WaitingKind(session); got != "waiting_permission" {
		t.Fatalf("bash tool waiting kind: %s", got)
	}
	w.append(`{"type":"assistant","uuid":"a2","message":{"id":"msg_2","role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","name":"AskUserQuestion"}]}}`)
	if got := w.adapter.WaitingKind(session); got != "waiting_input" {
		t.Fatalf("question tool waiting kind: %s", got)
	}
	recs, _, err := w.adapter.Records(session, 0)
	if err != nil || len(recs) != 2 || recs[1].MessageID != "msg_2" || len(recs[1].ToolNames) != 1 || recs[1].ToolNames[0] != "AskUserQuestion" {
		t.Fatalf("records %+v %v", recs, err)
	}
}

// A turn that leaves a background shell running ends on registry status "shell": the prompt is open, so it takes a
// peer message like idle, written as its own turn and accepted with its transcript record.
func TestShellStatusTakesAPeerMessageLikeIdle(t *testing.T) {
	w := newWorld(t, "shell")
	ctx := context.Background()
	if ready, reason, _ := w.adapter.Ready(ctx, providers.Target{NativeID: session}); !ready {
		t.Fatalf("shell session not ready: %s", reason)
	}
	if ready, reason, _ := w.adapter.ReadyWhileBusy(ctx, providers.Target{NativeID: session}); !ready {
		t.Fatalf("shell session not ready for a handoff: %s", reason)
	}
	result, err := w.adapter.Submit(ctx, submitRequest("att_shell"))
	if err != nil || result.Outcome != providers.Accepted || result.ReceiptID != "claude-transcript:rec-"+MessageID("att_shell") {
		t.Fatalf("submit %+v %v", result, err)
	}
}
