package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"syscall"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/i18n"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
	"github.com/superlucky84/wmux/internal/tui"
)

const statusHelp = `  status [--tmux] [--tower ID] [--json]
                       전체·관제탑 상태 1줄 요약 (--tmux: 상태바 위젯용 'wmux ◉2 ▲1 ★3', 읽기 전용)
  jump --attention [--tower ID] [--pick]
                       권한 대기 → 질문 대기 → 오류 → 인계/주의 → 미확인 응답 순으로 1-step 이동
  export --tower ID [--kind reply|report|log] [--to A] [--out 파일] [--copy]
                       답변·최종 보고·활동 로그를 마크다운으로 출력, 저장 또는 복사`

type statusSummary struct {
	Running           bool `json:"running"`
	Towers            int  `json:"towers"`
	Sessions          int  `json:"sessions"`
	Working           int  `json:"working"`
	WaitingPermission int  `json:"waiting_permission"`
	WaitingInput      int  `json:"waiting_input"`
	Error             int  `json:"error"`
	MissedHandoff     int  `json:"missed_handoff"`
	HandoffAsking     int  `json:"handoff_asking"`
	Attention         int  `json:"attention"`
	Unread            int  `json:"unread"`
	PausedTowers      int  `json:"paused_towers"`
}

func summarizeStatus(towers []controller.TowerSummary, towerID string) (statusSummary, error) {
	sum := statusSummary{Running: true}
	matched := false
	for _, t := range towers {
		if towerID != "" && t.ID != towerID {
			continue
		}
		matched = true
		sum.Towers++
		if t.AutomationPaused {
			sum.PausedTowers++
		}
		for _, s := range t.Sessions {
			if s.Epoch == 0 {
				continue
			}
			sum.Sessions++
			sum.Attention += s.Attention
			if s.UnreadReply && s.Activity == controller.ActivityIdle && !s.PairingPending {
				sum.Unread++
			}
			switch s.Activity {
			case controller.ActivityWorking:
				sum.Working++
			case controller.ActivityWaitingPermission:
				sum.WaitingPermission++
			case controller.ActivityWaitingInput:
				sum.WaitingInput++
			case controller.ActivityError:
				sum.Error++
			}
			if s.MissedHandoff {
				sum.MissedHandoff++
			}
			if s.HandoffAsking {
				sum.HandoffAsking++
			}
		}
	}
	if towerID != "" && !matched {
		return statusSummary{}, fmt.Errorf("관제탑 %s가 없습니다", towerID)
	}
	return sum, nil
}

func formatTmuxStatus(s statusSummary) string {
	if !s.Running || s.Sessions == 0 {
		return ""
	}
	parts := []string{"wmux"}
	if s.Working > 0 {
		parts = append(parts, fmt.Sprintf("◉%d", s.Working))
	}
	if s.Attention > 0 {
		parts = append(parts, fmt.Sprintf("▲%d", s.Attention))
	}
	if s.Unread > 0 {
		parts = append(parts, fmt.Sprintf("★%d", s.Unread))
	}
	if len(parts) == 1 {
		parts = append(parts, fmt.Sprintf("●%d", s.Sessions))
	}
	return strings.Join(parts, " ")
}

func connectQuick(home string, timeout time.Duration) (*transport.Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	client, _, err := transport.Dial(ctx, home, 0, "wmux-cli")
	if err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil, fmt.Errorf("관제 데몬이 실행 중이 아닙니다. brew services start wmux 또는 wmux daemon run으로 시작해 주세요")
		}
		return nil, err
	}
	return client, nil
}

