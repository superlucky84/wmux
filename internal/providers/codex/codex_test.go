package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/lines"
)

// TestMain turns a copy of the test binary into a fake `codex app-server`: queue state lives in WMUX_FAKE_QUEUE
// (a JSON list), added items are appended, and thread "refuse" answers with an RPC error.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "app-server" && os.Getenv("WMUX_FAKE_QUEUE") != "" {
		fakeServer(os.Getenv("WMUX_FAKE_QUEUE"))
		return
	}
	os.Exit(m.Run())
}

func fakeServer(queueFile string) {
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var req struct {
			ID     *int            `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &req) != nil || req.ID == nil {
			continue
		}
		var items []map[string]any
		data, _ := os.ReadFile(queueFile)
		json.Unmarshal(data, &items)
		reply := map[string]any{"jsonrpc": "2.0", "id": *req.ID}
		var p map[string]any
		json.Unmarshal(req.Params, &p)
		switch req.Method {
		case "initialize":
			reply["result"] = map[string]any{}
		case "thread/queue/add":
			if p["threadId"] == "00000000-0000-4000-8000-000000000bad" {
				reply["error"] = map[string]any{"code": -32600, "message": "thread not found"}
				break
			}
			client := p["clientUserMessageId"]
			if os.Getenv("WMUX_FAKE_WRONG_CLIENT") == "1" {
				client = "someone-else"
			}
			item := map[string]any{"id": fmt.Sprintf("queued-%d", len(items)+1), "clientUserMessageId": client, "input": p["input"]}
			items = append(items, item)
			out, _ := json.Marshal(items)
			os.WriteFile(queueFile, out, 0o600)
			reply["result"] = map[string]any{"queuedSubmission": item}
		case "thread/queue/list":
			reply["result"] = map[string]any{"data": items, "nextCursor": nil}
		case "model/list":
			reply["result"] = map[string]any{"data": []any{map[string]any{"id": "gpt-6.1-sol"}, map[string]any{"id": "gpt-6.1-sol-mini"}}}
		case "account/rateLimits/read":
			limited := os.Getenv("WMUX_FAKE_LIMITED") == "1"
			used := 40
			if limited {
				used = 100
			}
			reply["result"] = map[string]any{"ordinaryUsageAllowed": !limited, "rateLimits": map[string]any{
				"primary":   map[string]any{"usedPercent": used, "windowDurationMins": 300, "resetsAt": 1795864896},
				"secondary": map[string]any{"usedPercent": 16, "windowDurationMins": 10080, "resetsAt": 1796451696}}}
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "unexpected method " + req.Method}
		}
		out, _ := json.Marshal(reply)
		fmt.Println(string(out))
	}
}

const thread = "01a220dc-12f8-7e31-951e-137797e80535"

type world struct {
	t       *testing.T
	adapter *Adapter
	rollout string
	queue   string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir := t.TempDir()
	self, _ := os.Executable()
	data, _ := os.ReadFile(self)
	binary := filepath.Join(dir, "codex")
	os.WriteFile(binary, data, 0o755)
	queue := filepath.Join(dir, "queue.json")
	os.WriteFile(queue, []byte("[]"), 0o600)
	t.Setenv("WMUX_FAKE_QUEUE", queue)
	home := filepath.Join(dir, "home")
	day := filepath.Join(home, "sessions", "2026", "11", "28")
	os.MkdirAll(day, 0o700)
	rollout := filepath.Join(day, "rollout-2026-11-28T15-31-32-"+thread+".jsonl")
	os.WriteFile(rollout, nil, 0o600)
	w := &world{t: t, adapter: &Adapter{Binary: binary, Home: home, Dir: dir, login: &providers.LoginCache{TTL: time.Hour,
		Check: func(context.Context) (providers.LoginState, string) { return providers.LoggedIn, "test" }}}, rollout: rollout, queue: queue}
	t.Cleanup(w.adapter.Close)
	return w
}

func (w *world) append(lines ...string) {
	w.t.Helper()
	f, err := os.OpenFile(w.rollout, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		w.t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		f.WriteString(l + "\n")
	}
}

func started(turn, trigger string) string {
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"task_started","turn_id":%q,"turn_attribution":{"turn_trigger":%q}}}`, turn, trigger)
}

func completed(turn, reply string) string {
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"task_complete","turn_id":%q,"last_agent_message":%q}}`, turn, reply)
}

func userMessage(turn, client string) string {
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"item_completed","turn_id":%q,"item":{"type":"UserMessage","id":"u1","client_id":%q}}}`, turn, client)
}

