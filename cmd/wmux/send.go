package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
	"github.com/superlucky84/wmux/internal/tui"
)

const sendHelp = `  send --tower ID --to A [--when now|response|completion] [--after B] 내용
                       지시 보내기 (응답 후·완료 후는 B의 현재 작업 기준, 기본은 A)
  goto --tower ID --to A [--pick]
                       A의 원래 pane으로 바로 이동 (--pick: 목록 팝업을 열어 선택)
  queue --tower ID [--to A] [--json] [--now 지시ID]
                       대기열과 전달 상태 (--now: 조건이 맞은 지시를 지금 보내기로 확인)
  replies --tower ID --to A [--json] [--copy N] [--confirm N]
                       최근 답변 (N번째를 복사하거나 그 답변으로 작업 완료 확인)`

func memberByAlias(client *transport.Client, tower, alias string) (controller.SessionRef, error) {
	var towers []controller.TowerSummary
	if err := callDaemon(client, "tower.list", struct{}{}, &towers); err != nil {
		return controller.SessionRef{}, err
	}
	for _, t := range towers {
		if t.ID != tower {
			continue
		}
		for _, s := range t.Sessions {
			if s.Alias == alias {
				if s.Epoch == 0 {
					return controller.SessionRef{}, fmt.Errorf("%s는 지금 관제 대상이 아닙니다(제외됨)", alias)
				}
				return controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}, nil
			}
		}
		return controller.SessionRef{}, fmt.Errorf("관제탑 %s에 별칭 %s인 세션이 없습니다", tower, alias)
	}
	return controller.SessionRef{}, fmt.Errorf("관제탑 %s가 없습니다", tower)
}

