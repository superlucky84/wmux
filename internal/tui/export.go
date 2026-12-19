package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/superlucky84/wmux/internal/controller"
)

// FormatReplyMarkdown formats one captured session reply as clean Markdown suitable for PR descriptions or notes.
func FormatReplyMarkdown(towerName string, s controller.SessionSummary, r controller.ReplyRecord) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s · %s 답변\n\n", towerName, s.Alias)
	var meta []string
	if s.Provider != "" {
		meta = append(meta, "- **서비스**: "+providerLabel(s.Provider))
	}
	if s.Role != "" {
		meta = append(meta, "- **역할**: "+s.Role)
	}
	if s.GitBranch != "" {
		br := s.GitBranch
		if s.GitWorktree {
			br += " (worktree)"
		}
		meta = append(meta, "- **브랜치**: `"+br+"`")
	}
	meta = append(meta, "- **상태**: "+replyTaskStateLabel(r))
	if r.CapturedAt != "" {
		meta = append(meta, "- **시각**: "+fullClock(r.CapturedAt))
	}
	b.WriteString(strings.Join(meta, "\n"))
	b.WriteString("\n\n---\n\n")
	b.WriteString(strings.TrimSpace(r.Content))
	b.WriteString("\n")
	if r.Truncated {
		b.WriteString("\n> *(원문 일부가 잘려 저장되었습니다)*\n")
	}
	return b.String()
}

// FormatReportMarkdown formats a final handoff report as Markdown.
func FormatReportMarkdown(towerName, alias string, in controller.Instruction) string {
	var b strings.Builder
	if alias == "" {
		alias = in.Target.SessionID
	}
	fmt.Fprintf(&b, "# %s · 최종 보고 (%s)\n\n", towerName, alias)
	fmt.Fprintf(&b, "- **지시 ID**: `%s`\n", in.ID)
	if in.UpdatedAt != "" {
		fmt.Fprintf(&b, "- **시각**: %s\n", fullClock(in.UpdatedAt))
	} else if in.CreatedAt != "" {
		fmt.Fprintf(&b, "- **시각**: %s\n", fullClock(in.CreatedAt))
	}
	b.WriteString("\n---\n\n")
	report := ""
	if in.Handoff != nil {
		report = strings.TrimSpace(in.Handoff.Report)
	}
	b.WriteString(report)
	b.WriteString("\n")
	return b.String()
}

// FormatLogMarkdown formats timeline entries of a tower as Markdown.
func FormatLogMarkdown(towerName string, entries []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s 활동 로그\n\n", towerName)
	for _, entry := range entries {
		lines := strings.Split(entry, "\n")
		if len(lines) == 0 {
			continue
		}
		b.WriteString("- " + strings.TrimSpace(lines[0]) + "\n")
		for _, extra := range lines[1:] {
			trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(extra), "│"))
			if trimmed != "" {
				b.WriteString("  > " + trimmed + "\n")
			}
		}
	}
	return b.String()
}

// FormatEventsMarkdown formats raw controller events for CLI export using the same eventNames formatter as the TUI.
func FormatEventsMarkdown(tw controller.TowerSummary, instructions []controller.Instruction, replies []controller.ReplyRecord, events []controller.Event) string {
	names := eventNames{
		aliases:      map[string]string{},
		instructions: map[string]controller.Instruction{},
		taskSession:  map[string]string{},
		replies:      map[string]controller.ReplyRecord{},
	}
	for _, s := range tw.Sessions {
		names.aliases[s.SessionID] = s.Alias
	}
	for _, in := range instructions {
		names.instructions[in.ID] = in
	}
	for _, r := range replies {
		names.replies[r.ReplyID] = r
		if r.TaskRunID != "" && r.SessionID != "" {
			names.taskSession[r.TaskRunID] = r.SessionID
		}
	}
	for _, e := range events {
		names.learn(e)
	}
	entries := make([]string, 0, len(events))
	for _, e := range events {
		if e.Kind == "session.tmux_updated" {
			continue
		}
		entries = append(entries, names.describe(e))
	}
	return FormatLogMarkdown(tw.Name, entries)
}

