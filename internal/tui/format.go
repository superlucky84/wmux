package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
)

// activityLabel is the Korean label of an observed activity.
func activityLabel(a controller.Activity) string {
	switch a {
	case controller.ActivityIdle:
		return "대기"
	case controller.ActivityWorking:
		return "작업 중"
	case "waiting_input":
		return "질문 대기"
	case "waiting_permission":
		return "권한 대기"
	case controller.ActivityError:
		return "오류"
	case controller.ActivityDisconnected:
		return "연결 끊김"
	case controller.ActivityExited:
		return "CLI 종료"
	}
	return "불명"
}

func shortProject(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	base := filepath.Base(path)
	if base == "." || base == "/" {
		return path
	}
	return base
}

func tildePath(path string) string {
	if path == "" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if path == home {
			return "~"
		}
		if strings.HasPrefix(path, home+string(filepath.Separator)) {
			return "~" + strings.TrimPrefix(path, home)
		}
	}
	return path
}

var nowFunc = time.Now

// relativeAge formats an RFC3339Nano timestamp as a compact Korean relative elapsed string.
func relativeAge(stamp string, now time.Time) string {
	if stamp == "" {
		return ""
	}
	ts, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return ""
	}
	d := now.Sub(ts)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "방금"
	case d < time.Hour:
		return fmt.Sprintf("%d분 전", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d시간 전", int(d/time.Hour))
	default:
		return fmt.Sprintf("%d일 전", int(d/(24*time.Hour)))
	}
}

func isUnreadReply(s controller.SessionSummary) bool {
	return s.Epoch > 0 && !s.PairingPending && s.Activity == controller.ActivityIdle && s.UnreadReply
}

func sessionActivityLabel(s controller.SessionSummary) string {
	if s.Epoch == 0 {
		return "제외됨"
	}
	if s.PairingPending {
		return controller.PairingWaitReason
	}
	if s.Activity == controller.ActivityIdle {
		if s.UnreadReply {
			return "새 응답"
		}
		if s.TaskState == controller.TaskCompleted {
			if s.TaskCompletionEstimated {
				return "작업 완료(추정)"
			}
			return "작업 완료"
		}
		return "대기"
	}
	return activityLabel(s.Activity)
}

func sessionActivityDisplay(s controller.SessionSummary) string {
	label := sessionActivityLabel(s)
	if s.Epoch > 0 && !s.PairingPending && s.Activity == controller.ActivityIdle {
		if age := relativeAge(s.LastReplyAt, nowFunc()); age != "" {
			return label + " · " + age
		}
	}
	return label
}

// needsAttention reports activities the user must act on in the original CLI.
func needsAttention(a controller.Activity) bool {
	return a == "waiting_input" || a == "waiting_permission" || a == controller.ActivityError
}

func instructionStateLabel(state string) string {
	switch state {
	case "registered":
		return "대기"
	case "waiting_condition":
		return "조건 대기"
	case "waiting_target":
		return "보류"
	case "dispatching":
		return "전송 중"
	case "accepted":
		return "접수"
	case "started":
		return "시작"
	case "not_sent":
		return "안 보냄"
	case "delivery_unknown":
		return "결과 불명"
	case "cancelled":
		return "취소"
	}
	return state
}

func originLabel(o controller.Origin) string {
	switch o {
	case controller.OriginUserDirect:
		return "직접"
	case controller.OriginUserRelay:
		return "중계"
	case controller.OriginUserRule:
		return "규칙"
	case controller.OriginMainPlan:
		return "메인"
	case controller.OriginAutonomous:
		return "자율"
	}
	return string(o)
}

func conditionLabel(c controller.ConditionKind) string {
	switch c {
	case controller.Immediate:
		return "지금"
	case "after_response":
		return "응답 후"
	case "after_task_completion":
		return "완료 후"
	}
	return string(c)
}

func providerLabel(p string) string {
	switch p {
	case "codex":
		return "Codex"
	case "claude":
		return "Claude"
	case "antigravity":
		return "Antigravity"
	}
	return p
}

