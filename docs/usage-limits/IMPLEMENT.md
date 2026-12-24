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

## Phase 2 — Claude Code와 계정 구분: 구현 완료, 사용자 확인 대기

Refs: RQ-57, DC-66, M-50, M-51

- [x] 상태줄 명령이 한도만 받아 두고 데몬이 읽는다(`TestStatusLineInputKeepsOnlyTheLimits`, `TestStatusLineCommandKeepsTheReportAndNeverFails`, `TestLastUsageIsNotCached`).
- [x] 켜고 끄기, 사용자 상태줄 보호(`TestStatusLineSettingComesAndGoesWithoutTouchingTheRest`, `TestStatusLineSettingLeavesAUsersOwnAlone`, `TestStatusLineSettingStopsWhenSomebodyElseWrites`).
- [x] 계정과 오래된 세션(`TestAccountsAreNotMixed`, `TestQuietSessionDoesNotPutAnOldNumberBack`, `TestUsageDoesNotUseTheSharedServer`).
- [x] 확인(2026-12-24, Claude Code 2.1.357, 임시 설정 파일과 별도 tmux 서버, Haiku에 짧은 메시지 1회): 첫 답 뒤 5시간·주간 값이 `wmux usage`와 머리줄에 보였고 사용자 `settings.json`은 그대로였다. Claude 화면에 상태줄이 그려진 모습은 안내창에 가려 확인하지 못했다(M-51).
- [ ] Codex·Antigravity에서 실제로 계정을 바꾼 뒤의 표시는 확인하지 않았다(M-51).

기준 검증: `go vet ./...`, `go test -race ./...`.
