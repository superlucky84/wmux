package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

func TestMarkdownFormattersAndWriteExportFile(t *testing.T) {
	sess := controller.SessionSummary{
		SessionID:   "sa",
		Alias:       "A",
		Role:        "backend",
		Provider:    "codex",
		GitBranch:   "feat/issue-7",
		GitWorktree: true,
	}
	reply := controller.ReplyRecord{
		ReplyID:    "rep_1",
		SessionID:  "sa",
		TaskState:  controller.TaskCompleted,
		CapturedAt: "2026-12-19T10:15:30Z",
		Content:    "구현과 테스트를 마쳤습니다.",
		Truncated:  true,
	}
	md := FormatReplyMarkdown("alpha", sess, reply)
	for _, want := range []string{"# alpha · A 답변", "Codex", "backend", "`feat/issue-7 (worktree)`", "구현과 테스트를 마쳤습니다.", "일부가 잘려"} {
		if !strings.Contains(md, want) {
			t.Fatalf("FormatReplyMarkdown missing %q:\n%s", want, md)
		}
	}

	rep := FormatReportMarkdown("alpha", "A", controller.Instruction{
		ID:        "ins_1",
		UpdatedAt: "2026-12-19T10:20:00Z",
		Handoff:   &controller.Handoff{Report: "최종 PR 요약입니다."},
	})
	for _, want := range []string{"# alpha · 최종 보고 (A)", "`ins_1`", "최종 PR 요약입니다."} {
		if !strings.Contains(rep, want) {
			t.Fatalf("FormatReportMarkdown missing %q:\n%s", want, rep)
		}
	}

	evMD := FormatEventsMarkdown(
		controller.TowerSummary{Controller: controller.Controller{ID: "c1", Name: "alpha"}, Sessions: []controller.SessionSummary{sess}},
		nil,
		nil,
		[]controller.Event{
			{Seq: 1, ControllerID: "c1", Kind: "controller.created", CreatedAt: "2026-12-19T10:00:00Z"},
			{Seq: 2, ControllerID: "c1", Kind: "session.tmux_updated", CreatedAt: "2026-12-19T10:01:00Z"},
		},
	)
	if !strings.Contains(evMD, "# alpha 활동 로그") || strings.Contains(evMD, "session.tmux_updated") {
		t.Fatalf("FormatEventsMarkdown unexpected output:\n%s", evMD)
	}

	dir := t.TempDir()
	saved, err := WriteExportFile("notes/summary.md", dir, md)
	if err != nil {
		t.Fatalf("WriteExportFile: %v", err)
	}
	fi, err := os.Stat(saved)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("export file mode = %o, want 0600", fi.Mode().Perm())
	}
	raw, err := os.ReadFile(saved)
	if err != nil || string(raw) != md {
		t.Fatalf("read back export: err=%v content=%q", err, string(raw))
	}

	// Overwriting an existing looser-permission file must tighten its mode to 0600.
	loose := filepath.Join(dir, "loose.md")
	if err := os.WriteFile(loose, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteExportFile(loose, "", "new"); err != nil {
		t.Fatalf("overwrite loose file: %v", err)
	}
	if fi, err := os.Stat(loose); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("overwritten mode = %o (err=%v), want 0600", fi.Mode().Perm(), err)
	}

	// Refuse FIFO/non-regular file without blocking.
	fifo := filepath.Join(dir, "pipe.md")
	if err := syscall.Mkfifo(fifo, 0o600); err == nil {
		if _, err := WriteExportFile(fifo, "", "x"); err == nil || !strings.Contains(err.Error(), "일반 파일") {
			t.Fatalf("expected FIFO rejection, got %v", err)
		}
	}

	// Refuse symlink targets and directories.
	linkPath := filepath.Join(dir, "link.md")
	if err := os.Symlink(saved, linkPath); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteExportFile(linkPath, dir, "x"); err == nil || !strings.Contains(err.Error(), "심볼릭 링크") {
		t.Fatalf("expected symlink rejection, got %v", err)
	}
	if _, err := WriteExportFile(dir, "", "x"); err == nil || !strings.Contains(err.Error(), "디렉터리") {
		t.Fatalf("expected directory rejection, got %v", err)
	}
	if _, err := WriteExportFile("   ", dir, "x"); err == nil {
		t.Fatalf("expected empty path error")
	}
}