func sessionSortLabel(mode controller.SessionSort) string {
	switch mode {
	case controller.SessionSortTmux:
		return "tmux 세션별"
	case controller.SessionSortProject:
		return "프로젝트별"
	case controller.SessionSortRecent:
		return "최근 응답순"
	case controller.SessionSortManual:
		return "수동 순서"
	default:
		return "초대순"
	}
}

func sessionSortShortLabel(mode controller.SessionSort) string {
	switch mode {
	case controller.SessionSortTmux:
		return "tmux별"
	case controller.SessionSortProject:
		return "프로젝트별"
	case controller.SessionSortRecent:
		return "최근순"
	case controller.SessionSortManual:
		return "수동순"
	default:
		return "초대순"
	}
}

func nextSessionSort(mode controller.SessionSort) controller.SessionSort {
	switch mode {
	case controller.SessionSortCreated, "":
		return controller.SessionSortTmux
	case controller.SessionSortTmux:
		return controller.SessionSortProject
	case controller.SessionSortProject:
		return controller.SessionSortRecent
	case controller.SessionSortRecent:
		return controller.SessionSortManual
	default:
		return controller.SessionSortCreated
	}
}

func parseSessionSort(raw string) (controller.SessionSort, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "created", "default", "초대", "초대순", "기본":
		return controller.SessionSortCreated, true
	case "tmux", "session", "세션", "세션별", "tmux별":
		return controller.SessionSortTmux, true
	case "project", "proj", "dir", "프로젝트", "프로젝트별":
		return controller.SessionSortProject, true
	case "recent", "reply", "latest", "최근", "최근순", "응답", "응답순", "최근응답순":
		return controller.SessionSortRecent, true
	case "manual", "custom", "수동", "수동순", "직접":
		return controller.SessionSortManual, true
	}
	return "", false
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func clock(stamp string) string {
	t, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return "--:--:--"
	}
	return t.Local().Format("15:04:05")
}

func fullClock(stamp string) string {
	t, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return stamp
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

// eventNames resolves IDs in event bodies to what the user knows: aliases, instruction text, and reply previews.
type eventNames struct {
	aliases      map[string]string // session_id -> alias
	instructions map[string]controller.Instruction
	taskSession  map[string]string // task_run_id -> session_id
	replies      map[string]controller.ReplyRecord
}

func (n eventNames) alias(sessionID string) string {
	if a, ok := n.aliases[sessionID]; ok {
		return a
	}
	return "?"
}

// clipReplyPreview formats up to maxLines non-empty lines of a captured reply for inline timeline display.
func clipReplyPreview(content string, maxLines, lineLimit int) []string {
	var out []string
	for _, raw := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		out = append(out, clip(trimmed, lineLimit))
		if len(out) >= maxLines {
			break
		}
	}
	return out
}

