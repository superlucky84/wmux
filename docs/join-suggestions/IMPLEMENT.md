# 기본 관제탑과 새 에이전트 가입 제안 구현 계획

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md), [DESIGN.md](DESIGN.md), [MANUAL_TEST_CHECKLIST.md](MANUAL_TEST_CHECKLIST.md)
- 상위 계획: [전체 구현 계획](../IMPLEMENT.md)
- 기준 커밋: `be4f311` (`main`)

## Phase 1 — 기본 관제탑과 가입 제안: done

Refs: RQ-53, DC-60, M-45

- [x] 데몬 `DefaultTower`와 `wmux daemon run` 연결(`internal/daemon/daemon.go` `ensureDefaultTower`, `cmd/wmux/control.go`), 데몬 테스트(`TestDefaultTowerIsMadeOnlyWhenThereIsNone`).
- [x] TUI 제안 감지·본 것 기록·알림줄·초대 화면 미리 선택(`internal/tui/suggest.go`, `tower.go`, `invite.go`, `render.go`), TUI 테스트(`TestNewAgentsAreSuggestedPreselectedAndNotAskedAgain`, `TestSeenRecordKeepsOtherScreensEntriesAndDropsOldOnes`).
- [x] 문서 반영(전체 설계 6.1절, README 한·영).
- [x] 실측(2026-12-22, 별도 상태 폴더·tmux 서버, 개발 빌드): 빈 상태 폴더에서 데몬이 `기본`(공유 끔)을 만들었고, 관제 화면을 연 채 Claude 둘을 띄우자 `새 에이전트 2개` 제안 → `Ctrl+N`(둘 다 `[새로 감지]` 미리 선택) → `Enter`로 둘 다 가입했다. `Esc`로 닫은 에이전트는 다시 제안하지 않았다. 초대 완료 알림이 다음 제안을 가리던 결함을 찾아 고쳤다(`TestSuggestionTakesTheNoticeLineWhenNewer`).

기준 검증: `go vet ./...`, `go test -race ./...`.
