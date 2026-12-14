package controller

import (
	"context"
	"database/sql"
	"fmt"
)

// RuleSource describes the task actually bound to a rule. The latest task is
// only a possible destination; reading a newer task never changes a rule.
type RuleSource struct {
	Alias       string     `json:"alias"`
	Member      SessionRef `json:"member"`
	Active      bool       `json:"active"`
	State       TaskState  `json:"state"`
	ReplyID     string     `json:"reply_id,omitempty"`
	Latest      string     `json:"latest"`
	LatestState TaskState  `json:"latest_state"`
}

func readSource(tx *sql.Tx, cid, id string) (*RuleSource, error) {
	var r RuleSource
	err := tx.QueryRow(`SELECT s.alias,t.session_id,t.membership_epoch,m.state='active',t.state,
 coalesce((SELECT reply_id FROM reply_snapshots WHERE task_run_id=t.task_run_id ORDER BY captured_at DESC,reply_id DESC LIMIT 1),''),
 n.task_run_id,n.state FROM task_runs t JOIN sessions s USING(session_id)
 JOIN memberships m ON m.session_id=t.session_id AND m.epoch=t.membership_epoch
 JOIN task_runs n ON n.task_run_id=(SELECT task_run_id FROM task_runs WHERE session_id=t.session_id AND membership_epoch=t.membership_epoch ORDER BY created_at DESC,rowid DESC LIMIT 1)
 WHERE t.task_run_id=? AND s.controller_id=?`, id, cid).Scan(&r.Alias, &r.Member.SessionID, &r.Member.Epoch, &r.Active, &r.State, &r.ReplyID, &r.Latest, &r.LatestState)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (in Instruction) SourceStatus() string {
	r := in.Source
	if r == nil {
		return ""
	}
	age := "최신 작업"
	if r.Latest != in.SourceTaskRunID {
		age = "이전 작업"
	}
	label := r.Alias + " · " + age
	if in.State != "waiting_condition" {
		return label + " · " + in.SourceTaskRunID
	}
	var reason string
	switch {
	case !r.Active:
		reason = "기준 세션 가입 종료"
	case r.State == TaskFailed:
		reason = "실패로 조건 충족 불가"
	case r.State == TaskCancelled:
		reason = "취소로 조건 충족 불가"
	case r.State == TaskNeedsInput:
		reason = "입력 대기"
	case r.State == TaskNeedsReconciliation:
		reason = "작업 상태 확인 필요"
	case r.State == TaskCompletionPending && in.Condition == AfterTaskCompletion:
		reason = "완료 확인 대기"
	default:
		reason = "응답 대기"
	}
	return label + " · " + reason + " · " + in.SourceTaskRunID
}

// RuleSelection pins both ends of a user action to the displayed snapshot.
type RuleSelection struct {
	ID          string    `json:"instruction_id"`
	Revision    int       `json:"revision"`
	Source      string    `json:"source"`
	Latest      string    `json:"latest"`
	LatestState TaskState `json:"latest_state"`
	Reply       string    `json:"reply_id"`
}

func (in Instruction) Selection() RuleSelection {
	r := in.Source
	return RuleSelection{in.ID, in.Revision, in.SourceTaskRunID, r.Latest, r.LatestState, r.ReplyID}
}

func (sel RuleSelection) checked(tx *sql.Tx, cid string) (Instruction, error) {
	in, err := loadInstruction(tx, cid, sel.ID)
	if err != nil {
		return in, err
	}
	if in.State != "waiting_condition" || in.Condition != AfterTaskCompletion || in.Source == nil || sel != in.Selection() {
		return in, fmt.Errorf("%w: 지시나 작업이 바뀌었습니다. 다시 확인해 주세요", ErrRevisionConflict)
	}
	if !in.Source.Active {
		return in, ErrStaleMembership
	}
	return in, nil
}

func (s *Service) RuleReply(ctx context.Context, cid string, sel RuleSelection) (ReplyRecord, error) {
	var r ReplyRecord
	err := s.tx(ctx, func(tx *sql.Tx) error {
		in, err := sel.checked(tx, cid)
		if err != nil {
			return err
		}
		if sel.Reply == "" {
			return fmt.Errorf("%w: 이 작업에 저장된 답변이 없습니다", ErrNotFound)
		}
		r = ReplyRecord{TaskRunID: sel.Source, ReplyID: sel.Reply, TaskState: in.Source.State, SessionID: in.Source.Member.SessionID, Epoch: in.Source.Member.Epoch}
		return tx.QueryRow("SELECT content,truncated,captured_at FROM reply_snapshots WHERE reply_id=? AND task_run_id=?", sel.Reply, sel.Source).Scan(&r.Content, &r.Truncated, &r.CapturedAt)
	})
	return r, err
}

func (s *Service) Rebind(ctx context.Context, cid string, sel RuleSelection) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		in, err := sel.checked(tx, cid)
		if err != nil {
			return err
		}
		if sel.Source == sel.Latest || sel.LatestState == TaskCancelled || sel.LatestState == TaskFailed {
			return fmt.Errorf("%w: 옮길 수 있는 새 작업이 없습니다", ErrInvalid)
		}
		if err := requireActive(tx, cid, in.Target); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE instructions SET source_task_run_id=?,revision=revision+1,updated_at=? WHERE instruction_id=?", sel.Latest, s.stamp(), sel.ID); err != nil {
			return err
		}
		if err := s.event(tx, cid, "instruction.rebound", sel.ID, map[string]any{"instruction_id": sel.ID, "previous": sel.Source, "source_task_run_id": sel.Latest, "revision": sel.Revision + 1}); err != nil {
			return err
		}
		if sel.LatestState == TaskCompleted {
			var reply string
			if err := tx.QueryRow("SELECT completion_reply FROM task_runs WHERE task_run_id=?", sel.Latest).Scan(&reply); err != nil {
				return err
			}
			return s.fireConditions(tx, cid, sel.Latest, AfterTaskCompletion, reply)
		}
		return nil
	})
}
