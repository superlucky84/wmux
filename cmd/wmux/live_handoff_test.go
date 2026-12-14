package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/store"
)

// TestLiveHandoffReachesAWorkingClaude approves "A hands its result to B for review" while A is mid-turn. The handoff
// must reach A during its turn (held by Claude for the next turn), A must hand its result to B itself with
// `wmux handoff`, and B must report back with `wmux report`. It calls the model several times, so it only runs with
// WMUX_LIVE_HANDOFF=1; WMUX_LIVE_CLAUDE_PROJECT names a folder Claude already trusts.
func TestLiveHandoffReachesAWorkingClaude(t *testing.T) {
	if os.Getenv("WMUX_LIVE_HANDOFF") != "1" {
		t.Skip("set WMUX_LIVE_HANDOFF=1 to run two real Claude Code CLIs (calls the model)")
	}
	project := os.Getenv("WMUX_LIVE_CLAUDE_PROJECT")
	if project == "" {
		t.Fatal("WMUX_LIVE_CLAUDE_PROJECT must name the test folder")
	}
	dir, err := os.MkdirTemp("/tmp", "wmux-lh-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	home, socket, bin := filepath.Join(dir, "home"), filepath.Join(dir, "tmux.sock"), filepath.Join(dir, "bin")
	t.Setenv(store.HomeEnv, home)
	t.Setenv("TMUX", "")
	os.MkdirAll(bin, 0o700)
	binary := filepath.Join(bin, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build wmux: %v %s", err, out)
	}
	tmux := func(args ...string) string {
		out, _ := exec.Command("tmux", append([]string{"-S", socket}, args...)...).CombinedOutput()
		return string(out)
	}
	defer tmux("kill-server")
	d := &daemon.Daemon{Home: home, Version: version, Interval: 200 * time.Millisecond, Adapters: map[string]controller.Adapter{"claude": claude.New()}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	defer func() { cancel(); <-done }()
	<-d.Ready()
	svc := d.Service()

	// Only Bash, and only the wmux commands the route needs, without asking.
	argv := []string{"env", "WMUX_HOME=" + home, "PATH=" + bin + ":" + os.Getenv("PATH"), "claude", "--safe-mode", "--effort", "low",
		"--strict-mcp-config", "--permission-mode", "default", "--tools", "Bash", "--allowedTools", "Bash(wmux handoff:*)", "Bash(wmux report:*)",
		"Bash(" + binary + " handoff:*)", "Bash(" + binary + " report:*)", "Bash(sleep:*)"}
	tmux(append([]string{"-f", "/dev/null", "new-session", "-d", "-s", "A", "-x", "150", "-y", "50", "-c", project}, argv...)...)
	tmux(append([]string{"new-session", "-d", "-s", "B", "-x", "150", "-y", "50", "-c", project}, argv...)...)
	screen := func(s string) string { return tmux("capture-pane", "-p", "-t", s+":0.0") }
	wait := func(what string, seconds int, check func() bool) {
		t.Helper()
		for i := 0; i < seconds*5; i++ {
			if check() {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("timed out: %s\n--- A\n%s\n--- B\n%s", what, screen("A"), screen("B"))
	}
	for _, s := range []string{"A", "B"} {
		wait(s+" ready", 60, func() bool { return strings.Contains(screen(s), "❯") })
	}
	time.Sleep(2 * time.Second)
	out, err := runCLI(binary, home, "tower", "create", "handoff", "--tmux-socket", socket)
	if err != nil {
		t.Fatalf("tower: %v %s", err, out)
	}
	tower := strings.Fields(out)[0]
	refs := map[string]controller.SessionRef{}
	natives := map[string]string{}
	for _, alias := range []string{"A", "B"} {
		tmux("send-keys", "-t", alias+":0.0", "-l", "!"+binary+" join --tower "+tower+" --alias "+alias)
		time.Sleep(400 * time.Millisecond)
		tmux("send-keys", "-t", alias+":0.0", "Enter")
		wait("join "+alias, 60, func() bool {
			towers, _ := svc.Towers(ctx)
			for _, tw := range towers {
				for _, s := range tw.Sessions {
					if s.Alias == alias && s.Epoch > 0 {
						refs[alias] = controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
						b, _ := svc.RecordedBinding(ctx, refs[alias])
						natives[alias] = b.NativeConversationID
						return natives[alias] != ""
					}
				}
			}
			return false
		})
	}
	status := func(alias string) string { s, _, _ := claude.New().Status(natives[alias]); return s }
	for _, alias := range []string{"A", "B"} {
		wait("idle after join "+alias, 90, func() bool { return status(alias) == "idle" })
	}
	if _, err := svc.SetSharing(ctx, tower, true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)

	// The user gives A a long task in its own CLI, then approves the route while A works.
	task := "도구 없이 답변 텍스트로만: 1부터 1200까지 숫자를 한 줄에 하나씩 쓰고 마지막 줄에 DONE-A 라고 써."
	if os.Getenv("WMUX_LIVE_HANDOFF_TOOLS") == "1" {
		// The handoff arrives while A runs shell commands, between tool calls.
		task = "셸 명령 `sleep 4`를 세 번, 각각 별도의 Bash 도구 호출로 차례대로 실행해. 세 번 모두 끝나면 마지막 줄에 DONE-A 라고 써."
	}
	evidence := map[string]any{"task_uses_tools": os.Getenv("WMUX_LIVE_HANDOFF_TOOLS") == "1"}
	tmux("send-keys", "-t", "A:0.0", "-l", task)
	tmux("send-keys", "-t", "A:0.0", "Enter")
	wait("A busy", 60, func() bool { return status("A") == "busy" })
	plan := controller.Plan{Actions: []controller.PlanAction{{Type: "send", Target: "A", When: "now",
		Body:     "지금 하던 작업(숫자 쓰기)을 마치면, 그 결과를 한 줄로 요약해 B에게 넘겨 리뷰를 받아 줘.",
		Handoffs: []controller.HandoffStep{{Target: "B", Body: "A가 넘긴 결과를 한 줄로 리뷰해 줘."}}}}}
	proposed, err := svc.Propose(ctx, tower, plan)
	if err != nil || proposed.Proposal == nil {
		t.Fatalf("propose: %v %+v", err, proposed.Problems)
	}
	ids, err := svc.ConfirmProposal(ctx, tower, proposed.Proposal.ID)
	if err != nil || len(ids) != 1 {
		t.Fatalf("confirm: %v %v", ids, err)
	}
	id := ids[0]
	db, err := sql.Open("sqlite", "file:"+filepath.Join(home, store.DatabaseName)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var attemptState, statusAtWrite string
	wait("handoff written to A", 60, func() bool {
		db.QueryRow("SELECT state FROM dispatch_attempts WHERE instruction_id = ?", id).Scan(&attemptState)
		statusAtWrite = status("A")
		return attemptState != "" && attemptState != "dispatching"
	})
	evidence["attempt_state_after_write"] = attemptState
	evidence["a_status_after_write"] = statusAtWrite
	evidence["a_done_on_screen_at_write"] = strings.Contains(screen("A"), "DONE-A")
	evidence["a_screen_at_write"] = lastLines(screen("A"), 6)

	// Between tool calls Claude folds the held message into the running turn (2026-12-14, 2.1.332) instead of
	// starting a turn for it; the agent's own `wmux handoff --for` then settles it.
	var state, handoff string
	wait("A handed off to B", 300, func() bool {
		db.QueryRow("SELECT state FROM instructions WHERE instruction_id = ?", id).Scan(&state)
		db.QueryRow("SELECT coalesce(handoff, '') FROM instructions WHERE instruction_id = ?", id).Scan(&handoff)
		var h controller.Handoff
		json.Unmarshal([]byte(handoff), &h)
		return h.Next != ""
	})
	var h controller.Handoff
	json.Unmarshal([]byte(handoff), &h)
	var bState, bBody string
	wait("B reported", 300, func() bool {
		var raw string
		db.QueryRow("SELECT state, body, coalesce(handoff, '') FROM instructions WHERE instruction_id = ?", h.Next).Scan(&bState, &bBody, &raw)
		var bh controller.Handoff
		json.Unmarshal([]byte(raw), &bh)
		evidence["b_report"] = bh.Report
		return bh.Report != ""
	})
	var receipt, reason string
	db.QueryRow("SELECT coalesce(receipt_id, ''), coalesce(reason, '') FROM dispatch_attempts WHERE instruction_id = ?", id).Scan(&receipt, &reason)
	evidence["a_receipt_kind"] = strings.SplitN(receipt, ":", 2)[0]
	evidence["a_instruction_state"] = state
	evidence["a_attempt_reason"] = reason
	evidence["b_instruction_state"] = bState
	evidence["b_body_has_a_result"] = strings.Contains(bBody, "이전 담당자의 결과")
	evidence["a_screen_tail"] = lastLines(screen("A"), 12)
	evidence["b_screen_tail"] = lastLines(screen("B"), 12)
	data, _ := json.MarshalIndent(evidence, "", "  ")
	t.Logf("%s", data)
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
	if statusAtWrite != "busy" || !(strings.HasPrefix(receipt, "claude-transcript:") || strings.HasPrefix(receipt, "agent-ack:")) {
		t.Fatalf("the handoff did not go mid-turn with a receipt: %s", data)
	}
}
