package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/providers/fake"
)

// servedAgent is a fake agent CLI in a pane that runs wmux commands as its children.
type servedAgent struct {
	t    *testing.T
	dir  string
	n    int
	pane string
}

func (w *joinWorld) servedAgent(alias string) *servedAgent {
	w.t.Helper()
	dir := filepath.Join(w.dir, "agent-"+alias)
	os.MkdirAll(dir, 0o700)
	a := &servedAgent{t: w.t, dir: dir}
	a.pane = w.agent("codex", "WMUX_FAKE_AGENT=serve", "WMUX_AGENT_DIR="+dir)
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", a.pane, "--alias", alias); err != nil {
		w.t.Fatalf("invite %s: %v %s", alias, err, out)
	}
	return a
}

func (a *servedAgent) run(args ...string) string {
	out, _ := a.runWithStdin("", args...)
	return out
}

func (a *servedAgent) runWithStdin(stdin string, args ...string) (string, int) {
	a.t.Helper()
	a.n++
	if stdin != "" {
		if err := os.WriteFile(filepath.Join(a.dir, fmt.Sprintf("stdin-%d", a.n)), []byte(stdin), 0o600); err != nil {
			a.t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(a.dir, fmt.Sprintf("cmd-%d", a.n)), []byte(strings.Join(args, "\n")), 0o600); err != nil {
		a.t.Fatal(err)
	}
	path := filepath.Join(a.dir, fmt.Sprintf("out-%d", a.n))
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if data, err := os.ReadFile(path); err == nil {
			code := 0
			if rawCode, err := os.ReadFile(filepath.Join(a.dir, fmt.Sprintf("exit-%d", a.n))); err == nil {
				code, _ = strconv.Atoi(strings.TrimSpace(string(rawCode)))
			}
			return string(data), code
		}
	}
	a.t.Fatalf("agent command %v gave no answer", args)
	return "", -1
}

func TestAgentsTalkThroughWmuxOnlyWhileSharingIsOn(t *testing.T) {
	w := newJoinWorld(t)
	a, b := w.servedAgent("A"), w.servedAgent("B")
	if out := a.run("tell", "B", "질문"); !strings.Contains(out, "공유가 꺼져") {
		t.Fatalf("tell with sharing off: %s", out)
	}
	if out, err := w.cli("sharing", "on", "--tower", w.tower); err != nil || !strings.Contains(out, "공유를 켰습니다") {
		t.Fatalf("sharing on: %v %s", err, out)
	}
	if out := a.run("peers"); !strings.Contains(out, "B  codex") {
		t.Fatalf("peers: %s", out)
	}
	if out := a.run("tell", "B", "API 형식이 뭐야?"); !strings.Contains(out, "B에게 보냈습니다") || !strings.Contains(out, "남은 메시지 9개") {
		t.Fatalf("tell: %s", out)
	}
	if out := b.run("inbox"); !strings.Contains(out, "A에게서") || !strings.Contains(out, "API 형식이 뭐야?") || !strings.Contains(out, "wmux tell A") {
		t.Fatalf("inbox: %s", out)
	}
	if out := b.run("inbox"); !strings.Contains(out, "새 메시지가 없습니다") {
		t.Fatalf("second inbox: %s", out)
	}
	// Outside a member's agent the commands are refused.
	if _, err := w.cli("tell", "B", "밖에서"); err == nil || !strings.Contains(err.Error(), "참여한 에이전트 세션") {
		t.Fatalf("tell from outside: %v", err)
	}
	if out, err := w.cli("sharing", "limit", "1", "--tower", w.tower); err != nil {
		t.Fatalf("limit: %v %s", err, out)
	}
	if out := b.run("tell", "A", "답"); !strings.Contains(out, "멈춥니다") {
		t.Fatalf("reaching the limit: %s", out)
	}
	if out := a.run("tell", "B", "또"); !strings.Contains(out, "한도") {
		t.Fatalf("past the limit: %s", out)
	}
	w.cli("sharing", "reset", "--tower", w.tower)
	w.cli("automation", "pause", "--tower", w.tower)
	if out := a.run("tell", "B", "멈춤 중"); !strings.Contains(out, "일시정지") {
		t.Fatalf("tell while paused: %s", out)
	}
	w.cli("automation", "resume", "--tower", w.tower)
	if out := a.run("tell", "B", "다시"); !strings.Contains(out, "보냈습니다") {
		t.Fatalf("after reset and resume: %s", out)
	}
	// B's "답" to A was never taken, and "다시" waits for B: both are cancelled.
	if out, err := w.cli("sharing", "off", "--tower", w.tower); err != nil || !strings.Contains(out, "2개를 취소했습니다") {
		t.Fatalf("sharing off: %v %s", err, out)
	}
}

