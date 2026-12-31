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
			reply["result"] = map[string]any{"data": []any{map[string]any{"id": "gpt-6.1-sol", "supportedReasoningEfforts": []any{map[string]string{"reasoningEffort": "high"}}}, map[string]any{"id": "gpt-6.1-sol-mini"}}}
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
		completed("t1", "답변"):  {Kind: TurnCompleted, TurnID: "t1", Reply: "답변", HasReply: true, Native: "task_complete", Shown: "답변", ShownBy: "reply"},
		`{"type":"event_msg","payload":{"type":"user_message","message":"테스트 해 줘"}}`:                                                                                                   {Kind: Other, Native: "user_message", Shown: "테스트 해 줘", ShownBy: "user"},
		`{"type":"event_msg","payload":{"type":"agent_message","message":"했어요"}}`:                                                                                                      {Kind: Other, Native: "agent_message", Shown: "했어요", ShownBy: "reply"},
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"text":"<user_shell_command><command>wmux join --code AB12</command></user_shell_command>"}]}}`: {Kind: Other, Shown: "wmux join --code AB12", ShownBy: "user"},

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

// DC-47: the marks of what the TUI showed survive rendering (markdown, wrapping) and tell the joined conversation
// from a new one.
func TestMarksRecogniseTheConversationOnScreen(t *testing.T) {
	var s State
	for _, line := range []string{
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"text":"<user_shell_command><command>WMUX_HOME=/tmp/h wmux join --code AB12-CD34</command></user_shell_command>"}]}}`,
		`{"type":"event_msg","payload":{"type":"user_message","message":"로그인 테스트를 고쳐 줘"}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t","last_agent_message":"수정했습니다.\n\n- **auth_test.go**: 만료 토큰 검사 추가\n- ok\n\n` + "`go test ./...`" + ` 통과"}}`,
	} {
		s.Apply(ParseLine(0, []byte(line)))
	}
	marks := s.Marks()
	if len(marks) == 0 {
		t.Fatal("no marks")
	}
	shown := "• 수정했습니다.\n\n  - auth_test.go: 만료 토큰\n    검사 추가\n  - ok\n\n  go test ./... 통과\n\n─ Worked for 4s ─\n\n› \n  gpt · ~/proj"
	if !Shows(shown, marks) {
		t.Fatalf("the joined conversation was not recognised: %v", marks)
	}
	fresh := ">_ OpenAI Codex (v0.172.0)\n   ~/proj\n\n  Tip: Use the desktop app.\n\n› Ask Codex to do anything\n\n  gpt · ~/proj · Standard"
	if Shows(fresh, marks) {
		t.Fatalf("a new conversation was taken for the joined one: %v", marks)
	}
	// In alternate_screen = "never" mode, old marks sitting above a newer OpenAI Codex banner (/new or restart) must not count.
	restarted := shown + "\nDisconnected. No turn is running.\nTo reconnect, run:\n  codex resume 019ab000-0000-7000-8000-00000000c0de\n\n  >_ OpenAI Codex (v0.179.0)\n     ~/proj\n\n› Ask Codex to do anything\n"
	if Shows(restarted, marks) {
		t.Fatalf("old marks above a new Codex banner were treated as active: %v", marks)
	}
	// Normal markdown table or ANSI-styled text mentioning OpenAI Codex must NOT cut off the live reply.
	withTableAndANSI := "\x1b[32m• 수정했습니다.\x1b[0m\n  go test ./... 통과\n| >_ OpenAI Codex | notes |\n› \n"
	if !Shows(withTableAndANSI, marks) {
		t.Fatalf("live reply with markdown table / ANSI escapes was falsely discarded: %v", marks)
	}
	// Right after joining, only the join command is on screen.
	var joined State
	joined.Apply(ParseLine(0, []byte(`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"text":"<user_shell_command><command>WMUX_HOME=/tmp/h /x/wmux join --code AB12-CD34</command></user_shell_command>"}]}}`)))
	if !Shows("› !WMUX_HOME=/tmp/h /x/wmux join\n  --code AB12-CD34\n  관제탑에 참여했습니다", joined.Marks()) || Shows(fresh, joined.Marks()) {
		t.Fatalf("join marks %v", joined.Marks())
	}
	// Too little to recognise is no mark at all (the check then holds the delivery).
	var short State
	short.Apply(ParseLine(0, []byte(completed("t", "OK"))))
	if len(short.Marks()) != 0 || Shows("OK", short.Marks()) {
		t.Fatalf("short marks %v", short.Marks())
	}
}