// WriteExportFile writes Markdown privately (0600) to path, refusing symlink targets.
func WriteExportFile(path, baseDir, content string) (string, error) {
	resolved := expandHomePath(path)
	if resolved == "" {
		return "", fmt.Errorf("저장할 파일 경로가 비어 있습니다")
	}
	if !filepath.IsAbs(resolved) {
		if baseDir == "" {
			if wd, err := os.Getwd(); err == nil {
				baseDir = wd
			}
		}
		if baseDir != "" {
			resolved = filepath.Join(baseDir, resolved)
		}
	}
	resolved = filepath.Clean(resolved)
	if fi, err := os.Lstat(resolved); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("심볼릭 링크에는 내보낼 수 없습니다: %s", tildePath(resolved))
		}
		if fi.IsDir() {
			return "", fmt.Errorf("디렉터리 경로입니다. 파일명을 지정하세요: %s", tildePath(resolved))
		}
		if !fi.Mode().IsRegular() {
			return "", fmt.Errorf("일반 파일에만 내보낼 수 있습니다: %s", tildePath(resolved))
		}
	}
	if err := os.MkdirAll(filepath.Dir(resolved), 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(resolved, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return "", err
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("일반 파일에만 내보낼 수 있습니다: %s", tildePath(resolved))
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return "", err
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return resolved, nil
}

// ParseExportKind normalizes an export kind token ("reply", "report", "log", plus Korean/English aliases).
func ParseExportKind(tok string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(tok)) {
	case "reply", "answer", "답변":
		return "reply", true
	case "report", "보고", "최종보고":
		return "report", true
	case "log", "history", "로그", "기록":
		return "log", true
	}
	return "", false
}

func (t *Tower) latestReportInstruction() (controller.Instruction, bool) {
	var best controller.Instruction
	found := false
	// Prefer selected session's latest final report; fall back to any report in this tower.
	for _, wantSelected := range []bool{true, false} {
		for _, in := range t.snap.Instructions {
			if in.ControllerID != t.towerID || in.Handoff == nil || strings.TrimSpace(in.Handoff.Report) == "" {
				continue
			}
			if wantSelected && in.Target.SessionID != t.selected {
				continue
			}
			if !found || in.UpdatedAt > best.UpdatedAt || (in.UpdatedAt == best.UpdatedAt && in.CreatedAt > best.CreatedAt) {
				best = in
				found = true
			}
		}
		if found {
			return best, true
		}
	}
	return controller.Instruction{}, false
}

func (t *Tower) exportMarkdown(kind, outPath string) tea.Cmd {
	towerName := t.tower.Name
	if towerName == "" {
		towerName = t.towerID
	}
	baseDir := ""
	if s, ok := t.session(t.selected); ok && s.ProjectRoot != "" {
		baseDir = s.ProjectRoot
	}
	// Choose smart default when kind is empty.
	if kind == "" {
		switch {
		case len(t.replies) > 0 && t.repliesFor == t.selected:
			kind = "reply"
		default:
			if _, ok := t.latestReportInstruction(); ok {
				kind = "report"
			} else if len(t.entries) > 0 {
				kind = "log"
			} else {
				kind = "reply"
			}
		}
	}

	var md, label string
	switch kind {
	case "reply":
		r, ok := t.currentReply()
		if !ok {
			if s, hasSess := t.session(t.selected); hasSess && s.LastReplyID != "" {
				if cached, exists := t.names.replies[s.LastReplyID]; exists {
					r, ok = cached, true
				}
			}
		}
		if !ok {
			t.setNotice("내보낼 저장된 답변이 없습니다. (로그를 내보내려면 /export log)", true)
			return nil
		}
		s, _ := t.session(t.selected)
		if s.Alias == "" {
			s.Alias = t.names.alias(r.SessionID)
		}
		md = FormatReplyMarkdown(towerName, s, r)
		label = "답변"
	case "report":
		in, ok := t.latestReportInstruction()
		if !ok {
			t.setNotice("내보낼 최종 보고가 없습니다. (답변은 /export reply, 로그는 /export log)", true)
			return nil
		}
		md = FormatReportMarkdown(towerName, t.names.alias(in.Target.SessionID), in)
		label = "최종 보고"
	case "log":
		if len(t.entries) == 0 {
			t.setNotice("내보낼 활동 로그가 없습니다.", true)
			return nil
		}
		md = FormatLogMarkdown(towerName, append([]string{}, t.entries...))
		label = "활동 로그"
	default:
		t.setNotice("사용법: /export [reply|report|log] [파일경로]", true)
		return nil
	}

	if outPath != "" {
		return func() tea.Msg {
			saved, err := WriteExportFile(outPath, baseDir, md)
			if err != nil {
				return doneMsg{notice: "마크다운 내보내기", err: err}
			}
			return doneMsg{notice: fmt.Sprintf("%s 마크다운을 저장했습니다: %s", label, tildePath(saved))}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		where, err := Copier(ctx, md)
		if err != nil {
			return doneMsg{notice: "마크다운 복사", err: err}
		}
		return doneMsg{notice: fmt.Sprintf("%s 마크다운을 복사했습니다 (%s)", label, where)}
	}
}
