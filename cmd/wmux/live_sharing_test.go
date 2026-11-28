package main

import (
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
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
)

// TestLiveAgentMessageReachesCodex sends an agent's `wmux tell` from a fake member to a real Codex TUI, which is a
// verified delivery path since Phase 5. One model call; only with WMUX_LIVE_SHARING=1.
func TestLiveAgentMessageReachesCodex(t *testing.T) {
	if os.Getenv("WMUX_LIVE_SHARING") != "1" {
		t.Skip("set WMUX_LIVE_SHARING=1 (calls the model)")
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
	wait("codex ready", 60, func() bool { return strings.Contains(screen(), "›") })
	time.Sleep(2 * time.Second)
	out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", "B")
	if err != nil {
		t.Fatalf("invite: %v %s", err, out)
	}
	code := strings.Fields(out[strings.Index(out, "--code ")+len("--code "):])[0]
	w.tmux("send-keys", "-t", pane, "-l", "!"+store.HomeEnv+"="+w.home+" "+binary+" join --code "+code)
	time.Sleep(400 * time.Millisecond)
	w.tmux("send-keys", "-t", pane, "Enter")
	wait("paired and idle", 90, func() bool {
		s, b := w.session("B")
		return b.NativeConversationID != "" && s.Activity == controller.ActivityIdle
	})
	a := w.servedAgent("A")
	w.cli("sharing", "on", "--tower", w.tower)
	told := a.run("tell", "B", "Reply with exactly the word WMUXTELL and nothing else.")
	if !strings.Contains(told, "B에게 보냈습니다") {
		t.Fatalf("tell: %s", told)
	}
	db, _ := sql.Open("sqlite", "file:"+filepath.Join(w.home, store.DatabaseName)+"?mode=ro")
	defer db.Close()
	var state, receipt string
	// The message carries how to answer, so Codex may also try `wmux tell A` (a tool call needing approval in this
	// fixture): the answer on screen and the delivery record are what this checks.
	wait("delivered and answered", 180, func() bool {
		db.QueryRow(`SELECT i.state, coalesce(a.receipt_id, '') FROM instructions i LEFT JOIN dispatch_attempts a ON a.instruction_id = i.instruction_id
WHERE i.origin = 'autonomous' ORDER BY i.created_at DESC LIMIT 1`).Scan(&state, &receipt)
		return (state == "started" || state == "accepted") && strings.HasPrefix(receipt, "codex-") && strings.Contains(screen(), "WMUXTELL")
	})
	time.Sleep(3 * time.Second)
	triedReply := strings.Contains(screen(), "tell A")
	w.tmux("send-keys", "-t", pane, "Escape") // decline any reply tool call in the fixture
	evidence := map[string]any{"codex_cli": "0.172.0", "model_prompts": 1, "sender": "fake member A (served agent, ancestry)",
		"instruction_state": state, "receipt_kind": strings.SplitN(receipt, ":", 2)[0], "answer_on_screen": true,
		"codex_tried_to_reply_with_wmux_tell": triedReply}
	data, _ := json.MarshalIndent(evidence, "", "  ")
	t.Logf("%s", data)
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
}
