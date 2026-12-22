# 인계·보고 대기 표시와 Antigravity 권한 대기 구현 계획

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md), [DESIGN.md](DESIGN.md), [MANUAL_TEST_CHECKLIST.md](MANUAL_TEST_CHECKLIST.md)
- 상위 계획: [전체 구현 계획](../IMPLEMENT.md)
- 기준 커밋: `bcf709d` (`main`)

## Phase 1 — 응답 대기·승격 확인·보고 대체·Antigravity 권한 대기: done

Refs: RQ-54, RQ-55, DC-61, DC-62, M-46

- [x] 묻고 멈춤 판정과 분류(`internal/controller/handoff_ask.go`), 세션 요약·대기열·스냅샷·주의 순위·대기열 줄 반영(`snapshot.go`, `instructions.go`, `attention.go`, `wait_attribution.go`), 메인 스냅샷과 지시문(`internal/daemon/main.go`, `internal/planner/planner.go`), `wmux status --json`의 `handoff_asking`.
- [x] 승격 미리보기 RPC와 오래된 답변 거절(`handoff.go` `PreviewPromote`·`PromoteReply`, `internal/daemon/handler.go`), TUI 확인 화면(`internal/tui/promote.go`), 카드 문구 구분(`render.go` `handoffCardLine`).
- [x] 승격된 최종 보고를 담당자 보고가 한 번 대체, 승격된 인계 뒤 재인계 안내(`handoff.go` `Handoff.Promoted`, `finishHandoffAs`), 활동 로그 문구(`internal/tui/format.go`).
- [x] Antigravity 화면 권한 판정과 관측(`internal/providers/antigravity/adapter.go` `ApprovalShown`, `internal/daemon/observe.go` `agyApproval`), 실측 화면 고정 자료(`internal/providers/antigravity/testdata/`).
- [x] 테스트: `TestReplyAsksUserReadsOnlyTheEnding`, `TestAskingHandoffPreviewAndPromotedReportReplacement`, `TestMissedHandoffBadgeUnifiedWaitLineAndOneKeyPromote`(미리보기 단계 반영), `TestAskingHandoffIsSoftAndPromoteWarns`, `TestApprovalShownOnMeasuredPrompts`, `TestApprovalShownIgnoresWorkAndReplies`.
- [x] 실측(2026-12-22, 별도 상태 폴더·tmux 서버, 개발 빌드, Antigravity 1.6.1 기본 모드): 파일 생성 창과 명령 창 모두 `working → waiting_permission → working → idle`([근거](../evidence/phase8/antigravity-approval-current.json)). 응답 대기·승격 확인·보고 대체는 단위 테스트로 확인했고 실사용 확인은 M-46에 남는다.

기준 검증: `go vet ./...`, `go test -race ./...`.
