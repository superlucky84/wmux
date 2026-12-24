# 서비스별 남은 한도 표시 구현 계획

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md), [DESIGN.md](DESIGN.md), [MANUAL_TEST_CHECKLIST.md](MANUAL_TEST_CHECKLIST.md)
- 상위 계획: [전체 구현 계획](../IMPLEMENT.md)
- 기준 커밋: `99446ea` (`main`), 브랜치 `feat/usage-limits`

## Phase 1 — Codex와 Antigravity: 구현 완료, 사용자 확인 대기

Refs: RQ-57, DC-66, M-50

- [x] 서비스별 읽기(`TestUsageTurnsUsedIntoRemaining`, `TestUsageIsReadWhenTheLimitIsGone`, `TestUsageReadsEachGroupsShare`, `TestUsageIsNotAskedFromAnOlderCLI`, `TestUsageFailuresAreNotNumbers`).
- [x] 데몬 `usage.get`과 메모리 보관(`TestUsageIsReadOnlyWhenAskedAndOld`, `TestUsageKeepsTheLastNumbersWhenAReadFails`, `TestSlowUsageReadHoldsNothing`).
- [x] 머리줄·`/usage`·명령 팔레트·`wmux usage`(`TestHeadingShowsWhatIsLeftWithoutPushingTheRestOut`, `TestHeadingUsesTheSecondLineWhilePaused`, `TestHeadingLeavesOutNumbersThatAreNoLongerTrue`, `TestSlashUsageOpensTheDetailAndReadsAgain`).
- [x] 확인(2026-12-24, 별도 상태 폴더와 tmux 서버, 개발 빌드, Codex 0.179.0·Antigravity 1.6.3): 두 서비스의 5시간·주간 값과 초기화 시각이 표시됐고, 너비 80~150에서 기존 머리줄 정보가 그대로였다.

## Phase 2 — Claude Code: 미착수

- [ ] 상태줄 명령으로 `rate_limits`만 받아 데몬에 넘기는 경로를 만든다.
- [ ] 사용자가 켤 때만 `settings.json`에 등록하고, 이미 있는 상태줄은 덮어쓰지 않으며, 끄면 되돌린다.
- [ ] 첫 응답 전과 오래된 값의 표시를 확인한다.

기준 검증: `go vet ./...`, `go test -race ./...`.
