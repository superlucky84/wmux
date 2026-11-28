package main

import (
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/probe"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
)

// TestLiveCodexNewConversationInTheBoundPane records what happens when the Codex TUI of a joined pane starts a new
// conversation (/new) and wmux then delivers to the joined thread. At most one model call; only with
// WMUX_LIVE_CODEX_NEW=1 in a trusted test folder (WMUX_LIVE_CODEX_PROJECT). Phase 7.
func TestLiveCodexNewConversationInTheBoundPane(t *testing.T) {
	if os.Getenv("WMUX_LIVE_CODEX_NEW") != "1" {
		t.Skip("set WMUX_LIVE_CODEX_NEW=1 (may call the model once)")
	}
	project := os.Getenv("WMUX_LIVE_CODEX_PROJECT")
	adapter := codex.New()
	adapter.Dir = project
	defer adapter.Close()
	w := newJoinWorldWith(t, func(d *daemon.Daemon) {
		d.Adapters = map[string]controller.Adapter{"codex": adapter}
		d.Interval = 200 * time.Millisecond
	})
	binary := filepath.Join(w.dir, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	pane := w.tmux("new-window", "-d", "-P", "-F", "#{pane_id}", "-c", project, "codex")
	screen := func() string {
		out, _ := exec.Command("tmux", "-S", w.socket, "capture-pane", "-p", "-t", pane).Output()
		return string(out)
	}
	wait := func(what string, seconds int, check func() bool) bool {
		t.Helper()
		for i := 0; i < seconds*5; i++ {
			if check() {
				return true
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Logf("timed out: %s\n%s", what, strings.Join(lastLines(screen(), 12), "\n"))
		return false
	}
	if !wait("codex ready", 60, func() bool { return strings.Contains(screen(), "›") }) {
		t.FailNow()
	}
	time.Sleep(2 * time.Second)
	out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", "B")
	if err != nil {
		t.Fatalf("invite: %v %s", err, out)
	}
	code := strings.Fields(out[strings.Index(out, "--code ")+len("--code "):])[0]
	w.tmux("send-keys", "-t", pane, "-l", "!"+store.HomeEnv+"="+w.home+" "+binary+" join --code "+code)
	time.Sleep(400 * time.Millisecond)
	w.tmux("send-keys", "-t", pane, "Enter")
	if !wait("paired and idle", 90, func() bool {
		s, b := w.session("B")
		return b.NativeConversationID != "" && s.Activity == controller.ActivityIdle
	}) {
		t.FailNow()
	}
	member, bound := w.session("B")
	thread := bound.NativeConversationID
	rollout, err := codex.FindRollout(codex.Home(), thread)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(rollout)
	loaded := func() bool {
		ids, err := probe.SharedLoadedThreads(t.Context())
		if err != nil {
			t.Fatalf("loaded list: %v", err)
		}
		return slices.Contains(ids, thread)
	}
	loadedBefore := loaded()
	title := func() string { return strings.TrimSpace(w.tmux("display-message", "-p", "-t", pane, "#{pane_title}")) }
	titleBefore := title()

	// The user starts a new conversation in the same pane.
	w.tmux("send-keys", "-t", pane, "-l", "/new")
	time.Sleep(600 * time.Millisecond)
	w.tmux("send-keys", "-t", pane, "Enter")
	time.Sleep(2 * time.Second)
	locationPrompt := strings.Contains(screen(), "Where should the new conversation run?")
	if locationPrompt {
		// Keep the current folder (Phase 0: confirm the selection names the current location first).
		if !strings.Contains(screen(), "current") {
			t.Fatalf("location prompt without a current-folder choice:\n%s", screen())
		}
		w.tmux("send-keys", "-t", pane, "Enter")
		time.Sleep(2 * time.Second)
	}
	sAfterNew, _ := w.session("B")
	titleAfter := title()
	t.Logf("pane title before %q after %q", titleBefore, titleAfter)
	loadedAfter, unloadedAfter := true, time.Duration(-1) // -1: still loaded when the watch ended
	for start := time.Now(); time.Since(start) < 20*time.Second; time.Sleep(500 * time.Millisecond) {
		if !loaded() {
			loadedAfter, unloadedAfter = false, time.Since(start).Round(100*time.Millisecond)
			break
		}
	}
	if os.Getenv("WMUX_LIVE_CODEX_NEW_SEND") != "1" {
		evidence := map[string]any{"codex_cli": "0.172.0", "location_prompt": locationPrompt, "activity_after_new": sAfterNew.Activity,
			"old_thread_loaded_before_new": loadedBefore, "old_thread_loaded_after_new": loadedAfter,
			"loaded_list_watched_seconds": 20, "unloaded_after": unloadedAfter.String(), "model_prompts": 0,
			"pane_title_changed_on_new": titleBefore != titleAfter, "pane_title_set_by_cli": titleBefore != "" && !strings.HasPrefix(titleBefore, "codex")}
		data, _ := json.MarshalIndent(evidence, "", "  ")
		t.Logf("%s", data)
		if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
			os.WriteFile(path, append(data, '\n'), 0o600)
		}
		return
	}

	// After DC-47 the delivery is held: the pane no longer shows the joined conversation.
	out, err = w.cli("send", "--tower", w.tower, "--to", "B", "Reply with exactly the word WMUXNEWCHECK and nothing else.")
	if err != nil {
		t.Fatalf("send: %v %s", err, out)
	}
	db, _ := sql.Open("sqlite", "file:"+filepath.Join(w.home, store.DatabaseName)+"?mode=ro")
	defer db.Close()
	attempts := func() (n int) {
		db.QueryRow("SELECT count(*) FROM dispatch_attempts").Scan(&n)
		return
	}
	var queueOut string
	held := wait("the hold reason in the queue", 30, func() bool {
		queueOut, _ = w.cli("queue", "--tower", w.tower)
		return strings.Contains(queueOut, codex.NotShownReason)
	})
	time.Sleep(3 * time.Second)
	after, _ := os.Stat(rollout)
	events, _, _ := codex.ReadFrom(rollout, before.Size())
	oldThreadTurns := 0
	for _, e := range events {
		if e.Kind == codex.TurnStarted {
			oldThreadTurns++
		}
	}
	heldAttempts := attempts()

	// The user joins again from the new conversation; a delivery then reaches the pane and is answered on screen.
	if out, err := w.cli("session", "exclude", "--tower", w.tower, "--session", member.SessionID); err != nil {
		t.Fatalf("exclude: %v %s", err, out)
	}
	out, err = w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", "B2")
	if err != nil {
		t.Fatalf("invite again: %v %s", err, out)
	}
	code = strings.Fields(out[strings.Index(out, "--code ")+len("--code "):])[0]
	w.tmux("send-keys", "-t", pane, "-l", "!"+store.HomeEnv+"="+w.home+" "+binary+" join --code "+code)
	time.Sleep(400 * time.Millisecond)
	w.tmux("send-keys", "-t", pane, "Enter")
	rejoined := wait("paired again and idle", 90, func() bool {
		s, b := w.session("B2")
		return b.NativeConversationID != "" && b.NativeConversationID != thread && s.Activity == controller.ActivityIdle
	})
	out, err = w.cli("send", "--tower", w.tower, "--to", "B2", "Reply with exactly the word WMUXNEWOK and nothing else.")
	if err != nil {
		t.Fatalf("send after rejoin: %v %s", err, out)
	}
	answered := wait("the answer in the pane", 120, func() bool { return strings.Count(screen(), "WMUXNEWOK") > 1 })
	// A second instruction after that answer: the screen now shows the reply, which the check must recognise.
	wait("idle after the answer", 60, func() bool { s, _ := w.session("B2"); return s.Activity == controller.ActivityIdle })
	if out, err := w.cli("send", "--tower", w.tower, "--to", "B2", "Reply with exactly the word WMUXSECOND and nothing else."); err != nil {
		t.Fatalf("second send: %v %s", err, out)
	}
	answeredSecond := wait("the second answer in the pane", 120, func() bool { return strings.Count(screen(), "WMUXSECOND") > 1 })
	var state, receipt string
	db.QueryRow(`SELECT i.state, coalesce(a.receipt_id, '') FROM instructions i JOIN dispatch_attempts a ON a.instruction_id = i.instruction_id
ORDER BY a.started_at DESC LIMIT 1`).Scan(&state, &receipt)
	evidence := map[string]any{"codex_cli": "0.172.0", "location_prompt": locationPrompt, "activity_after_new": sAfterNew.Activity,
		"held_with_reason": held, "attempts_while_held": heldAttempts, "old_rollout_grew_bytes": after.Size() - before.Size(),
		"old_thread_turns_started": oldThreadTurns, "rejoined_new_thread": rejoined, "after_rejoin_state": state,
		"after_rejoin_receipt_kind": strings.SplitN(receipt, ":", 2)[0], "after_rejoin_answer_on_screen": answered,
		"second_answer_on_screen": answeredSecond, "model_prompts": 2}
	data, _ := json.MarshalIndent(evidence, "", "  ")
	t.Logf("%s", data)
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
	if !held || heldAttempts != 0 || oldThreadTurns != 0 || !rejoined || !answered || !answeredSecond {
		t.Fatalf("DC-47 check failed:\n%s\n%s", data, queueOut)
	}
}
