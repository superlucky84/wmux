# Phase 0 실증 기록

- 일자: 2026-11-04~28
- 상태: Phase 0 종료(2026-11-28, 판정은 [설계 5.9절](../../DESIGN.md#59-phase-0-종료-판정)). 자동 전달·기존 네이티브 대화 연결·업무 완료 판정의 제품 합격은 아직 없다.
- 범위: Go 진단 CLI·Bubble Tea TUI, 세 provider의 격리 fixture·상태/전달 관측, 별도 tmux popup·SQLite driver 실증. 제품 자동화 구현은 포함하지 않는다.
- 이전 완료 입력: 격리 Codex 5개 + 공유 daemon 3개 + Claude peer 2개 + Claude 확장 5개 = 15개. 이번 재개 후 hooks 2개 + 권한/Read 실패/질문 각 1개 + Claude/Antigravity 계획 각 1개 + Codex 계획 2개 = 9개 fixture 입력을 추가했다. 총 24개 중 이번 권한 취소·질문 대기는 최종 답변 종료 없이 정리했고, 나머지 22개는 답변 종료를 관측했다. 이는 CLI 입력/turn 기준이며 내부 HTTP 모델 요청 수는 아니다. 초기 다른 PC와 paste 보강 전의 미제출 시도, 모델 0회 검사는 별도다. 사용 중인 대화에는 지시·중단하지 않았고 공유 daemon을 재시작·종료하지 않았다.
- 사용자 설정 변경: 다른 PC에 이어, 집 PC에서도 사용자 확인·승인 아래 `~/.codex/config.toml`에 테스트 폴더 `/Users/superlucky84/project/wmux/.cache/phase0-codex/proj`의 신뢰 항목 1개만 추가했다. 이 PC에 없던 Go 1.27.3을 Homebrew로 설치하고 고정된 TUI 모듈 의존성을 받았다.

## 환경과 실행 경계

Go 1.27.3 darwin/arm64, tmux 3.5a, Codex CLI 0.166.0, Claude Code 2.1.311, Antigravity CLI 1.4.5를 확인했다. 사용자가 일반 터미널에서 Go 설치·Git 초기화·TUI 모듈 다운로드를 수행했다.

이전 에이전트 쉘에서는 외부 Go 모듈 호스트 조회와 Unix 소켓 접근이 제한됐다. 2026-11-04 이어서 작업한 에이전트 쉘에서는 Unix 소켓·격리 tmux 생성이 가능해 `probe tmux`와 Codex 실시간 실증을 직접 실행했다. 이미 사용자가 받은 의존성은 오프라인으로 빌드·검사했다. 실제 소켓 실증은 사용자가 일반 터미널에서 실행하고 반환한 JSON을 별도 출처로 기록한다.

집 PC 이어서 작업: Go 1.27.3 darwin/arm64, tmux 3.5a, Codex 0.166.0, Claude 2.1.311을 확인했다. 이 PC에는 Antigravity(`agy`)가 없다. 네트워크·홈 디렉터리 쓰기가 필요한 의존성 준비와 Codex 실증은 승인된 실행 환경에서 수행했다. 이전 PC의 신뢰 설정·캐시·바이너리를 그대로 사용할 수 있다고 가정하지 않았다.

## 확인한 항목

| 항목 | 근거·결과 | 판정 범위 |
| --- | --- | --- |
| Go 진단 CLI | `cmd/wmux/`, `internal/probe/` 빌드 성공 | 실행 가능한 실증 도구 |
| Bubble Tea 후보 | Bubble Tea v2.1.1, Bubbles v2.2.1, Lip Gloss v2.0.5 빌드 성공 | 스택 후보의 컴파일 확인. 전체 기술 선정 완료 아님 |
| 진단 | 실행 파일의 버전과 도움말 플래그 확인 | `version_help_only`. 세션 제어 지원으로 해석하지 않음 |
| Codex stdio | 사용자가 초기화·모델 목록 조회 성공 결과를 반환 | 메타데이터 프로토콜 확인. 대화 생성·모델 작업 실행 없음 |
| raw tmux 입력 | 사용자 작성 중 문자열에 별도 관제 문자열이 합쳐짐 | 합성 입력의 충돌 재현. 안전한 자동 전달의 합격 아님 |
| TUI 상태 갱신·리사이즈·포커스 | 초안·커서·읽던 기록 위치 보존 테스트 통과 | 자동화된 편집 상태 불변식 확인 |
| 긴 붙여넣기 | 한글·영문 300줄 보존과 추가 줄바꿈 테스트 통과 | 전송 없이 편집을 계속할 수 있음 |
| Unix socket WebSocket 클라이언트 | 표준 라이브러리 기반 RFC 6455 최소 구현. 핸드셰이크 검증·조각난 메시지·ping/pong·마스킹·크기 제한 자동 검사 통과 | 실증 도구의 연결 수단. 공유 daemon 연결의 합격 아님 |
| 실시간 RPC 관측 클라이언트 | 허용 목록 밖 메서드 차단, 승인 등 서버 요청 자동 거절, 순서가 바뀐 응답 연결, 스트림 종료 시 대기 호출 실패 자동 검사 통과 | 관측·대기열 실증용. turn/start·승인 허용은 하지 않으며 대기열 접수·시작 경로만 허용 |
| PTY 실행 | 80×24 PTY에 한글·영문 두 줄을 bracketed paste로 입력, 상태 갱신 #1·#2 후 보존, Ctrl+C 종료 코드 0 | PTY 입력·렌더링 확인. macOS 입력기의 실제 조합 과정·사용자 tmux UI 판정은 미완료 |
| 관제탑별 목록 레이어 | F3/--picker, 관제탑별 소속·검색·접기·선택 미리보기·빈 탑·대상 소실·입력 상태 보존 검사. 36×17 이상 크기 제한, 그 미만에서는 선택 차단. 80×24 PTY에서 세션 선택 미리보기·정상 종료 | 합성 자료 기반 UI 실증. 후속 별도 tmux 서버의 실제 팝업/합성 pane 이동은 아래 기록을 따른다. 제품 탑 조회·전역 키 설치는 미구현. [스냅샷](tower-picker-demo.txt) |

## 자동 검사

다음 검사에서 통과를 확인했다. 검사 명령은 외부 모델을 호출하지 않는다.

```sh
GOCACHE=/tmp/wmux-go-build GOPROXY=off go test -race ./...
GOCACHE=/tmp/wmux-go-build GOPROXY=off go vet ./...
GOCACHE=/tmp/wmux-go-build GOPROXY=off go -C spikes/tui test -race ./...
GOCACHE=/tmp/wmux-go-build GOPROXY=off go -C spikes/tui vet ./...
```

RPC 검사는 알림의 비보존, 불필요한 서버 요청 거절, 작업·인증 쓰기 명령 차단, 잘못된 ID·JSON·결과 없는 응답·RPC 오류·과도한 프레임·EOF·시간 초과를 다룬다. 오류 메시지의 원문·계정 정보는 진단 결과에 출력하지 않는다.

TUI 검사에서 300줄을 붙여넣은 후 추가 줄바꿈이 막히는 기본 textarea 높이 제한을 재현했다. 작은 표시 영역과 편집 가능 줄 수를 분리하도록 실증 화면의 legacy `MaxHeight` 제한을 해제한 뒤 같은 회귀 검사를 통과했다.

집 PC에서 목록 레이어와 Codex 실증 입력 보강 후 `GOCACHE=/tmp/wmux-go-build GOPROXY=off make build test vet`를 실행했다. 두 모듈 빌드·race 테스트·vet 모두 종료 코드 0이다. 목록의 최초 36×17 크기 검사는 테두리와 패딩 때문에 높이 19로 실패했고, 콘텐츠 너비와 프레임 너비를 맞춘 뒤 통과했다. 그보다 작은 창에서는 보이지 않는 행을 Enter로 선택할 수 없도록 막았다. 문서 ID·로컬 링크와 `git diff --check`도 확인했으며 제품 동작 검사와 구분한다.

## Codex 연결 방식 실험

초기 실증은 `app-server proxy`에 JSONL을 보내는 연결을 가정했고, 사용자 터미널에서 초기화 시간 초과가 발생했다. 이 경로를 검증 완료로 기록하지 않았다.

공식 문서는 stdio를 JSONL, Unix socket을 HTTP Upgrade가 필요한 WebSocket으로 구분한다. 현재 실증 도구는 문서화된 `codex app-server --stdio`만 사용하며 미검증 proxy 선택은 호출 전에 거절한다. 기존 공유 daemon에 연결하는 경로는 후속 실증으로 남긴다. [공식 프로토콜 문서](https://learn.chatgpt.com/docs/app-server).

사용자가 수정된 도구를 실행한 결과는 [codex-stdio-user.json](codex-stdio-user.json)에 기록했다. 초기화와 계정에서 보이는 모델 목록의 조회 성공은 실제 생성 접근·기존 thread 연결·자동 전달 성공을 의미하지 않는다.

## tmux 입력 실험

실증 도구는 매 실행마다 임시 소켓·별도 합성 프로세스를 만들고 그 소켓만 정리한다. 기본 tmux 서버나 사용 중인 pane을 조회·변경하지 않는다.

에이전트 환경에서는 소켓 생성이 거부됐고, tmux가 종료 코드 0과 함께 오류를 출력하는 경우를 관측했다. 따라서 실행 코드만으로 서버 생성 성공을 판정하지 않고 알려진 환경 오류와 fixture 준비 상태를 함께 확인한다.

일반 터미널에서 사용자가 실행한 결과는 [tmux-input-user.json](tmux-input-user.json)에 기록했다. `사용자 작성 중` 뒤에 별도 입력이 붙어 `사용자 작성 중 + 관제 지시`로 수신됐다. 이 결과는 기존 TUI의 직접 입력과 관제 지시를 함께 쓰려면 네이티브 대기열·검증된 체크포인트가 필요하다는 근거다.

## Codex 네이티브 대기열 실증

### 설치본에서 확인한 인터페이스

Codex CLI 0.166.0의 `codex app-server generate-json-schema [--experimental]` 출력과 도움말에서 확인했다. 인터페이스가 있다는 사실이며 동작 합격은 아니다.

| 항목 | 확인 내용 |
| --- | --- |
| 공유 daemon | `daemon_auto_start` 기능이 stable·켜짐. `codex app-server daemon version`이 실행 중 daemon과 제어 소켓(`~/.codex/app-server-control/app-server-control.sock`)을 반환. `codex agents`는 이 daemon의 세션을 조회 |
| 다중 클라이언트 | TUI는 `--remote unix://PATH`로 지정한 app-server에 붙는다. `thread/resume`은 실행 중 thread에 다시 참여하는 경로를 문서화 |
| thread 식별 | `thread/loaded/list`, `thread/read`, `thread/turns/list`(itemsView `full`) |
| 네이티브 대기열 | experimental API: `thread/queue/add`(`clientUserMessageId` 필수)·`list`·`update`·`delete`·`reorder`·`start`, `thread/queue/changed` 알림. CLI의 `codex queue --thread --message [--resume]` |
| 상태·완료 | thread `notLoaded`·`idle`·`systemError`·`active`(+`waitingOnApproval`·`waitingOnUserInput`). turn `inProgress`·`completed`·`interrupted`·`failed`, `turn/started`·`turn/completed`·`item/completed` |
| 답변·출처 결합 | turn의 `agentMessage.text`, `userMessage.clientId` 필드 |
| 작업 방향 수정 | `turn/steer`, `turn/interrupt`. 이번 실증 범위 밖 |
| 사용 한도 | `account/rateLimits/read`의 `ordinaryUsageAllowed`, `rateLimitReachedType`. 모델 호출 없이 조회 |

### 실증 방식

`wmux probe codex-live --project DIR --allow-model-calls`는 사용자의 공유 daemon에 연결하지 않는다. 매 실행마다 임시 소켓의 별도 app-server(`model_reasoning_effort="low"` 임시 지정)와 격리 tmux를 만들고 그 안에서 실제 `codex --remote` TUI를 실행한다. wmux 관측 클라이언트는 같은 서버에 WebSocket으로 붙어 다음을 순서대로 확인한다.

1. 모델 호출 없는 사용 한도 사전 확인. 일반 사용이 불가하면 TUI 입력 전에 멈춘다.
2. TUI에 직접 입력한 지시가 만든 thread를 관측 클라이언트가 유일하게 식별·구독하고 그 turn과 답변을 읽는다.
3. TUI 입력창에 한글 초안을 남긴 채 idle thread에 `thread/queue/add`로 지시한다. 자동 시작 여부, 초안 보존, 초안과의 병합 여부, `clientId` 결합, 답변 토큰을 확인한다.
4. 보존된 초안을 제출해 별도 turn으로 원문 그대로 도착하는지 확인한다.
5. TUI 자체 turn이 진행 중일 때 대기열에 추가해 진행 중 turn이 중단되지 않고 다음 turn으로 실행되는지 확인한다.
6. 실증 thread를 보관 처리한다. 승인 등 서버 요청은 모두 거절하며 폴더 신뢰 화면에는 응답하지 않는다.

### 결과

| 실행 | 결과 |
| --- | --- |
| 신뢰되지 않은 폴더 | `folder_trust_required`에서 중단, 모델 호출 0, 설정 변경 없음. TUI의 `-c` 덮어쓰기와 격리 서버의 `-c`로는 신뢰 확인을 생략하지 못했다. 신뢰는 정확한 경로 단위였다 |
| 신뢰 폴더, 1~3회 | 격리 서버·관측 연결·TUI 준비 통과. TUI 입력 후 `thread/loaded/list`에 thread 1개가 나타났으나 `thread/resume`이 `no rollout found`로 30초간 거절됐다. 첫 turn이 기록되지 않았다 |
| 사전 확인 추가 후 | `usage_preflight: blocked`, `usage_limit_reached`, 모델 호출 0. 사용자가 Codex 5시간 사용 한도 소진을 알렸다. [codex-live-agent.json](codex-live-agent.json) |
| 집 PC, 신뢰 전 | 사용 한도 `allowed`, `folder_trust_required`, 모델 호출 0. 사용자에게 테스트 경로 신뢰 추가를 확인받았다. [codex-live-home-trust.json](codex-live-home-trust.json) |
| 집 PC, 신뢰 후·입력 보강 전 | `allowed`이나 첫 turn이 저장되지 않아 `thread_subscribe_failed`. 보고서의 `model_calls=1`은 제출 시도 횟수이며 실제 완료는 0. [codex-live-home-before-paste.json](codex-live-home-before-paste.json) |
| 집 PC, bracketed paste + composer 확인 후 | 모델 호출 5회. thread 결합·초안 보존·원문 제출·clientId/답변 결합·진행 중 turn 이후 대기열 순서 모두 통과. idle 대기열 자동 시작, 실증 thread 보관 완료. `queue_delivery_verified` / `automatic_delivery=candidate`. [codex-live-home.json](codex-live-home.json) |

TUI는 첫 입력 전에도 thread를 메모리에 만들고, 기록 파일은 첫 turn이 저장된 뒤에 생기는 것으로 관측됐다. 정상 한도에서 보강 후 실행했을 때도 최초 `thread/resume`은 한 번 거절됐고 다음 재시도에서 구독·답변 조회에 성공했다.

입력 보강 전에는 literal tmux 키 묶음 직후 Enter를 보냈다. 보강 후에는 명시적인 bracketed paste를 보내고 토큰이 composer에 보이는 것을 확인한 다음 Enter를 보낸다. 이 변경으로 정상 turn과 후속 검증이 통과했으므로 TUI의 paste-burst 입력 처리가 원인 후보이나, 내부 처리 과정을 직접 계측한 결과는 아니다. 원래 raw tmux 입력 충돌 실험은 그대로 유지했다. 이 조작은 테스트 전용 격리 TUI의 입력 방식이며, 실제 사용자 pane으로의 자동 키 입력 전달을 지원한다는 근거가 아니다.

현재 판정: 격리 서버에서 TUI와 같은 thread의 네이티브 대기열 전달·초안 보존·응답 결합·실행 순서를 확인했다. 실제 공유 daemon 세션과 pane의 대응, 임의 업무의 논리적 완료 판정, 질문·권한·실패 조합은 별도로 확인한다. 제품의 자동 전달 전체 합격으로 승격하지 않는다.

## Codex 공유 daemon의 pane 대응 실증

2026-11-04 `./bin/wmux probe codex-shared --project .cache/phase0-codex/proj --allow-model-calls --verbose`를 실행했다. [codex-shared-home.json](codex-shared-home.json)에 결과를 남겼다. 판정은 `shared_binding_verified` / `automatic_delivery=candidate`이다.

- `codex app-server daemon version`이 반환한 기존 실행 중 소켓으로 연결했다. daemon을 시작·재시작·종료하는 명령은 실행하지 않았다.
- 같은 cwd의 새 TUI 두 개를 격리 tmux의 서로 다른 pane에서 시작했다. 각 pane의 /status 단일 Session 필드를 읽어 후보를 얻고, 해당 thread의 직접 입력 challenge·답변·cwd를 대조했다. pane ID·PID·프로세스 시작 시각을 전송 전에 다시 검사했다. 전체 사용자 대화 목록은 조회하지 않았다.
- 각 TUI의 직접 입력 1회씩과 A의 네이티브 대기열 1회로 모델 호출은 3회다. A의 clientId·답변과 한글 초안을 확인했다. B는 미제출 한글 초안과 원래 단일 turn을 유지했고 새 turn 시작도 없었다.
- 테스트 thread 2개만 보관하고 fixture tmux를 종료했다. 기존 공유 daemon의 같은 소켓·버전이 계속 실행 중임을 확인했다.
- `NewScopedLiveRPC`는 확인한 fixture 밖의 thread RPC를 보내지 않고, 다른 thread·식별 불가의 이벤트를 보존하지 않으며 승인 요청에 답하지 않는다. 해당 경계를 가짜 연결의 섞인 요청·이벤트로 자동 검사했다. fixture의 승인 요청만 거절한다.
- 한계: /status를 조작하는 테스트용 참여 절차의 근거다. 사용자가 이미 쓰는 임의 pane에 무인으로 붙거나, 여러 하위 thread가 같은 session tree를 공유하는 경우를 확인한 결과는 아니다. 제품의 일반 자동 결합은 여전히 미구현이다.

## Claude 터미널 초기 확인

CLI 자체의 `claude auth status --json`은 종료 코드 0·`loggedIn=true`였다. 초기 테스트 TUI는 폴더 신뢰에서 멈췄다. 모델 호출 0, registry·peer key 읽기와 전달 0. [신뢰 전 결과](claude-terminal-before-trust.json). 계정 식별자·로그인 인증값은 기록하지 않았다.

2026-11-05 사용자에게 Claude의 별도 신뢰 승인을 받고 해당 테스트 폴더만 TUI에서 승인했다. 기본 선택은 No이므로 Yes가 실제 선택된 것을 확인한 후 Enter를 보냈다. 자체 fixture registry의 sessionId·PID·cwd 일치, peerProtocol 1·메시징 소켓과 idle을 모델 호출 없이 확인했다. [신뢰 후 메타데이터](claude-terminal-metadata.json). 참고 구현은 AgentBridge 커밋 `f766d7489e42862245ed4eee99584e80cb071117`의 sessions.py·bridge.py이며, peerProtocol 1은 공식 계약이 아닌 내부 인터페이스다.

이어 `python3 spikes/claude/probe.py --project .cache/phase0-codex/proj --allow-model-calls`를 실행했다. safe-mode·도구 비활성화·격리 tmux와 새 UUID를 사용했다. 모델 호출 2회로 직접 입력의 답변·native idle → 한글 초안 → peer 소켓 입력의 transcript·답변·native idle → 초안 보존·비병합을 확인했다. 로컬 소켓 인증 key는 자기 fixture의 키 파일만 메모리에서 읽었으며 저장·로그하지 않았다. CLI 로그인 토큰이나 Keychain을 직접 읽지 않았다. [실시간 peer 결과](claude-peer-home.json).

초기 판정은 `peer_delivery_verified` / `automatic_delivery=limited`였다. 당시 검사는 최상위 uuid/msg_id만 확인했으며 이 결과를 msg_id가 아예 저장되지 않는다는 근거로 사용하지 않는다. 후속 조사에서 origin.msg_id·verifiedPeerPid를 확인해 확장 실증으로 대조했다. 소켓 EOF 자체는 접수·실행 확인이 아니며 전송 후 불명은 재전송하지 않는다. fixture는 종료했고 소량의 테스트 대화 기록은 CLI의 자체 기록에 보존했다.

### Claude 확장 실증

2026-11-05 `python3 spikes/claude/probe.py --project .cache/phase0-codex/proj --allow-model-calls --extended`를 모델 호출 5회로 통과했다. [확장 결과](claude-peer-extended-home.json)는 `peer_extended_verified` / `automatic_delivery=candidate`다.

- 전송 msg_id·sessionId·실제 송신 PID를 native origin과 대조하고 단일 user UUID를 접수 근거로 고정했다. 답변은 attachment/system을 포함한 parentUuid 연결과 stop_reason=end_turn, native assistant message ID로 결합했다.
- 한글 초안은 peer 답변 뒤에도 보존됐고, 사용자가 제출했을 때 원문 그대로 별도 입력·답변으로 이어졌다.
- native status=busy에서 peer를 보냈다. 진행 중 turn 4의 응답이 중단 없이 종료되고 서로 다른 assistant message ID의 turn 5 답변이 뒤따랐다.
- 수신 누락·다른 origin/PID/session·중복·잘못된 UUID, 다른 입력의 답변·깨진/순환 parent 연결과 end_turn이 아닌 응답을 통과시키지 않는 자동 검사 4개를 확인했다.
- JSON의 delivery=accepted는 마지막 전송의 native 수신 상태다. 별도의 reply_bound와 peer_while_active_ordered가 답변 연결·순서 확인 결과를 표시한다. logical 업무 성공이나 정확히 한 번 전달·복구·hooks·권한/질문/실패의 제품 합격은 아니다.

### 중단 시점의 Antigravity 준비

이 PC의 PATH·기본 경로에 agy가 없다. [공식 시작 문서](https://antigravity.google/docs/getting-started?tab=cli)와 설치 스크립트를 확인했다. 스크립트는 플랫폼별 release manifest의 URL·SHA512를 사용하며, 마지막에는 shell 환경을 설정하는 install 명령을 호출한다. 다음 실증은 manifest·해시를 검증한 바이너리를 프로젝트 캐시에 준비하는 방식으로 진행할 수 있다. manifest 다운로드 승인 대기 중 사용자가 작업을 중단했으며, manifest 파일과 바이너리는 아직 없다. 모델 호출·로그인·shell 설정 변경은 하지 않았다.

## 2026-11-05 재개 실증

### Claude hooks·대기·도구 실패

`spikes/claude/hooks.py`는 정확한 fixture session ID·cwd만 허용한다. 원문 프롬프트·답변·도구 인자·오류 대신 필요한 ID·해시·종류·백그라운드 개수만 기록한다. 누락된 background_tasks/session_crons는 0이 아닌 unknown이다. [공식 hooks 문서](https://code.claude.com/docs/en/hooks)와 [CLI reference](https://code.claude.com/docs/en/cli-reference)의 설정·restricted·도구 제한을 출발점으로 사용했다.

- [시작·답변 hook](claude-hooks-home.json): `--restricted --setting-sources '' --settings FILE --tools '' --strict-mcp-config`로 입력 2개. SessionStart·UserPromptSubmit·Stop을 실제 입력 UUID·parent 연결·답변 ID와 대조했다. 실행 중 `--settings` 파일 수정은 다음 turn에 반영되지 않았다.
- [프로젝트 watcher](claude-hooks-reload-home.json): 별도의 신뢰된 테스트 하위 폴더와 `--setting-sources project`에서 설정을 바꿨다. ConfigChange 후 updated hook이 적용됐다. UserPromptSubmit을 자체 gate로 차단해 모델 0회·assistant 기록 0으로 확인했다. 명시적 `--settings`와 프로젝트 watcher의 결과를 구분한다.
- [권한 대기](claude-interactions-home.json): 자체 fixture의 `/usr/bin/true` 요청을 hook으로 ask 처리했다. PermissionRequest·native waiting을 확인했다. Esc 후 native 오류 tool_result와 Stop 부재가 남았다. 초기 harness는 종료 답변을 기대해 시간 초과했으며 그 blocked 이력과 기록 재검사를 함께 보존했다. PermissionRequest에는 이 실행에서 tool_use_id가 없었다. 일반적인 동시 요청의 정확한 결합을 확인한 것으로 처리하지 않는다.
- [Read 실패 초기 기록](claude-failure-question-home.json): 존재하지 않는 fixture 파일을 Read로 읽고 PostToolUseFailure·Stop/end_turn을 관측했다. 도구 결과가 user 레코드여서 기존 결합기가 원본 입력까지 올라가지 못했다. 부모의 실제 tool_use_id와 일치하는 순수 tool_result만 통과하도록 수정했고, [기록 재생](claude-failure-replay-home.json)으로 입력 UUID·도구 오류 ID·답변 ID·Stop 해시를 확인했다. 추가 모델 호출은 없다. 잘못된 도구 ID·새 사람 입력·혼합 메시지를 건너뛰지 않는 회귀 검사를 포함해 Claude 자동 검사 7개가 통과했다.
- [질문 대기](claude-question-home.json): AskUserQuestion의 실제 Alpha/Beta 선택지·native waiting·Stop 부재를 확인했다. 이 도구에서도 PermissionRequest가 발생했으므로 waiting/PermissionRequest만으로 권한과 질문을 구별할 수 없다. PreToolUse의 도구 종류와 함께 판정해야 한다.

도구 실패 후 Stop이 발생한 사실은 업무 성공을 뜻하지 않는다. API 오류의 StopFailure, 백그라운드 작업이 남은 Stop, 권한/질문 대기 중 peer 전달은 아직 미실증이다.

### 세 provider의 메인 계획 반환

`spikes/planner/probe.py`는 가상 session-A/session-C/run-A-1만 제공하고 JSON Schema를 사용한다. 대상·원본 실행·업무 완료 조건·추가 필드를 별도 검사하며 실제 등록·전송은 하지 않는다. 스키마가 고정된 작은 fixture이므로 일반 자연어 해석·위임 정책의 합격은 아니다.

| provider | 실행 경계 | 결과 |
| --- | --- | --- |
| Claude | restricted·일반 도구 0·MCP 제외·사용자 설정 제외 | 입력 1개, 실제 모델 ID claude-opus-5-5, 구조화 계획 통과·일반 도구 사용 0. [결과](claude-planner-home.json) |
| Antigravity | 세션별 strict 권한·headless·gemini-3.8-flash-low | 입력 1개, 구조화 계획 통과·도구 step 0. 도구를 강제로 시도시켜 차단한 검증은 별도다. [결과](antigravity-planner-home.json) |
| Codex | ephemeral·read-only·사용자 config/rules 제외·shell/앱/플러그인/브라우저/하위 에이전트/hooks 등 끄기 | 입력 2개 모두 유효한 계획·turn.completed. 두 번째에 native item 종류 agent_message/error를 확인했다. error를 도구로 잘못 집계한 코드를 수정했다. 도구 사용 0·provider 오류 item 1이며 원인 불명이라 전체 경로는 미검증. [초기](codex-planner-home.json), [진단](codex-planner-diagnostic-home.json) |

없는 대상·다른 실행·response_ended 조건·즉시 전송·추가 권한 필드를 거부하고 native error를 도구 호출과 구분하는 자동 검사 2개가 통과했다. 모델의 계획 문장을 실제 작업 등록으로 표시하지 않는다.

### Antigravity 준비와 실제 TUI 경계

[공식 시작 문서](https://antigravity.google/docs/getting-started?tab=cli)의 설치 스크립트에서 사용하는 [릴리스 manifest](https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/darwin_arm64.json)로 1.5.0 macOS ARM64 archive를 받았다. SHA512 `833a0a18a418f70b9fb8b2b1a4c4dc571f1b168b5104aa30379463695946ccc0201cd48f9cfd30231eb668ae6d07efe1b49a619ccaa14f7ee2861f9e049ee2be`와 추출 실행 파일의 일치를 확인했다. 바이너리는 `.cache/antigravity/agy`이며 native install·shell profile 설정은 실행하지 않았다. CLI 자체 초기화로 `.gemini/antigravity-cli`와 native 프로젝트·fixture profile 기록이 생겼다.

- [메타데이터](antigravity-metadata-home.json): 버전·도움말·모델 6개. 도움말이 stderr로 출력되는 것을 반영했다. [headless 문서](https://antigravity.google/docs/cli/headless/)의 빈 stream-json 초기화·`--print=/usage`도 모델 0회로 확인했다. 모델 목록만으로 로그인/사용 한도 준비를 확정하지 않으며, 위 실제 headless 계획 1개가 실행 가능성의 근거다.
- [첫 TUI](antigravity-terminal-home.json): 자체 pane PID·리스너 2개와 신뢰 화면을 모델 0회로 확인했다. 사용자 승인 후 일반 TUI에서 정확히 `/Users/superlucky84/project/wmux/.cache/phase0-codex/proj`만 신뢰했다.
- [별도 서버](antigravity-native-home.json): 자체 CSRF·새 app_data_dir·소유 PID 포트의 빈 registry를 조회했다. [입력 시도](antigravity-peer-home.json)에서는 TUI 입력이 나타나지 않아 제출 전 중단했다. 모델 0회·전달 0회다. 이 내부 entrypoint를 실제 TUI라고 가정하지 않는다.
- [일반 TUI](antigravity-peer-terminal-home.json): 공개 CLI flags만 사용했을 때 신뢰 처리는 완료됐지만 자체 리스너의 인증값 없는 RPC가 401이었다. 모델 입력/peer 전달 전에 멈췄다. 다른 프로세스의 CSRF나 로그인 토큰을 읽지 않았다.
- [CLI profile 실험](antigravity-cli-profile-home.json): 내부 CLI profile flags 조합은 시작 실패였다. [등호 형식](antigravity-cli-profile-equals-home.json)도 같았다. 정확한 fixture PID의 종료를 확인했고 기존 사용자 서버는 종료하지 않았다. [초기 hub 실험](antigravity-rpc-home.json)도 실제 TUI 결합 성공의 근거가 아니다.
- [자체 인증 메타데이터 확인](antigravity-owned-auth-home.json): 다른 프로세스 대신 정확한 fixture PID argv와 자체 `--log-file`의 CSRF 필드만 확인했지만 둘 다 없었고 RPC는 401이었다. 모델 0회·전달 0회다. native RPC 인증을 얻는 동일 TUI 경로는 여전히 미확인이다.

현재 Antigravity의 기존 TUI 전달은 **unverified**다. 검증되지 않은 raw tmux 입력을 대체 전송 경로로 사용하지 않는다. 가능한 대안은 설치본에서 제공하는 인증된 동일 TUI 연결 경로를 확인하거나 공급자의 명시적 API/bridge 지원을 확보하는 것이다. headless만 별도 대화로 시작하는 방식은 RQ-12/RQ-13을 대신 충족하지 못하므로 요구 변경 없이 Phase 1의 전제로 삼지 않는다.

### 사용자 TUI 초기 확인

사용자는 한글 입력·붙여넣기·리사이즈·F3/닫기 확인 요청에 “잘 되는거 같은데”라고 답했다. 구체적 터미널·입력기·모든 항목의 결과는 받지 않았으므로 초기 확인으로 기록하고 전체 M-13/M-34를 체크하지 않는다. Ctrl+S는 작성 내용을 대화 기록에 추가하고 입력창을 비우는 데모이며 실제 전송은 없다고 설명했다.

## 추가 재개 — 계정 인증과 로컬 연결 인증 구분

사용자가 계속 진행하며 인증에 어떤 도움이 필요한지 물었다. 추가 로그인이나 토큰 제공을 요청하지 않고 호스트의 실제 상태·격리 상태·연결 메타데이터를 확인했다. 이 작업의 시작 HEAD는 동일한 5a3de08이며 이전 35개 변경/미추적 파일을 유지했다.

### 로그인 상태와 실행 환경

[통합 로그인 상태 실증](auth-states-home.json)은 `spikes/auth/probe.py`로 모델 0회에 확인했다.

| 서비스 | 현재 호스트 | 격리된 미로그인 | 계정 변경 |
| --- | --- | --- | --- |
| Claude | loggedIn=true, 종료 코드 0 | 새 CLAUDE_CONFIG_DIR·자격 환경변수 제외: loggedIn=false, 종료 코드 1 | 없음 |
| Codex | 로그인 상태, 종료 코드 0 | per-process cli_auth_credentials_store=ephemeral·자격 환경변수 제외: Not logged in, 종료 코드 1 | 없음. CODEX_HOME 유지 |

[Claude 환경 차이](claude-auth-states-home.json)에서 sandbox 내부는 실제 호스트 계정이 로그인돼 있어도 loggedIn=false를 반환했다. 승인된 호스트에서는 현재 로그인·격리 미로그인을 구별했다. 상태는 실행 환경의 관측이며 sandbox의 자격 저장소 접근 실패만으로 사용자에게 재로그인을 요구하지 않는다. 계정 식별자·key preview·인증값은 기록하지 않았다.

### Codex 계획 오류의 원인과 판정 정정

동일 flags의 무입력 `exec`는 프롬프트 없음으로 종료돼 기존 error item을 재현하지 못했다. [추가 입력 1개](codex-planner-error-audit-home.json)에서 원인은 의도적으로 끈 code_mode_host의 고정 제한 알림으로 확인했다. 모델 실패나 계정 인증 실패의 증거가 아니었다. 정확한 문장의 SHA256 `098e801ebc95c9c7312a945849442846324dcf639365a297313248993822711b`와 실제 disabled_features, 도구 사용 0·유효한 계획·종료 상태를 [기록 재생](codex-planner-reconciled-home.json)으로 대조했다. 추가 모델 재호출 없이 현재 계획 반환 구성을 통과로 정정했다. 다른 문장·다른 구성·알 수 없는 오류는 계속 미검증이다. 실행기를 다시 활성화하지 않았다.

### Claude background와 API 실패

- [배경 fixture](claude-background-home.json)는 실제 입력 1개로 자체 대기 child만 실행했다. hook은 정확한 명령·run_in_background=true만 허용하고 다른 명령·foreground 실행은 거절한다. Stop에는 shell task 1개/running·session_crons 0이 있었다. Stop 직후 단일 transcript 조회가 최종 답변을 놓쳐 초기 harness가 unverified로 끝났다.
- [배경 기록 재생](claude-background-replay-home.json)에서 원본 입력 UUID·parent/end_turn 답변·Stop 해시와 native toolUseResult.backgroundTaskId=be23m9erh를 Stop의 running task에 결합했다. 추가 모델 호출은 없다. harness는 제한 시간 동안 최종 transcript를 다시 확인하도록 보강했다. TUI를 먼저 종료하고 명시적으로 소유한 child만 정리했다. 종료 답변이 있어도 배경 작업 중인 상태를 업무 완료로 표시하면 안 된다.
- [로컬 API 실패 최초](claude-api-failure-home.json)·[진단](claude-api-failure-audit-home.json)은 별도 설정·더미 API key·자체 loopback HTTP 400만 사용했다. 실제 계정 인증/모델 추론은 0이다. 진단에서 로컬 요청 3개와 종료 코드 1을 확인했다. native result는 subtype=success/is_error=true였고 SessionStart·UserPromptSubmit·SessionEnd만 관측됐으며 Stop/StopFailure는 없었다.
- [실패 판정 재생](claude-api-failure-reconciled-home.json)은 이 headless 결과를 실패로 판정한다. subtype만 보고 성공으로 처리하지 않으며 is_error=false가 명시돼야 한다. StopFailure 발생을 가정하지 않는다. [공식 hooks](https://code.claude.com/docs/en/hooks)의 API 실패 이벤트를 일반 print 경로에 동일하게 가정하지 않고, 현재 설치본의 실제 관측을 분리한다. TUI의 API 오류 hook과 background 종료 이후 재개·cron은 여전히 별도 검증이다.

### Antigravity의 로컬 연결 경계

[설치본 읽기 전용 조사](antigravity-interface-audit-home.json)에서 discovery 작성은 LanguageServerConfig.PersistentMode 분기 아래이며 daemon/ls_%s.json과 pid/httpPort/httpsPort/lsVersion/csrfToken 형식을 사용하는 것을 확인했다. 일반 TUI 실행 중에는 해당 discovery 파일을 관측하지 못했다. [자체 HTTP 시작 경로](antigravity-bootstrap-home.json)도 HTTP 포트의 /는 404였고 다른 TLS 포트의 HTTP 요청은 400이었다. 토큰을 얻기 위해 인증을 우회하지 않았으며 계정 자격 파일·다른 프로세스·private process memory는 조사하지 않았다.

[정확한 discovery 형식 검사](antigravity-discovery-audit-home.json)는 자체 TUI 실행 중 daemon/ls_*.json의 생성 시각·일반 파일/사용자 소유·PID·실제 리스너 포트를 대조했지만 일치하는 후보가 없었다. [공식 ACP 문서](https://antigravity.google/docs/cli/acp/)는 편집기가 새 stdio subprocess를 실행하는 흐름이므로 기존 TUI의 동시 결합 근거로 사용하지 않는다. [Remote Control 문서](https://antigravity.google/docs/remote-control/)도 검토했으나 로컬 전용 설계와의 적합성·동일 TUI 연결을 확인하기 전에는 활성화하지 않는다.

이는 **일반 TUI의 로컬 연결 계약이 미확인**인 상태다. 앞서 headless 모델 실행이 성공했고 로컬 RPC의 CSRF 문제이므로 사용자 계정 재로그인으로 해결해야 한다고 안내하지 않는다. 지금 사용자가 제공할 로그인 토큰/API key는 필요하지 않다. 공식/버전별 동일 TUI 연결 정보가 확보되기 전까지 Antigravity 기존 세션 자동 전달은 unverified로 유지한다.

이 추가 재개에서 실제 provider fixture 입력은 Codex 1개·Claude background 1개로 2개다. 누적 실제 provider 입력은 26개이며 최종 답변 종료는 24개(이전 권한 취소·질문 대기 2개 제외)다. 로컬 HTTP 실패용 synthetic CLI 입력 2개는 별도이며 실제 모델 추론이 아니다. 실제 HTTP 모델 요청 수는 집계하지 않았다.

## 4f41558 이후 재개 — 오류·배경 완료·질문 대기·로컬 연결

2026-11-05 사용자의 계속 진행 요청으로 `4f415589d386ba8b3d63d3eeacc784dcdcd128d2`의 clean 상태에서 재개했다. Phase 0을 유지하며 임의 사용 세션은 건드리지 않았다.

### Claude TUI API 오류와 배경 완료

[TUI API 실패 최종](claude-tui-api-failure-bound-home.json)은 새 CLAUDE_CONFIG_DIR·더미 API key·자체 HTTP 400·도구 없음·MCP 제한으로 실행했다. 자체 요청 5개 모두 더미 키였고 실제 모델 추론은 0이다. native `isApiErrorMessage=true, apiErrorStatus=400`을 원본 입력에서 첨부 parent들을 거쳐 결합했다. StopFailure의 마지막 답변 해시도 같은 native 오류와 일치했고 Stop은 없었다. registry는 idle이었다. 따라서 idle은 API 성공/업무 완료의 충분 조건이 아니다. 앞선 print 경로에는 StopFailure가 없었던 결과와 구분한다.

이 과정의 [첫 초기화](claude-tui-api-failure-home.json)·[초기 화면 진단](claude-tui-api-failure-diagnostic-home.json)·[선택 재시도](claude-tui-api-failure-retry-home.json)·[선택 반영 확인](claude-tui-api-failure-selection-home.json)은 입력 0개였다. [격리 설정](claude-tui-api-failure-isolated-home.json)에서는 더미 API 키의 TUI 허용 전이라 로컬에서 Not logged in으로 거절됐다. [더미 키 허용 후](claude-tui-api-failure-approved-dummy-home.json)는 HTTP 400을 관측했지만 입력과 오류 사이의 첨부 parent를 무시한 초기 검사 때문에 unverified였다. `bound_api_errors`와 회귀 검사로 다른 입력·세션·순환/중복 UUID를 거절하며 첨부 연결을 확인하도록 보강했다. 실제 계정 설정·로그인은 바꾸지 않았다.

[배경 완료/재개](claude-background-resume-home.json)는 수동 fixture 입력 1개와 자동 알림 turn 1개를 사용했다. 첫 Stop에 running인 task `bft7rz2rg`와 자체 child 생존을 확인한 뒤 파일 신호로 종료했다. 같은 task ID의 completed 알림 UUID → 후속 답변 ID → 두 번째 Stop을 결합했고 배경 목록 0·child 종료를 확인했다. 첫 응답 종료와 배경 업무 완료 시점이 다르다는 실제 근거다. cron·일반 업무 완료 전체의 통과는 아니다.

### Claude 질문 대기 중 next 메시지의 흡수

[최초 질문 fixture](claude-question-peer-home.json)는 restricted 구성의 peer 인터페이스가 없어 질문 입력 1개 뒤 전송 0회로 끝났다. [일반 native 사전 검사](claude-hook-peer-metadata-home.json)는 도구/설정 소스/MCP 제한을 유지하면서 hooks·peerProtocol 1·자체 소켓을 모델 0회로 확인했다. 이후 질문 입력 전에도 이 사전 검사를 실행한다.

[native 대기 중 전달](claude-question-peer-native-home.json)은 질문과 next 전달의 입력 2개를 사용했다. 전송 뒤 질문/waiting은 유지됐다. Alpha를 선택한 뒤 메시지는 별도 peer user/turn이 아니라 `attachment.type=queued_command`로 들어갔고 queue 제거 이유는 `absorbed_mid_turn`이었다. 원래 질문 답변은 종료됐으나 별도 peer 답변은 없었다.

[기록 재생](claude-question-peer-replay-home.json)은 추가 모델 0회로 인증된 origin.msg_id·sender PID·source_uuid·delivery_id와 enqueue/remove·첨부 parent·원래 답변/Stop 해시를 대조했다. 최초 harness는 송신 PID를 보고서에 남기지 않아 재생의 PID는 native 인증된 origin 관측이며, 별도로 기록한 기대 PID와의 비교로 표현하지 않는다. 이후 harness는 송신 PID를 기록한다. `peer_queued_attachment`는 이 상태를 인식하지만 `peer_receipt`의 독립된 접수로 승격하지 않는다. 질문/권한 대기 상태의 자동 전달은 로컬 보류 대상으로 두고, 전송 후 불명은 자동 재전송하지 않는다. 기존 idle/working 실증의 통과를 이 조합에 확대하지 않는다.

### Antigravity 동일 TUI의 로컬 연결 발견

[hook 첫 조회](antigravity-hook-interface-home.json)·[상세 화면](antigravity-hook-interface-detail-home.json)은 입력 0개로 hook UI 탐색을 확인했다. [호출 전 차단](antigravity-hook-interface-gate-home.json)은 자체 TUI의 부모 PID·workspace·대화 ID와 SessionStart/PreInvocation/Stop을 결합했다. invocation 0을 terminate로 차단했고 PostInvocation은 없었다. Stop은 fullyIdle=true, terminationReason=TERMINAL_CUSTOM_HOOK였다. fullyIdle만 보고 작업 성공으로 처리할 수 없다. hook에는 로컬 주소/CSRF/agentapi가 없었다.

캐시 archive/CLI 메타데이터는 1.5.0이고 이번 TUI 표시 버전은 1.5.1이었다. 캐시 실행 파일 SHA256 `5ce7fbe126eb9abdc78634332a0a1bdd428327fba37ef7d1aeba7553eec55f3f`는 이전 정적 조사 때와 같다. 표시 차이의 원인을 확인하지 않았으므로 자동 업데이트나 임의의 다른 버전에서도 같은 계약이 된다고 단정하지 않는다.

[명령 최초](antigravity-command-child-home.json)는 PreToolUse의 잘못된 직접 handler 구조 때문에 gate가 실행되지 않고 strict 권한 화면에서 중단됐다. [matcher 보강](antigravity-command-child-gated-home.json)은 실제 run_command가 Cwd를 생략해 정확한 gate가 거절했다. [Cwd 기본값 확인](antigravity-command-child-scoped-home.json)은 workspace/명령 토큰 검사를 통과했으나 strict 권한 화면에서 멈췄다. 이 세 결과를 명령 실행이나 필드 부재의 근거로 쓰지 않는다.

[단일 명령 허용 실증](antigravity-command-child-permission-home.json)은 정확한 gate·전체 명령·TUI PID/시작 시각·Yes 선택을 대조해 자체 진단 명령 1개만 허용했다. 명령 자식에는 ANTIGRAVITY_LS_ADDRESS·ANTIGRAVITY_CSRF_TOKEN·ANTIGRAVITY_AGENTAPI_EXE가 있었고, 실제 cwd/대화 ID·자체 TUI 포트 소유권을 대조한 GetCascadeTrajectory가 HTTP 200이었다. 계정 키나 다른 프로세스의 값을 가져오지 않았고 로컬 CSRF는 메모리에서만 사용했다. 프로젝트 hooks는 원복했다.

공식 [hooks](https://antigravity.google/docs/hooks/)의 matcher/handlers 구조와 [sidecars의 agentapi](https://antigravity.google/docs/sidecars/) 명령 형식을 참고했다. sidecars 문서는 App 범위이며 CLI 런타임의 제공 여부는 위 실증 근거로만 판정한다. [ACP](https://antigravity.google/docs/cli/acp/)는 새 subprocess 흐름이고, [Remote Control](https://antigravity.google/docs/remote-control/)은 같은 TUI와 동기화하지만 역방향 터널/웹 대시보드를 사용한다. 이번 실증은 두 방식을 활성화하거나 기존 CLI 요구를 바꾸지 않았다.

### Antigravity 같은 대화의 native 전달과 초안

[bridge 최초](antigravity-native-bridge-home.json)는 0600 Unix socket·자체 대화 조회·bootstrap 입력 step 0/답변 step 3을 확인했으나 인라인 입력창이 마지막 20줄 밖에 있어 초안 검사에서 멈췄다. [입력창 보강](antigravity-native-bridge-draft-home.json)에서는 초안을 확인했지만 helper 실행 파일에 agentapi subcommand를 붙이지 않아 종료 코드 2였다. native peer 접수는 확인되지 않았고 재시도하지 않았다. 이 보고서의 model_submissions=2는 bootstrap과 전송 시도이며 두 모델 입력이 확인됐다는 뜻이 아니다.

[최종 native 전달](antigravity-native-agentapi-home.json)은 제공된 helper의 send-message 도움말을 먼저 대조해 main 실행 파일의 `agentapi` prefix를 확인했다. 같은 TUI의 메모리 전용 bridge에서 메시지 1회를 전달하고 아래 native trajectory/idle을 결합했다.

| 입력 | 입력 step | 종료 답변 step | 입력 형태 |
| --- | --- | --- | --- |
| 자체 bridge bootstrap | 0 | 3 | USER_INPUT |
| agentapi 고정 메시지 | 4 | 5 | SYSTEM_MESSAGE |
| 한글 초안의 Enter 제출 | 6 | 7 | USER_INPUT |

한글 초안은 전달 전후 입력창에 그대로 있었고 대화에 병합되지 않았으며, Enter 제출 뒤 원문/답변도 결합됐다. Unix socket 0600·고정 대화/메시지·전송 1회 제한·TUI PID/시작 시각·리스너 소유권을 검사했다. worker/TUI 종료와 hooks 원복도 확인했다. 로컬 CSRF는 메모리에서만 사용했다.

이는 idle의 기존 TUI 전달·초안 보존 fixture 후보 경로다. 후속 작업 중 전달은 아래 실증을 따른다. 임의 pane 참여·bootstrap UX·질문/권한/실패 조합·재시작 복구는 별도다. dispatch UUID는 fixture 텍스트 표식이며 native 구조화 client ID/idempotency 보장은 확인하지 않았다. 제품 전체 자동 전달의 합격으로 승격하지 않는다.

### Antigravity 작업 중 전달 — 2026-11-06

[첫 실행](antigravity-working-home.json)은 bootstrap 입력/답변 1개 뒤 응답 필드 중복 때문에 멈췄다. 작업 입력·peer 전달은 없었다. 종료된 자체 CID의 DB를 읽기 전용 immutable 모드로 열고 설치본 protobuf descriptor를 대조한 [재생](antigravity-response-field-replay-home.json)에서 plannerResponse.response(필드 1)와 modifiedResponse(필드 8)가 같은 고정 답변을 담고 있음을 확인했다. 원문 payload를 보존하거나 모델을 추가 호출하지 않았다. primary response로 결합하고 bootstrap의 수정본이 다르면 거절하도록 보강했다.

[최종 실행](antigravity-working-bound-home.json)은 bridge가 peer 전송 직전에 같은 대화의 CASCADE_RUN_STATUS_RUNNING을 읽었다. native helper는 종료 코드 0이었고 원래 응답·후속 답변·한글 초안 제출을 같은 trajectory ID로 결합했다.

| 입력 | 입력 step | 종료 답변 step | 검증 |
| --- | --- | --- | --- |
| 자체 bridge bootstrap | 0 | 3 | 정확한 응답 필드 식별 |
| 응답 생성 작업 | 4 | 5 | 숫자 1~400 전체와 종료 표식 보존 |
| 작업 중 agentapi 메시지 | 6 | 7 | SYSTEM_MESSAGE·별도 답변, 원래 답변 이후 |
| 보존한 한글 초안 Enter 제출 | 8 | 9 | peer 전달 전후 미제출/비병합·원문 제출 |

최종 입력은 4개이고 첫 중단의 bootstrap 1개를 별도 집계한다. 두 실행 모두 worker/TUI 종료·hooks 원복을 확인했다. RUNNING은 전송 직전 관측이며 외부 helper의 실제 접수와 원자적 상태 잠금을 보장하지 않는다. 도구 없는 응답 생성 중 전달의 fixture 후보이며 권한/질문/배경/실패·native 구조화 dispatch ID/idempotency·임의 pane 참여 UX는 미실증이다.

### tmux 팝업과 호출 client 한정 이동 — 2026-11-06

spikes/tmux/popup_probe.py는 별도 tmux 3.5a 서버·같은 window의 합성 pane 다섯 개·실제 PTY client 두 개를 만든다. 사용자 서버/설정은 변경하지 않고 모델 입력은 0개다. --picker-result는 선택/취소 의도만 새 0600 파일에 쓴다.

[초기 실행](tmux-popup-diagnostic-home.json)은 취소의 초안/커서 보존을 통과했지만 switch-client -c가 다른 기본 client까지 움직여 실패했다. 원래 키 바인딩의 명령 대기열을 유지하고 source-file/select-pane을 같은 client 문맥에서 실행하는 [callback 실증](tmux-popup-callback-home.json)으로 보강했다. [최종 결과](tmux-popup-scoped-home.json)는 다음을 통과했다.

- 호출 client만 세션으로 이동하고 합성 물리 입력도 그 pane에만 도착했다. 다른 client는 원래 pane을 유지했다.
- 취소·탑으로 왕복·팝업 리사이즈 후 한글 초안과 논리적 편집 위치를 유지했다.
- pane ID가 같아도 새 PID로 respawn된 대상은 거절했다.
- active-pane flag가 없으면 이동 전에 막았고 caller가 연결을 끊어도 다른 client로 전환하지 않았다.

list-clients의 pane_id는 공통 window의 선택을 표시해 independent client 판정에 충분하지 않았다. 새 물리 키 문맥에서 pane_id를 읽고 합성 입력의 실제 수신 pane을 대조했다. caller PID/TTY/생성 시각과 대상 pane ID/PID/시작 시각을 검사하고, native callback에서도 PID/생성 시각/flag/pane PID/dead를 다시 확인한다. 모든 최종 fixture server/client 종료를 확인했다.

tmux 3.5a의 [active-pane 설명](https://raw.githubusercontent.com/tmux/tmux/3.5a/tmux.1), [select-pane](https://raw.githubusercontent.com/tmux/tmux/3.5a/cmd-select-pane.c), [switch-client](https://raw.githubusercontent.com/tmux/tmux/3.5a/cmd-switch-client.c) 구현과 일치했다. 다른 버전·window/session 간 이동·실제 소속/가입 세대·탑별 편집 상태 수명·제품 전역 키 설치는 미실증이다. 일반 F3/--picker는 계속 미리보기 데모다.

### SQLite 저장 드라이버 후보

[저장 실증](sqlite-driver-home.json)은 별도 spikes/store 모듈의 modernc.org/sqlite v1.61.1/libc v1.79.0/SQLite 3.54.1을 사용했다. CGo 비활성 상태에서 트랜잭션 rollback/재열기·한글/여러 줄 원문·foreign key/중복 ID·WAL reader snapshot과 동시 writer·두 연결의 단일 claim·Close 없이 exit 17한 자식의 복구를 5개 검사로 확인했다. commit된 dispatching은 남았고 uncommitted accepted는 반영되지 않았다. integrity_check=ok와 checkpoint busy=0이었다.

Go 1.27.3 macOS arm64에서 실행했고, CGo 없이 darwin/amd64·linux/amd64 테스트 바이너리의 cross compile도 통과했다. 다른 플랫폼의 런타임 합격은 아니다. 실행 파일/저장 driver 기본 후보로 채택하되 실제 TUI UX와 전체 지원 환경은 IC-03에 남긴다. [driver 문서](https://pkg.go.dev/modernc.org/sqlite)의 CGo 없는 구현과 의존 버전 주의를 반영했다. 합성 테이블만 사용하며 제품 스키마/migration·외부 전송과 DB 원자성·자동 재전송 구현은 Phase 1이다.

### 입력 집계

[재개 집계](resume-input-ledger-home.json)는 새로 확인한 provider fixture 입력 18개·종료 답변 15개를 기록한다. 누적 입력 44개·종료 답변 39개이며 답변 수에는 이번 자동 배경 알림 후속 turn 1개가 포함된다. helper의 종료 코드 2 전송 시도 1개는 접수를 확인하지 못해 확인 입력 수에서 제외했다. 합성 TUI 오류용 CLI 입력 3개와 이전 headless 합성 입력 2개, Antigravity 호출 전 차단 입력 1개는 실제 모델 추론과 분리한다. HTTP 모델 요청 수를 측정한 집계가 아니다.

## 741a28f 이후 현재 PC 재개 — 한글 제출·window 경계·권한 peer

경로는 `/Users/n250109005/project/t-multi-agent`, 시작 HEAD는 `741a28ff677dd73e5507cca1c7a8d7410905200c`이며 변경 파일 없이 시작했다. Go 1.27.3 darwin/arm64·tmux 3.5a·Python 3.13.1·Claude 2.1.311을 확인했다. 설치 Antigravity는 1.4.5이고 다른 PC의 1.5.x 캐시 바이너리는 이 PC에 없다. 기존 1.5.x 결과를 현재 1.4.5 설치본의 합격으로 옮기지 않았다.

### 한글 상태의 제출 키

사용자가 한글 상태에서 Ctrl+S가 동작하지 않는다고 보고했다. `spikes/tui/`에 F5 제출 키·한글 두벌식 Ctrl+ㄴ/Ctrl+ᄂ와 확장 키 프로토콜의 물리 S 키 처리를 추가하고 기본 안내를 F5로 바꿨다. 기존 Ctrl+S·Ctrl+Enter와 Enter 줄바꿈을 유지한다. Ctrl 없는 한글·붙여넣기·목록 레이어는 원래 초안을 제출하지 않는다.

race 검사·vet·재빌드 뒤 사용자가 **“F5와 Ctrl+S 모두 정상”**이라고 확인했다. [결과](tui-submit-korean-current.json)는 실제 키 이벤트를 수집한 진단이 아니며 최초 실패의 터미널/IME 원인은 확정하지 않는다. M-13의 다른 조합·스크롤·복사·포커스 항목 전체 합격도 아니다.

2026-11-06 후속 질문에서 사용자는 한글 조합 중 F3 열기/닫기·여러 줄 붙여넣기·창 크기 변경 뒤 초안/커서/포커스에 문제 없어 보인다고 답했고, 터미널은 **Ghostty**라고 확인했다. 이를 같은 데모의 사용자 관측으로 추가했다. 자동 IME 이벤트 계측·복사/스크롤 세부·제품 탑/전송 통합·다른 환경 전체와 구분하며 M-13 전체는 미완료로 유지한다.

### tmux 다른 session 이동과 공유 window의 제한

[같은 window](tmux-popup-window-current.json)는 두 PTY client, [다른 session](tmux-popup-cross-session-current.json)은 출발지 두 client와 목적지 한 client로 실행했다. 둘 다 취소·이동/복귀·한글 초안/편집 위치·리사이즈·대상 PID 교체·flag 부재·caller 연결 종료를 통과했다. 실제 합성 입력은 선택한 pane에만 도착했고 다른 client의 입력 대상은 유지됐다. 최종 server/client 정리도 true다.

다른 session으로 이동할 때 pane ID를 `switch-client`에 직접 전달하지 않는다. 대상 session의 선택 window가 이미 대상일 때 session ID로 전환하고 원래 callback의 `select-pane`으로 독립 pane을 선택한다. 반면 같은 session의 `select-window`는 두 client를 함께 이동시켰다. 이 현상을 별도 서버에서 재현했으며 window 선택 변경이 필요한 대상은 `target_window_requires_shared_selection`로 거절한다. 임의 window 이동은 RQ-26 전체 합격이 아니고 client 전용 session 같은 대안은 아직 제품 설계/실증되지 않았다.

callback을 준비한 뒤 대상 window 변경·window link·pane PID 교체를 주입해 native 조건이 이동을 막고 명령 대기열도 계속 실행함을 확인했다. linked window는 현재 실증 경로에서 차단한다. 기존 명령 대기열의 `pane_id`는 session 전환 뒤에도 이전 값을 보일 수 있어 [초기 문맥 진단](tmux-popup-context-diagnostic-current.json)의 미확정 판정을 보존했다. callback 반환만으로 `moved`라고 쓰지 않고 새 물리 키 문맥과 실제 입력으로 판정한다. `list-clients.pane_id`도 기본 pane이라 독립 pane 판정에 충분하지 않다.

최초 harness의 새 window 대상 표기 오류와 빠른 연속 키 처리 경합은 fixture 안에서 수정했다. 전체 첫 프레임을 기다리고, 직접 callback 검사는 완료 신호를 기다린 다음 새 물리 키 문맥을 읽는다. native 조건 불일치에는 빈 else 명령 대신 false 분기를 생략해 조용히 계속한다. 최종 두 layout은 통과했으며 사용자 서버/전역 설정과 모델 입력은 모두 0이다. 다른 tmux 버전·제품 탑/가입 세대·편집 상태 수명·전역 키는 별도다.

### Claude 권한 waiting 중 peer와 Stop의 범위

[현재 PC 메타데이터](claude-hook-peer-metadata-current.json)는 명시적 hooks·peerProtocol 1을 모델 0회로 확인했다. `--interactions --permission-only --peer-during-permission`은 Bash만 허용한 자체 TUI에서 `/usr/bin/true` 요청 1개와 next peer 메시지 1개를 사용했다. [실제 관측](claude-permission-peer-current.json)은 전송 뒤 권한 화면/waiting 유지·Esc 취소·native 오류 tool_result·명령 무실행을 확인했다. 그 뒤 peer origin/msg_id/검증된 PID와 native user UUID/turn 2·답변·Stop을 결합했다. 원래 입력은 turn 1이며 취소됐고 종료 답변은 없다.

최초 보고서의 `permission_cancel.stop_event_observed=true`는 session 전체에 peer의 Stop이 있다는 뜻이었다. 원래 작업의 완료가 아니다. `bound_terminal_stop`과 [자체 transcript 재생](claude-permission-peer-bound-current.json)으로 **원본 답변/Stop 결합 false·peer 답변/Stop 결합 true**를 구분했다. 원본 입력 → Bash 호출 → 같은 tool ID의 취소 결과 → peer 입력 → peer 답변의 실제 순서를 모델 0회로 대조했다. peer의 Stop을 취소된 입력에 붙이거나 다른 session/StopFailure/중복 Stop을 허용하지 않는 회귀도 추가했다. 원래 작업을 취소한 실증이므로 waiting 자동 전달은 계속 로컬 보류 대상이다. 질문 waiting의 현재 turn 흡수와 다른 결과이며 권한 대기를 자동으로 해소하는 제품 동작은 없다.

당시 추가 확인 입력은 2개·종료 답변은 peer의 1개이며 누적 확인 입력 46개·종료 답변 40개였다. [현재 집계](resume-input-ledger-current.json)는 아래 후속 실증을 포함한다. 내부 HTTP 모델 요청 수는 측정하지 않았다. 자동 재전송은 없고 자체 TUI도 종료했다. 이미 통과한 idle/working 모델 실증은 반복하지 않았다.

### 43070ce 이후 — 권한 일회 승인 후 peer의 현재 turn 흡수

사용자 요청으로 조건부 tmux 정책 9개 파일을 `43070ce8965bd887aacb7ab955da65419819a47d`에 커밋하고 clean 상태에서 다음 Phase 0 항목을 진행했다. 원격 push는 하지 않았다. 기존 신뢰 프로젝트 `.cache/phase0-codex/proj`의 별도 tmux/새 Claude 2.1.311 TUI에서 `--interactions --permission-only --peer-during-permission --approve-permission-once`를 실행했다. 원본 입력 1개와 next peer 1개만 사용했다.

새 hook gate는 정확한 foreground `/usr/bin/true` 첫 요청에만 ask하고 다른 도구·명령·반복 요청을 deny한다. 자체 session/cwd·TUI PID/시작 시각·원본 입력과 도구 부모 관계·tool ID·native waiting·선택된 `1. Yes`를 확인한 뒤 Enter 한 번으로 일회 승인했다. 영구 권한을 고르지 않았고 사용자 tmux/전역 설정을 변경하지 않았다.

[실제 관측](claude-permission-approval-current.json)은 다음을 확인했다.

- 전송 뒤 권한 화면과 waiting이 유지됐다. 소켓 EOF를 접수 성공으로 쓰지 않았다.
- 일회 승인 뒤 동일 tool ID의 `is_error=false` tool_result와 PostToolUse가 생겼다. 해당 `/usr/bin/true`의 실행 성공을 확인했다.
- peer는 독립 native user/turn 대신 인증된 origin/msg_id/송신 PID를 가진 queued_command 첨부로 현재 turn에 흡수됐다. 원래 예상 토큰의 답변은 없었다.
- 원본 입력 → 도구 호출 → 성공 결과 → peer 첨부 → peer 토큰의 답변/Stop이 같은 부모 관계에 있었다. 원본 업무와 독립 peer 업무 각각의 완료로 표시할 수 없었다.
- 실증은 `blocked / permission_peer_absorbed_into_current_turn`으로 끝났고 자동 재전송은 없었다. 자체 서버/TUI 종료 true이며 별도 `ps -p`로 정확한 fixture PID 소멸도 확인했다.

`permission_approval.py`와 승인/취소 분기의 `permission_replay.py`로 명시한 자체 transcript만 모델 0회로 [재생](claude-permission-approval-bound-current.json)했다. `original_reply_and_stop_bound=false`, `peer_reply_and_stop_bound=false`, `absorbed_reply_bound_to_original_turn=true`, `independent_peer_turn=false`를 구분한다. 재생의 verified는 관측 연결의 검증이며 전달 경로의 합격이 아니다. 종료 답변은 원본 turn에 흡수된 peer 토큰의 **1개**이며 독립 작업 두 개의 완료가 아니다.

원본 답변/Stop 부재·흡수된 peer 응답·잘못된 명령/배경 실행/결과 부모/오류 결과/송신 PID/turn 순서/중복 Stop을 구별하는 회귀를 추가했다. 실제 보고서의 최상위 automatic_delivery=unverified는 최초 실행 당시 표기이고 하위 waiting_state_automatic_delivery는 ineligible이었다. 후속 코드는 실패 경로에서도 최상위 보류 판정을 유지하며 추가 흡수 결합 필드도 기록한다. 이 표기 보강은 자동 검사/기록 재생으로 검증했고 모델을 다시 호출하지 않았다.

당시 새 입력 2개/종료 답변 1개를 포함한 누적 확인 provider 입력은 **48개**, 종료 답변은 **41개**였다. 현재 집계는 아래 cron 실증을 포함한다. 이는 실제 HTTP 추론 요청 수가 아니며 내부 요청 횟수는 측정하지 않았다. 도구 자체 성공을 제외한 일반 원래 업무 유지나 권한 waiting의 자동 전달은 합격하지 않았다. waiting 기본 로컬 보류·전송 후 결과 불명 보존·자동 재전송 금지를 유지한다. 일반 도구/cron/상태 경합 복구는 별도다.

### dea3db9 이후 — 상태 재검사와 peer 쓰기 사이 경합

사용자 요청으로 앞선 Claude 승인/흡수 제한 15개 파일을 `dea3db97a1498af9204cb3140be35dab0a2ca4f2`에 커밋하고 clean 상태에서 계속했다. origin/main보다 4개 앞서며 push하지 않았다. 이번 작업은 실제 Claude·계정·모델을 실행하지 않고 자체 Unix socket과 합성 상태만 사용했다.

`peer_transport.py`가 기존 idle/working `probe.py`의 auth/user NDJSON 쓰기를 담당한다. 원본 probe의 callback은 처음/연결 뒤 registry의 고정 PID/session/cwd·endpoint/protocol·실제 pane PID/시작 시각과 해당 fixture에 요구한 idle/working 상태를 검사한다. 쓰기 호출 전에 write_started를 표시해 sendall의 일부 진행 후 오류도 결과 불명으로 남긴다. EOF 뒤 native transcript의 origin/msg_id/송신 PID 접수·답변을 확인하는 기존 단계는 유지했다. 새 helper의 EOF 자체는 접수가 아니다.

`peer_race_probe.py`는 이 helper를 실제 자체 Unix socket listener와 함께 사용한다. 연결·마지막 상태 읽기·수신 시점을 장벽으로 제어하며 frame 내용은 합성 auth/user 두 줄로 고정한다. 실제 자격 파일을 읽거나 native peer endpoint에 연결하지 않는다. [7개 관측](claude-peer-write-races-current.json)은 다음과 같다.

| 합성 경계 | 수신 user frame | 쓰기 시작 | 판정 |
| --- | --- | --- | --- |
| 첫 확인부터 waiting | 0 | false | 이번 새 시도 not_sent |
| 연결 뒤 waiting 전환 | 0 | false | 이번 새 시도 not_sent |
| 연결 뒤 대상 세대 변경 | 0 | false | 이번 새 시도 not_sent |
| 최종 idle 읽기 뒤 waiting 전환 | 1, 수신 상태 waiting | true | delivery_unknown |
| native 접수 근거 없는 EOF | 1 | true | delivery_unknown |
| 쓰기 뒤 응답 시간 초과 | 1 | true | delivery_unknown |
| 쓰기 뒤 예상 밖 응답 | 1 | true | delivery_unknown |

처음/연결 뒤 확인이 모두 idle이어도 마지막 읽기 뒤 대상이 바뀌면 frame이 waiting 수신측에 도착했다. 따라서 관측값 재검사만으로 상태 확인과 전송을 원자적으로 묶었다고 보장하지 않는다. 이 결과는 현재 공통 쓰기 경로의 한계이며 native 조건부 접수 기능이 존재하지 않는다는 증거는 아니다. 실제 waiting 흡수 제한과 함께 IC-15/M-04 전체를 미완료로 유지한다.

단위 검사에는 처음 보류 시 socket 미생성·연결 실패 시 새 시도의 쓰기 없음·모의 부분 쓰기 뒤 오류의 unknown/자동 재시도 없음도 추가했다. 기존 실제 provider 모델 실증은 반복하지 않았고 변경된 probe 전체를 native 통과로 갱신하지 않는다. 관측 전 상태 변경을 확인한 not_sent는 **이번 새 시도**에 한정하며 이전 dispatch의 전달 이력을 지우거나 자동 재전송 근거로 쓰지 않는다. 제품의 영속 dispatch/재시작 일시정지 구현은 Phase 1에 남긴다.

추가 provider/model 제출은 0회이고 누적 확인 입력 48개/종료 답변 41개를 유지한다. 자체 thread/socket/directory 정리 true를 확인했다.

### 0bac739 이후 — 예약이 남은 Stop과 Ghostty 사용자 확인

사용자 요청으로 전송 경합 변경 12개 파일을 `0bac739c9515358c6bca0d4270c0e8a9ab4bab76`에 커밋하고 clean 상태에서 계속했다. origin/main보다 5개 앞서며 push하지 않았다. 사용자는 위의 Ghostty 입력기 검증 결과도 추가했다.

[공식 세션 예약 문서](https://code.claude.com/docs/en/scheduled-tasks)의 도구 계약을 출발점으로 자체 Claude 2.1.311 TUI에서 `cron_probe.py`를 실행했다. 기존 신뢰 테스트 프로젝트·별도 tmux·명시 settings·CronCreate/CronDelete 제한을 사용했다. gate는 정확한 이틀 뒤 cron/prompt·recurring=false·durable=false/default의 첫 생성과 그 native ID의 첫 삭제만 허용한다. 다른 도구/명령·다른 예약·반복 요청은 거절한다.

[초기 실제 보고서](claude-cron-stop-initial-current.json)와 [모델 0회 재생/정리 확인](claude-cron-stop-bound-current.json)에서 다음을 대조했다.

| 단계 | 결합한 native 근거 | Stop의 예약 개수 |
| --- | --- | --- |
| 고정된 이틀 뒤 예약 생성 | 첫 입력 → CronCreate 호출 → 성공 결과/native ID → 첫 답변/Stop | 1 |
| 동일 native ID 즉시 삭제 | 둘째 입력 → CronDelete 호출 → 성공 결과 → 둘째 답변/Stop | 0 |

native job ID는 구조화된 자체 tool result에서 하나만 식별했다. 첫 응답은 종료됐지만 예약이 남아 있었으므로 전체 업무 완료로 처리하지 않는다. 둘째 Stop의 개수 0도 일반 업무 성공의 충분조건이 아니다. 실제 예약 발화는 0회이며 생성한 예약은 삭제됐다. 예약 재시작/복구·제품 예약 엔진은 검증하지 않았다.

초기 프로그램은 기능 관측 후 서버를 종료했지만 PID를 즉시 검사해 `fixture_process_stopped=false`, 종료 코드 1이었다. 이 진단을 보존하고 정확한 PID가 이후 사라졌음을 따로 확인했다. `cron_replay.py --verify-process-exit`도 소멸 true를 확인했다. 후속 코드는 종료 후 3초 한도 내에서 확인을 반복한다. 이 정리 보강을 이유로 실제 모델 fixture를 재호출하지 않았다.

재생은 원본 입력 UUID·tool ID/성공 결과·native job ID·원문에 고정한 cron/prompt·각 답변/Stop·순서를 대조한다. native ID 변경·Stop의 예약 목록 누락·Stop 중복·삭제 결과의 부모 변경을 실제 기록에서 변조한 4개도 거절했다. 사용자 작업/다른 예약을 조회·삭제하지 않았다.

새 provider 입력/종료 답변은 **2개씩**이며 누적 확인 입력은 **50개**, 종료 답변은 **43개**다. HTTP 추론 요청 수는 측정하지 않았다. 기록 재생과 Ghostty 사용자 확인은 provider 입력을 추가하지 않는다. Phase 0 진행 중·Phase 1 미착수를 유지한다.

### 53adbef 이후 — Antigravity 인증 도움말과 메타데이터 고정

사용자 요청으로 cron/Ghostty 15개 파일을 `53adbef8edf887d78dc66d158d08cf04efc91a49`에 커밋하고 clean 상태에서 계속했다. origin/main보다 6개 앞서며 push하지 않았다. 이번 실증은 모델/provider 입력 0회다.

[공식 CLI 명령](https://antigravity.google/docs/cli/reference)과 [인증 안내](https://antigravity.google/docs/install/)를 확인했으며, 현재 로그인 상태 판정용 명령을 추측해 실행하지 않는다. CLI의 일반 인자가 프롬프트로 처리될 수 있으므로 `auth status`를 무작정 실행하는 방식은 쓰지 않는다. `auth_interface_probe.py`는 archive SHA512/실행 파일 SHA256을 대조하고 version/help 및 실제 광고된 인증 관련 root의 help만 허용한다. 실제 상태 조회·로그인/로그아웃·키 파일 읽기는 없다.

[1.5.1 실제 감사](antigravity-auth-interface-current.json)는 공개 하위 명령 **13개**를 확인했다. auth/login/account/whoami/status root는 없었고 인증 상태 조회는 **0회**다. 명령 설명이나 예시에 등장한 단어와 실제 명령 행을 구별한다. 향후 root가 광고돼도 help 정보까지만 읽으며 별도 상태/출력 계약 확인 없이 로그인 성공으로 올리지 않는다. 숨은/비공개 인터페이스의 존재/부재를 판정한 결과는 아니다. authentication=unknown·자동 전달 미확정을 유지한다.

[공식 troubleshooting](https://antigravity.google/docs/cli/troubleshooting)의 update opt-out을 메타데이터 자식 환경의 `AGY_CLI_DISABLE_AUTO_UPDATE=true`로 적용했다. shell 프로필/PATH 설정은 바꾸지 않는다. `metadata.py`와 감사 코드의 공통 runner는 version/help/models/help-topic만 허용하고, 모든 명령 전후 실행 파일 해시도 유지한다. 이전 1.5.0→1.5.1 교체의 정확한 시점/주체를 이번 근거만으로 self-updater로 확정하지 않는다. opt-out이 전후 해시 검사를 대체하는 것도 아니다.

[sandbox 재검증](antigravity-metadata-optout-sandbox-current.json)은 버전/도움말과 해시 유지는 확인했으나 models가 종료 코드 1이었다. 같은 코드를 호스트 접근 권한으로 다시 실행한 [최종 메타데이터](antigravity-metadata-optout-current.json)는 models 종료 코드 0·모델 **6개**·archive/전후 해시 일치를 확인했다. 이 환경 차이를 실제 계정 로그아웃으로 해석하지 않는다. 원시 계정 정보/오류 출력은 저장하지 않았고 모델 목록 성공도 인증 준비를 의미하지 않는다.

실행 파일 SHA256은 세 보고서 모두 `5ce7fbe126eb9abdc78634332a0a1bdd428327fba37ef7d1aeba7553eec55f3f`로 유지됐다. 현재 설치 CLI나 shell에 install/update를 요청하지 않았으며 추가 로그인·브라우저 실행·추론도 요청하지 않았다. 누적 확인 입력/답변 **50개/43개**를 유지한다. 인증 전용 인터페이스와 일반 참여 UX·제품 지원 전체는 아직 미검증이다.

## 5016fc8 이후 — bridge 실패 경계와 바이너리 근거

사용자 요청으로 이전 변경 23개 파일을 `5016fc85e151babdf3b2a8f969f232b8ca214fb0`에 커밋하고 작업 트리 clean에서 계속했다. 원격 푸시는 하지 않았다. 이번 추가 작업은 모델/provider 제출 0회이며 누적 확인 입력/종료 답변은 46개/40개를 유지한다.

### 실제 IPC를 사용하는 합성 bridge 장애

`python3 -B spikes/antigravity/bridge_fault_probe.py --output FILE`은 실제 provider 대신 자체 HTTP trajectory 서버·합성 agentapi helper·실제 Unix socket/fork worker를 사용한다. CID·dispatch·메시지를 고정하고 socket 0600·소유 PID/시작 시각/포트를 검사한다. [최종 결과](antigravity-bridge-faults-current.json)의 8개 사례는 다음을 확인했다.

| 사례 | 전달 결과 | helper 실행/보호 |
| --- | --- | --- |
| helper 종료 코드 0, 접수 ID 없음 | unknown | 1회, 같은 worker 재요청 차단 |
| helper 시작 뒤 종료 코드 2 | unknown | 1회, 같은 worker 재요청 차단 |
| 시작 뒤 20초 시간 초과 | unknown | 1회, 자체 helper 종료/회수·재요청 차단 |
| 시작 전 native 상태 변경 | not_sent | 0회, 같은 worker 재요청 차단 |
| 도움말 확인 뒤 helper 파일 소실 | not_sent | 0회, 같은 worker 재요청 차단 |
| 요청 뒤 socket 응답 유실 | unknown | 1회, 재요청이 새 helper를 시작하지 않음 |
| worker 재시작 | unknown | 같은 합성 dispatch가 총 2회 실행돼 메모리 장벽의 한계 확인 |
| 시작 전 소유 PID 종료 | not_sent | 0회, 소유권 검사로 재요청도 차단 |

전송 결과와 attempted를 `BridgeCallError`로 보존하고, client가 응답을 얻지 못하면 unknown/attempted=null로 남긴다. helper 코드 0을 native 접수로 승격하지 않으며 snapshot만으로 해당 dispatch의 미접수를 확정하지 않는다. native 소유 프로세스 종료 뒤에도 고정 CID/전용 socket의 quit은 자체 worker 정리에 허용한다. 최종 worker 9개 모두 quit 응답·종료를 확인했고 강제 종료 0회, 자체 서버도 종료했다.

[초기 진단](antigravity-bridge-faults-diagnostic-current.json)은 7개를 통과한 뒤 owner 종료 사례의 반복 차단 이유를 메모리 장벽으로 잘못 기대해 unverified였다. 실제 차단은 소유권 검사였고 helper 실행은 0회였다. 이 기대값과 owner가 사라진 뒤의 로컬 quit 정리를 보강한 최종 결과를 따른다. 재시작의 합성 중복 실행은 의도한 한계 재현이며 실제 provider에는 전송하지 않았다. 제품의 영속 dispatching 기록·재시작 일시정지·결과 불명 복구는 Phase 1에 남긴다.

### 캐시 실행 파일의 변경과 현재 1.5.1 검증

이전 공식 1.5.0 URL/SHA512로 프로젝트 캐시에 archive를 받았고 추출 실행 파일 SHA256은 `e61679b8ba54abae9a56534208e21f65e1dede6e4eb0144dbd64535f42d07724`였다. --version의 1.5.0 반환 뒤에도 이 hash를 확인했다. [초기 메타데이터](antigravity-metadata-initial-current.json)는 버전·도움말·모델 6개를 확인했지만 이후 캐시 hash가 `5ce7fbe126eb9abdc78634332a0a1bdd428327fba37ef7d1aeba7553eec55f3f`로 바뀌었다. 이 초기 보고서를 고정된 1.5.0 실행 파일의 전체 합격으로 사용하지 않는다.

[공식 manifest](https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/darwin_arm64.json)의 1.5.1 [archive](https://storage.googleapis.com/antigravity-public/antigravity-cli/1.5.1-4523430503120896/darwin-arm/cli_mac_arm64.tar.gz)를 SHA512 `078399b392c3bfce70bc5d9fb1a447a4b0a2a26bd40c36148f4944028b8f21e358890d5b9bedcde69296677b1da2c026b4e283ae918823429c13b91ddcb913ce`로 검증했으며 추출 실행 파일 hash가 바뀐 캐시와 일치했다. 교체 주체와 정확한 명령 시점은 원자적으로 관측하지 않아 확정하지 않는다. 다른 PC의 기존 5ce7f.../TUI 1.5.1 이력과도 일치하지만 그 PC의 교체 경위를 새로 검증한 것은 아니다. [바이너리 이력](antigravity-binary-provenance-current.json)에 전후와 native helper 도움말의 hash를 기록했다.

metadata.py는 이제 검증한 archive의 digest를 기준으로 각 명령 전후 hash를 검사하고, 변경/소실이면 metadata_artifact_changed/인증 unknown으로 반환한다. [최종 1.5.1](antigravity-metadata-stable-current.json)은 archive·추출 바이너리·명령 전후 동일 hash를 모두 통과했고 모델 6개를 조회했다. 이 조회는 모델 추론이 아니며 로그인 준비를 확정하지 않는다. 현재 native helper 도움말에는 recipient/content와 title이 있고 구조화 dispatch/idempotency 옵션은 확인하지 못했다. backend 전체의 미지원 판정으로 확대하지 않는다. PATH의 설치 agy는 1.4.5이며 명시적 install/update·shell 설정 변경은 하지 않았다.

중간 에이전트 서버 재시작으로 작업이 끊겼으나 Git·기존 결과 파일·자체 프로세스 상태를 확인한 뒤 이어갔다. 완료된 커밋·다운로드·모델 목록 조회를 중복 실행으로 대체하지 않았다. sandbox의 loopback/프로세스 조회 제한은 호스트 실행과 구분했다.

## grouped session의 다른 window 이동 후보 — 2026-11-06

현재 HEAD `5016fc8`와 기존 미커밋 Antigravity 변경 16개를 보존한 채 계속했다. `spikes/tmux/grouped_window_probe.py`는 사용자 tmux와 다른 임시 서버·합성 Python 입력 pane A/B/C·실제 PTY client를 사용한다. 실제 provider/model 제출은 0회다. 기존 popup_probe의 기본 linked-window 차단이나 제품 전역 키는 바꾸지 않았다.

`new-session -d -t <원본> -s <전용 view>`로 기존 window/pane을 공유하는 session을 첫 유효 선택에만 만들었다. callback은 view의 session ID로 switch-client한 뒤 그 view의 window/pane을 선택한다. 처음부터 그룹이 없는 원본·정확한 두 session에 한정한다. 전용 session 이름/수명이 생기며 window 집합은 공유한다. [tmux 3.5a 매뉴얼](https://raw.githubusercontent.com/tmux/tmux/3.5a/tmux.1)의 session별 선택 window 독립과 일치하지만 window 생성/삭제까지 client마다 독립인 구조가 아니다.

[최종 결과](tmux-grouped-window-current.json)는 다음을 통과했다.

- 팝업 취소는 view를 만들지 않고 원래 한글 초안/커서 위치를 유지했다.
- 다른 window의 C pane 선택에서 caller는 view $1/window @1/pane %2, 다른 client는 원본 $0/@0/%0을 유지했다. C에 실제 합성 입력이 도착했고 원본 초안은 제출되지 않았다. 목적 window의 공통 활성 pane B도 유지했다.
- 탑 헤더로 돌아와 원래 초안 맨 앞에 접두사를 입력한 뒤 전체 원문을 제출했다. 별도 빈 입력 상태에서는 다른 client의 입력이 A에만 도착해 두 물리 입력 대상을 확인했다.
- 같은 pane ID의 새 PID·소유 표식 변경·active-pane 부재·view의 다른 client를 이동 전에 거절했다. callback 준비 뒤 다른 client를 붙인 경우에도 native 조건이 이동을 막았다.
- caller가 연결을 끊은 뒤 빈 view만 제거했다. 원본 window 집합과 A/B PID·시작 시각은 유지됐다. C의 PID 교체는 명시한 부정 실증이며 원래 C가 유지됐다고 표시하지 않는다.
- 별도 원본 session을 없애도 마지막 view/pane을 남겼고 native PID·시작 시각이 유지됐다. 테스트 마지막에는 별도 서버/전체 자체 client를 종료했다.

[초기 정리 진단](tmux-grouped-window-diagnostic-current.json)은 이동/복귀·입력·주요 거절을 통과한 뒤 제거된 session을 display-message 출력만으로 판정해 session_identity_changed였다. session 존재는 이제 list-sessions의 정확한 ID 목록으로 먼저 확인하고 표시 ID도 대조한다. 부재 확인과 표시 불일치를 구별하는 회귀를 추가했다. 다른 표시 결과로 대체해 계속하지 않는다.

harness의 팝업 준비 판정은 잘릴 수 있는 footer 전체 대신 상단 실증 표식을 확인한다. 새 view에는 원본 default-size를 적용하며 source가 해당 옵션을 상속하면 global 값을 읽는다. 정상 빈 view 제거와 원본 소실 보존까지 최종 통과했다. 이 결과를 실제 관제탑 소속/가입 세대·사용자 설정/hook·이미 그룹인 원본·다른 버전·제품의 자동 view 생성/편집 상태 수명 합격으로 확대하지 않는다. 이 관측 당시 제품 채택은 미정이었으며 아래 후속 사용자 결정으로 기본안/기본 수명을 확정했다. 기존 일반 popup 경로의 다른 window 차단은 유지한다.

## 조건부 grouped view 기본안 확정 — 2026-11-06

사용자가 추천안을 채택하고 계속 진행하도록 요청했다. 시작 HEAD는 `be5de7255959fb4328c5ca6f1c46a05cc7b25659`이며 origin/main보다 2개 앞선 clean 상태였다. 같은 window의 pane 이동과 원본에 caller만 있는 window 이동은 보조 session 없이 처리한다. 다른 client의 선택에 영향을 주는 window 이동에만 caller 전용 grouped view를 만들고 사용 중에는 재사용한다. caller가 떠난 뒤 원본 존재·빈 view·소유 확인을 조건으로 제거하고, 원본 소실/다른 client 잔류/소유 불명은 보존한다. 이 결정을 DC-46에 반영했으며 나머지 키·탑별 편집 상태 항목은 미완료로 유지했다.

`spikes/tmux/grouped_window_probe.py`를 이 분기에 맞춰 변경했다. 제품 daemon/사용자 설정은 바꾸지 않고 별도 tmux 3.5a 서버와 합성 A/B/C/D pane의 실제 PTY client에서 [조건부 결과](tmux-conditional-navigation-current.json)를 확인했다. 이전 후보 JSON은 당시 관측 기록으로 보존한다.

- 같은 window에서 A→D→A 이동은 다른 client가 있어도 view를 만들지 않았다. 실제 입력은 D에만 도착했고 원래 A의 한글 초안/커서는 복귀 후 원문 제출로 확인했다.
- 원본에 caller만 있을 때 A→다른 window C→A는 원본 session에서 처리했다. view 무생성·C의 실제 입력·A의 초안/커서를 확인했다.
- 단독 client용 callback을 준비한 뒤 두 번째 client를 붙였다. native `session_attached=1` 조건이 window 이동을 막았고 두 client 모두 A를 유지했다. 이동 성공으로 승격하지 않았다.
- 원본에 다른 client가 있을 때 처음으로 view를 만들었다. caller는 view의 C, 다른 client는 원본 A를 유지했고 물리 입력도 분리됐다. 원래 window의 공통 활성 pane과 native PID/시작 시각을 대조했다.
- 다른 원본 client가 떠나도 caller는 같은 view를 재사용했다. caller가 원본으로 수동 복귀한 뒤에는 다음 관제 동작에서 빈 view를 제거했다. 같은 window 이동에 새 view를 만들지 않았고 후속 공유 window 이동 때만 다시 생성했다. 다른 구성원이 없는 singleton group은 재생성을 허용하며 기존 다중 session group은 계속 거절한다.
- 기존 취소·대상 PID 교체·소유 표식 변경·필수 flag 부재·예상 밖 view client·callback 직전 부착 보호와 빈 view 정리·원본 소실 시 마지막 pane 참조 보존을 유지했다. 마지막에는 자체 서버/전체 client를 종료했다.

관측 16개를 통과했고 provider/model 제출은 0회다. 이 결과는 조건부 정책의 Phase 0 실증이며 실제 제품의 daemon·전역 키 설치·사용자 hooks/설정·기존 다중 session group·다른 버전·실제 탑별 편집 상태의 완료를 의미하지 않는다. Phase 1은 미착수다.

## 서비스 지원 판정

| 기능 | Codex | Claude Code | Antigravity |
| --- | --- | --- | --- |
| 설치 버전·CLI 플래그 | 확인 | 확인 | 확인 |
| 설치본의 프로토콜 스키마 출력 | 확인 | 대상 아님 | 대상 아님 |
| 메타데이터 초기화·모델 목록 | stdio·호스트 로그인/격리 미로그인 확인 | 호스트 로그인/격리 미로그인 확인 | 1.5.0 캐시 바이너리·모델 6개·빈 스트림·usage 조회 확인 |
| 네이티브 대기열·상태 인터페이스 | 격리 서버에서 대기열 접수·자동 시작·순서 확인 | peerProtocol 1·origin.msg_id/수신 UUID·busy/idle·응답 순서 확인 | 같은 대화의 인증된 trajectory/idle/RUNNING 조회·응답 생성 중 전달/후속 답변 확인 |
| 기존 대화·pane과의 결합 | 격리 서버와 기존 공유 daemon의 테스트 pane 두 개에서 확인. 임의 사용 pane의 자동 결합은 미구현 | 자체 fixture의 명시적 sessionId·pane PID·cwd·원본 입력 대조 확인 | 자체 TUI의 부모 PID/workspace/대화 ID·자체 포트 인증 조회·메모리 bridge 확인. 임의 pane 참여는 미구현 |
| 직접 입력과 충돌 없는 자동 전달 | 격리 서버의 한글 초안·작업 중 대기열, 공유 daemon의 A/B 대상 구분·초안 유지 확인 | 초안 보존·비병합·원문 제출·busy 전달 순서 확인. 질문 waiting은 현재 turn으로 흡수돼 보류 대상 | 같은 TUI에 native system message 전달·한글 초안 보존/비병합·원문 Enter 제출·step/답변 결합 확인. idle 및 도구 없는 RUNNING fixture 후보 |
| 업무 완료·마지막 답변 결합 | 격리 turn·답변 결합 확인. 논리적 업무 완료와 대기·실패 조합은 미실증 | 입력/답변·tool_result·Stop, 권한/질문 waiting, 배경 완료 알림/후속 답변, headless/TUI API 오류 확인. 일회 승인 후 peer 흡수와 예약 생성/삭제 시 Stop의 개수 1→0 확인. cron 발화/복구·일반 업무 완료는 미실증 | 입력 step/종료 답변/idle·hook Stop 이유 확인. 일반 업무 완료·배경/오류/권한 조합은 미실증 |
| 메인 에이전트의 구조화 명령 | 고정 계획 반환·도구 0 확인. 비활성 Code Mode 고정 알림만 정확히 분류. 실제 등록/위임은 미실증 | 고정 계획·일반 도구 0 확인. 실제 등록/위임은 미실증 | headless 고정 계획·도구 step 0 확인. 실제 등록/위임·강제 도구 차단은 미실증 |

자동 전송 후보는 확인한 fixture/버전/상태에 한정한다. 실제 제품의 초대·복구·상태 경합 검증을 대신하지 않는다.

| 경로 | 확인한 상태/전달 | 보류·미검증 |
| --- | --- | --- |
| Codex native queue | idle·working 대기열/순서 | 승인/질문·실패·재연결 경합 조합 |
| Claude peerProtocol 1 | idle·도구 없는 응답 생성 중 전달. 권한 Esc 취소 뒤 별도 peer turn 확인 | 질문 waiting은 현재 turn 흡수. 권한을 일회 승인한 fixture도 peer가 현재 turn에 흡수돼 원본 예상 답변/독립 peer turn 부재. waiting 자동 전달은 보류. 일반 도구/상태 경합은 미검증 |
| Antigravity 명령 자식 bridge | idle·도구 없는 RUNNING·원래 전체 응답 뒤 후속 답변·초안 보존 | bootstrap 참여 UX·질문/권한/배경/실패·구조화 dispatch ID/복구 |

2026-11-18 hook runtime 추가 근거: 캐시 1.5.1의 자체 TUI에서 시작 전 활성/비활성/제거/재적용과 고정 진단 입력의 PreInvocation 차단·Stop을 확인했다. 이 cold runtime 결과는 [최종 실행](antigravity-hook-runtime-current.json)을 따르며 아래 native 전달 후보의 자동 전송 자격·인증된 RPC 참여·live reload를 추가 승인하지 않는다.

## 남은 통과 조건

- 실제 사용 터미널·tmux의 남은 복사/스크롤·제품 UX·다른 환경 판정: M-13. 한글 F5·Ctrl+S는 수정 뒤 정상으로 확인했고, 후속 Ghostty의 한글 조합/F3 왕복·붙여넣기·크기 변경과 초안/커서/포커스도 사용자 확인을 받았다. 자동 IME 계측과 전체 환경 합격은 별도다.
- 세 서비스의 테스트용 기존 세션 결합·안전한 전달·직접 입력 병행: M-02, M-04. Codex 격리/공유, Claude 확장, Antigravity 동일 TUI bridge를 확인했다. 일반 pane 참여 UX·일반 업무 완료·미실증 배경/API/권한 조합과 상태 경합은 남았다. Claude 질문 waiting의 흡수는 보류 정책을 적용할 제한이다.
- 업무 완료·질문·권한 대기·실패와 고정한 마지막 답변의 결합: M-07.
- 메인 provider·모델 선택과 구조화 명령 반환: M-01, M-30.
- 관제탑별 목록의 실제 조회·탑별 편집 상태 복원·제품 tmux 전역 호출: M-34. 별도 3.5a 서버의 기존 이동과 조건부 grouped view 정책은 통과했다. 기본안/기본 수명은 사용자 확정이다. 실제 제품 관측/정리 daemon·기존 다중 session group·사용자 설정·다른 버전·실제 소속 데이터와 편집 상태는 남았다.

Phase 0은 완료하지 않았고 Phase 1에 진입하지 않았다. 실증 코드의 통과 결과를 제품 자동화 기능의 완료로 승격하지 않는다.

## 첫 재개 변경 검증

- `GOCACHE=/tmp/wmux-go-build GOPROXY=off make build test vet`: 루트·TUI 모듈 빌드/race test/vet 통과. Go가 홈 module stat cache 쓰기 권한 경고를 냈지만 명령 종료 코드는 0이고 각 검사는 통과했다.
- `python3 -B -m unittest discover -s spikes/claude -p 'test_*.py'`: 7개 통과.
- 같은 명령의 `-s spikes/planner`: 2개 통과.
- 실증 Python 전체 구문, 증거 JSON, Markdown 로컬 링크·문서 ID, 모델 입력 승인 flag 누락 시 실행 전 차단, whitespace 검사 통과. 모델을 부르는 검사는 위 실행 근거와 구분하며 이미 통과한 실증을 이유 없이 반복하지 않았다.

## 4f41558 저장 전 추가 재개 변경 검증

- Python 자동 검사: Claude 9개, planner 5개, auth 2개(총 16개) 통과. 실제 관측에서 드러난 제한 알림/오류 구분, is_error 우선, 배경 명령 범위와 메타데이터 원문 배제를 검사한다.
- Python 구문 13개·증거 JSON 31개·로컬 Markdown 링크 99개·문서 ID·모델 승인 flag 차단 2개·whitespace 검사 통과.
- Go 소스/모듈과 TUI 코드는 이번에 바꾸지 않았다. 기존 두 모듈 build/race/vet 통과 근거를 유지하고 반복 실행하지 않았다.

## 4f41558 이후 변경 검증

- Python 자동 검사: Claude 14개·Antigravity 4개·planner 5개·auth 2개, 총 25개 통과.
- CGo 비활성 SQLite 5개 검사·macOS amd64/Linux amd64 cross compile 통과. 다른 OS/CPU의 런타임 검증은 아니다.
- `GOCACHE=/tmp/wmux-go-build GOPROXY=off make build test vet`: 루트/TUI 빌드와 루트/TUI/store race test/vet 통과(exit 0). 모듈 stat cache의 sandbox 쓰기 경고는 있었지만 빌드/검사 실패는 없었다.
- 변경 Python 구문 11개·증거 JSON 24개·로컬 Markdown 링크 132개·문서 ID 170개·모델 호출 허용 flag 누락 차단 4개·Go format/whitespace·fixture 정리 표시 검사 통과. 실제 모델 fixture 입력과 위 자동 검사는 구분한다.

### 2026-11-06 팝업·작업 중 전달 추가 검증

- Python 자동 검사: Claude 14개·Antigravity 6개·planner 5개·auth 2개·tmux 2개, 총 29개 통과. 응답 원본/수정본 충돌·다른 CID·고정 native callback ID/입력 의도 범위도 검사한다.
- `GOCACHE=/tmp/wmux-go-build GOPROXY=off make build test vet`: 루트/TUI 빌드와 루트/TUI/store race test/vet 통과(exit 0). 홈 module stat cache 쓰기 경고가 있었지만 최종 빌드/검사는 통과했다. 기존 CGo 비활성/cross compile 근거는 유지하고 변경 없는 해당 검사를 반복하지 않았다.
- 변경 Python 구문 13개·증거 JSON 30개·로컬 Markdown 링크 143개·문서 ID 170개·모델 호출 opt-in 차단 4개·Go format·whitespace 검사 통과. 새 tmux/Antigravity fixture의 정리 표시와 민감 필드 부재도 확인했다.

## 741a28f 이후 변경 검증

- TUI `GOCACHE=/tmp/wmux-go-build GOPROXY=off go -C spikes/tui test -race ./...`, `vet ./...`, `build -o ../../bin/wmux-tui .` 통과. 한글/물리 제출 키·일반 Enter/입력/paste 비제출·목록 초안 보존 회귀와 사용자 재확인을 포함한다. 홈 module stat cache 쓰기 경고는 빌드를 실패시키지 않았다.
- Python Claude 자동 검사 15개와 tmux 자동 검사 3개 통과. 실제 새 provider fixture는 입력 2개이며 위 자동 검사/재생은 모델을 호출하지 않는다.
- 별도 tmux 서버의 같은 window·다른 session 최종 fixture 모두 `tmux_popup_navigation_verified`, server/clients 정리 true다. 최종 변경 Python 6개 구문·증거 JSON 8개·로컬 Markdown 링크 160개·모델 호출 허용 flag 누락/충돌 4개 차단·whitespace 검사 통과. 권한 재생에서 다른 입력의 도구 부모·실행된 명령·다른 송신 PID·중복 Stop의 변조 4개도 거절했다. 제출 키의 기존 영문 논리 S도 물리 키와 별도로 유지하는 회귀를 추가했고 TUI race/vet/빌드를 다시 통과했다.

## 5016fc8 이후 변경 검증

- Python Antigravity 자동 검사 9개 통과. 기존 native 응답/명령 gate 검사와 전송 응답 불명·명령 중 실행 파일 교체 회귀를 포함한다.
- 실제 자체 IPC의 합성 장애 8개 통과·worker 9개/서버 종료·강제 종료 0. 외부 provider/model 제출 0이다.
- 공식 1.5.1 cache의 archive SHA512/실행 파일 일치·버전/도움말/모델 목록 전후 hash 통과. 인증은 unknown이다.
- 이번 Go 소스/모듈은 변경하지 않았다. 기존 TUI/루트/store 통과 근거를 유지한다. 최종 변경 Python 5개 AST·증거 JSON 5개 파싱·로컬 링크 171개·문서 ID 170개·whitespace 검사를 통과했다. 새 JSON의 credential-value 필드 부재와 model/provider 제출 0·최종 worker 종료 조건도 확인했다.

## grouped window 변경 검증

- `python3 -B -m unittest discover -s spikes/tmux -p 'test_*.py'`: 7개 통과. 정리된 session의 존재 판정·표시 불일치·고정 그룹/호출 client/대상 범위를 포함한다.
- `python3 -B spikes/tmux/grouped_window_probe.py --binary bin/wmux-tui --output FILE`: grouped_window_candidate_verified, fixture server/clients 정리 true·모델/provider 제출 0.
- Go/TUI·provider 코드는 이번에 바꾸지 않아 기존 검증을 유지한다. 최종 미커밋 Python 7개 AST·JSON 7개 파싱·로컬 링크 177개·문서 ID 170개·whitespace 검사 통과. 새 JSON의 credential-value 필드 부재와 grouped 관측 11개·서버/client 정리도 확인했다.

## be5de72 이후 조건부 정책 변경 검증

- `python3 -B -m unittest discover -s spikes/tmux -p 'test_*.py'`: 9개 통과. 원본의 다른 client 유무·무관한 session의 client·사용 중 view 재사용·직접 window 이동의 native 독점 조건을 포함한다.
- 별도 서버의 `grouped_window_probe.py`: `grouped_window_candidate_verified`, 조건부 관측 16개, fixture server/clients 정리 true, 모델/provider 제출 0. 새 `tmux-conditional-navigation-current.json`에 기록했다.
- 변경 Python 2개 AST·JSON 1개 파싱, 로컬 Markdown 링크 181개·정의된 문서 ID 170개·whitespace 검사 통과. 새 JSON의 credential-value 필드는 없다. Go/TUI·provider 소스를 바꾸지 않아 기존 통과 근거를 유지했다.

## 43070ce 이후 승인 fixture 변경 검증

- `python3 -B -m unittest discover -s spikes/claude -p 'test_*.py'`: 20개 통과. 일회 true gate·원본/peer의 분리된 성공·흡수·오류 결과·다른 명령/도구 실행·부모/송신 PID/turn/Stop 순서·중복 Stop 거절을 포함한다. 독립된 승인 후 성공 분기는 합성 회귀이며 실제 승인 실증은 흡수 제한이다.
- 잘못된 실행 flag 조합 4개가 CLI 시작 전에 종료 코드 2로 차단됐다. 명시적 모델 허용/권한 fixture/peer 전송 조건을 생략해 실제 입력을 보낼 수 없었다.
- 실제 자체 승인 fixture는 입력 2개·종료 답변 1개·peer 현재 turn 흡수·독립 peer turn 없음·재전송 0이다. 종료 true와 정확한 PID 소멸을 확인했다. 추가 모델 재호출은 하지 않았다.
- 실제 기록의 모델 0회 재생이 저장한 근거와 일치했다. 명령 변경·성공 결과 부모 변경·송신 PID 변경·Stop 중복의 실제 기록 변조 4개를 거절했고, 기존 Esc 취소 기록의 원본 결합 false/peer 결합 true도 유지했다.
- 변경 Python 6개 AST·JSON 3개 파싱, 로컬 Markdown 링크 189개·문서 ID 170개·whitespace 검사 통과. 새 JSON의 credential-value 필드는 없다. 집계의 새 입력/답변 2개/1개와 누적 48개/41개를 대조했다. Go/TUI·tmux·Antigravity 소스를 바꾸지 않아 기존 통과 근거를 유지한다.

## dea3db9 이후 전송 경합 변경 검증

- `python3 -B -m unittest discover -s spikes/claude -p 'test_*.py'`: 23개 통과. 새 helper의 처음 보류·연결 실패·모의 부분 쓰기 실패를 포함한다.
- `python3 -B spikes/claude/peer_race_probe.py --output FILE`: `peer_write_race_boundary_verified`, 실제 자체 socket 7개 관측·모델/provider 제출 0·thread/socket/directory 정리 true. 최종 재실행도 저장한 JSON과 일치했다.
- 변경된 native idle/working probe는 모델 호출 없이 시작하는 경로가 없어 전체 provider 실증을 반복하지 않았다. 모델 허용 flag 부재와 timeout 0/181의 잘못된 호출 3개는 CLI 시작 전에 종료 코드 2로 차단했다. 전송 wire의 auth/user 두 줄·재검사/쓰기 경계는 공통 helper와 합성 수신측에서 검증했다. 이를 변경된 probe 전체의 native 통과로 표시하지 않는다.
- 변경 Python 4개 AST·JSON 2개 파싱, 로컬 Markdown 링크 194개·문서 ID 170개·whitespace 검사 통과. 새 JSON의 credential-value 필드가 없고 누적 입력/답변 48개/41개도 유지했다. Go/TUI·tmux·Antigravity는 바꾸지 않아 기존 통과 근거를 유지한다. 제품 대기열/전송 이력/복구와 native 원자적 조건부 접수는 미구현·미검증이다.

## 0bac739 이후 cron·Ghostty 변경 검증

- `python3 -B -m unittest discover -s spikes/claude -p 'test_*.py'`: 29개 통과. 정확한 첫 예약 생성/삭제 gate·재요청/다른 ID/지속 예약 차단·tool 결과/부모/실패 이벤트·누락된 cron 목록·원본/답변/Stop 결합 회귀를 포함한다.
- 모델 허용 flag가 없는 cron 호출은 실제 CLI 시작 전에 종료 코드 2로 차단했다. 실제 cron fixture의 입력/답변은 2개씩이며 첫 Stop 예약 1개/삭제 뒤 0개를 확인했다. 초기 종료 직후 PID 진단 false는 원문 보고서에 보존했고 후속 소멸은 별도 재생에서 true로 확인했다. 종료 대기를 보강한 코드는 추가 모델 호출 없이 구문/자동 검사로 검증했다.
- 실제 transcript의 모델 0회 재생과 저장 근거가 일치한다. native ID·cron 개수 누락·Stop 중복·삭제 결과 부모의 실제 기록 변조 4개를 거절했다. 생성한 예약 삭제와 자체 서버/TUI 종료도 대조했다. 실제 발화/복구·제품 예약 엔진은 미검증이다.
- Ghostty의 한글 조합/F3 왕복·여러 줄 붙여넣기·창 크기 변경 후 초안/커서/포커스 이상 없음은 사용자 확인이다. 자동 IME 이벤트 계측·복사/스크롤·제품 통합·다른 환경 전체의 통과로 표시하지 않는다. Go/TUI 소스는 바꾸지 않아 기존 race/vet/빌드 근거를 유지했다.
- 변경 Python 5개 AST·JSON 4개 파싱, 로컬 Markdown 링크 202개·문서 ID 170개·whitespace 검사 통과. 새 JSON의 credential-value 필드가 없고 누적 입력/답변 50개/43개를 대조했다. tmux·Antigravity·Go/TUI의 기존 검증은 유지한다.

## 53adbef 이후 인증 감사·메타데이터 변경 검증

- `python3 -B -m unittest discover -s spikes/antigravity -p 'test_*.py'`: 15개 통과. 프로세스 환경만 바꾸는 update opt-out·archive/실행 파일 동시 검증·조회 중 교체 거절·카탈로그 성공과 인증 구분·공개 명령 파싱·광고된 root의 help까지만 실행·알 수 없는 도움말 형식 보류를 포함한다.
- auth/status·login·print·update·install·잘못된 help topic의 6개 모의 호출이 allowlist에서 subprocess 시작 전에 차단됐다. 설명/예시의 auth/status를 명령으로 취급하지 않는 회귀도 통과했다.
- 실제 캐시 1.5.1 공개 root 13개·인증 상태 조회 0·model/provider 입력 0. 호스트 목록 6개와 sandbox 실패를 구분했다. 세 보고서의 archive/전후 바이너리 해시와 child update opt-out을 대조했다. 최종 parser로 보존한 실제 공개 도움말을 재생한 목록/해시도 저장 근거와 일치했다.
- 변경 Python 4개 AST·JSON 4개 파싱, 로컬 Markdown 링크 214개·문서 ID 170개·whitespace 검사 통과. 인증값 필드는 기록하지 않았으며 credential_files_read_directly=false 같은 정책 표식과 구분했다. 누적 입력/답변 50개/43개를 유지하고 Claude 29개·cron/Ghostty·기존 tmux/Go/TUI 검증도 유지한다. 전용 인증 경로/제품 준비 전체가 검증된 것은 아니다.

## e511a36 이후 bootstrap WIP 중단 — 2026-11-06

사용자가 집에서 재개하도록 현재 변경 저장/푸시·ctxbin 인계를 요청했다. private pipe readiness·PID/CID/socket identity·충돌 경로 보존·identity에 한정한 정리와 native hook fixture 연결을 구현 중이다. Antigravity 단위 검사 18개는 통과했다. 새 실제 IPC harness 13개와 기존 장애 harness 8개는 아직 실행하지 않았으며 새 성공 근거 JSON을 만들지 않았다. 실패 case별 예상 거절 이유 확인도 다음 작업이다. 모델/provider 입력은 추가하지 않았고 누적 50개/43개다. 이 WIP를 native 연동/제품 가입 전체의 통과로 취급하지 않는다. 재개 순서는 IMPLEMENT의 현재 인계 상태를 따른다.

## 3b545a3 이후 한글 조합 표시 관찰 — 2026-11-06

사용자가 현재 데모 TUI에서 한글 자소를 조합하는 중의 표시가 Codex CLI·Claude CLI처럼 자연스럽지 않다고 보고했다. 앞선 Ghostty 확인(조합을 마친 뒤의 초안/커서/포커스 보존)과는 별개 항목이다.

- 코드 확인: `spikes/tui/main.go`의 `newModel`이 `input.SetVirtualCursor(true)`를 설정하고, `View()`는 `tea.View.Cursor`를 설정하지 않는다. bubbles v2.2.1 `textarea.Model.Cursor()`는 가상 커서 모드에서 nil을 반환하며, bubbletea v2.1.1 `tea.View`에는 실제 커서를 지정하는 `Cursor *Cursor` 필드가 있다.
- 추정 원인: 실제 터미널 커서가 입력 위치에 없어서, 입력기와 터미널이 조합 중 글자를 입력창이 아닌 다른 위치에 그린다. 코드와 라이브러리 소스의 정적 분석이며 IME 이벤트·화면 계측은 하지 않았다.
- 개선 방향과 판정 기준은 DESIGN의 한글 조합 표시 분석과 M-13의 미통과 항목에 기록했다. 코드·바이너리 변경, 모델/provider 입력, 새 증거 JSON은 없다. 누적 50개/43개 유지.

## 3af9396 이후 bootstrap 재개 — 2026-11-09

집 PC `/Users/superlucky84/project/wmux`, Python 3.9.6·Go 1.27.3 darwin/arm64에서 clean HEAD `3af9396406beaaa92687d8dc1c2f9311f0cca1e3`를 기준으로 재개했다. 실제 native CLI/모델·추가 로그인·전역 설정은 사용하지 않았다.

- `python3 -B -m unittest discover -s spikes/antigravity -p 'test_*.py'`: 19개 통과. 새 준비 응답 검사는 child 시작 실패와 CID/worker 식별 불일치를 구분한다.
- `python3 -B spikes/antigravity/bridge_bootstrap_probe.py --output docs/evidence/phase0/antigravity-bridge-bootstrap-home.json`: 호스트에서 13개 통과. ready PID/CID/socket 결합·snapshot/quit·기존 파일/소켓/링크 보존·private directory/loopback/owner 검사·bind 실패/timeout/CID 불일치의 이유·교체 경로 보존을 확인했다. 준비 worker 4개와 실패 child 3개 회수, 자체 HTTP 서버·임시 디렉터리 정리 true다. send helper 실행은 0회다.
- 첫 호스트 실행은 bind 실패의 child `ready=false`를 부모가 identity mismatch로 뭉뚱그려 거절해 검사가 실패했다. [초기 결과](antigravity-bridge-bootstrap-initial-home.json)를 보존하고, child의 시작 단계/예외 종류만 pipe에 전달하도록 보완했다. 최종 bind/무응답/CID 불일치 이유는 각각 `bridge_ready_worker_failed_bind_OSError`, `bridge_ready_timeout`, `bridge_ready_identity_mismatch`로 일치했다. 실패 종류를 구분하지 못하는 일반 거절을 통과 근거로 쓰지 않는다.
- [sandbox 실행](antigravity-bridge-bootstrap-sandbox-home.json)은 자체 HTTP 서버가 준비되지 않아 case 0개에서 중단했다. 자체 child/디렉터리는 정리됐고, 호스트 재실행의 성공과 구분한다.
- `python3 -B spikes/antigravity/bridge_fault_probe.py --output docs/evidence/phase0/antigravity-bridge-faults-home.json`: 호스트에서 기존 장애 8개 통과. helper 시작 전 not_sent/시작 뒤 unknown·응답 유실·같은 worker 재요청 차단·재시작 후 같은 합성 dispatch 2회 실행의 한계를 유지했다. worker 9개 quit/종료 true·강제 종료 0·자체 서버 정리 true다.
- 모델/provider 입력 0회이며 누적 입력/답변 50개/43개를 유지한다. `hook_probe.py`의 이전 readiness 연결은 이번에 바꾸지 않았다. native hook 전체·임의 사용자 pane 참여·native dispatch ID/idempotency·제품 영속 복구는 이 자체 IPC 결과로 합격시키지 않는다.

## 3af9396 이후 실제 커서·레이아웃 보완 — 2026-11-09

`spikes/tui/main.go`의 가상 커서를 실제 커서로 전환했다. `renderFrame()`이 화면 문자열과 커서를 함께 계산하고 입력창 앞 실제 높이·공유 스타일의 padding/테두리를 좌표에 더한다. 목록·세션 포커스·최소 화면 미만에서는 숨긴다. 입력창/제목/테두리/하단 안내 높이를 먼저 확보해 짧은 넓은 화면에서도 입력이 잘리지 않게 했고, panel 제목은 한 줄로 제한했다. 좁은 화면에서도 대상·메인 이름·공유·실행/정지를 식별한다.

- 새 회귀가 수정 전 실제 커서 부재를 재현했다. 이후 긴 자동 줄바꿈 입력을 연속 resize하면 편집 표식이 화면에서 사라지는 문제도 재현했다. textarea의 크기 setter 뒤 viewport 내용을 갱신하고 포커스를 복원하는 방식으로 보완했다.
- `env GOCACHE=/tmp/wmux-go-build GOPROXY=off go -C spikes/tui test -race ./...`: 최종 17개 통과. 새 검사 3개에서 6개 크기×한글 줄 중간/자동 줄바꿈/긴 여러 줄 18조합의 두 칸 폭 편집 표식과 실제 커서 좌표를 대조했다. 상태 갱신·도움말·80×24→36×17→110×34 resize·목록/세션 포커스 중 resize와 복귀·6개 크기 placeholder·좁은 화면의 세 메인/공유/정지 12조합도 포함한다.
- 같은 환경의 `go -C spikes/tui vet ./...`, `go -C spikes/tui build -o ../../bin/wmux-tui .` 통과. build가 홈 module stat cache 쓰기 제한 경고를 냈지만 종료 코드 0이며 새 실행 파일을 생성했다. 의존성 다운로드·Go 모듈/전역 설정 변경은 없다.
- 갱신한 실행 파일의 `--snapshot`을 110×34, 110×24, 96×17, 80×24, 50×20, 36×17에서 실행해 화면 크기와 입력창 표시를 확인했다. [자동 검사/바이너리 근거](tui-real-cursor-home.json)에 바이너리·소스 해시와 판정 범위를 기록했다.
- `./bin/wmux-tui`를 Ghostty에서 실행해 ㅎ→하→한 조합 중 글자가 현재 편집 위치에 표시되는지 사용자에게 확인을 요청했다. 줄 중간·F3 왕복·창 크기 변경 뒤 확인도 요청했으며 사용자가 확인 예정이라고 답했으며 실제 결과는 대기 중이다. 실제 IME 이벤트/화면 계측과 조합 표시 합격은 자동 검사에서 확인한 것이 아니다.
- 모델/provider 입력은 0회다. Phase 0 진행 중·Phase 1 미착수와 나머지 연동/UX 미결은 유지한다.
- 최종 점검: 변경 Python 3개가 Python 3.9 문법으로 파싱됐고 증거 JSON 5개·로컬 Markdown 링크 215개·정의된 문서 ID 180개와 참조를 확인했다. 보고서 case 수/worker 회수·TUI 바이너리/소스 해시·credential-value 필드 부재·gofmt/whitespace 검사를 통과했다. 이 점검은 커밋·push 전에 수행했다.

## d6d319b 이후 command-child 대화 결합 — 2026-11-10

회사 PC `/Users/n250109005/project/t-multi-agent`, Python 3.13.1·macOS arm64에서 clean HEAD `d6d319b7b93199f1f64e14b608fb634fc8735a27`을 기준으로 재개했다. native CLI·모델·로그인·Go/TUI 빌드는 실행하지 않았다.

- `hook_probe.py`는 command-child의 환경 CID 일치를 기록하면서 불일치를 bridge 시작 조건으로 사용하지 않았고, 소유 RPC의 HTTP 200만 확인했다. 환경 ID가 다르거나 없고 trajectory의 CID·구조가 잘못돼도 readiness 등록까지 진행할 수 있었다. 이제 환경 ID는 RPC 전에, HTTP 200의 JSON·크기·동일 trajectory CID/steps 구조는 worker 생성 전에 확인한다. 공통 `checked_trajectory`를 사용하고 정상 등록에는 `rpc_trajectory_bound=true`를 남긴다.
- `hook_binding_probe.py`는 합성 HTTP 서버를 소유한 프로세스에서 실제 collector 자식을 실행한다. helper는 도움말만 허용하며 send가 실행되면 실패 표식을 남긴다. collector가 fork한 worker는 해당 collector가 quit 뒤 waitpid로 직접 회수한다. 사용자 세션/계정·설정·인증 파일을 사용하지 않는다.
- [수정 전 재현](antigravity-hook-binding-initial-current.json): 환경 CID 불일치/누락·응답 CID 불일치/trajectory 누락/steps 자료형/JSON/크기의 7개 경우에서 worker와 readiness 등록이 생성됐다. 응답이 잘못된 5개는 이후 snapshot에서 실패했다. 정상 경로는 snapshot/quit/회수에 성공했으나 새 `rpc_trajectory_bound` 표식이 없어 새 판정에서는 false다. 401의 worker 생성 전 거절은 기존에도 통과했다. 생성된 worker 8개는 모두 quit/회수했고 강제 종료·helper send는 없다.
- `python3 -B -m unittest discover -s spikes/antigravity -p 'test_*.py'`: 최종 21개 통과. 추가 회귀는 환경 CID 누락/불일치의 RPC 0회·worker 생성 금지와 HTTP 200의 잘못된 CID/구조/JSON/크기 응답의 등록 금지를 확인한다. 첫 추가 검사 실행은 테스트 cwd와 fixture workspace가 달라 scope 검사에서 조기에 반환했다. 테스트 cwd를 fixture로 고정한 뒤 실제 거절 경로를 확인했으며 제품 코드의 성공으로 간주하지 않았다.
- `python3 -B spikes/antigravity/hook_binding_probe.py --output docs/evidence/phase0/antigravity-hook-binding-current.json`: 호스트에서 [9개 통과](antigravity-hook-binding-current.json). 정상 환경/응답 CID·readiness PID/CID/socket identity·snapshot/quit·worker 1개 회수와 거절 8개의 worker/socket/등록 0개를 확인했다. 환경 CID 불일치/누락은 RPC 0회이며 나머지 거절은 1회 조회 후 worker 생성 전이다. 모든 HTTP 요청은 고정 CID·소유 loopback 경로에 결합됐고 자체 HTTP 서버/임시 디렉터리 정리 true·강제 종료/helper send 0이다.
- 첫 sandbox 실행은 자체 HTTP bind의 PermissionError로 case 0개에서 중단했다(`/tmp/wmux-hook-binding-before.json`은 이후 호스트 재현 결과로 대체). 호스트 실행과 구분하며 sandbox를 통과했다고 표시하지 않는다.
- 모델/provider 입력 0회, 누적 입력/종료 답변 50개/43개를 유지한다. 합성 owner/collector 경로의 검증이며 native hook 전체·실제 pane 참여 UX·native dispatch ID/idempotency·영속 복구는 별도다. Phase 0 진행 중·Phase 1 미착수와 Ghostty 한글 조합 사용자 확인 대기를 유지한다.
- 최종 점검: 변경 Python 3개의 Python 3.9 문법 파싱·증거 JSON 2개·로컬 Markdown 링크 234개·문서 ID 180개와 모든 기준 문서의 참조·whitespace를 확인했다. 수정 전 hook 해시는 HEAD의 코드와, 최종 보고서의 소스 해시는 현재 파일과 일치했다. 보고서의 9개 case·수정 전 worker 8개/수정 후 1개 회수·helper send/강제 종료 0·정리 조건·credential-value 필드 부재와 누적 입력/답변 50개/43개를 대조했다.

## c4e1c77 이후 등록 실패 회수 — 2026-11-11

사용자가 커밋 후 계속 진행하도록 요청해 이전 11개 파일을 `c4e1c77f35c005a7716379568d2d862b268e7a93`에 저장했다. clean 작업 트리에서 후속 검증을 시작했다. 회사 PC의 Python 3.13.1·macOS arm64에서 자체 HTTP 서버·collector 자식·합성 helper·Unix socket을 사용했다.

- 수정 전 collector는 bridge를 준비한 뒤 등록 파일을 열거나 쓸 때 예외가 나면 worker를 회수하지 않았다. `os.write`의 반환 길이도 확인하지 않았다. 출력 symlink/디렉터리·쓰기 오류·짧은 쓰기·socket 교체 후 쓰기 오류에서 worker 5개가 반환 뒤 살아 있었고 실증 도구가 직접 회수했다. 짧은 쓰기는 성공 반환과 부분 기록·완전한 등록 0개를 함께 관측했다. 정상 경로를 포함한 6개를 보존했다. [수정 전 결과](antigravity-hook-registration-initial-current.json).
- `append_event`는 전체 NDJSON 기록 길이를 확인한다. 등록 파일 열기/쓰기 또는 짧은 쓰기가 실패하면 collector가 직접 시작한 자식을 회수하고 `bridge_registration_failed`를 반환한다. 정리는 처음 받은 socket identity에 한정한다. 이미 써진 부분 기록은 기존 기록과 함께 보존한다.
- 부분 기록을 `events()`에서 바로 JSON으로 읽으면 native fixture finally의 시작에서 예외가 나 정리/설정 복원 경로가 건너뛰어질 수 있었다. `read_event_log`가 온전한 소유 event와 무결성 결과를 반환하도록 바꿨다. 실행 중에는 명시한 로그 오류로 중단하고 finally는 무결성 false·전체 unverified를 기록하며 정리를 이어간다. 단위 검사로 유효한 이전 event·줄바꿈 누락·잘린 JSON·잘못된 JSON/UTF-8/구조·읽기 실패를 대조했다.
- `python3 -B -m unittest discover -s spikes/antigravity -p 'test_*.py'`에서 25개를 통과했다. 등록 실패의 자식 PID/socket identity 회수·기존 기록을 보존하는 짧은 쓰기/descriptor 닫기·bridge가 없는 event의 오류에서 자식을 종료하지 않는 검사·손상 로그 판독 회귀가 포함된다.
- `python3 -B spikes/antigravity/hook_binding_probe.py --registration-faults --output docs/evidence/phase0/antigravity-hook-registration-current.json`에서 최종 6개를 통과했다. 실패 worker 5개는 collector 반환 전에 직접 회수됐고 정상 worker 1개는 snapshot/quit 뒤 회수됐다. 교체 socket·기존 출력 링크/디렉터리를 보존했고 부분 기록의 무결성 false·완전한 등록 0개를 확인했다. 실증 도구의 추가 회수와 helper send는 0개다. [최종 등록 실패 결과](antigravity-hook-registration-current.json).
- 공통 collector 변경 후 기존 대화 결합 9개도 같은 최종 소스로 실행했다. 정상 결합과 환경/RPC 불일치의 worker 생성 전 거절이 유지됐고 자체 HTTP 서버/임시 디렉터리를 정리했다. [대화 결합 회귀](antigravity-hook-binding-after-registration-current.json).
- 서버 재시작이 최종 검증 호출을 중단했다. 재개 시 커밋/작업 트리·보고서 해시를 확인했고, 최종 소스와 다른 기존 보고서 2개의 등록 6개/대화 결합 9개 실행을 완료해 갱신했다.
- 모델/provider 입력 0회이며 누적 입력/종료 답변은 50개/43개다. 실제 native hook 전체의 종료/설정 복원과 pane 가입 UX·native dispatch ID/idempotency·영속 복구·Ghostty 한글 조합 확인은 후속 검증 항목이다. Phase 0은 진행 중이다.
- 최종 점검에서 변경 Python 3개의 Python 3.9 문법·증거 JSON 3개·로컬 Markdown 링크 243개·문서 ID 180개와 기준 문서의 모든 참조·whitespace를 확인했다. 초기 보고서의 hook 해시는 c4e1c77와, 최종 보고서 2개의 소스 해시는 현재 파일과 일치한다. 초기 실증 도구의 추가 회수 5개와 최종 collector 직접 회수 5개/실증 도구 추가 회수 0개·부분 기록 무결성 false·교체 socket/출력 보존·인증값 필드 부재·입력/답변 50개/43개를 대조했다.

## 505b496 이후 hook fixture 종료 처리 — 2026-11-11

사용자가 커밋 후 계속 진행하도록 요청해 이전 12개 파일을 `505b496139e8903f3ed081cc1dc3c3810377b8e7`에 저장했다. origin/main보다 2개 앞선 clean 상태에서 시작했다. Python 3.13.1·tmux 3.5a·macOS arm64에서 자체 fixture를 사용했다.

- 기존 main entry point에 합성 초기 실패를 주입해 `ps` 시간 초과·SIGTERM 권한 오류가 finally의 서버 종료/hook 복원을 건너뛰는 것을 재현했다. 실행 중 hook 변경도 이전 값으로 덮어썼다. 초기 회귀의 나머지 정상/서버 오류 2개는 새 `cleanup_complete` 필드가 없어 오류였으며 해당 두 경우의 기존 hook 복원은 정상 동작했다.
- 종료 처리를 `cleanup_fixture`로 연결하고 bridge·자체 tmux 서버·hook 복원·자신이 만든 빈 설정 디렉터리 정리를 각각 시도한다. `cleanup_errors`에는 단계와 예외 종류만 저장한다. 정리가 불완전하면 기존 성공 status도 unverified로 내린다.
- `bridge_process_state`는 signal 0으로 프로세스 존재를 확인하고 `ps`의 상태/명령으로 소유 worker·종료·불명을 구분한다. `ps` 실패/빈 출력은 오류로, 다른 명령이나 중복 등록은 불명으로 남긴다. 실제 종료 신호는 소유 명령이 일치한 worker에 보낸다. 최초 socket identity에 한정한 정리를 유지한다.
- hook은 현재 내용이 설치한 내용과 일치할 때 원본으로 복원한다. 이미 원본이거나 원래 없던 파일이 사라진 경우도 처리한다. 실행 중 바뀐 파일/링크는 보존하며 복원 실패를 표시한다.
- `python3 -B -m unittest discover -s spikes/antigravity -p 'test_*.py'`에서 최종 31개를 통과했다. main entry point의 정상/조회 시간 초과/signal 오류/서버 오류/설정 변경 5개와 조회 실패·다른 명령·중복 등록의 종료 신호 금지, 정리 실패의 성공 판정 하향, 설정 복원 실패 뒤 디렉터리 정리 시도를 포함한다. main 검증은 실행 초기의 자체 오류를 주입한 경로이며 실제 provider 입력은 0회다.
- 새 실제 자원 검사는 자체 tmux 서버 2개·Python 대기 worker 2개·Unix socket·임시 hook 파일을 사용했다. 정상 경로는 worker SIGTERM/종료·socket 제거·서버 종료/원본 복원을 확인했다. `ps` 시간 초과 경로는 worker/socket을 보존하고 서버 종료/원본 복원·전체 unverified를 확인한 뒤 테스트가 해당 worker를 직접 종료/회수했다. 두 자체 서버와 worker는 모두 정리됐다.
- sandbox 실행은 자체 Unix socket bind의 PermissionError로 위 실제 자원 2개 분기에서 실패했다. 호스트 실행의 31개 통과와 구분한다. 새 자동 검사에는 실제 native hook 전체·모델/provider 입력이 없고 누적 입력/종료 답변은 50개/43개다. 실제 native hook 전체·pane 가입 UX·영속 복구·Ghostty 한글 조합 확인은 계속 추적한다.
- 최종 점검에서 변경 Python 2개의 Python 3.9 문법·로컬 Markdown 링크 244개·문서 ID 180개와 기준 문서의 참조·whitespace를 확인했다. `collect`/`append_event`/`read_event_log`의 AST는 505b496와 일치하며 이전 등록/대화 결합 보고서 2개의 소스 해시도 해당 커밋과 일치한다. 최종 `hook_probe.py` SHA256은 `0c812308e8fdfbcbe697d7800039e0781313b5b73f72cb7bb2865e42450a9486`, `test_hook_cleanup.py`는 `1eb69672e5bb591b76f514e13a674baffc65a000c866bd04cc9b0b1de5930a17`이다.

## 108dc8f 이후 실제 Antigravity 통합 검증 — 2026-11-11

사용자가 실제 통합 검증을 진행하도록 요청했다. clean HEAD `108dc8f`, Python 3.13.1·tmux 3.5a·macOS arm64에서 기존 테스트 폴더 `.cache/phase0-codex/proj`와 검증된 캐시 1.5.1을 사용했다. 정상 경로 입력 3개 범위로 진행했다.

- archive SHA512와 추출 바이너리 SHA256 `5ce7fbe126eb9abdc78634332a0a1bdd428327fba37ef7d1aeba7553eec55f3f`를 확인했다. `metadata.py`의 version/help/models에서 1.5.1·모델 6개와 `gemini-3.8-flash-low`를 확인했고 명령 전/후 해시가 같았다. 실제 TUI 자식에도 `AGY_CLI_DISABLE_AUTO_UPDATE=true`를 전달했으며 최종 archive/캐시 대조도 같았다. [메타데이터](antigravity-integration-metadata-current.json).
- 첫 시도는 테스트 폴더의 신뢰 화면에서 입력 0개로 중단했다. 이전 사용자가 허용한 정확한 테스트 경로를 `--allow-fixture-trust`로 처리하도록 연결했다. 화면 경로/선택된 Yes·pane PID/시작 시각을 대조하며 다른 경로나 대상에는 Enter를 보내지 않는다. [신뢰 전 준비 결과](antigravity-native-integration-trust-initial-current.json).
- 신뢰를 처리한 같은 프로세스에서는 PreToolUse 준비가 확인되지 않아 입력 0개에서 중단했다. 새 자체 TUI에서는 프로젝트 hook과 exact-command gate를 확인했다. 두 준비 시도의 자체 서버와 hook은 복원됐으며 기대했던 bridge 등록이 없어 raw cleanup_complete는 false로 남았다. [신뢰 직후 준비 결과](antigravity-native-integration-hook-gate-initial-current.json).
- 실제 실행 명령은 `env AGY_CLI_DISABLE_AUTO_UPDATE=true python3 -B spikes/antigravity/hook_probe.py --binary .cache/antigravity/agy --project .cache/phase0-codex/proj --allow-fixture-trust --allow-model-calls --command-child --bridge-delivery --output docs/evidence/phase0/antigravity-native-integration-current.json`이다. native strict 화면에서 자체 명령 하나만 일회 승인했다. 환경/RPC CID·private readiness PID/socket identity·0600 권한을 확인했다.
- bootstrap 입력/답변은 native step 0→3, idle peer는 system message 4→5, 한글 초안 원문은 user input 6→7로 같은 trajectory에 결합됐다. 초안 보존·미제출/비병합·원문 제출과 답변/fullyIdle Stop 3개를 확인했다. 직접 입력 2개와 peer 1개로 총 provider fixture 입력/종료 답변은 3개/3개다. PreInvocation 4개는 도구 후 재개를 포함하며 입력 수나 내부 HTTP 모델 요청 수와 동치로 집계하지 않는다. [실제 실행 원본](antigravity-native-integration-current.json).
- 실제 실행은 quit 응답을 받았으나 종료 확인의 RuntimeError로 전체 status=unverified, cleanup_complete=false를 남겼다. 원본을 그대로 보존했다. 당시 오류는 예외 종류만 저장돼 세부 분기를 확정할 수 없다. 후속 실제 조회에서 같은 TUI PID/worker PID가 모두 없고 원래 없던 hook 파일/디렉터리도 없음을 확인했다.
- 종료 직전 signal 0 성공 후 `ps` 실패/빈 출력 사이에 프로세스가 소멸하는 경합을 모델 입력 없이 재현했다. 이제 `ps`가 판독되지 않으면 signal 0을 재확인해 소멸은 stopped, 계속 살아 있으면 조회 오류로 남긴다. 실증 원본의 직접적인 오류 분기와 이 별도 회귀를 구분한다.
- `antigravity-native-integration-postflight-current.json`은 원본의 해시·입력/답변 순서·CID/readiness·초안 불변식과 같은 실제 PID의 소멸·hook 복원을 대조해 `native_delivery_and_delayed_cleanup_verified`로 기록했다. 원본의 일회 종료 판정은 unverified로 유지한다. 실제 명령 실행 시점과 후속 검사 시점의 소스 해시를 각각 보존했고 후속 검사/수정 후 전체 native 실행을 위해 추가 모델 입력을 제출하지 않았다. [후속 정리 확인](antigravity-native-integration-postflight-current.json).
- `python3 -B -m unittest discover -s spikes/antigravity -p 'test_*.py'`에서 최종 34개를 통과했다. 새 회귀는 정확한 폴더/선택 항목/PID/시작 시각에 한정한 신뢰 처리와 signal 0→ps 사이 소멸을 포함한다. 실제 자원 검사도 자체 worker/tmux만 사용했다.
- `resume-input-ledger-current.json`에 새 입력/답변 3개씩을 추가해 누적 53개/46개로 갱신했다. native 구조화 dispatch ID/멱등성·임의 pane 가입·일반 권한/질문/업무 완료·영속 복구와 Ghostty 조합 표시는 계속 추적한다.
- 최종 점검에서 변경 Python 3개의 Python 3.9 문법·새/변경 JSON 6개·로컬 Markdown 링크 257개·문서 ID 180개와 기준 문서의 참조·whitespace를 확인했다. 원본 unverified/해시와 후속 보고서의 연결·실행/후속 소스 해시·준비 시도 PID 부재·3개 입력/답변 순서·누적 53개/46개·인증값 필드 부재를 대조했다. 후속 소스에서 종료 경합 재확인 부분을 제외하면 실제 실행 시점의 소스 해시와 일치했다.

## 기존 pane 초대·가입 세대와 native 식별 후속 실증 — 2026-11-11

사용자가 기존 pane 참여·세션 식별 검증을 계속하도록 요청했다. clean HEAD `eb1c7e0`, origin/main보다 4개 앞선 상태에서 시작했다. 회사 PC의 Python 3.13.1·tmux 3.5a·macOS arm64와 승인된 테스트 폴더 `.cache/phase0-codex/proj`를 사용했다. 사용자 tmux 대신 각 fixture의 private 서버를 만들었다. 가입 상태는 메모리 fixture이며 제품 registry/DB·전송 담당자는 구현하지 않았다. 요구사항·설계의 결합/가입 세대 계약을 먼저 기록한 뒤 `spikes/participation/`을 추가했다.

`binding.py`는 관제탑/불변 session ID/가입 세대·활성 여부와 socket 경로/dev/inode·서버 PID/시작 시각·pane ID/PID/시작 시각·프로젝트·provider/native ID를 불변 결합으로 보관한다. 확인 순서는 가입→pane→native 근거→pane→가입이다. 같은 cwd만으로 대화를 고르지 않는다. 잘못된 가입/이미 교체된 pane은 native 조회 전에 막으며 이 전후 관측을 원자적 native 전송 보장으로 취급하지 않는다.

| 실제 경로 | 식별 근거 | 실행 결과 |
| --- | --- | --- |
| Claude 2.1.311 | 실행 pane의 정확한 PID registry만 읽어 PID/cwd/프로세스 시작 이후 기록·session ID·peerProtocol 1 확인. 해당 PID가 소유한 Unix socket과 dev/inode 대조 | 같은 cwd의 자체 pane 두 개를 CLI 생성 ID로 구별. 13개 통과·모델 입력/peer 전송 0개. [보고서](claude-pane-participation-current.json) |
| Codex CLI/공유 daemon 0.167.1 | 이미 실행 중인 daemon의 version/socket 상태와 자체 빈 입력창의 `/status` 단일 명시 Session UUID를 pane/PID/시작 시각에 결합 | 같은 cwd의 자체 pane 두 개 구별·공유 daemon 유지. 13개 통과·모델 입력/전송 0개. 사용자 pane에 키를 주입하는 절차는 아님. [보고서](codex-pane-participation-current.json) |
| 캐시 Antigravity 1.5.1 | 자체 진단 명령 자식의 부모 PID/시작 시각/workspace·환경 CID·소유 RPC trajectory CID. 명령 1개만 일회 승인 | 실제 command-child 근거 이후 같은 native pane에서 12개 통과. 진단 입력/종료 답변 1개씩·추가 peer/초안 제출 0개. [보고서](antigravity-pane-participation-current.json) |

Claude/Codex의 session ID는 시작 인자로 지정하지 않았다. 두 pane의 cwd는 같고 native ID는 달랐다. Claude는 키/대화 내용을 읽지 않았고 Codex는 공유 daemon의 시작/종료·사용자 thread 열거/구독/보관을 하지 않았다. CLI/daemon 상태 출력은 boolean과 공개 버전/socket 필드만 기록했다.

공통 결과는 정상 확인·다른 관제탑/불변 session·제외·재가입 뒤 이전 세대 거절·새 세대 확인·native 근거 변조·native 조회 중 가입 세대 변경·실제 pane respawn·같은 socket 경로/같은 pane ID의 새 서버 거절이다. Claude/Codex는 두 native pane 구별을 포함해 각 13개다. Antigravity는 native command-child 확인 후 다른 pane을 합성 Python sleeper로 만들어 12개를 검사했으며 두 Antigravity 대화 구별을 실증한 것은 아니다. 제외/재가입까진 원래 프로세스를 유지했고 교체 검사에서만 자체 pane/서버를 재시작했다. 다른 가입/이미 교체된 pane/서버의 native 조회는 0개다. native ID 변경과 가입 세대 경합은 합성 값 변경이며 native UI의 실제 대화 전환·제품 가입/제외의 영속성은 미검증이다.

Codex 초기 판독 이력은 통과로 바꾸지 않았다. [첫 실행](codex-pane-participation-initial-current.json)은 가입 변경 검사에서 예상 `membership_epoch_changed` 대신 status 판독 오류를 받아 실패했다. [기록 범위 변경 시도](codex-pane-participation-history-initial-current.json)와 [명령 대기 진단](codex-pane-participation-pending-initial-current.json)은 case 진입 전 판독 불가로 남았다. 후속 실행의 계정값을 지운 진단에서 기존/관측 Session 행은 각각 2개·서로 다른 ID는 1개·명령 대기 false인데 같은 상태 카드가 다시 표시됨을 확인했다. 최종 parser는 과거 `› /status` 대신 맨 아래 입력창을 확인하고 명령 소비 뒤 동일 카드도 허용하며 시작 시 화면 안정화를 기다린다. 이 후속 진단 원본 JSON은 별도로 보존하지 않았고 세 초기 파일의 원인을 모두 같다고 단정하지 않는다. 판독 실패 뒤 해당 fixture에서 status를 재입력하지 않으며 실패 시도를 종료한 후 새 fixture에서 수정 코드를 실행했다. 모델 재호출은 없었다.

실행 명령:

```sh
python3 -B spikes/participation/probe.py --provider claude --project .cache/phase0-codex/proj --output docs/evidence/phase0/claude-pane-participation-current.json
python3 -B spikes/participation/probe.py --provider codex --project .cache/phase0-codex/proj --output docs/evidence/phase0/codex-pane-participation-current.json
env AGY_CLI_DISABLE_AUTO_UPDATE=true python3 -B spikes/antigravity/hook_probe.py --binary .cache/antigravity/agy --project .cache/phase0-codex/proj --allow-fixture-trust --allow-model-calls --command-child --probe-participation --output docs/evidence/phase0/antigravity-pane-participation-current.json
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B -m unittest discover -s spikes/antigravity -p 'test_*.py'
python3 -B -m unittest discover -s spikes/tmux -p 'test_popup.py'
```

- 실제 fixture 38개와 단위/회귀 51개(참여 14·Antigravity 34·popup 3)를 통과했다. 단위 검사는 가입/서버/PID/시작 시각·native ID/소유 endpoint/source 변경·조회 중 변경·registry freshness/cwd/소유 socket·symlink 보존·Codex 명시 ID/같은 카드/불명·flag 조합을 검사했다. `popup_probe.tmux_for`의 선택적 자식 환경 인자는 기본 동작을 유지한다.
- 최종 Claude/Codex 보고서의 자체 pane/서버 종료·임시 디렉터리 제거는 모두 true다. 공유 Codex daemon을 유지했고 초기 실패도 같은 정리 조건을 확인했다. Antigravity 원본은 `cleanup_complete=true`, event log 무결성·fixture 종료·hook 복원·자체 hook 디렉터리 정리 true다. 후속 검사에서 관측한 자체 pane/서버 PID 총 6개가 모두 없었다.
- Antigravity archive SHA512와 추출 바이너리 SHA256 `5ce7fbe126eb9abdc78634332a0a1bdd428327fba37ef7d1aeba7553eec55f3f`가 실행 전/후 일치했다. 자식 환경에 update opt-out을 전달했다. Claude SHA256 `85d8c08707fcfd1e78ffa0204eefbc6ec9e4fe22f375fb2767ef85d957ed3161`, Codex `ebabe5f0d79145a9e61274ce9ecf7c02c9021b7b04bfa59b7e61ad4461c32b0b`도 실행 전/후 같았다. 최종 실행 소스 해시와 원본 보고서 해시는 [통합 대조](pane-participation-summary-current.json)에 연결했다.
- Antigravity 진단의 같은 CID·입력 해시·`fullyIdle=true` Stop 1개를 대조했다. 가입 검사 자체의 추가 모델 입력은 0개다. [입력 집계](resume-input-ledger-current.json)에 1개/1개를 추가해 누적 확인 provider 입력/종료 답변은 54개/47개다. 내부 HTTP 추론 요청 수는 측정하지 않았다. 자동 재전송은 0개다.
- 제품 사용자 참여 명령·setup/설정 보존/재적용 UX·실제 native 대화 변경 수명·가입 registry·일반 상태/업무 완료·native dispatch 멱등성/영속 복구와 Ghostty 한글 조합 확인은 계속 남았다. Phase 0은 진행 중이며 Phase 1에는 진입하지 않았다. M-02/M-17/M-18/M-31 전체 합격으로 표시하지 않는다. 후속 사용자 요청에 따라 이번 실증 코드·근거·문서를 커밋·푸시하는 범위로 저장한다.
- 최종 정적 대조에서 변경/추가 Python 9개의 Python 3.9 문법·증거 JSON 8개·로컬 Markdown 링크 275개·기준 문서 ID 165개와 참조·whitespace를 확인했다. 최종 소스/원본 보고서 해시·38개 예상 거절 이유와 조회 전 차단의 native 조회 0개·두 pane의 상이한 CLI 생성 ID·정리·인증값 필드 부재·누적 입력/답변 54개/47개도 대조했다. 이전 실증 보고서/미검증 이력의 판정은 바꾸지 않았다.

## 세션 내부 참여 명령·설정 보존/재적용·실제 대화 전환 — 2026-11-11

사용자의 다음 진행 요청으로 clean HEAD `33860d123a96c679adf2af96a5073c31daa4f6e2`에서 시작했다. 회사 PC의 Python 3.13.1·tmux 3.5a·Claude 2.1.311과 이미 허용된 `.cache/phase0-codex/proj` 아래의 private 임시 프로젝트·자체 tmux 서버/TUI만 사용했다. 문서 네 종에 범위와 판정 기준을 먼저 추가했다. 제품 registry/DB·전송 담당자는 구현하지 않았다.

- `session_command.py`는 Claude의 `!` shell mode에서 실행한 명시적인 fixture 참여/해제 명령이다. `TMUX`/`TMUX_PANE`와 실제 PID 부모 계보를 대조한 뒤 관제 초대와 같은 `recheck`로 서버/pane/native 대화·현재 가입 세대를 전후 확인한다. 명령은 의도 확인 결과만 반환하며 실제 가입 변경은 harness의 임시 상태다. 결과 파일은 기존 파일을 덮어쓰지 않고 0600으로 생성한다. CLI 계정 인증/메시징 key는 직접 읽지 않았다.
- `hook_settings.py`는 JSON의 기존 hooks와 다른 설정을 보존해 소유 handler만 편집한다. fixture가 기억한 설치 내역으로 재적용/제거할 때 수정·누락·중복이면 충돌로 보존한다. 잘못된 기존 설정은 수정하지 않는다. 제품 installer의 설치 내역 영속화·동시 쓰기·중단 복구를 구현한 것은 아니다.
- 명시적 `--settings`에 `respondToBashCommands=false`와 UserPromptSubmit 차단 hook을 넣었다. 프로젝트 hook은 원래 존재하는 사용자 역할과 wmux 역할을 나눠 관측한다. 파일 저장 직후는 pending, 실제 현재 대화의 SessionStart와 ConfigChange를 대조한 뒤 observed로 보고한다. 이 문자열은 보고서의 판정이며 제품 상태 UI가 아니다.

| 최종 native 검사 | 관측 결과 |
| --- | --- |
| 기존 hook·명시 guard의 시작 | 같은 native ID/실제 pane PID·시작 시각·자식 계보로 둘 다 확인 |
| 실행 중 setup·적용 확인 | 기존 ConfigChange 유지, `/clear` 후 기존/guard/wmux SessionStart 모두 확인 |
| 반복 setup | 같은 소유 handler를 이벤트마다 하나씩 유지 |
| 세션 쪽 참여 | 실제 shell-mode 자식이 관제 초대와 같은 불변 결합을 반환 |
| 해제 의도·fixture 제외 | 같은 CLI 프로세스 유지, 가입 세대 2/비활성 후 이전 결합 native 조회 0개 |
| 재참여 | 이전 세대의 로컬 요청 거절, 세대 3의 명시 참여는 같은 native ID에 결합 |
| 실제 대화 전환 | 같은 pane/PID/시작 시각의 `/clear` 후 ID 변경, 관제 검사와 세션 명령 모두 이전 결합을 `native_binding_changed`로 거절 |
| 변경 후 보류 | fixture 세대 4/비활성, 이전 결합 native 조회 0개 |
| 새 대화 참여 | 세대 5·새 native 결합의 명시적 로컬 참여 성공 |
| 제거 | 설치 중 바뀐 사용자 설정/추가 hook 보존, 새 대화의 사용자 hook 유지·wmux SessionStart 0개 |
| 재설치 | 새 대화에서 기존/추가 사용자 hook·guard·wmux 모두 실제 실행 |
| 모델 없는 로컬 명령 | 최종 shell 명령 6개, 정상 prompt hook 0개·관측한 자체 UUID들의 assistant 기록 0개 |

실행 명령:

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B spikes/participation/session_flow_probe.py --project .cache/phase0-codex/proj --output docs/evidence/phase0/claude-session-flow-current.json
```

- 최종 [실제 실행](claude-session-flow-current.json)은 native 12개 통과·로컬 shell 명령 6개·서로 다른 native ID 5개를 기록했다. 자체 pane/TUI·tmux 서버 종료와 임시 프로젝트/디렉터리 제거 true다. CLI 바이너리의 전후 SHA256은 `85d8c08707fcfd1e78ffa0204eefbc6ec9e4fe22f375fb2767ef85d957ed3161`로 같았다. native helper와 공통 결합·실행 소스 6개의 해시를 보존했다.
- 단위 검사는 기존 참여 14개와 새 13개를 합쳐 27개 통과했다. 설정 보존·수정/누락/중복 충돌·기존 hooks 없는 설정의 제거, 실제 부모 계보 검증 로직·제외된 가입의 native 조회 차단·symlink/기존 결과 파일 보존·metadata 실패 시에도 prompt gate 차단·다른 프로젝트/하위 agent hook 무수집을 포함한다. 설정 재적용 시 기억한 소유 항목의 수정과 변형 wrapper의 중복을 허용하지 않도록 보강했다.
- [최초 실행](claude-session-flow-initial-current.json)은 `--disable-slash-commands`가 포함된 구성에서 `/clear` 뒤 새 native ID를 관측하지 못해 unverified로 남았다. 당시 종료·임시 경로 제거·해시 보존은 true이며 상세 화면/실패 분기는 기록하지 않았다. 명령을 허용한 새 fixture의 [보강 전 성공](claude-session-flow-command-enabled-current.json)은 12개·로컬 명령 6개 통과다. 소유 hook 재적용 충돌 처리를 보강한 최종 소스에서는 새 fixture로 최종 결과를 기록했다. 초기 실패의 정확한 내부 분기를 확정하거나 기존 파일을 성공으로 바꾸지 않았다. 실패한 fixture에 `/clear`를 재입력하지 않았다.
- 이번 전체 로컬 shell 명령은 두 성공 실행의 12개이고 provider 입력/종료 답변 추가는 0개다. 각 실행의 명시 guard와 자동 응답 비활성 설정·최종 transcript 대조를 기록했다. 기존 누적 provider 입력/종료 답변은 54개/47개를 유지한다. 내부 HTTP 모델 요청 수는 측정하지 않았다. provider 전송/접수 불명의 재시도는 없다. [입력 집계](resume-input-ledger-current.json).
- 최종 소스/보고서와 초기/중간 이력·바이너리·입력 집계를 [후속 대조](session-flow-summary-current.json)에 기록했다. 세 실행의 자체 PID 6개 부재·명시한 자체 native UUID 11개의 assistant 기록 0개를 대조했다. 변경 Python 6개의 Python 3.9 문법·새 raw JSON 3개와 입력 집계/요약 JSON·로컬 문서 링크 269개·기준 문서 ID 165개/참조·whitespace도 확인했다.
- 남은 범위는 Codex/Antigravity의 세션 쪽 참여·설정 적용/해제·실제 대화 전환과 Claude `/resume`·일반 사용자 UX다. 이번 `!` 명령과 임시 가입 상태를 제품 참여 기능으로 제공하지 않는다. 영속 가입/보류 UI·구조화 native dispatch ID/멱등성·상태/업무 완료/재시작 복구와 Ghostty 한글 조합 사용자 확인도 남았다. Phase 0 진행 중·Phase 1 미착수·Phase 0 종료 후 중단 방침을 유지한다.

## dd3643c 이후 Codex 참여 후보 WIP 중간 저장 — 2026-11-12

사용자의 커밋·푸시 후 다음 대상 진행 요청으로 Claude 검증 변경 16개를 `dd3643cc9e164cfbc60fbfd5b9ed1ae9f262823f`에 저장하고 origin/main에 푸시했다. 이후 Codex 공유 daemon의 세션 쪽 참여·실제 대화 변경 검증 코드를 작성했다. 최신 사용자 요청에 따라 미완료 상태를 커밋·푸시하고 ctxbin에 저장한다. 이번 저장 과정에서 새 native fixture/모델 입력을 실행하지 않았다.

- 공식 [CLI 명령](https://learn.chatgpt.com/docs/cli/reference), [hooks](https://learn.chatgpt.com/docs/hooks), [app-server](https://learn.chatgpt.com/docs/app-server)와 설치 CLI 도움말·생성 schema를 대조했다. schema는 `/tmp/wmux-flow-schema-20261111-dd3643c`의 일회 로컬 진단 자료이며 Git/다른 PC에 있다고 가정하지 않는다. hooks는 정의별 신뢰와 project 설정 적용이 필요하므로 실제 미검증 상태를 유지한다. API 키를 추출하거나 새 로그인/전역 설정 변경을 하지 않았다.
- 공유 daemon 0.167.1의 공개 socket 경로는 실제 socket에 대한 symlink였다. 지정 문자열을 대상으로 한 `lsof`에서 listener PID를 얻지 못했으며 이를 서버 부재로 판정하지 않았다. 호스트에서 alias/실제 socket을 확인하고 macOS SDK `sys/un.h`의 `SOL_LOCAL=0`, `LOCAL_PEERPID=2`로 지정 socket의 peer PID를 읽었다. `codex_session_command.py`는 alias·socket의 dev/inode, peer PID/시작 시각/UID와 자식 계보를 고정하는 후보다. 이 조회는 metadata만 읽고 RPC 요청을 보내지 않는다.
- `codex_session_command.py`는 `/status`의 명시 ID·pane 결합과 실제 shell 자식의 현재 `CODEX_THREAD_ID`·daemon 계보·프로젝트를 대조하고 가입/pane/endpoint 전후 관측을 확인하도록 작성했다. 실제 자식이 이 필드/계보를 제공하는지는 아직 확인하지 않았다. 성공 native 참여/해제·제품 registry의 근거로 사용하지 않는다.
- `python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'`에서 저장 직전 32개 통과. 신규 5개는 정상 결합, 제외/이전 가입 세대의 native/실행 주체 조회 전 차단, ID 누락/변경, 환경값만 같고 daemon 계보가 다른 경우, 조회 중 pane/가입/실행 주체 변경의 거절을 합성으로 확인한다.
- 실제 시도는 [최초](codex-session-flow-initial-current.json), [shell 표시 범위 변경](codex-session-flow-shell-visible-current.json), [입력 진단](codex-session-flow-input-diagnostic-current.json) 세 개다. 모두 `shell_command_not_visible`, case 0개, 로컬 shell 제출 0개로 중단됐다. 자체 pane/server 종료·임시 디렉터리 제거·공유 daemon 보존·CLI 전후 해시 일치는 모두 true다. CLI/daemon 버전은 0.167.1이며 공유 daemon을 시작/종료하지 않았다.
- 최초 코드는 일반 `›` composer 안에서 shell 명령을 찾았고 후속은 화면 아래 20줄을 검사했다. 진단에서는 자체 command/result 표식이 화면 전체에는 있지만 아래 빈 줄 때문에 마지막 20줄 범위에서는 빠진 것을 확인했다. 최종 코드는 `screen().rstrip().splitlines()[-20:]`를 사용한다. 이 수정은 파일에 반영됐으나 후속 실행 요청/서버 복구 후 재요청이 중단돼 native 완료 보고서가 없다. 같은 fixture에 명령을 반복 제출하지 않았다.
- 2026-11-12 저장 시 최종 `codex-session-flow-current.json`은 존재하지 않고 `/tmp/wmux-codex-flow-*`도 없음을 확인했다. 위 실패 보고서의 소스 해시는 해당 실행 시점의 코드이고 최종 판독 수정본과는 다르다. [WIP 대조](codex-session-flow-wip-current.json)에 현재 소스/원본 보고서 해시와 합격 범위·미실행을 기록한다.
- 저장 전 현재 Python 3개의 Python 3.9 문법·원본/파생 JSON 4개·로컬 문서 링크 274개·기준 문서 ID 165개/참조·whitespace를 확인했다. 새 결과를 성공으로 변경하지 않았고 입력 집계는 54개/47개로 대조했다.
- Codex의 실제 shell 참여/현재 ID·실행 계보·`/new`, hooks 설치/신뢰/재적용은 미검증이다. Antigravity는 후속 계획과 기존 코드/캐시/과거 근거 확인까지이며 새 native 실행을 시작하지 않았다. 이번 local shell/provider 입력/답변 추가는 0개, 기존 누적 provider 입력/종료 답변은 54개/47개 유지다. 내부 HTTP 모델 요청 수는 측정하지 않았다. 접수 불명 전송을 재시도하지 않았다.
- 재개 시 현재 daemon/PID/endpoint를 새로 고정한 새 자체 fixture에서 수정된 판독으로 첫 shell 제출을 확인한다. 실제 child 근거가 예상과 다르면 unverified로 보존하고 근거 없이 참여를 승인하지 않는다. 이전 세 provider의 pane 38개·Claude native 12개를 다시 실행할 필요는 없다. 제품 registry/전송 담당자·Phase 1은 미착수이며 Phase 0은 진행 중이다.

## 3c76eda 이후 Codex 실제 세션 참여와 대화 전환 — 2026-11-13

사용자의 이후 작업 진행 요청으로 `3c76edacf87e4f3788980b8ca423117523408bd5`·`main...origin/main`·clean 상태에서 재개했다. 현재 CLI와 이미 실행 중인 공유 daemon은 모두 0.167.2였다. 새로 읽은 공개 socket alias/실제 socket·kernel peer PID/시작 시각/UID를 고정했고 이전 fixture 잔여물과 최종 보고서가 없음을 확인한 뒤 실행했다. 공유 daemon 시작/종료·사용자 thread 열거/구독/보관·전역 설정 변경은 하지 않았다.

- 빈 줄을 제외한 shell 판독으로 실제 명령 자식을 처음 확인했다. `/status`의 명시 ID와 자식의 `CODEX_THREAD_ID`가 같고, 실제 프로세스 부모 계보가 지정 socket의 소유 daemon에 닿았다. cwd·가입/pane/endpoint 전후 검사와 함께 확인했으며 환경 변수만으로 승인하지 않았다.
- [첫 실행](codex-session-flow-new-status-initial-current.json)은 shell 5개·native 3개를 통과한 뒤 `/new` 후 `codex_status_command_not_visible`로 unverified다. [모델/shell 없는 진단](codex-native-switch-diagnostic-current.json)에서 `/new`가 실행 위치 선택창을 열고 숫자 선택 행에도 `›`가 있음을 확인했다. 진단 당시 선택창을 입력창으로 오인했으며 `/status` 표시를 확인하지 못해 Enter는 보내지 않았다. 진단용 일회 스크립트는 `/tmp/wmux-codex-switch-diagnostic.py`였고 소스 해시는 보고서에 기록했다. 이 경로는 다른 PC에서 사용할 수 있다고 가정하지 않는다.
- 설치 바이너리의 고정 문구와 자체 화면 구조를 대조해 `Where should the new conversation run?`·선택된 `Use current Git worktree`·현재 디렉터리 유지 설명을 모두 확인한 경우에만 선택하도록 보강했다. 숫자가 붙은 선택 행을 composer로 인정하지 않는다. 이전 ID가 화면에서 사라진 실제 입력창을 확인한 다음 `/status`를 한 번 제출한다. 새로운 worktree를 만들거나 임의 사용자 pane을 조작하는 절차가 아니다.

| 최종 native 검사 | 관측 결과 |
| --- | --- |
| 세션 참여 | 실제 shell ID·daemon 계보·cwd와 명시 status 결합 일치 |
| 해제/제외 | 해제 의도 뒤 fixture 세대 2/비활성, 같은 프로세스에서 이전 요청 거절 |
| 명시 재참여 | 이전 세대 거절, 세대 3의 새 요청만 같은 native ID로 확인 |
| 실제 `/new` | 현재 Git worktree 유지, 같은 pane/PID/시작 시각에서 native ID 변경·관제와 세션 양쪽의 이전 결합 거절 |
| 변경 후 보류 | fixture 세대 4/비활성에서 요청 거절 |
| 새 대화 참여 | 세대 5·새 ID의 명시 요청만 확인 |
| 공유 daemon 보존 | 최초/명령 후/정리 후 소유 socket·PID/시작 시각과 버전 일치 |

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B spikes/participation/codex_session_flow_probe.py --project .cache/phase0-codex/proj --output docs/evidence/phase0/codex-session-flow-current.json
```

- [최종 실행](codex-session-flow-current.json)은 native 7개·shell 8개를 통과했다. 회귀 2개는 선택창의 composer 거절·해당 화면에서 status 무입력·정확한 선택 항목 확인을 검증했고, 참여 단위는 총 34개 통과했다. 소스 6개가 최종 보고서 해시와 일치한다. 제품 registry/DB·일반 사용자 참여 명령/설정 UI와 native 전송의 원자적 잠금을 검증한 것은 아니다.
- 이번 shell 전체는 첫 실행 5개+최종 8개=13개다. 진단과 이전 표시 실패 3개는 shell 0개다. 관측한 자체 UUID 7개 중 rollout이 있는 3개에서 user prompt 이벤트·assistant response item·agent message는 모두 0개였다. shell 결과는 user-role response item 13개로 기록됐다. 이 기록과 `task_complete`를 provider 입력/assistant 업무 완료로 집계하지 않는다. 누적 provider 입력/종료 답변은 54개/47개로 유지하고 내부 HTTP 모델 요청 수는 미측정이다. 결과 불명 전송을 재시도하지 않았다. [입력 집계](resume-input-ledger-current.json).
- 최종/실패/진단의 자체 pane/server 종료·임시 디렉터리 제거·CLI 해시 일치/공유 daemon 보존은 모두 true다. 보고서에 PID가 기록된 10개의 부재도 후속 확인했다. 현재 CLI 전후 SHA256은 `97bc82fd46f117cf10efb95e6ff0c81dc4784f5797bcdc2cb75093ba09e4def0`이다. 초기 미검증 보고서 3개와 WIP 대조를 덮어쓰지 않았다. [후속 대조](codex-session-flow-summary-current.json)에 원본 보고서 6개/최종 소스·입력 집계 해시·정리·자체 기록·Python 3.9 문법을 남겼다.
- 마무리 검사에서 변경 Python 3개의 Python 3.9 문법, 원본/파생·입력 집계 JSON 5개, 로컬 Markdown 링크 286개, 기준 문서 ID 165개의 정의/참조와 whitespace를 확인했다. Phase 0 종료 전이므로 `Files:` 블록은 추가하지 않았다.
- [공식 hooks 문서](https://learn.chatgpt.com/docs/hooks)의 정의별 신뢰와 [공식 app-server 문서](https://learn.chatgpt.com/docs/app-server)의 명시적 user shell 경로를 다시 확인했다. 0.167.2에서 생성한 schema의 `hooks/list`는 `currentHash`/`trustStatus`/`sourcePath` 등의 메타데이터를 제공한다. schema 생성은 실행·신뢰 완료 근거가 아니다. 진단 schema는 `/tmp/wmux-codex-schema-20261113`이며 다른 PC에는 필요 시 `codex app-server generate-json-schema --experimental --out <임시 경로>`로 다시 만든다. 기존 hooks의 포괄적 신뢰 우회로 실제 검증을 대체하지 않는다.
- 다음 범위는 Codex의 소유 hook 정의별 검토/신뢰·설정 보존·실행 중 적용/제거/재적용과 Antigravity의 모델 없는 세션 명령·실제 대화 전환이다. Claude `/resume`·제품 영속 가입/보류·native dispatch ID/멱등성·상태/논리적 업무 완료/재시작 복구와 Ghostty 사용자 확인도 남아 있다. Phase 0은 계속 진행 중이며 Phase 1에는 진입하지 않았다.

## 9ed572e 이후 Codex 요청별 hook 신뢰와 실제 적용 — 2026-11-15

사용자 요청으로 앞선 Codex 참여 검증 변경 13개를 `9ed572e` (`test: verify Codex session participation and native switch`)에 커밋했다. 원격보다 1개 앞선 clean 상태에서 hooks 후속을 시작했고 push는 요청되지 않았다. 로컬 `doc-driven-designer-v1`·공식 [hooks](https://learn.chatgpt.com/docs/hooks), [custom provider 설정](https://learn.chatgpt.com/docs/config-file/config-advanced), [인증 없는 provider](https://learn.chatgpt.com/docs/auth)를 대조했다.

이번 범위는 별도 CLI 0.167.2 stdio app-server의 프로젝트 hook 설정과 요청별 정확한 key/hash 신뢰다. 기존 신뢰 테스트 폴더에 원래 `.codex`가 없을 때만 소유 설정을 생성하고, 설치한 파일의 현재 내용이 소유 값과 같을 때만 제거한다. 실제 사용자 전역 설정은 해시로 전후 보존을 확인했다. fixture의 기존 역할/설치 중 추가 역할 hook을 구분하고 상속된 사용자 hooks는 소유 요청에서만 비활성화했다. account 인증 파일·대화 내용은 직접 읽지 않았고 key/token을 저장하지 않았다. native `/hooks` 화면 조작이나 영속 신뢰 installer를 구현한 것은 아니다.

- [메타데이터](codex-hooks-metadata-current.json) 조회는 별도 app-server에서 성공했고 공유 daemon/전역 설정을 유지했다. [초기](codex-hooks-runtime-initial-current.json), [진단](codex-hooks-runtime-diagnostic-current.json), [JSON 중첩 config](codex-hooks-runtime-nested-current.json), [로컬 shell](codex-hooks-runtime-shell-current.json)은 `owned_hook_runtime_events_missing`으로 unverified다. CLI용 dotted 키를 JSON config 키로 전달한 시도는 신뢰되지 않았고, 중첩 `hooks.state`로는 trusted가 관측됐다. 빈 thread 생성과 고정 `/usr/bin/true` 두 번만으로 SessionStart 실행을 관측하지 못했으며 해당 fixture를 다시 제출하지 않았다.
- 일반 입력 경로는 별도 프로세스의 provider를 인증 없는 소유 loopback 거절 서버로 고정했다. 실제 thread 응답의 model/provider가 고정 값인지 확인하고, 정확한 신뢰 hash의 UserPromptSubmit guard가 활성인 소유 thread에만 `WMUX_OWNED_HOOK_GATE`를 허용한다. guard는 metadata 수집이 실패해도 block JSON을 반환한다. guard의 실제 native `blocked`까지 확인하고 로컬 provider의 추론/알 수 없는 HTTP 접수는 0개여야 합격이다. 모델 목록 GET과 추론 요청을 합산해 모델 실행으로 세지 않는다.
- [guarded 중간 실행](codex-hooks-runtime-guarded-current.json)은 시나리오 11개·collector 이벤트 26개를 관측했으나 HTTP 11개의 경로를 남기지 않아 전체 unverified다. 이후 native hook 완료 상태·HTTP method/고정 route 분류를 추가했다. 서버 중단으로 실행 요청이 끝나지 않았고, 복구 시 최종 파일·임시 디렉터리·프로젝트 설정 부재와 과거 자체 PID 6개 부재를 확인했다. 최종 실행이 이미 완료됐다고 추정하지 않았다.
- 복구 후 CLI 0.167.2·공유 daemon 0.169.0의 차이로 기존 동일 버전 전제가 fixture 시작 전에 차단됐다. [전제 확인](codex-hooks-resume-preflight-current.json)에 실제 공개 응답과 소스 해시·미실행을 기록했다. 공유 TUI 참여 probe의 동일 버전 조건은 유지하고, 별도 hooks app-server에서는 공유 daemon의 endpoint/PID/시작 시각/버전 보존만 감시하도록 분리했다. 공유 daemon을 시작/종료하거나 버전을 되돌리지 않았다.

| 최종 native/config 검사 | 관측 결과 |
| --- | --- |
| 미신뢰 정의 | 기존 역할 SessionStart가 실행되지 않고 untrusted 유지 |
| 검토한 hash | 정확한 key/hash만 trusted, 실제 자식 계보·cwd·native ID 일치 |
| 실행 중 setup | 기존 역할 유지, 새 소유 hook은 검토 전 보류 |
| 신뢰 후 적용 | 같은 private app-server의 새 thread에서 기존/소유 역할 모두 실행 |
| 반복 setup | 동일 소유 group과 metadata entry가 하나씩 유지 |
| 정의 변경 | 이전 hash는 modified로 보류, 이전 설치 내역의 제거는 충돌로 보존 |
| 변경 후 재검토 | 새 hash를 검토한 요청에서만 수정된 hook 실행 |
| 제거 | 설치 중 바뀐 fixture 사용자 설정·추가 hook 유지, 소유 hook 실행 0개 |
| 재적용 대기 | 위치 변경으로 달라진 key는 새 검토 전 실행하지 않음 |
| 재적용 후 실행 | 기존/추가/소유 역할 모두 실제 실행 |
| 요청별 비활성화 | 소유 hook은 비활성, fixture 사용자 역할은 계속 실행 |

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B spikes/participation/codex_hooks_probe.py --project .cache/phase0-codex/proj --output docs/evidence/phase0/codex-hooks-runtime-current.json
```

- [최종 실행](codex-hooks-runtime-current.json)은 native/config 11개를 통과했다. 새 ephemeral thread 10개에서 native SessionStart `completed` 16개·UserPromptSubmit `blocked` 10개와 collector 기록 26개를 대조했다. 모두 소유 server PID/시작 시각의 실제 자손이며 해당 프로젝트/native ID와 일치했다. `GET /v1/models` 11개는 로컬 거절 서버의 모델 목록 조회였고 추론/알 수 없는 요청은 0개였다. 현재 route 결과로 중간 실행의 미기록 HTTP 경로를 추정하지 않는다.
- 단위 검사는 기존 34개+신규 8개=42개 통과다. 외부 thread/일반 모델·로그인·임의 shell RPC 차단, 정확한 JSON key/hash, 잘못된 source/command/hash 거절, 실제 부모 계보/cwd/프로세스 변경, symlink/짧은 로그 쓰기, 기존 프로젝트 설정 보존, metadata 실패 시에도 prompt 차단과 다른 버전 공유 daemon의 읽기 전용 감시를 검증했다.
- 최종 guarded turn 요청은 10개, 두 guarded 시도 전체는 20개다. 앞선 shell 진단의 로컬 명령 제출은 2개다. 이 수를 실제 provider 입력/답변과 구분한다. 외부 provider 입력/종료 답변 추가 0개·기존 누적 54개/47개를 유지한다. 전체 세션의 내부 HTTP 모델 요청 수는 여전히 미측정이며 이번 최종 소유 loopback 추론 요청 0개만 별도로 확인했다. 결과 불명 provider 전달을 재시도하지 않았다. [입력 집계](resume-input-ledger-current.json).
- 최종 private CLI는 0.167.2이며 바이너리 전후 SHA256은 `97bc82fd46f117cf10efb95e6ff0c81dc4784f5797bcdc2cb75093ba09e4def0`로 같다. 공유 daemon 0.169.0의 alias/실제 socket·소유 PID/시작 시각과 버전을 전후 보존했다. 각 실행의 전역 config/hooks 해시도 유지했다. 최종 자체 app-server와 HTTP 서버 종료·프로젝트 `.codex`/임시 디렉터리 제거를 확인하고, 원본들에 남은 자체 app-server PID 7개의 부재를 후속 대조했다. 사용자 pane/thread를 열거·구독·보관하지 않았다.
- [후속 대조](codex-hooks-summary-current.json)는 최종 소스 8개와 원본/중간 근거 8개·입력 집계 해시, native 상태/collector 기록·설정/서버 정리·Python 3.9 문법을 확인한다. 이전 `codex-session-flow-summary-current.json`의 ledger 해시는 당시 파일을 기록한 이력이며, 이번에 확장한 현재 ledger의 해시는 새 hooks 요약을 따른다.
- 마무리 검사에서 새 Python 4개의 Python 3.9 문법·변경 JSON 10개·기준 문서의 로컬 Markdown 링크 304개·정의 ID 165개와 모든 참조·whitespace를 확인했다. Phase 0 종료 전이므로 `Files:` 블록과 formal review를 시작하지 않았다.
- CLI `/hooks`의 실제 조작과 영속 신뢰/설치 중단 복구·이미 로드된 같은 thread의 즉시 재설정·공유 daemon 0.169.0의 hooks·Antigravity 세션 쪽 모델 없는 명령/실제 대화 전환은 남았다. 제품 registry/영속 가입·native dispatch 멱등성·상태/논리적 업무 완료/재시작 복구, Claude `/resume`, Ghostty 사용자 확인도 별도다. Phase 0 진행 중·Phase 1 미착수·Phase 0 종료 후 중단 방침을 유지한다.

## da37b16 이후 Antigravity 로컬 명령·설정 목록·대화 ID 감사 — 2026-11-16

사용자 계속 요청으로 HEAD=origin/main=`da37b16`·clean 상태에서 시작했다. 저장된 ctx의 미푸시 두 커밋 기록과 현재 Git의 차이를 확인했다. 로컬 `doc-driven-designer-v1`과 [공식 사용법](https://antigravity.google/docs/cli/using), [hooks](https://antigravity.google/docs/hooks), [statusLine](https://antigravity.google/docs/cli/statusline/)을 대조하고 기준 문서에 범위를 먼저 기록했다. Python 3.13.1·tmux 3.5a·macOS arm64와 기존 신뢰 폴더 `.cache/phase0-codex/proj`에서 자체 TUI/private tmux 서버만 사용했다. 모델 prompt·peer 전달·추가 로그인/로그아웃은 요청하지 않았다.

캐시 1.5.1은 기존 공식 archive의 SHA512와 추출 바이너리 SHA256 `5ce7fbe126eb9abdc78634332a0a1bdd428327fba37ef7d1aeba7553eec55f3f`를 새로 대조했다. 자식 환경의 `AGY_CLI_DISABLE_AUTO_UPDATE=true`와 전후 해시를 유지했다. PATH 설치본이나 전역 계정 설정을 교체하지 않았다. `--settings`로 strict 권한·알림 비활성화·statusLine만 해당 자체 세션에 적용했다. statusLine의 원본 payload를 저장하지 않고 실제 부모 계보·cwd·시작 시각·허용한 상태/CID만 수집했다. 대화 내용·계정·CSRF 값은 근거에 저장하지 않았다.

`spikes/participation/antigravity_session_command.py`는 실제 `!` 자식의 tmux/pane 결합·부모 계보를 확인한다. 현재 환경의 CID와 소유 포트/RPC trajectory를 모두 얻은 경우에만 기존 공통 결합을 사용할 수 있게 작성했다. 현재 CID가 없을 때 부모 요청/과거 hook CID로 보완하지 않는다. 두 실제 자식 모두 `ANTIGRAVITY_CONVERSATION_ID`·`ANTIGRAVITY_LS_ADDRESS`·`ANTIGRAVITY_CSRF_TOKEN`·`ANTIGRAVITY_AGENTAPI_EXE`가 없었으므로 참여 의도는 승인하지 않았다. 이 결과는 이전 모델 run_command 자식의 환경/RPC 결합 근거를 취소하거나 모델 없는 경로에 복사하는 것이 아니다.

| 최종 감사 항목 | 관측 결과 |
| --- | --- |
| 자체 `!` 자식 | 실제 pane 계보/cwd 일치. CID·연결 필드 부재로 native 결합 미검증 |
| 기존 hook | `/hooks`의 PreInvocation 목록에 기존 fixture group 표시 |
| 실행 중 setup | 파일 저장 성공, 새 group의 native 목록 반영 미검증 |
| 중복 setup | 같은 group 하나 유지 |
| 설치 후 추가 사용자 hook | 파일 보존, native 목록 반영 미검증 |
| 소유 hook 제거 | 기존/추가 사용자 hook 파일 보존, runtime 제거 미검증 |
| 재적용 | 파일 저장 성공, native 목록 반영 미검증 |
| 실제 `/clear` | 같은 pane/PID/시작 시각 유지·이전 출력 제거·statusLine의 CID 변경 |
| 새 대화의 `!` | statusLine의 새 canonical CID 확인, shell 연결 필드는 여전히 부재 |
| `/clear` 뒤 hook 목록 | 저장한 group의 목록 반영 미검증 |

최종 10개 항목 중 6개 부분 조건을 확인하고 목록 반영 4개는 미검증으로 남겼다. `status=local_interface_audited_with_limits`는 감사 종료이며 참여/installer 합격이 아니다. statusLine은 처음 빈 CID, 첫 shell 뒤 실제 CID, `/clear` 뒤 새 CID를 반환했다. 새 ID가 즉시 생길 수 있으므로 반드시 빈 값으로 전환한다고 가정하지 않는다. statusLine ID 변화는 TUI 대화 수명의 부분 근거이며 인증된 RPC 결합·가입 세대/오래된 요청 거절의 전체 검증이 아니다.

1.5.1의 native hook 화면에는 PreToolUse·PostToolUse·PreInvocation·PostInvocation·Stop 다섯 종류가 표시됐고 SessionStart는 없었다. 이는 해당 화면 관측이며 runtime 지원 여부의 단정이 아니다. 실제 hook 이벤트는 0개였다. 실행 중 파일 변경은 `/hooks`를 다시 열거나 `/clear` 후에도 목록에 반영되지 않았다. setup 파일 저장과 실제 적용을 구분하고 runtime 적용/제거/재적용을 보류한다. 기존 fixture hook을 바꾸거나 광범위한 신뢰/권한 우회로 합격시키지 않았다.

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B -m unittest discover -s spikes/antigravity -p 'test_*.py'
python3 -B spikes/participation/antigravity_session_flow_probe.py --project .cache/phase0-codex/proj --binary .cache/antigravity/agy --manifest .cache/antigravity/observed-manifest.json --archive .cache/antigravity/cli_mac_arm64-1.5.1.tar.gz --output docs/evidence/phase0/antigravity-local-interface-current.json
```

- [최종 감사](antigravity-local-interface-current.json)와 원본/중간 총 9개를 보존했다. [최초](antigravity-local-shell-initial-current.json)는 시작 화면 판독 실패로 명령 0개이며 즉시 pane 종료 확인 false를 그대로 유지한다. [shell 진단](antigravity-local-shell-diagnostic-current.json)은 실제 필드 부재, [statusLine 초기](antigravity-local-interface-initial-current.json)는 custom 표시가 bash 모드 힌트를 가려 제출 전 중단됐다. `stack_with_default=true`로 기본 표시를 보존했다.
- [stacked](antigravity-local-interface-stacked-current.json)·[메뉴 진단](antigravity-local-interface-menu-current.json)은 SessionStart를 native 목록에 있다고 가정한 판독 실패다. 메뉴 진단에는 native 메뉴 표식만 보존하고 계정 배너는 제거했다. [선택 위치](antigravity-local-interface-selection-current.json)는 재개방 시 이전 선택을 기억하는 동작을 확인했고, 현재 선택에서 PreInvocation으로 이동하는 회귀를 추가했다. [실시간 재적용](antigravity-local-interface-reload-current.json)은 저장 파일과 목록의 불일치, [clear 판독](antigravity-local-interface-clear-current.json)은 빈 CID만 예상한 판독 실패다. clear 원본의 전체 상태 기록에는 새 CID가 있으며 원본 unverified는 변경하지 않았다.
- 참여 51개(기존 42+신규 9)·Antigravity 34개, 총 85개를 통과했다. CID/연결 필드 부재의 RPC 미실행·소유 포트 정확한 대조·다른 trajectory/응답 크기 차단·부모 계보/소유 pane·기록 실패 시 prompt 차단·기존/추가 hook 보존과 충돌 거절·statusLine 계정/제목 비수집·메뉴 선택 수명을 검사했다. 기존 Antigravity Unix socket 정리 2개는 sandbox에서 차단됐고 호스트 권한의 34개 재검사에서 통과했다.
- 최종 로컬 shell 2개·모든 시도 합계 8개다. 추가 provider 입력/종료 답변은 0개이며 누적 54개/47개를 유지한다. 내부 HTTP 모델 요청 수를 측정한 집계는 아니다. 미확인 provider 전송을 재시도하지 않았다. [입력 집계](resume-input-ledger-current.json).
- 각 실행의 전후 CLI 해시/전역 settings/hooks 해시·원래 프로젝트 hook 보존을 확인했다. 최종 자체 pane/server 종료·임시 디렉터리/소유 hook 디렉터리 정리는 true다. 최초 raw의 즉시 PID 확인 false와 후속 실제 부재를 구분해 [후속 대조](antigravity-local-interface-summary-current.json)에 연결했다. 사용자 pane/대화를 열거하거나 다른 CLI daemon을 변경하지 않았다.
- 후속 대조는 최종 소스/원본 보고서/현재 ledger 해시·85개 검사·Python 3.9 문법·문서 링크/whitespace와 실제 소유 프로세스 부재를 확인한다. 이전 Codex/Claude 요약의 ledger 해시는 당시 버전의 이력이다. Phase 0은 진행 중이며 Phase 1·formal review·다중 에이전트는 시작하지 않았다. 다음은 공식 설정 reload/재시작 적용·소유 대화 resume와 현재 CID/인증된 RPC 결합 대안이다. 이번 필드 부재/목록 미반영 실증을 이유 없이 반복하지 않는다.

## bde7b24 이후 Antigravity 재시작 설정과 소유 대화 명시 재개 — 2026-11-16

사용자가 커밋·푸시 후 계속 진행하도록 요청했다. 위 로컬 명령 감사 19개 파일을 `bde7b24` (`test: audit Antigravity local session and hook reload limits`)에 커밋하고 origin/main에 푸시한 뒤 clean 상태에서 시작했다. 캐시 1.5.1의 기존 archive/바이너리 해시와 공개 `--conversation`·`--settings` 도움말을 다시 대조했다. 원래 테스트 프로젝트에는 이전 자체 `.agents`와 임시 flow 디렉터리가 없었다. [공식 CLI 명시 재개](https://antigravity.google/docs/cli/reference)·[hooks enabled 필드](https://antigravity.google/docs/hooks)의 계약을 기준 문서에 먼저 기록했다.

`spikes/participation/antigravity_restart_probe.py`는 같은 private tmux server/socket/pane ID를 유지한다. 자체 TUI가 `/exit`로 종료되고 실제 PID 부재가 확인된 뒤에만 project hooks를 편집한다. 일반 사용자 pane/대화 picker/`--continue`는 사용하지 않는다. 최초 실제 `!` 명령 뒤 statusLine으로 확인한 CID만 메모리 허용 집합에 넣고 `--conversation <CID>`으로 재개한다. 계정 인증을 직접 읽거나 복사하지 않으며 statusLine 원본 payload·계정 배너·대화 내용·CSRF 값은 저장하지 않는다.

| 검사 | 결과 |
| --- | --- |
| 최초 새 TUI | 기존/소유/guard hook이 workspace 목록에 표시 |
| 자체 shell 대화 생성 | 현재 프로세스의 실제 canonical CID 관측 |
| 명시 재개 뒤 이전 결합 | 같은 CID·pane ID여도 새 PID여서 `pane_binding_changed` 거절 |
| 자체 CID 재개 | 새 프로세스의 statusLine이 정확한 자체 CID 반환 |
| 재개한 shell | 같은 CID 유지, 연결 필드는 여전히 부재 |
| 종료 후 제거·재개 | 소유 hook은 목록에서 없어지고 기존/추가 사용자 hook 유지 |
| 종료 후 재적용·재개 | 소유 hook이 목록에 돌아오고 기존/추가 사용자 hook 유지 |

[실제 실행](antigravity-restart-current.json)은 최초 TUI 1개와 명시 재개 3개에서 native 7개를 통과했다. 네 TUI의 PID는 서로 다르며 각 `/exit` 종료를 확인했다. 모델 prompt·peer·provider 입력/답변 추가는 0개이고 로컬 shell은 2개다. 이번 자체 CID 하나만 재개했으며 다른 사용자 대화를 조회하지 않았다. `enabled:false` 파일을 저장한 재개에서도 해당 group은 목록에 남았고 explicit disabled 텍스트는 없었다. `[on/off]` 조작 안내를 비활성 상태로 간주하지 않으며 실제 runtime 차단은 미검증이다. hook runtime 이벤트는 0개였다.

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B spikes/participation/antigravity_restart_probe.py --project .cache/phase0-codex/proj --binary .cache/antigravity/agy --manifest .cache/antigravity/observed-manifest.json --archive .cache/antigravity/cli_mac_arm64-1.5.1.tar.gz --output docs/evidence/phase0/antigravity-restart-current.json
```

- 참여 검사 53개(기존 51+신규 2)가 통과했다. 재개 인자를 자체 관측 CID로 제한하고 빈 값/임의 CID/비정규 UUID를 거절하며 native 진단이 소유 workspace hook 행만 수집하는지 검사한다. 기존 Antigravity 34개는 bde7b24의 근거를 유지하며 이번 후속에서 이유 없이 다시 실행하지 않았다.
- 바이너리 SHA256은 `5ce7fbe126eb9abdc78634332a0a1bdd428327fba37ef7d1aeba7553eec55f3f`로 같고 archive SHA512·process-only update opt-out을 유지했다. 전역 settings/hooks의 전후 해시와 원래 project hook을 보존했다. 자체 TUI PID 4개/server PID 1개 종료·임시 디렉터리/소유 hook 디렉터리 정리는 true다. 후속 대조도 같은 소유 PID만 조회한다.
- [입력 집계](resume-input-ledger-current.json)는 이번 로컬 shell 2개를 별도로 기록하고 누적 확인 provider 입력/종료 답변 54개/47개를 유지한다. 내부 HTTP 모델 요청 수는 미측정이며 결과 불명 provider 전달을 재시도하지 않았다. 앞선 `antigravity-local-interface-summary-current.json` 및 Codex/Claude 요약의 ledger 해시는 각 저장 시점의 이력이다.
- [후속 대조](antigravity-restart-summary-current.json)는 소스/원본/현재 ledger·native 7개·재개 CID/서버/pane/프로세스 수명·비밀 비수집·자체 자원 부재·Python 3.9 문법·문서 링크/ID/whitespace를 확인한다. runtime 비활성/실제 hook 실행·실시간 적용·인증된 RPC·제품 참여/영속 installer와 복구는 합격 범위가 아니다. Phase 0 진행 중·Phase 1 미착수와 종료 후 중단을 유지한다. 재시작 적용/명시 재개 결과를 실시간 적용이나 일반 사용자 참여로 확대하지 않는다.

## 6b31c7d 이후 Antigravity hook runtime과 관측 hook 비활성화 — 2026-11-18

사용자 계속 요청으로 HEAD=origin/main=`6b31c7d`·clean 상태에서 시작했다. Python 3.13.1·tmux 3.5a·캐시 1.5.1의 archive SHA512/바이너리 SHA256과 기존 신뢰 fixture/임시 경로 잔여물 부재를 확인했다. [공식 hooks 계약](https://antigravity.google/docs/hooks)의 enabled 필드와 PreInvocation terminate/Stop을 기준 네 문서에 먼저 기록했다. 공유 daemon·일반 사용자 pane·대화 picker·전역 설정은 조작하지 않았다.

`spikes/participation/antigravity_hook_runtime_probe.py`는 항상 활성인 PreInvocation guard와 별도 SessionStart/Stop 관측 group을 분리한다. 정확한 guard 파일/명령·소유 pane/PID·바이너리·전역 설정 해시와 native workspace guard 목록을 확인하고, 명시 `--allow-guarded-invocations` 뒤에만 고정 진단 입력을 제출한다. guard는 수집/기록 실패에도 terminate JSON을 반환한다. 입력별 SHA256·현재 CID·실제 부모 계보/PID 시작 시각과 invocationNum=0을 기록하고, Stop의 fullyIdle=true/TERMINAL_CUSTOM_HOOK 및 그 이후 statusLine idle을 확인한 뒤 관측 역할을 다시 대조한다. 원본 prompt/payload/계정/CSRF는 저장하지 않는다.

| 시작 전 관측 group 상태 | 최종 Stop 역할 | 결과 |
| --- | --- | --- |
| 활성 | guard, existing, owned | owned 실제 실행 |
| enabled:false·later 추가 | guard, existing, later | owned 실행 부재·기존/추가 hook 실행 |
| 제거 | guard, existing, later | owned 실행 부재·기존/추가 hook 실행 |
| 재적용 | guard, existing, later, owned | owned 복귀·기존/추가 hook 실행 |

[최초 성공 실행](antigravity-hook-runtime-initial-current.json)을 보존한 뒤 로그 무결성/서버 종료 오류에도 나머지 정리·원래 hook 복원을 시도하도록 보강했다. [최종 실행](antigravity-hook-runtime-current.json)은 최종 소스로 native 4개를 통과했다. 최초 TUI와 같은 자체 CID를 명시 재개한 TUI 3개에서 고정 입력 4개를 모두 모델 호출 전에 차단했다. 최종 이벤트는 SessionStart 3개·PreInvocation 4개·Stop 13개, 총 20개다. SessionStart는 최초 guard/existing/owned 각 한 번만 관측했고, 재개 세 번에는 새 SessionStart가 없었다. 이는 이번 자체 CID 재개의 관측이며 다른 버전/재개 전체의 보장이 아니다.

- `enabled:false`의 이번 합격은 cold SessionStart/Stop 관측 group에 한정한다. 별도 guard는 항상 활성으로 유지했으며 비활성 guard의 모델 실행 차단이나 PreToolUse/PostToolUse 전체를 시험한 결과가 아니다. 이전 `[on/off]` 목록/실시간 파일 미반영 근거는 그대로 보존한다.
- hook 자식에는 환경 CID가 있고 payload CID와 같았으나 LS_ADDRESS/CSRF_TOKEN/AGENTAPI_EXE는 없었다. hook의 현재 CID/계보 관측은 인증된 RPC trajectory·참여/bridge 준비 근거를 대체하지 않는다. 모델 없는 인증된 RPC 참여·live reload·제품 installer/동시 쓰기/복구는 미검증이다.
- 참여 단위는 기존 53개+신규 8개=61개가 통과했다. 입력 hash/대상 PID·cwd·CID·종료 이유·중복/미완료 관측 거절, 비활성 판정의 종료 장벽, 최소 수집/비밀 비기록, 수집 실패의 guard 반환을 검사했다. 잘린 로그/서버 종료 timeout에도 hook 복원을 시도하는 실패 주입도 포함한다. 기존 Antigravity 34개는 `bde7b24`의 이력이며 이번에 재실행하지 않았다.
- 차단 진단 입력은 최종 4개/두 실행 전체 8개다. 새 로컬 shell·peer·provider 입력/종료 답변은 0개, 누적 확인 provider 입력/답변은 54개/47개를 유지한다. 전체 HTTP 모델 요청 수는 미측정이며, native PreInvocation terminate와 PostInvocation 부재를 HTTP 감시 결과로 표현하지 않는다. 불명 provider 입력의 자동 재전송은 없다. [입력 집계](resume-input-ledger-current.json).
- 두 실행 모두 원래 project hooks·전역 settings/hooks·바이너리를 보존했다. 각 자체 TUI PID 4개/server 1개, 총 원래 PID 10개의 부재·임시 디렉터리/소유 `.agents` 제거를 후속 대조했다. update opt-out은 자식 환경에만 적용했다.
- [후속 대조](antigravity-hook-runtime-summary-current.json)는 최종 소스/두 원본/현재 ledger 해시, native 4개·이벤트 20개·입력/CID/프로세스 수명, 비밀 비수집·설정/자원 보존·Python 3.9 문법·문서 링크/ID·whitespace를 확인한다. 초기 실행과 이전 summary의 source/ledger 해시는 각각 실행/커밋 시점의 이력으로 유지한다. Phase 0 진행 중·Phase 1 미착수·기반 완성도 우선과 Phase 0 종료 후 중단을 유지한다.

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B spikes/participation/antigravity_hook_runtime_probe.py --project .cache/phase0-codex/proj --binary .cache/antigravity/agy --manifest .cache/antigravity/observed-manifest.json --archive .cache/antigravity/cli_mac_arm64-1.5.1.tar.gz --allow-guarded-invocations --output docs/evidence/phase0/antigravity-hook-runtime-current.json
```

probe는 기존 output을 덮어쓰지 않는다. 이후 재실행이 필요하면 새 근거 파일명을 선택하며 같은 입력/불명 전송을 자동 재시도하지 않는다. 이번 최종 실행은 정리 경로를 바꾼 뒤 새 자체 TUI/대화의 독립된 실행이다.

## Antigravity 연결 대안 감사와 Claude 자체 CID 명시 재개 — 2026-11-18

사용자의 계속 요청으로 HEAD=`6b31c7d`·origin/main 일치와 직전 runtime 변경 13개를 보존한 상태에서 시작했다. Antigravity 캐시 1.5.1/archive 해시·공개 도움말·잔여 fixture 부재를 확인했다. Claude는 설치 2.1.311·바이너리 SHA256을 고정했다. sandbox auth 조회는 false/종료 1이었지만 호스트 조회는 true/종료 0이었다. 계정 키/Keychain 값을 직접 읽거나 새 로그인하지 않고 CLI 자체 인증만 사용했다.

[Antigravity 대안 감사](antigravity-connection-alternatives-current.json)는 현재 공개 root 13개/플래그, [CLI reference](https://antigravity.google/docs/cli/reference), [hooks](https://antigravity.google/docs/hooks), [Sidecars](https://antigravity.google/docs/sidecars/), [ACP](https://antigravity.google/docs/cli/acp/), [Remote Control](https://antigravity.google/docs/remote-control/) 및 기존 자체 원본을 대조했다. `!`·hooks·statusLine·discovery·명시 재개·Sidecars·ACP·Remote Control·모델-run command-child bridge의 9개 경로를 구분했다. 모델 없는 인증된 기존 TUI의 로컬 RPC 참여는 여전히 미검증이다. Sidecars 문서의 App/전역 opt-in, 새 ACP subprocess, 터널/웹 Remote Control을 기존 로컬 연결 성공으로 바꾸지 않았다. 이전 discovery 후보 부재·현재 CID 관측·모델 bootstrap bridge는 각각 당시 근거다. 도움말 부재를 모든 내부 버전의 불가능 판정으로 쓰지 않는다. 추가 native fixture/모델 입력·원격 연결/전역 설정 변경은 0회다.

이어 [공식 Claude 명시 재개](https://code.claude.com/docs/en/cli-reference)·[SessionStart source](https://code.claude.com/docs/en/hooks#sessionstart)·[shell mode](https://code.claude.com/docs/en/interactive-mode#shell-mode-with--prefix)를 기준 문서에 먼저 기록했다. `spikes/participation/claude_resume_probe.py`는 기존 신뢰 프로젝트 아래 private 임시 프로젝트와 별도 tmux 서버를 사용한다. 최초 native registry/소유 pane·실제 부모 계보로 관측한 자체 CID만 메모리 허용 집합에 넣고 로컬 shell 기록이 확인된 뒤 명시 재개한다. `--continue`·사용자 대화 picker·임의 CID·일반 prompt·peer는 사용하지 않는다. `respondToBashCommands=false`와 명시 UserPromptSubmit guard, project-only 설정 소스·MCP 제한을 유지한다.

| 검사 | 확인한 결과 |
| --- | --- |
| 최초 자체 CID | registry·소유 pane/PID/계보와 SessionStart startup의 existing/wmux/guard 일치 |
| shell-only 기록 | 실제 로컬 join 명령의 같은 결합과 자체 transcript 기록 확인 |
| 종료 후 `--resume <자체 CID>` | 같은 server/socket/pane ID·다른 TUI PID, 같은 CID·SessionStart resume 일치 |
| 이전 PID 결합 | controller/실제 shell 모두 pane_binding_changed, controller native 조회 0개 |
| 재접속 참여 | 이전 가입은 세대 2 비활성, 세대 3의 새 결합·명시 참여만 허용 |
| 재개 뒤 `/clear` | 같은 PID에서 새 CID·source=clear, 이전 native 결합 거절 |
| 원래 CID로 `/resume <ID>` | 같은 PID·최초 CID·source=resume이지만 관측한 전환 뒤 세대 4 비활성 유지 |
| 복귀 후 새 참여 | 세대 5/활성에서도 이전 세대 3 요청은 거절하고 새 결합의 명시 참여만 허용 |
| 입력/답변 집계 | UserPromptSubmit 0개·모델/미분류 assistant 0개, 합성 placeholder 별도 |

[최초 실행](claude-explicit-resume-initial-current.json)은 실제 9개를 확인한 뒤 `unexpected_assistant_records`로 unverified였다. 정확한 자체 CID 기록을 읽기 전용으로 확인하니 `/resume`이 `model=<synthetic>`, `No response requested.`, 네 종류 토큰 사용량 0·서버 web 도구 0인 로컬 assistant placeholder 하나를 추가했다. raw assistant 1개를 모델 응답으로 세던 초기 가정을 보존하고 판독기를 보강했다. 정확한 role/type/stop_reason·문구·합성 모델·API 오류 아님·사용량 0인 형식만 제외한다. 다른 모델/문구/도구 호출/토큰/오류·불명 값은 실제 모델 또는 미분류로 남겨 차단한다. 원본 unverified를 성공으로 덮어쓰지 않았다.

[최종 실행](claude-explicit-resume-current.json)은 새 자체 TUI/대화에서 최종 소스로 native 10개를 통과했다. SessionStart startup 3개/resume 6개/clear 3개이며 native 최초/재개 프로세스는 2개다. 원래 CID로 돌아와도 관측 뒤 비활성화한 fixture 가입과 이전 세대 요청은 되살리지 않는다. 이는 관측한 전환의 fixture 세대 정책이며, 관측하지 못한 짧은 전환의 원자적 감지나 제품 registry/자동 참여 구현을 입증하지 않는다.

- 참여 단위는 기존 61개+신규 6개=67개 통과다. 자체 canonical CID 허용 집합·다른 PID/source/CID의 hook 거절·중복/누락 거절·unowned ID의 transcript 조회 전 차단·자체 CID 파일의 단일성/종류/완전성·symlink 거절·최소 집계/비밀 비기록과 정확한 합성 placeholder 회귀를 포함한다. 기존 Antigravity 34개는 이전 근거이며 이번에 다시 실행하지 않았다.
- 최종 로컬 shell 7개/두 실행 전체 14개다. 정확한 합성 assistant placeholder는 각 실행 1개로 전체 2개이고 실제 모델 답변에 포함하지 않는다. 추가 확인 provider 입력/실제 모델 답변은 0개, 누적 54개/47개를 유지한다. HTTP 모델 요청 수는 미측정이며 토큰 0/합성 기록을 전체 HTTP 감시로 표현하지 않는다. 결과 불명 provider 전송을 재시도하지 않았다. [입력 집계](resume-input-ledger-current.json).
- 두 실행 모두 자체 TUI 2개/server 1개, 총 원래 PID 6개의 부재와 임시 프로젝트/서버 경로 제거, 전역/원래 프로젝트 설정·바이너리 보존을 확인한다. 최초 실패 시에도 자체 server 종료·임시 경로 정리를 수행했다. 자체 CID 네 개의 최소 transcript 집계만 대조하고 내용/계정/키/비가입 대화는 저장하지 않는다.
- [후속 대조](claude-explicit-resume-summary-current.json)는 최종 소스/두 원본/Antigravity 감사/현재 ledger 해시, native ID·PID 수명·가입 세대·실제 shell 결과·hook source, 최초와 최종 자체 CID의 합성/모델 구분, 자원/설정 보존·Python 3.9 문법·문서 링크/ID·whitespace를 확인한다. 이전 summary의 source/ledger 해시는 각 시점의 이력이다. Phase 0 진행 중·Phase 1 미착수이며 기반 완성도 우선과 Phase 0 종료 후 중단을 유지한다.

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B spikes/participation/claude_resume_probe.py --project .cache/phase0-codex/proj --output docs/evidence/phase0/claude-explicit-resume-current.json
```

probe는 기존 evidence output을 덮어쓰지 않는다. 후속 재실행에는 새 파일명을 사용하며 사용자 대화의 일반 재개/중단 복구·동시 쓰기·installer와 전체 M-02/M-17/M-18/M-19 합격으로 확대하지 않는다. 다음 독립 검증은 Codex CLI 신뢰/설치 복구와 공통 상태·dispatch/재연결·논리적 완료 계약이다.

## Codex 0.169.0의 프로젝트 신뢰 경계와 파일 게시 중단 대조 — 2026-11-18

사용자 계속 요청으로 HEAD=`6b31c7d`·origin/main 일치와 이전 미커밋 19개를 보존하고 시작했다. 설치 CLI가 0.169.0으로 바뀌어 바이너리 SHA256 `739cda86e15d30a6e2b40cf8dcbbfb988aaf48b305b27065573bb8e9fd41d002`를 고정하고 experimental JSON schema를 새로 생성했다. 현재 공유 daemon은 0.169.1이며 이 버전 차이는 private stdio probe의 동일 버전 조건이 아니다. 공유 daemon을 재시작/다운그레이드하지 않았다. [공식 hooks](https://learn.chatgpt.com/docs/hooks)·[config API](https://learn.chatgpt.com/docs/app-server)를 참고하되 실제 설치 schema/응답과 구분했다.

처음에는 명시 project `filePath`와 `expectedVersion`의 native 설정 쓰기를 조사했다. [첫 전제](codex-persisted-hooks-preflight-current.json)는 project layer/version 읽기에 성공했지만 batchWrite에서 -32600으로 거절됐다. [오류 진단](codex-persisted-hooks-preflight-diagnostic-current.json)은 `Only writes to the user config are allowed`를 확인했다. 두 실행 모두 일반 입력·thread/turn이 없고 전역 config/hooks·CLI 바이너리·공유 daemon의 alias/실제 socket·PID/시작 시각/버전을 보존했으며 자체 설정/프로세스를 정리했다. native API의 project CAS/저장을 성공으로 표시하거나 user config 쓰기로 대체하지 않았다.

후속 [초기 실행](codex-persisted-hooks-initial-current.json)은 자체 project 파일에 exact key/hash를 저장하고 config/read로 읽었으나 guard의 native metadata가 trusted가 아니어서 `persisted_guard_not_trusted`/unverified였다. 일반 입력은 0개다. 전역 신뢰·HOME/CODEX_HOME·포괄적인 trust bypass는 바꾸지 않았다. 이 경계를 기준 문서에 반영하고 최종 범위를 metadata/파일 fixture로 좁혔다. 모델 호출 전에 차단한 runtime 성공으로 표현하지 않는다.

`spikes/participation/codex_persisted_hooks_probe.py`의 [최종 실행](codex-persisted-hooks-current.json)은 자체 project state readback·정의 key/currentHash와 private 파일 게시/복구만 검증했다. metadata 조회 클라이언트는 project 경로를 고정하고 user config의 쓰기를 허용하지 않는다. `codex_hook_file_fixture.py`는 private marker block 밖의 설정/추가 text를 보존하며, 게시 전에 예상 byte snapshot을 두 번 대조하고 임시 파일을 fsync한 뒤 교체한다. 이 대조와 rename 사이에 쓰는 비협조적 외부 프로세스의 경쟁을 막는 원자적 CAS나 전원 장애 내구성을 입증한 것은 아니다. 제품 installer를 구현하지 않았다.

| 최종 metadata/파일 검사 | 결과와 한계 |
| --- | --- |
| 새 project 정의 | native metadata는 untrusted |
| exact key/hash 파일 저장 | project layer에서 읽혔지만 native trustStatus=untrusted/enabled=true 유지 |
| 새 자체 app-server | 파일 state/key/hash가 같고 native 자기 신뢰는 여전히 미승인 |
| 이미 보이는 외부 수정 | stale byte snapshot의 게시 거절·현재 내용 보존 |
| command revision 변경 | 실제 currentHash drift 확인, 기존 저장 hash와 다름 |
| 검토한 새 hash 기록 | 기존 hook 정의/설정·추가 comment 보존, native 신뢰 승인으로 승격하지 않음 |
| 게시 뒤 ack 전 종료 | prepared journal·파일 replace 후 자체 child가 exit 17, ack 없음. 새 프로세스/디스크에서 committed 확인·재게시 0개 |
| 복구 중 추가 수정 | conflict_preserved, 현재 파일을 덮어쓰거나 자동 재게시하지 않음 |

최종 8개는 metadata/파일 범위의 완료다. 저장한 `trusted_hash`·`enabled:false`는 native 승인/비활성에 반영되지 않았다. 모든 project 관측의 native trustStatus는 untrusted이고 enabled는 true였다. guard가 미신뢰인 상태에서 thread/turn·로컬 shell을 생성하지 않았다. hook 이벤트/실행 0개를 실제 이벤트 차단 성공으로 세지 않는다. native 영속 사용자 신뢰/CLI `/hooks`·runtime·제품 installer/동시 쓰기/전원 장애 복구는 미검증이다. 이전 0.167.2의 요청별 runtime 합격을 0.169.0 또는 공유 0.169.1로 옮기지 않는다.

- 참여 단위는 기존 67개+신규 8개=75개 통과다. 정확한 project 경로/version/검토 hash·guard 불변·상속 hook 상태 제한, disabled/중복/다른 project layer 거절, marker 밖 내용 보존/잘못된 marker, 게시 전 stale/준비 중 외부 변경·symlink 보존, journal의 before/after/conflict·불일치 거절·정상 ack, owner metadata 실패에도 guard block을 검사했다. 기존 Antigravity 34개는 과거 근거로 유지하며 재실행하지 않았다.
- native RPC transport를 `_request`로 분리하고 기본 method/thread/input 제한은 유지했다. config용 클라이언트는 자신의 project `config/read`와 검토한 project batchWrite 모양만 허용하며, 실제 batchWrite 지원 여부는 앞의 거절 근거를 따른다. RPC 오류 상세는 메모리에서만 분류하고 원격/계정 오류 원문을 일반 증거에 복제하지 않는다.
- 최종 private app-server 3개·게시 child 1개와 두 전제/초기 실행의 server까지 원래 PID는 총 7개다. 종료/임시 경로·project `.codex` 제거, 전역 config/hooks·바이너리·공유 daemon 보존을 후속 대조했다. native thread 목록 조회/다른 사용자 pane 조작·대화/credential 파일 직접 읽기는 없다.
- 최종 로컬 HTTP는 `GET /v1/models` 3개이며 추론/불명 경로는 0개다. 초기 metadata 실행의 GET은 1개였고 전제 2개의 HTTP 경로는 미기록이다. 전체 HTTP 모델 요청 수를 이 값으로 추정하지 않는다. 최종/전체 guarded turn·로컬 shell·provider 입력/답변 추가는 0개이고 누적 확인 provider 입력/실제 모델 답변은 54개/47개를 유지한다. 게시 child 시도는 1개이며 provider 전송이나 재시도가 아니다. [입력 집계](resume-input-ledger-current.json).
- [후속 대조](codex-persisted-hooks-summary-current.json)는 최종 소스/원본 4개/schema/현재 ledger 해시, file state와 native trust 경계·hash drift·게시 중단/재대조, PID/설정·바이너리/공유 daemon 보존·Python 3.9 문법·문서 링크/ID·whitespace를 확인한다. 이전 summary의 source/ledger hash는 각 시점의 이력이다. Phase 0 진행 중·Phase 1 미착수·기반 완성도 우선과 Phase 0 종료 후 중단을 유지한다.

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B spikes/participation/codex_persisted_hooks_probe.py --project .cache/phase0-codex/proj --output docs/evidence/phase0/codex-persisted-hooks-current.json
```

기존 output은 덮어쓰지 않는다. 검증한 user-config 제한과 project 자기 신뢰 미승인을 같은 조건으로 반복하지 않으며, native 신뢰 UX/영속 사용자 설정의 검증은 별도 범위로 남긴다. 다음 독립 항목은 공통 dispatch/idempotency·중단/재연결·상태/논리적 완료 계약이다.

2026-11-18 저장 전 해석 확인: 이번 Codex 후속의 목적은 이전에 확인하지 않은 영속 신뢰/파일 게시·중단 복구 조사였다. 현재 버전이 바뀐 사실과 큰 변경 때문에 재검증했다는 판단을 구분한다. project 신뢰 제한이 신규 회귀인지 이전부터의 제약인지 버전 간 비교 검증하지 않았다. 사용자 요청으로 이번 세 provider 후속의 코드/원본/요약/문서를 커밋·푸시하고 ctxbin에 인계하며 새 실증은 시작하지 않는다.

## 3b6a06e 이후 sender/receiver 접수 경계와 중단 복구 계약 — 2026-11-18

직전 저장 요청은 `3b6a06e`의 origin/main 푸시와 ctxbin `wmux/main` 저장·읽기 대조로 완료했다. 이후 사용자 계속 요청으로 HEAD=origin/main=`3b6a06e`·clean에서 공통 전달/복구 계약을 검증했다. 버전 변경에 따른 기존 native 검사 반복이 아니라, 아직 확인하지 않은 sender commit과 receiver 접수 사이의 경계를 대상으로 했다. 네 기준 문서에 범위를 먼저 기록하고 [새 Go fixture](../../../spikes/store/dispatch_recovery_test.go)를 기존 `spikes/store/`에 추가했다. 제품 DB/schema·dispatcher/daemon·native provider를 구현하거나 실행하지 않았다.

fixture는 실제 SQLite sender/receiver DB와 자체 loopback HTTP 서버, 별도 test-binary child를 사용한다. sender는 claim/attempt/event를 함께 commit한 뒤 최대 한 번 POST한다. receiver는 POST마다 별도 row를 저장하며 중복을 제거하지 않으므로 중복 전송은 실제 요청/접수 수에 나타난다. receiver 접수 후 응답 유실은 HTTP 연결을 닫아 재현한다. 지정된 commit 경계의 child는 `os.Exit(17)`로 종료하고 새 child로 복구한다. 이는 프로세스 중단 검사이며 전원 장애 내구성 증명이 아니다.

| 자체 계약 시나리오 | 수 | 복구 뒤 결과 |
| --- | ---: | --- |
| claim commit 전 종료 | 1 | queued·attempt 0·POST 0, pause 유지 |
| claim commit 후 전송 전 종료, 조회 없음/receipt 없음 | 2 | delivery_unknown·attempt 1·POST 0 |
| receiver commit 뒤 응답 유실, 조회 없음/정확한 receipt 조회 | 2 | 조회 없으면 unknown, 정확한 조회면 accepted; 원래 POST 각 1회 |
| 응답 확인 뒤 로컬 접수 commit 전/후 종료 | 2 | 정확한 조회 또는 기존 접수 근거로 accepted; 원래 POST 각 1회 |
| 다른 dispatch/attempt/native/epoch/payload, receipt ID 없음, 잘못된 JSON/뒤따른 JSON/HTTP 오류 | 9 | unknown 보존, 추가 POST 없음 |
| 복구 전 현재 native ID/가입 세대 변경 | 2 | receipt GET 전 보류, unknown 보존 |
| 두 실제 sender child의 같은 claim 경합 | 1 | winner 1개·attempt/POST/receiver row/접수 event 각 1개 |

모든 recovery child는 자동화 pause와 미확인 dispatching→delivery_unknown을 먼저 commit한다. 조회 capability가 있는 자체 receiver에 한해 GET하고, dispatch ID·attempt ID·native ID·가입 세대·payload hash·비어 있지 않은 receipt ID·accepted=true가 모두 결합된 근거만 접수로 기록한다. receipt 부재는 미접수 확정이 아니다. 접수 state/receipt/event는 같은 transaction으로 저장하고 원래 payload를 보존한다. 반복 복구·추가 dispatch 요청·unknown 상태의 자동화 재개에서도 POST가 늘지 않았다. acceptance를 작업 시작/논리적 완료로 바꾸지 않는다. 순수 parser 검사도 알려지지 않은 필드·뒤따른 JSON·과대 응답을 거절했다.

- [첫 실행 원본](dispatch-recovery-initial-go-test.jsonl)은 `GOPROXY=off`에서 고정 의존성 캐시가 없어 setup 실패했고 검사 실행은 0개다. 원본을 보존한 뒤 동일 go.mod/go.sum의 의존성만 준비했다. 버전은 변경하지 않았다. 관측 환경은 Go 1.27.3·darwin/arm64·modernc.org/sqlite v1.61.1·실제 SQLite 3.54.1이다.
- [일반 실행 원본](dispatch-recovery-current-go-test.jsonl)은 CGO 비활성으로 기존 driver top-level 5개와 신규 top-level 5개, subtest 18개를 통과했다. [race 실행 원본](dispatch-recovery-race-go-test.jsonl)은 신규 top-level 5개와 subtest 18개를 통과했고 DATA RACE가 없었다. helper는 부모에서 skip한다. 28/23개의 Go pass event에는 부모 검사와 subtest가 함께 있으므로 계약 사례 수로 합산하지 않는다. 두 실행은 **같은 19개 시나리오**이며 38개의 독립 시나리오가 아니다.
- 각 실행의 최종 상태는 queued 1개·delivery_unknown 14개·accepted 4개이며 전부 pause다. 실제 fixture POST/receiver row는 16개, receipt GET은 23개다. helper child 68개를 모두 Wait 회수했고, 이 중 의도한 exit 17은 18개다. 복구 자동 재전송은 0개이며 모든 테스트 임시 root와 parent는 제거됐다. race는 사용자 중단 전에 시작한 원래 세션의 exit 0과 원본 pass를 재개 후 확인했으며 다시 실행하지 않았다.
- [실행 대조](dispatch-recovery-current.json)는 실행 당시 source와 raw SHA256, scenario별 실제 요청/DB/event/receipt·child 결과를 기록한다. 긴 `t.Log`가 여러 Go JSON Output event로 나뉘므로 test별 조각을 순서대로 합친 뒤 evidence JSON을 판독했다. 초기 실패의 source hash와 앞선 provider 요약의 source/ledger hash는 각 시점의 이력으로 보존한다.
- 추가 provider 입력/실제 모델 답변은 0개이고 [입력 집계](resume-input-ledger-current.json)의 누적 54개/47개를 유지한다. 이번 POST/GET은 자체 fixture 통신이며 provider/model 입력 수가 아니다. 전체 HTTP 모델 요청 수는 미측정이다. 기존 참여 단위 75개는 `3b6a06e`의 근거를 유지하고 이번에 재실행하지 않았다.
- [후속 대조](dispatch-recovery-summary-current.json)는 최종 source/raw/현재 ledger hash, 19개 시나리오·일반/race 결과·요청/접수/정리 집계, gofmt·고정 의존성 보존·문서 링크/ID·whitespace를 확인한다. 원래 child의 종료는 Wait 결과로 대조하며 재사용될 수 있는 과거 PID를 다른 프로세스의 동일성 근거로 사용하지 않는다.

```sh
env CGO_ENABLED=0 GOCACHE=/tmp/wmux-go-build GOPROXY=off go -C spikes/store test -json -count=1 ./...
env CGO_ENABLED=1 GOCACHE=/tmp/wmux-go-build GOPROXY=off GORACE=atexit_sleep_ms=0 go -C spikes/store test -race -json -count=1 -run 'TestDispatch(Recovery|ContractHelper)|TestConcurrentDispatchChildrenOnlySendOnce|TestFixtureReceiptParser' ./...
```

실제 native provider의 receipt 조회/dispatch ID·멱등성/상태 경합·논리적 완료, 제품 registry/전송·복구 구현, 전원 장애는 미검증이다. 이 fixture의 한 번 접수를 서비스 전체의 exactly-once 보장으로 일반화하지 않는다. M-10 전체는 체크하지 않으며 Phase 0 진행 중·Phase 1 미착수·Phase 0 종료 후 중단을 유지한다. 다음 독립 항목은 응답 종료와 논리적 업무 완료, 지연/중복/역순 완료 관측과 서비스별 receipt 지원 근거다. 이번 변경은 미커밋이다.

## aee84b7 이후 완료 근거·고정 답변 자료와 관측 순서 계약 — 2026-11-20

직전 전달 복구 변경 12개는 사용자 요청으로 `aee84b7`에 커밋·origin/main 푸시했다. 이번 계속 요청은 HEAD=origin/main=`aee84b7`·clean에서 시작했다. 기존 doc-driven-designer-v1 흐름에 따라 네 기준 문서에 범위를 먼저 적고 [자체 Go fixture](../../../spikes/store/completion_contract_test.go)를 추가했다. 이전 전달 복구 19개/race·참여 단위 75개는 저장된 근거를 유지하고 다시 실행하지 않았다. 제품 schema/registry/예약/전송·native provider는 구현하거나 실행하지 않았다.

fixture는 run/native ID·가입/관측 세대·명시 완료 기준에 묶인 응답, 자체 검증된 보고 또는 자체 사용자 완료 근거, 해당 답변의 후속 idle·백그라운드/예약 0을 요구한다. 보고와 상태 관측의 답변 ID·native turn·원문 hash가 모두 같아야 한다. 단순 Stop·접수·idle·모델의 완료 문구는 보고가 아니다. fixture가 부여한 event ID와 연속 순서에서 공백은 보충 전까지 보류한다. 정확한 중복은 효과가 한 번이고 같은 ID/순서의 다른 내용은 충돌로 남긴다. 실제 native가 이 cursor나 완료 권한을 제공한다는 뜻이 아니다.

| 자체 계약 사례 | 수 | 관측 |
| --- | ---: | --- |
| 네 근거 도착 순서 전체 | 24 | 마지막 근거 전 자료 0, 중복·부분/완료 DB 재열기 뒤 자료 1 |
| 명시 사용자 완료 근거 | 1 | 자체 사용자 권한 전제와 후속 상태를 만족할 때만 생성 |
| 근거 부족/불일치·대기/실패/배경 잔존 | 29 | 응답 종료와 완료 구분, 미확인/질문/권한/working/오류/취소/끊김/예약 보류 |
| 순서/cursor 지원 없음 | 1 | 도착 순서로 native 순서를 추정하지 않고 보류 |
| 다른 task/native/가입·관측 세대/완료 기준 | 5 | event 삽입 전 거절, 옛 답변에 붙이지 않음 |
| 현재 native/가입·관측 세대 변경 | 3 | 저장된 옛 답변을 새 결합의 보고로 되살리지 않음 |
| 같은 ID/순서의 다른 내용, 완료 전/후 | 4 | 중복 재생/재열기도 충돌을 지우지 않음, 기존 자료는 고정한 채 held |
| 권한 대기 해소 뒤 보고 갱신 | 1 | 대기 해소만으로 미실행, 새 보고와 후속 상태 필요 |
| 다른 작업의 최신 답변·같은 작업의 늦은 답변 | 2 | 고정한 원문 bytes 불변, 같은 작업의 새 관측은 보류 |
| state/snapshot/material 이후 transaction 오류 | 3 | 재열기 뒤 부분 저장 0, 같은 수신 이벤트 재반영은 한 번 |

[일반 원본](completion-contract-current-go-test.jsonl)과 [race 원본](completion-contract-race-go-test.jsonl)은 각각 top-level 10개와 subtest 70개를 통과했다. 부모 검사를 포함한 Go pass event는 각 80개이고 실제 계약 사례는 **73개**다. 두 실행은 같은 사례이므로 146개 독립 사례로 합산하지 않는다. race 경고는 없었으며 이는 이 Go fixture의 검사이지 native 상태 경합 해결 증거가 아니다. 고정 go.mod/go.sum을 유지했고 일반은 CGO 비활성, race는 CGO 활성으로 실행했다. 실행 후 `go version`은 go1.27.3 darwin/arm64였다.

각 실행 최종 상태는 completed 30개·response_ready 8개·completion_pending 6개·needs_reconciliation 24개·active 1개·needs_input 2개·failed 1개·cancelled 1개다. snapshot/자료는 각각 33개이며, 이 중 30개는 완료된 자체 사례이고 3개는 뒤늦은 충돌로 자료를 보존한 채 held다. 나머지 40개는 자료가 없다. 답변 원문(한글·줄바꿈·탭)/ID/turn/hash, 보고 ID와 규칙의 대상/추가 지시를 대조했다. 자료 생성은 실제 전송·대상 재검사·provider 접수가 아니며, 전달 시 “최신 답변”으로 바꾸지 않았다.

완료 상태·snapshot·규칙 자료와 마지막 관측 event는 같은 SQLite transaction으로 저장한다. 세 실패 지점은 Go 오류를 주입해 rollback하고 DB를 닫았다가 다시 열어 부분 저장 부재를 확인했다. 같은 수신 fixture 이벤트를 재반영하고 중복 재생해도 자료가 하나였다. provider 입력을 재전송한 것이 아니며, 이번 검사는 별도 프로세스 강제 종료나 전원 장애를 시험하지 않았다. 각 실행 73개 DB의 integrity=ok와 임시 root/parent 제거를 후속 대조했다.

- [실행 대조](completion-contract-current.json)는 실행 당시 source·raw SHA256, 73개별 상태/event/snapshot/자료와 추가 검사를 보존한다. Go JSON Output 조각을 test별로 연결한 뒤 원본 fact와 대조했으며 일반/race의 임시 경로 외 관측은 같았다.
- 기존 [cron Stop](claude-cron-stop-initial-current.json)의 예약 1개, [배경 완료/재개](claude-background-resume-home.json)의 첫 Stop 배경 1개와 후속 0개, [흡수 peer](claude-permission-approval-bound-current.json)의 독립 turn 부재를 읽기 전용 문맥으로 대조했다. 과거 원본을 바꾸거나 새 native 실행/완료 adapter 재생으로 세지 않는다. 이 사실들만으로 일반 업무 완료를 판정하지 않는다.
- 이번 native provider 프로세스·모델/provider 입력·실제 전송·fixture HTTP 요청은 모두 0개다. [입력 집계](resume-input-ledger-current.json)의 누적 확인 provider 입력/실제 종료 답변은 54개/47개를 유지한다. 전체 HTTP 모델 요청 수는 미측정이며 수신 fixture 이벤트의 중복 반영을 provider 재전송으로 세지 않는다.
- [후속 대조](completion-contract-summary-current.json)는 최종 source/raw/이전 문맥/현재 ledger·문서 hash, 같은 73개/24개 순서·Go 검사 집계·고정 자료/임시 경로 정리, 고정 의존성·gofmt·문서 링크/ID·whitespace를 확인한다. 앞선 summary의 source/ledger hash는 각 저장 시점의 이력으로 보존한다.

```sh
env CGO_ENABLED=0 GOCACHE=/tmp/wmux-go-build GOPROXY=off go -C spikes/store test -json -count=1 -run '^TestCompletionContract' ./...
env CGO_ENABLED=1 GOCACHE=/tmp/wmux-go-build GOPROXY=off GORACE=atexit_sleep_ms=0 go -C spikes/store test -race -json -count=1 -run '^TestCompletionContract' ./...
```

실제 native 완료 보고/사용자 권한·순서/cursor·일반 논리적 완료·동시 상태 경합·대상 재검사/접수, 제품 registry/예약/전송, process crash/전원 장애는 이번 합격 범위 밖이다. M-07/M-10/M-31 전체를 체크하지 않으며 Phase 0 진행 중·Phase 1 미착수·Phase 0 종료 후 중단을 유지한다. 다음 독립 작업은 서비스별 receipt/dispatch ID·멱등성/완료 근거·cursor 지원 표와 IC-03/IC-15 판정이다. 이번 변경은 미커밋이다.

## 588228e 이후 서비스별 접수·완료·복구 지원 근거 감사 — 2026-11-20

사용자의 커밋·푸시 후 계속 요청으로 완료/고정 자료 11개 파일을 `588228e`에 커밋하고 origin/main에 푸시했다. HEAD=origin/main·clean에서 새 후속을 시작했다. 기존 doc-driven-designer-v1 흐름에 따라 요구사항·인계/검증 범위를 먼저 기록하고 [DESIGN 5.4절](../../DESIGN.md#54-서비스별-지원-근거와-남은-관문)에 보존된 버전별 지원 표를 작성했다. 이번 감사는 새 CLI/metadata/RPC·모델/전송이나 기존 자동 검사의 재실행을 포함하지 않는다.

[근거 대조](provider-support-current.json)는 기존 보고서 18개와 검사 소스 4개의 SHA256·선택한 원본 필드와 판정 범위를 저장한다. 보고서의 종류는 native 관측 10개, native metadata/파일 fixture 혼합 1개, 저장된 native 재생 2개, 합성 socket 1개, 같은 native 실행의 후속 대조 1개, 읽기 전용 연결 대안 감사 1개, 공통 SQLite 계약 2개다. 이 종류를 모두 새 native 성공 18개로 세지 않는다. 세 서비스의 열 가지 기능은 제한 14개·미검증 16개이며, 이 30개 셀은 테스트 개수나 진행률이 아니다.

| 서비스 | 보존한 부분 근거 | 이번에 분리한 미검증 경계 |
| --- | --- | --- |
| Codex | 0.166.0의 native queue/clientId·해당 답변/초안·별도 turn 순서; 0.167.2의 shell 결합/hook runtime; 0.169.0의 project 신뢰/파일 경계 | 최신 metadata를 새 queue 전달 성공으로 합치지 않음. queue/list는 allowlist만 있고 probe 직접 호출 근거 없음. 자동 시작 성공 보고서에 queued ID 보존/항상 nonempty 검사 없음. clientId는 재접속 receipt/중복 제거 증명 아님. |
| Claude 2.1.311 | origin.msg_id·송신 PID/session→native user UUID·parentUuid/end_turn, idle/도구 없는 busy의 초안/순서, 별도의 shell-only 명시 재개 | EOF는 접수 아님. shell 재개는 이전 peer receipt의 재접속 조회가 아님. 질문/일회 권한 중 흡수는 독립 peer 완료가 아니며 해당 waiting 전달은 계속 부적격. 합성 socket 경합은 native 원자성 판정 아님. |
| Antigravity 캐시 1.5.1 | 모델 실행의 소유 command-child bootstrap·CID/trajectory 입력/답변/초안; 별도 cold hooks와 연결 대안 감사 | 텍스트 marker/trajectory 단계는 native 구조화 dispatch ID가 아님. helper 종료 0은 접수 아님. hook/CID만으로 모델 없는 인증 RPC 결합이 되지 않음. raw unverified와 같은 실행의 후속 정리를 구분. |

이 판정은 당시 자체 fixture의 부분 성공과 `candidate`/`fixture_candidate`를 보존한다. 미검증은 기능 부재/미지원의 증거가 아니며 모든 내부 버전의 불가능을 주장하지 않는다. 반대로 현재 근거로 일반 자동 전달의 출시 자격을 확정하지 않는다. 명시한 작업의 논리적 완료 권한, 재접속 receipt 조회/멱등성, 상태 확인과 전송의 원자성, 누락을 복구하는 일관된 관측은 세 서비스 모두 별도 미검증이다. 제품 자동화·지원 범위를 축소하거나 새 운영 기본값을 확정한 결정이 아니다.

공통 SQLite 전달 복구 19개·완료 자료 73개는 자체 계약의 근거다. native receipt/중복 제거/완료 권한·cursor의 근거로 승격하지 않는다. native cursor 외에 일관된 snapshot 재동기화를 향후 검증할 수 있으며, 자체 fixture의 연속 순번을 backend 필수 API로 가정하지 않는다. 명시 사용자 완료 처리도 작업/답변 결합이 필요한 설계 후보이며 구현된 UI/권한이 아니다.

- 새 provider 프로세스·native metadata 명령·모델/provider 입력/답변·실제 전송·HTTP 요청은 모두 0개다. 전역 설정·인증/계정·기존 native 원본/검사 소스는 변경하지 않았다. [입력 집계](resume-input-ledger-current.json)의 누적 확인 입력/실제 종료 답변은 54개/47개이고 전체 HTTP 모델 요청 수는 계속 미측정이다.
- [후속 대조](provider-support-summary-current.json)는 원본 18개/source 4개와 필드 projection, 근거 종류·30개 셀 상태/버전 구분·보류 판정, 현재 ledger/문서 hash·링크/ID·whitespace를 확인한다. 과거 raw 실패·partial/unknown·앞선 summary의 source/ledger/doc hash는 당시 이력으로 유지한다.
- 문서/JSON 정리 작업이므로 새 단위/native 테스트를 만들거나 재실행하지 않았다. Codex queue/list의 allowlist/직접 호출 여부는 보존된 probe 소스의 검사이며 runtime RPC 성공/미지원 판정이 아니다.

IC-15의 지원 표는 부분 정리했지만 운영 기본값·native 미검증 관문과 IC-03 전체 기술/터미널 판정은 남았다. 다음 독립 항목은 기존 고정 schema의 광고된 경로를 기준으로 Codex 자체 queued ID 보존·재접속 receipt/일관된 snapshot 검증 가능성을 좁히는 것이다. 빈 metadata 조회를 실제 접수 복구로 표시하거나 결과 불명 입력을 다시 보내지 않는다. 이미 확인한 waiting 흡수·project 자기 신뢰 거절·hook 연결 필드 부재는 이유 없이 반복하지 않는다. M-31 전체 미체크·Phase 0 진행 중·Phase 1 미착수·Phase 0 종료 후 중단을 유지한다. 이번 감사 결과/문서/집계는 미커밋이다.

## 9f34d5b 이후 Codex queue ID·자동 소비와 보관 기록 대조 — 2026-11-20

사용자의 커밋 후 계속 요청으로 지원 표/근거/문서 8개를 `9f34d5b`에 커밋했다. 푸시는 추가하지 않았으며 origin/main보다 1개 앞선 clean에서 시작했다. 네 기준 문서에 queued ID/입력/metadata·pagination 대조와 미실행 queue의 재시작 조회 범위를 먼저 기록했다. 설치 바이너리 SHA256은 이전 0.169.0의 `739cda86e15d30a6e2b40cf8dcbbfb988aaf48b305b27065573bb8e9fd41d002`와 같았다. 저장된 schema의 config anchor 3개도 이전 진단 hash와 같았고 새 schema 생성/버전별 전체 재검사를 하지 않았다. schema 자체와 native 동작은 구분한다.

`spikes/participation/codex_queue_receipt.py`는 add 응답의 nonempty native queued ID, client ID, 원문 입력과 exact attempt/native/가입 세대/payload hash metadata를 대조한다. 목록의 모든 페이지에서 ID·내용을 재검사하고 중복/상충·cursor 누락/반복·시간 초과·범위 밖 항목을 보류한다. 명시한 thread/시도 외 요청·native queue/start/turn/steer·원래 add 재전송은 금지한다. [단위 18개](codex-queue-receipt-unit-current.json)가 통과했다. 이 pagination은 누락을 복구하는 일관된 event cursor의 증거가 아니다.

[첫 native 원본](codex-queue-receipt-current.json)은 자체 stdio app-server와 새 자체 thread, 소유 loopback 거절 provider·자식/요청의 hooks 비활성화를 사용했다. 두 add 응답의 서로 다른 native queued ID·client ID·한글/줄바꿈/탭 입력·exact metadata를 확인하고 저장했다. 그러나 `queue/start`·`turn/start` RPC를 한 번도 호출하지 않았는데 native turn/started와 turn/completed가 각각 하나 발생했다. `limit=1`의 목록은 nextCursor=null·두 번째 항목 하나만 반환했다. 첫 항목이 자동 소비돼 “미실행 두 항목 유지” 전제가 깨졌고 원본은 `queue_live_receipts_unconfirmed`/status=unverified다. native 여러 페이지/원래 계획의 새 서버 pending 대조 단계에는 진입하지 않았다. headless queue/add를 실행 없는 metadata 동작으로 취급하지 않는다.

정리는 원래 검증한 자기 queued ID 두 개만 삭제 시도했다. 첫 ID는 deleted=false, 두 번째 ID는 deleted=true였고 자기 thread archive는 성공했다. 첫 미확인 삭제 때문에 raw cleanup_complete=false를 보존했다. 자체 app-server는 Wait 회수/정상 종료했고 소유 HTTP 서버 종료·임시 프로젝트 제거·전역 config/hooks·바이너리/schema·공유 daemon의 버전/socket/PID/시작 시각 보존은 별도 true다. 이 일부 근거로 원본 정리 오류를 성공으로 덮어쓰지 않는다.

등록을 반복하지 않고 읽기 전용 probe/검사를 추가했다. [새 단위 5개](codex-queue-receipt-diagnostic-unit-current.json)는 start/resume/add/delete/archive/turn·임의 thread 읽기 차단, 제한된 history 페이지, client ID/입력 hash 불일치·중복 turn/과대 기록 거절과 비밀/원문 오류 미기록을 확인했다. [같은 보관 thread 진단](codex-queue-receipt-diagnostic-current.json)은 새 app-server에서 initialize→thread/read→thread/turns/list→thread/queue/list만 호출했다.

| 읽기 전용 관측 | 판정 |
| --- | --- |
| 같은 원래 thread ID/cwd | native metadata에서 일치 |
| 보관된 turn | interrupted 1개·userMessage 1개, 첫 add의 clientId/입력 hash 일치 |
| 원래 native queued ID | 새 history 필드에 없으며 원래 검증한 add 응답과 연결한 값이다. queued ID 영속 조회로 세지 않음 |
| 새 서버 pending 조회 | -32600 거절·원문은 hash만 저장. pending empty/미접수 여부 미확인 |
| 전체 raw status | 후속도 unverified; 단일 긍정 관측으로 전체를 합격 처리하지 않음 |

후속의 `turn_history`에는 clientId/입력 hash 일치가 저장됐지만 그 뒤 queue/list 오류가 나 최상위 요약 카운터는 미기입이다. 최신 집계는 저장된 turn별 값을 직접 대조해 이 부분 근거 하나를 기록하며 raw를 수정하지 않는다. turn은 interrupted이고 agentMessage가 없으므로 답변 종료나 일반 업무 완료로 표시하지 않는다. 이 결과는 “다시 제출해도 안전함”이나 일반 접수/멱등성·사용 중인 TUI 지원을 뜻하지 않는다.

- 두 실행의 소유 app-server PID는 각 하나로 Wait 회수/정상 종료했다. 소유 거절 endpoint의 요청은 GET /v1/models 총 3개이고 inference/unknown 경로 0개다. 후속의 새 등록/start/resume/delete/archive/turn은 0개다. 전역 설정·바이너리·공유 daemon 보존과 자기 임시 경로 부재를 대조했고, 후속 raw cleanup_complete=true와 앞선 false를 분리한다. 보관 후 pending empty는 끝내 검증하지 않았다.
- native queue 등록 시도/검증 add 응답 2개와 자동 native turn 1개는 [입력 집계](resume-input-ledger-current.json)에 별도 기록한다. 소유 거절 provider에 inference 경로가 없고 추가 외부 provider 입력/실제 모델 답변은 0개이므로 누적 54개/47개를 유지한다. 이는 inference HTTP 요청 수가 아니며 전체 HTTP 요청은 미측정이다. 불명 입력의 재제출은 0개다.
- [후속 대조](codex-queue-receipt-summary-current.json)는 두 raw/source·단위 18+5개 원본·schema hash·현재 ledger/문서, add ID/내용 결합·목록과 보관된 입력의 구분·자동 turn·정리 flag/설정 보존, Python 3.9 문법·링크/ID·whitespace를 확인한다. 이전 지원 표/DB 계약 요약의 source/ledger/doc hash는 각 커밋 시점의 이력이다. 이전 참여 75개·DB 19/73개/race는 재실행하지 않았다.

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_codex_queue_receipt.py' -v
python3 -B -m unittest discover -s spikes/participation -p 'test_codex_queue_receipt_diagnostic.py' -v
python3 -B spikes/participation/codex_queue_receipt_probe.py --project .cache/phase0-codex/proj --schema /tmp/wmux-codex-schema-p32yrj2f --output docs/evidence/phase0/codex-queue-receipt-current.json --allow-owned-queue
python3 -B spikes/participation/codex_queue_receipt_diagnostic.py --observed-report docs/evidence/phase0/codex-queue-receipt-current.json --project .cache/phase0-codex/proj --output docs/evidence/phase0/codex-queue-receipt-diagnostic-current.json
```

기존 output은 덮어쓰지 않으며 같은 pending 유지 가정으로 새 native 등록을 반복하지 않는다. 두 raw의 미검증은 유지하고, 확인한 것은 0.169.0 자체 add 응답 결합과 보관된 중단 입력의 새 서버 재관측에 한정한다. native queue 재시작 보존·queued ID 영속 복구·멱등성·일관된 관측·일반 논리적 완료·기존 TUI/초안은 남았다. M-10/M-31·IC-15 전체 미완료, Phase 0 진행 중·Phase 1 미착수·Phase 0 종료 후 중단을 유지한다. 이번 후속 변경은 미커밋이다.

## 214c7dc 이후 Codex 보관 입력의 항목별 읽기와 전송 경계 — 2026-11-20

사용자의 커밋 후 계속 요청으로 직전 queue 코드/원본/문서 18개를 `214c7dc`에 커밋했다. origin/main보다 2개 앞선 clean에서 시작했고 푸시는 추가하지 않았다. 네 문서에 항목별 읽기 계약을 먼저 기록했다. 같은 0.169.0 바이너리/저장된 schema를 사용하며 이전 queue add·자동 소비·-32600 실험은 반복하지 않았다. 새 queue/입력을 만들거나 이전 두 unverified 원본을 덮어쓰지 않았다.

저장된 ClientRequest의 queue 경로는 add/list/update/delete/reorder/start 여섯 개다. 이 요청들의 params 필드에서 자동 시작 금지·일시정지/조건 필드를 찾지 못했다. 이는 내부 또는 자유 형식 config 기능이 전혀 없다는 판정이 아니다. `thread/readState/update`의 `expectedRevision`과 ThreadReadState 설명은 읽음/안 읽음 위치 수정의 충돌 방지다. native 전송/업무 완료 CAS로 사용하지 않는다. queue/add는 실제 전송 경계이고 완료/시간/일시정지 대기는 wmux가 먼저 처리해야 한다는 기존 설계를 확인하며, 제품 실행부를 구현한 것은 아니다.

`codex_item_receipt.py`는 같은 thread/turn의 목록을 끝까지 제한적으로 순회한 뒤 유일한 userMessage의 native item ID만 별도 읽기한다. metadata의 exact thread/cwd 결합, 원래 clientId·전체 입력 hash, 목록에서 관측한 item ID·같은 turn을 대조한다. 누락된 끝 표시·반복 cursor·중복 item/client·과도한 항목·다른 결합·잘린/상이한 내용·읽기 실패/시간 초과는 보류하고 재시도/제출하지 않는다. command/MCP 출력은 자기 입력을 복구하기 위해 hydrate하지 않는다. [새 단위 18개](codex-item-receipt-unit-current.json)가 통과했다. 이전 queue 단위 23개·참여 75개·공통 DB/race는 재실행하지 않았다.

[실제 항목 원본](codex-item-receipt-current.json)은 이전에 만든 같은 자체 보관 thread와 interrupted turn만 허용했다. 새 private app-server에서 실행한 RPC는 다음 일곱 개다.

1. initialize
2. thread/read — 같은 원래 thread ID/cwd metadata
3. thread/turns/list — summary의 같은 turn 상태
4. thread/items/list — 같은 turn의 native item ID 발견
5. thread/items/read — 목록에서 확인한 자기 item ID 하나만 읽기
6. thread/turns/list — 같은 turn 상태 재표본
7. thread/read — 같은 metadata 재대조

native 페이지/항목은 각각 1개였고 목록/정확한 read의 entry SHA256이 같았다. native item ID·thread/turn/client ID·전체 한글/줄바꿈/탭 입력 hash가 원래 기록과 일치했다. before/after turn은 모두 interrupted였으며, 두 표본의 일치를 원자적 snapshot/cursor로 표현하지 않는다. 출력 지연 flag는 생략돼 native 지연 출력 경로를 통과했다고 세지 않는다. 여러 페이지/지연 내용·도구 출력 미수집의 실패 경계는 합성 단위 검사에 한정한다.

| 필드 | 이번 증거의 출처 |
| --- | --- |
| native thread/turn/item/client ID·입력 hash | 새 native 목록/정확한 item 읽기와 기존 자체 원본 대조 |
| queued ID | 원래 검증한 add 응답을 client ID로 연결한 값. 새 item에서 native queued ID를 읽은 것이 아님 |
| attempt ID·가입 세대 | 로컬 원래 시도 기록. 새 native 항목의 재관측 필드가 아님 |
| interrupted 상태 | 전후 summary 표본. 업무 완료나 새 실행 허가가 아님 |
| 읽음 revision | native readState에 존재. 전송/완료 CAS·일관된 event cursor가 아님 |

- 새 queue 등록/start/resume/turn·상태/설정 변경 RPC는 0개이고 native turn 시작 알림도 0개다. 소유 거절 provider의 GET /v1/models 1개·inference/unknown 경로 0개이며 [입력 집계](resume-input-ledger-current.json)의 추가 확인 provider 입력/실제 답변은 0개·누적 54개/47개다. 전체 HTTP 모델 요청 수는 미측정이다.
- 자체 app-server PID 하나는 Wait 회수/정상 종료됐고 소유 HTTP 서버도 종료됐다. 전역 config/hooks·바이너리/저장 schema·공유 daemon의 버전/socket/PID/시작 시각과 원래 두 보고서 hash가 보존됐다. 자기 보관 thread를 start/resume/archive하지 않았고 다른 사용자 thread/item을 조회하지 않았다.
- [후속 대조](codex-item-receipt-summary-current.json)는 실제 source/원본/새 단위 원본/저장 schema·현재 ledger/문서 hash, 실제 요청 범위·입력/항목 결합·필드 출처·상태 표본·설정/자원 보존, Python 3.9 문법·문서 링크/ID·whitespace를 확인한다. 이전 queue/지원 표 요약의 source/ledger/doc hash는 각 커밋 시점의 이력이다.

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_codex_item_receipt.py' -v
python3 -B spikes/participation/codex_item_receipt_probe.py --observed-report docs/evidence/phase0/codex-queue-receipt-current.json --diagnostic-report docs/evidence/phase0/codex-queue-receipt-diagnostic-current.json --project .cache/phase0-codex/proj --schema /tmp/wmux-codex-schema-p32yrj2f --output docs/evidence/phase0/codex-item-receipt-current.json
```

확인 범위는 이 자기 중단 입력의 항목별 재관측이다. 미접수 확정·queued ID 영속 복구/pending 보존·멱등성·일관된 snapshot·사용 중인 TUI/초안·일반 논리적 완료는 미검증이며 기존 두 unverified/정리 flag를 승격하지 않는다. M-10/M-31·IC-15 전체 미완료, Phase 0 진행 중·Phase 1 미착수·Phase 0 종료 후 중단을 유지한다. 다음 독립 항목은 Claude 자체 CID 재개 뒤 원래 peer receipt 대조 가능성으로 옮기며 같은 Codex 미실행 queue 가정의 등록은 반복하지 않는다. 이번 후속은 미커밋이다.

## Claude 자체 CID 재개 후 peer 수신 대조 — 2026-11-23

`0e0c29f`(`HEAD=origin/main`)의 clean 상태에서 시작했다. 기존 [peer 전달 실증](claude-peer-extended-home.json)의 live `origin.msg_id`·송신 PID·native user UUID와 [명시 재개 실증](claude-explicit-resume-current.json)의 shell-only 재개를 대조하고, Claude 2.1.323의 새 자체 TUI에 두 관측을 연결했다. 격리된 설정·더미 키·빈 도구 목록과 strict MCP 설정을 쓰고, 소유 loopback 서버는 지정한 peer 입력에 정해진 텍스트를 스트리밍했다. [Claude 스트리밍 형식](https://platform.claude.com/docs/en/build-with-claude/streaming).

| 실행 | 관측 |
| --- | --- |
| [샌드박스](claude-peer-resume-sandbox-current.json) | 로컬 소켓 bind가 거절됐다. CLI TUI·peer 전송·POST 0건. |
| [최초 호스트](claude-peer-resume-initial-current.json) | peer 쓰기 1건, native 수신 후보 1건. 전송 본문과 레코드의 완전 일치 검사에 실패했다. loopback POST 4건이 입력 검사에서 거절됐다. |
| [호스트 진단](claude-peer-resume-diagnostic-current.json) | 별도 CID로 peer 1건과 로컬 고정 응답 1건을 관측했다. 전송 본문은 확장된 native 레코드에 포함됐다. 답변이 수신 UUID를 직접 부모로 가정한 검사에 실패했다. |
| [최종 호스트](claude-peer-resume-current.json) | 별도 CID의 peer 1건·로컬 고정 응답 1건. 정상 종료 후 새 PID의 `SessionStart(resume)`에서 같은 CID를 확인했다. 재개 후 수신·답변 증거가 일치했고 peer 쓰기·loopback POST는 각각 0건이었다. |

최종 실행은 전송 본문 전체가 native 레코드에 포함되고 고유 표식이 한 번만 나타나는지 확인했다. 재개 전후 `origin.msg_id`·`verifiedPeerPid`·user UUID·기록된 전체 본문 SHA256이 일치했다. 고정 `end_turn` 답변은 부모 연결을 따라 해당 입력에 결합됐고 답변 UUID·메시지 ID·직접 부모 UUID·내용 해시가 재개 후 동일했다. 전체 transcript SHA256은 달랐다. socket EOF의 전송 결과는 그대로 `delivery_unknown`으로 보존하고 수신 판정은 별도 레코드에서 얻었다.

호스트 세 실행은 새 CID·새 dispatch에 각 한 번만 전송했다. 합계 peer 쓰기 3건·로컬 POST 6건·고정 응답 2건이며 실제 provider 입력/모델 응답 추가는 각각 0건이다. 누적 54/47을 유지한다. 최종 TUI 두 개는 `/exit`로 종료했고 자체 tmux 서버·peer socket 두 개·loopback 서버·임시 경로 정리와 기존 설정·바이너리 해시를 확인했다. [입력 집계](resume-input-ledger-current.json), [최종 대조](claude-peer-resume-summary-current.json).

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B -m unittest discover -s spikes/claude -p 'test_*.py'
python3 -B spikes/participation/claude_peer_resume_probe.py --project .cache/phase0-codex/proj --output docs/evidence/phase0/claude-peer-resume-current.json
```

참여 검사 126개(신규 10개)와 Claude 검사 29개가 통과했다. 검증 범위는 정상 종료 뒤 같은 자체 CID의 로컬 transcript 한 건이다. 장애 중 재개·사용자 대화 일반 복구·native 멱등성·일관된 관측 cursor·업무 완료는 미검증이며 M-10/M-31·IC-15 전체 판정은 열어 둔다. Phase 0 진행 중이며 변경은 미커밋이다.

## Antigravity 공개 ACP의 자체 CID 재개 — 2026-11-23

Claude 검증을 `abb5ace`에 커밋한 뒤 clean 상태에서 시작했다. [이전 대안 감사](antigravity-connection-alternatives-current.json)의 ACP 항목을 구체화했다. archive SHA512와 바이너리 SHA256으로 확인한 캐시 1.5.1의 `agy acp`를 사용했다. PATH 설치 1.5.4는 버전만 조회했다. 문서상 ACP는 별도 stdio 프로세스를 실행하고, `session/resume`은 이전 대화를 재생 없이 다시 연다. [Google ACP](https://antigravity.google/docs/ide/extensions/acp#sessions), [ACP v1 세션 계약](https://agentclientprotocol.com/protocol/v1/session-setup).

최초 전제 검사는 도움말이 stderr에 표시되는 경로를 놓쳐 TUI 시작 전에 중단됐다. stdout과 stderr를 함께 확인하도록 수정했고 최초 원본을 보존했다. [미검증 원본](antigravity-acp-resume-preflight-current.json).

별도 tmux의 자체 TUI에서 로컬 `printf` 한 번으로 CID를 만든 뒤, idle statusLine을 pane/PID 시작 시각/현재 workspace에 결합했다. 같은 cwd의 다른 PID에서 ACP v1 `initialize`의 resume/load 광고를 확인하고, 그 CID로 `session/resume`을 한 번 요청했다. 응답이 같은 CID와 모델 설정 항목을 반환했다. 원래 TUI는 요청 전후 같은 PID/CID와 idle을 보였고 후속 statusLine의 시각이 새로 갱신됐다. ACP 알림 및 프롬프트 제출은 0건이었다. [최종 원본](antigravity-acp-resume-current.json).

캐시 1.5.1에서 원래 TUI가 열려 있을 때 별도 ACP 클라이언트로 자체 대화를 재개할 수 있었다. 실시간 상태나 초안의 공유, 원래 TUI에 대한 인증된 연결, 전달·완료는 확인 범위에 포함되지 않는다. ACP는 대화 재개 후보이며 기존 TUI의 자동 전달 자격은 보류한다. 모델 입력/실제 답변 추가는 0/0이고 누적 54/47이다. 내부 HTTP 모델 요청은 미측정이다. [입력 집계](resume-input-ledger-current.json).

```sh
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
python3 -B spikes/participation/antigravity_acp_resume_probe.py --project .cache/phase0-codex/proj --binary .cache/antigravity/agy --manifest .cache/antigravity/observed-manifest.json --archive .cache/antigravity/cli_mac_arm64-1.5.1.tar.gz --output docs/evidence/phase0/antigravity-acp-resume-current.json
```

참여 검사 132개(신규 6개)와 기존 Antigravity 검사 34개가 통과했다. 후자의 샌드박스 첫 실행은 로컬 소켓 bind 제한으로 두 하위 검사가 실패해 호스트에서 다시 실행했다. 자체 ACP 자식 1개는 종료 코드 0으로 회수했고 TUI의 `/exit`, tmux 서버 종료, 임시 경로 제거, 기존 설정과 바이너리 해시를 대조했다. M-02/M-18/M-31과 IC-15 전체 판정은 열어 둔다. Antigravity 후속 변경은 미커밋이며 Phase 0은 진행 중이다. [실행 및 정리 대조](antigravity-acp-resume-summary-current.json).

## 연결 중단 뒤 관측 재동기화 — 2026-11-23

Antigravity ACP 검증을 `18af5bd`에 커밋한 뒤 clean에서 시작했다. `spikes/store/observation_recovery_test.go`는 자체 SQLite WAL과 기존 완료 판정기를 사용한다. 스냅샷과 이후 범위 읽기마다 작업 결합·기준 순번·그 순번까지의 레코드를 같은 읽기 트랜잭션에 고정한다. 앞서 관측한 이벤트와 복구 중 얻은 이벤트가 저장된 같은 ID·순번·내용을 가지는지 대조한다.

| 시나리오 | 관측 |
| --- | --- |
| 연결 중 놓친 완료 보고와 중간 쓰기 | 읽기 중 쓰기가 성공해도 첫 스냅샷은 순번 1, 후속 범위는 순번 3을 유지했다. 이미 수신한 순번 4까지 다시 읽어 완료 보고와 답변 원문을 복구했다. 역순 및 동일 중복을 더해도 결과는 같았다. |
| 쓰기 실패 | 이벤트와 기준 순번을 갱신한 뒤 commit 전 오류를 넣었다. 다른 읽기 및 DB 재열기에서 두 값 모두 이전 상태로 확인됐다. |
| 남은 순번에 비해 레코드 부족 | 서로 다른 연결에서 순번 2의 레코드를 삭제했다. 진행 중 읽기는 기존 레코드를 보존했고 이후 읽기는 같은 순번 4에서 3건만 관측해 보류했다. |
| 놓친 대기·배경 상태 | 권한 대기가 남으면 조치 필요, 다시 idle이거나 배경이 종료됐어도 기존 보고는 보류했다. 새 완료 보고와 그 뒤의 idle·배경/예약 0에서 원래 답변 연결을 다시 확인했다. |
| 식별자 및 순서 충돌 | 다른 작업/native ID/가입·관측 세대, 누락·중복·불일치, 확인한 이벤트보다 뒤처진 읽기, 신뢰되지 않은 보고는 완료와 복구 순번을 내보내지 않았다. |

```sh
# From spikes/store
CGO_ENABLED=0 go test -json -count=1 -run '^TestObservationRecovery' .
CGO_ENABLED=1 go test -race -json -count=1 -run '^TestObservationRecovery' .
CGO_ENABLED=0 go test -count=1 -run '^TestCompletionContract' .
```

일반 및 race에서 각각 같은 독립 사례 28개가 통과했다. 하위 검사를 묶는 상위 검사 2개를 포함한 Go pass는 각 30개다. 기존 완료 계약도 일반 실행에서 통과했다. 외부 요청과 새 provider 입력/답변은 0/0이고 누적은 54/47이다. [일반 실행](observation-recovery-go-test.jsonl), [race 실행](observation-recovery-race-go-test.jsonl), [결과 대조](observation-recovery-current.json).

Codex는 보관 항목 재관측과 메모리 알림 위치, Claude는 자체 transcript의 일부 레코드 재대조, Antigravity는 별도 ACP의 대화 재개까지가 현재 관측이다. 세 경로에서 연결 중간의 전이 전체를 입증할 native 재생 기준은 아직 확인되지 않았다. 이번 실증은 SQLite가 제공한 일관된 범위를 전제로 하며 제품 상태 저장·실제 전송을 실행하지 않았다. M-07/M-23/M-24/M-31과 IC-03/IC-15는 열어 둔다. 후속 변경은 미커밋이며 Phase 0은 진행 중이다. [서비스별 근거](../../DESIGN.md#57-연결-중단-뒤-관측-재동기화-실증).

## 연속 관측이 불명일 때 사용자 완료 확인 — 2026-11-23

관측 재동기화를 `2919ccb`에 커밋한 뒤 clean에서 시작했다. `spikes/store/manual_completion_test.go`의 자체 SQLite에서 관제탑이 부여한 사용자 권한과 현재 화면 버전을 확인하는 경로를 만들었다. 요청에는 작업·native 대화·가입/관측 세대·완료 기준·답변 ID/turn/해시가 들어가고, 주체는 테스트의 사용자 입력 경로에서 따로 전달한다. 권한과 답변 선택 검증 및 저장을 같은 쓰기 트랜잭션에서 직렬화했다.

| 검증 | 결과 |
| --- | --- |
| 답변 선택과 주체 | 다른 관제탑/사용자, provider 출력과 인용문, 다른 작업·세대·답변을 거절했다. 오래된 화면은 현재 값이 다시 같아진 뒤에도 사용할 수 없었고 기존 확인을 다시 읽을 때도 현재 권한을 확인했다. |
| 현재 상태 | `unknown`·`disconnected`의 답변을 확인해도 그 관측값과 배경/예약 불명이 유지됐다. 알려진 권한/질문 대기, 실행·실패·취소, 배경 또는 예약 작업이 있으면 저장을 보류했다. |
| 저장과 재조회 | 답변 원문·해시·대상·주체를 고정했다. 같은 요청 ID를 다른 내용에 쓸 수 없었고, 정확한 재조회는 재열기와 새 답변 저장 뒤에도 기존 원문을 반환했다. 두 연결의 동시 확인은 한 건만 저장했고 commit 전 오류는 재열기 뒤 기록 0건이었다. |
| 완료 조건부 전달 | 사용자 확인이 있고 같은 답변에 결합한 합성 완료 보고까지 제공했지만 연속 관측이 없으면 기존 판정은 `needs_reconciliation`이었다. 자동 완료 snapshot 및 전달 자료는 각각 0건이었다. |

```sh
# From spikes/store
CGO_ENABLED=0 go test -json -count=1 -run '^TestManualCompletion' .
CGO_ENABLED=1 go test -race -json -count=1 -run '^TestManualCompletion' .
CGO_ENABLED=0 go test -count=20 -run '^TestManualCompletionCompetingConfirmations$' .
CGO_ENABLED=0 go test -count=1 -run '^Test(CompletionContract|ObservationRecovery)' .
```

일반/race에서 같은 33개 사례가 통과했다. 각 실행의 상위 8개와 하위 28개의 Go pass는 36개이며, 독립 사례는 확인 저장 8개와 저장 0건 25개다. 마지막 동시 기록을 별도 20회 반복했고 이전 완료/재동기화 회귀도 통과했다. 새 provider 입력·답변·실제 전송은 0건이며 누적 54/47이다. 제품의 실제 권한 연결·사용자 화면·자동 전송 자격은 미검증이다. Phase 0 진행 중이며 이번 후속은 미커밋이다. [일반 실행](manual-completion-go-test.jsonl), [race 실행](manual-completion-race-go-test.jsonl), [결과 대조](manual-completion-current.json).

## 서비스별 운영 기본값과 출시 보류 — 2026-11-23

`2919ccb` 위의 작업 트리에서 저장된 native 기록·자체 SQLite 실증·터미널 증거를 대조했다. 사용자 완료 확인 원본과 당시 해시를 보존했다. 세 서비스의 현재 기본값은 **기존 TUI 자동 전달 보류**다. UI 설계에는 확인한 범위의 관측과 원래 CLI에서 직접 확인하는 경로를 둔다. [운영 표](../../DESIGN.md#58-서비스별-운영-기본값).

- **Codex** 0.166.0의 기존 CLI 대기열·초안 결과와 0.169.0 자체 headless의 자동 소비·보관 입력 읽기를 구분했다. 예약이 아직 대기 중이면 wmux에서 보관하며 `queue/add` 시점부터 실제 제출로 판단한다. [기존 CLI](codex-shared-home.json), [자동 소비](codex-queue-receipt-current.json), [항목 읽기](codex-item-receipt-current.json).
- **Claude Code** 2.1.311의 제한된 전달·초안 결과와 2.1.323의 같은 CID 재개 후 자체 레코드 확인을 구분했다. 질문·권한 대기의 흡수, 최종 상태 확인 후 경합과 EOF/시간 초과에 대한 보류를 운영 기본값에 연결했다. [기존 peer](claude-peer-extended-home.json), [경합](claude-peer-write-races-current.json), [재개](claude-peer-resume-current.json).
- **Antigravity** 캐시 1.5.1의 모델 실행 명령 자식과 별도 ACP 재개를 각각 기록했다. 모델 목록·ACP·hook/statusLine은 실행 중 TUI의 인증 결합에 필요한 증거를 제공하지 않았다. 원래 native 통합의 미검증·정리 실패와 후속 정리 증거를 보존했다. [native 통합](antigravity-native-integration-current.json), [ACP](antigravity-acp-resume-current.json), [인증 인터페이스](antigravity-auth-interface-current.json).

인증 실패를 일괄 보내지 않음으로 표시하던 문구를 정정했다. 쓰기 이후 접수를 확인하지 못한 경우 결과 불명으로 남겨 재로그인·재개 뒤에도 자동 재전송하지 않는다. 재시작은 일시정지로 시작하고 관측 누락이나 대기 시 새 자동 제출을 보류한다. 사용자 확인은 원문을 보존하며 명시 완료나 순서 근거가 부족한 완료 조건부 규칙은 보류한다. [중단 복구](dispatch-recovery-current.json), [관측 복구](observation-recovery-current.json), [사용자 확인](manual-completion-current.json).

이 대조의 새 CLI 실행·provider 입력/응답·전송은 0건이며 누적 입력/응답 54/47을 유지했다. Ghostty의 이전 사용자 확인과 수정본의 조합 중 표시·복사/스크롤 미검증을 구분했다. 자동 전달을 출시로 승격한 서비스는 0개다. IC-15의 실제 지원 버전·터미널 조합 통합 검증과 IC-03을 열어 둔다. Phase 0은 진행 중이다. [출처 해시와 판정](provider-operating-defaults-current.json).

## 관제 대화 스크롤과 tmux 복사 — 2026-11-23

`2919ccb` 위의 미커밋 변경을 보존하고 M-13을 이어갔다. 기존 화면은 마지막 몇 항목을 선택한 뒤 위에서부터 잘라, 긴 미리보기의 말미가 최신 화면에서 빠졌다. [수정 전 회귀](tui-history-initial-go-test.jsonl)가 이를 재현했다. 화면에 줄바꿈한 행을 기준으로 표시해 최신 기록의 끝이 보이게 했다. 과거를 읽는 중에는 화면 첫 행의 항목과 원문 바이트 위치를 저장하며 새 상태·폭 변경·F3 왕복 뒤에도 그 위치를 유지한다.

Go TUI 상위 테스트 18개와 하위 사례 25개가 일반 및 race에서 각각 통과했다. 이전 읽는 위치의 갱신·재줄바꿈 및 목록 복귀 회귀도 함께 확인했다. vet/build 후 `bin/wmux-tui`를 갱신했다. [일반 실행](tui-history-go-test.jsonl), [race 실행](tui-history-race-go-test.jsonl).

별도 tmux 3.5a 서버의 데모에서 60줄 합성 미리보기를 표시했다. 최신 말미, `PgUp`의 이전 행, 한글 선택 복사, 다음 상태 추가 뒤 화면 유지, 110×36에서 80×26으로 변경하고 F3를 왕복한 뒤 같은 행과 커서 확인, `PgDn` 뒤 최신 기록과 미제출 초안 보존의 6개를 확인했다. emacs copy-mode에서 선택한 한글 텍스트 25바이트와 tmux 로컬 버퍼가 일치했다. 최초 tmux 실행에서는 검색으로 복사 위치를 잡았지만 버퍼의 해시가 선택하려던 텍스트와 달랐다. 다음에는 화면에 보이는 행과 열을 직접 대조했다. [최초 tmux 실행](tui-history-tmux-initial-current.json), [최종 tmux 실행](tui-history-tmux-current.json).

```sh
cd spikes/tui
go test -json -count=1 ./...
go test -race -json -count=1 ./...
go vet ./...
go build -o ../../bin/wmux-tui .
cd ../..
python3 -B spikes/tmux/tui_history_probe.py --binary bin/wmux-tui --output docs/evidence/phase0/tui-history-tmux-current.json
```

최종 데모와 tmux 서버 종료·임시 경로 제거를 확인했다. 외부 provider 입력/응답은 0/0이며 누적 54/47이다. Ghostty의 실제 IME 조합 중 표시·OS 클립보드·마우스 조작은 별도로 남겼다. M-13/M-15·IC-03 전체 판정은 미체크이며 이번 변경은 미커밋이다. [결과 대조](tui-history-current.json).

## Ghostty 클립보드와 tmux OSC 52 — 2026-11-24

macOS 15.6.1의 Ghostty 1.4.0에서 자체 창과 tmux 3.5a 서버를 연결했다. 클라이언트의 `xterm-ghostty` 및 clipboard 기능을 확인했고, 합성 한글을 사용한 `set-buffer -w`는 종료 코드 0을 반환했다. 일반 클립보드 변경 카운터가 움직였지만 합성 텍스트를 관측하지 못했다. 이 테스트는 합성 텍스트가 그대로 남아 있을 때만 원래 내용을 복원하도록 했으므로 복원을 수행하거나 확인하지 못했다. 이후 읽기 검사에서도 테스트 표식은 발견되지 않았다. 테스트 프로세스와 임시 경로를 정리했다. [실제 Ghostty 결과](ghostty-clipboard-current.json).

후속 실행은 같은 Ghostty terminfo를 격리 PTY의 tmux 클라이언트에 적용했다. 수신한 OSC 52의 대상 선택자는 빈 문자열이었다. Base64를 풀어 얻은 33바이트는 원래 한글 입력과 일치했고 tmux의 로컬 버퍼도 일치했다. 첫 실행에서도 바이트가 일치했지만 attached client 종료 대기가 시간 초과됐다. PTY의 파일 디스크립터를 닫는 순서를 바꾸고 종료 대기를 보강한 뒤 재실행해 자체 프로세스와 임시 경로가 제거됐음을 확인했다. 이 실행 중에는 macOS 클립보드에 접근하지 않았다. [초기 PTY 실행](tmux-clipboard-wire-initial-current.json), [최종 PTY 실행](tmux-clipboard-wire-current.json).

```sh
python3 -B spikes/tmux/tmux_clipboard_wire_probe.py \
  --terminfo /Applications/Ghostty.app/Contents/Resources/terminfo \
  --output /tmp/wmux-clipboard-wire-check.json
```

tmux의 기존 단위 검사 9개를 통과했다. 자체 입력 자동화와 화면 캡처 권한이 없어 실제 한글 조합을 재현하지 않았다. M-13의 조합 중 표시와 M-15의 macOS 일반 클립보드 전달은 미확인이다. 외부 provider 입력/응답은 0/0이며 누적 54/47이다. Phase 0 진행 중과 Phase 1 미착수를 유지한다.

## tmux 마우스 드래그 복사와 휠 — 2026-11-24

`cf17499`에서 기존 데모를 별도 tmux 3.5a 서버로 실행했다. `mouse on`을 켠 자체 110×36 PTY에 SGR 누름·이동·뗌과 휠 입력을 보냈다. 시스템 복사 연동과 외부 복사 명령을 끈 상태에서 테스트했다.

- 드래그하면 tmux copy-mode에 진입했고, 버튼을 떼면 모드가 닫혔다. 드래그 전 확인한 테스트 버퍼가 선택한 한글 25바이트로 바뀌었다. 기존 키보드 복사와 해시가 같았으며 읽던 행·초안·커서 좌표가 유지됐다.
- 휠 위는 tmux copy-mode를 열었고 스크롤 오프셋은 0이었다. 휠 아래로 복귀한 뒤 TUI 대화 페이지·초안·커서와 복사 버퍼가 유지됐다. TUI 페이지 이동의 관측은 `PgUp`/`PgDn`에 해당한다.

기존 키보드와 화면 검증 6개를 포함한 8개가 통과했고 테스트 프로세스와 임시 경로를 정리했다. 실제 Ghostty 창의 물리 마우스·IME·macOS 일반 클립보드는 이번 실행의 판정 범위에서 미확인으로 남는다. 외부 provider 입력/응답은 0/0이며 누적 54/47이다. [원본](tui-history-mouse-current.json).

2026-11-25 같은 소스에서 `--mouse` 없이 실행한 기존 화면·키보드 검증 6개와 tmux 단위 검사 9개도 통과했다.

```sh
python3 -B spikes/tmux/tui_history_probe.py --binary bin/wmux-tui --mouse \
  --output /tmp/wmux-tui-history-mouse.json
```

## Ghostty 클립보드 타입과 AppKit 변경 카운터 — 2026-11-25

Ghostty 1.4.0의 공개 소스에서 OSC 52의 빈 선택자는 `c`가 되고 `c`는 표준 클립보드로 전달된다. Base64 디코딩 본문은 `text/plain`으로 넘기며 macOS는 이를 `.string`에 매핑한다. 허용된 쓰기의 AppKit 호출 순서는 `declareTypes`, `setData`다. 11월 24일의 빈 선택자와 `.string` 읽기는 이 소스의 동작과 일치한다. [OSC 파서](https://github.com/ghostty-org/ghostty/blob/83fb95624b0439ee660c2679b43b38c8b63769cd/src/terminal/osc/parsers/clipboard_operation.zig#L24-L31), [선택자 전달](https://github.com/ghostty-org/ghostty/blob/83fb95624b0439ee660c2679b43b38c8b63769cd/src/termio/stream_handler.zig#L968-L977), [쓰기 본문](https://github.com/ghostty-org/ghostty/blob/83fb95624b0439ee660c2679b43b38c8b63769cd/src/Surface.zig#L2109-L2136), [macOS 타입 매핑](https://github.com/ghostty-org/ghostty/blob/83fb95624b0439ee660c2679b43b38c8b63769cd/macos/Sources/Helpers/Extensions/NSPasteboard%2BExtension.swift#L5-L15), [AppKit 쓰기](https://github.com/ghostty-org/ghostty/blob/83fb95624b0439ee660c2679b43b38c8b63769cd/macos/Sources/Ghostty/Ghostty.App.swift#L459-L471).

macOS 15.6.1 호스트의 고유 이름 테스트용 클립보드에 합성 초기 텍스트를 넣은 뒤 같은 AppKit 호출 순서를 실행했다. `.string` 타입을 선언하니 변경 카운터가 움직였고 읽을 텍스트는 없었다. `setData`가 성공한 뒤 추가 카운터 변경 없이 raw 데이터와 문자열의 UTF-8이 각각 합성 원문 33바이트와 일치했다. 검사 종료 때 테스트용 클립보드를 해제했다. 초기 sandbox 실행은 테스트용 클립보드의 초기 쓰기에서 실패했고 호스트 실행은 통과했다. [호스트 결과](ghostty-pasteboard-lifecycle-current.json).

이 결과로 변경 카운터만 움직인 경우를 재현했다. 이전 실제 Ghostty 시험에서 카운터가 움직인 원인과 원래 내용의 복원 여부는 미확인이다. 앱을 열거나 일반 클립보드에 접근한 횟수와 provider 입력·응답은 이번 실행에서 모두 0이다. M-13/M-15의 실제 Ghostty 관측은 계속 추적한다.

```sh
wmux_probe_dir=$(mktemp -d /tmp/wmux-pasteboard-XXXXXX)
swiftc -warnings-as-errors -module-cache-path "$wmux_probe_dir/modules" \
  spikes/tmux/ghostty_pasteboard_probe.swift -o "$wmux_probe_dir/probe"
"$wmux_probe_dir/probe"
```

## Ghostty의 OSC 52 요청 수신과 쓰기 거부 — 2026-11-25

macOS 15.6.1에서 클립보드 읽기·쓰기를 모두 거부하도록 설정한 Ghostty 1.4.0의 자체 창을 별도 tmux 3.5a에 연결했다. 붙은 `xterm-ghostty` 클라이언트가 자체 Ghostty 자식이며 클립보드 기능이 광고됨을 확인했다. 테스트 pane의 합성 한글을 선택하고 Ghostty 프로세스의 stderr에서 OSC 52 쓰기 거부 이벤트만 집계했다. Ghostty의 쓰기 함수는 정책을 먼저 확인하고 거부 시 Base64 디코딩 전에 반환한다. [Ghostty 쓰기 정책 구현](https://github.com/ghostty-org/ghostty/blob/v1.4.0/src/Surface.zig#L2109-L2133).

| tmux 조작 | `set-clipboard` | 로컬 버퍼 33바이트 일치 | Ghostty의 새 거부 이벤트 |
| --- | --- | --- | --- |
| copy-mode 선택 복사 | `off` | 예 | 0 |
| copy-mode 선택 복사 | `external` | 예 | 1 |
| `set-buffer` | `off` | 예 | 0 |
| 대상 클라이언트에 `set-buffer -w` | `off` | 예 | 1 |

tmux는 copy-mode에서 `set-clipboard`를 검사한다. 명시적으로 `-w`와 클라이언트 대상을 준 `set-buffer`는 `off`에서도 OSC 52를 요청했다. 로컬 버퍼만 필요할 때는 `-w`를 생략할 수 있다. [tmux copy-mode](https://github.com/tmux/tmux/blob/3.5a/window-copy.c#L4481-L4496), [tmux set-buffer](https://github.com/tmux/tmux/blob/3.5a/cmd-set-buffer.c#L114-L126).

네 경우 모두 기대 결과와 일치했고 tmux 단위 검사 9개도 통과했다. 자체 Ghostty·tmux 프로세스와 임시 경로 제거를 확인했다. 이번 실행에서 일반 클립보드를 읽거나 수정하지 않았다. M-15의 실제 일반 클립보드 원문 확인과 M-13의 실제 IME 조합 중 표시는 미확인이다. 외부 provider 입력·응답은 0/0이며 누적 54/47이다. [원본](ghostty-clipboard-policy-current.json).

```sh
python3 -B spikes/tmux/ghostty_clipboard_policy_probe.py \
  --ghostty /Applications/Ghostty.app/Contents/MacOS/ghostty \
  --output /tmp/wmux-ghostty-clipboard-policy.json
```

## 관제탑 왕복과 편집 상태 — 2026-11-25

`5b48bf0`의 TUI 데모 바이너리를 별도 tmux 3.5a 서버의 `auth`, `research` session에 각각 실행했다. 서로 다른 60줄의 합성 기록과 한글 두 줄 초안을 준비한 뒤 기존 팝업으로 탑을 골랐다. 별도 검증 키로 두 PTY client의 현재 pane을 확인했고, 실제 PTY 입력이 현재 탑 초안의 커서 위치에 들어가는지 비교했다.

- 팝업을 취소한 뒤 `auth`의 초안·편집 위치와 읽던 행이 유지됐다.
- `research`로 이동해 넣은 수정은 `research`의 초안에 반영됐다. `auth`로 돌아온 뒤 넣은 수정은 `auth`의 초안에 반영됐고 `research`의 읽던 위치와 목록 포커스가 유지됐다. 다른 client는 `auth`에 남았다.
- `research`를 떠나 있는 동안 8초 상태 갱신이 한 번 발생했고 그 뒤 창을 110×36에서 80×26으로 줄였다. 돌아와 같은 기록 행과 한글 초안을 확인했다. 목록 포커스를 입력창으로 돌리니 원래 편집 위치에 커서가 있었다.
- 팝업을 열어 둔 채 `research`의 데모를 같은 pane에서 재시작했다. 기존 PID에 묶인 선택은 `target_replaced`로 거절됐다. 두 client는 `auth`에 남았고 `auth`의 편집 상태도 유지됐다. 새 `research` 데모는 이전 초안·기록이 없는 상태에서 시작했다.

최종 여섯 관측과 기존 tmux 화면·마우스 회귀 8개, tmux 단위 검사 9개가 통과했다. 자체 서버·데모·클라이언트 PID와 임시 경로가 정리됐다. 외부 provider 입력·응답은 0/0이며 누적 54/47이다. 제품의 탑별 저장 수명과 실제 IME, 전역 키 설치는 열어 둔다. [원본](tui-tower-drafts-current.json).

```sh
python3 -B spikes/tmux/tower_draft_probe.py --binary bin/wmux-tui \
  --output /tmp/wmux-tower-drafts.json
```

## tmux 팝업 호출 키와 기존 바인딩 — 2026-11-25

tmux 3.5a에서 `list-keys -T prefix KEY`로 한 슬롯씩 확인했다. 기존 항목이 있으면 점유 상태, 지정한 키의 `unknown key`만 빈 상태로 분류했다. 잘못된 키, 존재하지 않는 테이블 또는 서버에 대한 응답은 조회 불가로 분류했다. 기본 `p`와 `M-p`는 이전 창 이동에 사용된다. [tmux 키 조회 구현](https://github.com/tmux/tmux/blob/3.5a/cmd-list-keys.c#L151-L163), [없는 키 응답](https://github.com/tmux/tmux/blob/3.5a/cmd-list-keys.c#L295-L300), [기본 바인딩](https://github.com/tmux/tmux/blob/3.5a/key-bindings.c#L371-L401).

현재 pane과 서버 PID를 확인한 뒤 실제 세션에서 읽기 전용으로 조회했다. 현재 prefix는 `C-b`, 보조 prefix는 `C-a`였다. `prefix` 테이블에서 `p`·`M-p`·`P`는 점유됐고 `F12`는 비어 있었다. 기존 바인딩의 명령 본문은 수집 결과에 포함하지 않았다.

별도 tmux 서버에서는 같은 `F12`의 `root` 점유와 `prefix` 여유를 구별했다. `prefix`에 바인딩이 생긴 뒤 재조회하면 점유로 판정했다. 테스트에서 다시 슬롯을 비운 뒤 `C-a`와 F12의 터미널 입력으로 실제 팝업을 열고 취소했다. `C-a` 뒤 `p`로 이전 창을 열었고 `prefix p`와 `root F12` 원래 항목의 일치를 확인했다.

초기 실행은 종료한 서버의 소켓 경로가 남아 실패했다. 최종 실행에서는 서버 PID 종료를 확인한 뒤 남아 있는 소켓과 처음부터 없는 소켓을 각각 조회 불가로 분류했고 테스트 임시 경로를 정리했다. 여덟 관측과 기존 tmux 단위 검사 9개를 통과했다. 기존 세션의 키 설치·제거, 팝업 키의 제품 기본값, 조회와 설치 사이의 동시 변경 처리는 미결이다. 외부 provider 입력·응답은 0/0이다. [초기 실행](tmux-popup-key-initial-current.json), [최종 실행](tmux-popup-key-current.json).

```sh
python3 -B spikes/tmux/popup_key_probe.py --binary bin/wmux-tui \
  --output /tmp/wmux-popup-key-check.json
python3 -B spikes/tmux/popup_key_probe.py --current \
  --output /tmp/wmux-popup-key-host.json
```

## tmux 호출 키 설치·제거 경합 — 2026-11-25

별도 tmux 3.5a 서버에서 합성 `prefix F12`로 조회와 키 변경의 순서를 고정했다. 명명 채널을 `wait-for -L`로 잠근 채 별도 client의 `source-file`을 실행했다. tmux 3.5a의 `bind-key`는 같은 키의 기존 명령을 교체하며 명명 잠금은 이 테스트의 별도 설정 재로드를 막지 않았다. [tmux 바인딩 교체](https://github.com/tmux/tmux/blob/3.5a/key-bindings.c#L177-L205), [명명 잠금](https://github.com/tmux/tmux/blob/3.5a/cmd-wait-for.c#L183-L225).

- 설치 전에는 빈 슬롯을 조회했다. 별도 client에서 같은 슬롯을 채우니 다시 읽은 점유 상태는 바뀌었다. 이전 조회 결과만 사용해 설치하면 새 바인딩이 덮였다.
- 제거 전에는 실증용 바인딩의 전체 값을 조회했다. 별도 client에서 같은 설명을 유지한 채 명령을 바꾸자 전체 값의 재조회는 달라졌다. 이전 조회 결과만 사용해 제거하면 교체된 바인딩이 지워졌다.
- 원래 `prefix p`는 보존됐다. 다섯 관측을 확인하고 명명 잠금·자체 서버·임시 경로를 정리했다. 외부 provider 입력·응답은 0/0이다.

이 결과는 별도 조회와 변경 호출의 경계를 확인했다. 실제 세션의 키 설치·제거 방식과 동시 변경 보호는 DC-46에 남긴다. [원본](tmux-popup-key-races-current.json).

```sh
python3 -B spikes/tmux/popup_key_race_probe.py --output /tmp/wmux-popup-key-races.json
```

## 기존 tmux 그룹의 팝업 이동 — 2026-11-25

tmux 3.5a의 격리 서버에 합성 pane 세 개를 두 window로 나누고 원본과 다른 session을 그룹으로 연결했다. 같은 그룹의 session은 window 집합을 공유하고 현재 window 선택은 session마다 독립적으로 관리한다. 기존 팝업 처리기와 callback으로 이동한 뒤 PTY에서 새로 읽은 session·pane과 합성 입력의 실제 도착을 대조했다. [tmux 그룹과 클라이언트 동작](https://github.com/tmux/tmux/blob/3.5a/tmux.1#L1307-L1311).

- 원본에 호출 client만 있고 다른 그룹 session에 별도 client가 붙은 경우. 팝업으로 원본의 다른 window에 이동했다. 입력은 선택 pane에만 도착했고 다른 session의 client는 처음 위치에 남았다. 돌아온 뒤 한글 초안의 맨 앞 편집 위치에 입력을 이어 붙일 수 있었다.
- 원본에도 client가 둘인 경우. 다른 window 선택은 `candidate_requires_source_without_other_group_members`로 보류됐고 추가 view는 생성되지 않았다. 같은 window의 pane 선택은 호출자에게만 적용됐다. 나머지 두 client의 session과 pane 및 이미 입력한 합성 내용은 유지됐다.
- 기존 group의 두 session, window 목록, pane PID·시작 시각을 대조했다. 여섯 관측을 통과했고 자체 서버·pane·client와 임시 경로를 정리했다. 외부 provider 입력·응답은 0/0이다.

초기에는 연속 합성 키의 `p`가 팝업을 열기 전에 초안에 들어갔다. 최종 실행은 자체 서버의 `assume-paste-time`을 0으로 두고 커서 맨 앞을 확인한 뒤 팝업 키를 보냈다. 초기 실행이 끝난 직후에는 일부 PID가 남아 있었고 후속 조회에서 종료를 확인했다. 제품 환경의 사용자 키 설정과 기존 그룹에 새 view를 추가하는 경로는 이번 판정 범위 밖에 있다. [초기 진단](tmux-preexisting-group-initial-current.json), [최종 실행](tmux-preexisting-group-current.json).

```sh
python3 -B spikes/tmux/preexisting_group_probe.py --binary bin/wmux-tui \
  --output /tmp/wmux-preexisting-group.json
```

## 기존 tmux 그룹에 보조 세션을 추가했을 때 — 2026-11-25

`5dcff57`을 `origin/main`에 푸시한 뒤 tmux 3.5a의 별도 서버에 기존 session 두 개와 합성 window 두 개를 준비했다. 기존 후보 코드는 새 view 생성을 보류했고 구성원 목록도 유지됐다. 이어서 tmux의 `new-session -d -t`로 테스트용 세 번째 session을 만들어 native 동작을 관측했다. [그룹 추가 구현](https://github.com/tmux/tmux/blob/3.5a/cmd-new-session.c#L284-L300), [그룹 window 계약](https://github.com/tmux/tmux/blob/3.5a/tmux.1#L1303-L1323).

- view가 붙지 않은 상태에서 추가해도 원래 두 client가 연결된 session과 선택한 window는 유지됐다. view에서 다른 window를 골라도 기존 두 session의 선택은 바뀌지 않았다. view 생성 때 자체 `session-created` hook이 실행됐다.
- `window-size smallest`에서 80×24 client를 view에 붙이니 세 session이 공유하는 window가 110×36에서 80×24로 줄었다. 작은 client를 떼니 원래 크기가 복원됐다. 같은 크기의 client를 `ignore-size`로 붙인 경우 110×36이 유지됐다.
- view에서 자체 window를 하나 만들고 지우는 동작은 세 session의 window 목록에 반영됐다. 현재 정리 조건은 `retained_group_changed`로 view를 보존했다. 표식이 일치하고 붙은 client가 없는 테스트 view만 명시적으로 제거하니 기존 두 구성원, 선택, window 목록 및 pane PID·시작 시각이 유지됐다.

아홉 관측을 통과했고, 자체 서버·client·pane과 임시 경로를 정리했다. 외부 provider 입력·응답은 0/0이다. 기존 그룹의 자동 view 생성·정리 정책과 사용자 hook이 있는 실제 환경의 판정은 DC-46에 남긴다. [원본](tmux-preexisting-group-view-current.json).

```sh
python3 -B spikes/tmux/preexisting_group_view_probe.py \
  --output /tmp/wmux-preexisting-group-view.json
```

## 기존 tmux 그룹에 호출자 전용 view를 붙였을 때 — 2026-11-26

`638d2a7`와 `origin/main`이 일치하는 상태에서 시작했다. 원본 session과 group 구성원 하나가 window 두 개를 공유하는 격리 tmux 3.5a 서버를 만들었다. 원본에는 호출 client(100×30, `active-pane`)와 다른 client(120×38)를, 구성원에는 client 하나(120×38)를 붙였다. `window-size smallest`에서 호출 client가 가장 작다. 실제 `prefix + p` 팝업으로 합성 pane 세 개 사이를 이동했다. `grouped_window_probe.py`의 기존 group 합류는 manifest의 `join_existing_tmux_group` 설정이나 일회 허용(`group_join_once`)이 있을 때만 동작한다. hook 허용은 manifest의 `approved_view_hooks`에 사용자가 허용한 항목을 적는 것으로 대신했다.

- 생성 전에 전역과 원본 session에서 `session-created`, `session-closed`, `client-session-changed`, `after-new-session`, `after-set-option`, `after-switch-client`, `after-kill-session`을 읽는다. 전역 `client-session-changed` hook이 있으면 view를 만들지 않고 `view_hooks_present`로 보류했다. 보류 결과에는 범위·hook 이름·명령·명령 SHA256이 있었다. session 목록, 모든 client의 위치와 hook 표식은 그대로였다.
- 그 항목을 허용하니 view가 세 번째 구성원으로 생성됐고 hook은 호출자가 view로 들어갈 때 실행됐다. 기록한 구성원에 view 하나만 더해졌고 window 목록이 같았다. 호출 client만 view의 대상 pane으로 옮겨졌고 입력도 그 pane에만 기록됐다. 원본의 다른 client와 구성원 client는 같은 session·pane에 남았으며 원본과 구성원의 선택 window도 바뀌지 않았다.
- 다른 client가 보고 있는 window는 100×30을 유지했다. 호출 client는 원래 그룹에 붙어 있던 client이므로 view로 옮겨도 크기 계산에 들어가는 client가 바뀌지 않았고, view에서 본 window도 같은 정책의 100×30이었다. 그래서 `ignore-size`를 쓰지 않았다. tmux는 표시되지 않은 window의 크기를 나중에 맞추므로 표시 중인 window만 비교했다.
- view 안에서의 다음 이동은 같은 view를 재사용했다. view 사용 중 hook 명령을 바꾸면 해시가 달라져 재사용도 보류됐고 호출자는 view에 그대로 있었다. 허용한 명령으로 되돌린 뒤 호출 client를 원본으로 옮기자 다음 팝업에서 빈 자체 view가 `removed`로 정리됐고 구성원은 원래 둘로 돌아왔다. 원본의 한글 초안과 맨 앞 편집 위치가 유지돼 `X`를 붙여 제출할 수 있었다. pane PID와 시작 시각도 같았다.
- `session-created`에 `new-window`를 설정하면 먼저 보류됐고, 이때 window는 생기지 않았다. 그 hook을 허용하자 생성 뒤 대조가 window 목록 변화를 잡아 `view_join_changed_group:removed`로 보류하고 해당 허용을 철회했다. 자체 view만 제거됐고, hook이 만든 window는 기존 두 구성원에 그대로 남았다. 다음 시도는 생성 전에 다시 보류돼 window가 더 생기지 않았다. hook의 효과는 되돌릴 수 없으며 이 대조는 감지와 보류만 한다.
- group이 없는 원본에서도 `session-created` hook이 있으면 view를 만들지 않았다. 허용한 뒤 생성하니 hook이 실행됐고 빈 view는 `removed`로 정리됐다.

열 관측이 다섯 번 연속 통과했다. hook 허용을 넣기 전의 첫 실행들은 후보 코드에 들어가기 전, 초안의 맨 앞 이동을 확인하는 단계에서 멈췄다. 합성 pane의 libedit이 분할과 client 부착으로 크기가 두 번 바뀐 뒤 첫 줄의 커서를 16열에 표시했다. 둘째 줄부터는 8열이었다. 원본 session을 호출 client 크기로 만들어 두 번째 크기 변경을 없앴다. 첫 실패 기록은 [초기 원본](tmux-existing-group-join-initial-current.json)에 보존했다. 같은 후보 파일을 쓰는 조건부 이동 16개, 기존 그룹 경계 6개, 보조 세션 9개 probe와 tmux 단위 검사 14개도 다시 통과했다. 자체 서버·client·pane과 임시 경로를 정리했고 외부 provider 입력·응답은 0/0이다.

사용자 결정(2026-11-26): 기존 다중 구성원 group은 기본 보류하고 설정으로 허용한 경우에만 합류한다. view hook은 일반 view 생성을 포함해 명령 단위로 허용받고, 명령이 바뀌거나 구조 변화가 생기면 다시 묻는다. 실제 사용자 설정과 hook이 있는 환경, 다른 tmux 버전은 DC-46에 남긴다.

후속(2026-11-26, 설정과 일회 허용): 사용자 결정에 따라 허용 설정을 전역 `join_existing_tmux_group`(기본 `false`) 하나로 두고, 보류 화면에 `이번만 허용`을 추가했다. 같은 fixture에서 위 흐름을 이 규칙으로 다시 실행했다.

- 설정 없이 이동하면 그룹 보류와 hook 보류가 한 결과로 나왔다. 결과에는 group 이름과 구성원 두 개, hook 범위·이름·명령·해시가 있었고 server는 바뀌지 않았다.
- 보인 group과 hook을 `이번만 허용`으로 승인하자 view가 합류했다. 허용은 그 이동에서 소비돼 manifest에 남지 않았고, view에는 일회 허용으로 합류했다는 기록이 남았다. 사용 중 재사용에는 다시 묻지 않았다.
- 원본 복귀 뒤 정리로 view가 없어지자 다음 이동은 다시 그룹 보류였다.
- 허용을 기록한 뒤 group에 구성원이 하나 더 생기면, 그 허용은 적용되지 않았다. 이동은 늘어난 구성원 목록으로 다시 보류됐고 허용은 소비됐다.
- 구조를 바꾼 hook의 경우 철회 뒤 다음 시도는 그룹 보류와 함께 그 hook을 다시 보여 줬다.
- 설정을 켜면 묻지 않고 합류했고, 복귀 뒤 `removed`로 정리돼 원래 두 구성원으로 돌아왔다.

13개 항목이 세 번 연속 통과했다. `destroy-unattached` probe는 같은 후보 파일을 쓰므로 다시 실행해 근거를 갱신했다. 조건부 이동 16개, 기존 그룹 경계 6개, 보조 세션 9개 probe와 tmux 단위 검사 19개도 통과했다. 외부 provider 입력·응답은 0/0이다. 보류·허용 화면 자체는 제품 구현 전이다. [원본](tmux-existing-group-join-current.json).

```sh
python3 -B spikes/tmux/existing_group_join_probe.py --binary bin/wmux-tui \
  --output /tmp/wmux-existing-group-join.json
```

## helper view와 destroy-unattached — 2026-11-26

`01c8729` 커밋 뒤 실제 사용자 환경에서 view 동작에 영향을 주는 설정을 읽기 전용으로 확인했다. 현재 tmux 3.5a 서버의 session 14개는 모두 group이 없었다. view 관련 hook도 없었고, 그 밖의 전역 hook은 2개였다(명령은 기록하지 않음). `window-size latest`, `aggressive-resize off`, `destroy-unattached off`, `detach-on-destroy on`이었다. 따라서 현재 환경에서는 기존 group 보류와 hook 보류가 생기지 않는다.

격리 서버마다 원본 session(window 두 개)에 호출 client와 다른 client를 붙이고, 전역 `destroy-unattached`를 바꿔 가며 확인했다. 호출자의 이동은 실제 `view_route` callback을 키 바인딩으로 호출 client에서 실행했다. 다른 client가 옮겨 갈 fixture session에는 그 session에만 이 옵션을 껐다.

- 덮어쓰기 없이 client 없는 view를 만들면 `off`에서만 남았고 `on`, `keep-last`, `keep-group`에서는 즉시 없어졌다. 이 상태로는 callback에서 호출자를 view로 옮길 수 없다.
- 후보는 `new-session ... ; set-option -t =<view 이름>: destroy-unattached off`를 한 명령 목록으로 실행한다. 네 값 모두에서 callback이 호출자를 view의 다른 window로 옮겼다. 다른 client와 원본의 선택 window는 그대로였다. 호출자가 원본으로 돌아온 뒤에도 view는 정리 전까지 남았고 정리 결과는 `removed`였다.
- 경로를 정한 뒤 다른 client가 원본을 떠나면 callback이 이동을 보류했다. 호출자와 원본 session이 남았고 빈 view는 `removed`로 정리됐다. 같은 상황에서 확인 없이 호출자를 옮기면 `on`, `keep-last`, `keep-group`에서 원본 session이 없어졌다. 공유 window의 pane은 view에 남았고 정리는 `retained_source_missing`으로 view를 보존했다. `off`에서는 원본이 남았다.
- 전역 값은 바꾼 값 그대로였고 원본 session에는 이 옵션의 지역 값이 생기지 않았다. 원본의 window 목록, pane PID와 시작 시각도 같았다.

첫 실행은 `-t =<이름>`이 `no such session`으로 거절돼 `on`에서 멈췄다. session 이름 뒤에 `:`를 붙여야 정확한 이름 지정으로 해석됐고, 이름이 비슷한 다른 session에는 적용되지 않음을 따로 확인했다. 첫 실패 기록은 [초기 원본](tmux-view-destroy-unattached-initial-current.json)에 보존했다. 최종 코드로 세 번 연속 통과했다. 기존 group 합류 probe 10개, 조건부 이동 16개, 기존 그룹 경계 6개, 보조 세션 9개와 tmux 단위 검사 17개도 다시 통과했다. 자체 서버·client·pane과 임시 경로를 정리했고 외부 provider 입력·응답은 0/0이다. `detach-on-destroy`의 영향은 검증하지 않았다. [원본](tmux-view-destroy-unattached-current.json).

```sh
python3 -B spikes/tmux/view_destroy_unattached_probe.py \
  --output /tmp/wmux-view-destroy-unattached.json
```

## helper view와 detach-on-destroy — 2026-11-26

`detach-on-destroy`는 session이 없어질 때 그 session의 client를 어디로 보낼지 정한다. tmux 3.5a 소스에서 `on`(기본값)은 client를 떼어 내고, `off`는 가장 최근에 쓴 다른 session, `no-detached`는 client가 없는 가장 최근 session, `previous`·`next`는 이름 순서의 앞·뒤 session으로 보낸다. 값은 없어지는 session의 옵션에서 읽으므로 wmux view 쪽 설정으로는 이 선택을 막을 수 없다. [선택 규칙](https://github.com/tmux/tmux/blob/3.5a/server-fn.c#L398-L451), [이름 순서](https://github.com/tmux/tmux/blob/3.5a/session.c#L300-L332). 실제 사용자 환경은 읽기 전용 조회에서 `on`이었다.

격리 서버마다 원본 session(window 두 개)에 호출 client와 다른 client를 붙이고, 이름이 가장 앞서는 client 없는 사용자 session을 하나 두었다. 호출자가 view 안에 있을 때와 원본으로 돌아와 view 정리를 기다릴 때 각각, client 하나가 붙은 별도 사용자 session을 `kill-session`으로 없앴다.

| 값 | 호출자가 view 안에 있을 때 | view 정리를 기다릴 때 |
|---|---|---|
| `on` | client 분리 | client 분리 |
| `off` | **view로 이동** | 원본으로 이동 |
| `no-detached` | 다른 사용자 session으로 이동 | **view로 이동** |
| `previous` | 원본으로 이동 | 원본으로 이동 |
| `next` | **view로 이동** | **view로 이동** |

- client가 view로 옮겨진 경우, 호출자가 view 안에 있으면 재사용 검사가 `view_has_unexpected_client`로 보류했다. 호출자의 view 안 이동 callback도 native 조건(view에 붙은 client가 호출자 하나)에서 멈춰 window가 바뀌지 않았다. 정리를 기다리는 경우에는 원본에서 view로 들어가는 callback이 멈춰 호출자가 원본에 남았다.
- 두 경우 모두 정리는 `retained_attached_client`로 view를 보존했다. 옮겨 온 client는 그 자리에 그대로 두었다. view는 원본과 같은 window를 공유했다. 그 client가 떠난 뒤 정리는 `removed`였고 session 목록이 원래대로 돌아왔다.
- 원본의 다른 client 위치와 선택 window, window 목록, pane PID와 시작 시각, 전역 옵션 값은 모든 경우에 그대로였다.
- `previous`도 없어지는 session 바로 앞 이름이 view라면 view로 보낸다. 이 fixture의 이름 배치에서는 원본이 앞이었다.

첫 실행에는 이름이 앞서는 client 없는 session이 없었다. 이때 `no-detached`의 정리 대기 경우에도 client가 원본으로 갔다. tmux가 이름순 첫 session을 먼저 후보로 잡은 뒤, 그 후보에 client가 붙어 있는지는 다시 거르지 않기 때문이다. 그 기록은 [초기 원본](tmux-view-detach-on-destroy-initial-current.json)에 보존했다. 그 session을 추가한 최종 코드로 세 번 연속 같은 결과가 나왔다. 후보 코드는 바꾸지 않았고 tmux 단위 검사 19개도 통과했다. 자체 서버·client·pane과 임시 경로를 정리했고 외부 provider 입력·응답은 0/0이다. 다른 client가 view에 머무는 동안 호출자에게 보여 줄 보류 안내와 원본으로 돌아가는 경로, 정리 지연을 줄이는 방법은 제품 단계에 남긴다. [원본](tmux-view-detach-on-destroy-current.json).

```sh
python3 -B spikes/tmux/view_detach_on_destroy_probe.py \
  --output /tmp/wmux-view-detach-on-destroy.json
```

## tmux 3.8·3.4·3.3a 호환성 — 2026-11-26

GitHub release 파일로 tmux 3.8(Homebrew 현재 stable), 3.4, 3.3a를 세션 임시 폴더에 따로 빌드했다. 시스템의 tmux 3.5a는 바꾸지 않았다. macOS SDK의 `sys/queue.h`에는 `TAILQ_REPLACE`가 없어서 3.4와 3.3a는 tmux 자체의 `compat/queue.h`를 먼저 포함해 빌드했다. 3.8은 `--disable-jemalloc`으로 빌드했다. PATH만 바꿔 DC-46 관련 probe 9종을 같은 코드로 실행했다. 아래 표는 3.8 공유 선택 정책을 후보에 넣은 뒤 다시 실행한 결과다.

| probe | 3.8 | 3.4 | 3.3a |
|---|---|---|---|
| 호출 키 공존·경합 (2종) | 통과 | 통과 | 통과 |
| 조건부 이동 (16) | 공유 선택 보류에서 멈춤 | 통과 | 통과 |
| 기존 그룹 경계 (6) | 공유 선택 보류에서 멈춤 | 통과 | 통과 |
| 기존 그룹 보조 세션 (9) | 통과 | 통과 | 통과 |
| 기존 그룹 합류 (13) | 공유 선택 보류에서 멈춤 | 통과 | 통과 |
| `destroy-unattached` | 통과 | 통과 | `on`까지만 (`keep-last` 없음) |
| `detach-on-destroy` | 통과 | 통과 | `no-detached`까지만 (`previous`·`next` 없음) |
| 관제탑 초안 왕복 (6) | 팝업 전 거절 | 통과 | tmux 서버 비정상 종료 |
| 3.8 공유 선택 (8) | 통과 | 해당 없음 | 해당 없음 |

- **3.8:** 변경 기록에 "The active-pane client flag has been removed."라고 적혀 있다. `attach-session -f active-pane`은 오류 없이 받아들이지만 `client_flags`에 flag가 나타나지 않았다. 첫 실행에서 후보는 이 flag가 없으면 팝업을 열기 전에 `calling_client_independent_pane_flag_missing`으로 거절했고, native callback도 같은 조건에서 멈췄다. 다른 client의 입력 대상은 바뀌지 않았지만 이동도 할 수 없었다. 이후 사용자 결정에 따라 3.8 이상에는 아래의 공유 선택 정책을 넣었다. 다시 실행하니 옵션 probe 2종은 통과했다. 다른 client가 보는 window의 선택되지 않은 pane으로 옮기는 기존 probe 3종은 의도한 보류(`shared_pane_target_window_shown_by_other_client`)에서 멈췄다. 관제탑 초안 probe는 flag를 요구하는 이전 같은-window 경로(`popup_probe.py`)를 써서 여전히 팝업 전에 거절된다. 이 probe가 보는 TUI 초안 보존은 tmux pane 선택과 무관하다. 3.8에서 mouse 기본값이 on으로 바뀌고 menu가 window에 속하게 된 변경도 기록에 있으며 별도로 검증하지 않았다. [3.8 변경 기록](https://github.com/tmux/tmux/blob/3.8/CHANGES).
- **3.4:** 9종 모두 3.5a와 같은 결과로 통과했다. 공유 선택 probe는 3.8 미만이라 실행하지 않고 멈춘다.
- **3.3a:** `destroy-unattached`는 `off`와 `on`만, `detach-on-destroy`는 `off`·`on`·`no-detached`만 받는다. 관제탑 초안 probe 중에는 tmux 서버가 `tty_force_cursor_colour`에서 SIGSEGV로 종료됐다. 이 로컬 빌드에서만 확인했고 배포판 빌드에서는 확인하지 않았다.

3.7.x는 확인하지 않았다. 자체 서버와 fixture를 정리했고 외부 provider 입력·응답은 0/0이다. [요약 원본](tmux-version-matrix-current.json).

## tmux 3.8 공유 pane 선택 정책 — 2026-11-26

사용자 결정 B. tmux 3.8은 `active-pane` client flag를 제거해 window마다 pane 선택이 하나뿐이다. 3.8 이상에서는 대상 pane이 이미 그 window의 선택이거나 대상 window를 보는 다른 client가 없을 때만 이동하고, 그렇지 않으면 보류한다.

후보(`grouped_window_probe.py`)는 호출 client에 flag가 있으면 기존 방식을 쓴다. flag가 없고 서버 `#{version}`이 3.8 이상이면 공유 선택 방식을 쓴다. 3.8 미만에서 flag가 없으면 계속 거절한다. 공유 선택 방식은 선택 직후 한 번, 이동 직전 native callback에서 다시 확인한다. native 조건은 `#{pane_active}`이거나, 현재 window가 대상 window인 session 중 호출자 외 client가 붙은 session이 없는지를 `#{S:...}`로 검사한다. 이 조건식은 3.8·3.5a·3.4·3.3a에서 같은 값으로 평가됐다.

자체 tmux 3.8 서버의 두 PTY client와 실제 팝업에서 확인한 8개 항목:

| 항목 | 결과 |
|---|---|
| `attach -f active-pane`은 오류 없이 받지만 `client_flags`에 없음 | 확인 |
| 두 client가 보는 같은 window의 다른 pane | 보류, 두 client의 입력 대상 그대로 |
| 아무도 보지 않는 window의 pane | 호출자만 view로 이동, 물리 입력이 그 pane에만 도착, 다른 client는 그대로 |
| 다른 client가 보는 window의 이미 선택된 pane | 호출자 이동, 다른 client 그대로 |
| 다른 client가 보는 window의 선택되지 않은 pane | 보류, 공유 선택 그대로 |
| 경로를 정한 뒤 다른 client가 대상 window로 옴 | native callback이 보류, 그 client가 떠나면 같은 callback으로 이동(대조) |
| 호출자만 붙은 원본의 같은 window·다른 window | view 없이 직접 이동, 빈 view 정리 |
| 원본 window 목록과 pane PID·시작 시각 | 유지 |

호출자가 옮긴 window의 공유 선택은 호출자가 고른 pane이 된다. 나중에 그 window로 가는 다른 client는 그 pane에서 시작한다. tmux의 일반 동작이며, 그 시점에 입력 중인 다른 client의 대상은 바뀌지 않는다. 팝업은 3.8에서도 호출 client에만 표시됐다. 3.8에서 새로 생긴 modal pane이 있는 window와 3.7.x는 확인하지 않았다. 기존 probe 9종은 3.5a와 3.4에서 계속 통과했다. tmux 단위 검사 22개도 통과했다. 자체 서버와 fixture를 정리했고 외부 provider 입력·응답은 0/0이다. [원본](tmux-shared-pane-current.json), [버전 요약](tmux-version-matrix-current.json).

## tmux 3.6b·3.7c와 3.8 modal pane — 2026-11-28

2026-11-28 사용자 결정(권장안)에 따라 3.5a와 3.8 사이 버전과 3.8의 modal pane을 확인했다. GitHub release에는 3.6·3.6a·3.6b·3.7·3.7a·3.7b·3.7c가 있다. 각 계열의 마지막인 3.6b와 3.7c를 세션 임시 폴더에 따로 빌드했고, 3.8과 3.4도 바뀐 후보로 다시 실행했다. 시스템 tmux 3.5a와 사용자 설정은 바꾸지 않았다. 3.3a는 지원 범위(3.4 이상, DC-13) 밖이라 다시 빌드하지 않았다. TUI는 현재 `spikes/tui` 소스를 임시 폴더에 빌드해 썼고 `bin/`은 건드리지 않았다.

**3.7.x의 `list-keys` 회귀.** 바뀌기 전 후보로 3.7c를 실행하니 호출 키 probe 2종이 멈췄다. `list-keys -T 테이블 키`가 일치한 바인딩 하나를 client 상태줄로 보내서 명령줄에서는 아무것도 출력되지 않았다. 바인딩이 없을 때도 "unknown key" 오류 없이 종료 코드 0이었다. 그래서 키 하나씩 조회해서는 점유된 키와 빈 키를 구별할 수 없다. 이전 후보는 두 경우를 모두 조회 불가로 분류해 빈 키로 잘못 보지는 않았지만, 이대로는 3.7.x에서 호출 키를 설치할 수 없다. 테이블 전체 목록(`list-keys -T 테이블`)은 정상이었다. 3.6b와 3.8에서는 단일 조회도 정상이다. [3.7c 첫 실행](tmux-key-lookup-3.7c-initial-current.json).

- 후보(`popup_key_probe.py`)는 키 이름만 단일 조회로 검사한다. tmux가 돌려준 `invalid key` 오류만 믿고 출력은 보지 않는다. 점유 여부는 테이블 전체 목록에서 읽는다. 목록이 비었거나(3.7.x는 바인딩이 하나뿐인 테이블도 상태줄로 보낸다) 형식이 다르거나 오류가 있으면 조회 불가로 본다. 3.8은 열 사이 공백이 달라서 바인딩 문장은 공백을 정리해 비교한다.
- 이 방식으로 3.6b·3.7c·3.8에서 `p`·`M-p` 점유, `P`·`F12` 빈 키, 잘못된 키 이름과 없는 테이블의 조회 불가가 같게 나왔다.

**3.7의 floating pane.** 3.7부터 layout 위에 뜨는 floating pane(`new-pane`)이 있다. 다른 client가 원본에 있을 때 다른 window의 floating pane으로 옮기면 호출자 전용 view로 호출자만 이동했고, 입력이 그 pane에만 도착했다. 3.7c(client 방식)와 3.8(공유 선택 방식) 모두 같았다.

**3.8의 modal pane.** `new-pane -O`로 연 modal pane은 그 window의 선택이 된다. 열려 있는 동안 그 window의 다른 pane으로의 `select-pane`은 종료 코드 0으로 끝나지만 아무것도 바꾸지 않는다(tmux 3.8 `window_set_active_pane`). 그대로 두면 wmux는 이동했다고 보지만 입력은 modal pane으로 간다. 후보(`grouped_window_probe.py`)에 두 가지를 넣었다.

- 경로를 만들기 전에 대상 window의 `#{window_modal_pane}`을 읽어, 값이 있고 대상이 그 pane이 아니면 `target_window_has_modal_pane`으로 보류한다.
- native callback에도 같은 조건을 넣었다. 이 변수를 모르는 3.7c 이하에서는 빈 값으로 펼쳐져 조건이 그대로 통과한다. 3.6b·3.5a에서 빈 값을, 3.7c에서 callback 통과를 확인했다.

자체 3.8 서버의 두 PTY client와 실제 팝업에서 확인한 항목:

| 항목 | 결과 |
|---|---|
| modal pane이 있는 window의 다른 pane으로 `select-pane` | 종료 코드 0, 선택은 modal pane 그대로 |
| 그 window의 다른 pane을 목록에서 선택 | 경로를 만들기 전에 보류, 두 client 입력 대상 그대로 |
| modal pane 자체를 선택 | 호출자만 이동, 입력이 modal pane에 도착 |
| modal pane이 없을 때 경로를 정한 뒤 modal pane이 열림 | native callback이 보류, 닫힌 뒤 같은 callback으로 이동(대조) |
| 다른 window의 floating pane 선택 | 호출자만 view로 이동 |
| 원본 window 목록과 pane PID·시작 시각 | 유지 |

`-K`로 연 modal pane은 prefix 키까지 그 pane으로 보내므로, 그 위에서는 wmux 목록을 열 수 없다. 이것은 사용자가 고른 tmux 동작이며 따로 확인하지 않았다. 첫 probe 실행 두 번은 fixture 오류로 멈췄다. 합성 입력 스크립트(`popup_probe.py --input`)가 A~E 태그만 받는데 다른 태그를 넘겨 그 pane이 바로 끝났다. probe만 고쳤고 후보와 공용 도우미는 바꾸지 않았다. 그 두 기록은 디버깅 중 덮어써서 보존하지 못했다.

**fixture 안정화.** 바뀐 후보로 처음 돌린 매트릭스에서 3.5a와 3.4의 `grouped_window_probe`가 native·direct guard 대기에서 멈췄고, 3.4의 `popup_key_probe`도 팝업을 열지 못했다. 같은 실패가 HEAD 코드(`49af4f0`)에서도 재현돼 이번 변경 때문은 아니었다. tmux 메시지 기록에는 guard 키가 없었고, 호출자 pane에 `r`이 글자로 들어가 있었다. 다른 client가 막 붙은 직후에 보낸 prefix 키가 3.4·3.5a에서 사라진 것이다. 3.6b 이후에서는 나타나지 않았다. 원인은 확정하지 못했다(3.4의 기본 `escape-time`은 500ms, 3.5a 이후는 10ms다). 두 probe에서 client가 붙은 뒤 1초 기다리고, 붙은 client와 호출자가 prefix 왕복을 한 번씩 끝낸 다음 guard 키를 보내도록 고쳤다. 그 뒤 `grouped_window_probe`는 3.5a·3.4에서 각각 3번, `popup_key_probe`는 각각 2번 연속 통과했다. 후보의 이동 판단은 바꾸지 않았다. 제품은 사용자가 직접 누른 키로 동작하므로 이 fixture 문제와는 별개다.

바뀐 후보로 다시 실행한 최종 결과(probe 11종):

| probe | 3.8 | 3.7c | 3.6b | 3.5a | 3.4 |
|---|---|---|---|---|---|
| 호출 키 공존 | 통과 | 통과 | 통과 | 통과 | 통과 |
| 호출 키 변경 경합 | 통과 | 통과 | 통과 | 통과 | 통과 |
| 조건부 이동 | 공유 선택 보류에서 멈춤 | 통과 | 통과 | 통과 | 통과 |
| 기존 그룹 경계 | 공유 선택 보류에서 멈춤 | 통과 | 통과 | 통과 | 통과 |
| 기존 그룹 보조 세션 | 통과 | 통과 | 통과 | 통과 | 통과 |
| 기존 그룹 합류 | 공유 선택 보류에서 멈춤 | 통과 | 통과 | 통과 | 통과 |
| `destroy-unattached` | 통과 | 통과 | 통과 | 통과 | 통과 |
| `detach-on-destroy` | 통과 | 통과 | 통과 | 통과 | 통과 |
| 관제탑 초안 왕복 | 팝업 전 거절(이전 같은-window 경로) | 통과 | 통과 | 통과 | 통과 |
| 3.8 공유 선택 (8) | 통과 | 해당 없음 | 해당 없음 | 해당 없음 | 해당 없음 |
| floating·modal pane | 통과 (6) | 통과 (3) | 해당 없음 | 해당 없음 | 해당 없음 |

3.8에서 멈춘 세 probe는 모두 의도한 보류(`shared_pane_target_window_shown_by_other_client`)에서 멈췄다. 2026-11-26과 같은 결과다. 3.8의 공유 선택 probe는 이번 실행에서 903초가 걸렸다(이전 7초). 결과는 통과였고 대기 중 시간 초과는 없었다. 같은 실행의 다른 probe도 일부 느려져 기기 절전이나 부하로 보이며 원인은 확인하지 않았다. 현재 근거 파일은 3.5a 실행(3.8 전용 probe는 3.8 실행)에서 다시 만들었다.

tmux 단위 검사는 28개가 통과했다(기존 22개, modal 2개, 키 조회 4개). 자체 서버와 fixture를 정리했고 외부 provider 입력·응답은 0/0이다. 3.6·3.6a·3.7·3.7a·3.7b는 따로 실행하지 않았다. [버전 요약](tmux-version-matrix-current.json), [modal pane 결과](tmux-modal-pane-current.json).

```sh
# 임시 빌드의 tmux를 PATH 앞에 두고 실행한다. 시스템 tmux는 바꾸지 않는다.
python3 -B spikes/tmux/modal_pane_probe.py --binary <wmux-tui> \
  --output /tmp/wmux-modal-pane.json
(cd spikes/tmux && python3 -B -m unittest)
```
