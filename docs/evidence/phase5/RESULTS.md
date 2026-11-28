# Phase 5 실증 기록

- 일자: 2026-11-28~29
- 상태: Phase 5 종료. 계약은 [DESIGN 9.1절](../../DESIGN.md#91-phase-5-공유자율-대화일시정지-계약), 관문 재판정은 [DESIGN 5.10절](../../DESIGN.md#510-phase-2-서비스별-관문-판정), 기본 동작은 [DESIGN 12.7절](../../DESIGN.md#127-phase-5-기본-동작)에 있다.
- 환경: macOS arm64, Go 1.27.3, tmux 3.5a. Codex CLI 0.172.0, Claude Code 2.1.326.
- 범위: 실제 CLI는 자체 tmux 서버와 테스트 폴더에서만 실행했다. 승인·권한 화면의 승인·거절은 그 자체 pane에서만 눌렀다. 모델 호출 5회(Codex 관문 2, Claude 관문 1, 에이전트 메시지 2).

## 관문 재판정

| 실측 | 결과 | 근거 |
| --- | --- | --- |
| Codex 승인 대기 중 queue | 승인 화면이 떠 있는 동안 넣은 항목은 승인 답으로 섞이지 않았고 화면도 그대로였다. 승인 뒤 별도 turn으로 실행돼 답했고 접수는 queue → rollout으로 관측됐다. wmux의 준비 검사는 그 상태에서 "작업 중"으로 보내지 않는다. rollout에는 승인 대기가 남지 않는다 | [codex-approval-queue](codex-approval-queue-current.json) |
| Claude 권한 확인 중 상태 | registry 상태 `idle → busy → waiting`, 준비 검사는 보내지 않음, 거절 뒤 `idle` | [claude-permission-status](claude-permission-status-current.json) |

판정: Codex 전달 `verified`, Claude `limited`(대기로 바뀌는 순간의 경합), Antigravity `unknown`.

## 실제 CLI로 본 에이전트 메시지

가짜 에이전트 A(계보로 확인)가 `wmux tell B …`를 실행했고, verified 경로로 실제 Codex B의 queue에 들어가 B가 답했다(접수 `codex-queue`). B는 메시지에 붙은 안내대로 스스로 `wmux tell A`를 실행하려 했다(그 CLI의 명령 승인에서 멈춤). 첫 실행은 같은 전달이 됐지만 답변 스냅샷을 기다리다 시간이 지났다(B의 turn이 승인 대기). [agent-message-codex](agent-message-codex-live-current.json).

## 자동 검사

Phase 5에서 새로 넣은 최상위 검사는 13개다(실제 CLI가 필요한 선택 실행 3개 포함).

| 패키지 | 새 검사 | 주요 관측 |
| --- | --- | --- |
| `internal/controller` | 8 | 일시정지 뒤 사용자가 보낸 것만 나가고 그 전 지시·조건 충족한 규칙은 재개까지(다시 일시정지해도 시작 그대로), `limited`에서 앞의 규칙이 직접 지시를 막지 않음, 재시작 뒤 같은 규칙, 공유·일시정지·대상에 따른 `tell`·`peers`·`inbox`와 수신함 받기의 접수 기록, 왕복 한도와 다시 열기·한도 없음, 제외·공유 끔의 취소, verified 경로로만 전달과 고른 뒤 공유 끔의 경합, 40경우 정책 조합 |
| `internal/tui` | 1 | F4·F6, 일시정지 중 기다림·전송 중·결과 불명 수, 대기열의 출처 |
| `cmd/wmux` | 4(선택 실행 3) | 가짜 에이전트가 `wmux`를 자식으로 실행: 공유 끔 거절, `peers`, `tell`, `inbox` 두 번, 밖에서 거절, 한도·다시 열기·일시정지·공유 끔. 관문 실측 2와 에이전트 메시지 실측 1 |

- `go test -race -count=1 ./...`, `make test vet`, `CGO_ENABLED=0 go test ./internal/...` 통과.

## 도중에 찾아 고친 것

- 일시정지한 관제탑은 사용자의 직접 지시도 보내지 않았다(9절 표와 RQ-37에 어긋남). 일시정지 뒤에 사용자가 보낸 것은 보내게 했다. 일시정지 전 지시는 Phase 1 검사대로 재개까지 기다린다.
- 일시정지나 `limited` 대상에서 보낼 수 없는 규칙이 대기열 맨 앞에 있으면 뒤의 직접 지시까지 막혔다.
- DB 시각이 RFC3339Nano라 끝의 0이 지워져 글자 순서와 시간 순서가 어긋날 수 있었다(`ORDER BY created_at`). 고정 길이로 바꿨다.
- Codex 승인 대기는 rollout에 남지 않아 화면으로 확인해야 했다(관측 능력 설명에 기록).
- Phase 1의 자율 메시지 검사는 보낸 세션 없이 등록했다. 이제 `tell`로만 만들 수 있어 검사를 `Tell`로 바꿨다(의도는 같음).

## 범위 밖과 남은 것

- Claude cron 발화·복구, Claude의 대기 전환 경합(그래서 `limited`).
- 공유 그룹을 관제탑보다 잘게 나누는 설정, 요약을 밀어 보내는 공유는 두지 않았다.
- 실제 사용 확인은 Phase 8.

```sh
go test -race -count=1 ./...
WMUX_LIVE_GATES=1 WMUX_LIVE_CODEX_PROJECT=<신뢰한 테스트 폴더> WMUX_LIVE_CLAUDE_PROJECT=<테스트 폴더> go test -run 'TestLiveCodexQueueWhileApprovalIsPending|TestLiveClaudeStatusDuringAPermissionPrompt' ./cmd/wmux
WMUX_LIVE_SHARING=1 WMUX_LIVE_CODEX_PROJECT=<신뢰한 테스트 폴더> go test -run TestLiveAgentMessageReachesCodex ./cmd/wmux
```
