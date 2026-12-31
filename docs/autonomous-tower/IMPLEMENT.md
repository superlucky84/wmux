# 자율 협업 관제탑 구현 계획

> [이벤트 관제탑 V2 구현 계획](#v2-plan) · 격리 미리보기. 기존 버전 기록과 구분한다.

[요구사항](REQUIREMENTS.md) · [설계](DESIGN.md) · [수동 검증](MANUAL_TEST_CHECKLIST.md) · [실험 기록](EXPERIMENTS.md)

각 단계에서 실패하는 테스트를 먼저 작성하고 최소 구현 후 정리한다. 매번 전체 회귀와 M-53을 확인한다. 사용자가 개발 빌드를 시험한 결과를 기록하고 다음 단계 범위를 다시 정한다. 사용자 요청에 따라 자동 검증과 수동 검증을 분리한다. 수동 검증 전까지 실험 빌드에만 적용한다.

각 Phase 커밋이 중간 빌드다. Phase 5 직전에 Phase 1~4를 한 번에 리뷰했다. 아래 체크는 해당 개발 빌드 작업 기준이다. 실제 사용자 확인 결과는 수동 검증 문서에 별도로 남긴다.

## Phase 0 — 기준선 확인과 설계 초안 (완료)

Refs: RQ-58, RQ-63, DC-68, DC-72, M-53

- 진입 조건은 일반 관제탑만 있는 깨끗한 main이다.
- [x] 기준 커밋과 실행 경로를 확인하고 전체 테스트를 실행한다.
- [x] DC-72를 포함해 사용자와 첫 실험 범위를 확정한다.
- 기준 테스트는 `go test ./...` 및 [환경별 비교](EXPERIMENTS.md)다. 기존 실패와 신규 회귀를 구별할 수 있고 설계를 승인받으면 종료한다.

Files:
- `docs/autonomous-tower/REQUIREMENTS.md` (added)
- `docs/autonomous-tower/DESIGN.md` (added)
- `docs/autonomous-tower/IMPLEMENT.md` (added)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (added)
- `docs/autonomous-tower/EXPERIMENTS.md` (added)

## Phase 1 — 두 세션 자동 연결

Refs: RQ-58, RQ-59, RQ-62, RQ-63, DC-68, DC-69, DC-72, M-53, M-54, M-55, M-60

- 진입 조건은 Phase 0 종료다. 기준 테스트는 `go test ./cmd/wmux -run 'TestLaunch|TestRestart|TestTemplate'`다.
- [x] 격리된 개발 빌드에서 생성 미리보기·취소, 가짜 CLI 두 개 연결, 한쪽 실패·중복 재시도를 검증한다.
- [ ] pane 등록과 대화 식별을 따로 표시하고 식별 지연·Codex 자동 매칭 실패 시 전용 일회용 코드 확인·표시 전 중단·재시작 후 재요청을 검증한다.
- [x] 데몬에서 기존 명령과 대기열의 작업 전달·팀 변경을 차단하고 거부 전후 상태를 비교한다. 실험 실행 명령과 종료 절차를 수동 검증 문서에 추가한다.
- 사용자가 별도 환경에서 수동 초대 없이 두 역할의 대화 식별을 확인하고 M-54·55·60을 통과하며 일반 관제탑을 계속 사용할 수 있으면 종료한다.

Files:
- `cmd/wmux-duo/main.go` (added)
- `cmd/wmux-duo/main_test.go` (added)
- `internal/daemon/duo.go` (added)
- `internal/daemon/duo_test.go` (added)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)

## Phase 2 — 역할별 자동 승인

Refs: RQ-60, DC-70, DC-73, DC-75, M-56

- 두 역할 연결 확인 및 DC-73 결정 후 진입한다. 기준 테스트는 `go test ./internal/providers/... ./internal/daemon`이다.
- [ ] 역할과 단계별 실행 인자, 승인 전 쓰기 차단, 권한 전환·회수와 재실행 검증을 구현한다. 미지원과 확인 실패를 시험한다.
- 허용 작업에 반복 승인이 없고 리뷰어 쓰기와 권한 확대가 차단되면 종료한다.

