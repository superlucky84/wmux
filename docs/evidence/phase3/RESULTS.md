# Phase 3 실증 기록

- 일자: 2026-11-28
- 상태: Phase 3 종료. 화면 계약은 [DESIGN 11.2절](../../DESIGN.md#112-phase-3-화면-계약), 기본 동작은 [DESIGN 12.5절](../../DESIGN.md#125-phase-3-기본-동작)에 있다.
- 환경: macOS arm64, Go 1.27.3, tmux 3.5a(시스템)와 3.8(공식 소스를 Phase 0과 같은 설정 `--disable-utf8proc --disable-jemalloc`으로 scratch 폴더에 빌드, tarball SHA-256 대조). Bubble Tea v2.1.1, Bubbles v2.2.1, Lip Gloss v2.0.5(Phase 0 데모와 같은 판).
- 범위: 화면은 가짜 데몬 응답과 자체 데몬으로, tmux 동작은 자체 서버(`-f /dev/null`)와 `script`로 붙인 client로 검사했다. 사용자 tmux 서버에 키를 등록하지 않았고 사용자 설정 파일은 읽기만 했다(키 충돌 확인용, 검사에서는 끔). 모델 호출 0회.

## 무엇을 만들었나

| 경로 | 내용 |
| --- | --- |
| `internal/tui/` | 관제탑 화면(세션 목록·기록·상세(답변/대기열/미리보기)·입력창, 좁은 화면 탭, 도움말·진단·중계 확인·F3 목록), 목록 레이어(탑 → 세션, `/` 검색, 접기 저장, `a` 주의 목록, 보류 화면), 복사, view 정리 |
| `internal/tmux/move.go` | Phase 0 이동 후보의 Go 판: 경로 5종과 view 생성·재사용·정리, hook·group 허용, 3.8 공유 선택, modal pane, `active-pane` 켜기 |
| `internal/daemon/` | 이동 대상 확인(`session.locate`), 미리보기, 최근 답변, 탑 이벤트, 멤버 pane 목록, 알림(설정 파일, 한 번씩) |
| `internal/controller/replies.go` | 최근 답변·탑 이벤트·별칭·작업과 지시의 세션 조회 |
| `internal/store/private.go` | 상태 폴더의 0600 JSON·파일 원자적 쓰기 |
| `cmd/wmux/` | `ui`, `sidebar`, `pick`, `popup`, `keys status|install|remove`, `send`, `queue`, `replies` |

## 자동 검사

Phase 3에서 새로 넣은 최상위 검사는 31개다(A+C 결정 뒤 1개 추가).

| 패키지 | 새 검사 | 주요 관측 |
| --- | --- | --- |
| `internal/tui` | 19 | 탑·세션·상태·대상·시점 표시, `!별칭`·선택 대상에만 제출, 모르는 별칭은 초안 유지, 세대 변경 뒤 한 번 보류, 응답 후 규칙의 기준 세션, 상태 갱신·폭 변경 중 초안·커서·읽던 위치 유지, 중계 전 출처·전체 내용 확인, 미리보기는 요청 때만, 결과 불명 정리, 6개 크기×3입력 18조합의 실제 커서 좌표(도움말·포커스 왕복·크기 변경 포함), 붙여넣기·Enter·한글 입력은 제출 안 함(한글 Ctrl+ㄴ은 제출), 작은 화면의 초안 유지와 좁은 머리줄, 탑 전환 때 초안 분리, 초안 커서 위치 저장·복원, 목록 레이어의 검색·접기 저장(0600)·주의 목록·이동 경로 기록·보류 화면 선택지·취소, view 정리 |
| `internal/tmux` | 8 | 3.5a 자체 서버: 같은 window·혼자인 session의 다른 window·다른 session(빈/같은 window/다른 window)·view 생성·재사용·복귀 뒤 정리에서 호출자만 움직이고 다른 client는 그대로, 바뀐 pane·hook 보류와 한 번 허용·기존 group 보류와 정확한 group만 한 번 허용. 보통 붙은 client(`active-pane` 없음)는 다른 client가 없으면 바로 이동하고 다른 client가 그 window를 볼 때만 보류, 그 client에 켠 뒤에는 이동하고 다른 client는 그대로(사용자 결정 A+C). 3.8 자체 서버: 다른 client가 보는 window의 pane은 보류, 보지 않는 window는 view로 이동, 이미 선택된 pane은 허용. 경로 명령의 tmux 조건 |
| `internal/daemon` | 1 | 알림은 별칭을 담아 한 번씩, 설정의 사건 종류만 |
| `internal/providers/codex` | 1 | 사용 한도 응답에서 허용 여부와 풀리는 시각만 읽음 |
| `cmd/wmux` | 2 | 실제 팝업 끝단(보통 붙은 client, 3.5a·3.8): `keys install`(쓰이는 키는 `--yes` 없이 거절) → client에서 prefix+F11 → 팝업의 `wmux pick` → 아래·Enter → 그 client가 세션 pane으로 이동, Esc는 이동 없음, `keys remove`. 구조화 CLI(`send`·`queue`·`replies`)와 `ui --snapshot` |

- `go test -race -count=1 ./...` 3회, `make test vet`, `CGO_ENABLED=0 go test ./internal/...` 통과.
- tmux 3.8을 PATH 앞에 둔 `internal/tmux`, `internal/tui`, `cmd/wmux`의 팝업·실행·재개 검사 통과(3.8에서는 `active-pane` 검사가 건너뛰고 공유 선택 검사가 돈다).

## 실제 CLI 관측

- Codex 0.172.0 사용 한도: 계정이 한도에 걸린 동안 소유 stdio app-server에 `account/rateLimits/read`를 한 번 보냈다(모델 호출 0회). `ordinaryUsageAllowed: false`, 주 창 `usedPercent: 100`과 `resetsAt`이 왔다. `wmux setup`이 `usage_limited · Codex 사용 한도 소진 · 11-28 20:21에 풀림`을 보였다. 계정 식별 필드는 저장하지 않았다. [근거](codex-usage-limit-current.json).

## 도중에 찾아 고친 것

- 좁은 화면 머리줄이 공유·자동화 상태를 잘라냈다. 폭에 맞춰 메인 세부 → 이름 순으로 줄이고 공유·자동화는 남긴다.
- 보조 view는 원본과 window를 공유하므로 pane의 session으로 view가 보고될 수 있다. 그러면 view의 view를 만들 수 있었다. 대상 session이 wmux view이면 group에서 원본을 찾아 계획하고, 호출자의 view는 원본 기준으로 찾는다(같은 pane을 view ID로 가리켜도 기존 view 재사용을 검사로 확인).
- 초안을 저장할 때 커서를 항상 끝으로 적고 있었다. 줄·열에서 글자 위치를 계산해 저장하고 복원한다.
- 목록 레이어가 관제탑 화면을 새 window로 띄울 때 `WMUX_HOME`을 넘기지 않아 기본이 아닌 상태 폴더에서는 데몬을 찾지 못했다.
- 탑 전환의 초안 저장을 순서 실행(`tea.Sequence`)으로 묶었다가 검사 루프에서 저장이 빠졌다. 서로 다른 탑의 저장과 읽기라 순서가 필요 없어 묶음 실행으로 바꿨다.
- 데몬의 기존 `Notify` 메서드와 이름이 겹쳐 알림 필드를 `Notices`로 했다.

## 범위 밖과 남은 것

- 실제 Ghostty에서의 한글 조합 중 표시, F키·팝업 키, macOS 일반 클립보드, 알림 표시, 사용자 tmux 설정에서의 키 등록은 Phase 8 사용자 확인이다.
- 메인 에이전트 대화와 자연어 지시는 Phase 4다. 지금 입력창은 `!별칭`이나 선택한 세션으로만 보낸다.
- 사용 한도는 Codex만 판정한다. Claude·Antigravity는 모델 없이 읽는 경로를 확인하지 않았다.

```sh
go test -race -count=1 ./...
make test vet
CGO_ENABLED=0 go test ./internal/...
PATH=<tmux 3.8 bin>:$PATH go test ./internal/tmux ./internal/tui ./cmd/wmux
```
