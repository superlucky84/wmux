package controller

import (
	"fmt"
	"strings"

	"github.com/superlucky84/wmux/internal/providers"
)

// WaitAttribution describes who is currently blocking a queued or awaiting-handoff instruction,
// standardized into a single human- and machine-readable line across TUI, CLI, and main agent snapshots.
type WaitAttribution struct {
	Owner string `json:"owner,omitempty"` // "human", "agent", "system"
	Line  string `json:"line,omitempty"`
}

// AttributeWait classifies why an instruction is currently waiting or blocked and names who must act next.
func AttributeWait(in Instruction, targetAlias string) WaitAttribution {
	if targetAlias == "" {
		targetAlias = in.Target.SessionID
	}
	if in.AwaitingHandoff() {
		if in.HandoffAsking {
			then := "끝나면 wmux report --for " + in.ID
			if len(in.Handoff.Steps) > 0 {
				then = "끝나면 wmux handoff --for " + in.ID + " → " + in.Handoff.Steps[0].Target
			}
			return WaitAttribution{
				Owner: "human",
				Line:  fmt.Sprintf("? 에이전트 %s가 사용자에게 묻고 멈춤: 원래 pane에서 답하면 이어서 진행, %s [h 재요청 · p 마지막 답변 승격]", targetAlias, then),
			}
		}
		if len(in.Handoff.Steps) > 0 {
			cmd := "wmux handoff --for " + in.ID
			nextTarget := in.Handoff.Steps[0].Target
			if in.MissedHandoff {
				return WaitAttribution{
					Owner: "agent",
					Line:  fmt.Sprintf("⚠ 에이전트 %s 인계 누락 의심: %s → %s 실행 필요 [h 재요청 · p 마지막 답변 승격]", targetAlias, cmd, nextTarget),
				}
			}
			return WaitAttribution{
				Owner: "agent",
				Line:  fmt.Sprintf("에이전트 %s 대기: 작업 후 %s → %s 실행 대기 [h 재요청 · p 승격]", targetAlias, cmd, nextTarget),
			}
		}
		cmd := "wmux report --for " + in.ID
		if in.MissedHandoff {
			return WaitAttribution{
				Owner: "agent",
				Line:  fmt.Sprintf("⚠ 에이전트 %s 최종 보고 누락 의심: %s 실행 필요 [h 재요청 · p 마지막 답변 승격]", targetAlias, cmd),
			}
		}
		return WaitAttribution{
			Owner: "agent",
			Line:  fmt.Sprintf("에이전트 %s 대기: 작업 후 %s 실행 대기 [h 재요청 · p 승격]", targetAlias, cmd),
		}
	}
	switch in.State {
	case "delivery_unknown":
		if in.WaitReason == providers.HeldReason {
			return WaitAttribution{
				Owner: "agent",
				Line:  fmt.Sprintf("에이전트 %s 대기: 현재 작업 완료 후 보관 지시 처리 예정", targetAlias),
			}
		}
		return WaitAttribution{
			Owner: "human",
			Line:  "사용자 확인 필요: 전달 결과 불명 — 받음[a] 또는 안 받음[n] 선택",
		}
	case "registered":
		if in.ConfirmRequested && in.ConfirmedAt == "" {
			return WaitAttribution{
				Owner: "human",
				Line:  "사용자 확인 필요: 제한된 경로 전송 승인 [s 지금 보내기]",
			}
		}
		if in.WaitReason != "" {
			lower := strings.ToLower(in.WaitReason)
			switch {
			case strings.Contains(lower, "automation paused") || strings.Contains(in.WaitReason, "자동화") || strings.Contains(in.WaitReason, "일시정지"):
				return WaitAttribution{
					Owner: "human",
					Line:  "사용자 확인 필요: 자동 전달 일시정지됨 [/pause 재개]",
				}
			case strings.Contains(in.WaitReason, PairingWaitReason) || strings.Contains(in.WaitReason, "대화 연결") || strings.Contains(in.WaitReason, "짝 맞추기"):
				return WaitAttribution{
					Owner: "human",
					Line:  fmt.Sprintf("사용자 확인 필요: %s 대화 연결 코드 입력 [c 복사 · g 이동]", targetAlias),
				}
			case strings.Contains(lower, "waiting for approval") || strings.Contains(lower, "session is waiting") ||
				strings.Contains(lower, "waiting_permission") || strings.Contains(lower, "waiting_input") ||
				strings.Contains(in.WaitReason, "신뢰 확인") || strings.Contains(in.WaitReason, "권한") || strings.Contains(in.WaitReason, "질문"):
				return WaitAttribution{
					Owner: "human",
					Line:  fmt.Sprintf("사용자 확인 필요: %s 원래 CLI에서 질문·권한 응답 [g 이동]", targetAlias),
				}
			default:
				return WaitAttribution{
					Owner: "system",
					Line:  fmt.Sprintf("대상 대기(%s): %s", targetAlias, in.WaitReason),
				}
			}
		}
	case "waiting_condition":
		srcAlias := targetAlias
		if in.Source != nil && in.Source.Alias != "" {
			srcAlias = in.Source.Alias
		}
		if in.Condition == AfterTaskCompletion {
			if in.Source != nil && in.Source.State == TaskCompletionPending {
				if in.Source.Latest != "" && in.Source.Latest != in.SourceTaskRunID {
					return WaitAttribution{
						Owner: "human",
						Line:  fmt.Sprintf("사용자 확인 필요: %s 이전 작업 완료 확정 [o 답변 · y 확정 · b 최신 작업 이동]", srcAlias),
					}
				}
				return WaitAttribution{
					Owner: "human",
					Line:  fmt.Sprintf("사용자 확인 필요: %s 작업 완료 확정 [o 답변 · y 확정]", srcAlias),
				}
			}
			if in.Source != nil && (in.Source.State == TaskFailed || in.Source.State == TaskCancelled) {
				return WaitAttribution{
					Owner: "human",
					Line:  fmt.Sprintf("사용자 확인 필요: 기준 작업(%s)이 종료됨 [b 최신 작업 이동 · x 취소]", srcAlias),
				}
			}
			return WaitAttribution{
				Owner: "agent",
				Line:  fmt.Sprintf("에이전트 %s 대기: 현재 작업 응답 후 완료 확정 필요", srcAlias),
			}
		}
		return WaitAttribution{
			Owner: "agent",
			Line:  fmt.Sprintf("에이전트 %s 대기: 현재 작업 응답 대기", srcAlias),
		}
	case "waiting_target":
		return WaitAttribution{
			Owner: "human",
			Line:  fmt.Sprintf("사용자 확인 필요: 대상 %s 제외/세대 종료로 보류됨 [x 취소]", targetAlias),
		}
	case "not_sent":
		return WaitAttribution{
			Owner: "human",
			Line:  "사용자 확인 필요: 전달 거절됨 — 확인 후 재시도 [t 다시 보내기 · x 취소]",
		}
	}
	return WaitAttribution{}
}
