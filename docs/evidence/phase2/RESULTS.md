# Phase 2 실증 기록

- 일자: 2026-11-28
- 상태: Phase 2 종료. 세 서비스의 연결을 실제 CLI로 판정했다. 판정은 [DESIGN 5.10절](../../DESIGN.md#510-phase-2-서비스별-관문-판정), 기본 동작은 [DESIGN 12.4절](../../DESIGN.md#124-phase-2-기본-동작)에 있다.
- 환경: macOS arm64, Go 1.27.3, tmux 3.5a. Codex CLI 0.172.0, Claude Code 2.1.326, Antigravity 1.5.19(진입 때 1.5.16, 같은 날 자동 업데이트).
- 범위: 실제 CLI는 자체 tmux 서버(`-f /dev/null`)와 테스트 폴더에서만 실행했다. 사용자의 pane·대화·전역 설정·`~/.tmux.conf.local`은 바꾸지 않았고, 다른 세션의 메시징 키는 읽지 않았다. 근거 파일에는 대화 내용·인증값을 남기지 않았다(테스트 문구와 고정 답변 단어만 있다).
- 모델 호출: 고정 답변 단어를 요구하는 테스트 문구로만 했다. Codex는 탐색과 제품 경로에서 호출했고 제품 경로의 답변은 사용 한도로 실패했다. Claude는 탐색과 제품 경로 실행마다 1~2회 호출했다. Codex 실행·재시작과 Antigravity 셸 환경 실측은 `!` 셸 명령만 썼다(모델 호출 0회).

## 무엇을 만들었나

| 경로 | 내용 |
| --- | --- |
| `internal/proc/` | `ps` 기반 프로세스 표(PID·부모·시작 시각·실행 파일), 계보, 시작 시각으로 확인하는 자손 판정 |
| `internal/tmux/` | socket을 명시한 서버만 사용, 서버 식별 키, pane 메타데이터와 정확한 조회(없는 pane의 빈 값을 `ErrPaneGone`으로), CLI 감지(둘이면 모호함), tmux 3.4 이상 확인 |
| `internal/providers/codex/` | 소유 stdio app-server 클라이언트(허용 메서드 3개), rollout 읽기와 관측 위치, 시도별 결정적 `clientUserMessageId`, 제출·준비·접수 조회, 짝 맞추기 확인, 로그인 확인 |
| `internal/providers/claude/` | PID registry 결합, idle에서만 peer 전달과 transcript 접수 대기, 시도별 결정적 `msg_id`, transcript 읽기, 로그인 확인 |
| `internal/providers/antigravity/` | 능력 보고(결합 제한, 나머지 불명·미지원), 대화 ID 환경 값 읽기 |
| `internal/providers/login.go` | 로그인 상태(`ready`·`logged_out`·`not_installed`·`unknown`)와 1분 캐시 |
| `internal/controller/` | 결합의 CLI 프로세스, 관측 위치, 지시가 시작한 작업, 짝 맞추기, 실행 의도, 재개·재시작(새 가입 세대와 이전 세대 지시 보류), `limited` 경로의 직접 지시 제한 |
| `internal/daemon/` | 후보·초대·참여·제외·새 세션·재개·재시작·서비스 상태 메서드, Codex·Claude 관측 주기, 시작 때 실행 의도 복구 |
| `internal/transport/` | 연결한 프로세스의 UID·PID(macOS `LOCAL_PEERCRED`·`LOCAL_PEERPID`, Linux `SO_PEERCRED`) |
| `internal/store/schema/` | migration 0002~0006 |
| `cmd/wmux/` | `setup`, `join`, `session candidates|invite|launch|resume|restart|exclude`, `providers`, `tower create --tmux-socket` |

## 실제 CLI 실측

| 실측 | 결과 | 근거 |
| --- | --- | --- |
| Codex queue 전달(탐색) | 소유 app-server의 `thread/queue/add`를 실행 중 TUI가 가져가 실행했다. rollout의 `client_id`가 보낸 값과 같았다. 작업 중 넣은 항목은 `thread/queue/list`에 보였다가 현재 작업 뒤에 실행됐다. | [codex-live-queue](codex-live-queue-current.json) |
| Codex 제품 경로 | 초대 → 코드 → `!wmux join --code` → rollout 확인 → 직접 지시 → queue 전달 → TUI 소비 → "시작됨" → 답변 스냅샷 → `completion_pending`. 첫 실행은 계정 사용 한도로 답변 전에 멈췄고, 같은 날 20:22 한도가 풀린 뒤 다시 실행해 통과했다. | [codex-product-live](codex-product-live-current.json) |
| Codex 실행·재시작 | `session launch` → 짝 맞추기 → idle 관측 → `session restart --confirm` → 같은 pane에서 `codex resume` → 다시 짝 맞추기로 같은 thread, 가입 세대 2를 확인했다. 모델 호출 0회. | [codex-launch-restart](codex-launch-restart-current.json) |
| Claude peer 전달(탐색) | idle에서 보낸 peer 메시지가 `origin.msg_id`가 같은 별도 turn이 되고 답변이 그 항목을 부모로 이어졌다. 초안이 보존됐다. | [claude-live-peer](claude-live-peer-current.json) |
| Claude 제품 경로·재시작 | `!wmux join` → 직접 지시 → peer 전달 → transcript 접수 → "시작됨" → 답변 스냅샷 → `completion_pending`. 이어서 idle 재시작(같은 pane, `claude --resume`) 뒤 새 세대에 보낸 지시가 이전 답을 이어 `WMUXLIVEPEER2`로 답했다. | [claude-product-live](claude-product-live-current.json) |
| Claude `shell` 상태(2026-12-22, 2.1.352) | 백그라운드 셸을 남긴 채 턴이 끝나면 registry status가 `idle` 대신 `shell`이 된다(입력창 열림, 화면 `1 shell still running`). 이 상태에서 보낸 peer 메시지가 바로 별도 turn으로 접수되고 답한 뒤 다시 `shell`로 돌아왔으며 백그라운드 셸은 계속 실행됐다(`idle → busy → shell → busy → shell`). wmux는 `shell`을 idle과 같이 관측·전달한다. | [claude-shell-status](claude-shell-status-current.json) |
| Antigravity 셸 환경 | `!` 명령은 CLI의 자식이고 `TMUX`·`TMUX_PANE`이 자체 서버를 가리켰다. 대화 ID 변수는 없었다. | [antigravity-shell-env](antigravity-shell-env-current.json) |

## 자동 검사

Phase 2에서 새로 넣은 최상위 검사는 33개다(실제 CLI가 필요한 선택 실행 3개 포함).

| 패키지 | 새 검사 | 주요 관측 |
| --- | --- | --- |
| `internal/store` | 1 | v1 DB를 데이터 보존한 채 최신 스키마로 올림 |
| `internal/controller` | 2 | `limited`에서는 직접 지시만 보내고 규칙은 이유와 함께 대기, `unknown`은 아무것도 안 보냄. 짝 맞추기 코드의 한 번 사용·기한·확인 전 미결합·거절 |
| `internal/transport` | 1 | 요청에 연결한 프로세스의 PID가 실림 |
| `internal/daemon` | 1 | 로그아웃 서비스만 초대 거절, `unknown`은 허용 |
| `internal/proc` | 2 | 공백 있는 실행 파일 경로, 자기와 부모 프로세스 |
| `internal/tmux` | 4 | 같은 socket의 새 서버 구별, pane 재사용 감지, CLI 감지, 3.4 이상 판정 |
| `internal/providers` | 2 | 로그인 상태를 CLI 결과로만 판정(계정 필드 무시), 캐시 |
| `internal/providers/codex` | 9 | rollout 판독과 부분 줄, 결정적 client id, 거절은 `not_sent`·다른 시도의 답은 불명, 준비 조건, 접수 조회(queue → rollout), 참여 직후 위치, 짝 맞추기(발급 전·출력 속 코드·다른 폴더 거절) |
| `internal/providers/claude` | 4 | idle 전달과 transcript 접수, busy면 쓰지 않음, 기록 없는 전송은 불명, transcript 판독 |
| `cmd/wmux` | 7(선택 실행 3) | 자손 참여와 대화 ID, Claude registry 초대, pane 재사용, `TMUX_PANE` 없는 참여, 새 세션 실행·표식·거절, 재시작 복구의 중복 실행 0, 재개·재시작의 새 세대와 지시 보류 |

- `go test -race -count=1 ./...`, `make test vet`, `CGO_ENABLED=0 go test ./internal/...` 모두 통과했다.
- 반복 실행: 전체 race 묶음 4회, 재개·재시작 통합 검사 race 20회 통과(수정 전에는 6회 중 3회 실패).

## 도중에 찾아 고친 것

- Codex `!` 명령의 실행 위치. 0.172.0은 `!` 명령을 TUI가 아니라 공유 daemon에서 실행해 `$TMUX`가 사용자 기본 서버이고 `TMUX_PANE`이 없었다. 계보로 pane을 증명하는 설계가 성립하지 않아 짝 맞추기 코드 흐름으로 바꿨다.
- macOS `/tmp` 실경로. 관제탑 socket과 CLI의 `$TMUX`가 `/tmp`와 `/private/tmp`로 달라 같은 서버를 다르게 봤다. 서버 식별은 socket 실경로로 비교한다.
- Codex 사용 한도로 실패한 turn. `task_complete`에 오류가 있으면 답변 없이 오류로 기록하고, 셸 turn처럼 답변이 없으면 스냅샷을 만들지 않는다.
- 재시작이 tmux 서버를 끔. 자체 서버의 하나뿐인 pane이 CLI 자신이라 CLI 종료와 함께 서버가 꺼졌다. pane을 `remain-on-exit`로 남겨 같은 자리에서 다시 띄운다.
- 관측과 세대 교체의 경합. 관측 주기가 막 끝난 가입 세대에 기록하려다 오류가 났고, 그 오류로 데몬이 멈췄으며 socket은 열린 채 "database is closed"를 응답했다. 끝난 세대는 그 주기에서 건너뛰고, 데몬이 어떤 이유로 멈추든 DB보다 socket을 먼저 닫는다.
- 같은 pane의 다른 별칭 초대가 기존 세션을 돌려주던 것을 `pane_taken`으로 고쳤다.

## 범위 밖과 남은 것

- Codex 답변 단계: 같은 날 다시 실행해 통과했다(위 표).
- 승인·입력 대기 중의 Codex queue 동작, Claude의 도구·권한·cron 조합: 자동 전달을 구현하는 Phase 5 시작 때 판정한다.
- Antigravity: 대화 ID와 로컬 전달 경로가 CLI에 생길 때 다시 본다.
- 화면 연결(Phase 3), 메인 에이전트(Phase 4), 사용자 직접 확인(Phase 8).

```sh
go test -race -count=1 ./...
make test vet
CGO_ENABLED=0 go test ./internal/...
# 실제 CLI(선택, 자체 tmux 서버와 테스트 폴더)
WMUX_LIVE_CLAUDE=1 WMUX_LIVE_CLAUDE_RESTART=1 WMUX_LIVE_CLAUDE_PROJECT=<테스트 폴더> go test -run TestLiveClaudeDeliveryThroughTheProduct ./cmd/wmux
WMUX_LIVE_CODEX_RESTART=1 WMUX_LIVE_CODEX_PROJECT=<신뢰한 테스트 폴더> go test -run TestLiveCodexLaunchAndRestartKeepTheThread ./cmd/wmux
WMUX_LIVE_CODEX=1 WMUX_LIVE_CODEX_PROJECT=<신뢰한 테스트 폴더> go test -run TestLiveCodexDeliveryThroughTheProduct ./cmd/wmux
```