func TestParseLineKeepsOnlyIDsAndTheFinalAnswer(t *testing.T) {
	cases := map[string]Event{
		started("t1", "queue"): {Kind: TurnStarted, TurnID: "t1", Trigger: "queue", Native: "task_started"},
		completed("t1", "답변"):  {Kind: TurnCompleted, TurnID: "t1", Reply: "답변", HasReply: true, Native: "task_complete"},

		userMessage("t1", "c-1"): {Kind: UserInput, TurnID: "t1", ClientID: "c-1", Native: "item_completed"},
		`{"type":"event_msg","payload":{"type":"exec_approval_request","turn_id":"t2"}}`: {Kind: Waiting, TurnID: "t2", Native: "exec_approval_request"},
		`{"type":"event_msg","payload":{"type":"request_user_input","turn_id":"t2"}}`:    {Kind: Waiting, TurnID: "t2", Native: "request_user_input", WaitInput: true},
		`{"type":"response_item","payload":{"type":"message","role":"user"}}`:            {Kind: Other},
		`not json`: {Kind: Other},
		`{"type":"event_msg","payload":{"type":"token_count"}}`: {Kind: Other, Native: "token_count"},
	}
	for line, want := range cases {
		got := ParseLine(7, []byte(line))
		want.Offset = 7
		if got != want {
			t.Errorf("%s\n got %+v\nwant %+v", line, got, want)
		}
	}
}

