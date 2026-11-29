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
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
)

// TestLiveFirstVersionScenario uses the three services in one tower the way Phase 8 asks: two Codex TUIs (A, B), a
// Claude Code session (C) and an Antigravity pane (G) in an owned tmux server. It goes through a direct instruction,
// a rule after A's response to B that waits while the tower is paused and goes on resume, a relay of A's reply to C,
// a rule to Claude that waits for "send now" (DC-48), an Antigravity instruction refused with the way there, and a
// daemon restart that pauses the tower and sends nothing again. About six model calls; only with WMUX_LIVE_SCENARIO=1 and both test folders set.
func TestLiveFirstVersionScenario(t *testing.T) {
	if os.Getenv("WMUX_LIVE_SCENARIO") != "1" {
		t.Skip("set WMUX_LIVE_SCENARIO=1 (calls the models about six times)")
	}
	codexProject, claudeProject := os.Getenv("WMUX_LIVE_CODEX_PROJECT"), os.Getenv("WMUX_LIVE_CLAUDE_PROJECT")
	if codexProject == "" || claudeProject == "" {
		t.Fatal("WMUX_LIVE_CODEX_PROJECT and WMUX_LIVE_CLAUDE_PROJECT must name trusted test folders")
	}
	codexAdapter := codex.New()
	codexAdapter.Dir = codexProject
	defer codexAdapter.Close()
	adapters := map[string]controller.Adapter{"codex": codexAdapter, "claude": claude.New(), "antigravity": antigravity.New()}
	w := newJoinWorldWith(t, func(d *daemon.Daemon) {
		d.Adapters = adapters
		d.Interval = 200 * time.Millisecond
		d.ClaudeRoot = ""
	})
	binary := filepath.Join(w.dir, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	screen := func(pane string) string {
		out, _ := exec.Command("tmux", "-S", w.socket, "capture-pane", "-p", "-J", "-t", pane).Output()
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
		t.Logf("timed out: %s", what)
		return false
	}
	must := func(ok bool, what string) {
		t.Helper()
		if !ok {
			t.Fatalf("scenario stopped at: %s", what)
		}
	}
	ctx := context.Background()
	svc := func() *controller.Service { return w.d.Service() }
	idle := func(alias string) bool { s, _ := w.session(alias); return s.Activity == controller.ActivityIdle }
	pairCodex := func(alias string) string {
		pane := w.tmux("new-window", "-d", "-P", "-F", "#{pane_id}", "-c", codexProject, "codex")
		pane = strings.TrimSpace(pane)
		must(wait(alias+" codex ready", 60, func() bool { return strings.Contains(screen(pane), "›") }), alias+" codex ready")
		time.Sleep(2 * time.Second)
		out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", alias)
		if err != nil {
			t.Fatalf("invite %s: %v %s", alias, err, out)
		}
		code := strings.Fields(out[strings.Index(out, "--code ")+len("--code "):])[0]
		w.tmux("send-keys", "-t", pane, "-l", "!"+store.HomeEnv+"="+w.home+" "+binary+" join --code "+code)
		time.Sleep(400 * time.Millisecond)
		w.tmux("send-keys", "-t", pane, "Enter")
		must(wait(alias+" paired", 90, func() bool { _, b := w.session(alias); return b.NativeConversationID != "" && idle(alias) }), alias+" paired")
		return pane
	}
	paneA := pairCodex("A")
	paneB := pairCodex("B")
	paneC := strings.TrimSpace(w.tmux("new-window", "-d", "-P", "-F", "#{pane_id}", "-c", claudeProject, "claude", "--name", "wmux-scenario",
		"--safe-mode", "--tools", "", "--effort", "low", "--strict-mcp-config"))
	must(wait("claude ready", 60, func() bool { return strings.Contains(screen(paneC), "❯") }), "claude ready")
	time.Sleep(2 * time.Second)
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", paneC, "--alias", "C"); err != nil {
		t.Fatalf("invite C: %v %s", err, out)
	}
	paneG := strings.TrimSpace(w.tmux("new-window", "-d", "-P", "-F", "#{pane_id}", "-c", codexProject, "agy"))
	time.Sleep(6 * time.Second)
	outG, errG := w.cli("session", "invite", "--tower", w.tower, "--pane", paneG, "--alias", "G")
	evidence := map[string]any{"codex_cli": "0.172.0", "claude_cli": "2.1.326", "antigravity_invite_ok": errG == nil}
	if errG != nil {
		evidence["antigravity_invite_refusal"] = strings.TrimSpace(outG)
	}
	reply := func(alias, token string) bool {
		s, _ := w.session(alias)
		replies, _ := svc().RecentReplies(ctx, w.tower, s.SessionID, 3)
		for _, r := range replies {
			if strings.Contains(r.Content, token) {
				return true
			}
		}
		return false
	}

	// 1. A direct instruction to A, answered in A's pane.
	if out, err := w.cli("send", "--tower", w.tower, "--to", "A", "Reply with exactly the word ALPHAONE and nothing else."); err != nil {
		t.Fatalf("send A: %v %s", err, out)
	}
	evidence["direct_A_answered"] = wait("A answers", 120, func() bool { return reply("A", "ALPHAONE") && strings.Count(screen(paneA), "ALPHAONE") > 1 })
	must(evidence["direct_A_answered"].(bool) && wait("A idle", 60, func() bool { return idle("A") }), "direct to A")

	// 2. A second instruction to A; while A works, a rule sends to B after A's response. The tower is paused before
	// the response, so the rule waits; resuming sends it, with A's reply as material.
	if out, err := w.cli("send", "--tower", w.tower, "--to", "A", "Count from one to five in words, then reply with the word ALPHATWO."); err != nil {
		t.Fatalf("send A again: %v %s", err, out)
	}
	must(wait("A working", 60, func() bool { s, _ := w.session("A"); return s.Activity == controller.ActivityWorking }), "A working")
	if out, err := w.cli("send", "--tower", w.tower, "--to", "B", "--when", "response", "--after", "A",
		"Reply with exactly the word BRAVOTWO and nothing else."); err != nil {
		t.Fatalf("rule: %v %s", err, out)
	}
	if out, err := w.cli("automation", "pause", "--tower", w.tower); err != nil {
		t.Fatalf("pause: %v %s", err, out)
	}
	must(wait("A answers again", 180, func() bool { return reply("A", "ALPHATWO") }), "A second answer")
	time.Sleep(3 * time.Second)
	queueWhilePaused, _ := w.cli("queue", "--tower", w.tower, "--to", "B")
	evidence["rule_held_while_paused"] = !reply("B", "BRAVOTWO") && !strings.Contains(screen(paneB), "BRAVOTWO\n")
	if out, err := w.cli("automation", "resume", "--tower", w.tower); err != nil {
		t.Fatalf("resume: %v %s", err, out)
	}
	evidence["rule_sent_after_resume"] = wait("B answers", 180, func() bool { return reply("B", "BRAVOTWO") && strings.Count(screen(paneB), "BRAVOTWO") > 1 })

	// 3. Relay A's latest reply to Claude C (a limited path carries what the user sends now).
	s, _ := w.session("A")
	replies, _ := svc().RecentReplies(ctx, w.tower, s.SessionID, 1)
	must(len(replies) == 1, "A's reply for the relay")
	sc, _ := w.session("C")
	if _, err := svc().Register(ctx, w.tower, controller.InstructionRequest{Origin: controller.OriginUserRelay,
		Target: controller.SessionRef{SessionID: sc.SessionID, Epoch: sc.Epoch}, Condition: controller.Immediate,
		MaterialReplyID: replies[0].ReplyID, Body: "Reply with exactly the word CHARLIE and nothing else."}); err != nil {
		t.Fatalf("relay: %v", err)
	}
	evidence["relay_C_answered"] = wait("C answers", 180, func() bool { return reply("C", "CHARLIE") })

	// 3b. DC-48: a rule after A's response to Claude C (a limited path) waits for the user's "send now", then goes.
	if out, err := w.cli("send", "--tower", w.tower, "--to", "A", "Count from one to three in words, then reply with the word ALPHATHREE."); err != nil {
		t.Fatalf("send A third: %v %s", err, out)
	}
	must(wait("A working again", 60, func() bool { s, _ := w.session("A"); return s.Activity == controller.ActivityWorking }), "A working again")
	ruleOut, err := w.cli("send", "--tower", w.tower, "--to", "C", "--when", "response", "--after", "A", "Reply with exactly the word CHARLIETWO and nothing else.")
	if err != nil {
		t.Fatalf("rule to C: %v %s", err, ruleOut)
	}
	ruleID := strings.Fields(strings.TrimPrefix(strings.TrimSpace(ruleOut), "등록했습니다: "))[0]
	must(wait("A answers the third", 180, func() bool { return reply("A", "ALPHATHREE") }), "A third answer")
	var queueC string
	evidence["claude_rule_asks_to_confirm"] = wait("C asks", 30, func() bool {
		queueC, _ = w.cli("queue", "--tower", w.tower, "--to", "C")
		return strings.Contains(queueC, controller.ConfirmReason)
	})
	time.Sleep(3 * time.Second)
	evidence["claude_rule_held_until_confirmed"] = !reply("C", "CHARLIETWO")
	if out, err := w.cli("queue", "--tower", w.tower, "--now", ruleID); err != nil {
		t.Fatalf("send now: %v %s", err, out)
	}
	evidence["claude_rule_sent_after_confirm"] = wait("C answers the rule", 180, func() bool { return reply("C", "CHARLIETWO") })

	// 4. Antigravity: what the user sends is refused with the way there, and nothing waits in its queue (DC-48).
	if errG == nil {
		_, sendErr := w.cli("send", "--tower", w.tower, "--to", "G", "이 지시는 보내지지 않아야 합니다")
		qG, _ := w.cli("queue", "--tower", w.tower, "--to", "G")
		evidence["antigravity_refused_with_goto"] = sendErr != nil && strings.Contains(sendErr.Error(), "wmux goto")
		evidence["antigravity_queue_empty"] = strings.Contains(qG, "대기열이 비어 있습니다")
	}

	// 5. A daemon restart pauses the tower; what was delivered is not sent again.
	db, _ := sql.Open("sqlite", "file:"+filepath.Join(w.home, store.DatabaseName)+"?mode=ro")
	defer db.Close()
	count := func() (n int) { db.QueryRow("SELECT count(*) FROM dispatch_attempts").Scan(&n); return }
	before := count()
	w.stop()
	w.start()
	towers, _ := svc().Towers(ctx)
	evidence["paused_after_restart"] = len(towers) == 1 && towers[0].AutomationPaused
	w.cli("automation", "resume", "--tower", w.tower)
	time.Sleep(5 * time.Second)
	evidence["attempts_before_restart"], evidence["attempts_after_restart"] = before, count()
	evidence["queue_B_while_paused"] = lastLines(queueWhilePaused, 2)
	evidence["model_prompts"] = 6
	data, _ := json.MarshalIndent(evidence, "", "  ")
	t.Logf("%s", data)
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
	for _, key := range []string{"rule_held_while_paused", "rule_sent_after_resume", "relay_C_answered", "paused_after_restart",
		"claude_rule_asks_to_confirm", "claude_rule_held_until_confirmed", "claude_rule_sent_after_confirm", "antigravity_refused_with_goto",
		"antigravity_queue_empty"} {
		if evidence[key] != true {
			t.Errorf("%s: %v", key, evidence[key])
		}
	}
	if before != count() {
		t.Errorf("attempts changed across the restart: %d -> %d", before, count())
	}
}
