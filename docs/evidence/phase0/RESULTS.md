# Phase 0 실증 기록

- 일자: 2026-11-04
- 상태: 진행 중. 자동 전달·기존 네이티브 대화 연결·업무 완료 판정의 제품 합격은 아직 없다.
- 범위: 표준 라이브러리 기반 Go 진단 CLI와 별도 Bubble Tea TUI 실증 모듈, 격리 app-server를 사용하는 Codex 실시간 실증 도구.
- 실제 모델 작업 완료: 0. Codex 실시간 실증의 TUI 입력 제출 시도 3회는 사용 한도 소진으로 turn이 기록되지 않았다. 실제 사용 세션·공유 daemon에 지시·중단을 하지 않았다.
- 사용자 설정 변경: 사용자 승인 아래 `~/.codex/config.toml`에 테스트 폴더 `.cache/phase0-codex/proj`의 신뢰 항목 1개를 추가했다. 그 외 설정은 바꾸지 않았다.

## 환경과 실행 경계

Go 1.27.3 darwin/arm64, tmux 3.5a, Codex CLI 0.166.0, Claude Code 2.1.311, Antigravity CLI 1.4.5를 확인했다. 사용자가 일반 터미널에서 Go 설치·Git 초기화·TUI 모듈 다운로드를 수행했다.

이전 에이전트 쉘에서는 외부 Go 모듈 호스트 조회와 Unix 소켓 접근이 제한됐다. 2026-11-04 이어서 작업한 에이전트 쉘에서는 Unix 소켓·격리 tmux 생성이 가능해 `probe tmux`와 Codex 실시간 실증을 직접 실행했다. 이미 사용자가 받은 의존성은 오프라인으로 빌드·검사했다. 실제 소켓 실증은 사용자가 일반 터미널에서 실행하고 반환한 JSON을 별도 출처로 기록한다.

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
| 실시간 RPC 관측 클라이언트 | 허용 목록 밖 메서드 차단, 승인 등 서버 요청 자동 거절, 순서가 바뀐 응답 연결, 스트림 종료 시 대기 호출 실패 자동 검사 통과 | 관측·대기열 실증용. 승인 응답·작업 시작 기능 없음 |
| PTY 실행 | 80×24 PTY에 한글·영문 두 줄을 bracketed paste로 입력, 상태 갱신 #1·#2 후 보존, Ctrl+C 종료 코드 0 | PTY 입력·렌더링 확인. macOS 입력기의 실제 조합 과정·사용자 tmux UI 판정은 미완료 |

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

TUI는 첫 입력 전에도 thread를 메모리에 만들고, 기록 파일은 첫 turn이 저장된 뒤에 생기는 것으로 관측됐다. 따라서 결합 단계는 구독을 재시도해야 하며, 첫 turn 전 thread는 다른 클라이언트가 구독할 수 없을 수 있다. 사용 한도 소진 상태의 관측이므로 정상 한도에서 다시 확인한다.

현재 판정: 대기열 기반 자동 전달은 유력 후보이며 실증 도구가 준비됐다. 기존 thread 결합·초안 보존·완료 결합은 **미실증**이다. 실제 사용 중인 공유 daemon 세션과의 결합은 격리 서버 결과가 통과한 뒤 별도로 확인한다.

## 서비스 지원 판정

| 기능 | Codex | Claude Code | Antigravity |
| --- | --- | --- | --- |
| 설치 버전·CLI 플래그 | 확인 | 확인 | 확인 |
| 설치본의 프로토콜 스키마 출력 | 확인 | 대상 아님 | 대상 아님 |
| 메타데이터 초기화·모델 목록 | stdio 확인 | 미실증 | 미실증 |
| 네이티브 대기열·상태 인터페이스 | 스키마 확인, 실증 도구 준비 | 미실증 | 미실증 |
| 기존 대화·pane과의 결합 | 미실증(사용 한도로 차단) | 미실증 | 미실증 |
| 직접 입력과 충돌 없는 자동 전달 | 미실증(사용 한도로 차단) | 미실증 | 미실증 |
| 업무 완료·마지막 답변 결합 | 미실증(사용 한도로 차단) | 미실증 | 미실증 |
| 메인 에이전트의 구조화 명령 | 미실증 | 미실증 | 미실증 |

## 남은 통과 조건

- 실제 사용 터미널·tmux에서 한글 입력기의 조합, 포커스·복사·크기 변경 확인: M-13.
- 세 서비스의 테스트용 기존 세션 결합·안전한 전달·직접 입력 병행: M-02, M-04. Codex는 사용 한도 회복 후 `probe codex-live` 재실행.
- 업무 완료·질문·권한 대기·실패와 고정한 마지막 답변의 결합: M-07.
- 메인 provider·모델 선택과 구조화 명령 반환: M-01, M-30.

Phase 0은 완료하지 않았고 Phase 1에 진입하지 않았다. 실증 코드의 통과 결과를 제품 자동화 기능의 완료로 승격하지 않는다.