func TestHandoffAndReportThroughAgentCLI(t *testing.T) {
	w := newJoinWorld(t)
	a, b := w.servedAgent("A"), w.servedAgent("B")
	if out := a.run("handoff", "B", "검토"); !strings.Contains(out, "공유가 꺼져") {
		t.Fatal(out)
	}
	if out, err := w.cli("sharing", "on", "--tower", w.tower); err != nil {
		t.Fatal(out, err)
	}
	if out := a.run("handoff", "B", "구현 결과를 검토해 주세요"); !strings.Contains(out, "인계를 등록") {
		t.Fatal(out)
	}
	msg := b.run("inbox")
	_, tail, ok := strings.Cut(msg, "wmux report --for ")
	if !ok || !strings.Contains(msg, "구현 결과를 검토") {
		t.Fatal(msg)
	}
	id := strings.Fields(tail)[0]
	if out := b.run("report", "--for", id, "검토 완료"); !strings.Contains(out, "보고했습니다") {
		t.Fatal(out)
	}
	if out, err := w.cli("queue", "--tower", w.tower); err != nil || !strings.Contains(out, "최종 보고 · 검토 완료") {
		t.Fatal(out, err)
	}
}

func TestAgentStructuredIOValidation(t *testing.T) {
	dir := t.TempDir()
	missingFile := filepath.Join(dir, "missing.md")
	emptyFile := filepath.Join(dir, "empty.md")
	os.WriteFile(emptyFile, []byte("   \n\t "), 0o600)
	oversizeFile := filepath.Join(dir, "big.md")
	os.WriteFile(oversizeFile, bytes.Repeat([]byte("a"), controller.MaxPlanBody+10), 0o600)

	cases := []struct {
		name     string
		args     []string
		stdin    string
		wantCode string
	}{
		{name: "peers unknown flag", args: []string{"peers", "--bogus", "--json"}, wantCode: "invalid_args"},
		{name: "inbox positional arg", args: []string{"inbox", "extra", "--json"}, wantCode: "invalid_args"},
		{name: "tell missing args", args: []string{"tell", "--json"}, wantCode: "invalid_args"},
		{name: "tell rejects --for", args: []string{"tell", "--for", "ins_1", "hi", "--json"}, wantCode: "invalid_args"},
		{name: "stdin and body-file mutually exclusive", args: []string{"tell", "B", "--stdin", "--body-file", emptyFile, "--json"}, stdin: "hi", wantCode: "invalid_args"},
		{name: "stdin with positional body", args: []string{"tell", "B", "--stdin", "extra", "--json"}, stdin: "hi", wantCode: "invalid_args"},
		{name: "body-file missing value", args: []string{"handoff", "--for", "ins_1", "--json", "--body-file"}, wantCode: "invalid_args"},
		{name: "body-file rejects adjacent json flag", args: []string{"tell", "B", "--body-file", "--json"}, wantCode: "invalid_args"},
		{name: "body-file rejects adjacent stdin flag", args: []string{"tell", "B", "--body-file", "--stdin", "--json"}, wantCode: "invalid_args"},
		{name: "for missing value", args: []string{"report", "--json", "--for"}, wantCode: "invalid_args"},
		{name: "for rejects adjacent stdin flag", args: []string{"report", "--for", "--stdin", "--json"}, stdin: "ok", wantCode: "invalid_args"},
		{name: "for rejects adjacent json flag", args: []string{"handoff", "--for", "--json", "--stdin"}, stdin: "ok", wantCode: "invalid_args"},
		{name: "for equals flag-like value", args: []string{"report", "--for=--stdin", "--stdin", "--json"}, stdin: "ok", wantCode: "invalid_args"},
		{name: "empty stdin", args: []string{"tell", "B", "--stdin", "--json"}, stdin: "  \n ", wantCode: "empty_body"},
		{name: "empty body-file", args: []string{"handoff", "B", "--body-file", emptyFile, "--json"}, wantCode: "empty_body"},
		{name: "missing body-file", args: []string{"report", "--for", "ins_1", "--body-file", missingFile, "--json"}, wantCode: "body_file_error"},
		{name: "directory body-file", args: []string{"report", "--for", "ins_1", "--body-file", dir, "--json"}, wantCode: "body_file_error"},
		{name: "oversize stdin", args: []string{"tell", "B", "--stdin", "--json"}, stdin: strings.Repeat("x", controller.MaxPlanBody+1), wantCode: "body_too_large"},
		{name: "oversize body-file", args: []string{"handoff", "--for", "ins_1", "--body-file", oversizeFile, "--json"}, wantCode: "body_too_large"},
		{name: "unknown long flag", args: []string{"handoff", "--for", "ins_1", "--unknown", "ok", "--json"}, wantCode: "invalid_args"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := runWithIO(tc.args, strings.NewReader(tc.stdin), &out)
			if err == nil {
				t.Fatalf("expected error, got nil (out=%s)", out.String())
			}
			if !isReportedError(err) {
				t.Fatalf("expected reportedError for --json failure, got %T: %v", err, err)
			}
			var got agentErrorOutput
			if jErr := json.Unmarshal(out.Bytes(), &got); jErr != nil {
				t.Fatalf("stdout is not valid JSON: %v\nraw: %s", jErr, out.String())
			}
			if got.OK || got.Code != tc.wantCode || got.Reason == "" || got.SuggestedAction == "" || got.PendingIDs == nil {
				t.Fatalf("unexpected JSON error payload: %+v", got)
			}
		})
	}

	// Markdown bullets starting with "-" and "--" terminator are accepted as body text, not unknown flags.
	parsed, err := parseMessageArgs("handoff", []string{"--for", "ins_1", "- fixed bug\n- added tests"})
	if err != nil || parsed.forID != "ins_1" || len(parsed.bodyParts) != 1 || parsed.bodyParts[0] != "- fixed bug\n- added tests" {
		t.Fatalf("markdown bullet body: %+v %v", parsed, err)
	}
	parsed, err = parseMessageArgs("tell", []string{"B", "--", "--literal-flag", "text"})
	if err != nil || parsed.to != "B" || strings.Join(parsed.bodyParts, " ") != "--literal-flag text" {
		t.Fatalf("terminator body: %+v %v", parsed, err)
	}
	// Equals-syntax flags (--for=..., --body-file=...) and --help alongside --json work cleanly.
	parsed, err = parseMessageArgs("report", []string{"--for=ins_42", "--body-file=" + emptyFile, "--json"})
	if err != nil || parsed.forID != "ins_42" || parsed.bodyFile != emptyFile || !parsed.asJSON {
		t.Fatalf("equals-syntax flags: %+v %v", parsed, err)
	}
	var helpBuf bytes.Buffer
	if err := runWithIO([]string{"tell", "--help", "--json"}, strings.NewReader(""), &helpBuf); err != nil || !strings.Contains(helpBuf.String(), "--body-file") {
		t.Fatalf("tell --help --json: err=%v out=%s", err, helpBuf.String())
	}
	// Daemon unavailable returns structured daemon_unavailable JSON (short path under /tmp for macOS sun_path limit).
	noDaemonDir, err := os.MkdirTemp("/tmp", "wmux-nod-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(noDaemonDir) })
	t.Setenv("WMUX_HOME", noDaemonDir)
	var noDaemonBuf bytes.Buffer
	err = runWithIO([]string{"peers", "--json"}, strings.NewReader(""), &noDaemonBuf)
	if err == nil || !isReportedError(err) {
		t.Fatalf("daemon_unavailable: err=%v out=%s", err, noDaemonBuf.String())
	}
	var noDaemonOut agentErrorOutput
	if jErr := json.Unmarshal(noDaemonBuf.Bytes(), &noDaemonOut); jErr != nil || noDaemonOut.Code != "daemon_unavailable" || noDaemonOut.SuggestedAction == "" {
		t.Fatalf("daemon_unavailable JSON: %v %+v (%s)", jErr, noDaemonOut, noDaemonBuf.String())
	}
}

