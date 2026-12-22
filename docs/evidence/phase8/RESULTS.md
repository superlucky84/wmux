# Phase 8 실증 기록 (에이전트 몫)

- 일자: 2026-11-29
- 상태: 에이전트가 자체 환경에서 하는 확인을 마쳤다. 사용자 환경 확인([순서](../../MANUAL_TEST_CHECKLIST.md#phase-8-사용자-확인-순서))과 첫 대체 판정이 남았다.
- 코드: `v0.1.0`(`c684dc0`)과 같은 코드. 아래 결함 수정은 그 뒤의 커밋이다.
- 환경: macOS arm64, tmux 3.5a(자체 서버, `-f /dev/null`), Codex CLI 0.172.0, Claude Code 2.1.326, Antigravity 1.5.19. 신뢰한 테스트 폴더만 썼다. 사용자 세션·설정 파일은 쓰지 않았다.

## 실측 재실행 (9개, 모두 통과)

| 실측 | 근거 |
| --- | --- |
| Codex 제품 경로: 짝 맞추기 → 직접 지시 → queue 전달 → 작업·답변 결합 | [codex-product](codex-product-current.json) |
| Codex 새 세션 실행과 재시작(같은 thread) | [codex-launch-restart](codex-launch-restart-current.json) |
| Claude 제품 경로: 안에서 참여 → peer 전달 → transcript 접수 → 답변 | [claude-product](claude-product-current.json) |
| Claude 재시작(같은 대화로 다시 열기) | [claude-restart](claude-restart-current.json) |
| Codex 승인 대기 중 queue | [codex-approval-queue](codex-approval-queue-current.json) |
| Claude 권한 대기 상태 | [claude-permission-status](claude-permission-status-current.json) |
| 에이전트 메시지가 Codex로 | [agent-message-codex](agent-message-codex-current.json) |
| 메인 제품 경로(Claude 메인, 제안까지) | [main-product](main-product-current.txt) |
| 세 서비스의 메인 계획과 적대적 요청 | [main-agents](main-agents-current.json) |
| Antigravity 권한 대기 표시(2026-12-22 추가, 1.6.1, DC-62) | [antigravity-approval](antigravity-approval-current.json) |

같은 날 Codex `/new` 실측(DC-47)도 이 코드로 통과했다([Phase 7](../phase7/codex-new-conversation-held-current.json)).

## 세 서비스 통합 시나리오

`TestLiveFirstVersionScenario`(모델 4회). 한 관제탑에 Codex A·B, Claude C, Antigravity G.

| 단계 | 결과 |
| --- | --- |
| A 직접 지시 | 화면과 답변 기록에 답 |
| A 작업 중 "A 응답 후 B" 규칙 등록 → 일시정지 | A가 답한 뒤에도 B에 보내지 않음. 대기열 이유 "automation paused: only what the user sends after the pause is delivered" |
| 재개 | B에 전달, 화면과 기록에 답 |
| A의 답변을 C(Claude, `limited`)로 중계 | C가 답함(첫 실행에서는 실패, 아래 결함) |
| G(Antigravity) 전달 | 보내지 않음. 이유 "delivery is unknown for antigravity" |
| 데몬 재시작 | 관제탑 일시정지로 열림, 재개 뒤에도 전송 시도 수 4 → 4 |

[근거](first-version-scenario-current.json).

## 찾아서 고친 결함

| 결함 | 원인 | 고침 |
| --- | --- | --- |
| 첫 메시지 전에 밖에서 초대한 Claude 세션의 첫 답이 기록되지 않음 | transcript는 첫 메시지와 함께 생긴다. 관측기가 처음 생긴 파일을 참여 시점으로 보고 끝에서 시작해 전달한 메시지와 답을 건너뛰었다(전달 접수는 파일 처음부터 찾으므로 됐다). `session launch`로 띄운 Codex thread의 첫 turn도 같은 경로 | 처음 볼 때 파일이 없으면 "기록 없음"을 남기고 나중에 생긴 파일은 처음부터 읽는다(DESIGN 12.9절). `TestARecordThatAppearsAfterTheJoinIsReadFromItsStart`(Codex·Claude) |
| 같은 어댑터로 데몬을 다시 띄우면 화면 확인이 멈춘 데몬을 가리킴 | 데몬이 Codex 어댑터에 넣은 화면 읽기 함수를 풀지 않았다(제품은 프로세스째 다시 떠서 해당 없음) | 데몬이 끝날 때 푼다 |
| 화면이 들어간 근거에 홈 폴더 경로 | 권한 대기 화면의 선택지 문구 | 근거를 쓸 때 홈 폴더를 `~`로 바꾼다 |

## 0.1.1 (DC-48)

같은 시나리오에 두 단계를 더해 다시 실행했다(모델 6회). A 작업 중 "A 응답 후 C(Claude)" 규칙 → A가 답한 뒤 C 대기열에 "확인 필요" 이유, 확인 전에는 C에 보내지 않음 → `wmux queue --now`로 확인 → C가 답함. Antigravity G로의 `send`는 `wmux goto` 안내와 함께 거절되고 G 대기열은 비어 있음. 나머지 단계(규칙의 일시정지·재개, 중계, 데몬 재시작)도 통과. [근거](first-version-scenario-0.1.1-current.json).

"복사하고 이동"의 실제 tmux 부분은 `TestGoToOpensTheListWithTheSessionSelected`가 자체 tmux 서버(3.5a, 3.8)에서 확인한다: `send-keys -K`로 wmux 키를 눌러 목록이 열리고, 미리 고른 B에서 Enter로 B의 pane으로 이동. tmux 3.8에서는 `send-keys -K`가 팝업이 닫힐 때까지 돌아오지 않아(3.5a는 바로 돌아옴) 기다리지 않게 고쳤다.

## 남은 것

사용자 환경 확인 9단계: 공개 tap 설치(M-20), 데몬·진단, 평소 세션 초대, Ghostty 한글 입력·복사(M-13·M-15), 목록 레이어(M-34), 개발자 환경 호출 키 변경(승인 필요), 평소 tmux 설정, Codex 대화 전환, 업데이트(M-21). 결과가 모이면 첫 버전 항목에 판정을 적는다.