Files:
- `cmd/wmux-duo/main.go` (modified)
- `cmd/wmux-duo/policy.go` (added)
- `cmd/wmux-duo/policy_test.go` (added)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)

## Phase 3 — 한 번의 설계 검토

Refs: RQ-61, RQ-62, DC-71, DC-75, M-57, M-59

- 권한 검증 후 진입한다. 기준 테스트는 `go test ./internal/controller ./internal/mcp`다.
- [x] 제출 1회당 검토 1회만 허용한다. 정지와 중복 차단을 먼저 구현하고 검토 결과를 표시한다.
- 검토 후 사람이 결정할 때까지 구현이 시작되지 않으면 종료한다.

Files:
- `cmd/wmux-duo/flow.go` (added)
- `cmd/wmux-duo/flow_test.go` (added)
- `cmd/wmux-duo/main.go` (modified)
- `internal/daemon/duo.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)

## Phase 4 — 수정과 재검토

Refs: RQ-61, RQ-62, RQ-63, DC-71, DC-74, DC-75, M-57, M-58, M-59

- 단방향 검토 확인과 DC-74 결정 후 진입한다. 기준 테스트는 `go test ./internal/controller ./internal/daemon`이다.
- [x] 반복 제한과 초기 시간 제한(Phase 7에서 폐기), 버전별 승인, 수정 요청과 재검토, 사용자 테스트 대기를 연결한다.
- 설계부터 한 구현 단계까지 실사용하고 다음 단계로 자동 진입하지 않음을 확인하면 종료한다.

Files:
- `cmd/wmux-duo/flow.go` (modified)
- `cmd/wmux-duo/flow_test.go` (modified)
- `cmd/wmux-duo/main.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)

## Phase 5 — Test Hardening

Refs: RQ-58, RQ-62, DC-68, DC-74, M-53, M-55, M-59

- 왕복 검증 후 진입한다. 일반 빌드 회귀와 `go test -race -tags duo ./cmd/wmux-duo ./internal/daemon ./internal/controller`를 실행한다.
- [x] 중복 제출, 지연 응답, 정지 직전 경쟁, 장애 복구, 일반 세션 오인 사례를 반복 검증한다.
- 중복 실행·오전달·승인 우회가 없으면 종료한다.

Files:
- `cmd/wmux-duo/main.go` (modified)
- `cmd/wmux-duo/main_test.go` (modified)
- `cmd/wmux-duo/policy_test.go` (modified)
- `internal/daemon/duo.go` (modified)
- `internal/daemon/duo_test.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)

## Phase 6 — Integration Test

Refs: RQ-58, RQ-59, RQ-60, RQ-61, RQ-62, RQ-63, DC-68, DC-69, DC-70, DC-71, DC-75, M-53, M-54, M-55, M-56, M-57, M-58, M-59, M-60

- 장애 실험 통과 후 진입한다. 기준 테스트는 `go test -count=1 ./...` 및 `go test -count=1 -tags duo ./...`이다.
- [ ] 일반 관제탑과 실험 팀을 동시에 운영하고 실제 CLI 버전별로 생성부터 종료까지 기록한다.
- 전체 수동 검증 통과 및 사용자 확인 후 실사용 확대 여부를 결정한다.

Files:
- `cmd/wmux-duo/integration_test.go` (added)
- `internal/daemon/duo.go` (modified)
- `internal/daemon/duo_test.go` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/REQUIREMENTS.md` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)

## Phase 7 — 작업 시간 제한 제거와 문서 Phase 단위 검토

Refs: RQ-60, RQ-61, RQ-62, RQ-64, DC-74, DC-75, M-57, M-58, M-59, M-61

- Phase 6 개발 빌드에서 진입한다. 기준 검사는 `go test -tags duo ./cmd/wmux-duo`다.
- [x] 기존 계획 선택·다중 파일 승인·한도 공유·사용자 확인 대기와 오래된 응답 차단을 검증한다.
- 긴 작업과 확인 대기가 유지되고 새 Phase에만 자동 수정 횟수가 초기화되면 종료한다.

Files:
- `cmd/wmux-duo/phase.go` (added)
- `cmd/wmux-duo/flow.go` (modified)
- `cmd/wmux-duo/flow_test.go` (modified)
- `cmd/wmux-duo/integration_test.go` (modified)
- `cmd/wmux-duo/main.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/REQUIREMENTS.md` (modified)

