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

## Phase 2 — Claude Code 상태줄: 구현 완료, 사용자 확인 대기

Refs: RQ-57, DC-66, M-51

- [x] 상태줄 명령이 한도만 받아 두고 데몬이 읽는다(`TestStatusLineInputKeepsOnlyTheLimits`, `TestStatusLineCommandKeepsTheReportAndNeverFails`, `TestReportsKeepTheTimeOfTheAnswer`).
- [x] 켜고 끄기, 사용자 상태줄 보호(`TestStatusLineSettingComesAndGoesWithoutTouchingTheRest`, `TestStatusLineSettingLeavesAUsersOwnAlone`, `TestStatusLineSettingStopsWhenSomebodyElseWrites`, `TestStatusLineOwnership`).

## Phase 3 — 세션별 계정 한도: 구현 완료, 사용자 확인 대기

Refs: RQ-57, DC-66, M-51

- [x] Codex 대화 기록과 Antigravity 상태줄(`TestSessionUsageIsTheLastAnswerOfTheThread`, `TestStatusLineInputIsAboutItsOwnSession`, `TestAntigravityStatusLineIsRegisteredBesideTheBuiltInOne`).
- [x] 계정으로 묶기(`TestReadingsAreGroupedByAccount`, `TestGroupingNeverMixesAccounts`, `TestAccountsKeepTheirPlace`, `TestUsageShowsTheAccountOfEachSession`).
- [x] 로그인된 계정은 새 프로세스로 읽는다(`TestUsageDoesNotUseTheSharedServer`).
- [x] 화면(`TestUsageShowsEachAccountWithItsSessions`).

확인(2026-12-24, 별도 상태 폴더·tmux 서버·임시 설정 폴더, Claude Code 2.1.357·Antigravity 1.6.3·Codex 기록 0.180.0):

- 등록 명령을 임시 폴더에 실행하고 그 설정으로 실제 세션을 열었다. Claude는 Haiku의 첫 답 뒤, Antigravity는 모델 호출 없이 한도가 왔다. Claude 화면에 상태줄이 보였다. 사용자 설정 파일은 그대로였다.
- 이 세션들과 실제 Codex 대화를 격리된 관제탑에 연결했다. 각 세션이 자기 계정에 묶였고, 12-18의 Codex 대화는 `계정 확인 전`으로 남았다. 세션 카드와 머리줄에 `⚠`가 보였다.
- [ ] 실제로 서로 다른 두 계정의 세션은 확인하지 않았다. 두 번째 계정은 만든 입력으로만 확인했다(M-51).

기준 검증: `go vet ./...`, `go test -race ./...`.

## Phase 4 — 화면에서 켜고 끄기: 구현 완료, 사용자 확인 대기

Refs: RQ-57, DC-67, M-52 · 기준 커밋 `7acf9c5` (`v0.2.12`), 브랜치 `feat/usage-toggle`

- [x] `/usage`의 `c`·`a`, 확인 화면, 결과 표시(`TestUsageTurnsSessionLimitsOnAndOff`, `TestUsageKeysReportAFailureAndStayQuietWhenClosed`, `TestStatusLineQuestionFitsSmallScreens`).
- [x] 사용자가 쓰는 상태줄 보호(`TestUsageKeysNeverChangeAUsersOwnStatusLine`, `TestTowerTurnsStatusLinesOnAndOff`).
- [x] 확인(2026-12-24, 별도 상태 폴더·tmux 서버·임시 설정 폴더, 개발 빌드): 실제 화면에서 `ㅊ`로 확인 화면이 열리고, `y`로 켜면 `statusLine`만 추가되고 다시 끄면 파일이 처음과 바이트까지 같았다. 이미 상태줄이 있는 Antigravity 설정은 바뀌지 않았다. 사용자 설정 파일은 그대로였다.

### PR #17 회귀 테스트

- [x] 초기화 시각이 두 계정과 겹치는 세션 분리 (`TestAmbiguousUsageDoesNotChangeEitherAccount`)
- [x] 상태줄 등록 기록 대조와 사용자 변경 보존 (`TestStatusLineProtectsCustomSettings`)
- [x] 한도별 조회 시각 보존과 머리줄 필터 (`TestUsageKeepsEachWindowReadTime`, `TestUsageHeaderAndDetailUseWindowAge`)
- [x] 한도 상세 화면 스크롤 (`TestUsageScrollReachesLastAccount`)