func runSend(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("send", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	to := flags.String("to", "", "대상 별칭")
	when := flags.String("when", "now", "now, response, completion")
	after := flags.String("after", "", "응답 후·완료 후의 기준 세션 별칭 (기본: 대상)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	body := strings.TrimSpace(strings.Join(flags.Args(), " "))
	if *tower == "" || *to == "" || body == "" {
		return fmt.Errorf("--tower, --to와 보낼 내용을 지정해 주세요")
	}
	conditions := map[string]controller.ConditionKind{"now": controller.Immediate, "response": "after_response", "completion": "after_task_completion"}
	condition, ok := conditions[*when]
	if !ok {
		return fmt.Errorf("--when은 now, response, completion 중 하나입니다")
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
	target, err := memberByAlias(client, *tower, *to)
	if err != nil {
		return err
	}
	var result map[string]string
	if condition == controller.Immediate {
		err = callDaemon(client, "instruction.direct", map[string]any{"controller_id": *tower, "target": target, "body": body}, &result)
	} else {
		source := target
		if *after != "" {
			if source, err = memberByAlias(client, *tower, *after); err != nil {
				return err
			}
		}
		err = callDaemon(client, "instruction.rule", map[string]any{"controller_id": *tower, "target": target, "body": body,
			"condition": condition, "source_session": source}, &result)
	}
	var coded *transport.Error
	if errors.As(err, &coded) && coded.Code == "delivery_unavailable" {
		return fmt.Errorf("%s\n그 CLI에 직접 입력하세요: wmux goto --tower %s --to %s 로 그 세션을 고른 목록을 엽니다", coded.Message, *tower, *to)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "등록했습니다: %s (%s)\n", result["instruction_id"], *when)
	return nil
}

// runGoto moves the client showing this pane directly to the session's pane through the installed wmux key
// binding (or opens the pre-selected list with --pick) (DESIGN 11.4, DC-50).
func runGoto(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("goto", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	to := flags.String("to", "", "갈 세션의 별칭")
	pick := flags.Bool("pick", false, "바로 이동 대신 목록 팝업에서 선택")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *tower == "" || *to == "" {
		return fmt.Errorf("--tower와 --to를 지정해 주세요")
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
	ref, err := memberByAlias(client, *tower, *to)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if *pick {
		if err := tui.GoTo(ctx, socket, pane, home, ref.SessionID); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s를 고른 목록을 열었습니다. Enter로 이동하세요.\n", *to)
		return err
	}
	if err := tui.JumpTo(ctx, socket, pane, home, "session:"+ref.SessionID); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s의 원래 pane으로 이동합니다.\n", *to)
	return err
}

func runQueue(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("queue", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	to := flags.String("to", "", "대상 별칭 (생략하면 전체)")
	asJSON := flags.Bool("json", false, "JSON 결과")
	now := flags.String("now", "", "조건이 맞은 지시를 지금 보내기로 확인 (지시 ID)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *tower == "" {
		return fmt.Errorf("--tower를 지정해 주세요")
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
	if *now != "" {
		// DC-48: confirm at the revision shown now (an edit in between is refused, so the user sees the new text).
		var list []controller.Instruction
		if err := callDaemon(client, "queue.list", map[string]any{"controller_id": *tower}, &list); err != nil {
			return err
		}
		for _, in := range list {
			if in.ID == *now {
				if err := callDaemon(client, "instruction.send_now", map[string]any{"controller_id": *tower, "instruction_id": in.ID,
					"revision": in.Revision}, nil); err != nil {
					return err
				}
				_, err := fmt.Fprintf(out, "%s를 지금 보내기로 확인했습니다. 대상이 준비되면 보냅니다.\n", in.ID)
				return err
			}
		}
		return fmt.Errorf("관제탑 %s에 지시 %s가 없습니다", *tower, *now)
	}
	params := map[string]any{"controller_id": *tower}
	if *to != "" {
		ref, err := memberByAlias(client, *tower, *to)
		if err != nil {
			return err
		}
		params["session_id"] = ref.SessionID
	}
	var list []controller.Instruction
	if err := callDaemon(client, "queue.list", params, &list); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(out, list)
	}
	if len(list) == 0 {
		fmt.Fprintln(out, "대기열이 비어 있습니다.")
	}
	fmt.Fprintln(out, "정렬: 대상별 순번(#)순 · 동률은 등록 시각, ID순")
	aliases := map[string]string{}
	var towers []controller.TowerSummary
	if callDaemon(client, "tower.list", struct{}{}, &towers) == nil {
		for _, tw := range towers {
			if tw.ID != *tower {
				continue
			}
			for _, s := range tw.Sessions {
				aliases[s.SessionID] = s.Alias
			}
		}
	}
	for _, in := range list {
		fmt.Fprintf(out, "#%-3d %s  %-16s %-22s %s\n", in.Position, in.ID, in.State, in.Condition, strings.Join(strings.Fields(in.Body), " "))
		fmt.Fprintln(out, "    등록", in.CreatedAt, in.SourceStatus())
		if in.AttachmentCount > 0 {
			fmt.Fprintf(out, "    첨부 답변 %d개\n", in.AttachmentCount)
		}
		if in.Handoff != nil {
			fmt.Fprintln(out, "    ", in.HandoffStatus())
		}
		if attr := controller.AttributeWait(in, aliases[in.Target.SessionID]); attr.Line != "" {
			fmt.Fprintf(out, "    대기: %s\n", attr.Line)
		} else if in.WaitReason != "" {
			fmt.Fprintf(out, "    보내지 않은 이유: %s\n", in.WaitReason)
		}
	}
	return nil
}

func runReplies(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("replies", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	to := flags.String("to", "", "세션 별칭")
	asJSON := flags.Bool("json", false, "JSON 결과")
	copyN := flags.Int("copy", 0, "N번째 답변을 복사")
	confirmN := flags.Int("confirm", 0, "N번째 답변으로 그 작업의 완료를 확인")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *tower == "" || *to == "" {
		return fmt.Errorf("--tower와 --to를 지정해 주세요")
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
	ref, err := memberByAlias(client, *tower, *to)
	if err != nil {
		return err
	}
	var list []controller.ReplyRecord
	if err := callDaemon(client, "replies.list", map[string]any{"controller_id": *tower, "session_id": ref.SessionID, "limit": 20}, &list); err != nil {
		return err
	}
	if *confirmN > 0 {
		if *confirmN > len(list) {
			return fmt.Errorf("답변이 %d개뿐입니다", len(list))
		}
		r := list[*confirmN-1]
		if err := callDaemon(client, "task.confirm", map[string]any{"controller_id": *tower, "task_run_id": r.TaskRunID, "reply_id": r.ReplyID}, nil); err != nil {
			return err
		}
		fmt.Fprintf(out, "작업 %s의 완료를 확인했습니다(답변 %s).\n", r.TaskRunID, r.ReplyID)
		return nil
	}
	if *copyN > 0 {
		if *copyN > len(list) {
			return fmt.Errorf("답변이 %d개뿐입니다", len(list))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		where, err := tui.Copier(ctx, list[*copyN-1].Content)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "복사했습니다(%s)\n", where)
		return nil
	}
	if *asJSON {
		return writeJSON(out, list)
	}
	if len(list) == 0 {
		fmt.Fprintln(out, "저장된 답변이 없습니다.")
	}
	for i, r := range list {
		state := string(r.TaskState)
		if r.TaskState == controller.TaskCompleted && r.CompletionEstimated {
			state += "(estimated)"
		}
		fmt.Fprintf(out, "%d. %s  %s  %s\n", i+1, r.CapturedAt, state, strings.Join(strings.Fields(r.Content), " "))
	}
	return nil
}