func TestReadyHoldsWhenThePaneDoesNotShowTheConversation(t *testing.T) {
	w := newWorld(t)
	w.append(started("t1", "user"), completed("t1", "테스트를 모두 고쳤습니다"))
	screen, screenErr := "• 테스트를 모두 고쳤습니다\n\n› ", error(nil)
	w.adapter.Screen = func(context.Context, providers.Target) (string, error) { return screen, screenErr }
	target := providers.Target{NativeID: thread}
	if ready, reason, _ := w.adapter.Ready(context.Background(), target); !ready {
		t.Fatalf("shown conversation not ready: %s", reason)
	}
	screen = ">_ OpenAI Codex (v0.172.0)\n\n› Ask Codex to do anything"
	if ready, reason, _ := w.adapter.Ready(context.Background(), target); ready || reason != NotShownReason {
		t.Fatalf("after /new: %v %s", ready, reason)
	}
	screenErr = errors.New("pane gone")
	if ready, reason, _ := w.adapter.Ready(context.Background(), target); ready || !strings.Contains(reason, "pane gone") {
		t.Fatalf("unreadable screen: %v %s", ready, reason)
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
	opts, err := w.adapter.ModelOptions(t.Context())
	if err != nil || len(opts) != 2 || strings.Join(opts[0].Efforts, ",") != "high" || len(opts[1].Efforts) != 0 {
		t.Fatal(opts, err)
	}
	ids, err := w.adapter.Models(context.Background())
	if err != nil || len(ids) != 2 || ids[0] != "gpt-6.1-sol" {
		t.Fatalf("models %v %v", ids, err)
	}
}

func TestStatusLineSaysLooksOnlyAtTheBottomLines(t *testing.T) {
	screen := "• 설명: Codex는 esc to interrupt로 멈춥니다\n1\n2\n3\n4\n5\n\n› Ask Codex to do anything\n  GPT · ~/p\n  ← for agents · esc to interrupt\n"
	if !statusLineSays(screen, "esc to interrupt") {
		t.Fatal("status line not read")
	}
	quoted := "• 설명: Codex는 esc to interrupt로 멈춥니다\n1\n2\n3\n4\n5\n\n› Ask Codex to do anything\n  GPT · ~/p\n  ← for agents · ? for shortcuts\n"
	if statusLineSays(quoted, "esc to interrupt") {
		t.Fatal("text in the scrolled output was taken for the status line")
	}
}

func TestApprovalShownNeedsTheQuestionAndTheFooterAtTheBottom(t *testing.T) {
	prompt := "  Would you like to run the following command?\n\n  $ wmux handoff --for ins_1 'x'\n\n› 1. Yes, proceed (y)\n" +
		"  2. Yes, and don't ask again for commands that start with `wmux handoff` (p)\n  3. No, and tell Codex what to do differently (esc)\n\n" +
		"  Press enter to confirm or esc to cancel\n"
	if !ApprovalShown(prompt) {
		t.Fatal("the command approval prompt was not seen")
	}
	if !ApprovalShown(strings.Replace(prompt, "run the following command?", "make the following edits?", 1)) {
		t.Fatal("the edit approval prompt was not seen")
	}
	for name, screen := range map[string]string{
		"working":       "• Working (3s • esc to interrupt)\n› Ask Codex to do anything\n  ← for agents · ? for shortcuts",
		"other picker":  "  Where should the new conversation run?\n› 1. Use current Git worktree\n  Press enter to confirm or esc to cancel",
		"reply prose":   "• Would you like to run the following command? I can do it next.\n\n› Ask Codex to do anything",
		"scrolled away": prompt + strings.Repeat("• later output line\n", 20) + "› Ask Codex to do anything",
	} {
		if ApprovalShown(screen) {
			t.Fatalf("%s was taken for an approval prompt", name)
		}
	}
}