func TestTUIGitBranchDisplayAttentionJumpAndExport(t *testing.T) {
	dir := t.TempDir()
	fb := &fakeBackend{
		snap: controller.Snapshot{
			Towers: []controller.TowerSummary{{
				Controller: controller.Controller{ID: "c1", Name: "alpha"},
				Sessions: []controller.SessionSummary{
					{
						SessionID:   "sa",
						Alias:       "A",
						Provider:    "codex",
						ProjectRoot: dir,
						GitBranch:   "feat/ui",
						GitWorktree: true,
						Epoch:       1,
						Activity:    controller.ActivityIdle,
						UnreadReply: true,
						LastReplyID: "rep_a",
					},
					{
						SessionID:   "sb",
						Alias:       "B",
						Provider:    "claude",
						ProjectRoot: dir,
						GitBranch:   "main",
						Epoch:       1,
						Activity:    controller.ActivityWaitingPermission,
						Attention:   1,
					},
					{
						SessionID:     "sc",
						Alias:         "C",
						Provider:      "codex",
						ProjectRoot:   dir,
						Epoch:         1,
						Activity:      controller.ActivityIdle,
						MissedHandoff: true,
						Attention:     1,
					},
				},
			}},
			Instructions: []controller.Instruction{
				{
					ID:           "ins_rep",
					ControllerID: "c1",
					Target:       controller.SessionRef{SessionID: "sa", Epoch: 1},
					State:        "completed",
					UpdatedAt:    "2026-12-19T11:00:00Z",
					Handoff:      &controller.Handoff{Report: "A의 최종 보고 본문"},
				},
			},
		},
		replies: map[string][]controller.ReplyRecord{
			"sa": {{ReplyID: "rep_a", SessionID: "sa", TaskState: controller.TaskCompleted, Content: "A의 마크다운 답변", CapturedAt: "2026-12-19T10:55:00Z"}},
		},
	}

	tw := NewTower(fb, "c1", 150, 36)
	run(tw, loadSnapshot(fb)())
	run(tw, loadHistory(fb, "c1")())
	run(tw, loadReplies(fb, "c1", "sa")())

	// 1. Git branch + worktree marker should appear on session card and detail title,
	// without pushing detail tabs off-screen even on 120-col terminals with a long branch name.
	rendered := ansi.Strip(tw.Render())
	if !strings.Contains(rendered, "⎇ feat/ui(wt)") {
		t.Fatalf("expected git branch worktree label on card/header:\n%s", rendered)
	}
	if !strings.Contains(rendered, "⎇ main") {
		t.Fatalf("expected B's git branch label on card:\n%s", rendered)
	}
	tw.tower.Sessions[0].GitBranch = "feat/very-long-branch-name-for-issue-7-visibility"
	tw.showDetail()
	tw.resize(120, 36)
	narrowWide := ansi.Strip(tw.Render())
	if !strings.Contains(narrowWide, "[답변]") || !strings.Contains(narrowWide, "대기열(1)") {
		t.Fatalf("long git branch pushed detail tabs off-screen at 120 cols:\n%s", narrowWide)
	}
	tw.resize(160, 36)
	wideView := ansi.Strip(tw.Render())
	if !strings.Contains(wideView, "[답변]") || !strings.Contains(wideView, "미리보기") {
		t.Fatalf("long git branch pushed detail tabs off-screen at 160 cols:\n%s", wideView)
	}
	tw.tower.Sessions[0].GitBranch = "feat/ui"
	tw.resize(150, 36)

	// 2. /export to clipboard (default -> reply) and to files (report, log, path-only).
	origCopier := Copier
	var copied string
	Copier = func(ctx context.Context, text string) (string, error) {
		copied = text
		return "fake-clip", nil
	}
	t.Cleanup(func() { Copier = origCopier })

	tw.input.SetValue("/export")
	run(tw, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(copied, "# alpha · A 답변") || !strings.Contains(copied, "A의 마크다운 답변") {
		t.Fatalf("unexpected clipboard export: %q", copied)
	}
	if !strings.Contains(tw.notice, "복사했습니다") {
		t.Fatalf("expected copy notice, got %q", tw.notice)
	}

	reportOut := filepath.Join(dir, "report.md")
	tw.input.SetValue("/export report " + reportOut)
	run(tw, tea.KeyPressMsg{Code: tea.KeyEnter})
	raw, err := os.ReadFile(reportOut)
	if err != nil || !strings.Contains(string(raw), "A의 최종 보고 본문") {
		t.Fatalf("report export file err=%v content=%q", err, string(raw))
	}

	logOut := filepath.Join(dir, "activity.md")
	tw.input.SetValue("/export log " + logOut)
	run(tw, tea.KeyPressMsg{Code: tea.KeyEnter})
	rawLog, err := os.ReadFile(logOut)
	if err != nil || !strings.Contains(string(rawLog), "# alpha 활동 로그") {
		t.Fatalf("log export file err=%v content=%q", err, string(rawLog))
	}

	// Unknown single token without path separator/dot should error cleanly.
	tw.input.SetValue("/export bogus")
	run(tw, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !tw.noticeErr || !strings.Contains(tw.notice, "/export [reply|report|log]") {
		t.Fatalf("expected usage error for /export bogus, got notice=%q err=%v", tw.notice, tw.noticeErr)
	}

	// 3. Attention jump via /attention picks waiting_permission (B) first.
	tw.detailHidden = true
	tw.input.SetValue("/attention")
	run(tw, tea.KeyPressMsg{Code: tea.KeyEnter})
	if tw.selected != "sb" {
		t.Fatalf("expected /attention to select waiting_permission session sb, got %q", tw.selected)
	}
	if !tw.detailShown() {
		t.Fatalf("expected /attention to unfold detail panel")
	}
	if !strings.Contains(tw.notice, "권한 대기") {
		t.Fatalf("expected permission reason in notice, got %q", tw.notice)
	}

	// 4. Clear B's permission wait and press A in focusSessions -> picks missed_handoff (C) and opens queue tab.
	fb.mu.Lock()
	fb.snap.Towers[0].Sessions[1].Activity = controller.ActivityIdle
	fb.snap.Towers[0].Sessions[1].Attention = 0
	fb.mu.Unlock()
	tw.tower.Sessions[1].Activity = controller.ActivityIdle
	tw.tower.Sessions[1].Attention = 0
	tw.focus = focusSessions
	run(tw, tea.KeyPressMsg{Code: 'A', Text: "A", Mod: tea.ModShift})
	if tw.selected != "sc" || tw.detail != detailQueue {
		t.Fatalf("expected Shift+A to select missed_handoff sc on queue tab, got selected=%q detail=%v", tw.selected, tw.detail)
	}

	// 5. Clear C's missed_handoff and press A -> picks unread A on replies tab and marks seen.
	fb.mu.Lock()
	fb.snap.Towers[0].Sessions[2].MissedHandoff = false
	fb.snap.Towers[0].Sessions[2].Attention = 0
	fb.mu.Unlock()
	tw.tower.Sessions[2].MissedHandoff = false
	tw.tower.Sessions[2].Attention = 0
	run(tw, tea.KeyPressMsg{Code: 'A', Text: "A", Mod: tea.ModShift})
	if tw.selected != "sa" || tw.detail != detailReplies {
		t.Fatalf("expected Shift+A to select unread sa on replies tab, got selected=%q detail=%v", tw.selected, tw.detail)
	}
	if tw.tower.Sessions[0].UnreadReply {
		t.Fatalf("expected unread session sa to be marked seen after attention jump")
	}

	// 6. Now nothing needs attention -> clean notice.
	run(tw, tea.KeyPressMsg{Code: 'A', Text: "A", Mod: tea.ModShift})
	if tw.noticeErr || !strings.Contains(tw.notice, "없습니다") {
		t.Fatalf("expected empty attention notice, got notice=%q err=%v", tw.notice, tw.noticeErr)
	}
}