func runStatus(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	asTmux := flags.Bool("tmux", false, "tmux status-right 위젯용 1줄 요약")
	asJSON := flags.Bool("json", false, "JSON 결과")
	tower := flags.String("tower", "", "특정 관제탑 ID (생략 시 전체)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("사용법: wmux status [--tmux] [--tower ID] [--json]")
	}
	if *asTmux && *asJSON {
		return fmt.Errorf("--tmux와 --json은 함께 지정할 수 없습니다")
	}
	home, err := store.DefaultHome()
	if err != nil {
		if *asTmux {
			return nil
		}
		return err
	}
	client, err := connectQuick(home, 1500*time.Millisecond)
	if err != nil {
		if *asTmux {
			return nil // keep user's tmux status-right clean when daemon is stopped
		}
		if *asJSON {
			return writeJSON(out, statusSummary{Running: false})
		}
		return err
	}
	defer client.Close()
	var towers []controller.TowerSummary
	if err := callDaemonFor(client, 2*time.Second, "tower.list", struct{}{}, &towers); err != nil {
		if *asTmux {
			return nil
		}
		return err
	}
	sum, err := summarizeStatus(towers, *tower)
	if err != nil {
		if *asTmux {
			return nil
		}
		return err
	}
	if *asJSON {
		return writeJSON(out, sum)
	}
	if *asTmux {
		if line := formatTmuxStatus(sum); line != "" {
			fmt.Fprintln(out, line)
		}
		return nil
	}
	fmt.Fprintf(out, i18n.T(
		"wmux · 관제탑 %d · 활성 세션 %d · 작업 중 %d · 주의 %d · 새 응답 %d\n",
		"wmux · towers %d · active sessions %d · working %d · attention %d · unread %d\n",
	), sum.Towers, sum.Sessions, sum.Working, sum.Attention, sum.Unread)
	return nil
}

