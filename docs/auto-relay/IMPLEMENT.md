# 토큰 한도 소진 자동 인계(Auto-Relay) 및 자동 승격 구현 계획

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md), [DESIGN.md](DESIGN.md), [MANUAL_TEST_CHECKLIST.md](MANUAL_TEST_CHECKLIST.md)
- 이슈: [#19](https://github.com/superlucky84/wmux/issues/19)
- 상위 계획: [전체 구현 계획](../IMPLEMENT.md)
- 기준 커밋: `47d38ba` (`main`), 브랜치 `feat/auto-relay-autopilot`

## Phase 1 — 스키마 · 컨트롤러 릴레이 정책 · 회로 차단기: done

Refs: RQ-58, RQ-60, DC-68, DC-69, DC-73, M-53, M-56

- **Entry criteria**: `main` 기준 `go vet ./...`와 `go test -race ./...` 통과.
- **Implementation checklist**:
  - [x] `internal/store/schema/0018_auto_relay.sql` 추가 (`controllers` opt-in 컬럼 및 `relay_runs` 테이블·유니크 인덱스).
  - [x] `internal/controller/relay.go` 신설: `RelayConfig`, `RelayRun`, `RelayStatus`, `ConfigureRelay`, `ResetRelay`, `SelectRelayCandidate`, `RecordRelayRun`(멱등성), `CheckCircuitBreaker`, `ExecuteEmergencyRelay` 구현.
  - [x] `internal/controller/snapshot.go`에 관제탑 릴레이 설정·차단 상태 필드 노출 및 `controller.go` `DeleteController` 정리 추가.
  - [x] `internal/controller/handoff.go`에 `Handoff.Relayed`, `Handoff.RelayID`, `Handoff.SupersededBy` 필드를 추가하고 기존 `dispatch.go` `limitedSQL` 경로 및 `already_relayed` 중복 차단 검증.
- **Baseline tests** (2026-12-26 통과):
  - `go vet ./...` 통과.
  - `go test -race ./internal/store/... ./internal/controller/...` 통과 (`store` 17.8s, `controller` 258.8s).
  - 신규 단위 테스트 통과: `TestAutoRelayMigrationDefaultsAndConstraints`, `TestRelayDefaultsOffAndNonRetroactive`, `TestRelayCandidateSkipsSameExhaustedAccount`, `TestRelayCircuitBreakerMaxHops`, `TestRelayCircuitBreakerMaxDurationAndMaxFailures`, `TestRelayIdempotentAcrossRestartsAndLimitedDispatch`.
- **Exit criteria**:
  - 마이그레이션과 컨트롤러 릴레이 정책·후보 선택·회로 차단기·멱등성 테스트가 모두 통과하고 기존 테스트 회귀가 없음.

Files:
- `internal/store/schema/0018_auto_relay.sql` (added)
- `internal/store/store_test.go` (modified)
- `internal/controller/relay.go` (added)
- `internal/controller/relay_test.go` (added)
- `internal/controller/handoff.go` (modified)
- `internal/controller/snapshot.go` (modified)
- `internal/controller/controller.go` (modified)
- `docs/auto-relay/DESIGN.md` (modified)
- `docs/auto-relay/IMPLEMENT.md` (modified)

## Phase 2 — 긴급 인계 패키지 조립기 · 2중 한도 소진 감지: done

Refs: RQ-58, RQ-60, DC-69, DC-70, DC-71, M-53, M-54

- **Entry criteria**: Phase 1 완료 및 통과.
- **Implementation checklist**:
  - [x] `internal/daemon/relay_pack.go` 신설: 고정 섹션 예산 기반 `BuildRelayPack`(원래 지시 + 읽기 전용 git 요약 + 최신 답변 끝부분 + 남은 `Handoff.Steps` 안내, 시크릿 미노출).
  - [x] `internal/daemon/relay.go` 신설:
    - 사전 선제 감지(`Remaining <= threshold` → `draining` 1회 정리 요청 → 유예 만료 시 긴급 인계 승격).
    - 사후 긴급 감지(`0%` 정지 또는 `observe`의 한도 초과 시그니처 감지 → 긴급 인계 패키지 즉시 전달).
    - 불명(`unclear`)·오래된(30분 초과) 한도 값에서 선제 전환 금지 가드.
    - 후보 부재 시 `halted` 기록 및 가장 빠른 `ResetsAt` 포함 사유 생성.
  - [x] `internal/daemon/observe.go`에 서비스별 한도 초과 시그니처 감지 훅 연결.
  - [x] `internal/daemon/daemon.go` 메인 루프에 `d.evaluateRelays(pass, now)` 연결 및 `internal/controller/relay.go` 조회/드레인 헬퍼 추가.
- **Baseline tests** (2026-12-26 통과):
  - `go vet ./...` 통과.
  - `go test -race -v ./internal/daemon -run "TestBuildRelayPack|TestRelay"` 통과 (6/6, 9.3s).
- **Exit criteria**:
  - 사전 선제(5% 정리 후 인계 / 유예 초과 시 긴급 승격)와 사후 긴급(0% / 한도 초과 시그니처) 경로 모두에서 다음 유휴 후보로 작업 맥락이 1회만 전달됨.

Files:
- `internal/controller/relay.go` (modified)
- `internal/daemon/relay_pack.go` (added)
- `internal/daemon/relay.go` (added)
- `internal/daemon/relay_launch.go` (added)
- `internal/daemon/relay_test.go` (added)
- `internal/daemon/observe.go` (modified)
- `internal/daemon/daemon.go` (modified)
- `docs/auto-relay/IMPLEMENT.md` (modified)

## Phase 3 — 자동 인계 승격 (Auto-Promote): done

Refs: RQ-59, DC-68, DC-72, M-55

- **Entry criteria**: Phase 2 완료 및 통과.
- **Implementation checklist**:
  - [x] `internal/controller/handoff.go`에 `AutoPromoteReady(ctx, now, daemonStartedAt)` 구현 (`finishHandoffKind`·`ReplyAsksUser` 재사용, `handoff.auto_promoted` 이벤트 기록, `auto_promote_enabled_at` 소급 방지, `DC-61` 1회 대체 유지).
  - [x] `internal/daemon/daemon.go` 메인 루프에 `d.svc.AutoPromoteReady(...)` 연결.
- **Baseline tests** (2026-12-26 통과):
  - `go vet ./...` 통과.
  - `go test -race -v ./internal/controller -run TestAutoPromote` 통과 (5/5, 9.1s).
- **Exit criteria**:
  - 승인된 인계 체인의 유휴 완료 답변은 자동 승격되고, 질문 대기(`?`)·권한 대기·오류 상태에서는 절대 자동 승격되지 않음.

Files:
- `internal/controller/handoff.go` (modified)
- `internal/controller/auto_promote_test.go` (added)
- `internal/daemon/daemon.go` (modified)
- `docs/auto-relay/IMPLEMENT.md` (modified)

## Phase 4 — 데몬 RPC · CLI · TUI(`/relay`) · 알림: done

Refs: RQ-61, DC-68, DC-73, M-53, M-55, M-56

- **Entry criteria**: Phase 3 완료 및 통과.
- **Implementation checklist**:
  - [x] `internal/daemon/handler.go`에 `relay.status`, `relay.config`, `relay.reset` RPC 추가.
  - [x] `internal/daemon/notify.go`에 `relay.draining`, `relay.completed`, `relay.halted`, `handoff.auto_promoted` 알림 포맷 추가(답변 원문 미포함).
  - [x] `cmd/wmux/relay.go` 및 `cmd/wmux/main.go` 추가 (`wmux relay status|on|off|config|reset [--tower ID] [--json]`).
  - [x] `internal/tui/relay.go` · `palette.go` · `render.go` · `format.go` · `tower.go`에 `/relay` 패널, 머리줄 릴레이 배지(좁은 폭 보호), 한영 키 호환 토글/리셋, 활동 로그 포맷 추가.
- **Baseline tests** (2026-12-26 통과):
  - `go vet ./...`, `go build ./cmd/wmux` 통과.
  - `go test -race -v ./internal/daemon -run "TestRelayRPC|TestRelayNotifications"` 통과 (2/2).
  - `go test -race -v ./internal/tui -run "TestTUIRelay|TestHeadingShowsRelay"` 통과 (2/2).
- **Exit criteria**:
  - CLI와 TUI에서 모든 릴레이·자동 승격 설정 조회/변경/차단 해제가 동작하고, 알림에 원문이 노출되지 않음.

Files:
- `internal/controller/relay.go` (modified)
- `internal/daemon/handler.go` (modified)
- `internal/daemon/notify.go` (modified)
- `internal/daemon/relay_test.go` (modified)
- `cmd/wmux/relay.go` (added)
- `cmd/wmux/main.go` (modified)
- `internal/tui/relay.go` (added)
- `internal/tui/relay_test.go` (added)
- `internal/tui/palette.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/format.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)
- `docs/auto-relay/IMPLEMENT.md` (modified)

## Phase 5 — 선택적 자동 `launch` 폴백 (`auto_launch`): done

Refs: RQ-58, DC-74, M-57

- **Entry criteria**: Phase 4 완료 및 통과.
- **Implementation checklist**:
  - [x] `internal/daemon/relay_launch.go` 구현 완성: `relay_auto_launch = 1`이고 유휴 후보가 없을 때 `relay_launch_providers` 중 소진되지 않은 다음 서비스로 `daemon/launch.go`를 비동기 호출해 원본 `project_root`에 새 세션 기동.
  - [x] `relay_runs.state = 'launching'` 상태 추적: 기동 완료 후 `ActivityIdle` 확인 시 보류된 긴급 인계 패키지 전달, `LaunchWait` 초과/기동 실패 시 실패 기록 및 회로 차단기/정지 처리.
- **Baseline tests** (2026-12-26 통과):
  - `go vet ./...` 통과.
  - `go test -race -v ./internal/daemon -run "TestRelayAutoLaunch"` 통과 (2/2, 5.2s).
- **Exit criteria**:
  - `auto_launch = 0` 기본값에서는 세션을 띄우지 않고, `auto_launch = 1`일 때만 후보 부재 시 안전하게 새 세션을 기동해 릴레이를 완료함.

Files:
- `internal/daemon/daemon.go` (modified)
- `internal/daemon/relay_launch.go` (modified)
- `internal/daemon/relay_test.go` (modified)
- `docs/auto-relay/IMPLEMENT.md` (modified)

## Phase 6 — Test Hardening: done

Refs: RQ-58, RQ-59, RQ-60, RQ-61, DC-68, DC-69, DC-70, DC-71, DC-72, DC-73, DC-74

- **Entry criteria**: Phase 1~5 구현 완료.
- **Implementation checklist**:
  - [x] 경계·회귀 테스트 강화 (`internal/daemon/relay_hardening_test.go`):
    - 데몬 재시작(stop/restart) 중 복구(`automation_paused`) 및 재개 후 중복 릴레이 0건 검증 (`TestRelayHardeningDaemonRestartNoDuplicate`).
    - 같은 계정을 공유하는 다중 세션이 동시에 소진됐을 때 핑퐁하지 않고 정지·초기화 시각 안내 검증 (`TestRelayHardeningSharedAccountNoPingPong`).
    - 드레인 중 대상 후보 제외(`Exclude`) 시 차순위 후보 폴백 + 원본 세션의 뒤늦은 `wmux handoff` `already_relayed` 차단 검증 (`TestRelayHardeningTargetExcludedMidDrainAndLateHandoffBlocked`).
    - 대용량(120KB+) 한글·이모지 멀티바이트 `BuildRelayPack` UTF-8 경계 및 결론 보존 검증 (`TestRelayHardeningHugeMultibytePackAndUTF8`).
- **Baseline tests** (2026-12-26 통과):
  - `go vet ./...` 통과.
  - `go test -race -count=3 -v ./internal/daemon -run "TestRelayHardening"` 통과 (12/12, 21.5s).
- **Exit criteria**:
  - 모든 경계·장애·동시성 테스트가 `-race` 포함 3회 연속 통과.

Files:
- `internal/daemon/relay_hardening_test.go` (added)
- `docs/auto-relay/IMPLEMENT.md` (modified)

## Phase 7 — Integration Test: done (자동 검증 완료, 실 CLI 수동 확인 대기)

Refs: RQ-58, RQ-59, RQ-60, RQ-61, M-53, M-54, M-55, M-56, M-57

- **Entry criteria**: Phase 6 완료.
- **Implementation checklist**:
  - [x] 데몬 + SQLite + 다중 세션 엔드투엔드 통합 테스트 (`internal/daemon/relay_integration_test.go`: `TestAutoRelayEndToEndProactiveAndReactive`, `TestAutoPromoteEndToEndWithRelay`).
  - [x] CLI 엔드투엔드 테스트 (`cmd/wmux/relay_test.go`: `TestRelayCLICommandsEndToEnd`).
  - [x] `README.md`에 `/relay`, `wmux relay` 안내 동기화.
  - [x] 통합 테스트에서 발견한 드레인→긴급 승격 시 hop 이중 집계 버그 수정 (`internal/controller/relay.go` `CheckCircuitBreakerForSource` · `COUNT(DISTINCT source_instruction_id)`, `internal/daemon/relay.go`).
  - [ ] 격리된 상태 폴더와 실제 tmux/CLI 환경에서 `MANUAL_TEST_CHECKLIST.md` (`M-53`~`M-57`) 수동 확인 (리눅스 헤드리스 VM 한계로 사용자 로컬 환경에서 최종 확인).
- **Baseline tests** (2026-12-26):
  - `go vet ./...` 통과.
  - `go test -race ./internal/store/... ./internal/controller/... ./internal/daemon/... ./internal/tui/...` 전체 통과 (`store` pass, `controller` 275.6s, `daemon` 110.8s, `tui` 19.1s).
  - `go test -race -v ./cmd/wmux -run TestRelayCLICommandsEndToEnd` 통과 (1.7s). (참고: `cmd/wmux` 전체 실행 시 `xcrun`/tmux PTY 의존 기존 테스트는 리눅스 헤드리스 VM 환경 제약으로 실패.)
- **Exit criteria**:
  - 전체 자동 통합·회귀 테스트 통과 및 문서·코드 동기화 완료.

Files:
- `internal/controller/relay.go` (modified)
- `internal/daemon/relay.go` (modified)
- `internal/daemon/relay_integration_test.go` (added)
- `cmd/wmux/relay_test.go` (added)
- `README.md` (modified)
- `docs/auto-relay/IMPLEMENT.md` (modified)

## Review Fixes (`doc-driven-reviewer-v1` 일괄 리뷰 반영): done

Refs: RQ-58, RQ-59, RQ-60, RQ-61, DC-68, DC-69, DC-70, DC-71, DC-72, DC-73, DC-74

- **리뷰 요약**: Phase 1~7 일괄 리뷰에서 도출된 Critical 3건(`C1`~`C3`), High 6건(`H1`~`H6`), Medium 4건(`M1`~`M4`), Low 2건(`L1`~`L2`) 전항목 반영 및 회귀 테스트 추가.
- **주요 수정 사항**:
  - `C1`: `relay_runs.prompt_instruction_id` 컬럼·인덱스 추가(`0018_auto_relay.sql`)로 선제 드레인 프롬프트 자체의 재릴레이 차단, 완료된 비인계 지시 제외, 세션당 활성 릴레이 대상 1건 제한, 비인계 자율 `wmux handoff` 완료 감지(`HasAutonomousHandoffSince`) 추가.
  - `C2`: `A → C` 인계 체인이 차순위 `C`로 긴급 폴백할 때 `Steps[0]`을 소비해 자기 인계 데드락 해소, `sharing_enabled = 0` 비인계 릴레이에서는 `Handoff`를 붙이지 않아 거짓 `⚠ 보고 누락?` 방지.
  - `C3`: 명시적 오류(`DetectLimitSignature`)와 일반 답변 배너(`DetectLimitBanner`, 320B 이하 줄 시작 고정 패턴)를 분리해 기술 설명 답변에서의 오탐 차단.
  - `H1`: `controllers.relay_reset_at` 추가 및 `HaltRelayFor`로 `state = 'halted'` 감사 행 기록, `checkCircuitBreakerTx`가 항상 최신 DB `relay_reset_at` 이후 이력만 집계하도록 수정해 `relay.reset` 후 즉시 재차단 방지.
  - `H2`~`H6`: 틱 내 대상 세션 중복 할당 방지·고아 `draining` 정리·정확한 hop 번호 집계(`H2`), `auto_launch` 비동기 고루틴 실행(`mainWG`/`mainCtx`)·빈 `ProjectRoot` 거부·다중 서비스 폴백·`PairingPending` 가드(`H3`), 트랜잭션 내 설정/상태 재검증(`H4`), `UsageOK`·비영 `ReadAt` 검증·관제탑별 `earliestReset`·바쁜 후보로 인한 선제 오정지 방지(`H5`), `AutoPromoteReady` 후보별 독립 트랜잭션·세션당 1건 제한·`RFC3339Nano` 통일(`H6`).
  - `M1`~`M4` · `L1`~`L2`: 기본 관제탑(`TmuxServer == ""`) 알림 소켓 폴백(`towerMemberSocket`) 및 `source_session_id` 연결(`M1`), TUI `RelayDraining` 머리줄 배지·`/relay order A,B|auto`·엄격한 인자 검증·`switchTower` 상태 초기화·스크롤 지원(`M2`/`L1`), CLI `fs.Visit` 기반 명시적 0/음수 검증 및 `relay off` 전용 `FlagSet` 분리(`M3`), `BuildRelayPack` 섹션 헤더 오버헤드 예약 및 `limitedBuffer` 캡(`M4`), 영어 도움말(`helpEn`)·TUI `helpText`·`README.md`·설계 문서 상태 동기화(`L2`).
- **Baseline tests** (2026-12-26 최종 통과):
  - `go vet ./...` 및 `go build ./cmd/wmux` 통과.
  - `go test -race -count=1 ./internal/store/... ./internal/controller/... ./internal/daemon/... ./internal/tui/...` 전체 통과 (`store` 16.9s, `controller` 331.6s, `daemon` 149.8s, `tui` 18.5s).
  - `go test -race -count=3 ./internal/daemon -run TestRelayHardening` 통과 (20.2s).
  - `go test -race -count=1 ./cmd/wmux -run TestRelay` 통과 (3.5s).

Files:
- `internal/store/schema/0018_auto_relay.sql` (modified)
- `internal/controller/relay.go` (modified)
- `internal/controller/relay_test.go` (modified)
- `internal/controller/handoff.go` (modified)
- `internal/controller/auto_promote_test.go` (modified)
- `internal/controller/snapshot.go` (modified)
- `internal/daemon/relay.go` (modified)
- `internal/daemon/relay_pack.go` (modified)
- `internal/daemon/relay_launch.go` (modified)
- `internal/daemon/observe.go` (modified)
- `internal/daemon/notify.go` (modified)
- `internal/daemon/relay_test.go` (modified)
- `internal/daemon/relay_hardening_test.go` (modified)
- `cmd/wmux/relay.go` (modified)
- `cmd/wmux/relay_test.go` (modified)
- `cmd/wmux/main.go` (modified)
- `internal/tui/relay.go` (modified)
- `internal/tui/relay_test.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/format.go` (modified)
- `README.md` (modified)
- `docs/auto-relay/REQUIREMENTS.md` (modified)
- `docs/auto-relay/DESIGN.md` (modified)
- `docs/auto-relay/IMPLEMENT.md` (modified)

## Handoff

- **완료된 항목**:
  - GitHub 이슈 [#19](https://github.com/superlucky84/wmux/issues/19) 등록 및 브랜치 `feat/auto-relay-autopilot` 생성.
  - `docs/auto-relay/` 4종 설계 문서(`REQUIREMENTS.md`, `DESIGN.md`, `IMPLEMENT.md`, `MANUAL_TEST_CHECKLIST.md`) 작성 및 구현 상태 동기화.
  - **Phase 1~7 구현 + `doc-driven-reviewer-v1` 일괄 리뷰 지적 15건 전항목 수정 및 전체 `-race` 회귀 검증 완료**.
- **다음 단계**:
  - PR 리뷰 및 머지.
  - 로컬 macOS/tmux 실 CLI 환경에서 `docs/auto-relay/MANUAL_TEST_CHECKLIST.md` (`M-53`~`M-57`) 최종 수동 확인.
- **블로커**: 없음 (실 CLI/tmux 수동 확인만 로컬 환경 필요).
- **기준 커밋 SHA**: `47d38ba` (`main`, `feat/auto-relay-autopilot` 브랜치에 Phase 1~7 + 리뷰 수정 전체 반영).