## Phase 8 — 관제탑 생성과 협업 화면 통합

Refs: RQ-58, RQ-59, RQ-60, RQ-61, RQ-65, DC-68, DC-75, DC-76, M-53, M-62

- Phase 7 흐름을 재사용한다. 기준 검사는 `go test ./internal/tui`와 `go test -tags duo ./cmd/wmux-duo`다.
- [x] 목록 생성·재진입, 전용 화면과 배포물 동봉, 승인·중단 회귀를 확인한다.
- 일반 생성 동작을 유지하고 화면만으로 데모의 Phase를 완료하면 개발 검증을 마친다.

Files:
- `.github/workflows/release.yml` (modified)
- `Makefile` (modified)
- `README.en.md` (modified)
- `README.md` (modified)
- `cmd/wmux-duo/main.go` (modified)
- `cmd/wmux-duo/ui.go` (added)
- `cmd/wmux-duo/ui_test.go` (added)
- `cmd/wmux/release_test.go` (modified)
- `docs/RELEASING.md` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/REQUIREMENTS.md` (modified)
- `internal/daemon/duo.go` (modified)
- `internal/store/event.go` (added)
- `internal/tui/event.go` (added)
- `internal/tui/event_test.go` (added)
- `internal/tui/picker.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `scripts/event-preview.command` (added)
- `scripts/release.sh` (modified)

## Phase 9 — 생성 시 역할별 서비스와 모델 선택

Refs: RQ-66, DC-77, M-63

- Phase 8 생성 화면에서 시작한다. 기준 검사는 `go test -tags duo ./internal/tui ./internal/daemon ./cmd/wmux-duo`다.
- [x] 생성·저장·재연결과 실행 경로를 연결한다. 역할 교환과 같은 서비스 선택을 검증하고 기존 기본값을 유지하면 종료한다.

Files:
- `README.en.md` (modified)
- `README.md` (modified)
- `cmd/wmux-duo/flow.go` (modified)
- `cmd/wmux-duo/integration_test.go` (modified)
- `cmd/wmux-duo/main.go` (modified)
- `cmd/wmux-duo/policy.go` (modified)
- `cmd/wmux-duo/ui.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/REQUIREMENTS.md` (modified)
- `internal/daemon/duo.go` (modified)
- `internal/store/event.go` (modified)
- `internal/store/event_test.go` (added)
- `internal/tui/event.go` (modified)
- `internal/tui/event_test.go` (modified)
- `internal/tui/mainchoice.go` (modified)
- `internal/tui/picker.go` (modified)

## Phase 10 — Antigravity 역할 지원

Refs: RQ-66, RQ-67, DC-77, DC-78, M-64

- Phase 9의 생성과 작업 경로에서 시작한다. 기준 검사는 `go test -tags duo ./internal/tui ./internal/daemon ./cmd/wmux-duo`다.
- [x] 역할 선택과 창 확인, 격리 입출력을 연결한다. 혼합 팀 및 같은 서비스 팀과 잘못된 응답 거부를 검증한다.

Files:
- `README.en.md` (modified)
- `README.md` (modified)
- `cmd/wmux-duo/agy.go` (added)
- `cmd/wmux-duo/agy_test.go` (added)
- `cmd/wmux-duo/integration_test.go` (modified)
- `cmd/wmux-duo/policy.go` (modified)
- `cmd/wmux-duo/ui.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/REQUIREMENTS.md` (modified)
- `internal/daemon/duo.go` (modified)
- `internal/store/event.go` (modified)
- `internal/tui/event.go` (modified)
- `internal/tui/event_test.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 11 — 독립 리뷰 7건 반영 및 회귀 검증

Refs: RQ-59, RQ-60, RQ-61, RQ-62, RQ-68, DC-79, DC-80, DC-81, M-65

- Phase 10과 독립 리뷰 결과에서 시작한다. 기준 검사는 `go test ./...`와 `go test -race -tags duo ./cmd/wmux-duo ./internal/daemon ./internal/tui ./internal/store`다.
- [x] 승인 경로와 권한 확인, 테스트 통과, 실패 내역과 복구, 연결 조건 문서와 중첩 키 안내를 반영한다.
- [x] 경계 조건 테스트와 모의 CLI 통합 검사를 통과하면 종료한다.

Files:
- `README.en.md` (modified)
- `README.md` (modified)
- `cmd/wmux-duo/agy.go` (modified)
- `cmd/wmux-duo/agy_test.go` (modified)
- `cmd/wmux-duo/flow.go` (modified)
- `cmd/wmux-duo/flow_test.go` (modified)
- `cmd/wmux-duo/integration_test.go` (modified)
- `cmd/wmux-duo/main.go` (modified)
- `cmd/wmux-duo/phase.go` (modified)
- `cmd/wmux-duo/policy.go` (modified)
- `cmd/wmux-duo/ui.go` (modified)
- `cmd/wmux-duo/ui_test.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/REQUIREMENTS.md` (modified)
- `internal/store/event.go` (modified)
- `internal/tui/event.go` (modified)
- `internal/tui/event_test.go` (modified)
- `internal/tui/picker.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)

