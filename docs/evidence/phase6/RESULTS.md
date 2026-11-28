# Phase 6 실증 기록

- 일자: 2026-11-29
- 상태: Phase 6 종료. 계약은 [DESIGN 14.1절](../../DESIGN.md#141-phase-6-배포업데이트-계약), 절차는 [RELEASING](../../RELEASING.md)에 있다.
- 환경: macOS arm64, Go 1.27.3, tmux 3.5a, Homebrew 5.x, 시스템 Ruby 2.6.10.
- 범위: 배포물은 임시 폴더에만 만들었다. 태그·GitHub Release·저장소의 formula·사용자 Homebrew 설치는 없다. 모델 호출 0회.

## 배포물과 formula

`RELEASE_ALLOW_DIRTY=1 RELEASE_DIST=<임시> RELEASE_FORMULA=<임시> scripts/release.sh 0.1.0`으로 확인했다.

| 확인 | 결과 |
| --- | --- |
| 묶음 | `wmux_0.1.0_darwin_arm64.tar.gz`, `wmux_0.1.0_darwin_amd64.tar.gz`. 각각 `wmux`, `LICENSE`, `README.md`. `file`로 arm64·x86_64 Mach-O 확인 |
| checksum | `checksums.txt`의 SHA-256 두 개가 formula의 `sha256`과 같고 URL이 `releases/download/v0.1.0/…` |
| 실행 | 풀어 낸 arm64 실행 파일: `wmux 0.1.0 · commit … · built … · go1.27.3 · darwin/arm64 · 지원 환경 …`, `--short`는 `0.1.0` |
| formula 문법 | `ruby -c` Syntax OK |
| `brew style` | 처음에 `FormulaAudit/ComponentsOrder`(depends_on을 on_macos 앞으로) 1건 → 스크립트를 고친 뒤 위반 0 |
| `brew audit` | 경로로는 실행할 수 없다(`brew audit [path ...]` 비활성). tap한 뒤의 M-20에서 `brew audit --strict wmux` |
| launchd PATH | 풀어 낸 실행 파일을 `env -i PATH=/usr/bin:/bin:/usr/sbin:/sbin`로 `daemon run` → tmux를 찾아 대기, `daemon status`가 `wmux daemon 0.1.0`. 보강 전 빌드는 같은 환경에서 `tmux not found`로 멈췄다 |

## 자동 검사

| 패키지 | 검사 | 관측 |
| --- | --- | --- |
| `cmd/wmux` | `TestReleaseBuildMakesRunnableArchivesAndAMatchingFormula` | 스크립트를 임시 폴더로 실행. checksum·formula 일치, 필수 항목(version·license·tmux·service·PATH·caveats·test), `ruby -c`, 이 칩의 묶음을 풀어 version과 데몬 시작(짧은 PATH, 새 상태 폴더 0700·DB 0600), hello의 데몬 버전으로 다른 버전 안내 |
| `cmd/wmux` | `TestVersionNoteOnlyForAnotherDaemonVersion`, `TestExtendPathAddsTheUsualCLIFoldersOnce` | 같은 버전·모르는 버전은 조용함, 다르면 `brew services restart wmux` 안내. PATH 보강은 있는 폴더만 한 번씩 뒤에 붙임 |
| `cmd/wmux` | `TestKeysNeverReplaceABindingFromTheUsersConfig`, `TestConfigLinesAreReadWithTheirFlags` | 사용자 설정 파일의 ccmux `prefix + C-p`: install·`--yes`·remove 모두 거절, tmux 키와 파일 그대로. 설정 줄 9가지(`-T`·`-N "…"`·`-n`·`-r`·주석·다른 키) |
| `cmd/wmux` | `TestCredentialsNeverReachTheStateFolder` | 가짜 Claude 세션의 peer key(실제 형식의 무작위 토큰)로 실제 전송 경로를 지나 `delivery_unknown`까지 간 뒤, 상태 폴더 모든 파일에 그 토큰과 로그인 출력의 이메일이 없음 |
| `internal/store` | `TestVersionOneDatabaseIsUpgradedInPlace`(확장) | v1 DB를 올리면 자료 보존, `backups/wmux-v1-*.sqlite` 한 개(0600, 스키마 1·자료 그대로), 다시 열면 사본을 더 만들지 않음 |
| `internal/daemon` | `TestHelloCarriesTheDaemonVersion` | hello에 데몬 버전 |

바꾼 기존 검사 2개: `daemon status`의 메인 항목이 Phase 1의 `unavailable` 문구에서 `관제탑별`로 바뀌어 `TestTowerCommandsGoThroughTheDaemon`, `TestDaemonKeepsDispatchingWithoutClientsOrTheMainExecutor`의 기대 문구를 고쳤다(검사하는 동작은 같다).

전체: `go test -race -count=1 ./...` 통과, `make vet` 통과, `make test` 통과. 중간에 `make test` 한 번에서 `cmd/wmux`가 실패했는데 출력을 줄여 보느라 이름을 남기지 못했다. 캐시 없이 `cmd/wmux` 5회, 전체 5회를 다시 돌려 재현되지 않았다. Phase 7의 반복 실행 항목으로 넘긴다.

## Homebrew 쪽 부작용(사용자 확인 필요)

처음 `brew style`을 `HOMEBREW_NO_INSTALL_FROM_API=1`과 함께 실행해 Homebrew가 `homebrew/core` tap을 `/opt/homebrew/Library/Taps/homebrew/homebrew-core`(약 1.4GB)에 받았고, `brew style`용 gem을 Homebrew의 `Library/Homebrew/vendor/bundle`에 설치했다. wmux나 다른 패키지는 설치하지 않았다. 되돌리는 `brew untap homebrew/core`는 이 세션에서 실행하지 않았다(사용자 결정).

## 남은 것

- 태그 `v0.1.0`, GitHub Release, formula 커밋: 공개 결정 뒤 [RELEASING](../../RELEASING.md) 절차.
- M-20(공개 tap 설치·`brew audit`·`brew services`)과 M-21(구버전 설치본에서의 업데이트): Phase 8 사용자 확인.
