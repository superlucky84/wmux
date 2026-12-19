# 알림 설정 노출 및 최종 보고 알림 구현 계획 (이슈 #4)

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md), [DESIGN.md](DESIGN.md), [MANUAL_TEST_CHECKLIST.md](MANUAL_TEST_CHECKLIST.md)
- 상위 계획: [전체 구현 계획](../IMPLEMENT.md)
- 기준 커밋: `6416ba9` (`main`, clean에서 시작)

## Phase 1 — 공유 설정 저장, `handoff.reported` 알림, 데몬 RPC: done

Refs: RQ-52, DC-59, M-44

진입 조건: 기준 커밋 `6416ba9` 깨끗한 작업 트리, 기존 `internal/daemon/notify.go` 동작 확인.

- [x] `internal/store/settings.go`에 `NotifySettings`, `DefaultNotifySettings` (`report` 포함), `NormalizeNotifySettings`, `ApplyNotifyToggle`, `LoadNotifySettings`, `SaveNotifySettings`(0600·원자적 쓰기·기타 키 보존) 구현.
- [x] `internal/daemon/notify.go`에서 `store.NotifySettings` 별칭 사용, `handoff.reported` → `report` 알림 추가(원문 비노출), `notifyMu` 기반 `getNotifySettings`/`setNotifySettings` 구현.
- [x] `internal/daemon/handler.go`에 `notify.get`, `notify.set` RPC 등록.
- [x] 단위·데몬 테스트 추가(`internal/store/settings_test.go`, `internal/daemon/notify_test.go`).

기준 검증: `go test -race ./internal/store ./internal/daemon` 통과.

Files:
- `internal/store/settings.go` (added)
- `internal/store/settings_test.go` (added)
- `internal/daemon/daemon.go` (modified)
- `internal/daemon/handler.go` (modified)
- `internal/daemon/notify.go` (modified)
- `internal/daemon/notify_test.go` (modified)

## Phase 2 — CLI `wmux notify`: done

Refs: RQ-52, DC-59, M-44

진입 조건: Phase 1 공유 설정 저장 계약 완료.

- [x] `cmd/wmux/notify.go`에 `wmux notify [status|on|off|reset] [대상...] [--json]` 구현.
- [x] `cmd/wmux/main.go`에 `notify` 명령 연결 및 `wmux help` 안내 추가.
- [x] `cmd/wmux/notify_test.go` 단위 테스트 추가.

기준 검증: `go test -race ./cmd/wmux -run TestNotifyCLI` 통과 및 빌드 바이너리 `wmux notify help` 확인.

Files:
- `cmd/wmux/main.go` (modified)
- `cmd/wmux/notify.go` (added)
- `cmd/wmux/notify_test.go` (added)

## Phase 3 — TUI `/notify` 오버레이 및 `Ctrl+K` 팔레트: done

Refs: RQ-52, DC-59, M-44

진입 조건: Phase 1 `notify.get`/`notify.set` RPC 완료.

- [x] `internal/tui/notify.go`에 알림 설정 오버레이(8개 항목 토글, `r` 기본값 복원, `Esc`/`q` 닫기, 좁은 높이 대응)와 `/notify on|off|reset` 단축 실행 구현.
- [x] `internal/tui/tower.go`, `palette.go`, `render.go`에 오버레이 상태/메시지 처리, `Ctrl+K` 팔레트 항목, 슬래시 명령·힌트, 도움말 연결.
- [x] `internal/tui/tower_test.go`(`fakeBackend` RPC 지원) 및 `internal/tui/notify_test.go` 테스트 추가.

기준 검증: `go test -race ./internal/tui` 통과.

Files:
- `internal/tui/notify.go` (added)
- `internal/tui/notify_test.go` (added)
- `internal/tui/palette.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 4 — 테스트 강화, 통합 검증 및 문서 동기화: done (자동 검증 완료, M-44 실사용 확인 대기)

Refs: RQ-52, DC-59, M-44

진입 조건: Phase 1~3 완료.

- [x] 전체 영향 패키지 `-race` 통합 검증: `go vet ./...`, `go test -race ./internal/store ./internal/controller ./internal/daemon ./internal/tui ./cmd/wmux` 모두 통과.
- [x] `doc-driven-reviewer-v1` 리뷰 반영(Warning 4건·Suggestion 4건): `notifyForm.loaded` 로드 실패 시 덮어쓰기 차단 및 재조회, 모달 종료 후 백그라운드 저장 오류 알림, 수동 편집 `settings.json` 대소문자·중복 정규화 및 `ApplyNotifyToggle` 일관 검증, `wmux notify on help` 오매칭 수정, `status --json` 평탄 형식 문서화, `osascript` `argv` 전달, `/notify` 오타 시 입력 보존, 좁은 화면 잘림 방지 및 엣지 케이스 테스트 보강.
- [x] `README.md`, 상위 `docs/DESIGN.md`·`docs/IMPLEMENT.md` 링크 연결 및 `docs/notifications/` 4종 문서 작성.
- [ ] macOS 실제 환경에서 `M-44` 수동 확인(`osascript` 데스크톱 알림·tmux `display-message` 시각 확인).

Files:
- `README.md` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/notifications/DESIGN.md` (added)
- `docs/notifications/IMPLEMENT.md` (added)
- `docs/notifications/MANUAL_TEST_CHECKLIST.md` (added)
- `docs/notifications/REQUIREMENTS.md` (added)

## 현재 인계 상태

- 완료(2026-12-19, 이슈 #4): 알림 설정 노출(`/notify`, `Ctrl+K`, `wmux notify`), `handoff.reported` → `report` 알림, `doc-driven-reviewer-v1` 리뷰 반영 및 전체 자동 검증(`go vet ./...`, `go test -race -count=1 ./internal/store ./internal/daemon ./internal/tui ./cmd/wmux`) 통과.
- 남은 일: 필요 시 macOS 실사용 환경에서 `M-44` 수동 확인(`osascript` 데스크톱 알림·tmux `display-message`).
- 차단 사항: 없음.