## Phase 12 — 실사용 이벤트 협업 3인 선택

Refs: RQ-58, RQ-60, RQ-61, RQ-64, RQ-69, DC-82, M-66

- [x] 생성 화면에서 팀 구성을 전환하고 개발자 서비스와 모델을 별도로 저장한다.
- [x] 팀 구성에 따라 세션 시작과 연결 확인, 도구 검사, Phase 실행과 수정 요청을 처리한다.
- [x] 격리된 tmux에서 모의 CLI로 역할별 호출과 설정 고정, 일반 관제탑과의 공존을 검증한다.
- [x] 구버전에서 새 3인 팀을 2인으로 읽지 못하게 하고, 담당자 오배정과 동일 서비스 재연결을 검사한다.

Files:
- `README.en.md` (modified)
- `README.md` (modified)
- `cmd/wmux-duo/flow.go` (modified)
- `cmd/wmux-duo/flow_test.go` (modified)
- `cmd/wmux-duo/integration_test.go` (modified)
- `cmd/wmux-duo/main.go` (modified)
- `cmd/wmux-duo/phase.go` (modified)
- `cmd/wmux-duo/policy.go` (modified)
- `cmd/wmux-duo/ui.go` (modified)
- `cmd/wmux-duo/ui_test.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/REQUIREMENTS.md` (modified)
- `internal/daemon/duo.go` (modified)
- `internal/store/event.go` (modified)
- `internal/store/event_test.go` (modified)
- `internal/tui/event.go` (modified)
- `internal/tui/event_test.go` (modified)
- `internal/tui/picker.go` (modified)

## Phase 13 — 2인 교차 리뷰

Refs: RQ-60, RQ-61, RQ-64, RQ-70, DC-83, M-67

- [x] 기존 2인과 3인 선택을 유지하며 교차 리뷰 구성을 저장하고 복원한다.
- [x] 검토 권한은 읽기 전용으로 유지하고 단계별 모델 선택과 검토 이력 전달을 검증한다.
- [x] 자동 수정 한도 도달 시 마지막 반려 사유를 보존하고 의견 표시와 기록 경계를 검사한다.

Files:
- `README.en.md` (modified)
- `README.md` (modified)
- `cmd/wmux-duo/flow.go` (modified)
- `cmd/wmux-duo/flow_test.go` (modified)
- `cmd/wmux-duo/integration_test.go` (modified)
- `cmd/wmux-duo/main.go` (modified)
- `cmd/wmux-duo/phase.go` (modified)
- `cmd/wmux-duo/policy.go` (modified)
- `cmd/wmux-duo/ui.go` (modified)
- `cmd/wmux-duo/ui_test.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/REQUIREMENTS.md` (modified)
- `internal/store/event.go` (modified)
- `internal/store/event_test.go` (modified)
- `internal/tui/event.go` (modified)
- `internal/tui/event_test.go` (modified)
- `internal/tui/picker.go` (modified)

<a id="v2-plan"></a>
## 이벤트 관제탑 V2 · 격리 실험과 검증