func TestReadFromLeavesAPartialLineForLater(t *testing.T) {
	w := newWorld(t)
	w.append(started("t1", "user"))
	f, _ := os.OpenFile(w.rollout, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"type":"event_msg","payload":{"type":"task_comp`)
	f.Close()
	events, end, err := ReadFrom(w.rollout, 0)
	if err != nil || len(events) != 1 || events[0].Kind != TurnStarted {
		t.Fatalf("events %+v %v", events, err)
	}
	f, _ = os.OpenFile(w.rollout, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`lete","turn_id":"t1","last_agent_message":"ok"}}` + "\n")
	f.Close()
	events, _, err = ReadFrom(w.rollout, end)
	if err != nil || len(events) != 1 || events[0].Kind != TurnCompleted || events[0].Offset != end {
		t.Fatalf("after the rest of the line: %+v %v", events, err)
	}
}

func TestClientMessageIDIsAStableUUID(t *testing.T) {
	a, b := ClientMessageID("att_1"), ClientMessageID("att_1")
	if a != b || a == ClientMessageID("att_2") {
		t.Fatal("not deterministic per attempt")
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(a) {
		t.Fatalf("not a version 5 UUID: %s", a)
	}
}

func request(attempt, native string) providers.SubmitRequest {
	return providers.SubmitRequest{AttemptID: attempt, InstructionID: "ins", Target: providers.Target{SessionID: "s", Epoch: 1, NativeID: native},
		Payload: "한글 지시", PayloadSHA256: strings.Repeat("a", 64)}
}

func TestSubmitUsesTheAttemptsClientIDAndReportsRefusalsAsNotSent(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	result, err := w.adapter.Submit(ctx, request("att_1", thread))
	if err != nil || result.Outcome != providers.Accepted || result.ReceiptID != "codex-queue:queued-1" {
		t.Fatalf("submit %+v %v", result, err)
	}
	data, _ := os.ReadFile(w.queue)
	if !strings.Contains(string(data), ClientMessageID("att_1")) || !strings.Contains(string(data), "한글 지시") {
		t.Fatalf("queued %s", data)
	}
	if r, err := w.adapter.Submit(ctx, request("att_2", "00000000-0000-4000-8000-000000000bad")); err != nil || r.Outcome != providers.NotSent {
		t.Fatalf("refused thread: %+v %v", r, err)
	}
	if r, _ := w.adapter.Submit(ctx, request("att_3", "")); r.Outcome != providers.NotSent || !strings.Contains(r.Reason, "wmux join") {
		t.Fatalf("unknown thread: %+v", r)
	}
}

func TestSubmitAnswerForAnotherAttemptIsUnknown(t *testing.T) {
	w := newWorld(t)
	t.Setenv("WMUX_FAKE_WRONG_CLIENT", "1")
	if r, err := w.adapter.Submit(context.Background(), request("att_1", thread)); err != nil || r.Outcome != providers.OutcomeUnknown {
		t.Fatalf("mismatched answer: %+v %v", r, err)
	}
}

func TestReadyNeedsACompletedTurnAndAnEmptyQueue(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	target := providers.Target{SessionID: "s", Epoch: 1, NativeID: thread}
	check := func(want bool, why string) {
		t.Helper()
		ready, reason, err := w.adapter.Ready(ctx, target)
		if err != nil || ready != want {
			t.Fatalf("%s: ready=%v reason=%q err=%v", why, ready, reason, err)
		}
	}
	check(false, "no turn yet")
	w.append(started("t1", "user"))
	check(false, "turn running")
	w.append(`{"type":"event_msg","payload":{"type":"exec_approval_request","turn_id":"t1"}}`)
	check(false, "approval prompt")
	w.append(completed("t1", "done"))
	check(true, "turn completed")
	w.adapter.Submit(ctx, request("att_1", thread))
	check(false, "item already queued")
	if ready, _, _ := w.adapter.Ready(ctx, providers.Target{SessionID: "s", Epoch: 1}); ready {
		t.Fatal("unknown thread ready")
	}
}

func TestLookupFindsTheAttemptInTheQueueThenInTheRollout(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if _, found, err := w.adapter.LookupReceipt(ctx, request("att_1", thread)); found || err != nil {
		t.Fatalf("nothing sent yet: %v %v", found, err)
	}
	w.adapter.Submit(ctx, request("att_1", thread))
	if receipt, found, _ := w.adapter.LookupReceipt(ctx, request("att_1", thread)); !found || receipt != "codex-queue:queued-1" {
		t.Fatalf("pending: %s %v", receipt, found)
	}
	os.WriteFile(w.queue, []byte("[]"), 0o600) // the TUI took it
	w.append(started("t9", "queue"), userMessage("t9", ClientMessageID("att_1")), completed("t9", "ok"))
	if receipt, found, _ := w.adapter.LookupReceipt(ctx, request("att_1", thread)); !found || receipt != "codex-rollout:t9" {
		t.Fatalf("executed: %s %v", receipt, found)
	}
	if _, found, _ := w.adapter.LookupReceipt(ctx, request("att_2", thread)); found {
		t.Fatal("another attempt matched")
	}
}

func TestEventsFromStartsAtTheEndAfterAJoin(t *testing.T) {
	w := newWorld(t)
	w.append(started("old", "user"), completed("old", "history"))
	events, cursor, err := w.adapter.EventsFrom(thread, "")
	if err != nil || len(events) != 0 {
		t.Fatalf("history replayed: %+v %v", events, err)
	}
	w.append(started("new", "queue"))
	events, next, _ := w.adapter.EventsFrom(thread, cursor)
	if len(events) != 1 || events[0].TurnID != "new" || next == cursor {
		t.Fatalf("new events %+v", events)
	}
	if again, _, _ := w.adapter.EventsFrom(thread, next); len(again) != 0 {
		t.Fatal("events repeated after the cursor")
	}
}

// Real rollouts pass 16MB (two of 131 on the development machine, 2026-11-29). The join must start at the real end
// and the state must come from the last turn, not from whatever was in the first 16MB.
func TestALongRolloutIsReadToItsRealEnd(t *testing.T) {
	w := newWorld(t)
	output := strings.Repeat("o", 1<<20)
	var history []string
	for i := 0; i < 20; i++ {
		turn := fmt.Sprintf("old%d", i)
		history = append(history, started(turn, "user"),
			fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call_output","output":%q}}`, output), completed(turn, "done"))
	}
	history = append(history, started("current", "user")) // the session is working now
	w.append(history...)
	if state, err := w.adapter.State(thread); err != nil || !state.Working || state.TurnID != "current" {
		t.Fatalf("state %+v %v", state, err)
	}
	events, cursor, err := w.adapter.EventsFrom(thread, "")
	info, _ := os.Stat(w.rollout)
	if err != nil || len(events) != 0 || cursor != Cursor(w.rollout, info.Size()) {
		t.Fatalf("join cursor %s (size %d) %v %d", cursor, info.Size(), err, len(events))
	}
	w.append(completed("current", "answer"))
	events, _, _ = w.adapter.EventsFrom(thread, cursor)
	if len(events) != 1 || events[0].Kind != TurnCompleted || events[0].TurnID != "current" || events[0].Reply != "answer" {
		t.Fatalf("after the join: %+v", events)
	}
}

func TestAReplacedRolloutIsNotReplayed(t *testing.T) {
	w := newWorld(t)
	w.append(started("a", "user"), completed("a", "one"), started("b", "user"), completed("b", "two"))
	_, cursor, _ := w.adapter.EventsFrom(thread, "")
	w.adapter.State(thread)
	os.WriteFile(w.rollout, []byte(started("c", "user")+"\n"), 0o600) // shorter than the cursor
	events, next, err := w.adapter.EventsFrom(thread, cursor)
	if !errors.Is(err, lines.ErrRewound) || len(events) != 0 || next != Cursor(w.rollout, int64(len(started("c", "user"))+1)) {
		t.Fatalf("rewound: %+v %s %v", events, next, err)
	}
	if state, err := w.adapter.State(thread); err != nil || !state.Working || state.TurnID != "c" {
		t.Fatalf("state after the replacement %+v %v", state, err)
	}
}

func TestUsageLimitIsReadFromTheAccountAnswer(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	app, err := w.adapter.server(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u, err := ReadUsage(ctx, app); err != nil || !u.Allowed || !u.ResetsAt.IsZero() {
		t.Fatalf("allowed: %+v %v", u, err)
	}
	w.adapter.Close()
	t.Setenv("WMUX_FAKE_LIMITED", "1")
	if app, err = w.adapter.server(ctx); err != nil {
		t.Fatal(err)
	}
	u, err := ReadUsage(ctx, app)
	if err != nil || u.Allowed || u.ResetsAt.Unix() != 1795864896 || !strings.Contains(UsageDetail(u), "에 풀림") {
		t.Fatalf("limited: %+v %v", u, err)
	}
}

func TestModelsComeFromTheAccountList(t *testing.T) {
	w := newWorld(t)
	ids, err := w.adapter.Models(context.Background())
	if err != nil || len(ids) != 2 || ids[0] != "gpt-6.1-sol" {
		t.Fatalf("models %v %v", ids, err)
	}
}
