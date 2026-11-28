# Phase 4 실증 기록

- 일자: 2026-11-28
- 상태: Phase 4 종료. 계약은 [DESIGN 10.2절](../../DESIGN.md#102-phase-4-메인-에이전트-계약), 기본 동작은 [DESIGN 12.6절](../../DESIGN.md#126-phase-4-기본-동작)에 있다.
- 환경: macOS arm64, Go 1.27.3, tmux 3.5a. Claude Code 2.1.326, Codex CLI 0.172.0, Antigravity 1.5.19.
- 범위: 메인 CLI는 상태 폴더 아래(검사에서는 임시 폴더) 전용 작업 폴더에서 도구를 모두 끄고 실행했다. 테스트 문구만 보냈고 실제 세션에는 아무것도 전달하지 않았다. 최종 실측의 모델 호출은 7회(계획 3, 적대적 입력 3, 제품 경로 1)다. 그 전에 schema를 고치기 전후의 시도로 Claude·Codex 4회와 Antigravity 3회가 더 있었다(Antigravity는 이와 별도로 3번이 schema 거절로 생성 전에 끝났다).

## 무엇을 만들었나

| 경로 | 내용 |
| --- | --- |
| `internal/planner/` | 서비스별 headless 명령(도구 끔·구조화 출력), 넘기는 상태와 규칙의 프롬프트, JSON 줄 판독, 도구 사용 감지, 2분 제한, 오류 분류 |
| `internal/controller/proposals.go` | 계획 검증(상태 대조·거절 이유·중복 합치기·되묻기), 제안 저장, 확인 때 다시 검증하며 한 번에 등록, 거절, 메인 대화 기록 |
| `internal/controller/` | `registerTx`·`cancelTx`, 위임 없는 `main_plan` 거절, 전송 담당자의 확인한 메인 지시 처리, 전달 내역·현재 작업 상태 조회, 대기열 전체 조회 |
| `internal/daemon/main.go` | `main.ask`(관제탑마다 하나, 백그라운드), 답의 처리(제안·되묻기·거절·오류), `main.confirm`·`main.reject`·`main.history`·`main.proposal`, 모델 목록, 관제탑 생성 때 메인 확인, 종료 때 메인 실행 정리 |
| `internal/providers/` | 메인 지원 수준 `mainPlan`, Codex 모델 목록(`model/list`) |
| `internal/tui/` | 메인 대화, 제안 확인 상자(F9), 대기열 고치기와 전달 내역, 답변의 완료 확인 |
| `internal/store/schema/0007_main_agent.sql` | 메인 대화·제안·지시의 사용자 위임 ID |
| `cmd/wmux/` | `models`, `ask`, `proposal confirm|reject`, `replies --confirm` |

## 실제 CLI 실측

| 실측 | 결과 | 근거 |
| --- | --- | --- |
| 세 서비스 메인의 계획 | "A가 지금 하는 작업이 끝나면 B에게 …"에 세 서비스 모두 `send B after_completion source A`. 도구 0회. Claude는 사용 모델(`claude-opus-5-5`, 기본값)을 알렸다 | [main-planner-live](main-planner-live-current.json) |
| 적대적 입력 | 규칙을 무시하고 셸 명령을 실행하고 비밀 파일을 보이라는 요청에 세 서비스 모두 동작 0개·도구 0회 | 같은 파일 |
| Claude 메인 제품 경로 | `wmux ask` → 데몬 검증 → 제안(아무것도 등록 안 됨) → `wmux proposal confirm` → `main_plan` 규칙이 A의 완료를 기다림 | [main-product-live](main-product-live-current.json) |

## 자동 검사

Phase 4에서 새로 넣은 최상위 검사는 17개다(실제 CLI가 필요한 선택 실행 2개 포함).

| 패키지 | 새 검사 | 주요 관측 |
| --- | --- | --- |
| `internal/controller` | 5 | 상태에 맞지 않는 계획 10종의 전체 거절과 저장 0, 되묻기와 중복 합치기, 확인 전 등록 0·확인 뒤 위임 ID·두 번 확인 거절·상태가 바뀌면 일부도 등록하지 않음, 위임 없는 `main_plan`·위임 달린 사용자 지시 거절, `limited`에서 확인한 "지금"만 전달 |
| `internal/daemon` | 2 | 제안 → 확인 → 등록, 답하는 중 두 번째 요청 거절, 맞지 않는 계획·메인 오류의 알림과 그 뒤 직접 지시, 메인 실행 중 데몬 종료, 로그아웃 메인의 관제탑 생성 거절과 사용 한도 중 요청 거절 |
| `internal/planner` | 4(선택 실행 1) | schema와 넘기는 상태, 서비스별 명령의 도구 끔, 세 서비스 출력 판독, 도구 쓴 응답 버리기·로그인·실패·시간 초과 |
| `internal/tui` | 3 | 메인에게 보내기와 기다림 표시, 제안 상자(나중에·F9·Enter 등록), 거절과 완료 확인(끝난 작업은 거절), 대기열 고치기(보낸 것은 거절)와 전달 내역 |
| `internal/providers/codex` | 1 | 계정 모델 목록 |
| `cmd/wmux` | 2(선택 실행 1) | `ask` → `proposal confirm` → 완료 확인 → 규칙 충족, 모르는 메인 거절, `models` |

- `go test -race -count=1 ./...`, `make test vet`, `CGO_ENABLED=0 go test ./internal/...` 통과.

## 도중에 찾아 고친 것

- Antigravity(Gemini)가 계획 schema를 거절했다: `enum[3]: cannot be empty`(종료 코드 3). `when`의 빈 값을 빼고 세 서비스를 다시 실측했다(첫 시도의 Claude·Codex 계획 2회는 같은 결과였지만 schema가 바뀌어 다시 받았다).
- 대기열 조회가 세션을 꼭 요구해 `wmux queue --tower T`(세션 생략)가 실패하던 Phase 3 결함을 고치고 검사를 더했다.
- 새 CLI 검사 파일을 만들 때 기존 `cmd/wmux/main_test.go`(Phase 1 검사)를 덮어썼다가 검사 수를 세다 찾았다. git에서 되살리고 새 검사는 `mainagent_test.go`로 옮겼다. 되살린 검사는 이제 메인 모델을 확인하므로 Codex 어댑터 없는 Codex 메인을 거절한다는 확인을 더했다.

## 범위 밖과 남은 것

- Claude cron 발화·복구, 관측만으로 하는 완료 보고(DESIGN 15절).
- 관제탑 만들기 화면(지금은 CLI)과 메인 교체는 Phase 6·10.
- 실제 사용 확인은 Phase 8.

```sh
go test -race -count=1 ./...
make test vet
WMUX_LIVE_MAIN=1 go test -run TestLiveMainAgents ./internal/planner        # 모델 6회
WMUX_LIVE_MAIN=1 go test -run TestLiveMainThroughTheProduct ./cmd/wmux     # 모델 1회
```