func TestAgentStructuredIOEndToEnd(t *testing.T) {
	w := newJoinWorld(t)
	a, b := w.servedAgent("A"), w.servedAgent("B")

	// 1. Structured error when sharing is disabled (exit 1, clean JSON).
	out, code := a.runWithStdin("질문", "tell", "B", "--stdin", "--json")
	if code != 1 {
		t.Fatalf("sharing off exit=%d out=%s", code, out)
	}
	var errPayload agentErrorOutput
	if err := json.Unmarshal([]byte(out), &errPayload); err != nil {
		t.Fatalf("invalid JSON on sharing_disabled: %v\n%s", err, out)
	}
	if errPayload.OK || errPayload.Code != "sharing_disabled" || errPayload.SuggestedAction == "" || errPayload.PendingIDs == nil {
		t.Fatalf("unexpected sharing_disabled payload: %+v", errPayload)
	}

	// 2. Outside agent session returns structured not_member JSON.
	var outsideBuf bytes.Buffer
	err := runWithIO([]string{"peers", "--json"}, strings.NewReader(""), &outsideBuf)
	if err == nil || !isReportedError(err) {
		t.Fatalf("outside peers: err=%v out=%s", err, outsideBuf.String())
	}
	if err := json.Unmarshal(outsideBuf.Bytes(), &errPayload); err != nil || errPayload.Code != "not_member" || errPayload.SuggestedAction == "" {
		t.Fatalf("outside peers JSON: %v %+v (%s)", err, errPayload, outsideBuf.String())
	}

	// Enable sharing.
	if out, err := w.cli("sharing", "on", "--tower", w.tower); err != nil {
		t.Fatalf("sharing on: %v %s", err, out)
	}

	// 3. peers --json returns structured array.
	out, code = a.runWithStdin("", "peers", "--json")
	if code != 0 {
		t.Fatalf("peers --json exit=%d out=%s", code, out)
	}
	var peersOut agentPeersOutput
	if err := json.Unmarshal([]byte(out), &peersOut); err != nil || !peersOut.OK || len(peersOut.Peers) != 1 || peersOut.Peers[0].Alias != "B" {
		t.Fatalf("peers --json: err=%v parsed=%+v raw=%s", err, peersOut, out)
	}

	// 4. tell --stdin --json preserves multi-line markdown, quotes, backticks, and $variables.
	richBody := "### 변경 요약\n- `cmd/wmux/sharing.go` 수정\n- 인용: \"double\" & 'single' & $HOME\n\n```go\nfmt.Println(\"ok\")\n```"
	out, code = a.runWithStdin(richBody+"\n", "tell", "--json", "B", "--stdin")
	if code != 0 {
		t.Fatalf("tell --stdin --json exit=%d out=%s", code, out)
	}
	var tellOut agentMessageOutput
	if err := json.Unmarshal([]byte(out), &tellOut); err != nil {
		t.Fatalf("tell JSON: %v\n%s", err, out)
	}
	if !tellOut.OK || tellOut.Command != "tell" || tellOut.To != "B" || tellOut.InstructionID == "" || tellOut.RemainingMessages == nil || *tellOut.RemainingMessages != 9 || tellOut.Stopped == nil || *tellOut.Stopped {
		t.Fatalf("unexpected tell JSON: %+v", tellOut)
	}

	// 5. inbox --json receives the verbatim multi-line body, then returns empty array [] (never null).
	out, code = b.runWithStdin("", "inbox", "--json")
	if code != 0 {
		t.Fatalf("inbox --json exit=%d out=%s", code, out)
	}
	var inboxOut agentInboxOutput
	if err := json.Unmarshal([]byte(out), &inboxOut); err != nil || !inboxOut.OK || len(inboxOut.Messages) != 1 {
		t.Fatalf("inbox JSON: %v %+v raw=%s", err, inboxOut, out)
	}
	if inboxOut.Messages[0].From != "A" || !strings.Contains(inboxOut.Messages[0].Body, richBody) {
		t.Fatalf("inbox body did not preserve multiline payload:\ngot:  %q\nwant substring: %q", inboxOut.Messages[0].Body, richBody)
	}
	out, code = b.runWithStdin("", "inbox", "--json")
	if code != 0 || !strings.Contains(out, `"messages": []`) {
		t.Fatalf("empty inbox --json should serialize [] not null: code=%d out=%s", code, out)
	}

	// 6. handoff --body-file --json -> inbox --json -> self-repairable errors -> report --stdin --json.
	handoffFile := filepath.Join(w.dir, "handoff.md")
	handoffBody := "1단계 완료:\n- 파일: `sharing.go`\n- 검증: 'go test' 통과"
	if err := os.WriteFile(handoffFile, []byte(handoffBody), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = a.runWithStdin("", "handoff", "B", "--body-file", handoffFile, "--json")
	if code != 0 {
		t.Fatalf("handoff --body-file --json exit=%d out=%s", code, out)
	}
	var handoffOut agentMessageOutput
	if err := json.Unmarshal([]byte(out), &handoffOut); err != nil || !handoffOut.OK || handoffOut.Command != "handoff" || handoffOut.To != "B" || handoffOut.InstructionID == "" {
		t.Fatalf("handoff JSON: %v %+v raw=%s", err, handoffOut, out)
	}

	// B picks up the handoff via inbox --json.
	out, code = b.runWithStdin("", "inbox", "--json")
	if code != 0 {
		t.Fatalf("b inbox exit=%d out=%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &inboxOut); err != nil || len(inboxOut.Messages) != 1 || !strings.Contains(inboxOut.Messages[0].Body, handoffBody) {
		t.Fatalf("b inbox: %v %+v raw=%s", err, inboxOut, out)
	}
	insID := inboxOut.Messages[0].InstructionID

	// 6a. B forgets --for on report --stdin --json -> gets missing_instruction_id + pending_ids + suggested_action.
	out, code = b.runWithStdin("검토 결과", "report", "--stdin", "--json")
	if code != 1 {
		t.Fatalf("missing --for exit=%d out=%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &errPayload); err != nil {
		t.Fatalf("missing --for JSON: %v\n%s", err, out)
	}
	if errPayload.Code != "missing_instruction_id" || len(errPayload.PendingIDs) != 1 || errPayload.PendingIDs[0] != insID || !strings.Contains(errPayload.SuggestedAction, "wmux report --for "+insID) {
		t.Fatalf("missing --for payload: %+v", errPayload)
	}

	// 6b. B calls handoff --for instead of report --for -> gets wrong_command + pending_ids + suggested_action.
	out, code = b.runWithStdin("검토 결과", "handoff", "--for", insID, "--stdin", "--json")
	if code != 1 {
		t.Fatalf("wrong_command exit=%d out=%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &errPayload); err != nil {
		t.Fatalf("wrong_command JSON: %v\n%s", err, out)
	}
	if errPayload.Code != "wrong_command" || len(errPayload.PendingIDs) != 1 || errPayload.PendingIDs[0] != insID || !strings.Contains(errPayload.SuggestedAction, "wmux report --for "+insID) {
		t.Fatalf("wrong_command payload: %+v", errPayload)
	}

	// 6c. B passes typo ID -> gets instruction_not_found + pending_ids.
	out, code = b.runWithStdin("검토 결과", "report", "--for", "ins_does_not_exist", "--stdin", "--json")
	if code != 1 {
		t.Fatalf("instruction_not_found exit=%d out=%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &errPayload); err != nil {
		t.Fatalf("instruction_not_found JSON: %v\n%s", err, out)
	}
	if errPayload.Code != "instruction_not_found" || len(errPayload.PendingIDs) != 1 || errPayload.PendingIDs[0] != insID {
		t.Fatalf("instruction_not_found payload: %+v", errPayload)
	}

	// 6d. B self-recovers and reports using --stdin --json with multi-line report.
	reportBody := "최종 보고:\n- 구현 검증 완료\n- 회귀 없음"
	out, code = b.runWithStdin(reportBody, "report", "--for", insID, "--stdin", "--json")
	if code != 0 {
		t.Fatalf("report --stdin --json exit=%d out=%s", code, out)
	}
	var reportOut agentMessageOutput
	if err := json.Unmarshal([]byte(out), &reportOut); err != nil {
		t.Fatalf("report JSON: %v\n%s", err, out)
	}
	if !reportOut.OK || reportOut.Command != "report" || reportOut.ForInstructionID != insID || reportOut.InstructionID != insID || reportOut.RemainingMessages != nil {
		t.Fatalf("unexpected report JSON: %+v", reportOut)
	}

	// 6e. Duplicate report returns already_completed.
	out, code = b.runWithStdin("중복 보고", "report", "--for", insID, "--stdin", "--json")
	if code != 1 {
		t.Fatalf("already_completed exit=%d out=%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &errPayload); err != nil || errPayload.Code != "already_completed" {
		t.Fatalf("already_completed payload: err=%v %+v raw=%s", err, errPayload, out)
	}

	// Verify full multiline report is recorded in queue.
	if qOut, err := w.cli("queue", "--tower", w.tower); err != nil || !strings.Contains(qOut, "최종 보고 · "+reportBody) {
		t.Fatalf("queue output missing report: err=%v out=%s", err, qOut)
	}

	// 7. Structured JSON errors for automation_paused and conversation_limit.
	if out, err := w.cli("automation", "pause", "--tower", w.tower); err != nil {
		t.Fatalf("pause: %v %s", err, out)
	}
	out, code = a.runWithStdin("일시정지 중", "tell", "B", "--stdin", "--json")
	if code != 1 {
		t.Fatalf("paused exit=%d out=%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &errPayload); err != nil || errPayload.Code != "automation_paused" || errPayload.SuggestedAction == "" {
		t.Fatalf("automation_paused JSON: %v %+v (%s)", err, errPayload, out)
	}
	if out, err := w.cli("automation", "resume", "--tower", w.tower); err != nil {
		t.Fatalf("resume: %v %s", err, out)
	}
	if out, err := w.cli("sharing", "limit", "1", "--tower", w.tower); err != nil {
		t.Fatalf("limit: %v %s", err, out)
	}
	// A<->B already exchanged messages, so limit=1 triggers conversation_limit immediately.
	out, code = a.runWithStdin("한도 초과", "tell", "B", "--stdin", "--json")
	if code != 1 {
		t.Fatalf("limit exit=%d out=%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &errPayload); err != nil || errPayload.Code != "conversation_limit" || errPayload.SuggestedAction == "" {
		t.Fatalf("conversation_limit JSON: %v %+v (%s)", err, errPayload, out)
	}
}

func (w *joinWorld) pairedServedAgent(alias, threadID string) *servedAgent {
	w.t.Helper()
	dir := filepath.Join(w.dir, "agent-"+alias)
	os.MkdirAll(dir, 0o700)
	a := &servedAgent{t: w.t, dir: dir}
	a.pane = w.agent("codex", "WMUX_FAKE_AGENT=serve", "WMUX_AGENT_DIR="+dir, "CODEX_THREAD_ID="+threadID)
	out, code := a.runWithStdin("", "join", "--tower", w.tower, "--alias", alias)
	if code != 0 || !strings.Contains(out, "참여했습니다") {
		w.t.Fatalf("join %s: code=%d out=%s", alias, code, out)
	}
	return a
}

func TestAgentApprovedChainHandoffStructuredIO(t *testing.T) {
	provider := fake.New()
	w := newJoinWorldWith(t, func(d *daemon.Daemon) {
		d.Adapters = map[string]controller.Adapter{"codex": provider}
	})
	a := w.pairedServedAgent("A", "019a0000-0000-7000-8000-000000000001")
	b := w.pairedServedAgent("B", "019a0000-0000-7000-8000-000000000002")
	c := w.pairedServedAgent("C", "019a0000-0000-7000-8000-000000000003")
	if out, err := w.cli("sharing", "on", "--tower", w.tower); err != nil {
		t.Fatalf("sharing on: %v %s", err, out)
	}
	svc := w.d.Service()
	towers, err := svc.Towers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, tw := range towers {
		if tw.ID != w.tower {
			continue
		}
		for _, s := range tw.Sessions {
			ref := controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
			if _, err := svc.RecordObservation(t.Context(), w.tower, controller.Observation{
				Ref:           ref,
				SourceEventID: "idle-" + s.Alias,
				Activity:      controller.ActivityIdle,
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	plan := controller.Plan{Actions: []controller.PlanAction{{
		Type:     "send",
		Target:   "A",
		Body:     "1단계 구현",
		When:     "now",
		Handoffs: []controller.HandoffStep{{Target: "B", Body: "2단계 검토"}, {Target: "C", Body: "3단계 정리"}},
	}}}
	outcome, err := svc.Propose(t.Context(), w.tower, plan)
	if err != nil || outcome.Proposal == nil {
		t.Fatalf("propose: %+v %v", outcome, err)
	}
	chainIDs, err := svc.ConfirmProposal(t.Context(), w.tower, outcome.Proposal.ID)
	if err != nil || len(chainIDs) != 1 {
		t.Fatalf("confirm: %v %v", chainIDs, err)
	}
	waitAccepted := func(id string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			q, err := svc.Queue(t.Context(), w.tower, "")
			if err != nil {
				t.Fatal(err)
			}
			for _, in := range q {
				if in.ID == id && in.State == "accepted" {
					return
				}
			}
		}
		t.Fatalf("instruction %s was not accepted in time", id)
	}
	waitAccepted(chainIDs[0])

	// A hands off to B via --for=<id> --stdin --json.
	out, code := a.runWithStdin("A 구현 결과\n- 테스트 통과", "handoff", "--for="+chainIDs[0], "--stdin", "--json")
	if code != 0 {
		t.Fatalf("A handoff exit=%d out=%s", code, out)
	}
	var handoffA agentMessageOutput
	if err := json.Unmarshal([]byte(out), &handoffA); err != nil {
		t.Fatalf("A handoff JSON: %v\n%s", err, out)
	}
	if !handoffA.OK || handoffA.Command != "handoff" || handoffA.ForInstructionID != chainIDs[0] || handoffA.To != "B" ||
		handoffA.InstructionID == "" || handoffA.RemainingMessages == nil || *handoffA.RemainingMessages != 9 || handoffA.Stopped == nil || *handoffA.Stopped {
		t.Fatalf("unexpected A handoff JSON: %+v", handoffA)
	}

	// Dispatcher delivers B's step; B hands off to C via --for --stdin --json.
	waitAccepted(handoffA.InstructionID)
	out, code = b.runWithStdin("B 리뷰 완료", "handoff", "--for", handoffA.InstructionID, "--stdin", "--json")
	if code != 0 {
		t.Fatalf("B handoff exit=%d out=%s", code, out)
	}
	var handoffB agentMessageOutput
	if err := json.Unmarshal([]byte(out), &handoffB); err != nil {
		t.Fatalf("B handoff JSON: %v\n%s", err, out)
	}
	if !handoffB.OK || handoffB.ForInstructionID != handoffA.InstructionID || handoffB.To != "C" || handoffB.InstructionID == "" {
		t.Fatalf("unexpected B handoff JSON: %+v", handoffB)
	}

	// Dispatcher delivers C's step; C submits final report via --for --stdin --json.
	waitAccepted(handoffB.InstructionID)
	out, code = c.runWithStdin("C 문서 정리 완료", "report", "--for", handoffB.InstructionID, "--stdin", "--json")
	if code != 0 {
		t.Fatalf("C report exit=%d out=%s", code, out)
	}
	var reportC agentMessageOutput
	if err := json.Unmarshal([]byte(out), &reportC); err != nil {
		t.Fatalf("C report JSON: %v\n%s", err, out)
	}
	if !reportC.OK || reportC.Command != "report" || reportC.ForInstructionID != handoffB.InstructionID || reportC.InstructionID != handoffB.InstructionID {
		t.Fatalf("unexpected C report JSON: %+v", reportC)
	}
}