func runJump(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("jump", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	attention := flags.Bool("attention", false, "주의·미확인 응답 세션으로 우선순위 이동")
	tower := flags.String("tower", "", "특정 관제탑 ID (생략 시 전체)")
	pick := flags.Bool("pick", false, "바로 이동 대신 목록 팝업에서 선택")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if !*attention || flags.NArg() != 0 {
		return fmt.Errorf("사용법: wmux jump --attention [--tower ID] [--pick]")
	}
	socket, pane := tui.CurrentPane()
	if socket == "" {
		return fmt.Errorf("tmux 안에서 실행해 주세요 (이 화면을 보는 tmux 클라이언트를 이동합니다)")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		return err
	}
	defer client.Close()
	var towers []controller.TowerSummary
	if err := callDaemon(client, "tower.list", struct{}{}, &towers); err != nil {
		return err
	}
	if *tower != "" {
		foundTower := false
		for _, tw := range towers {
			if tw.ID == *tower {
				foundTower = true
				break
			}
		}
		if !foundTower {
			return fmt.Errorf("관제탑 %s가 없습니다", *tower)
		}
	}
	match, ok := controller.PickAttentionSession(towers, *tower)
	if !ok {
		fmt.Fprintln(out, "주의가 필요하거나 확인하지 않은 새 응답 세션이 없습니다.")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if *pick {
		if err := tui.GoTo(ctx, socket, pane, home, match.Session.SessionID); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s (%s · %s)를 고른 목록을 열었습니다. Enter로 이동하세요.\n", match.Session.Alias, match.Tower.Name, match.Reason)
		return nil
	}
	if err := tui.JumpTo(ctx, socket, pane, home, "session:"+match.Session.SessionID); err != nil {
		return err
	}
	if match.Session.UnreadReply && match.Session.LastReplyID != "" {
		_ = callDaemon(client, "session.seen", map[string]any{
			"controller_id": match.Tower.ID,
			"session_id":    match.Session.SessionID,
			"reply_id":      match.Session.LastReplyID,
		}, nil)
	}
	fmt.Fprintf(out, "%s (%s · %s)의 원래 pane으로 이동합니다.\n", match.Session.Alias, match.Tower.Name, match.Reason)
	return nil
}

func runExport(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("export", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	to := flags.String("to", "", "세션 별칭 (reply·report에서 특정 세션 지정)")
	kind := flags.String("kind", "reply", "내보낼 대상: reply, report, log")
	outFile := flags.String("out", "", "저장할 마크다운 파일 경로 (생략 시 stdout)")
	copyClip := flags.Bool("copy", false, "클립보드에 복사")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *tower == "" || flags.NArg() != 0 {
		return fmt.Errorf("사용법: wmux export --tower ID [--kind reply|report|log] [--to 별칭] [--out 파일] [--copy]")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		return err
	}
	defer client.Close()
	var snap daemon.SnapshotView
	if err := callDaemon(client, "snapshot", struct{}{}, &snap); err != nil {
		return err
	}
	var tw *controller.TowerSummary
	for i := range snap.Towers {
		if snap.Towers[i].ID == *tower {
			tw = &snap.Towers[i]
			break
		}
	}
	if tw == nil {
		return fmt.Errorf("관제탑 %s가 없습니다", *tower)
	}
	var targetSess *controller.SessionSummary
	if *to != "" {
		for i := range tw.Sessions {
			if tw.Sessions[i].Alias == *to {
				targetSess = &tw.Sessions[i]
				break
			}
		}
		if targetSess == nil {
			return fmt.Errorf("관제탑 %s에 별칭 %s인 세션이 없습니다", *tower, *to)
		}
	}

	var md string
	exportKind, ok := tui.ParseExportKind(*kind)
	if !ok {
		return fmt.Errorf("--kind는 reply, report, log 중 하나여야 합니다")
	}
	switch exportKind {
	case "reply":
		sid := ""
		if targetSess != nil {
			sid = targetSess.SessionID
		}
		var replies []controller.ReplyRecord
		if err := callDaemon(client, "replies.list", map[string]any{"controller_id": *tower, "session_id": sid, "limit": 1}, &replies); err != nil {
			return err
		}
		if len(replies) == 0 {
			return fmt.Errorf("내보낼 저장된 답변이 없습니다")
		}
		r := replies[0]
		var sess controller.SessionSummary
		for _, s := range tw.Sessions {
			if s.SessionID == r.SessionID {
				sess = s
				break
			}
		}
		if sess.Alias == "" {
			sess.Alias = r.SessionID
		}
		md = tui.FormatReplyMarkdown(tw.Name, sess, r)
	case "report":
		var best controller.Instruction
		found := false
		for _, in := range snap.Instructions {
			if in.ControllerID != *tower || in.Handoff == nil || strings.TrimSpace(in.Handoff.Report) == "" {
				continue
			}
			if targetSess != nil && in.Target.SessionID != targetSess.SessionID {
				continue
			}
			if !found || in.UpdatedAt > best.UpdatedAt || (in.UpdatedAt == best.UpdatedAt && in.CreatedAt > best.CreatedAt) {
				best = in
				found = true
			}
		}
		if !found {
			return fmt.Errorf("내보낼 최종 보고가 없습니다")
		}
		alias := best.Target.SessionID
		for _, s := range tw.Sessions {
			if s.SessionID == best.Target.SessionID {
				alias = s.Alias
				break
			}
		}
		md = tui.FormatReportMarkdown(tw.Name, alias, best)
	case "log":
		if targetSess != nil {
			return fmt.Errorf("--to는 reply 또는 report 내보내기에서만 사용할 수 있습니다")
		}
		var events []controller.Event
		if err := callDaemon(client, "events.recent", map[string]any{"controller_id": *tower, "limit": 200}, &events); err != nil {
			return err
		}
		var replies []controller.ReplyRecord
		_ = callDaemon(client, "replies.list", map[string]any{"controller_id": *tower, "limit": 50}, &replies)
		var towerIns []controller.Instruction
		for _, in := range snap.Instructions {
			if in.ControllerID == *tower {
				towerIns = append(towerIns, in)
			}
		}
		md = tui.FormatEventsMarkdown(*tw, towerIns, replies, events)
	default:
		return fmt.Errorf("--kind는 reply, report, log 중 하나여야 합니다")
	}

	if *outFile != "" {
		saved, err := tui.WriteExportFile(*outFile, "", md)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "마크다운을 저장했습니다: %s\n", saved)
	}
	if *copyClip {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		where, err := tui.Copier(ctx, md)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "마크다운을 복사했습니다(%s)\n", where)
	}
	if *outFile == "" && !*copyClip {
		_, err := io.WriteString(out, md)
		return err
	}
	return nil
}
