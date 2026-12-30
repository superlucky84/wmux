# 자율 협업 관제탑 구현 계획

[요구사항](REQUIREMENTS.md) · [설계](DESIGN.md) · [수동 검증](MANUAL_TEST_CHECKLIST.md) · [실험 기록](EXPERIMENTS.md)

각 단계에서 실패하는 테스트를 먼저 작성하고 최소 구현 후 정리한다. 매번 전체 회귀와 M-53을 확인한다. 사용자가 개발 빌드를 시험한 결과를 기록하고 다음 단계 범위를 다시 정한다. Phase 2 이후는 잠정 계획이다.

단계별 구현은 Phase 4까지 연속 진행한다. 사용자는 중간 빌드를 별도로 시험할 수 있다. 코드 리뷰는 Phase 5 진입 직전에 한 번 진행한다.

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
- [ ] 격리된 개발 빌드에서 생성 미리보기·취소, 가짜 CLI 두 개 연결, 한쪽 실패·중복 재시도를 검증한다.
- [ ] pane 등록과 대화 식별을 따로 표시하고 식별 지연·Codex 자동 매칭 실패 시 전용 일회용 코드 확인·표시 전 중단·재시작 후 재요청을 검증한다.
- [ ] 데몬에서 기존 명령과 대기열의 작업 전달·팀 변경을 차단하고 거부 전후 상태를 비교한다. 실험 실행 명령과 종료 절차를 수동 검증 문서에 추가한다.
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
- [ ] 제출 1회당 검토 1회만 허용한다. 정지와 중복 차단을 먼저 구현하고 검토 결과를 표시한다.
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
- [ ] 반복·시간 제한, 버전별 승인, 수정 요청과 재검토, 사용자 테스트 대기를 연결한다.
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
- [ ] 중복 제출, 지연 응답, 정지 직전 경쟁, 장애 복구, 일반 세션 오인 사례를 반복 검증한다.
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

## 현재 인계

- 기준 `79163db` · Phase 1 `b3d30de` · Phase 2 `d4fbaf3` · Phase 3 `d2b0c03`. Phase 4 데모까지 구현했다. 체크하지 않은 항목은 실제 CLI와 사용자 검증을 포함한 종료 조건이 남았다.
- Phase 4 `5ed3774`까지 일괄 리뷰를 마치고 지적 사항을 Phase 5에서 수정했다. DC-73·74는 개발 빌드 실험안으로 한정한다. 실제 실행 성공과 사용자 한도 결정은 미확인이다.
