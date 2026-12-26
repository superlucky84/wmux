package daemon

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/superlucky84/wmux/internal/controller"
)

// RelayPackInput collects the pieces assembled into an emergency handoff package (DC-71).
type RelayPackInput struct {
	SourceAlias         string
	SourceProvider      string
	TriggerDetail       string
	SourceInstructionID string
	OriginalBody        string
	ProjectRoot         string
	LatestReply         string
	HopNumber           int
	MaxHops             int
	NextHandoffTarget   string
	NextHandoffBody     string
}

const (
	relayGitTimeout     = 2 * time.Second
	relayGitStatusLines = 30
	relayGitDiffLines   = 20
	relayGitMaxOutBytes = 64 * 1024
	relayPackOverhead   = 220 // section headings + "\n\n" separators so footer is never clipped (M4)
)

// limitedBuffer caps captured stdout so huge untracked trees cannot exhaust daemon memory (M4).
type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if rem := l.max - l.buf.Len(); rem > 0 {
		if len(p) <= rem {
			_, _ = l.buf.Write(p)
		} else {
			_, _ = l.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

// BuildRelayPack assembles a bounded emergency relay prompt within controller.MaxPlanBody (DC-71).
// It never reads file contents or secrets (.env, keys); workspace state comes strictly from git metadata.
func BuildRelayPack(ctx context.Context, in RelayPackInput) string {
	totalBudget := controller.MaxPlanBody
	if totalBudget <= 1024 {
		totalBudget = 8192
	}
	usable := totalBudget - relayPackOverhead
	if usable < 1024 {
		usable = totalBudget
	}
	headerBudget := 480
	origBudget := usable * 33 / 100
	gitBudget := usable * 20 / 100
	replyBudget := usable * 33 / 100
	footerBudget := usable - headerBudget - origBudget - gitBudget - replyBudget
	if footerBudget < 256 {
		footerBudget = 256
	}

	hopInfo := ""
	if in.HopNumber > 0 && in.MaxHops > 0 {
		hopInfo = fmt.Sprintf(" #%d/%d", in.HopNumber, in.MaxHops)
	}
	detail := strings.TrimSpace(in.TriggerDetail)
	if detail == "" {
		detail = "한도 소진"
	}
	header := fmt.Sprintf("[자동 릴레이%s] 이전 담당자 %s(%s)의 토큰 한도 소진(%s)으로 작업이 자동 인계되었습니다. (원본 지시: %s)",
		hopInfo, in.SourceAlias, in.SourceProvider, detail, in.SourceInstructionID)
	header, _ = controller.TruncateUTF8Bytes(header, headerBudget, "…")

	var parts []string
	parts = append(parts, header)

	if orig := strings.TrimSpace(in.OriginalBody); orig != "" {
		trimmed, _ := controller.TruncateUTF8Bytes(orig, origBudget, "\n…(원래 지시 생략)")
		parts = append(parts, "## 원래 지시\n"+trimmed)
	}

	if gitSummary := collectGitSummary(ctx, in.ProjectRoot); gitSummary != "" {
		trimmed, _ := controller.TruncateUTF8Bytes(gitSummary, gitBudget, "\n…(git 요약 생략)")
		parts = append(parts, "## 작업 공간 상태\n"+trimmed)
	}

	if reply := strings.TrimSpace(in.LatestReply); reply != "" {
		trimmed := tailUTF8Bytes(reply, replyBudget, "(앞부분 생략)…\n")
		parts = append(parts, "## 직전 세션 마지막 진행 내용\n"+trimmed)
	}

	var footer strings.Builder
	footer.WriteString("## 이어받기 안내\n")
	if strings.TrimSpace(in.ProjectRoot) != "" {
		footer.WriteString("작업 경로: ")
		footer.WriteString(strings.TrimSpace(in.ProjectRoot))
		footer.WriteString("\n")
	}
	footer.WriteString("이전 담당자가 멈춘 지점의 파일과 상태를 먼저 확인한 뒤 남은 작업을 끝까지 완료해 주세요.")
	if in.NextHandoffTarget != "" {
		footer.WriteString(fmt.Sprintf("\n완료 후 다음 단계 담당자(%s)에게 인계할 작업: %s", in.NextHandoffTarget, in.NextHandoffBody))
	}
	footerText, _ := controller.TruncateUTF8Bytes(footer.String(), footerBudget, "…")
	parts = append(parts, footerText)

	joined := strings.Join(parts, "\n\n")
	final, _ := controller.TruncateUTF8Bytes(joined, totalBudget, "\n…(릴레이 요약 잘림)")
	return final
}

func tailUTF8Bytes(s string, maxBytes int, prefix string) string {
	if len(s) <= maxBytes {
		return s
	}
	budget := maxBytes - len(prefix)
	if budget <= 0 {
		out, _ := controller.TruncateUTF8Bytes(s, maxBytes, "")
		return out
	}
	start := len(s) - budget
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return prefix + strings.TrimLeft(s[start:], " \t\r\n")
}

// collectGitSummary inspects branch, status --short, and diff --stat without reading file contents (DC-71).
func collectGitSummary(ctx context.Context, projectRoot string) string {
	root := strings.TrimSpace(projectRoot)
	if root == "" {
		return ""
	}
	gctx, cancel := context.WithTimeout(ctx, relayGitTimeout)
	defer cancel()

	branch, ok := runGitLine(gctx, root, "rev-parse", "--abbrev-ref", "HEAD")
	if !ok {
		return "(git 저장소 아님 또는 상태 조회 생략)"
	}
	statusOut, _ := runGitLines(gctx, root, relayGitStatusLines, "status", "--short", "--untracked-files=normal")
	diffStat, _ := runGitLines(gctx, root, relayGitDiffLines, "diff", "--stat")

	var b strings.Builder
	b.WriteString("브랜치: ")
	b.WriteString(branch)
	if statusOut != "" {
		b.WriteString("\n변경 파일(git status --short):\n")
		b.WriteString(statusOut)
	} else {
		b.WriteString("\n변경 파일: 없음 (clean)")
	}
	if diffStat != "" {
		b.WriteString("\n변경 요약(git diff --stat):\n")
		b.WriteString(diffStat)
	}
	return b.String()
}

func runGitLine(ctx context.Context, dir string, args ...string) (string, bool) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out := &limitedBuffer{max: 4096}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return "", false
	}
	line := strings.TrimSpace(out.buf.String())
	return line, line != ""
}

func runGitLines(ctx context.Context, dir string, maxLines int, args ...string) (string, bool) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out := &limitedBuffer{max: relayGitMaxOutBytes}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return "", false
	}
	raw := strings.TrimRight(out.buf.String(), "\r\n")
	if raw == "" {
		return "", true
	}
	lines := strings.Split(raw, "\n")
	if len(lines) > maxLines {
		lines = append(lines[:maxLines], fmt.Sprintf("… (+%d줄 생략)", len(lines)-maxLines))
	}
	return strings.Join(lines, "\n"), true
}
