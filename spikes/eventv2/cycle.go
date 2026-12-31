package main

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
)

// The mock source lives only in the temporary ledger. Role messages
// contain no project path, approval token or project write operation.
const (
	approval    = "범위 승인 대기"
	testGate    = "사용자 테스트 대기"
	exhausted   = "수정 한도 도달"
	complete    = "테스트 통과"
	initialCode = "func sum(xs []int) int { n := xs[0]; for _, x := range xs[1:] { n += x }; return n }"
	fixedCode   = "func sum(xs []int) int { n := 0; for _, x := range xs { n += x }; return n }"
)

type basis struct {
	Stats  [4]string
	Hashes [4][32]byte
	Phases []phaseChoice
}

func (b basis) index(number string) int {
	return slices.IndexFunc(b.Phases, func(p phaseChoice) bool { return p.Number == number })
}

type phaseRun struct {
	InitialDesign                                   [32]byte
	Failures, Invalidations                         int
	Explained, DesignApproved, RequirementsApproved bool
	Mode, Phase, Stage, Reason                      string
	Docs                                            basis
	Fixes, Version, DesignCalls                     int
	Code, Feedback, Question, Answer, ReturnTo      string
	Proposal, Change                                string
	Impact                                          string
	ExternalConsent                                 bool
	NeedsConsent, Refresh                           bool
	ticket                                          string
}
type task struct {
	ID, Role, Phase, Title, Mode           string
	Version, Fixes                         int
	Code, Feedback, Question, Answer, Note string
	Ask                                    bool
}
type answer struct {
	ID, Kind, Text string
	Version        int
}

// Executed in the role's own terminal, not by the coordinator.
func (j task) perform() answer {
	r := answer{ID: j.ID, Version: j.Version}
	switch {
	case j.Ask:
		r.Kind, r.Text = "question", "빈 목록 결과는 0인가요?"
	case j.Role == "b":
		r.Kind, r.Text = "code", initialCode
		if j.Fixes > 0 {
			r.Text = fixedCode
		}
	case j.Role == "c":
		r.Kind, r.Text = "approve", "빈 목록과 일반 합계 확인"
		if j.Code != fixedCode {
			r.Kind, r.Text = "revise", "빈 목록에서 xs[0] 접근으로 실패합니다. 합계를 0에서 시작하세요."
		}
		if j.Mode == "limit" {
			r.Kind, r.Text = "revise", "오버플로 처리와 경계값 테스트가 누락됐습니다. 두 항목을 보완하세요."
		}
	case j.Role == "d":
		r.Kind, r.Text = j.Mode, "빈 목록의 합계는 0입니다."
	}
	return r
}

func (l *ledger) cycleStage(stage, why string) {
	c := l.Cycle
	c.Stage, c.Reason, c.ticket = stage, why, ""
	l.State, l.Reason = "cycle", why
	l.log(fmt.Sprintf("Phase %s · %s · %s", c.Phase, stage, why))
}
func (l *ledger) revise(why string) {
	c := l.Cycle
	c.Feedback = why
	if c.Fixes >= 3 {
		l.cycleStage(exhausted, why)
		return
	}
	c.Fixes++
	l.cycleStage("b", fmt.Sprintf("수정 %d/3 · %s", c.Fixes, why))
}
func (l *ledger) receive(a action) {
	c, r := l.Cycle, a.Reply
	if r == nil || l.State != "cycle" || a.Role != c.Stage || c.ticket == "" || r.ID != c.ticket || r.Version != c.Version {
		l.Held++
		l.log("이전·중복 응답 보류")
		return
	}
	switch c.Stage + ":" + r.Kind {
	case "b:question", "c:question":
		c.ReturnTo, c.Question = c.Stage, r.Text
		l.cycleStage("d", r.Text)
	case "d:explain":
		c.Explained = true
		c.Answer = r.Text
		l.cycleStage(c.ReturnTo, "설계 설명 · "+r.Text)
	case "d:design", "d:requirements":
		c.Proposal = strings.ToUpper(r.Kind) + ".md · " + r.Text
		c.NeedsConsent = r.Kind == "requirements"
		l.cycleStage(approval, "모의 변경 제안 · "+c.Proposal)
	case "b:code":
		c.Code = r.Text
		c.Version++
		l.cycleStage("c", fmt.Sprintf("변경본 v%d 검토", c.Version))
	case "c:revise":
		l.revise(r.Text)
	case "c:approve":
		l.cycleStage(testGate, fmt.Sprintf("v%d 리뷰 승인 · pass 통과 / fail 사유", c.Version))
	default:
		l.hold("역할 또는 응답 형식 확인 필요")
	}
}
func (l *ledger) dispatch(role string) *task {
	c := l.Cycle
	if l.State != "cycle" || c.ticket != "" || c.Stage != role || (role != "b" && role != "c" && role != "d") {
		return nil
	}
	c.ticket = rand.Text()
	if role == "d" {
		c.DesignCalls++
	}
	l.Attempt++
	l.log(fmt.Sprintf("%s 요청 · v%d", role, c.Version))
	ask := c.Fixes == 1 && c.Answer == "" && ((role == "b" && c.Mode == "explain") || (role == "c" && (c.Mode == "design" || c.Mode == "requirements")))
	job := &task{ID: c.ticket, Role: role, Phase: c.Phase, Title: printable(c.Docs.Phases[c.Docs.index(c.Phase)].Title),
		Version: c.Version, Mode: c.Mode, Fixes: c.Fixes, Ask: ask, Question: c.Question}
	// A design request carries the question, not the user's private note.
	if role != "d" {
		job.Code, job.Feedback, job.Answer, job.Note = c.Code, c.Feedback, c.Answer, l.Note
	}
	return job
}

