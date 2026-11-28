# Phase 7 실증 기록

- 일자: 2026-11-29
- 상태: Phase 7 종료, 미해결 결함 1건(DC-47). 기본 동작은 [DESIGN 12.8절](../../DESIGN.md#128-phase-7-기본-동작), 결정은 [REQUIREMENTS DC-47](../../REQUIREMENTS.md)에 있다.
- 환경: macOS arm64, Go 1.27.3, tmux 3.5a, Codex CLI 0.172.0.
- 범위: 실제 CLI는 자체 tmux 서버와 신뢰한 테스트 폴더에서만 실행했다. 모델 호출 1회(Codex `/new` 뒤 전송). 사용자 기록은 파일 크기만 셌다(내용·이름은 읽지 않음).

## 고친 결함

| 결함 | 재현 | 고침 |
| --- | --- | --- |
| Codex rollout을 한 번에 16MB까지만 읽음 | 개발 기기의 Codex 기록 131개 중 2개가 16MB를 넘는다(26MB, 27MB, 크기만 확인). 20MB 합성 기록에서 옛 코드는 지금 진행 중인 turn 대신 `old15`를 "작업 중"으로 읽었고, 참여 위치를 중간으로 잡아 그 뒤의 옛 turn을 새 작업으로 읽을 수 있었다 | 줄 단위로 흘려 읽는 `internal/providers/lines`. 참여 위치는 파일 끝에서 찾는다. 16MB를 넘는 한 줄은 건너뛴다. 검사는 옛 코드에서 실패한다 |
| 교체·잘린 기록 파일 | 저장 위치보다 짧아진 rollout에서 옛 코드는 아무 일도 없는 것처럼 멈춰 있었다 | `ErrRewound`. 상태를 "모름"으로 두고 새 끝부터 읽는다(Codex·Claude, 데몬 검사) |
| `ps` 무응답을 "종료"로 봄 | 코드 검토. 일시적 실패(fork 실패, 취소) 하나로 세션이 종료로 기록되면 같은 근거 ID라 나중의 진짜 종료가 무시되고, 재개는 원래 CLI가 살아 있어도 같은 대화를 하나 더 열 수 있었다 | `proc.StartTime`이 "없음"과 "답 없음"을 나눈다. 관측은 다음 회차, 재개는 `agent_state_unknown` 거절, 재시작은 계속 기다림 |
| 요청 프레임 무제한 | 10MB 요청 | 8MB 상한, `frame_too_large`로 그 연결만 닫음. 깨진 프레임 3종 뒤에도 정상 클라이언트는 그대로 |

## 미해결 결함: Codex에서 대화를 바꾼 pane (DC-47)

자체 tmux에서 실제 Codex TUI를 띄워 참여시킨 뒤 `/new`(작업 위치는 현재 폴더 유지)를 실행했다.

| 실행 | 관측 | 근거 |
| --- | --- | --- |
| `/new` 뒤 전송(모델 1회) | wmux는 B를 계속 "idle"로 보고 옛 thread에 넣었다(`started`, 접수 `codex-queue`). 옛 thread의 rollout이 115KB 늘고 turn 1개가 시작됐다. pane에는 새 대화만 보였고 답은 나타나지 않았다 | [send](codex-new-conversation-send-current.json) |
| `/new` 전후 감지 후보(모델 0회) | 공유 daemon의 `thread/loaded/list`에 옛 thread가 `/new` 전에도 뒤 20초 동안에도 그대로 있었다. pane 제목도 그대로였다. wmux가 띄운 app-server에서는 TUI의 thread가 처음부터 보이지 않았다(별개 프로세스) | [loaded](codex-new-conversation-loaded-current.json) |

그 밖에 확인한 것(값은 기록하지 않음): app-server 스키마에는 TUI가 지금 보는 thread를 알려 주는 요청·알림이 없다(`thread/unsubscribe`는 부르는 클라이언트 자신의 구독만 다룬다, `Thread.sessionId`는 fork·하위 에이전트 계보 단위). 자체 테스트 thread의 rollout 항목 이름에도 클라이언트·프로세스 식별 값이 없다. `queue/add`에 "구독 중일 때만" 같은 선택지가 없다.

판단: Codex 0.172에서는 화면을 읽지 않고 대화 전환을 알 수 없다. 결정 전에는 README에 "대화를 바꾸면 다시 참여" 안내만 넣었다. 감지용으로 넣어 봤던 `thread/loaded/list` 허용은 쓸모가 없어 되돌렸다(실측 도구 `probe.SharedLoadedThreads`에만 남김). 실험 thread들은 테스트 폴더의 Codex 기록에 남아 있다.

Claude: `/clear`는 같은 프로세스의 registry 세션 ID를 바꾸므로 옛 세션은 registry에서 사라지고 wmux는 쓰지 않는다(`TestAClearedConversationIsNotWrittenTo`).

## 자동 검사

| 패키지 | 검사 | 관측 |
| --- | --- | --- |
| `internal/providers/lines` | 5개(퍼즈 1) | 부분 줄, 16MB 넘는 파일, 16MB 넘는 한 줄(끝나기 전에는 보고하지 않음), 짧아진 파일, 끝 찾기 |
| `internal/providers/codex` | `TestALongRolloutIsReadToItsRealEnd`, `TestAReplacedRolloutIsNotReplayed`, `FuzzParseLine` | 위 결함 재현(옛 코드에서 실패) |
| `internal/providers/claude` | `TestAClearedConversationIsNotWrittenTo`, `FuzzParseRecord` | `/clear` 뒤 준비 아님·쓰지 않음, 잘린 transcript |
| `internal/daemon` | `TestAReplacedRecordMakesTheStateUnknownAndIsNotReplayed`, `TestAFailedOutcomeRecordStopsTheDaemonAndTheRestartSettlesIt`, `TestAGoneOrReusedAgentProcessGetsNothing` | 교체된 rollout → 모름 → 새 turn만 관측. 결과 기록 실패 → 데몬 멈춤 → 재시작 복구가 접수로 정리, 재개 뒤에도 1회. 끝난 CLI와 시작 시각이 다른 PID |
| `internal/controller` | `TestAFailedClaimSendsNothingAndLeavesNoHalfRecord`(3), `TestAnOutcomeThatCannotBeRecordedIsNeverResent`(6), `TestAUserActionBetweenThePickAndTheClaimWins`(6), `TestExcludingDuringSubmitKeepsTheOutcome`, `TestStoredTimesSortAsText` | 실패 주입, 경합 순서, Phase 5 회귀 |
| `internal/planner` | `FuzzAsk`, `TestTheSchemaHasNoEmptyEnumValue` | 어떤 출력에도 계획 또는 오류 분류 하나(도구 사용이 있으면 계획 없음), 원문을 안내에 넣지 않음. Phase 4 회귀 |
| `internal/transport` | `TestAnOversizedOrBrokenRequestEndsOnlyThatConnection` | 위 결함 |
| `internal/proc` | `TestStartTimeTellsAGoneProcessFromAnUnansweredPS` | 이 프로세스·끝난 프로세스·취소된 조회 |
| `cmd/wmux` | `TestLiveCodexNewConversationInTheBoundPane`(선택 실행) | 위 실측 |

퍼즈는 각 20초 동안 실패가 없었다. 출력에 남은 실행 횟수는 줄 읽기 약 4만 회, 계획 응답 약 59만 회, 앞선 5초 시험의 rollout 줄 약 145만 회다(나머지는 횟수를 남기지 않았다). 처음 세운 계획 퍼즈는 `Parse`만 보고 "계획도 오류도 없음"을 실패로 잡았는데, 그 판정은 `Ask`가 하므로 검사 대상을 `Ask`로 바꿨다(제품 결함 아님).

전체: `go test -race -count=1 ./...`, `make vet`, `make test` 통과. Phase 6의 간헐 실패는 캐시 없는 실행 16회(전체 11회, `cmd/wmux`만 5회)와 GOMAXPROCS=2 병렬 부하 3회에서 재현되지 않았다.

정적 검사: `govulncheck`는 자동 모드가 실행을 막아 돌리지 못했다.
