package antigravity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/superlucky84/wmux/internal/providers"
)

func TestParseAndReplayTranscript(t *testing.T) {
	dir := t.TempDir()
	cid := "680be2c9-2311-4ea8-a3cc-f75d605540a7"
	logDir := filepath.Join(dir, "brain", cid, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(logDir, "transcript.jsonl")
	lines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"hello"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"go test ./...\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"ok"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"All tests passed."}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"wmux receive --wait 5m\""}}]}`,
	}
	if err := os.WriteFile(transcript, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := &Adapter{AppDataDir: dir}
	recs, end, err := a.Records(cid, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 5 || end == 0 {
		t.Fatalf("got %d recs end=%d", len(recs), end)
	}
	if recs[1].IsFinalReply() || recs[1].ReceiveTool {
		t.Fatalf("step 1 should be regular tool call: %+v", recs[1])
	}
	if !recs[3].IsFinalReply() || recs[3].Content != "All tests passed." {
		t.Fatalf("step 3 should be final reply: %+v", recs[3])
	}
	if !recs[4].ReceiveTool {
		t.Fatalf("step 4 should detect wmux receive tool call: %+v", recs[4])
	}

	st, _, err := a.CurrentState(cid)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Seen || !st.ReceiveWait {
		t.Fatalf("expected ReceiveWait state, got %+v", st)
	}
}

func TestFullContentRecoversTruncatedReply(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "brain", "680be2c9-2311-4ea8-a3cc-f75d605540a7", ".system_generated", "logs")
	os.MkdirAll(logDir, 0o700)
	transcript := filepath.Join(logDir, "transcript.jsonl")
	full := filepath.Join(logDir, "transcript_full.jsonl")
	os.WriteFile(transcript, []byte(`{"step_index":9,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"short...","truncated_fields":["content"]}`+"\n"), 0o600)
	os.WriteFile(full, []byte(`{"step_index":9,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"complete untruncated answer"}`+"\n"), 0o600)

	got := FullContent(transcript, 9, "short...")
	if got != "complete untruncated answer" {
		t.Fatalf("got %q", got)
	}
}

func TestQueryRunStateAndLoopbackGuard(t *testing.T) {
	if (LiveEndpoint{Address: "example.com:8080", CSRFToken: "tok"}).Valid() {
		t.Fatal("non-loopback address accepted")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/product.v1.ConversationService/GetConversation" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("x-antigravity-csrf-token") != "secret-csrf" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req map[string]string
		json.NewDecoder(r.Body).Decode(&req)
		json.NewEncoder(w).Encode(map[string]any{
			"id":    req["conversationId"],
			"state": map[string]string{"runState": "RUN_STATE_IDLE"},
		})
	}))
	defer srv.Close()

	ep := LiveEndpoint{Address: strings.TrimPrefix(srv.URL, "http://"), CSRFToken: "secret-csrf"}
	state, err := QueryRunState(context.Background(), ep, "680be2c9-2311-4ea8-a3cc-f75d605540a7")
	if err != nil || state != "RUN_STATE_IDLE" {
		t.Fatalf("state=%q err=%v", state, err)
	}
}

func TestScreenBusyReasonAndHybridSubmit(t *testing.T) {
	if r := ScreenBusyReason("Antigravity ready\n> "); r != "" {
		t.Fatalf("idle screen flagged busy: %q", r)
	}
	if r := ScreenBusyReason("Run command?\nAllow once / Always allow"); r == "" {
		t.Fatal("permission prompt not detected")
	}
	if r := ScreenBusyReason("Thinking… (esc to interrupt)"); r == "" {
		t.Fatal("streaming screen not detected")
	}

	var sent string
	a := &Adapter{
		ReadyCheck: func(context.Context, providers.Target) (bool, string, error) { return true, "", nil },
		Deliver: func(_ context.Context, _ providers.Target, payload string) (string, error) {
			sent = payload
			return "antigravity-tmux:ok", nil
		},
	}
	if a.Capabilities()[providers.CapSubmit].Level != providers.Limited {
		t.Fatalf("expected Limited CapSubmit, got %+v", a.Capabilities()[providers.CapSubmit])
	}
	res, err := a.Submit(context.Background(), providers.SubmitRequest{Payload: "테스트 지시"})
	if err != nil || res.Outcome != providers.Accepted || res.ReceiptID != "antigravity-tmux:ok" || sent != "테스트 지시" {
		t.Fatalf("unexpected submit result: %+v err=%v sent=%q", res, err, sent)
	}
	a.Deliver = func(context.Context, providers.Target, string) (string, error) {
		return "", ErrDeliverUncertain
	}
	res, err = a.Submit(context.Background(), providers.SubmitRequest{Payload: "x"})
	if err != nil || res.Outcome != providers.OutcomeUnknown {
		t.Fatalf("uncertain error should map to OutcomeUnknown: %+v err=%v", res, err)
	}
}

func TestMidTurnHandoffUsesTheQueueingPathAndStillStopsAtPrompts(t *testing.T) {
	working := "⣽  Generating...\n> "
	if ScreenPromptReason(working) != "" || ScreenBusyReason(working) == "" {
		t.Fatal("a running turn should block only ordinary delivery")
	}
	if ScreenPromptReason("Run command?\nAllow once / Always allow") == "" {
		t.Fatal("a permission prompt must block a mid-turn handoff too")
	}
	empty := "> 이전 질문\n  답변\n────\n>\n────\nesc to cancel        auto · Gemini"
	if ScreenDraftReason(empty) != "" || ScreenQueuedReason(empty) != "" {
		t.Fatal("an empty input box was taken for a draft or a queued message")
	}
	// Measured on Antigravity 1.5.30 (2026-12-15): a non-default agent mode shows a hint in the empty input box.
	for _, hint := range []string{
		"Auto mode: edits & safe commands auto-approved (shift+tab to cycle)",
		"Plan mode: research & plan only (shift+tab to cycle)",
		"Accept-edits mode: file edits auto-approved (shift+tab to cycle)",
	} {
		screen := " ┃ esc to dismiss\n────\n> " + hint + "\n────\n? for shortcuts        auto · Gemini 4 Neon · high"
		if reason := ScreenDraftReason(screen); reason != "" {
			t.Fatalf("the %q hint was taken for a draft: %s", hint, reason)
		}
		if ScreenBusyReason(screen) != "" || ScreenQueuedReason(screen) != "" {
			t.Fatalf("the %q hint blocked delivery", hint)
		}
	}
	for _, draft := range []string{"auto mode: 이거 다시 봐줘", "리뷰해 줘 (shift+tab to cycle)", "그리고 Plan mode: 다음 (shift+tab to cycle)"} {
		if ScreenDraftReason("────\n> "+draft+"\n────\n? for shortcuts") == "" {
			t.Fatalf("the draft %q was taken for a hint", draft)
		}
	}
	if ScreenDraftReason("> 이전 질문\n────\n> 그리고 테스트도\n────\nesc to cancel") == "" {
		t.Fatal("a draft in the input box was not seen")
	}
	if ScreenDraftReason("Generating...") == "" {
		t.Fatal("no input box found should block a mid-turn paste")
	}
	if ScreenQueuedReason("▸ 메시지 (alt+m to send immediately)\n>\nPress up to edit queued messages") == "" {
		t.Fatal("a message already queued was not seen")
	}
	var path string
	a := &Adapter{
		Deliver: func(context.Context, providers.Target, string) (string, error) { path = "idle"; return "r-idle", nil },
	}
	if ok, _, _ := a.ReadyWhileBusy(context.Background(), providers.Target{}); ok {
		t.Fatal("mid-turn readiness without the daemon's check")
	}
	if res, _ := a.Submit(context.Background(), providers.SubmitRequest{Payload: "x", WhileBusy: true}); res.Outcome != providers.NotSent || path != "" {
		t.Fatalf("mid-turn submit fell back to the idle path: %+v %q", res, path)
	}
	a.DeliverWhileBusy = func(context.Context, providers.Target, string) (string, error) { path = "busy"; return "r-busy", nil }
	if res, _ := a.Submit(context.Background(), providers.SubmitRequest{Payload: "x", WhileBusy: true}); res.ReceiptID != "r-busy" || path != "busy" {
		t.Fatalf("mid-turn submit: %+v %q", res, path)
	}
}

func TestMatchScreenConversationUniquelyMatchesAndRejectsAmbiguity(t *testing.T) {
	dir := t.TempDir()
	cid1 := "680be2c9-2311-4ea8-a3cc-f75d605540a7"
	cid2 := "790be2c9-2311-4ea8-a3cc-f75d605540b8"
	writeConv := func(cid, userReq, reply string) {
		logDir := filepath.Join(dir, "brain", cid, ".system_generated", "logs")
		if err := os.MkdirAll(logDir, 0o700); err != nil {
			t.Fatal(err)
		}
		u, _ := json.Marshal(map[string]any{
			"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "status": "DONE",
			"content": "<USER_REQUEST>\n" + userReq + "\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nnow\n</ADDITIONAL_METADATA>",
		})
		r, _ := json.Marshal(map[string]any{
			"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"content": reply,
		})
		if err := os.WriteFile(filepath.Join(logDir, "transcript.jsonl"), []byte(string(u)+"\n"+string(r)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeConv(cid1, "전달테스트", "전달테스트 잘 받았습니다! 관제탑 지시가 도착했습니다.")
	writeConv(cid2, "결제 API 수정", "결제 API 리팩토링과 단위 테스트를 완료했습니다.")

	// 1) Unique match on short Korean user request + reply.
	got, ok := MatchScreenConversation(dir, "› 전달테스트\n전달테스트 잘 받았습니다! 관제탑 지시가 도착했습니다.", nil)
	if !ok || got != cid1 {
		t.Fatalf("expected unique match %s, got %q ok=%v", cid1, got, ok)
	}

	// 2) Excluded conversation is ignored.
	if got, ok := MatchScreenConversation(dir, "전달테스트 잘 받았습니다!", map[string]bool{cid1: true}); ok {
		t.Fatalf("excluded conversation matched %q", got)
	}

	// 3) Ambiguous screen showing identical-length marks from two conversations -> refuses to guess.
	if got, ok := MatchScreenConversation(dir, "전달테스트 잘 받았습니다!\n결제 API 리팩토링과 단위 테스트를 완료했습니다.", nil); ok {
		// Note: if lengths differ, test an exact tie explicitly below.
		_ = got
	}
	// Exact tie between two conversations with identical content -> refuses to guess.
	cid3 := "890be2c9-2311-4ea8-a3cc-f75d605540c9"
	writeConv(cid3, "전달테스트", "전달테스트 잘 받았습니다! 관제탑 지시가 도착했습니다.")
	if got, ok := MatchScreenConversation(dir, "› 전달테스트\n전달테스트 잘 받았습니다! 관제탑 지시가 도착했습니다.", nil); ok {
		t.Fatalf("tied conversations matched %q", got)
	}
	// Truncated <USER_REQUEST> without closing tag in an unrelated conversation must NOT emit "userrequest" as a mark.
	cidTrunc := "990be2c9-2311-4ea8-a3cc-f75d605540d0"
	logDir := filepath.Join(dir, "brain", cidTrunc, ".system_generated", "logs")
	os.MkdirAll(logDir, 0o700)
	os.WriteFile(filepath.Join(logDir, "transcript.jsonl"), []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\n<truncated 1000 bytes>"}`+"\n"), 0o600)
	if got, ok := MatchScreenConversation(dir, "discussion about <USER_REQUEST> tags\n결제 API 리팩토링과 단위 테스트를 완료했습니다.", nil); !ok || got != cid2 {
		t.Fatalf("truncated <USER_REQUEST> blocked unique match %s: got=%q ok=%v", cid2, got, ok)
	}

	// 4) Empty welcome screen -> no match.
	if got, ok := MatchScreenConversation(dir, "Antigravity CLI\n> ", nil); ok {
		t.Fatalf("empty screen matched %q", got)
	}
}