func (c *phaseRun) invalidate() {
	if !c.Refresh {
		c.Invalidations++
	}
	c.Answer, c.Proposal, c.Change, c.Question, c.ReturnTo = "", "", "", "", ""
	c.NeedsConsent = c.ExternalConsent
	c.Refresh = true
}
func (l *ledger) cycleStep(a action) status {
	if l.Cycle == nil {
		if l.State != waiting || a.Basis == nil || a.Basis.index(a.Phase) < 0 {
			return status{Text: "문서와 시작 상태 확인 필요"}
		}
		mode := a.Detail
		if mode == "" {
			mode = "normal"
		}
		if !slices.Contains([]string{"normal", "limit", "explain", "design", "requirements"}, mode) {
			return status{Text: "cycle [normal | explain | design | requirements | limit]"}
		}
		l.Cycle = &phaseRun{InitialDesign: a.Basis.Hashes[1], Phase: a.Phase, Mode: mode, Docs: *a.Basis}
		l.cycleStage(approval, "모의 sum.go 변경 · approve 승인")
	}
	c := l.Cycle
	var job *task
	switch {
	case l.terminal():
		if a.Key == "result" {
			l.Held++
			l.log("종료 뒤 응답 보류")
		}
	case a.Key == "abort":
		c.ticket = ""
		l.State, l.Reason = stopped, "사용자 중단"
		l.log(stopped)
	case a.Key == "lost" || a.Key == "pause" || a.Key == "interrupt" || a.Key == "note":
		if a.Key == "note" {
			l.Note = printable(a.Detail)
			l.log("의견 갱신")
		}
		why := "사용자 개입 · resume 재개"
		if a.Key == "lost" {
			why = "연결 확인 필요 · " + a.Detail
		}
		l.hold(why)
	case a.Key == "ordinary":
		if c.Stage == "d" && c.ticket != "" {
			l.hold("일반 대화 개입 · idle 이후 resume")
		}
	case a.Basis == nil:
		c.invalidate()
		l.cycleStage(approval, "문서 확인 실패 · 복구 후 scope")
	case a.Basis.Hashes != c.Docs.Hashes || a.Basis.index(c.Phase) < 0:
		var changed []string
		for i, name := range documents {
			if c.Docs.Hashes[i] != a.Basis.Hashes[i] {
				impact := [4]string{"요구사항 동의 필요", "설계 답변 재검토", "단계 순서·범위 확인", "시험 기준 재확인"}
				changed = append(changed, name+" "+a.Basis.Stats[i]+" · "+impact[i])
				if name == "REQUIREMENTS.md" {
					c.ExternalConsent = true
				}
			}
		}
		if a.Basis.index(c.Phase) < 0 {
			changed = append(changed, "Phase 번호 없음")
		}
		c.Docs = *a.Basis
		c.invalidate()
		c.Impact = strings.Join(changed, ", ") + " · 기존 답변·승인 무효, 수정 횟수 유지"
		l.cycleStage(approval, "승인 만료 · scope로 재확인")
	case l.State == paused:
		if a.Key == "resume" {
			l.cycleStage(c.Stage, c.Reason)
		}
		if a.Key == "result" {
			l.Held++
			l.log("개입 뒤 응답 보류")
		}
	case a.Key == "scope" && c.Stage == approval:
		c.Refresh = false
		l.cycleStage(approval, "모의 sum.go 기준 재확인 · approve 승인")
	case a.Key == "accept" && c.NeedsConsent && !c.Refresh:
		c.NeedsConsent, c.ExternalConsent = false, false
		l.cycleStage(approval, "요구사항 제안 동의 · approve 범위 재승인")
	case a.Key == "approve" && c.Stage == approval && !c.NeedsConsent && !c.Refresh:
		c.Impact = ""
		if c.Proposal != "" {
			c.Answer = c.Proposal
			c.Change = c.Proposal
			c.DesignApproved = c.Mode == "design"
			c.RequirementsApproved = c.Mode == "requirements"
			c.Proposal = ""
			l.log("사용자 승인 · 모의 설계 반영 · " + c.Change)
		}
		l.cycleStage("b", "모의 sum.go 구현")
	case a.Key == "fetch":
		job = l.dispatch(a.Role)
	case a.Key == "result":
		l.receive(a)
	case a.Key == "fail" && c.Stage == testGate && a.Detail != "":
		c.Failures++
		l.revise(printable(a.Detail))
	case a.Key == "pass" && c.Stage == testGate:
		l.Completed = append(l.Completed, c.summary(true))
		l.Applied++
		l.log("사용자 테스트 통과 · Phase " + c.Phase)
		next := c.Docs.index(c.Phase) + 1
		if next >= len(c.Docs.Phases) {
			l.cycleStage(complete, "모든 선택 단계 확인")
		} else {
			*c = phaseRun{InitialDesign: c.Docs.Hashes[1], Phase: c.Docs.Phases[next].Number, Mode: c.Mode, DesignCalls: c.DesignCalls, Docs: c.Docs}
			l.Note = ""
			l.cycleStage(approval, "다음 Phase · approve 별도 승인")
		}
	}
	stage, reason := c.Stage, c.Reason
	if l.State == paused || l.State == stopped {
		stage, reason = l.State, l.Reason
	}
	out := status{Task: job, Active: true}
	if stage == "b" || stage == "c" || stage == "d" {
		if c.ticket == "" {
			out.Target = stage
		}
		stage = map[string]string{"b": "구현 B", "c": "리뷰 C", "d": "설계자"}[stage]
	}
	out.Bar = fmt.Sprintf("Phase %s · %s · 수정 %d/3", c.Phase, stage, c.Fixes)
	title := ""
	if i := c.Docs.index(c.Phase); i >= 0 {
		title = printable(c.Docs.Phases[i].Title)
	}
	out.Text = fmt.Sprintf("%s · 모의 sum.go · %s\n%s · 설계 호출 %d · 보류 %d\n%s", title, c.Mode, out.Bar, c.DesignCalls, l.Held, reason)
	if c.Impact != "" {
		out.Text += "\n" + c.Impact
	}
	if c.NeedsConsent && !c.Refresh {
		out.Text += "\n요구사항 변경 · accept 동의 후 approve 재승인"
	}
	if c.Proposal != "" {
		out.Text += "\n제안 · " + c.Proposal
	}
	if c.Answer != "" && c.Change == "" {
		out.Text += "\n설계 설명 · " + c.Answer
	}
	if c.Change != "" {
		out.Text += "\n모의 변경 · " + c.Change
	}
	if c.Feedback != "" {
		out.Text += "\n최근 반려 · " + c.Feedback
	}
	if c.Code != "" {
		out.Text += fmt.Sprintf("\nv%d · %s", c.Version, c.Code)
	}
	if l.Note != "" {
		out.Text += "\n의견 · " + l.Note
	}
	if a.Key == "timeline" {
		out.Text += "\n" + strings.Join(l.History, "\n")
	}
	return out
}