[합의한 요구사항](REQUIREMENTS.md#v2-requirements) · [설계와 TBD](DESIGN.md#v2-design) · [검증 절차](MANUAL_TEST_CHECKLIST.md#v2-checks)

Phase 0~13은 기존 버전 기록이다. 아래 순서는 실험 결과에 따라 조정할 초안이다. 각 단계는 별도 개발 빌드로 시험할 수 있게 나눈다. 시작 시 변경 파일을 기록하고 실패하는 검사부터 만든다. 종료 시 실제 변경으로 Files 블록을 작성하고 자동·수동 증거를 분리한다. 미확인 기능은 지원으로 표시하지 않는다.

기준 검사는 [E-01](EXPERIMENTS.md)의 세션 변수를 제외한 환경에서 수행한다. 일반 관제탑 보호 검사는 매 단계 M-68을 포함한다. Phase 14의 격리 모형은 [실행 절차](MANUAL_TEST_CHECKLIST.md#v2-checks)에서 확인한다. V2 운영 실행 경로는 아직 없다. 아래 명령은 해당 영역의 기존 회귀 검사 출발점이다.

## Phase 14 — 외부 설계자 연결 가능성 실험 (모형 완료)

Refs: RQ-74, RQ-75, RQ-81, DC-86, DC-87, DC-91, DC-93, M-68, M-72, M-73, M-74, M-75

- 진입 · v0.2.17 기준 코드와 격리한 일반 관제탑, 모의 CLI를 준비한다. 기준 검사 `go test ./internal/controller ./internal/daemon ./internal/tmux`.
- [x] 읽기 전용 연결 모형으로 두 화면에서 같은 설계자 대화로 이동한다. 기존 초대·이동을 사용하지 않는다.
- [x] 양쪽 지시 경쟁, 일반 대화 중 요청 보류, 명시적 응답과 일반 답 구분을 모의 실험한다. 제공자별 관측 가능 신호와 미지원 조건을 남긴다.
- 종료 · M-72~75의 성공·실패 근거로 DC-91·93을 검토한다. 안전한 판별이 불가능한 조합은 자동 전달을 열지 않는다. 첫 중간 시연은 외부 설계자 조회와 대기 사유까지다.
- 결과 · [E-17](EXPERIMENTS.md#e17). 두 화면의 이동과 보류를 확인했다. 제공자별 실제 전송은 DC-91·93 검증 전까지 잠가 둔다.

Files:
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `scripts/event-v2-preview.command` (added)
- `spikes/eventv2/link.go` (added)
- `spikes/eventv2/link_test.go` (added)
- `spikes/eventv2/main.go` (added)
- `spikes/eventv2/main_test.go` (added)

## Phase 15 — 실제 터미널에서 실행하고 안전하게 종료하기 (모형 완료 · 실모델 보류)

Refs: RQ-72, RQ-73, RQ-79, RQ-81, DC-85, DC-89, DC-92, M-68, M-70, M-71, M-79

- 진입 · Phase 14의 식별 결과가 있다. 기준 검사 `go test ./internal/providers/... ./internal/tmux ./internal/daemon`.
- [ ] 서비스별 모델·추론 수준 확인, 파일·명령 권한 제한과 회수, 실제 작업 창 이동을 검증한다. 소유 세션과 참조를 구분한다.
- [x] 부분 생성 실패, 무관한 창 혼재, pane 교체, 개별·일괄 종료에서 소유권을 다시 검사한다.
- 종료 · M-70·71·79의 증거와 제공자별 지원표를 남긴다. 자동으로 실행할 수 있는 범위를 DC-92에 기록한다.

- 결과 · [E-18](EXPERIMENTS.md#e18). 실제 tmux에서 모의 CLI의 이동·종료를 확인했다. 모델과 추론 옵션은 도움말까지, 권한 제한은 격리 셸까지 확인했다. 실모델 자동 실행은 보류한다.

Files:
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `spikes/eventv2/access_darwin_test.go` (added)
- `spikes/eventv2/main.go` (modified)
- `spikes/eventv2/main_test.go` (modified)
- `spikes/eventv2/owned.go` (added)
- `spikes/eventv2/owned_test.go` (added)

### Phase 15 추가 — 기존 이벤트 관제탑의 역할별 추론 선택

Refs: RQ-66, RQ-72, DC-77, DC-92, M-63, M-71

- [x] 2인·3인·교차 리뷰에서 각 에이전트의 추론 요청값을 선택하고 보존한다. 역할 창과 격리 실행에 함께 전달한다.
- [x] 기존 팀의 기본값, 설정 변경과 저장, 모의 CLI 인자, 설치본 도움말을 확인한다. [E-19](EXPERIMENTS.md#e19)에 범위를 기록한다.
- [ ] 실제 모델별 적용값 확인은 별도 실사용 검증으로 남긴다. V2 자동 시작 조건은 유지한다.

Files:
- `README.md` (modified)
- `cmd/wmux-duo/integration_test.go` (modified)
- `cmd/wmux-duo/policy.go` (modified)
- `cmd/wmux-duo/policy_test.go` (modified)
- `cmd/wmux-duo/ui.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/autonomous-tower/REQUIREMENTS.md` (modified)
- `internal/daemon/duo.go` (modified)
- `internal/store/event.go` (modified)
- `internal/store/event_test.go` (modified)
- `internal/tui/event.go` (modified)
- `internal/tui/event_test.go` (modified)
- `internal/tui/mainchoice.go` (modified)
- `internal/tui/picker.go` (modified)

### Phase 15 리뷰 반영

Refs: RQ-66, RQ-74, RQ-75, DC-77, DC-86, M-63, M-72, M-75

- [x] 생성 전 검사 실패 시 설정 수정, 구버전 거부, 모델별 선택지, 분할 창 이동, 일시정지 이후 기존 응답 거부를 확인했다. [E-20](EXPERIMENTS.md#e20)

Files:
- `README.md` (modified)
- `cmd/wmux-duo/main.go` (modified)
- `cmd/wmux-duo/policy.go` (modified)
- `cmd/wmux-duo/policy_test.go` (modified)
- `cmd/wmux-duo/ui.go` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `internal/daemon/main.go` (modified)
- `internal/providers/codex/codex_test.go` (modified)
- `internal/providers/codex/login.go` (modified)
- `internal/store/event.go` (modified)
- `internal/store/event_test.go` (modified)
- `internal/tui/event.go` (modified)
- `internal/tui/event_test.go` (modified)
- `internal/tui/picker.go` (modified)
- `spikes/eventv2/link.go` (modified)
- `spikes/eventv2/main.go` (modified)
- `spikes/eventv2/main_test.go` (modified)

## Phase 16 — 문서 폴더와 팀 생성 화면 (격리 미리보기 완료)

Refs: RQ-71, RQ-72, RQ-73, RQ-74, RQ-81, DC-84, DC-85, DC-86, M-68, M-69, M-70, M-71, M-72, M-73

- 진입 · 실행·연결 가능 조합과 차단 이유가 정리됐다. 기준 검사 `go test ./internal/store ./internal/tui`.
- [x] 격리 미리보기에서 V2 선택, 네 문서 미리보기, Phase 선택, 새 설계자 또는 외부 설계자 선택, 연결 예약과 취소를 구현한다.
- [x] 구버전과 분리된 저장·재열기 경로를 검증한다. 생성 직후 작업은 잠겨 있어야 한다.
- 종료 · M-68~73을 확인하고 구현을 시작하지 않은 채 생성·관찰·종료를 시연한다.

- 결과 · [E-21](EXPERIMENTS.md#e21). 최근 구성 한 건만 불러온다. 실험용 일반 세션으로 시험했으며 운영 세션과 모델은 열지 않았다.

Files:
- `README.md` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `scripts/event-v2-preview.command` (modified)
- `spikes/eventv2/form.go` (added)
- `spikes/eventv2/main.go` (modified)
- `spikes/eventv2/main_test.go` (modified)
- `spikes/eventv2/owned.go` (modified)
- `spikes/eventv2/plan.go` (added)
- `spikes/eventv2/plan_test.go` (added)

## Phase 17 — 진행 관찰, 개입, 재시작 (격리 모형 완료)

Refs: RQ-75, RQ-78, RQ-79, DC-87, DC-89, DC-91, DC-94, M-74, M-75, M-76, M-79, M-80

- 진입 · Phase 16에서 식별 가능한 역할 창을 만들 수 있다. 기준 검사 `go test ./internal/tui ./internal/controller ./internal/daemon`.
- [x] 타임라인과 대기 이유, 실제 터미널 이동, 개입·보류·중단·재개를 모의 작업으로 검증한다. 늦은 결과와 재시작을 다룬다.
- 종료 · M-74~76·79·80에서 자동 진행 차단과 소유권 보존을 확인하고 DC-94의 복구 범위를 결정한다.

- 결과 · [E-22](EXPERIMENTS.md#e22). 부모 실험과 창을 유지한 채 관제 프로세스만 복구한다. 전체 운영 데몬 복구는 미검증이다.

Files:
- `README.md` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `spikes/eventv2/controls.go` (added)
- `spikes/eventv2/main.go` (modified)
- `spikes/eventv2/main_test.go` (modified)
- `spikes/eventv2/monitor.go` (added)
- `spikes/eventv2/monitor_test.go` (added)
- `spikes/eventv2/owned.go` (modified)

## Phase 18 — 구현, 리뷰, 필요시 설계 요청 (격리 모형 완료)

Refs: RQ-72, RQ-75, RQ-76, RQ-77, RQ-78, DC-85, DC-87, DC-88, DC-91, DC-92, DC-93, M-71, M-74, M-75, M-76, M-77, M-78

- 진입 · 개입과 중단을 검증한 격리 모의 CLI만 대상으로 한다. 실제 제공자는 권한·응답 검증 전까지 잠근다. 기준 검사 `go test -tags duo ./cmd/wmux-duo ./internal/controller ./internal/daemon`.
- [x] 승인된 한 Phase를 구현→검토→수정 순으로 진행하고 사용자 테스트 확인을 기다린다. 설계 판단이 없는 경우 설계자 호출 수를 확인한다.
- [x] 질문·설명·문서 변경을 구분한다. 변경 시 재승인 후 원래 수정 횟수로 이어간다.
- 종료 · M-71·74~78을 재현하고 두 Phase 중간 버전을 사용자가 확인할 수 있다.

- 결과 · [E-23](EXPERIMENTS.md#e23). 실제 tmux의 모의 CLI로 두 Phase와 설계 분기를 검증했다. 사용자 프로젝트에는 변경본을 쓰지 않는다.

Files:
- `README.md` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `spikes/eventv2/controls.go` (modified)
- `spikes/eventv2/cycle.go` (added)
- `spikes/eventv2/cycle_test.go` (added)
- `spikes/eventv2/dispatch.go` (added)
- `spikes/eventv2/main.go` (modified)
- `spikes/eventv2/monitor.go` (modified)

### Phase 16~18 리뷰 후속

Refs: RQ-72, RQ-75, RQ-76, RQ-77, RQ-78, DC-85, DC-87, DC-91, DC-92, M-71, M-74~78

- [x] 복합 단계 번호와 추론 후보를 검사하고 문서 변경 시 과거 답변을 폐기한다. 일반 대화와 직접 개입을 구분하고 미확인 전달을 보류한다. [E-24](EXPERIMENTS.md#e24)

Files:
- `cmd/wmux-duo/phase.go` (modified)
- `cmd/wmux-duo/policy.go` (modified)
- `cmd/wmux-duo/policy_test.go` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `internal/phaseplan/parse.go` (added)
- `internal/tui/event.go` (modified)
- `spikes/eventv2/controls.go` (modified)
- `spikes/eventv2/cycle.go` (modified)
- `spikes/eventv2/dispatch.go` (modified)
- `spikes/eventv2/main.go` (modified)
- `spikes/eventv2/plan.go` (modified)
- `spikes/eventv2/plan_test.go` (modified)

## Phase 19 — 최종 기록과 설계자 인계 (격리 모형)

Refs: RQ-77, RQ-80, DC-90, DC-95, M-78, M-81

- 진입 · Phase별 결과와 설계 결정이 추적 가능하다. 기준 검사 `go test ./internal/controller ./internal/tui`.
- [x] DC-95를 결정하고 기록 생성, 검토, 전달을 분리한다. 연결 해제와 대상 변경을 처리한다.
- 종료 · M-81에서 누락·오전송 없이 결과와 남은 문제를 확인한다.

- 결과 · [E-24](EXPERIMENTS.md#e24). 실험 종료 후에도 기록을 보존한다.

Files:
- `README.md` (modified)
- `docs/autonomous-tower/DESIGN.md` (modified)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)
- `spikes/eventv2/controls.go` (modified)
- `spikes/eventv2/cycle.go` (modified)
- `spikes/eventv2/cycle_test.go` (modified)
- `spikes/eventv2/dispatch.go` (modified)
- `spikes/eventv2/form.go` (modified)
- `spikes/eventv2/handoff.go` (added)
- `spikes/eventv2/main.go` (modified)
- `spikes/eventv2/monitor.go` (modified)
- `spikes/eventv2/plan.go` (modified)

## Phase 20 — Test Hardening

Refs: RQ-74, RQ-75, RQ-76, RQ-77, RQ-78, RQ-79, RQ-81, DC-86, DC-87, DC-88, DC-89, DC-91, DC-92, DC-93, DC-94, M-68, M-73, M-74, M-75, M-76, M-77, M-78, M-79, M-80

- 진입 · 주요 흐름과 오류 복구를 모의 실행할 수 있다. 기준 검사 `go test -race -tags duo ./internal/... ./cmd/wmux-duo`.
- [x] 동시 연결, 직접 입력 직전 전송, 중복·지연 결과, 승인 만료, 종료 직전 pane 교체와 재시작을 반복한다. 기존 일반·이벤트 경로를 회귀 검사한다.
- 종료 · 오발송·무단 쓰기·중복 생성·비소유 종료가 없어야 한다. 실패는 재현 절차와 함께 기록한다.

- 결과 · [E-25](EXPERIMENTS.md#e25). 모의 경합과 기존 이벤트 회귀를 통과했다.

Files:
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `spikes/eventv2/hardening_test.go` (added)

## Phase 21 — Integration Test (모의 통과 · 실모델 일부 실패)

Refs: RQ-71, RQ-72, RQ-73, RQ-74, RQ-75, RQ-76, RQ-77, RQ-78, RQ-79, RQ-80, RQ-81, DC-84, DC-85, DC-86, DC-87, DC-88, DC-89, DC-90, DC-91, DC-92, DC-93, DC-94, DC-95, M-68, M-69, M-70, M-71, M-72, M-73, M-74, M-75, M-76, M-77, M-78, M-79, M-80, M-81

- 진입 · Phase 20 통과와 시험 환경 준비. 기준 검사 `make test vet` 및 V2 전용 검사 추가.
- [x] 새 설계자와 외부 설계자를 각각 선택해 문서 준비부터 설계 개입, 재승인, 완료와 종료까지 검증한다. 실제 제공자 검증과 모의 결과를 구분한다.
- 종료 · M-68~81의 결과, 지원 조합, 남은 제약과 배포 판단을 기록한다. 공개 배포는 별도 결정이다.

- 결과 · [E-26](EXPERIMENTS.md#e26). 실모델은 기존 격리 어댑터로 최소 응답만 확인했다. 운영 도입 보류.

Files:
- `cmd/wmux-duo/live_smoke_test.go` (added)
- `docs/autonomous-tower/EXPERIMENTS.md` (modified)
- `docs/autonomous-tower/IMPLEMENT.md` (modified)
- `docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md` (modified)

## 현재 인계

- `feat/event-tower-v2` · 운영 기준 `af926f9` (v0.2.17), 계획 `2f5b80c`. Phase 14·15 격리 모형의 결과는 E-17·18에 있다. 설치본은 변경하지 않았다.
- 기존 이벤트 팀의 추론 선택은 E-19에서 검증했다. 리뷰 수정은 E-20, Phase 16 격리 미리보기는 E-21에 있다.
- 관찰·재시작과 자동 반복은 E-22·23, 리뷰 반영과 인계는 E-24, 회귀와 통합은 E-25·26에 있다. DC-95는 사용자 검토 후 명시적 전달로 정했다.
- DC-91~94의 운영 조건과 M-66·67, M-68~81 실사용 확인이 남았다. Codex·Claude의 격리 실행 실패를 먼저 진단한다. 별도 승인 전까지 실모델 호출을 반복하지 않는다. 실모델 응답 식별, 권한 회수, 추론 실행값을 확인하기 전 V2 자동 시작과 외부 전송은 계속 차단한다.