// describe turns one event into a timeline entry, including sent instruction text and reply previews when loaded.
func (n eventNames) describe(e controller.Event) string {
	var b struct {
		Session       controller.SessionRef `json:"session"`
		Alias         string                `json:"alias"`
		OldAlias      string                `json:"old_alias"`
		Provider      string                `json:"provider"`
		Activity      controller.Activity   `json:"activity"`
		TaskRunID     string                `json:"task_run_id"`
		ReplyID       string                `json:"reply_id"`
		To            string                `json:"to"`
		Reason        string                `json:"reason"`
		Paused        bool                  `json:"paused"`
		Enabled       bool                  `json:"enabled"`
		Held          int                   `json:"held_instructions"`
		InstructionID string                `json:"instruction_id"`
		Target        controller.SessionRef `json:"target"`
		Condition     string                `json:"condition"`
		State         string                `json:"state"`
		Resolution    string                `json:"resolution"`
		Basis         string                `json:"basis"`
		ProjectRoot   string                `json:"project_root"`
	}
	json.Unmarshal(e.Body, &b)
	session := b.Session.SessionID
	if session == "" && strings.HasPrefix(e.Kind, "session.") {
		session = e.Subject
	}
	who := n.alias(session)
	instruction := func() string {
		id := b.InstructionID
		if id == "" {
			id = e.Subject
		}
		in, ok := n.instructions[id]
		if !ok {
			return "지시 " + id
		}
		return n.alias(in.Target.SessionID) + "에 보낸 지시 \"" + clip(in.Body, 30) + "\""
	}
	task := func() string {
		id := b.TaskRunID
		if id == "" {
			id = e.Subject
		}
		return n.alias(n.taskSession[id])
	}
	var line string
	switch e.Kind {
	case "controller.created":
		line = "관제탑을 만들었습니다"
	case "controller.deleted":
		line = "관제탑을 삭제했습니다"
	case "controller.automation":
		if b.Paused {
			line = "자동화 일시정지 (" + b.Reason + ")"
		} else {
			line = "자동화 재개"
		}
	case "controller.sharing":
		var sh struct {
			Enabled   bool `json:"sharing_enabled"`
			Cancelled int  `json:"cancelled_autonomous"`
		}
		json.Unmarshal(e.Body, &sh)
		if sh.Enabled {
			line = "공유 켬 · 에이전트가 wmux peers·tell·handoff·report·inbox를 씁니다"
		} else {
			line = fmt.Sprintf("공유 끔 · 넘기지 않은 자율 메시지 %d개 취소", sh.Cancelled)
		}
	case "controller.main_set":
		var m struct {
			Provider string `json:"main_provider"`
			Model    string `json:"main_model"`
		}
		json.Unmarshal(e.Body, &m)
		line = "메인 에이전트를 정했습니다: " + mainLabel(m.Provider, m.Model)
	case "controller.main_read_replies":
		if b.Enabled {
			line = "메인 답변 읽기 켬 · 세션별 최신 답변 요약(최대 2KB)을 메인에 전달"
		} else {
			line = "메인 답변 읽기 끔 · 답변 원문 비노출"
		}
	case "controller.auto_complete":
		var ac struct {
			Enabled  bool `json:"enabled"`
			AfterSec int  `json:"after_sec"`
		}
		json.Unmarshal(e.Body, &ac)
		if ac.Enabled {
			line = fmt.Sprintf("자동 완료 켬 · 응답 후 유휴 %d초 지속 시 추정 완료 (기존 대기 작업 미소급)", ac.AfterSec)
		} else {
			line = "자동 완료 끔 · 수동 완료 확인(y)만 사용"
		}
	case "controller.relay_config":
		var rc struct {
			AutoRelay    bool `json:"auto_relay"`
			ThresholdPct int  `json:"threshold_pct"`
			AutoPromote  bool `json:"auto_promote"`
		}
		json.Unmarshal(e.Body, &rc)
		line = fmt.Sprintf("릴레이 설정 변경 · 자동 릴레이 %s(%d%%) · 자동 승격 %s", onOffKorean(rc.AutoRelay), rc.ThresholdPct, onOffKorean(rc.AutoPromote))
	case "controller.relay_reset":
		line = "자동 릴레이 회로 차단기 정지 해제"
	case "relay.draining":
		var dr struct {
			SourceAlias string `json:"source_alias"`
			TargetAlias string `json:"target_alias"`
			Detail      string `json:"detail"`
		}
		json.Unmarshal(e.Body, &dr)
		line = fmt.Sprintf("자동 릴레이 정리 요청 · %s → %s (%s)", dr.SourceAlias, dr.TargetAlias, dr.Detail)
	case "relay.completed":
		var rc struct {
			SourceAlias string `json:"source_alias"`
			TargetAlias string `json:"target_alias"`
			Graceful    bool   `json:"graceful"`
			HopNumber   int    `json:"hop_number"`
		}
		json.Unmarshal(e.Body, &rc)
		if rc.Graceful {
			if rc.SourceAlias != "" && rc.TargetAlias != "" {
				line = fmt.Sprintf("자동 릴레이 선제 인계 완료 · %s → %s", rc.SourceAlias, rc.TargetAlias)
			} else {
				line = "자동 릴레이 선제 인계 완료"
			}
		} else {
			line = fmt.Sprintf("자동 릴레이 완료(#%d) · %s → %s", rc.HopNumber, rc.SourceAlias, rc.TargetAlias)
		}
	case "relay.halted":
		var rh struct {
			Detail     string `json:"detail"`
			HaltReason string `json:"halt_reason"`
		}
		json.Unmarshal(e.Body, &rh)
		msg := rh.Detail
		if msg == "" {
			msg = rh.HaltReason
		}
		line = "⚠ 자동 릴레이 정지 · " + msg
	case "handoff.auto_promoted":
		var ap struct {
			FromAlias string `json:"from_alias"`
			ToAlias   string `json:"to_alias"`
			Report    string `json:"report"`
		}
		json.Unmarshal(e.Body, &ap)
		if ap.Report == "true" || ap.ToAlias == "" {
			line = fmt.Sprintf("자동 승격 완료 · %s 최종 보고", ap.FromAlias)
		} else {
			line = fmt.Sprintf("자동 승격 완료 · %s → %s 인계", ap.FromAlias, ap.ToAlias)
		}
	case "controller.session_sort":
		var ss struct {
			Mode controller.SessionSort `json:"session_sort"`
		}
		json.Unmarshal(e.Body, &ss)
		line = "세션 목록 정렬 변경: " + sessionSortLabel(ss.Mode)
	case "controller.autonomy_limit":
		var l struct {
			Limit int `json:"limit"`
		}
		json.Unmarshal(e.Body, &l)
		line = fmt.Sprintf("자율 대화 왕복 한도 %d", l.Limit)
	case "conversation.stopped":
		var c struct {
			Sessions []string `json:"sessions"`
			Limit    int      `json:"limit"`
		}
		json.Unmarshal(e.Body, &c)
		names := make([]string, len(c.Sessions))
		for i, id := range c.Sessions {
			names[i] = n.alias(id)
		}
		line = fmt.Sprintf("자율 대화 %s 왕복 한도 %d에 이르러 멈춤 (wmux sharing reset으로 다시 열기)", strings.Join(names, "↔"), c.Limit)
	case "conversation.reset":
		line = "멈춘 자율 대화를 다시 열었습니다"
	case "session.invited":
		line = b.Alias + " 참여 (" + providerLabel(b.Provider) + ")"
	case "session.renamed":
		if b.OldAlias != "" && b.Alias != "" {
			line = b.OldAlias + " → " + b.Alias + " 이름 변경"
		} else {
			line = who + " 이름 변경"
		}
	case "session.role_updated":
		var sr struct {
			Alias string `json:"alias"`
			Role  string `json:"role"`
		}
		json.Unmarshal(e.Body, &sr)
		name := sr.Alias
		if name == "" {
			name = who
		}
		if sr.Role == "" {
			line = name + " 역할 해제"
		} else {
			line = name + " 역할 설정: [" + sr.Role + "]"
		}
	case "session.moved":
		var sm struct {
			Alias string `json:"alias"`
			Index int    `json:"index"`
		}
		json.Unmarshal(e.Body, &sm)
		name := sm.Alias
		if name == "" {
			name = who
		}
		line = fmt.Sprintf("%s 세션 위치 이동 (#%d)", name, sm.Index+1)
	case "session.excluded":
		line = fmt.Sprintf("%s 관제에서 제외 · 보류한 지시 %d", who, b.Held)
	case "session.retired":
		name := b.Alias
		if name == "" {
			name = who
		}
		line = name + " 세션을 목록에서 삭제했습니다"
	case "session.rejoined":
		line = fmt.Sprintf("%s 다시 참여 (세대 %d)", who, b.Session.Epoch)
	case "session.resumed":
		line = fmt.Sprintf("%s 원래 대화로 다시 열림 (세대 %d)", who, b.Session.Epoch)
	case "session.restarted":
		line = fmt.Sprintf("%s 재시작 (세대 %d)", who, b.Session.Epoch)
	case "session.receive_enabled":
		line = who + " 대화에서 관제 지시 수신을 켰습니다"
	case "session.pairing_issued":
		line = who + " 대화 연결 코드 발급"
	case "session.pairing_claimed":
		line = who + " 대화 연결 확인 중"
	case "session.paired":
		line = who + " 대화 연결됨"
	case "session.pairing_rejected":
		line = who + " 대화 연결 거절: " + b.Reason
	case "session.observed":
		line = who + " " + activityLabel(b.Activity)
	case "task.started":
		line = who + " 작업 시작"
	case "task.state":
		line = task() + " 작업 " + taskStateLabel(controller.TaskState(b.To))
	case "task.response_ready":
		line = task() + " 응답 종료 · 답변 저장"
		if b.ReplyID != "" {
			if rep, ok := n.replies[b.ReplyID]; ok {
				if preview := clipReplyPreview(rep.Content, 3, 76); len(preview) > 0 {
					var sb strings.Builder
					sb.WriteString(clock(e.CreatedAt) + "  " + line)
					for _, p := range preview {
						sb.WriteString("\n          │ " + p)
					}
					return sb.String()
				}
			}
		}
	case "task.completed":
		var tc struct {
			AutoCompleted bool `json:"auto_completed"`
			Estimated     bool `json:"estimated"`
			IdleSeconds   int  `json:"idle_seconds"`
		}
		json.Unmarshal(e.Body, &tc)
		line = task() + " 작업 완료"
		if tc.Estimated || tc.AutoCompleted {
			line += " · 자동 완료(추정"
			if tc.IdleSeconds > 0 {
				line += fmt.Sprintf(" · 유휴 %d초", tc.IdleSeconds)
			}
			line += ")"
		}
	case "instruction.registered":
		id := b.InstructionID
		if id == "" {
			id = e.Subject
		}
		if in, ok := n.instructions[id]; ok && strings.TrimSpace(in.Body) != "" {
			line = "→ " + n.alias(b.Target.SessionID) + "에게 지시 (" + conditionLabel(controller.ConditionKind(b.Condition)) + "): \"" + clip(in.Body, 64) + "\""
		} else {
			line = "→ " + n.alias(b.Target.SessionID) + "에 지시 등록 (" + conditionLabel(controller.ConditionKind(b.Condition)) + ")"
		}
	case "handoff.registered":
		var b struct {
			PromotedReplyID string `json:"promoted_reply_id"`
		}
		json.Unmarshal(e.Body, &b)
		line = instruction() + " · 다음 담당자에게 인계 등록"
		if b.PromotedReplyID != "" {
			line += " (마지막 답변 승격)"
		}
	case "handoff.reported":
		var b struct {
			PromotedReplyID  string `json:"promoted_reply_id"`
			ReplacedPromoted string `json:"replaced_promoted"`
		}
		json.Unmarshal(e.Body, &b)
		line = instruction() + " · 최종 보고 도착"
		if b.PromotedReplyID != "" {
			line += " (마지막 답변 승격)"
		}
		if b.ReplacedPromoted != "" {
			line += " (담당자 보고가 승격본을 대체)"
		}
	case "instruction.rebound":
		line = instruction() + " · 최신 작업으로 기준 이동"
	case "instruction.condition_met":
		line = instruction() + " 조건 충족"
	case "instruction.condition_unreachable":
		line = instruction() + " 조건을 이룰 수 없음: " + b.Reason
	case "instruction.edited":
		line = instruction() + " 수정"
	case "instruction.cancelled":
		line = instruction() + " 취소"
	case "instruction.moved":
		line = instruction() + " 순서 변경"
	case "instruction.retry":
		line = instruction() + " 다시 보내기"
	case "instruction.confirm_needed":
		line = n.alias(b.Target.SessionID) + "에 보낼 지시의 조건이 맞음 · 확인하면 보냄 (대기열에서 s)"
	case "instruction.confirmed":
		line = instruction() + " 지금 보내기 확인"
	case "instruction.started":
		line = instruction() + " 시작됨"
	case "dispatch.receive_claimed":
		line = instruction() + " 수신 확인 중"
	case "dispatch.started":
		line = instruction() + " 전송 중"
	case "dispatch.settled", "dispatch.recovered":
		line = instruction() + " " + instructionStateLabel(b.State)
		if b.Reason == providers.HeldReason {
			line = instruction() + " · 작업 중에 전달함, 지금 작업이 끝나면 처리"
		} else if b.Reason != "" {
			line += " (" + clip(b.Reason, 60) + ")"
		}
	case "dispatch.held_expired":
		line = instruction() + " · 작업 중에 맡겼지만 시작되지 않음 · 대기열에서 받음/안 받음 정리"
	case "dispatch.resolved":
		line = instruction() + " 사용자 정리: " + b.Resolution
	case "main.message":
		var m struct {
			Role string `json:"role"`
			Text string `json:"text"`
		}
		json.Unmarshal(e.Body, &m)
		who := map[string]string{"user": "나", "main": "메인", "system": "알림"}[m.Role]
		line = who + " · " + strings.TrimSpace(m.Text)
	case "main.proposed":
		line = "메인 제안 " + e.Subject + " · 확인을 기다립니다 (Ctrl+G, m)"
	case "main.confirmed":
		var mc struct {
			SelectedCount int  `json:"selected_count"`
			TotalCount    int  `json:"total_count"`
			Edited        bool `json:"edited"`
		}
		json.Unmarshal(e.Body, &mc)
		line = "제안 " + e.Subject + " 등록"
		if mc.TotalCount > 0 && (mc.SelectedCount < mc.TotalCount || mc.Edited) {
			var tags []string
			if mc.SelectedCount < mc.TotalCount {
				tags = append(tags, fmt.Sprintf("%d/%d개 선택", mc.SelectedCount, mc.TotalCount))
			}
			if mc.Edited {
				tags = append(tags, "수정 포함")
			}
			line += " (" + strings.Join(tags, " · ") + ")"
		}
	case "main.rejected":
		line = "제안 " + e.Subject + " 취소"
	case "launch.requested":
		line = "새 세션 실행 요청 " + b.Alias
	case "launch.spawned", "launch.bound", "launch.failed":
		line = "새 세션 " + b.Alias + " " + map[string]string{"launch.spawned": "pane 생성", "launch.bound": "참여",
			"launch.failed": "실패: " + clip(b.Reason, 60)}[e.Kind]
	default:
		line = e.Kind
	}
	return clock(e.CreatedAt) + "  " + line
}

