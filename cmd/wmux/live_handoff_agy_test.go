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
	"github.com/superlucky84/wmux/internal/providers/antigravity"
	"github.com/superlucky84/wmux/internal/store"
)

// TestLiveHandoffReachesAWorkingAntigravity approves a handoff route for an Antigravity session while it is
// mid-turn: the step must be pasted during the turn (the TUI queues it), the turn must finish uninterrupted, and the
// queued step must start right after it. It calls the model, so it only runs with WMUX_LIVE_HANDOFF_AGY=1;
// WMUX_LIVE_AGY_PROJECT names a folder Antigravity already trusts.
func TestLiveHandoffReachesAWorkingAntigravity(t *testing.T) {
	if os.Getenv("WMUX_LIVE_HANDOFF_AGY") != "1" {
		t.Skip("set WMUX_LIVE_HANDOFF_AGY=1 to run against the real Antigravity CLI (calls the model)")
	}
	project := os.Getenv("WMUX_LIVE_AGY_PROJECT")
	if project == "" {
		t.Fatal("WMUX_LIVE_AGY_PROJECT must name a folder Antigravity already trusts")
	}
	dir, err := os.MkdirTemp("/tmp", "wmux-lha-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	home, socket := filepath.Join(dir, "home"), filepath.Join(dir, "tmux.sock")
	t.Setenv(store.HomeEnv, home)
	t.Setenv("TMUX", "")
	binary := filepath.Join(dir, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build wmux: %v %s", err, out)
	}
	tmux := func(args ...string) string {
		out, _ := exec.Command("tmux", append([]string{"-S", socket}, args...)...).CombinedOutput()
		return string(out)
	}
	defer tmux("kill-server")
	adapter := antigravity.New()
	d := &daemon.Daemon{Home: home, Version: version, Interval: 200 * time.Millisecond, Adapters: map[string]controller.Adapter{"antigravity": adapter}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	defer func() { cancel(); <-done }()
	<-d.Ready()
	svc := d.Service()

	tmux("-f", "/dev/null", "new-session", "-d", "-s", "w", "-x", "160", "-y", "50", "-c", project, "env", "WMUX_HOME="+home, "agy")
	screen := func() string { return tmux("capture-pane", "-p", "-t", "w:0.0") }
	wait := func(what string, seconds int, check func() bool) {
		t.Helper()
		for i := 0; i < seconds*5; i++ {
			if check() {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("timed out: %s\n%s", what, screen())
	}
	type_ := func(text string) {
		tmux("send-keys", "-t", "w:0.0", "-l", text)
		time.Sleep(600 * time.Millisecond)
		tmux("send-keys", "-t", "w:0.0", "Enter")
	}
	wait("agy ready", 60, func() bool { return strings.Contains(screen(), "? for shortcuts") })
	time.Sleep(2 * time.Second)
	mark := "WMUXAGYBIND" + strings.ReplaceAll(filepath.Base(dir), "-", "")
	type_("도구 없이 " + mark + " 라고만 답해.")
	wait("first reply", 120, func() bool { return strings.Count(screen(), mark) >= 2 && antigravity.ScreenBusyReason(screen()) == "" })
	time.Sleep(3 * time.Second)
	out, err := runCLI(binary, home, "tower", "create", "live", "--tmux-socket", socket)
	if err != nil {
		t.Fatalf("tower: %v %s", err, out)
	}
	tower := strings.Fields(out)[0]
	pane := strings.TrimSpace(tmux("display-message", "-p", "-t", "w:0.0", "#{pane_id}"))
	out, err = runCLI(binary, home, "session", "invite", "--tower", tower, "--pane", pane, "--alias", "A")
	if err != nil {
		t.Fatalf("invite: %v %s", err, out)
	}
	var thread string
	wait("conversation bound", 60, func() bool {
		towers, _ := svc.Towers(ctx)
		for _, tw := range towers {
			for _, s := range tw.Sessions {
				if s.Alias == "A" && s.Epoch > 0 {
					b, _ := svc.RecordedBinding(ctx, controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch})
					thread = b.NativeConversationID
					return thread != ""
				}
			}
		}
		return false
	})
	working := func() bool { st, _, err := adapter.CurrentState(thread); return err == nil && st.Working }
	// B only names the route's next step here; this test checks A's leg.
	if _, err := svc.Invite(ctx, tower, "B", "antigravity", controller.Binding{TmuxServer: socket, PaneID: "%999", PanePID: 1, PaneStarted: "none",
		NativeConversationID: "none"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetSharing(ctx, tower, true); err != nil {
		t.Fatal(err)
	}
	wait("idle after join", 90, func() bool { return !working() })
	time.Sleep(2 * time.Second)

	type_("도구나 셸 명령 없이 답변 텍스트로만: 1부터 1500까지 숫자를 한 줄에 하나씩 쓰고 마지막 줄에 DONE-A 라고 써.")
	wait("A working", 60, working)
	plan := controller.Plan{Actions: []controller.PlanAction{{Type: "send", Target: "A", When: "now",
		Body:     "지금 하던 작업을 마쳤으면, 셸 명령은 실행하지 말고 HANDOFF-SEEN 이라고만 답해.",
		Handoffs: []controller.HandoffStep{{Target: "B", Body: "리뷰"}}}}}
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
	evidence := map[string]any{}
	var attemptState, receipt string
	wait("handoff queued", 60, func() bool {
		db.QueryRow("SELECT state, coalesce(receipt_id, '') FROM dispatch_attempts WHERE instruction_id = ?", id).Scan(&attemptState, &receipt)
		return attemptState != "" && attemptState != "dispatching"
	})
	workingAfterQueue := working()
	evidence["attempt_state"] = attemptState
	evidence["receipt_kind"] = strings.SplitN(receipt, ":", 2)[0]
	evidence["a_working_after_queue"] = workingAfterQueue
	evidence["queued_marker_on_screen"] = strings.Contains(screen(), "send immediately") || strings.Contains(screen(), "queued")
	evidence["done_on_screen_at_queue"] = strings.Contains(screen(), "DONE-A")
	queuedAt := time.Now()
	wait("A's own turn completed", 300, func() bool { return strings.Contains(screen(), "DONE-A") })
	evidence["seconds_from_queue_to_done"] = time.Since(queuedAt).Seconds()
	var state string
	wait("queued handoff started", 300, func() bool {
		db.QueryRow("SELECT state FROM instructions WHERE instruction_id = ?", id).Scan(&state)
		return state == "started"
	})
	// The handoff's own text names HANDOFF-SEEN, so its place on screen shows the order of the two turns.
	s := screen()
	evidence["own_output_before_handoff_turn"] = strings.Index(s, "DONE-A") >= 0 && strings.Index(s, "DONE-A") < strings.LastIndex(s, "HANDOFF-SEEN")
	evidence["instruction_state"] = state
	evidence["screen_tail"] = lastLines(s, 10)
	data, _ := json.MarshalIndent(evidence, "", "  ")
	t.Logf("%s", data)
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
	if attemptState != "accepted" || !strings.HasPrefix(receipt, "antigravity-tmux:") || !workingAfterQueue {
		t.Fatalf("the handoff was not pasted mid-turn: %s", data)
	}
}
