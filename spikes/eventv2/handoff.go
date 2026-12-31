package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
)

// Only fixture facts enter the report. Do not interpolate model text, titles,
// prompt history, rejected code, paths, or the user's test notes.
func (c *phaseRun) summary(passed bool) string {
	review, test := "미완료", "미통과"
	if passed || c.Stage == testGate {
		review = "승인"
	}
	if passed {
		test = "통과"
	}
	decision := "설계 변경 없음"
	if c.Explained {
		decision = "빈 목록의 합계 0 확인"
	}
	if c.DesignApproved {
		decision = "빈 목록 오류 방지를 위해 DESIGN.md 모의 변경 승인 · 합계 0"
	}
	if c.RequirementsApproved {
		decision = "빈 목록 오류 방지를 위해 REQUIREMENTS.md 모의 변경 동의 · 합계 0"
	}
	if c.Invalidations > 0 {
		decision += fmt.Sprintf(" · 문서 변경/확인 실패로 기존 판단 %d회 무효화", c.Invalidations)
	}
	change := "미구현"
	if c.Code == fixedCode {
		change = "첫 원소 접근을 제거하고 0에서 누적"
	} else if c.Code == initialCode {
		change = "첫 원소로 초기화 · 빈 목록 오류"
	}
	return fmt.Sprintf("- Phase %s · sum.go v%d · %s · 수정 %d/3 · 리뷰 %s · 사용자 테스트 %s (실패 %d회)\n  - %s · 설계 기준 %x → %x\n", c.Phase, c.Version, change, c.Fixes, review, test, c.Failures, decision, c.InitialDesign[:6], c.Docs.Hashes[1][:6])
}

func (l *ledger) record() status {
	c := l.Cycle
	if c == nil || c.ticket != "" {
		return status{}
	}
	body := "# 이벤트 V2 모의 인계\n\n실제 코드·문서 변경 및 실모델 검증 없음. 테스트는 사용자 입력 기준.\n\n" + strings.Join(l.Completed, "")
	remaining := "선택한 단계 통과 · 실제 구현과 검증 필요"
	if c.Stage != complete {
		body += c.summary(false)
		remaining = "현재 Phase 미완료 · " + map[string]string{approval: "범위 재확인", testGate: "사용자 테스트 필요", exhausted: "수정 한도 도달 · 경계값과 오버플로 검토 필요", "b": "구현 대기", "c": "리뷰 대기", "d": "설계 확인 필요"}[c.Stage]
		if c.NeedsConsent {
			remaining += " · 요구사항 동의 필요"
		}
		if l.State == stopped || l.State == paused {
			remaining += " · " + l.State
		}
	}
	return status{Text: body + fmt.Sprintf("\n설계 호출 %d회 · 남은 작업 · %s\n", c.DesignCalls, remaining), Basis: &c.Docs}
}

type handoff struct {
	path, body, target string
	sent               map[string]bool
	reviewed           bool
}

func (d *lab) recipient(ctx context.Context) (string, string, error) {
	if reason := d.readiness(ctx); reason != "" {
		return "", "", errors.New(reason)
	}
	if d.plan.External {
		o, err := d.observe(ctx)
		if err != nil || o.activity != controller.ActivityIdle {
			return "", "", errors.New("일반 설계자 상태 확인 · 대화 종료 후 idle")
		}
		return "designer", "일반 설계자 A " + o.who.binding.PaneID, nil
	}
	return "d", "새 설계자 D " + d.team.members["d"].pane.ID, nil
}

func (d *lab) handoffCommand(ctx context.Context, key string) string {
	h := &d.report
	reviewed := h.reviewed
	h.reviewed = false
	s, err := d.monitor.call(action{Key: "record"})
	if err != nil || s.Basis == nil {
		return "모의 Phase 시작 후 응답 대기가 끝나면 다시 확인하세요"
	}
	if key == "report" {
		root := d.plan.reports
		if root == "" {
			root = filepath.Join(d.scratch, "reports")
		}
		if err := store.EnsurePrivateDir(root); err != nil {
			return err.Error()
		}
		path := filepath.Join(root, rand.Text(), "HANDOFF.md")
		if err := store.WritePrivateFile(path, []byte(s.Text)); err != nil {
			return err.Error()
		}
		h.path, h.body = path, s.Text
		return "기록 저장 · " + path + "\nhandoff 대상과 내용 확인"
	}
	if d.detached {
		return "전달 보류 · 외부 설계자 연결 해제"
	}
	if h.path == "" || h.body != s.Text {
		return "report로 최신 기록을 먼저 생성하세요"
	}
	if h.sent[h.body] {
		return "이미 전달 시도한 기록 · 재전송 차단"
	}
	data, err := os.ReadFile(h.path)
	if err != nil || string(data) != h.body {
		return "기록 변경 · report로 다시 생성하세요"
	}
	v, err := inspectPlan(*d.plan)
	if err != nil || v.hashes != s.Basis.Hashes {
		return "문서 변경 · 전달 보류"
	}
	name, target, err := d.recipient(ctx)
	if err != nil {
		return "전달 보류 · " + err.Error()
	}
	if key == "handoff" {
		h.target, h.reviewed = target, true
		return "대상 · " + target + "\n" + h.body + "deliver 입력 시 한 번 전달"
	}
	if !reviewed || target != h.target {
		return "handoff로 대상과 내용을 확인하세요"
	}
	if h.sent == nil {
		h.sent = make(map[string]bool)
	}
	h.sent[h.body] = true
	if err := d.push(name, delivery{Handoff: h.body}); err != nil {
		return "전달 불명 · 재전송 차단"
	}
	return "인계 전달 확인 · " + target
}