func replyTaskStateLabel(r controller.ReplyRecord) string {
	if r.TaskState == controller.TaskCompleted && r.CompletionEstimated {
		return "완료(추정)"
	}
	return taskStateLabel(r.TaskState)
}

func taskStateLabel(s controller.TaskState) string {
	switch s {
	case controller.TaskQueued:
		return "대기"
	case controller.TaskActive:
		return "진행"
	case controller.TaskNeedsInput:
		return "입력 필요"
	case controller.TaskCompletionPending:
		return "완료 확인 대기"
	case controller.TaskCompleted:
		return "완료"
	case controller.TaskFailed:
		return "실패"
	case controller.TaskCancelled:
		return "취소"
	case controller.TaskNeedsReconciliation:
		return "상태 확인 필요"
	}
	return string(s)
}

// learn records IDs an event introduces, so later lines can name them.
func (n eventNames) learn(e controller.Event) {
	var b struct {
		Session   controller.SessionRef `json:"session"`
		Alias     string                `json:"alias"`
		TaskRunID string                `json:"task_run_id"`
	}
	json.Unmarshal(e.Body, &b)
	if e.Kind == "session.invited" && b.Alias != "" {
		n.aliases[b.Session.SessionID] = b.Alias
	}
	if b.TaskRunID != "" && b.Session.SessionID != "" {
		n.taskSession[b.TaskRunID] = b.Session.SessionID
	}
}
