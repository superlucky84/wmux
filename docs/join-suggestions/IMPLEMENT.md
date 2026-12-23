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

- [x] 후속 수정(2026-12-22, v0.2.5 Release 검사 실패에서 발견): 초대 화면을 연 뒤 도착한 제안이 목록 다시 읽기에서 미리 선택돼 별칭 입력 흐름이 일괄 초대로 바뀌던 시간 경쟁을 고쳤다(`inviteForm.preselected`, `TestReloadedInviteListKeepsTheUsersSelection`). `TestLetterShortcutsCreateTowerAndInvitePane`은 제안이 뜬 것을 기다린 뒤 미리 선택을 확인하고 `Space`로 풀어 단일 초대를 이어 가도록 결정적으로 바꿨다. 두 경쟁 모두 대기 시간을 일부러 넣어 재현한 뒤 수정을 확인했다.
- [x] 후속 수정(2026-12-23, v0.2.6 실사용에서 발견): 기본 관제탑은 tmux 서버가 비어 있어 `session.locate`가 `no tmux server set for the tower`로 거절했고, 관제 화면에서 원래 pane으로 이동·미리보기가 되지 않았으며 tmux 알림도 보내지 않았다. 이동·미리보기는 세션에 기록된 pane의 서버를, 알림은 관제탑에 서버가 없으면 그 세션의 서버를, 서버를 지정하지 않은 그 밖의 요청은 소속 세션이 모두 함께 쓰는 서버를 쓴다(`internal/daemon/view.go`, `notify.go`, `sessions.go` `memberSocket`, 실제 tmux 테스트 `TestTowerWithoutServerJumpsPreviewsAndNotifiesOnItsMembersServer` — 수정 전 코드에서 같은 오류로 실패함을 확인).

기준 검증: `go vet ./...`, `go test -race ./...`.
