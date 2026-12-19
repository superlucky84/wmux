package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/tui"
)

func TestFormatTmuxStatus(t *testing.T) {
	cases := []struct {
		name string
		in   statusSummary
		want string
	}{
		{"stopped", statusSummary{Running: false, Sessions: 2}, ""},
		{"no_sessions", statusSummary{Running: true, Towers: 1, Sessions: 0}, ""},
		{"idle_only", statusSummary{Running: true, Towers: 1, Sessions: 3}, "wmux ●3"},
		{"mixed", statusSummary{Running: true, Towers: 1, Sessions: 5, Working: 2, Attention: 1, Unread: 3}, "wmux ◉2 ▲1 ★3"},
		{"attention_only", statusSummary{Running: true, Towers: 1, Sessions: 1, Attention: 2}, "wmux ▲2"},
	}
	for _, tc := range cases {
		if got := formatTmuxStatus(tc.in); got != tc.want {
			t.Errorf("%s: formatTmuxStatus = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSummarizeStatusExcludesInactiveAndPairing(t *testing.T) {
	towers := []controller.TowerSummary{{
		Controller: ControllerIDName("c1", "ops"),
		Attention:  3, // includes excluded session attention from snapshot
		Unread:     2, // includes pairing-pending unread
		Sessions: []controller.SessionSummary{
			{SessionID: "s-excl", Epoch: 0, Attention: 2, Activity: controller.ActivityError},
			{SessionID: "s-pair", Epoch: 1, PairingPending: true, UnreadReply: true, Activity: controller.ActivityIdle},
			{SessionID: "s-ok", Epoch: 1, Attention: 1, UnreadReply: true, Activity: controller.ActivityIdle},
		},
	}}
	sum, err := summarizeStatus(towers, "")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Sessions != 2 || sum.Attention != 1 || sum.Unread != 1 {
		t.Fatalf("summarizeStatus = %+v, want Sessions=2 Attention=1 Unread=1", sum)
	}
}

func ControllerIDName(id, name string) controller.Controller {
	return controller.Controller{ID: id, Name: name}
}

func TestStatusWhenDaemonStopped(t *testing.T) {
	t.Setenv("WMUX_HOME", t.TempDir())

	var tmuxOut bytes.Buffer
	if err := runStatus([]string{"--tmux"}, &tmuxOut); err != nil {
		t.Fatalf("status --tmux when stopped should succeed silently, got: %v", err)
	}
	if tmuxOut.String() != "" {
		t.Fatalf("status --tmux when stopped = %q, want empty", tmuxOut.String())
	}

	var jsonOut bytes.Buffer
	if err := runStatus([]string{"--json"}, &jsonOut); err != nil {
		t.Fatalf("status --json when stopped: %v", err)
	}
	var sum statusSummary
	if err := json.Unmarshal(jsonOut.Bytes(), &sum); err != nil {
		t.Fatalf("unmarshal json: %v (%s)", err, jsonOut.String())
	}
	if sum.Running {
		t.Fatalf("expected running=false when daemon stopped, got %+v", sum)
	}
}

func TestStatusJumpExportAndGitBranchEndToEnd(t *testing.T) {
	w := newJoinWorld(t)

	// Mark w.dir as a git repo with a branch so invited panes natively expose git:<branch>.
	if err := os.MkdirAll(filepath.Join(w.dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.dir, ".git", "HEAD"), []byte("ref: refs/heads/feat/visibility\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := w.cli("tower", "create", "ops", "--tmux-socket", w.socket)
	if err != nil {
		t.Fatalf("tower create: %v %s", err, out)
	}
	tower := strings.Fields(out)[0]

	// Join A as a paired Codex session (PairingPending=false) so its unread reply counts as ★1.
	joinResA := filepath.Join(w.dir, "join-a.txt")
	w.agent("codex", "WMUX_FAKE_AGENT=join", "CODEX_THREAD_ID=0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a51",
		"WMUX_TOWER="+tower, "WMUX_ALIAS=A", "WMUX_RESULT="+joinResA)
	if res := waitFile(t, joinResA); !strings.Contains(res, "참여했습니다") {
		t.Fatalf("join A: %q", res)
	}
	paneB := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	if out, err := w.cli("session", "invite", "--tower", tower, "--pane", paneB, "--alias", "B"); err != nil {
		t.Fatalf("invite B: %v %s", err, out)
	}

	towers, err := w.d.Service().Towers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var sessA, sessB controller.SessionSummary
	for _, tw := range towers {
		if tw.ID == tower {
			sessA, sessB = tw.Sessions[0], tw.Sessions[1]
		}
	}
	refA := controller.SessionRef{SessionID: sessA.SessionID, Epoch: sessA.Epoch}
	refB := controller.SessionRef{SessionID: sessB.SessionID, Epoch: sessB.Epoch}
	taskA, err := w.d.Service().StartTask(context.Background(), tower, refA, "turn-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.Service().CaptureReply(context.Background(), tower, taskA, controller.Reply{ID: "rep_1", Content: "상태바 위젯과 내보내기 완료"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.Service().RecordObservation(context.Background(), tower, controller.Observation{
		Ref:           refA,
		SourceEventID: "ev-idle-a",
		Activity:      controller.ActivityIdle,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.Service().RecordObservation(context.Background(), tower, controller.Observation{
		Ref:           refB,
		SourceEventID: "ev-perm-b",
		Activity:      controller.ActivityWaitingPermission,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. tower list shows git:feat/visibility on A.
	listOut, err := w.cli("tower", "list")
	if err != nil {
		t.Fatalf("tower list: %v %s", err, listOut)
	}
	if !strings.Contains(listOut, "git:feat/visibility") {
		t.Fatalf("tower list missing git branch:\n%s", listOut)
	}

	// 2. wmux status --tmux and --json reflect ▲1 (B waiting_permission) and ★1 (A unread).
	tmuxLine, err := w.cli("status", "--tmux")
	if err != nil {
		t.Fatalf("status --tmux: %v %s", err, tmuxLine)
	}
	if strings.TrimSpace(tmuxLine) != "wmux ▲1 ★1" {
		t.Fatalf("status --tmux = %q, want %q", strings.TrimSpace(tmuxLine), "wmux ▲1 ★1")
	}

	jsonOut, err := w.cli("status", "--json", "--tower", tower)
	if err != nil {
		t.Fatalf("status --json: %v %s", err, jsonOut)
	}
	var sum statusSummary
	if err := json.Unmarshal([]byte(jsonOut), &sum); err != nil {
		t.Fatalf("unmarshal status json: %v (%s)", err, jsonOut)
	}
	if !sum.Running || sum.Sessions != 2 || sum.WaitingPermission != 1 || sum.Attention != 1 || sum.Unread != 1 {
		t.Fatalf("unexpected statusSummary: %+v", sum)
	}

	// Unknown tower errors cleanly, except --tmux stays silent with exit 0.
	if _, err := w.cli("status", "--tower", "missing"); err == nil {
		t.Fatalf("expected error for unknown tower in status")
	}
	if missingTmux, err := w.cli("status", "--tmux", "--tower", "missing"); err != nil || missingTmux != "" {
		t.Fatalf("status --tmux --tower missing = (%q, %v), want empty nil", missingTmux, err)
	}

	// 3. wmux export --kind reply (stdout + --out file + --copy) and --kind log.
	replyMD, err := w.cli("export", "--tower", tower, "--kind", "reply", "--to", "A")
	if err != nil {
		t.Fatalf("export reply: %v %s", err, replyMD)
	}
	for _, want := range []string{"# ops · A 답변", "feat/visibility", "상태바 위젯과 내보내기 완료"} {
		if !strings.Contains(replyMD, want) {
			t.Fatalf("export reply missing %q:\n%s", want, replyMD)
		}
	}

	origCopier := tui.Copier
	var copiedMD string
	tui.Copier = func(ctx context.Context, text string) (string, error) {
		copiedMD = text
		return "stub-clip", nil
	}
	t.Cleanup(func() { tui.Copier = origCopier })
	copyMsg, err := w.cli("export", "--tower", tower, "--kind", "reply", "--to", "A", "--copy")
	if err != nil || !strings.Contains(copyMsg, "stub-clip") || !strings.Contains(copiedMD, "상태바 위젯과 내보내기 완료") {
		t.Fatalf("export --copy err=%v msg=%q copied=%q", err, copyMsg, copiedMD)
	}

	outFile := filepath.Join(t.TempDir(), "reply.md")
	saveMsg, err := w.cli("export", "--tower", tower, "--kind", "reply", "--to", "A", "--out", outFile)
	if err != nil || !strings.Contains(saveMsg, outFile) {
		t.Fatalf("export --out: err=%v out=%s", err, saveMsg)
	}
	fi, err := os.Stat(outFile)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("exported file stat err=%v mode=%o", err, fi.Mode().Perm())
	}

	logMD, err := w.cli("export", "--tower", tower, "--kind", "log")
	if err != nil || !strings.Contains(logMD, "# ops 활동 로그") {
		t.Fatalf("export log: err=%v out=%s", err, logMD)
	}
	if _, err := w.cli("export", "--tower", tower, "--kind", "log", "--to", "A"); err == nil {
		t.Fatalf("expected error when combining --kind log with --to")
	}

	// 4. wmux jump --attention outside tmux returns clean error (without panicking or hanging).
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	if _, err := w.cli("jump", "--attention"); err == nil || !strings.Contains(err.Error(), "tmux") {
		t.Fatalf("expected tmux environment error from jump --attention, got %v", err)
	}
}
