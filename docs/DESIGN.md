# wmux 설계 초안

- 상태: v0.1.7 공개. [이슈 #1](https://github.com/superlucky84/wmux/issues/1) 명시적 인계, 기준 작업 선택과 여러 답변 첨부 구현. 실사용 검증은 M-38·M-40·M-41에 남아 있다. 기존 수동 검증의 미확인 항목은 유지한다.
- 갱신일 2026-12-14
- 요구사항: [REQUIREMENTS.md](REQUIREMENTS.md)
- 구현 계획: [IMPLEMENT.md](IMPLEMENT.md)
- 검증 계획: [MANUAL_TEST_CHECKLIST.md](MANUAL_TEST_CHECKLIST.md)
- 이 문서의 구조·정책은 설계 선택이며, 사용자 확정 요구사항의 변경이나 구현 완료를 뜻하지 않는다.

## 1. 범위와 설계 상태

첫 대체 버전은 요구사항의 기존 핵심 기능과 첫 버전 추가 기능을 포함한다. Claude Code·Codex·Antigravity가 대상이며, 설치된 CLI와 기존 대화를 보존하는 연동을 우선 검증한다. 서비스별 지원 기능과 검증된 버전을 공개적으로 구분한다. 지원 여부가 불명확한 상태에서 세 도구의 동작이 같다고 가정하지 않는다.

worktree와 인계 묶음은 다음 단계, 합류 조건·템플릿·메인 교체는 이후 확장이다. 원격 관제와 PR·이슈 작업 시작, 사용량 소진의 자동 감지·서비스 자동 교체는 범위 미확정 후보로 유지한다.

사용자의 구현 계속 요청에 따라 권장 기본안인 독립 제품(IC-01)을 현재 실증의 설계 선택으로 사용한다. IC-01은 별도의 사용자 명시 선택을 받은 것으로 기록하지 않으며, 이후 다른 방향을 요청하면 영향을 받는 계약을 함께 갱신한다. 기존 CLI 인증 활용(IC-02)은 2026-11-04 사용자가 확인했다(RQ-43).

## 2. 설계 결정 목록

`[x]`는 이 초안에서 선택한 설계, `[ ]`는 미정 또는 실증 후 선택할 항목이다. 어느 표시도 구현 검증 완료를 의미하지 않는다. DC 식별자의 기준 설명은 요구사항 문서에 둔다.

| 상태·ID | 선택 또는 미결 사항 | 이유와 검증 |
| --- | --- | --- |
| [x] IC-01 | ccmux 없는 독립 제품을 현재 구현의 기본안으로 선택한다. | 사용자 구현 진행 요청 아래 권장안을 적용한 설계 선택. 배포·예약·공유 정책을 직접 소유한다. DC-30, M-01, M-20. |
| [x] IC-02 | 기존 CLI·인증을 기본 경로로 사용하고 별도 API는 확장 후보로 둔다. 미로그인·확인 불가는 상태와 조치를 안내한다(10.1절). | 2026-11-04 사용자 확정(RQ-43, DC-44). 사용자 환경의 CLI 인증으로 Codex stdio 메타데이터 조회를 확인했다. 모델 작업 실행 검증은 별도다. DC-23, DC-26, M-01, M-02, M-33. |
| [x] IC-03 | Go + Bubble Tea/Bubbles/Lip Gloss + SQLite(modernc.org/sqlite)를 채택한다. 2026-11-28 사용자 결정: 조건부 확정. 근거는 modernc.org/sqlite v1.61.1의 CGo 비활성 실행·복구/동시성·두 대상 cross compile, 실제 커서 좌표 18조합 자동 검사, Ghostty의 F5/Ctrl+S와 조합 뒤 초안 보존 사용자 확인, tmux 3.5a의 데모 스크롤과 로컬 버퍼 복사다. | Phase 8의 Ghostty 한글 조합 중 표시(M-13)에서 문제가 나오면 TUI 층만 다시 검토한다. 다른 후보로 바꿔도 같은 터미널 동작에 기대므로 지금 비교를 계속하지 않는다. OS 클립보드·제품 UX·배포 환경은 해당 Phase와 Phase 8에서 확인한다. DC-16, M-13, M-20. |
| [x] IC-04 | TUI·명령 클라이언트, 로컬 관제 데몬, 서비스 어댑터, 메인 에이전트 실행부를 분리한다. | 메인 AI 장애와 화면 종료가 예약 실행부를 끊지 않게 한다. DC-23, M-11, M-12. |
| [x] IC-05 | tmux pane과 네이티브 대화 ID를 별도로 식별하고 결합을 검증한다. | pane 번호 재사용을 다른 대화에 대한 지시로 오인하지 않는다. DC-05, M-02, M-18. |
| [x] IC-06 | 응답 종료·대기·실패와 논리적 작업 완료를 구분한다. | 완료되지 않은 작업의 답변이 후속 작업으로 전달되는 일을 막는다. DC-07, DC-25, M-07. |
| [x] IC-07 | 대상별 대기열과 단일 전송 담당자를 두고, 검증된 네이티브 대기열·체크포인트를 우선한다. | 원래 CLI의 사용자 입력과의 병행을 보존한다. DC-08, DC-38, M-04, M-10. |
| [x] IC-08 | 공유 정책, 명시적 사용자 전달 권한, 자동화 일시정지를 관제 실행부에서 각각 검사한다. | 공유 OFF의 수동·조건부 전달 예외를 제한된 범위로 구현한다. DC-09, DC-39, M-06, M-08, M-09. |
| [x] IC-09 | 로컬 DB의 작업·규칙·전송 기록을 트랜잭션으로 저장하고 결과 불명 전송은 자동 재전송하지 않는다. | 외부 CLI와 DB 사이에 완전한 원자성을 가정하지 않는다. DC-12, DC-38, M-10. |
| [x] IC-10 | 메인 AI의 출력은 구조화한 제안으로 받고, 검증된 명령으로 변환해 실행한다. | 모델의 기억과 응답 성공을 실제 작업 상태로 취급하지 않는다. DC-06, DC-23, M-01, M-30. |
| [x] IC-11 | 첫 구현은 로컬 사용자·선택한 tmux 서버를 기준으로 한다. 개발 순서는 Codex, Claude, Antigravity 연동을 제안한다. | 확실한 메시지 인터페이스부터 검증한다. 세 도구 지원이라는 제품 범위는 유지한다. DC-04, DC-13, M-02, M-18. |
| [x] IC-12 | 제외는 관제 연결 해제이며 작업 종료와 구분한다. 이전 예약은 보류하고 재초대만으로 자동 재개하지 않는다. | 원래 세션 사용과 미처리 지시의 가시성을 보존한다. DC-18, M-17. |
| [x] IC-13 | 저장소는 공개(MIT)이고, Homebrew 배포는 사용자의 공개 tap `superlucky84/homebrew-tap`의 formula와 이 저장소 GitHub Release의 빌드한 실행 파일로 한다. 설치에 인증이 필요 없다. | 2026-11-29 사용자 결정: 사용자가 저장소를 공개로 바꾸고 권장안(MIT, 이 저장소의 formula)을 정했다. 같은 날 짧은 이름을 쓰려고 formula를 기존 tap 저장소로 옮겼다(14절). 새 저장소는 만들지 않는다. 릴리스는 사용자가 정한 때 `v*` 태그로 낸다. DC-28, M-20, M-21. |
| [x] IC-14 | 재시작 시 자동화는 일시정지 상태로 복구하고, 연결·전송 결과를 확인한 뒤 사용자가 재개한다. | 결과 불명 작업과 오래된 관측값이 즉시 실행되는 일을 막는다. DC-29, DC-38, M-09, M-10, M-21. |
| [x] IC-15 | 실제 터미널·CLI 버전별 지원표와 운영 기본값을 Phase 0 결과로 확정한다. 2026-11-28 사용자 결정: 5.8절의 운영 기본값(세 서비스 기존 TUI 자동 전달 보류)을 Phase 0 판정으로 확정한다. 지원 환경은 macOS와 로컬 tmux 3.4 이상이다(DC-13). | 서비스별 자동 전달 자격은 Phase 2에서 각 서비스 연결을 구현할 때 그 시점의 CLI 버전으로 다시 판정하고, 통과 전까지 자동 전달은 꺼 둔다. Phase 1은 가짜 provider로 검증하므로 이 판정에 묶이지 않는다. 실제 터미널 통합의 사용자 확인은 Phase 8에서 한다. DC-35, DC-37, M-04, M-13, M-31. |
| [x] IC-16 | 목록 레이어를 관제탑 → 소속 세션의 두 단계로 구성한다. 탑 선택은 관제 화면, 세션 선택은 원래 CLI 이동으로 구분한다. | 사용자 확정 그룹 단위(DC-45)를 보존한다. 동일 프로젝트·별칭을 가진 탑을 합치지 않고 선택을 공유 권한 변경으로 해석하지 않는다. 세부 키맵·실제 tmux 동작은 DC-46, M-34에서 실증한다. |
| [x] IC-17 | 서비스의 전달 능력이 `limited`이면 사용자가 지금 보낸 지시(조건이 맞은 뒤 사용자가 "지금 보내기"로 확인한 지시 포함, DC-48)만 전달하고, 자동 전달은 `verified`에서만 한다(2026-11-29 Phase 5: Codex `verified`, Claude `limited`; 2026-12-01 DC-51: Antigravity `limited`). `unknown`·`unsupported`에는 사용자 지시를 등록하지 않는다. Codex는 초대 시 CWD·화면 흔적 유일 일치로 자동 결합하고 미일치·중복 시 일회용 짝 맞추기 코드로 폴백한다. | 2026-11-28 Phase 2 판정(5.10절)에서 출발해 Phase 5·DC-51 재판정을 반영했다. 자동 전달은 `verified`(Codex)에서만 수행하고 `limited`(Claude·Antigravity)는 사용자 직접 지시와 확인된 조건부 지시만 보낸다. RQ-14, RQ-29, RQ-43, RQ-47, M-04, M-10, M-37. |
| [x] IC-18 | 팝업 생성과 관제 화면 초대는 CLI와 같은 데몬 요청을 사용한다. 기본 호출은 `prefix + v`, 관제 화면의 명령은 `Ctrl+G` 뒤 한 문자다. | macOS에서 F키 없이 조작하고 입력창의 텍스트와 명령 키를 구별한다. RQ-45, DC-49, M-35. |
| [x] IC-19 | 모든 전달 경로에 발신자·출처·회신 방법 맥락을 싣고(Claude peer 소켓 오인 방지), 관제 화면의 1-step pane 이동은 기존 tmux 키 큐 안전 경로의 팝업 생략 분기로 처리한다. 입력창은 `Enter` 제출·`Shift/Alt+Enter`·`Ctrl+J` 줄바꿈을 기본으로 두고, 타임라인·상세 탭·세션 카드의 정보 계층을 정비한다. | 실제 Claude Code 다중 세션 환경에서 peer 소켓 메시지가 발신자 불명으로 오인되는 결함을 없애고, 안전 계약(11.1절)을 유지하면서 이동 단계를 1-step으로 줄인다. RQ-46, DC-50, M-36. |
| [x] IC-20 | Antigravity는 로컬 `transcript.jsonl` 스트리밍 관측과 하이브리드 전달(`wmux receive` 우선, 없으면 가드된 bracketed paste 폴백, `observe`/`submit` 모두 `limited`)을 사용하고, Codex 초대는 `CWD`+화면 흔적 단일 일치 자동 매칭 후 코드 폴백한다. 세션 별칭 변경(`session.rename`)은 불변 `session_id`를 유지한 채 별칭만 교체하며, tmux 이동 경로 검증은 한글 등 유니코드 세션명을 허용한다. | Antigravity 실사용 마찰(수동 복사·답변 미관측)과 Codex 반복 코드 입력, 한글 tmux 세션명 이동 차단 결함을 해소하되 안전 경계(자동 전달 금지, 유일 일치 검증, 포맷 메타문자 차단)를 유지한다. RQ-47, DC-51, M-37. |

## 3. 구성과 책임

```mermaid
flowchart LR
    U[사용자] --> T[TUI / 명령 클라이언트]
    T <--> D[관제 데몬]
    D <--> S[(로컬 SQLite)]
    D <--> P[메인 CLI 실행부]
    P --> V[구조화 명령 검증]
    V --> D
    D <--> A[서비스별 어댑터]
    A <--> N[기존 / 새 에이전트 CLI]
    D <--> X[tmux 연결부]
    X <--> N
    U --> N
```

| 구성 | 책임 |
| --- | --- |
| TUI·명령 클라이언트 | 입력·대상 선택·화면·클립보드·팝업·사이드바. DB 직접 쓰기와 완료 판단을 하지 않는다. |
| 관제 데몬 | 관리 대상, 작업·규칙, 정책 검사, 대상별 전송, 이벤트 정규화, 알림, 기록·복구를 소유한다. |
| 메인 CLI 실행부 | 선택한 서비스·모델로 대화하고 구조화 명령을 제안한다. 대상 상태는 데몬에서 조회한다. |
| 서비스 어댑터 | 네이티브 ID, 관측 이벤트, 응답 읽기, 메시지·중단·재개 등 검증된 기능을 제공한다. |
| tmux 연결부 | 명시한 서버의 pane 발견·미리보기·이동·새 pane 실행과 생존 확인을 담당한다. |
| 저장소 | 정책·가입 상태·대기열·규칙·선택된 답변 스냅샷·전송 기록을 보존한다. |

한 사용자 데몬을 기본 단위로 하고 UI는 한 번에 한 관제탑을 관리한다. RQ-44에 따라 목록 레이어에서 여러 관제탑의 메타데이터와 소속 세션을 조회하고 원하는 탑 또는 원래 CLI로 이동할 수 있다. `controller_id`로 자료를 구분하며 여러 관제탑의 동시 편집·일괄 지시는 이번 범위에 포함하지 않는다. UI를 닫아도 데몬과 이미 등록된 작업은 계속된다. 데몬 종료와 에이전트 종료는 별도 동작이다.

클라이언트 통신은 사용자 전용 Unix socket과 버전이 있는 요청·응답·이벤트 형식을 후보로 사용한다. 권한은 같은 OS 사용자로 제한하고 외부 네트워크 리스너는 첫 버전 범위에 포함하지 않는다. 메인 프로세스의 표준 입출력 스트림과 사용자 TUI 출력은 분리한다.

## 4. 기술 후보와 코드 경계

| 항목 | 후보·결정 상태 |
| --- | --- |
| 실행 파일 | Go 단일 바이너리 후보. 같은 바이너리가 TUI·데몬·hooks·CLI 하위 명령을 제공한다. |
| TUI | Bubble Tea 계열 후보. 한글 조합·여러 줄 입력·붙여넣기·포커스 유지·tmux 크기 변경을 Phase 0에서 검증한다. |
| 저장 | 로컬 SQLite + modernc.org/sqlite v1.61.1/libc v1.79.0을 기본 후보로 선택한다. WAL·CGo 비활성·복구/동시성 실증을 통과했다. 데몬 쓰기 직렬화·제품 스키마/migration·배포 환경 전체는 후속 검증이다. |
| 운영 환경 | 현재 실증 환경은 macOS arm64. 첫 검증은 이 환경을 기준으로 하고 지원 OS·CPU 표는 Phase 0과 배포 단계에서 확정한다. |
| 에이전트 연동 | 네이티브 메시지 인터페이스·hooks·구조화 스트림 우선. 전체 터미널 출력의 문자열 판별만으로 자동 실행을 허용하지 않는다. |

Bubble Tea는 터미널 UI 프레임워크이고 Charm은 스타일·구성 요소 도구를 제공한다. 채택만으로 한글 입력 품질이 보장되는 것은 아니므로 실제 검증을 선정 조건으로 둔다. [Bubble Tea](https://pkg.go.dev/charm.land/bubbletea/v2), [Charm](https://charm.land/).

SQLite WAL은 로컬 저장의 동시 읽기와 쓰기를 위한 후보이며, 운영 DB를 공유 네트워크 파일시스템에 두는 구성은 첫 버전에서 다루지 않는다. [SQLite WAL](https://www.sqlite.org/wal.html).

저장 드라이버 후보는 database/sql의 modernc.org/sqlite를 별도 `spikes/store/` 모듈에서 검증한다. CGo 없는 배포 빌드를 우선하되 현재 런타임 통과 환경은 macOS arm64로 제한한다. 버전을 고정하고 트랜잭션 rollback/재열기·foreign key/중복 ID·WAL의 읽기 snapshot/쓰기 병행·commit 뒤 프로세스 강제 종료와 재열기를 확인한다. 합성 상태 dispatching이 살아남는 것은 확인 가능하지만 외부 전송과 DB commit의 원자성을 뜻하지 않으므로, 재시작 때 이를 자동 재전송하는 코드는 실증에 넣지 않는다. driver의 libc 의존 버전은 해당 go.mod의 고정을 따른다. [driver 문서](https://pkg.go.dev/modernc.org/sqlite).

후보 제품 코드 경계는 다음과 같다. Phase 1에서 `internal/store/`·`internal/controller/`·`internal/providers/`·`internal/transport/`·`internal/daemon/`과 CLI `daemon`·`tower` 명령을 제품 코드로 구현했다(12.1~12.3절). 그 밖에 `cmd/wmux/`와 `internal/probe/`에 표준 라이브러리 기반 진단·실증 도구를, 별도 모듈 `spikes/tui/`에 데모 UI를 구현했다. `spikes/participation/`은 Python 기반 초대 결합·가입 세대 검증 fixture다. 나머지는 아직 제품 구현이 아니다. 스택 확정 시 경로를 동기화한다.

```text
cmd/wmux/                  CLI 진입점
internal/controller/       가입·명령·정책·작업·규칙
internal/store/            DB·마이그레이션·전송 기록
internal/transport/        로컬 클라이언트 통신
internal/tmux/             서버·pane·프로세스 결합
internal/providers/        공통 계약과 서비스별 어댑터
internal/planner/          메인 CLI 실행과 구조화 명령 검증
internal/tui/              화면·입력·탐색
internal/integrations/     알림·클립보드·초기 설정
```

## 5. 서비스 연동의 근거와 검증 경계

2026-11-04 초기 확인: 사용자가 Go 1.27.3과 Git을 준비했다. tmux 3.5a, Codex CLI 0.166.0, Claude Code 2.1.311, agy 1.4.5의 버전·도움말을 확인했고 초기 진단은 모델 호출 없이 수행했다. 이후 집 PC에서 Codex 격리 실증을 모델 호출 5회로 통과했다(5.3절). 집 PC의 agy는 처음에는 없었고 2026-11-05 프로젝트 캐시에 1.5.0을 준비했다. PATH 설치는 하지 않았다. [실증 기록](evidence/phase0/RESULTS.md)에 출처와 미실증 항목을 구분했다. 아래 표는 연동 후보이며 제품 지원 합격표가 아니다.

| 서비스 | 기존 세션 연결 후보 | 메인 에이전트 후보 | Phase 0에서 확인할 사항 |
| --- | --- | --- | --- |
| Codex | 네이티브 thread ID, 로컬 app-server 연결, `codex queue` | app-server의 대화·이벤트 인터페이스 | 기존 CLI와 같은 thread인지, 사용자 입력과 대기열 순서, 제출·시작 확인, 재연결 시 중복 방지. |
| Claude Code | SessionStart·UserPromptSubmit·Stop 등의 hooks, 해당 대화의 응답 읽기 | CLI의 구조화된 스트림 입출력 | 이미 실행 중인 세션에 hooks가 적용되는 시점, idle 상태를 깨우는 방식, 작업 완료·백그라운드 작업 구분, 원래 입력 보존. |
| Antigravity | conversation ID와 hooks, 해당 대화의 응답 읽기 | CLI의 `stream-json` 입출력 | 기존 세션 연결·깨우기, 종료 이유와 `fullyIdle`, 구조화 명령 반환, 원래 입력 보존. |

Codex 공식 문서는 app-server의 thread·turn 이벤트, 모델 목록 조회와 기존 세션 메시지 등록 명령을 제공한다. 메시지 등록 성공만으로 실행·완료를 확인한 것으로 보지 않는다. [OpenAI App Server](https://learn.chatgpt.com/docs/app-server), [Codex 개발 명령](https://learn.chatgpt.com/docs/developer-commands).

메타데이터 진단은 JSONL인 `app-server --stdio`를 사용한다. Unix socket은 WebSocket 프레이밍이 필요하며, Phase 0의 최소 클라이언트로 격리 app-server와 기존 공유 daemon의 테스트 fixture 연결을 확인했다. 임의의 기존 사용 pane 결합은 별도다. `app-server proxy`를 JSONL로 가정한 초기 실험은 시간 초과였으며 지원 근거에서 제외했다.

Claude 문서의 hooks와 구조화 입출력은 관측·연동 후보다. Stop에는 마지막 응답과 백그라운드 작업 정보가 있을 수 있지만, Stop 자체를 사용자가 맡긴 업무의 성공 판정으로 해석하지 않는다. [Claude hooks](https://code.claude.com/docs/en/hooks), [CLI reference](https://code.claude.com/docs/en/cli-reference).

Antigravity는 hooks에서 종료 이유·백그라운드 작업 상태를 제공하며 구조화된 다회차 입출력을 문서화한다. headless 대화를 시작하는 것과 이미 실행 중인 TUI에 붙는 것은 별도 검증이다. [Antigravity hooks](https://antigravity.google/docs/hooks), [headless 입출력](https://antigravity.google/docs/cli/headless/).

참고 구현 [AgentBridge](https://github.com/firejune/AgentBridge)의 README는 실행 중 세션에 전달하는 다음 통로를 기술한다(2026-11-04 확인, 미실증). 공식 문서에 없는 내부 인터페이스일 수 있어 버전 변화에 취약하다고 보고, Claude·Antigravity 실증의 출발점으로만 사용한다.

- Claude Code·Desktop: 실행 중 세션의 메시지 소켓(`peerProtocol 1`)에 직접 전달한다. 소켓 위치·활성화 조건·터미널 CLI 지원 여부는 문서에 없다.
- Antigravity: 로컬 `language_server` 또는 `agy --hub`에 ConnectRPC로 연결한다. 작업 중에는 `SendAgentMessage`로 시스템 메시지를 넣고, idle 세션은 빈 `SendUserCascadeMessage`로 깨운다. agy TUI 지원 여부는 문서에 없다.
- Codex Desktop: `CODEX_HOME/ipc/ipc.sock`으로 진행 중 turn에 steer한다. wmux는 사용자가 명시하지 않은 진행 중 작업 변경을 피하므로(8절) app-server 대기열을 우선한다.
- AgentBridge는 Codex를 `approvalPolicy: never`·전체 접근 권한으로 연다. wmux는 전달을 위해 대상의 승인·권한 설정을 바꾸지 않는다.

Claude의 다음 실증은 현재 터미널 CLI가 자체 fixture의 `~/.claude/sessions/<pane_pid>.json`에 `sessionId`·`peerProtocol`·`messagingSocketPath`를 제공하는지 확인한다. AgentBridge의 [sessions.py](https://github.com/firejune/AgentBridge/blob/f766d7489e42862245ed4eee99584e80cb071117/skill/agent-bridge/scripts/sessions.py)·[bridge.py](https://github.com/firejune/AgentBridge/blob/f766d7489e42862245ed4eee99584e80cb071117/skill/agent-bridge/scripts/bridge.py)가 근거이며 공식 지원 계약은 아니다. 첫 확인은 모델 호출·키 파일 읽기·소켓 전달 없이 진행한다. CLI 로그인 상태는 CLI 명령의 상태 필드만 확인하고 계정 식별자는 보존하지 않는다. 신뢰 확인 화면에는 응답하지 않으며, 테스트 CLI에만 safe-mode·도구 비활성화를 적용해 사용자 설정과 hooks를 실행하지 않는다.

공식 [Channels](https://code.claude.com/docs/en/channels-reference)는 MCP 서버의 알림으로 세션에 메시지를 넣는 별도 후보지만 연구 미리보기이며 사용자 정의 채널의 별도 활성화가 필요하다. 기존 세션 무중단 결합·입력 보존을 검증한 근거로 취급하지 않는다.

2026-11-05 사용자 승인 후 해당 테스트 폴더만 Claude에서 신뢰했고, 실제 터미널 fixture의 PID·sessionId·cwd 일치, peerProtocol 1·소켓 존재·idle 상태를 모델 호출 없이 확인했다. 후속 실증은 `spikes/claude/probe.py`에 둔다. 초기 직접 입력 답변과 native idle을 확인하고 한글 초안을 남긴 뒤, 그 fixture의 로컬 메시징 전용 key만 메모리에서 읽어 auth/user NDJSON을 보낸다. CLI 로그인 토큰·Keychain을 직접 읽거나 재사용하지 않는다. 소켓 EOF는 접수·실행 성공으로 처리하지 않고, 정확한 fixture transcript에서 입력·답변과 native idle, 초안 보존·비병합을 추가 확인한다. 소켓 전송 이후 불명 상태는 재시도하지 않는다. 도구·hooks·MCP는 테스트 CLI에만 비활성화하며 전역 설정은 변경하지 않는다.

같은 날 실제 모델 호출 2회로 직접 입력과 peer 소켓 입력·답변·native idle, 한글 초안 보존·비병합을 확인했다. 다만 보낸 msg_id가 관측한 transcript의 uuid/msg_id 필드에 그대로 유지되는 근거는 없어 `automatic_delivery=limited`로 판정한다. EOF를 접수 확인으로 승격하거나 자동 재전송하지 않는다. 작업 중 전달 순서·초안 원문 제출·hooks 재적용·질문/권한/실패 조합은 아직 확인하지 않았다. [Claude peer 실증](evidence/phase0/claude-peer-home.json). fixture 프로세스는 종료하고 소량의 테스트 대화 기록은 CLI의 자체 기록에 남겼다.

후속 조사에서 같은 fixture의 user 기록에 `origin.kind=peer`, `origin.msg_id`, `origin.verifiedPeerPid`와 별도의 native `uuid`, `turnPosition`이 있음을 확인했다. 첫 실증의 제한 판정은 최상위 uuid/msg_id만 본 검사 범위에 따른 것이며, 전송 ID가 저장되지 않는다고 단정하지 않는다.

확장 실증 `--extended`는 보낸 msg_id·로컬 송신 PID·session ID를 해당 origin과 대조하고 단일 native user UUID를 접수 근거로 고정하는 경로를 확인한다. 답변은 같은 session의 parentUuid 연결과 assistant의 `stop_reason=end_turn`으로 이 user 기록에 결합한다. 누락·중복·다른 PID·끊긴 연결은 접수/완료로 승격하지 않는다. 보존된 한글 초안의 원문 제출, native working 상태 중 peer 전달, 서로 다른 native turn/assistant ID의 응답 순서를 추가 확인한다. 이는 합성 turn의 응답 종료 검증이며 일반 업무 완료·질문·권한·실패의 검증은 별도다. 소켓 기록 이후 불명 상태는 계속 자동 재전송하지 않는다. 관련: IC-05, IC-06, IC-07, IC-09, M-04, M-07, M-10, M-31.

2026-11-05 확장 실증을 모델 호출 5회로 통과했다. origin.msg_id와 확인된 송신 PID → native user UUID → parentUuid/end_turn 답변 연결을 확인했다. 한글 초안은 원문 그대로 제출됐고, native busy 상태에서 보낸 peer 지시는 기존 응답을 끝낸 뒤 별도 turn 5에서 응답했다(기존 turn 4). [확장 결과](evidence/phase0/claude-peer-extended-home.json)의 판정은 peer_extended_verified / candidate다. 초기 limited 결과는 당시 검사 범위의 이력으로 남긴다. hooks 적용 시점·질문/권한/실패·임의 기존 사용자 세션과 제품의 복구·재전송은 아직 미실증이다.

도구 사용이 포함된 답변의 parent 연결에서는 `type=user`인 네이티브 `tool_result`를 새 사람 입력과 구분한다. 도구 결과만 있는 메시지이고 각 `tool_use_id`가 부모 assistant의 실제 tool_use와 일치할 때에만 원래 입력까지 거슬러 올라간다. 다른 사람 입력·혼합 메시지·알 수 없는 도구 ID는 건너뛰지 않는다. 실패 fixture에서 발견한 답변 결합 누락의 수정이며, 오류 도구 결과 뒤 `end_turn`을 업무 성공으로 해석하는 변경은 아니다.

2026-11-05 재개 실증 계획: Antigravity는 공식 manifest의 archive SHA512를 먼저 검증한 캐시 바이너리로 버전·도움말·`models`를 확인한다. 메타데이터 실증은 프롬프트를 제출하지 않고, 모델 목록 성공을 기존 대화 결합·자동 전달 성공으로 확대하지 않는다. CLI의 자체 인증만 사용하며 계정·토큰과 오류 원문은 증거에 기록하지 않는다. 숨은 `--hub`와 ConnectRPC는 제공 여부와 자체 fixture 결합을 확인하기 전까지 미지원/불명으로 둔다. 첫 `models`는 sandbox의 로컬 포트 bind 차단으로 실패했으나 승인된 실행에서 6개 모델 조회를 성공했다. 이 결과는 인증 조회 가능성의 근거이며 모델 실행·사용 한도는 별도다.

Claude hooks 실증은 `--safe-mode`가 hooks까지 끄므로 별도의 `--restricted --setting-sources '' --strict-mcp-config` fixture를 사용한다. 명시적 `--settings`에 자체 수집기만 등록하고, 도구 목록을 제한한다. 수집기는 명시한 session ID·cwd만 허용하고 이벤트 종류·네이티브 ID·종료 이유·백그라운드 작업 유무 등 필요한 필드만 보존한다. CLI transcript와 Stop 시점의 기록 순서를 비교하며 Stop/idle만으로 논리적 업무 완료를 확정하지 않는다. 질문·권한·실패는 관측된 근거로 구분하고, 미실행 조합은 남긴다. 기존 사용 세션의 설정은 변경하지 않는다. 관련: IC-05, IC-06, IC-07, M-02, M-04, M-07, M-33.

메인 구조화 출력 실증은 가상 ID `session-A`·`session-C`·`run-A-1`만 입력한다. 고정한 원본 실행의 업무 완료 후 마지막 답변을 전달하는 계획을 JSON Schema로 받고 ID·동작·조건·추가 필드를 별도 검증한다. 실제 예약 등록·전송은 하지 않는다. Claude는 `--restricted --tools ''`로 일반 도구를 제거하고, Antigravity는 세션별 `toolPermission=strict`와 headless의 미승인 도구 차단을 후보로 확인한다. Codex는 설치본의 `exec --output-schema --ephemeral --ignore-user-config --ignore-rules --sandbox read-only`와 shell·앱·플러그인·브라우저·하위 에이전트·hooks 기능 끄기를 사용한다. 기존 인증은 CLI가 처리하고 공유 daemon은 조작하지 않는다. 응답 형식 검증과 CLI의 실제 도구 제한은 별도 판정이며, 도구가 실행됐거나 제한 근거가 부족하면 완전한 메인 경로로 표시하지 않는다. 관련: RQ-21, RQ-22, RQ-23, RQ-36, IC-02, IC-06, M-01, M-30, M-33.

Antigravity 실제 TUI는 모델 0회로 테스트 폴더의 workspace 신뢰 화면·자체 PID의 리스너 2개를 확인했다. 사용자가 2026-11-05 `~/project/wmux/.cache/phase0-codex/proj`만 신뢰하도록 허용했다. 내부 서버 플래그를 넣은 별도 app_data_dir 실행은 RPC를 제공했지만 실제 TUI 입력이 나타나지 않아 모델 0회로 중단했다. 다음 실증은 공개 terminal 플래그·격리 tmux·자체 PID 포트를 사용한다. 최초 대화 목록이 비어 있지 않으면 모델 호출 전에 중단하며, 빈 자체 프로세스에서 생긴 대화만 결합한다. 신뢰 화면에는 정확한 경로와 Yes 선택을 확인한 경우에만 응답한다. 다른 서버의 토큰을 가져오거나 로그인 토큰을 직접 읽지 않는다. 입력 초안과 시스템 메시지/깨우기 요청을 구분하고, 접수·응답 종료·업무 완료를 별도 판정한다.

첫 재개 시점 판정: Claude hooks의 시작·입력·Stop 결합과 프로젝트 watcher 갱신을 확인했다. 명시적 `--settings` 수정은 실행 중 반영되지 않았다. 권한/질문은 모두 waiting·PermissionRequest일 수 있어 도구 종류를 함께 사용하며, 권한 Esc 취소의 Stop 부재와 Read 실패 후 Stop 발생을 구분한다. Claude·Antigravity의 고정 headless 계획 반환은 통과했고 당시 Codex는 native error item 원인 불명으로 전체 경로를 미검증으로 두었다. Antigravity 일반 TUI는 401이며 자체 PID argv·자체 시작 로그에도 사용할 CSRF 필드가 없었다. 기존 TUI 자동 전달 자격은 부여하지 않는다. 구체적 증거는 [재개 실증](evidence/phase0/RESULTS.md#2026-11-05-재개-실증)에 둔다.

추가 조사에서는 설치본의 `writeDiscoveryFile`과 pid/httpPort/httpsPort/lsVersion/csrfToken 메타데이터 형식을 출발점으로 사용한다. 계정 인증 파일과 분리된 discovery 후보만 읽고, 새 자체 fixture 시작 이후의 일반 파일·현재 사용자 소유·PID·실제 리스너 포트 일치를 확인한 경우에만 로컬 CSRF를 메모리에서 사용한다. 다른 PID·오래된 파일·소유권/포트 불일치·여러 상충한 후보는 결합하지 않는다. 값이 없는 경우 계정 재로그인으로 해결된다고 안내하지 않고 로컬 연결 지원 불명으로 남긴다. 이는 내부 버전별 실증 경로이며 공식 지원 계약으로 표시하지 않는다.

설치본에 자식 프로세스용 `ANTIGRAVITY_LS_ADDRESS`·`ANTIGRAVITY_CSRF_TOKEN` 이름이 있어, 자체 TUI의 프로젝트 hook 자식에게 실제로 제공되는지 추가 확인한다. 공개 hooks 설정은 테스트 프로젝트의 기존 파일을 보존·복원하는 범위에서만 적용한다. hook은 부모 프로세스 계보가 명시한 자체 TUI PID에 닿고 workspace가 정확히 일치할 때만 수집한다. SessionStart·PreInvocation을 대조하고 PreInvocation은 terminate로 차단한다. 환경 전체와 인증값은 기록하지 않고 지정한 필드의 존재·대화 ID 일치만 남긴다. 로컬 주소가 loopback이며 그 포트를 자체 PID가 소유한 경우만 읽기 전용 RPC를 시도한다. hook 활성·차단이 실제로 확인되기 전에는 모델 0회라고 단정하지 않는다. 이 경로가 없으면 전송 권한을 부여하지 않는다.

hook 자식의 연결 필드 부재를 일반 명령 자식에도 곧바로 적용하지 않는다. 추가 실증에서는 모델 입력 1개로 자체 진단 명령만 요청하고, PreToolUse가 정확한 CommandLine·Cwd의 run_command만 허용하며 다른 도구/명령은 거절한다. 진단은 동일한 부모 PID·프로젝트·대화 ID 범위를 검사하고 연결 필드 존재와 소유 포트의 읽기 전용 RPC 결과만 기록한다. 계정 인증값·환경 전체를 출력하지 않고 종료 시 프로젝트 hook을 원복한다.

실제 1.5.1의 run_command는 요청한 Cwd를 도구 인자에서 생략했다. 명령 gate는 고정한 실행 파일/인자 토큰만 허용하고, Cwd가 있으면 정확한 프로젝트여야 한다. Cwd가 없을 때는 hook의 단일 workspace 일치와 실행 자식의 실제 cwd를 각각 검사한다. 셸 연산자·추가 인자·다른 디렉터리는 거절한다. PreToolUse 설정은 일반 이벤트의 직접 handler 배열과 달리 matcher/hooks 구조가 필요하며, 이를 TUI에서 확인한 뒤에만 입력한다.

자체 명령 자식에서 로컬 주소·CSRF·agentapi 제공과 자체 TUI 소유 포트의 GetCascadeTrajectory HTTP 200을 확인했다. hook 자식에는 이 필드들이 없으므로 두 실행 경로를 구분한다. strict 모드에서는 auto_approve hook 뒤에도 native 권한 화면이 나타났다. 테스트는 정확한 단일 명령·gate 결과·PID/시작 시각·선택을 대조한 뒤 그 명령만 승인했으며 영구 권한은 추가하지 않았다.

다음 전달 실증은 명령 자식이 해당 로컬 연결 정보를 메모리에서만 유지하는 자체 bridge를 시작하는 방식이다. bridge는 임시 디렉터리의 사용자 전용 Unix socket(0600)으로만 요청을 받고, 고정한 대화 ID의 읽기와 미리 정한 메시지 1회만 허용한다. snapshot/send마다 TUI PID/시작 시각·포트 소유권을 재검사한다. 고정 CID/전용 socket을 검증한 로컬 quit은 소유 TUI가 사라져도 자체 worker만 종료한다. native agentapi send-message를 1회 호출하고 전송 후 불명은 재시도하지 않는다. 대화의 입력 step·마지막 답변·idle과 한글 초안의 원문 제출을 대조한다. bridge는 자체 프로세스만 종료하고 프로젝트 hook을 복원한다. 계정 인증 파일·다른 프로세스의 로컬 키·클라우드 Remote Control을 사용하지 않는다. 이 fixture의 bootstrap 승인은 임의 사용 세션의 무인 참여 구현과 별개다.

작업 중 전달은 별도 --during-work fixture에서 확인한다. bootstrap 이후 숫자 순서/종료 표식의 직접 입력을 1개 제출하고, bridge가 전송 직전에 같은 대화의 RUNNING 상태를 읽은 경우에만 고정 메시지를 1회 보낸다. native 응답은 plannerResponse.response를 bootstrap의 고정 답변과 대조해 식별한다. 종료된 자체 대화 DB와 설치본 descriptor에서 response(필드 1)와 modifiedResponse(필드 8)가 같은 답변을 중복 저장함을 확인했다. bootstrap의 modifiedResponse가 있으면 같은 값인지 검사하고 thinking/metadata는 답변 결합에 쓰지 않는다. 원래 답변의 전체 숫자/종료 표식·peer 답변 순서·초안 보존/원문 제출을 확인하며, 상태가 먼저 바뀌면 전송 전에 멈춘다. 총 fixture 입력은 4개이며 이 결과를 도구/권한/질문 대기 조합의 통과로 확대하지 않는다.

Codex 추가 진단에서 native error item의 정확한 원인은 의도적으로 `code_mode_host`를 끈 상태의 Code Mode 비활성 알림이었다. 이 기능을 다시 켜서 오류를 감추지 않는다. 설치본의 정확한 고정 알림·실제 비활성 구성·도구 사용 0·유효한 계획/종료 결과를 모두 대조한 경우에만 예상된 제한 알림으로 분류한다. 다른 문장·다른 구성·알 수 없는 native 오류는 계속 미검증/실패로 둔다. 기존 오류 원문은 저장하지 않고 해시와 분류 근거만 증거에 남긴다.

Claude 추가 경계 실증은 API 실패와 백그라운드 작업을 분리한다. API 실패는 별도 CLAUDE_CONFIG_DIR·더미 API key·자체 loopback HTTP 실패 fixture만 사용해 StopFailure와 Stop 부재를 확인한다. 실제 계정 인증값은 읽거나 이 endpoint에 보내지 않으며 이 구성을 제품 인증 경로로 채택하지 않는다. 백그라운드 fixture는 기존 CLI 인증으로 입력 1개를 제출한다. 자체 대기용 child 명령 하나와 run_in_background=true만 hook에서 허용하고, Stop의 배경 작업 ID/종류/상태와 종료 답변을 함께 관측한다. TUI를 먼저 정리한 뒤 명시적으로 소유한 child만 종료해 자동 후속 turn을 막는다. 종료 답변·idle만으로 업무 완료를 확정하지 않는다.

이전 관측 결과: 배경 fixture의 Stop은 shell task 1개/running을 포함했고 native backgroundTaskId·입력·종료 답변에 결합됐다. Stop 직후 최종 transcript가 아직 보이지 않을 수 있어 제한 시간 동안 재검사한다. 로컬 HTTP 400의 print 모드는 StopFailure 없이 `subtype=success, is_error=true`·종료 코드 1이었다. headless는 is_error가 우선이며 StopFailure를 전제로 삼지 않는다. 이후 TUI API 오류·배경 종료/재개는 아래 실증과 RESULTS의 후속 결과를 따른다. cron 생성/삭제와 Stop의 후속 결과는 아래에 구분한다.

다음 경계 실증은 동일한 자체 loopback HTTP 400을 별도 TUI에서 사용한다. 새 CLAUDE_CONFIG_DIR·더미 API key·사용자/프로젝트 설정 제외·도구/MCP 제한을 유지하고, CLI의 auth status가 api_key인지 먼저 확인한다. 신규 설정의 초기 화면 처리는 자체 설정 안에 한정하고, 폴더 신뢰는 앞서 허용한 정확한 테스트 경로만 다룬다. 수집 근거는 자체 요청 수·원본 입력 UUID·native API 오류 표식·hook 종류·registry 상태이며 계정값과 원문 화면은 저장하지 않는다. StopFailure가 없더라도 관측 사실을 보존하고 오류를 완료로 표시하지 않는다.

배경 종료 후 재개 실증은 자체 child를 파일 신호로 제어한다. 첫 Stop에서 running·child 생존을 확인한 뒤에만 종료 신호 파일을 작성하고, 완료 알림의 task ID·native 후속 입력/답변·추가 Stop을 대조한다. 자동 후속 추론이 생길 수 있음을 모델 호출 허용 범위에 포함하고, 수동 입력 수와 자동 후속 turn 수를 구분해 기록한다. 테스트가 끝나면 TUI를 먼저 종료한 후 자체 child만 정리한다. 이 실증의 통과는 일반 업무 성공이나 cron 전체 지원을 뜻하지 않는다.

Claude 질문 대기 중 전달 실증은 AskUserQuestion만 허용한 자체 세션에서 수행한다. 정확한 PID·시작 시각·sessionId·cwd·peerProtocol 1과 소켓/키 소유권을 확인해 next 메시지 1개만 전송한다. 전송 후에도 질문·waiting이 유지되는지 확인하고 테스트 선택지 Alpha에만 답한다. 원래 질문 답변과 peer 답변은 각각 원본 입력 UUID·native turn·Stop으로 결합해 순서를 대조한다. 접수 기록이 질문 해소 뒤에 생길 수 있으므로 소켓 EOF나 즉시 transcript 부재를 접수 성공/실패로 확정하지 않고 자동 재전송하지 않는다.

최초 질문 fixture의 restricted 구성에는 peer 인터페이스가 없어 전송 0회로 중단했다. 사용자/프로젝트 설정 소스 제외·명시적 hooks·도구 목록·MCP 제한을 유지한 일반 native 구성에서 hooks와 peerProtocol 1의 동시 제공을 모델 0회로 확인했다. 이후 질문 입력 전에도 해당 메타데이터를 먼저 확인해 불필요한 모델 호출을 막는다. 이 구성 차이를 모든 CLI 모드의 공통 지원으로 확대하지 않는다.

질문 대기 상태에서 보낸 next 메시지는 질문 해소 뒤 `queue-operation.remove/reason=absorbed_mid_turn`과 `attachment.type=queued_command`로 현재 turn에 흡수됐다. 원래 질문의 답변/Stop은 있지만 별도 native peer user·turn·답변은 없었다. 첨부의 인증된 origin/msg_id/source_uuid/delivery_id를 별도로 인식하되 독립된 접수·업무 시작으로 승격하지 않는다. 해당 버전/구성의 waiting 상태에는 자동 전송 자격을 주지 않고 관제의 로컬 대기열에 보류하는 안을 적용한다. 상태 경합 중 이미 전달된 경우에는 결과 불명으로 보존하며 자동 재전송하지 않는다. idle/working에서의 기존 실증을 이 조합의 성공으로 확대하지 않는다.

2026-11-06 권한 승인 후 유지 실증 계획(43070ce 이후): 기존 Esc 취소 실증을 반복하지 않고, `--approve-permission-once`의 명시적 fixture에서 Bash `/usr/bin/true` foreground 첫 요청만 ask하고 나머지 명령/반복은 deny한다. 원본 prompt/부모 chain·tool ID·자체 TUI PID/시작 시각·waiting·일회 Yes 선택을 확인한 뒤 Enter 한 번으로 승인한다. next peer는 waiting에서 한 번만 보내며 재전송하지 않는다. 성공 tool_result/PostToolUse·원본 답변/Stop과 peer의 독립 turn/답변 또는 현재 turn 흡수를 각각 결합한다. 둘을 합쳐 하나의 완료로 표시하지 않는다. 자체 테스트 프로젝트와 tmux만 사용하고 영구 권한/전역 설정은 바꾸지 않는다. 입력 시도는 원본 1개와 peer 1개이며 실제 모델 HTTP 요청 수와 구분한다. waiting의 제품 자동 전달 자격은 계속 보류다. M-04, M-07, M-31.

2026-11-06 권한 waiting 추가 실증 계획: 현재 PC의 같은 Claude 2.1.311에서 모델 0회로 hooks/peerProtocol 1을 확인했다. Bash `/usr/bin/true` 한 번만 요청하는 자체 입력과 next peer 1개로 권한 화면 보존·Esc 취소·native 오류 tool_result·peer의 독립 접수/첨부/보류를 구분한다. 명령은 승인하지 않고 재전송·재시도하지 않는다. 소켓 EOF를 접수로 올리지 않으며 원래 업무 취소를 전달 성공의 근거로 쓰지 않는다. 이 fixture는 waiting의 기본 로컬 보류 정책을 완화하지 않는다. M-04, M-07, M-31.

권한 waiting 실제 결과: [현재 PC 관측](evidence/phase0/claude-permission-peer-current.json)에서 next 메시지는 권한 화면을 유지했고 Esc 취소 뒤 별도 peer turn 2의 입력/답변/Stop이 생겼다. 원래 turn 1은 취소됐고 종료 답변이 없다. 최초 보고서의 session 전체 Stop과 원래 입력 완료를 구별하도록 결합기를 보강했으며 [재생](evidence/phase0/claude-permission-peer-bound-current.json)에서 원본 결합 false·peer 결합 true를 확인했다. 입력 2개·종료 답변 1개, 자동 재전송 없음·명령 무실행·TUI 정리 완료다. 질문의 흡수와 다르지만 원래 업무 취소가 전제이므로 권한 waiting 자동 전달도 계속 로컬 보류한다. 일반 도구·cron·상태 경합의 보류/복구는 미실증이며 일회 승인 후 결과는 아래에 구분한다.

권한 일회 승인 후 결과: [실제 관측](evidence/phase0/claude-permission-approval-current.json)에서 같은 2.1.311의 권한 화면/waiting은 peer 전송 뒤에도 유지됐다. 정확한 첫 `/usr/bin/true`를 일회 Yes로 승인한 뒤 동일 tool ID의 성공 tool_result와 PostToolUse를 확인했다. 그러나 peer는 별도 user/turn이 아닌 queued_command 첨부로 현재 turn에 흡수됐다. [모델 0회 재생](evidence/phase0/claude-permission-approval-bound-current.json)은 원본 입력 → 도구 호출 → 성공 결과 → peer 첨부 → peer 토큰 답변/Stop의 부모 관계·순서를 확인했다. 마지막 답변은 원본 입력에 결합됐지만 원래 기대 토큰은 없었다. `original_reply_and_stop_bound=false`, `peer_reply_and_stop_bound=false`, `absorbed_reply_bound_to_original_turn=true`를 구분한다. 도구 실행 성공이나 이 Stop을 원본/peer 각각의 업무 완료로 올리지 않는다. 입력 2개·실제 종료 답변 1개·재전송 0이며 자체 TUI/서버를 종료하고 PID 소멸도 확인했다. 기본 waiting 보류를 유지한다. 일반 권한 승인 조합 전체의 합격이 아니다. M-04, M-07, M-31.

2026-11-06 전송 직전 경합 계획(dea3db9 이후): Claude Phase 0의 auth/user NDJSON 쓰기 경로를 공통 실증 helper로 분리하고 처음/연결 뒤 재검사와 쓰기 시작 여부를 기록한다. 원래 probe는 idle 또는 명시한 working 상태·고정 session/pane PID/시작 시각·endpoint를 재검사한다. 별도 합성 Unix socket에서 waiting/대상 교체가 마지막 관측 전에 보이면 쓰기를 차단하고, 마지막 관측 뒤 waiting으로 바뀌거나 쓰기 뒤 응답이 유실되면 unknown으로 남긴다. EOF는 native 접수로 올리지 않고 transcript origin/msg_id/PID 접수는 기존 결합기로 별도 확인한다. 합성 fixture는 native 원자적 조건부 전송 지원이나 제품 daemon/영속 복구를 입증하지 않는다. 추가 실제 provider/model 제출 없이 경계를 확인한다. M-04, M-09, M-31.

경합 결과: `peer_transport.py`를 기존 idle/working probe와 [자체 Unix socket 실증](evidence/phase0/claude-peer-write-races-current.json)이 함께 사용한다. 처음/연결 뒤 보인 waiting과 합성 대상 세대 교체는 user frame 0개·write_started=false/not_sent로 차단됐다. 최종 상태 읽기 뒤 waiting으로 전환한 경우에는 idle 관측 두 번 뒤에도 frame 1개가 waiting 상태의 수신측에 도착했다. EOF·응답 시간 초과·예상 밖 응답은 모두 delivery_unknown이며 native 접수/독립 turn의 근거가 아니다. 모의 부분 쓰기 실패도 쓰기 시작으로 분류한다. 즉, 현재의 관측 재검사만으로 상태 확인과 전송 사이 경합을 없앴다고 보장할 수 없다. native 원자적 조건부 전송 인터페이스의 존재/부재는 이 합성 실증으로 판정하지 않는다. 실제 waiting 흡수 제한과 함께 IC-15의 지원 범위 미확정을 유지한다. 새로운 제품 전송 담당자/DB/재시작 복구는 구현하지 않았다. 실증 7개·모델/provider 제출 0·자체 thread/socket/directory 정리를 확인했다. M-04, M-09, M-31.

2026-11-06 cron 실증 계획(0bac739 이후): [공식 세션 예약 문서](https://code.claude.com/docs/en/scheduled-tasks)의 CronCreate/CronDelete를 출발점으로 사용한다. 기존 신뢰 테스트 프로젝트의 새 TUI·명시 settings·CronCreate/CronDelete 도구 제한에서 이틀 뒤의 고정 cron/prompt·recurring=false·durable=false/default의 최초 요청만 허용하고 다른 도구/재요청은 거절한다. 입력 1개로 생성 tool ID/native job ID·답변/Stop·session_crons=1을 대조하고 입력 1개로 해당 ID만 삭제해 후속 답변/Stop·session_crons=0을 확인한다. Stop이 있어도 예약이 남으면 전체 업무 완료를 추론하지 않는다. 실제 발화/복구나 native cron을 wmux 예약 대기열과 동치로 보지 않는다. 소유 TUI/서버만 정리하며 사용자 전역 설정을 바꾸지 않는다. M-07, M-31.

cron 실제 결과: 같은 Claude 2.1.311에서 [생성/삭제 관측](evidence/phase0/claude-cron-stop-initial-current.json)은 입력 2개·답변 2개·native job ID 하나와 두 tool_result/PostToolUse를 결합했다. 첫 답변/Stop에는 session_crons=1, 동일 ID 삭제 뒤에는 0이었다. [모델 0회 재생](evidence/phase0/claude-cron-stop-bound-current.json)은 입력→각 도구 호출/성공 결과→해당 답변/Stop의 순서와 소유권을 대조했다. 예약이 남은 Stop은 전체 업무 완료가 아니며 삭제 뒤 개수 0만으로도 일반 업무 성공을 추론하지 않는다. 예약은 실제 발화 전에 삭제했다. 초기 보고서의 종료 직후 PID 검사는 false였지만 재검사에서 프로세스 소멸을 확인했고, 후속 코드는 3초 한도 내에서 종료를 기다린다. 이 정리 보강은 추가 모델 호출 없이 검증했다. cron 발화·재시작 복구·wmux 제품 예약 엔진은 미검증이다. M-07, M-31.

Antigravity bridge 결과 불명 실증 계획(5016fc8 이후): helper 시작 전의 확정 차단은 `not_sent`, helper 프로세스를 시작한 뒤에는 종료 코드 0/오류/시간 초과만으로 접수를 확정하지 않고 `unknown`으로 반환한다. 동일 worker에서는 전송 시도 장벽을 유지하고 snapshot/quit만 계속 허용한다. 응답 유실 후 재요청도 자동 재전송하지 않는다. worker 재시작으로 메모리 장벽이 사라지는 한계는 합성 fixture로 재현하고, native dispatch ID/idempotency·영속 전송 기록을 검증한 것으로 확대하지 않는다. CLI/계정·실제 모델 없이 자체 loopback/helper/Unix socket만 사용한다. Phase 1의 영속 `dispatching` 기록과 재시작 일시정지 계약은 유지한다. M-04, M-10, M-31. 로컬 `quit`은 고정 CID/전용 socket 검증 뒤 worker 자체만 종료하므로 native 소유 프로세스가 사라져도 허용한다. snapshot/send는 계속 소유 PID/시작 시각/포트를 검사한다.

bridge 장애 결과: [합성 8개](evidence/phase0/antigravity-bridge-faults-current.json)는 helper 시작 전 상태 변경·실행 파일 소실·소유 PID 종료를 `not_sent`로, 시작 뒤 코드 0/2·시간 초과·socket 응답 유실을 `unknown`으로 구분했다. `BridgeCallError`는 전송 결과와 `attempted`를 보존하고, 응답 자체가 없으면 `unknown`/attempted=null이다. 같은 worker의 중복은 새 helper를 시작하지 않는다. owner 종료는 소유권 검사에서 계속 막힌다. snapshot은 소유권이 유효할 때만 유지하고 quit은 로컬 정리를 허용한다. worker 재시작은 같은 합성 dispatch를 다시 실행해 메모리 장벽이 영속 멱등성이 아님을 확인했다. 따라서 Phase 1의 영속 dispatching·재시작 일시정지 계약을 유지한다. 실제 provider 접수·native idempotency·제품 복구 합격이 아니다.

Antigravity 메타데이터 근거: [바이너리 이력](evidence/phase0/antigravity-binary-provenance-current.json)에서 1.5.0 archive의 SHA256 `e61679b8ba54abae9a56534208e21f65e1dede6e4eb0144dbd64535f42d07724`가 조회 전후에 1.5.1 archive의 `5ce7fbe126eb9abdc78634332a0a1bdd428327fba37ef7d1aeba7553eec55f3f`로 바뀐 것을 확인했다. 교체 주체/정확한 명령 시점은 원자적으로 관측하지 않았다. [현재 1.5.1 검증](evidence/phase0/antigravity-metadata-stable-current.json)은 archive SHA512·추출 바이너리 일치·명령 전후 해시를 모두 통과했다. metadata.py는 검증한 archive의 원본 digest를 기준으로 각 명령 전후를 검사하고 변경/소실이면 metadata_artifact_changed/인증 unknown으로 내린다. native helper 도움말에는 recipient/content와 title만 확인했으며 구조화 dispatch/idempotency 옵션은 문서화된 것으로 확인하지 못했다. 도움말 부재를 backend 전체의 불가능 판정으로 쓰지 않는다. 설치 CLI 1.4.5와 이 캐시는 별도다.

2026-11-06 Antigravity 인증 인터페이스 계획(53adbef 이후): [공식 CLI 명령](https://antigravity.google/docs/cli/reference)과 [인증 문서](https://antigravity.google/docs/install/) 및 검증한 캐시 1.5.1의 공개 --help에서 실제 하위 명령을 추출한다. 상태 전용 경로를 광고하지 않으면 임의 auth/status를 실행하지 않는다. 새 감사는 version/help 및 광고된 인증 관련 root의 help만 허용하고 실제 인증 조회/로그인/로그아웃·프롬프트는 실행하지 않는다. [공식 업데이트 opt-out](https://antigravity.google/docs/cli/troubleshooting)의 AGY_CLI_DISABLE_AUTO_UPDATE=true를 메타데이터 자식 프로세스 환경에만 적용하고 전후 바이너리 해시 검사도 유지한다. 이전 cache 교체의 정확한 원인/주체는 확정하지 않는다. 환경 설정이나 shell/PATH·설치본을 바꾸지 않으며 전체 인증/모델 준비는 계속 별도 판정한다. M-31, M-33.

인증 인터페이스 결과: [1.5.1 공개 도움말 감사](evidence/phase0/antigravity-auth-interface-current.json)는 archive SHA512와 바이너리 SHA256을 확인하고 version/help만 실행했다. 공개 root 13개에 auth/login/account/whoami/status가 없었고 인증 상태 조회는 0회다. 설명/예시의 단어를 실제 명령으로 해석하지 않으며, 광고되지 않은 명령을 시도하지 않는다. authentication=unknown을 유지하고 숨은/비공개 인터페이스의 부재로 확대하지 않는다. 공유 메타데이터 runner는 version/help/models/help-topic만 허용하고 자식에 update opt-out을 전달한다. [호스트 조회](evidence/phase0/antigravity-metadata-optout-current.json)는 모델 6개와 전후 해시 일치를 통과했지만 [sandbox 조회](evidence/phase0/antigravity-metadata-optout-sandbox-current.json)는 models 종료 코드 1이었다. 환경 차이를 계정 로그아웃으로 취급하지 않는다. 모델/provider 입력·추가 로그인·shell 설정 변경은 0회이며, 이전 바이너리 교체의 원인은 여전히 미확정이다. M-31, M-33.

2026-11-06 bridge bootstrap 계획(e511a36 이후): 별도 Phase 0 bridge의 부모는 fork PID 반환만으로 준비 완료를 선언하지 않는다. private parent/child pipe로 listen 완료·worker PID·고정 CID·소켓 dev/inode를 확인한 뒤 반환한다. bootstrap은 private directory/미사용 경로·loopback endpoint/포트·소유 PID/시작 시각을 확인한다. 기존 파일/소켓/symlink는 보존하고 준비 실패 worker는 자체 PID만 회수한다. 종료 시 현재 경로의 dev/inode/type이 처음 만든 소켓과 같을 때만 unlink한다. 새 registry/데몬/가입 DB는 구현하지 않고 자체 HTTP/helper/IPC로 정상 준비·충돌·잘못된 대상·소켓 교체/정리를 모델 0회로 검증한다. 기존 send의 상태/결과 불명/재전송 금지 계약은 유지한다. M-02, M-18, M-31.

2026-11-09 재개 검증 계획: 실패 worker 회수만으로 bootstrap 거절 검사를 통과시키지 않는다. 첫 호스트 실행에서 child의 `ready=false` 시작 실패도 부모가 `bridge_ready_identity_mismatch`로 분류함을 확인했다. child는 시작 단계(bind/listen)와 예외 종류만 private pipe에 알리고, 부모는 bind 실패의 `bridge_ready_worker_failed_bind_OSError`, 무응답의 `bridge_ready_timeout`, CID만 바꾼 준비 응답의 `bridge_ready_identity_mismatch`를 구분한다. 예외 원문·인증값은 전달하지 않는다. 예상 이유가 다르면 fixture 실패로 기록한다. Python 3.9.6인 집 PC에서 단위 검사·실제 bootstrap IPC·기존 전송 장애 회귀와 자원 정리를 확인한다. native hook 전체 재실증과 임의 pane 참여 검증은 이 합성 실증과 별도로 남긴다. M-02, M-18, M-31.

bootstrap 재개 결과: [13개 실제 자체 IPC](evidence/phase0/antigravity-bridge-bootstrap-home.json)와 [기존 전송 장애 8개](evidence/phase0/antigravity-bridge-faults-home.json)를 호스트에서 통과했다. 준비 worker 4개·실패 child 3개 회수, 기존 장애 worker 9개의 quit/종료·강제 종료 0, 두 자체 서버 정리를 확인했다. 단위 검사는 19개다. [초기 분류 실패](evidence/phase0/antigravity-bridge-bootstrap-initial-home.json)와 [sandbox 서버 준비 실패](evidence/phase0/antigravity-bridge-bootstrap-sandbox-home.json)는 성공 근거와 구분해 보존했다. native hook/모델은 실행하지 않았으며 제품 가입·영속 복구·native 멱등성의 검증은 남았다. M-02, M-18, M-31.

2026-11-10 command-child 결합 검증 계획: `hook_probe.py`의 환경 대화 일치 기록을 bridge 시작 전 필수 조건으로 사용한다. 고정 CID와 `ANTIGRAVITY_CONVERSATION_ID`가 다르거나 없으면 RPC 요청 전에 차단한다. 소유 PID/시작 시각/포트·workspace 검사에 더해 HTTP 200 응답의 `trajectory.cascadeId`와 `steps` 구조를 공통 `checked_trajectory`로 검증한 경우에만 bridge를 시작한다. 잘못된 CID·구조·JSON·과도한 응답은 준비 완료로 인정하지 않는다. 합성 HTTP 서버의 소유 프로세스에서 실제 collector 자식을 실행해 거절 시 worker/socket/등록이 없고, 정상일 때 readiness 등록·snapshot/quit·자체 worker 회수가 결합되는지 모델 0회로 확인한다. native hook 실행·임의 pane 가입 UX·native dispatch 멱등성·제품 복구의 합격과는 구분한다. M-02, M-18, M-31.

command-child 결합 결과: [수정 전](evidence/phase0/antigravity-hook-binding-initial-current.json)에는 환경 CID 불일치/누락과 잘못된 응답 5종에서 worker와 readiness 등록이 생성됐다. [수정 후 9개](evidence/phase0/antigravity-hook-binding-current.json)는 정상 경로의 환경/응답 CID·private readiness·snapshot·quit/worker 회수를 통과했고, 환경 불일치/누락은 RPC 전, 응답 불일치/누락/잘못된 steps/JSON/크기·401은 worker 생성 전에 거절했다. 거절 8개 모두 등록/socket이 없고 정상 worker 1개·자체 HTTP 서버/디렉터리를 정리했다. Python 3.13.1의 단위 21개 통과·모델/provider 입력 0회다. native hook 전체와 제품 가입/영속 복구의 합격은 별도다. M-02, M-18, M-31.

2026-11-10 등록 실패 회수 계획(c4e1c77 이후): command-child의 private readiness 이후 event 등록 파일을 열거나 쓰는 데 실패하면 `bridge_registration_failed`로 거절하고 직접 시작한 자식 PID를 waitpid/종료/회수한다. `os.write`가 전체 NDJSON record보다 적은 바이트를 반환해도 성공으로 처리하지 않는다. 자식이 회수된 뒤 최초 socket identity에 한정해 잔여 경로를 정리하며 교체된 socket/파일/링크는 남긴다. 이미 써진 부분 기록은 다른 hook writer와의 충돌을 피하려고 truncate하지 않는다. 불완전 기록을 ready 등록으로 읽거나 재전송의 근거로 사용하지 않는다. 자체 collector/HTTP/IPC에서 출력 symlink/디렉터리·쓰기 오류/짧은 쓰기·socket 경로 교체를 실증한다. collector 자체 강제 종료/전원 중단의 원자성·제품 가입 DB·영속 복구·실제 native hook의 합격은 별도다. M-02, M-18, M-31.

등록 기록 판독 경계: 부분/손상 NDJSON은 정상 hook event로 승격하지 않는다. 실행 중에는 명시한 로그 무결성 오류로 중단하고, 종료 처리에서는 온전한 event만 받아 로그 무결성 false·전체 판정 unverified를 남긴 뒤 자체 fixture 정리와 hook 복원을 계속한다. 부분 기록을 읽는 예외 때문에 종료 처리의 첫 줄에서 정리가 건너뛰어지지 않도록 공통 판독 함수를 사용한다. native hook 전체의 정리 재실증과는 구분한다. M-18, M-31.

2026-11-11 등록 실패 회수 결과. 수정 전 출력 symlink/디렉터리·쓰기 오류/짧은 쓰기·socket 교체 후 쓰기 오류에서 worker 5개가 collector 반환 뒤 살아 있었고, 실증 도구가 회수했다. 수정 후 같은 실패는 모두 `bridge_registration_failed`이며 collector가 직접 자식을 회수했다. 짧은 쓰기는 부분 기록을 보존하고 로그 무결성 false·완전한 등록 0개로 판정했다. 정상 경로의 등록/snapshot/quit과 교체 socket·기존 출력 보존도 통과했다. 단위 25개와 기존 대화 결합 9개를 통과했고 모델/provider 입력은 0회다. 실제 native hook 전체와 제품 가입/영속 복구는 후속 검증 항목이다. M-02, M-18, M-31. [수정 전 6개](evidence/phase0/antigravity-hook-registration-initial-current.json), [수정 후 6개](evidence/phase0/antigravity-hook-registration-current.json), [대화 결합 회귀 9개](evidence/phase0/antigravity-hook-binding-after-registration-current.json).

2026-11-11 종료 처리 보강 계획(505b496 이후). hook fixture의 bridge 정리·자체 tmux 서버 종료·hook 복원·자신이 만든 빈 설정 디렉터리 정리를 각각 시도한다. `ps` 시간 초과/오류·signal 오류가 다음 정리 단계를 건너뛰지 않게 한다. 프로세스 소멸과 조회 실패를 구분하고 소유 명령이 일치한 worker만 종료한다. hook 내용이 설치한 값과 달라지면 현재 내용을 보존하고 복원 실패를 표시한다. 정리가 불완전하면 전체 status를 unverified로 내린다. 정상 entry point의 초기 실패와 자체 프로세스/tmux 서버·실제 임시 hook 파일에서 모델 0회로 확인한다. M-18, M-31.

종료 처리 보강 결과. `cleanup_fixture`가 bridge·서버·설정·자체 빈 디렉터리의 정리를 각각 시도하며 `cleanup_errors`에 단계/예외 종류만 기록한다. 프로세스는 signal 0과 `ps` 상태/명령으로 확인하며 조회 오류·다른 명령·모호한 등록은 종료 불명으로 남긴다. hook은 설치한 내용과 현재 내용을 대조한 뒤 복원한다. 기존 성공 판정도 `cleanup_complete=false`이면 unverified로 내린다. 정상 main entry point의 합성 초기 실패 5종과 자체 tmux 3.5a 서버/worker 2개 분기를 포함한 전체 31개 검사를 통과했다. 조회 오류 분기는 worker를 보존한 채 서버 종료와 hook 복원을 완료했고 테스트가 해당 worker를 회수했다. 실제 native hook 전체 검증은 계속 추적한다. M-18, M-31. [실증 기록](evidence/phase0/RESULTS.md).

2026-11-11 native 통합 준비에서 기존 테스트 폴더의 신뢰 화면을 확인했다. 사용자가 앞서 허용한 정확한 경로에 `--allow-fixture-trust`를 명시한 경우 화면 경로·Yes 선택·pane PID/시작 시각을 대조하고 1회 Enter를 보낸다. 표시 경로가 다르거나 대상이 바뀌면 중단한다. 이 단계의 실제 모델 입력은 0개이며 신뢰 처리 뒤 기존 통합 경로를 계속한다. M-02, M-18, M-31.

native 실행에서 bootstrap/peer/초안의 입력·답변 3개씩과 quit 응답을 확인했으나 종료 프로세스 판독이 RuntimeError로 남았다. 후속 조회에서는 자체 TUI/bridge PID가 모두 없고 hook/디렉터리가 복원돼 있었다. 종료 직전 signal 0은 성공하고 이어진 `ps`에서 프로세스가 사라질 수 있으므로, `ps` 실패/빈 출력에서는 signal 0을 다시 확인한다. 재확인에서 소멸이면 stopped, 계속 존재하면 조회 오류로 남긴다. 실제 실행의 최초 미검증 보고서는 보존하고 동일 전송을 재시도하지 않으며, 저장한 입력/답변 결합과 실제 PID/복원 후속 확인을 별도 근거로 남긴다. M-02, M-04, M-18, M-31.

실제 결과는 고정 CID·환경/RPC CID·private readiness와 step 0→3, 4→5, 6→7의 입력/답변 결합을 확인했다. 직접 입력 2개와 native peer 1개, 종료 답변/fullyIdle Stop 3개이며 한글 초안의 보존·비병합·원문 제출을 통과했다. raw 보고서의 `cleanup_complete=false`/unverified는 유지하고 후속 보고서에서 같은 worker/TUI PID 부재와 원래 없던 hook/디렉터리의 부재를 확인했다. 실제 실행의 RuntimeError 세부 분기는 저장되지 않아 확정하지 않는다. 별도로 종료 관측 경합을 재현·수정했고 신뢰 처리 포함 자동 34개를 통과했다. 임의 pane/권한·질문/일반 완료·영속 복구는 후속 검증 항목이다. [실제 실행](evidence/phase0/antigravity-native-integration-current.json), [추가 모델 입력 0개의 후속 검사](evidence/phase0/antigravity-native-integration-postflight-current.json).

### 5.1. 어댑터의 공통 계약

`probe`, `bind`, `observe`, `readReplies`, `submit`, `interrupt`, `resume`, `restart`, `listModels`를 책임별 인터페이스로 분리한다. 지원 기능별 결과는 `verified`, `limited`, `unsupported`, `unknown`으로 반환하고 근거 버전·검증 일자와 이유를 기록한다.

- 관측은 원본 이벤트 ID·네이티브 대화·turn ID·시각·상태의 근거를 포함한다.
- 응답 읽기는 assistant의 공개 답변을 기본으로 한다. 추론 원문과 도구 로그를 기본 인계 자료로 포함하지 않는다.
- 제출은 `accepted`, `not_sent`, `unknown`과 관측 가능한 접수 ID를 반환한다. CLI 프로세스 종료 코드만으로 실제 실행을 확정하지 않는다.
- 자동 전송 자격은 대상 결합·현재 상태·전달 방식·입력 병행 검증을 모두 통과한 경우에만 부여한다.
- 구버전·정체를 알 수 없는 출력은 `unknown`으로 표시한다. 분석 실패를 idle로 처리하지 않는다.

hooks는 관측 또는 수신함 조회의 후보이며, 정확히 한 번 전달하거나 idle TUI를 안전하게 깨운다는 보장은 별도로 입증해야 한다. 공급자가 지원하지 않는 기능을 흉내 내어 완전 지원으로 표시하지 않는다.

### 5.2. 검증이 필요한 기존 터미널 입력

tmux는 pane 캡처·키 입력·창 조작을 제공한다. 그러나 화면이 idle처럼 보이는 것과 사용자가 입력 중이 아닌 것은 같은 사실이 아니다. 화면 검사 후 키 입력까지의 사이에도 사용자가 입력할 수 있다. [tmux 매뉴얼](https://man.openbsd.org/tmux.1).

따라서 네이티브 대기열·검증된 협조적 체크포인트를 우선한다. raw 키 입력만 가능한 연결은 미리보기·수동 조작 수준으로 구분하며, 사용자의 원래 입력과 충돌 없이 자동 전달된다는 출시 판정에 사용하지 않는다. 이 경로만 가능한 서비스는 요구사항을 충족한 것으로 선언하지 않고 실증 단계의 미해결 항목으로 남긴다.

유사 도구 ntm은 TUI 붙여넣기·Enter로 전달하고 화면 판독으로 상태를 판정한다. 같은 방식은 wmux에서 미리보기·수동 조작 수준으로만 쓴다. 예외 하나(2026-11-29 DC-47 사용자 결정): Codex에 넣기 직전, 그 pane이 참여한 대화를 보이고 있는지 확인하려고 화면의 보이는 영역을 읽는다(5.10절). 이 확인은 보내지 않을 이유만 만들 수 있고, 상태 판정이나 입력에는 쓰지 않는다. 유사 도구 비교는 [요구사항 10.1절](REQUIREMENTS.md#101-유사-도구-조사)에 둔다.

Phase 0의 격리 tmux 실험에서 사용자가 작성하던 합성 문자열 뒤에 별도 관제 문자열이 합쳐지는 현상을 재현했다. 이는 일반 TTY 입력의 위험 확인이며, 특정 서비스에 안전한 자동 전달을 구현·검증했다는 결과는 아니다.

### 5.3. Codex 연동 후보 경로

Codex 0.166.0 설치본 스키마와 Phase 0 격리 실증에서 정한 후보다. 2026-11-04 격리 app-server의 실제 TUI에서 thread 결합·네이티브 대기열 전달·초안 보존·답변 결합·작업 순서를 확인했다. 공유 daemon의 기존 세션과 pane 대응은 여전히 미실증이다. [실증 기록](evidence/phase0/RESULTS.md#codex-네이티브-대기열-실증)의 범위로 판정한다.

- 연결: 일반 `codex` TUI는 공유 로컬 app-server daemon을 자동 시작해 사용한다. 어댑터는 같은 daemon의 제어 소켓에 WebSocket 클라이언트로 붙는다. 소켓 경로는 `codex app-server daemon version`에서 얻고 추측하지 않는다.
- 결합: 네이티브 thread ID를 `thread/resume`으로 구독한다. 첫 turn이 저장되기 전의 thread는 구독이 거절될 수 있으므로 재시도하고, 그동안 연결 상태를 `unknown`으로 둔다. 여러 thread 중 pane과의 대응을 추측하지 않는다. pane 결합 근거(예: 참여 명령의 `TMUX_PANE`과 thread의 cwd·시작 정보)는 별도로 실증한다.
- 전달: `thread/queue/add`에 wmux 전송 ID를 `clientUserMessageId`로 넣어 제출한다. 응답의 queued submission ID를 접수 근거로, `userMessage.clientId`가 같은 turn의 `turn/started`를 시작 근거로 기록한다. 대기열 API는 experimental이므로 버전별 지원표에 묶고 미지원 버전은 자동 전송 자격을 주지 않는다.
- 완료: `turn/completed`의 상태가 `completed`이고 해당 turn의 마지막 `agentMessage`를 스냅샷으로 고정한다. thread의 `waitingOnApproval`·`waitingOnUserInput` 플래그와 `failed`·`interrupted`는 완료로 보지 않는다. 논리적 업무 완료 판정은 7절의 기준을 따른다.
- 보호: 관측 클라이언트는 승인·사용자 입력 요청에 응답하지 않는다. 사용 한도는 모델 호출 없이 `account/rateLimits/read`로 확인할 수 있으며, 실증 도구는 일반 사용 불가 시 실행 전에 멈춘다. 제품의 사용량 감지·서비스 교체는 범위 미확정 후보로 유지한다.
- 폴더 신뢰: 처음 쓰는 경로는 TUI가 신뢰 확인을 요구하고 사용자 설정에 저장한다. wmux는 이 화면에 대신 응답하지 않는다.

#### 공유 daemon·pane 대응 실증

Phase 0의 별도 `probe codex-shared`는 이미 실행 중인 daemon의 `version` 응답에서 소켓을 얻는다. daemon을 시작·재시작·종료하거나 사용자의 기존 대화 목록을 수집하지 않는다. 테스트용 격리 tmux에 같은 프로젝트의 Codex TUI 두 개를 띄워 cwd가 같아도 서로 다른 pane·네이티브 대화임을 확인한다.

2026-11-04 이 경로를 모델 호출 3회로 통과했다. 두 fixture의 원본 turn·cwd·pane 프로세스를 대조하고 A의 대기열 clientId/답변·한글 초안과 B의 원래 turn/초안 보존을 확인했다. 테스트 thread 2개를 보관하고 daemon을 유지했다. [공유 실증 결과](evidence/phase0/codex-shared-home.json). /status의 Session 필드는 이 새 root fixture에서 thread ID와 일치했으며, 임의 하위 thread·session tree나 기존 사용자 pane에 일반화하지 않는다.

테스트 pane의 `/status`에서 명시적인 대화 ID를 읽는 경로를 우선 실증한다. UUID가 없거나 여러 개여서 확정할 수 없으면 차단하고 cwd·생성 순서·전체 목록 차이로 대체하지 않는다. pane ID·PID·프로세스 시작 시각을 함께 기록하고 전송 직전에 재검사한다. 이 경로는 테스트 TUI의 참여 절차 실증이며, 임의 사용 pane의 무인 자동 결합을 확정하지 않는다.

공유 관측 클라이언트는 처음에는 허용 thread가 없고, fixture에서 확인한 ID만 범위에 추가한다. thread별 RPC·이벤트·서버 요청은 이 범위를 검사한다. 다른 thread 및 thread를 식별하지 못한 승인 요청에는 응답하지 않고 내용도 보존하지 않는다. 테스트 thread의 승인 요청만 거절한다. 전체 목록 조회·설정 변경·일반 작업 시작 RPC는 허용하지 않는다.

검증은 TUI 직접 입력의 기존 turn 확인 → 선택한 pane에 한글 초안을 남김 → 해당 thread에 네이티브 대기열 전달 → clientId/답변·초안 보존 → 같은 cwd의 다른 fixture가 영향을 받지 않음 순서다. 종료 시 fixture tmux와 확인한 테스트 thread만 정리·보관하고 공유 daemon은 유지한다. 사용 한도 확인과 `--allow-model-calls`를 적용한다. 근거: DC-05, IC-05, M-02, M-04, M-18, M-31.

### 5.4. 서비스별 지원 근거와 남은 관문

2026-11-20 Codex 추가 실증 계획: 새 `spikes/participation/codex_queue_receipt.py`와 probe에서 새 자체 thread/검증한 요청만 허용한다. add 응답의 nonempty native queued ID와 clientUserMessageId·입력·exact metadata를 고정하고 queue/list의 모든 페이지에서 같은 자료를 대조한다. cursor 누락/반복·중복/상충 ID·대상/입력/hash/attempt/세대 불일치는 보류하며 empty/not found는 미접수 확정이 아니다. 새 자체 app-server의 같은 thread ID 조회는 원래 add를 반복하지 않는다. 자체 응답/목록의 정규화·오류/페이지 경계를 단위 검사한 뒤 명시 opt-in으로 native 미실행 queue를 확인한다. 모델은 소유 거절 endpoint, hooks는 프로세스/요청에서 비활성화하고 공유 daemon/전역 config·HOME/CODEX_HOME을 유지한다. 실제 inference route가 생기거나 대상 결합이 달라지면 중단한다. native ID를 검증한 자기 항목만 삭제/자기 thread만 archive하며 수신/정리 실패도 보존한다. 이 관측은 살아 있는 사용자 TUI·실행된 입력/응답 유실·native 멱등성·일관된 관측 cursor·제품 복구를 증명하지 않는다. M-10, M-31.

실제 경계 발견: 첫 native 실행은 add 응답 두 개의 ID/입력/metadata를 확인했지만 queue/start 호출 없이 turn/started와 turn/completed를 각각 하나 관측했고 목록에는 한 개만 남았다. 소유 거절 endpoint의 inference 요청은 0개다. 첫 항목의 delete=false는 원본 미검증/정리 오류로 보존한다. 두 번째 항목 삭제·자기 thread archive·자식/서버 종료 후, 새 read-only probe가 그 보고서의 같은 thread ID만 thread/read·turns/list·queue/list로 대조한다. start/resume/add/delete/turn·재제출을 허용하지 않고, native clientId와 원본 입력 hash를 현재 pending 목록/보관된 turn에 구분해 연결한다. pending 부재를 미접수로 해석하지 않으며 실제 turn 상태/오류는 최소 필드/hash만 기록한다. 원본의 미실행 전제는 성립하지 않았고 후속 읽기가 이를 성공으로 덮어쓰지 않는다. 이 결과는 권한 있는 기존 TUI나 native 멱등성·논리적 완료의 근거가 아니다.

2026-11-20, `588228e` 저장점에서 [기존 근거 감사](evidence/phase0/provider-support-current.json)를 수행했다. provider 관련 관측·재생·감사/합성 socket 기록 16개와 공통 DB 계약 2개, 검사 소스 4개를 읽었다. 감사 당시 30개 셀 중 제한은 14개, 미검증은 16개였다. 아래에는 이후의 부분 관측도 반영한다. `제한`은 명시한 자체 fixture에서 확인한 증거이고 `미검증`은 입증에 필요한 관측이 부족한 상태다. 출시 자격과 운영 기본값은 5.8절에서 판단한다.

| 근거의 버전·범위 | 확인한 경계 |
| --- | --- |
| Codex 0.166.0 | 격리/공유 daemon의 queue·clientId/답변·초안 보존. 이후 버전의 모델 전달 성공으로 일반화하지 않는다. |
| Codex 0.167.2 | 자체 shell 참여/대화 전환·별도 app-server의 요청별 hook 신뢰/runtime. 제품 registry·영속 CLI 신뢰와 다르다. |
| Codex 0.169.0 | project 신뢰 probe의 API 쓰기 거절·자기 신뢰 미승인과 그 probe의 runtime 입력 0개를 보존한다. 별도 queue/add 자동 소비·보관 입력 읽기는 5.5/5.6절의 후속 범위다. 당시 공유 daemon 0.169.1도 이 검증의 queue 버전이 아니다. |
| Claude 2.1.311 | 자체 peer 전달/답변과 shell-only 명시 재개, 질문/권한 대기 흡수를 각각 구분한다. |
| Antigravity 캐시 1.5.1 | 모델 실행의 자체 command-child bootstrap/trajectory 전달, cold hook runtime, 모델 없는 연결 대안 감사는 서로 다른 범위다. |

| 기능 | Codex | Claude | Antigravity |
| --- | --- | --- | --- |
| 자체 pane/native 대화 결합 | 제한: 자체 thread·pane/daemon 결합 | 제한: PID registry·자체 CID/소켓 | 제한: 소유 command-child·RPC CID/trajectory |
| 원래 입력을 보존한 native 제출 | 제한: 0.166.0 queue·초안/순서 | 제한: idle/도구 없는 busy의 peer·초안/순서 | 제한: 자체 idle/도구 없는 RUNNING·초안/순서 |
| 제출과 원본 입력의 결합 | 제한: clientUserMessageId→userMessage.clientId | 제한: origin.msg_id/송신 PID/session→native user UUID | 제한: 텍스트 marker·trajectory 입력 단계; 구조화 native dispatch ID는 미검증 |
| 해당 입력의 응답 종료 결합 | 제한: 같은 turn/agentMessage | 제한: parentUuid/end_turn | 제한: 같은 trajectory의 응답 단계 |
| 재접속/재시작 뒤 원래 접수 대조 | 제한: 0.169.0의 자체 보관 입력 한 건을 항목별로 재관측. 최초 queued ID의 재관측은 미검증 | 제한: 2.1.323의 자체 peer 수신 한 건을 같은 CID의 로컬 transcript에서 대조 | 미검증. ACP의 자체 CID 재개는 대화 다시 열기까지 확인 |
| native 중복 제거/멱등성 | 미검증 | 미검증 | 미검증 |
| 상태 확인과 제출의 native 원자성 | 미검증 | 미검증; 합성 경합은 별도 | 미검증 |
| 지정한 업무의 논리적 완료 | 미검증 | 미검증; Stop/배경·cron/흡수 경계만 확인 | 미검증; fullyIdle/답변 종료만으로 판정하지 않음 |
| 누락을 복구하는 일관된 snapshot/cursor | 미검증 | 미검증 | 미검증 |
| 모델 실행 없는 자체 참여용 연결 | 제한: 0.167.2 shell 결합/의도 | 제한: shell·명시 재개/새 가입 세대 | 기존 TUI 결합 미검증. 1.5.1의 별도 ACP 프로세스에서 자체 CID 재개 확인 |

이 감사 시점의 `internal/probe/codexlive.go`에서 `thread/queue/list`는 허용 목록에 있지만 직접 호출/성공 관측은 없다. allowlist를 receipt 조회 성공으로 바꾸지 않는다. 당시 native `queuedSubmission.id`를 파싱하는 코드는 있으나 자동 시작 성공 보고서에 그 ID가 보존되거나 항상 비어 있지 않다고 검사된 근거는 없다. 공유 probe의 ID 검사는 `queue/start` fallback에 한정된다. 입증한 `clientId` 결합을 queued ID의 영속 대조·같은 key 재제출의 중복 제거로 확대하지 않는다. 이후 별도 0.169.0 probe의 add/list·보관 기록 부분 관측은 5.5절이며 이 감사의 source/hash를 덮어쓰지 않는다.

Claude의 live receipt는 같은 session·origin.msg_id·verifiedPeerPid에 결합된 native user UUID로 대조한다. EOF 이후에도 native 레코드를 확인할 때까지 접수는 결과 불명이다. 2026-11-18 명시 재개 실증의 범위는 로컬 shell 기록과 참여 결합이었다. 질문/정확한 일회 권한 승인 중 peer의 현재 turn 흡수는 해당 경로의 부적격 근거로 유지한다. 원본과 peer의 업무 완료를 각각 인정하려면 각 입력에 결합된 별도 완료 증거가 필요하다. 합성 socket의 마지막 상태 읽기 뒤 waiting 전환은 현재 방식의 경합을 보여준다.

2026-11-23 Claude 재개 후 대조 계획. 별도 tmux와 임시 Claude 설정에서 소유 pane·PID 시작 시각·registry CID·socket 소유권·idle을 확인한 뒤 테스트 peer frame을 한 번만 보낸다. provider 주소를 loopback으로 고정하고 더미 키로 지정된 입력에만 정해진 응답을 반환한다. 입력과 응답의 UUID·해시·답변 메시지 ID·부모 연결을 종료 전에 기록한다. 기존 프로세스 종료 후 관측한 CID만 `--resume`에 전달하고 새 PID·같은 CID의 SessionStart를 확인한다. 재개 후에는 같은 CID의 자체 transcript를 읽어 이전 수신 및 답변을 비교한다. 이 경로의 증거는 로컬 transcript에 한정하며 native 멱등성·일관된 관측 cursor·업무 완료는 별도 판정으로 남긴다. M-10, M-31.

2026-11-23 결과. Claude 2.1.323은 제출된 전체 본문을 포함하는 확장된 입력 레코드를 저장했다. 새 PID의 같은 CID 재개 후 그 레코드 전체 해시와 `origin.msg_id`·`verifiedPeerPid`·user UUID가 일치했다. 고정 `end_turn` 답변은 `parentUuid`를 따라 해당 user UUID에 결합됐고 답변 UUID·메시지 ID·직접 부모 UUID·내용 해시가 보존됐다. 이 버전의 지원 근거는 자체 transcript 한 건의 재개 후 재관측으로 제한한다. 독립 전달 조건과 일반 복구·멱등성·업무 완료 검증은 남아 있다. [최종 실행](evidence/phase0/claude-peer-resume-current.json).

Antigravity helper의 종료 0만으로 접수를 확정하지 않는다. command-child bootstrap의 CID·소유권·trajectory 입력/답변 결합을 확인했으나 native 구조화 dispatch ID·재접속 receipt/멱등성은 미검증이다. native 통합 raw의 `unverified`/정리 실패는 그대로 보존하고 같은 fixture 후속 종료 대조와 구분한다. cold hook 활성/비활성·현재 CID와 공개 연결 대안 9개의 감사도 모델 없는 인증된 RPC 참여를 성공으로 바꾸지 않는다. 일반 CLI 전체에서 불가능하다는 판정은 하지 않는다.

세 서비스의 일반 자동 전달 출시 자격은 미확정이며 이전 `candidate`/`fixture_candidate`와 부분 성공 범위를 유지한다. 정보가 부족하거나 waiting이면 자동 전달을 보류하고 결과 불명 입력은 자동 재전송하지 않는다. 자체 연속 순번으로 스냅샷과 이후 이벤트를 복구한 결과는 5.7절에 기록했다. 작업과 답변에 결합한 사용자 확인은 7절의 자체 실증으로 검토했으며 제품 UI와 실제 권한은 후속 검증 대상이다.

남은 관문은 Codex의 queued ID 보존/자체 thread 재접속 대조·상태 경계, Claude의 일반 재개 복구와 독립 전달 조건, Antigravity의 동일 TUI에서 모델 없는 인증 결합과 실제 지원 범위 판단이다. 공통으로 명시 작업/답변의 완료 권한과 일관된 관측 재동기화가 필요하다. 이미 확인한 waiting 흡수·project 자기 신뢰 거절·hook 연결 필드 부재를 같은 조건으로 반복하지 않는다. IC-03은 2026-11-28 조건부 확정, IC-15는 같은 날 Phase 0 판정으로 확정했다(5.9절). [지원 근거 감사 시점의 대조](evidence/phase0/provider-support-summary-current.json). M-02, M-04, M-07, M-10, M-31.

### 5.5. Codex queue ID와 보관 기록의 부분 대조

2026-11-20 항목별 읽기 계획: queue/add를 실제 전송 경계로 취급하고 wmux의 완료/시간/일시정지 조건이 충족되기 전 native queue를 보류 저장소로 사용하지 않는다. 이 제품 정책을 구현한 것은 아니다. 저장된 schema의 thread/readState/update expectedRevision은 읽음/안 읽음 상태 수정용이며 native 제출/작업 완료 CAS로 사용하지 않는다. 새 자체 probe는 이전 원본/진단에서 확인한 thread/turn/client ID·입력 hash만 허용하고 start/resume/queue/turn/설정 변경을 하지 않는다. items/list의 모든 제한된 페이지를 읽고 선택한 userMessage의 native item ID만 items/read로 대조한다. 출력 지연 여부와 관계없이 ID/turn/client·전체 입력 hash가 맞아야 하며 임의 도구 출력은 읽기 확장하지 않는다. item/페이지의 반복·누락·잘못된 ID·미완성 입력은 보류하고 빈 목록은 미접수 확정이 아니다. before/after turn 상태 표본이 같아도 일관된 native snapshot/cursor를 입증한 것으로 세지 않는다. queued ID/attempt/가입 세대는 로컬 원래 기록과 native 재관측 필드를 명시해 구분한다. M-10, M-31.

2026-11-20 `9f34d5b`의 clean 저장점(원격보다 1커밋 앞)에서 같은 0.169.0 바이너리 hash와 이전 스키마의 config anchor 세 개를 확인했다. 버전 업그레이드에 따른 기존 검사의 반복이 아니다. `codex_queue_receipt.py`는 add 응답의 nonempty native queued ID·client ID·입력과 exact attempt/native/가입 세대/hash metadata를 대조한다. 전체 페이지의 중복/상충 ID·잘못된 입력/metadata·cursor 누락/반복·시간 초과는 보류한다. pending 목록은 일관된 event cursor나 과거 접수 전체 목록이 아니다. 정규화/범위 검사 18개와 후속 읽기 전용 검사 5개가 통과했고 이전 참여 75개는 재실행하지 않았다.

| 실제 관측 | 확인한 것과 남긴 한계 |
| --- | --- |
| [첫 native 실행](evidence/phase0/codex-queue-receipt-current.json) | add 두 응답의 native ID·client ID·원문/metadata 일치, 서로 다른 queued ID를 저장했다. headless에서도 queue/start·turn/start RPC 없이 turn/started와 turn/completed가 각각 하나 발생했다. 목록 한 페이지에는 두 번째 항목만 남아 전체 pending 복구 검사는 미확인이다. |
| 자기 항목 정리 | 첫 ID의 delete=false, 두 번째 ID의 delete=true와 자기 thread archive를 관측했다. 원본 status=unverified/cleanup_complete=false는 그대로 보존한다. native 프로세스·소유 HTTP 서버 종료와 임시 경로/전역 설정·공유 daemon 보존은 별도 확인했다. |
| [같은 보관 thread의 새 서버 읽기](evidence/phase0/codex-queue-receipt-diagnostic-current.json) | start/resume/add/delete/archive 없이 같은 thread metadata와 첫 clientId/원래 입력 hash를 다시 읽었다. turn 상태는 interrupted·userMessage 하나이며 native queued ID는 새 history의 필드가 아니라 원래 add 응답과 연결한 값이다. |
| 새 서버의 pending 조회 | queue/list는 -32600으로 거절됐다. 거절의 원문은 hash만 남겼으며 pending empty/미접수로 판정하지 않는다. 후속 raw도 status=unverified다. 처음 계획의 “미실행 queue를 유지한 채 재시작 대조” 단계는 완료하지 않았다. |

두 native 실행의 소유 거절 서버 요청은 GET /v1/models 총 3개, inference/unknown 경로는 0개였다. 외부 provider 입력/실제 모델 답변 추가는 0개이며 native queue 등록 시도/검증된 add 응답 2개·자체 자동 turn 1개는 별도로 센다. 이 값을 전체 HTTP 모델 요청 수로 해석하지 않는다. 이미 확인한 접수 불명 입력을 다시 보내지 않았고 후속은 initialize/read/turns list/queue list만 호출했다.

확인한 지원은 0.169.0 자체 headless add 응답의 ID·입력/metadata 결합과 새 서버에서 중단된 자기 입력의 clientId/hash 재관측이다. native 대기열 전체의 재시작 유지·실행 후 영수증/queued ID 영속 조회·멱등성·일관된 snapshot/cursor·기존 사용자 TUI/초안·일반 논리적 완료는 미검증이다. 5.4절의 일반 복구/출시 자격을 승격하지 않는다. 목록 부재나 delete=false를 재제출 근거로 쓰지 않으며, headless queue add를 실행 없는 metadata 동작으로 취급하지 않는다. [최신 source/원본·집계 대조](evidence/phase0/codex-queue-receipt-summary-current.json). M-10, M-31.

### 5.6. Codex 보관 입력의 항목별 읽기

2026-11-20 `214c7dc`·clean/원격 2커밋 앞에서 새 입력 없이 같은 자체 보관 입력을 확인했다. [실제 원본](evidence/phase0/codex-item-receipt-current.json)은 `thread/items/list` 한 페이지의 native item ID를 발견한 뒤 정확히 그 ID만 `thread/items/read`로 다시 읽었다. thread/turn/client ID와 전체 원문 입력 hash가 원래 기록과 같고 목록/읽기의 entry hash도 같았다. 전후 turn 상태는 interrupted였다. 읽음 revision이 관측됐지만 unread 위치 수정용의 revision이며 전송/업무 완료 CAS가 아니다.

저장된 ClientRequest의 queue 경로는 add/list/update/delete/reorder/start 여섯 개다. 이 경로와 params schema에서 자동 시작 금지/일시정지 필드는 찾지 못했다. native 전체·자유 형식 config 내부 기능이 없다는 판정은 하지 않는다. queue/add는 실제 전송 경계로 취급하며 조건 충족 전 보류는 wmux 쪽 책임이라는 기존 설계를 확인한다. 그 제품 정책을 구현·검증한 것은 아니다.

`codex_item_receipt.py`와 probe는 metadata의 exact thread/cwd 결합 뒤 같은 turn만 읽는다. 페이지 끝까지 본 뒤 유일한 client와 원문 hash를 검사하고, 관측한 자기 userMessage item ID 외 읽기를 차단한다. 임의 command/MCP 결과를 hydrate하지 않는다. 중복/상이한 ID·누락된 끝 표시·무한 cursor·시간 초과·잘못된 내용/읽기 결과·metadata 변경은 보류한다. 새 단위 18개가 통과했다. 실제 native는 항목 1개/페이지 1개·출력 지연 flag 생략이었으므로 여러 페이지와 실제 지연 출력 처리는 합성 단위 근거로만 남긴다.

원래 queued ID는 add 응답에서, attempt/가입 세대는 로컬 기록에서 연결한 값이며 새 native item에서 재관측한 필드가 아니다. 입력 재관측은 원래 작업의 재실행/미접수 확정·완료 판정이 아니다. 두 번 같은 상태 표본을 읽은 것도 native 일관된 snapshot/cursor의 증명이 아니다. 재시작 pending 보존·queued ID 영속 조회·멱등성·사용 중인 TUI/초안·일반 논리적 완료는 미검증이다. 5.5절 두 unverified 원본과 정리 flag를 바꾸지 않았다.

새 probe의 RPC는 initialize/read/turns list/items list/items read/turns list/read 7개이며 queue·start/resume·turn/상태 쓰기는 0개다. 소유 provider 요청은 GET /v1/models 1개·inference/unknown 경로 0개, native turn 시작 알림 0개다. 소유 app-server/HTTP 서버 종료·전역 config/hooks·바이너리/schema·공유 daemon·이전 원본 보존을 대조했다. [최신 대조](evidence/phase0/codex-item-receipt-summary-current.json). M-10, M-31.

### 5.7. 연결 중단 뒤 관측 재동기화 실증

2026-11-23 계획. 자체 SQLite 스트림 가정에서 이벤트와 마지막 순번을 한 쓰기 트랜잭션에 저장한다. 첫 읽기는 같은 트랜잭션에서 작업 결합·마지막 순번·그 순번까지의 레코드를 읽는다. 두 번째 읽기는 첫 순번을 이어 받아 새로 확인한 마지막 순번까지의 레코드를 가져온다. 기존에 확인한 이벤트와 복구 중 받은 이벤트는 읽은 기록과 ID·순번·내용을 대조한다. 두 번째 읽기 이후의 이벤트를 이미 받았으면 다시 읽어 그 순번까지 확인하기 전에는 상태를 갱신하지 않는다. 이벤트 없는 구간은 기준 순번이 같은 경우에만 허용한다.

복구한 전체 순서에 기존 완료 판정기를 적용한다. 연결 중 놓친 권한/질문 대기나 배경 작업은 이전 완료 보고를 무효화할 수 있으며, 대기 해소 뒤 해당 답변에 결합된 새 보고와 후속 상태가 필요하다. 알려진 기록을 덮어쓰거나 과거 순번으로 되돌리지 않는다. 동일 CID 재개, pagination cursor, 읽음 revision 및 timestamp 표본은 이 실증이 가정하는 이벤트 재생과 별개다. 일반 native 연결과 제품 상태 저장/전송은 별도 판정으로 남긴다. M-07, M-23, M-24, M-31.

2026-11-23 결과. 두 SQLite 연결 사이에서 스냅샷 읽기를 순번 1, 재생 범위를 순번 3에 고정했다. 이미 관측한 순번 4까지 재조회한 뒤에만 완료 보고와 기존 답변 원문을 복구했다. 도중에 삭제된 레코드는 진행 중 읽기에 남았지만 새 읽기에서는 같은 순번의 공백으로 검출했다. 쓰기 rollback은 이벤트와 순번을 함께 되돌렸다. 일부 이벤트라도 충돌하면 복구 완료 순번을 내보내지 않는다. [검증 결과와 원본](evidence/phase0/observation-recovery-current.json).

현재 저장된 provider 근거에서 Codex의 메모리 로그 위치는 수신한 건수이며 관측 버퍼가 차면 일부 알림을 버릴 수 있다. 보관 항목과 페이지 경계로는 빠진 상태 이벤트 범위를 대조할 수 없다. Claude는 재개 뒤 자체 입력·답변 한 건의 식별자와 해시를 확인했으며 파일 전체 해시가 달라졌다. Antigravity ACP는 별도 프로세스에서 CID 재개에 성공했고 그 실행의 세션 알림은 0개였다. 세 경로 모두 이번 실증이 요구하는 스냅샷과 연속 재생 경계를 입증하지 못했다. 복구한 내용을 사용해 실제 제출을 허용하는 정책은 별도 검증에 둔다. [Codex 알림 큐](../internal/probe/liverpc.go), [Codex 항목 읽기](evidence/phase0/codex-item-receipt-current.json), [Claude 재개](evidence/phase0/claude-peer-resume-current.json), [Antigravity ACP](evidence/phase0/antigravity-acp-resume-current.json).

### 5.8. 서비스별 운영 기본값

2026-11-28 사용자 결정(Phase 0 판정): 아래 보류를 Phase 0의 결론으로 둔다. 서비스별 자동 전달 관문은 Phase 2에서 각 서비스 연결을 구현할 때 그 시점의 CLI 버전으로 검증하고, 통과하기 전까지 자동 전달은 꺼 둔다. Phase 1의 관제 실행부는 가짜 provider로 검증한다. 이유: CLI 버전이 바뀌면 판정이 금방 낡는다(Codex 0.166→0.169, Claude 2.1.311→2.1.323).

2026-11-23 현재 증거에 따라 세 서비스의 기존 TUI 자동 전달은 기본 보류한다. 이미 선택하고 식별을 확인한 세션은 검증 범위에서 관측하고, 확인할 정보가 부족하면 원래 CLI에서 직접 확인하는 경로를 둔다. 이전 실증의 버전과 환경은 각 행에 한정한다. 아래는 제품 구현 전 운영 판정이다.

| 서비스 | 현재 근거와 가능한 작업 | 자동 전달 보류 이유와 검증 조건 |
| --- | --- | --- |
| Codex | 0.166.0에서 자체 CLI의 queue 입력·같은 turn의 응답·초안 보존을 확인했다. 0.169.0의 자체 headless 실증에서는 `queue/add` 직후 자동 turn을 관측했고, 별도 읽기로 보관 입력 한 건의 동일 client ID와 해시를 확인했다. 예약은 조건이 성립할 때까지 wmux에 보류한다. [기존 CLI](evidence/phase0/codex-shared-home.json), [queue 관측](evidence/phase0/codex-queue-receipt-current.json), [보관 입력](evidence/phase0/codex-item-receipt-current.json). | `queue/add`는 실제 제출로 취급한다. 같은 지원 버전의 실행 중 TUI에서 입력·초안·상태 경합과 원래 시도의 접수 대조를 확인해야 한다. `readState` revision이나 페이지 cursor로 이 검증을 충족했다고 판정하지 않는다. |
| Claude Code | 2.1.311의 일부 자체 idle·도구 없는 busy 경로에서 peer 입력, 같은 입력에 결합된 답변과 초안을 확인했다. 2.1.323의 자체 CID 재개는 로컬 transcript 한 건과 로컬 고정 답변을 대조했다. 접수 근거는 정확한 native 기록에서 읽는다. [기존 peer](evidence/phase0/claude-peer-extended-home.json), [재개](evidence/phase0/claude-peer-resume-current.json). | 질문·일회 권한 승인 중 메시지 흡수를 관측했고, 상태를 마지막으로 읽은 뒤 대기로 전환되는 경합도 합성 socket에서 확인했다. 대기 중에는 원래 CLI에서 사용자가 조치한다. 자동 전달을 검토하려면 허용 상태에서 초안 보존과 독립 입력·답변, 상태 경합 및 접수 불명 처리까지 확인해야 한다. [질문 대기](evidence/phase0/claude-question-peer-replay-home.json), [권한 대기](evidence/phase0/claude-permission-approval-bound-current.json), [경합](evidence/phase0/claude-peer-write-races-current.json). |
| Antigravity | 캐시 1.5.1의 자체 명령 자식이 같은 TUI CID를 읽고 전달한 후보 근거가 있다. 별도 ACP 프로세스도 자체 CID를 다시 열었다. ACP는 별도 재개 후보로 두며 설치 1.5.4는 버전 조회 기록만 있다. [명령 자식](evidence/phase0/antigravity-native-integration-current.json), [ACP](evidence/phase0/antigravity-acp-resume-current.json). | 모델 실행 없이 동일 TUI에 인증된 로컬 결합을 얻는 경로와 구조화된 접수·재조회가 미검증이다. ACP 재개, hook/statusLine의 CID, 모델 목록 조회로 실행 중 TUI의 전달을 승인하지 않는다. 이전 통합 원본의 미검증·정리 실패와 후속 정리 대조를 함께 유지한다. [정리 대조](evidence/phase0/antigravity-native-integration-postflight-current.json). |

| 상황 | 운영 기본값 |
| --- | --- |
| 실제 로그인·버전·대상 결합을 확인할 수 없음 | 세션·가입을 다른 pane이나 대화로 자동 승계하지 않는다. 인증이 `ready`가 아니면 메인 선택과 자동 전달을 비활성으로 표시한다. 같은 세션 확인은 6절, 인증은 10.1절을 적용한다. |
| 일시정지, 예약 조건 미충족, 질문·권한 대기, 관측 불명 | 새 자동 제출을 보류한다. 이미 공급자가 받은 작업은 해당 상태를 유지한다. 대기 이유를 표시하고 필요한 조치는 원래 CLI에서 한다. |
| 제출이 시작되기 전에 차단, 또는 미접수를 확인한 명시 거절 | `not_sent`로 분류한다. 조건이 아직 성립하지 않아 시도하지 않은 등록 작업은 대기 상태를 유지한다. |
| 쓰기 이후 EOF·시간 초과·오류, 또는 조회 실패·빈 목록·상충 | 결과 불명인 시도를 `delivery_unknown`으로 보존한다. 기본은 읽기 대조이며 자동 재전송·다른 대상 재지정은 금지한다. 원래 시도의 대상/세대·입력과 그 시도에 연결된 접수를 함께 확인할 때만 `accepted`로 갱신한다. |
| 재시작·관측 연결 중단 | 재시작한 자동화는 일시정지로 복구한다. 관측 누락이 확인되면 마지막 확인값에 시점을 표시하고 새 완료 확정을 보류한다. 관측 복구·사용자 재개 후에도 접수 불명인 시도는 자동 재전송하지 않는다. |
| 응답 종료, 재개에 성공한 CID, 사용자가 확인한 답변 | 각각 관측하거나 확인한 원문을 보존한다. 완료 조건부 규칙은 같은 작업의 완료 증거와 그 뒤의 대기·실패·배경/예약 상태 및 연결의 일관성이 확인될 때까지 보류한다. |

출시 판정은 지원할 CLI와 터미널 조합에서 대상 결합·원래 입력 보존·독립 접수·확정하지 못한 전송의 보류를 함께 확인한다. 완료 조건부 경로에는 추가로 완료 증거와 누락 복구가 필요하다. Ghostty의 이전 F5·Ctrl+S와 조합 후 초안 보존은 사용자 확인이 있다. tmux 3.5a의 데모 스크롤과 로컬 버퍼 복사를 추가로 확인했다. Ghostty의 수정본 조합 중 표시와 OS 클립보드는 M-13/M-15에서 추적한다. 세 서비스 중 필요한 경로를 확보하지 못하면 가능한 조작 범위와 영향부터 정리한다. [당시 운영 판정](evidence/phase0/provider-operating-defaults-current.json), [tmux 후속](evidence/phase0/tui-history-current.json).

### 5.9. Phase 0 종료 판정

2026-11-28 사용자 결정(IC-15)에 따라 Phase 0을 아래 판정으로 닫는다. "확인"은 적힌 버전과 자체 fixture 범위의 근거다. "미지원"은 확인한 버전에서 그 경로를 자동 전달에 쓸 수 없다고 관측한 것이다. "불명"은 입증할 관측이 없는 상태이며 기능이 없다는 뜻이 아니다. 기능별 세부는 5.4절, 상황별 운영 기본값은 5.8절을 따른다.

| 구분 | Codex | Claude Code | Antigravity |
| --- | --- | --- | --- |
| 확인(제한 범위) | 자체 thread·pane 결합, queue 입력의 clientId·답변 결합과 초안 보존(0.166.0). shell 참여와 `/new` 뒤 이전 결합 거절, 요청별 hook 신뢰·차단(0.167.2). 보관 입력의 항목별 재조회(0.169.0). 고정 계획 반환, 로그인·미로그인 종료 코드 | PID registry·peer 소켓 결합, idle과 도구 없는 busy에서 peer 전달·답변 결합·초안 보존, hook 적용·제거, shell 참여와 `/clear`·명시 재개 뒤 이전 결합 거절, 질문·권한·실패·배경·cron 상태 구분(2.1.311). 재개 뒤 수신 대조(2.1.323). 고정 계획 반환, 로그인 확인 | command-child의 CID·trajectory 결합, idle과 도구 없는 RUNNING에서 전달·초안 보존, cold hook 활성·비활성(캐시 1.5.1). 별도 ACP 프로세스의 자체 CID 재개. 고정 계획 반환 |
| 미지원(관측한 부적격) | `queue/add` 직후 자동 turn이 시작돼 실행 대기로 쓸 수 없다(0.169.0). project 설정의 신뢰를 API로 쓸 수 없다(0.169.0) | 질문·일회 권한 승인 중 보낸 peer 입력이 현재 turn에 흡수된다. 마지막 상태 읽기 뒤 waiting으로 바뀌면 frame이 도착한다(합성 socket) | hook 자식에 인증된 RPC 필드가 없다. 실행 중 hook 목록 변경이 반영되지 않았다. 일반 TUI의 인증값 없는 RPC는 401이다 |
| 불명 | 사용 중인 TUI에서의 queued ID 재관측·멱등성·상태 원자성·업무 완료·snapshot 복구 | 일반 재개 복구·멱등성·상태 원자성·업무 완료·snapshot 복구 | 모델 없는 기존 TUI의 인증 결합, 구조화 dispatch ID·재접속 접수·멱등성·업무 완료, 로그인 판정 |
| 기존 TUI 자동 전달 자격 | 보류 | 보류 | 보류 |

- 지원 환경: macOS와 로컬 tmux 3.4 이상(DC-13). tmux 3.4·3.5a·3.6b·3.7c·3.8에서 이동 후보를 확인했다(11.1절). 실제 터미널(Ghostty)의 입력기·클립보드 확인은 Phase 8에서 한다.
- 기술 후보: Go + Bubble Tea/Bubbles/Lip Gloss + SQLite(modernc.org/sqlite)를 조건부 확정했다(IC-03).
- 다음 단계와의 관계: Phase 1의 관제 실행부·저장·통신은 가짜 provider로 검증하므로 이 판정에 묶이지 않는다. Phase 2에서 각 서비스 연결을 구현할 때 그 시점의 CLI 버전으로 위 "불명"과 5.8절의 해제 조건을 검증한다. 통과하기 전까지 그 서비스의 기존 TUI 자동 전달은 꺼 둔다.
- 관문을 넘지 못할 때의 대안과 영향: 그 서비스는 관측·목록·원래 pane 이동·미리보기와, 사용자가 원래 CLI에서 직접 처리하는 경로로 제한한다. 조건부 전달·자동 중계처럼 자동 전달을 전제로 한 기능은 그 서비스에서 비활성으로 표시한다. 세 서비스의 필수 경로가 모두 확인되지 않으면 Phase 8에서 ccmux를 완전히 대체한다고 판정하지 않는다. wmux가 직접 띄운 세션처럼 다른 연결 방식이 필요한지는 Phase 2 결과를 보고 사용자와 정한다.

### 5.10. Phase 2 서비스별 관문 판정

2026-11-28, 설치 버전 Codex CLI 0.172.0, Claude Code 2.1.326, Antigravity 1.5.19(같은 날 1.5.16에서 자동 업데이트), tmux 3.5a에서 판정했다. 자체 tmux 서버(`-f /dev/null`)와 테스트 폴더의 실제 CLI로 제품 경로(데몬 → 어댑터 → CLI)를 검증했다. 사용자의 pane·대화·전역 설정은 쓰지 않았다. 표의 "확인"은 적힌 버전과 범위의 근거, "제한"은 일부만 확인했거나 알려진 위험이 남은 것, "미지원"은 그 버전에서 쓸 수 없다고 관측한 것, "불명"은 관측이 없는 것이다.

| 관문 | Codex 0.172.0 | Claude Code 2.1.326 | Antigravity 1.5.19 |
| --- | --- | --- | --- |
| 기존 pane 결합 | 확인. `!` 명령이 TUI가 아니라 공유 daemon에서 돌아(`TMUX`는 사용자 기본 서버, `TMUX_PANE` 없음) 계보로 pane을 증명할 수 없다. 관제 초대가 발급한 일회용 코드를 그 CLI의 `!wmux join --code`가 주장하고, 데몬이 rollout에서 발급 뒤의 그 셸 명령과 pane과 같은 cwd를 확인한 뒤 결합한다(6.2절). | 확인. `!` 명령이 CLI의 자식이고 `TMUX_PANE`이 있다. PID registry로 대화 ID를 읽는다. | 제한. `!` 명령이 CLI의 자식이고 `TMUX_PANE`이 있지만 대화 ID가 없다. pane만 결합한다. |
| 원래 입력·초안을 보존한 전달 | 확인. wmux가 띄운 stdio app-server의 `thread/queue/add`를 실행 중인 TUI가 가져가 실행했다. 작업 중 넣은 항목은 queue에 남았다가 현재 작업 뒤에 실행됐다. 초안 보존은 `codex queue`·Phase 0 근거. | 확인. idle에서 보낸 peer 메시지가 별도 turn이 되고 초안이 보존됐다. | 불명. 실행 중 TUI로의 로컬 전달 경로가 없다. |
| 원래 시도의 접수 재관측 | 확인. 시도별 결정적 `clientUserMessageId`를 대기 중에는 `thread/queue/list`, 실행 뒤에는 rollout의 `client_id`로 대조한다. | 확인. 시도별 결정적 `msg_id`를 transcript의 `origin.msg_id`로 대조한다. | 불명. |
| native 멱등성 | 미지원(근거 없음). wmux는 결과 불명 시도를 다시 보내지 않는다. | 미지원(근거 없음). 같다. | 불명. |
| 상태 확인과 제출의 원자성 | 제한. idle 확인 뒤 작업이 시작돼도 항목은 queue에 남아 그 뒤에 실행된다(실측). 승인·입력 대기 중의 queue 동작은 불명이라 그 상태에서는 보내지 않는다. | 미지원. 상태를 읽은 뒤 질문·권한 대기로 바뀌면 보낸 메시지가 현재 turn에 흡수된다(Phase 0). registry status가 `idle`(또는 백그라운드 셸만 남은 `shell`, 2.1.352 실측)일 때만 쓴다. | 불명. |
| 지시의 답변 결합·업무 완료 | 확인. 실제 TUI에서 지시의 turn 시작, 답변 스냅샷, `completion_pending`까지 확인했다(첫 실행은 계정 사용 한도로 답변 전에 멈췄고 한도가 풀린 뒤 다시 실행). 완료 확정은 사용자 확인이다(7절). 오류로 끝난 turn은 답변 없이 `error`로 기록한다. [근거](evidence/phase2/codex-product-live-current.json). | 확인. 답변 스냅샷과 `completion_pending`까지 확인했다. 완료 확정은 사용자 확인이다(7절). | 불명. |
| 재개·재시작 | 확인. `codex resume <thread>`를 같은 pane에서 다시 띄우고, 다시 짝을 맞춰 같은 thread를 확인했다(모델 호출 없음). | 확인. 같은 pane에서 `claude --resume`으로 다시 띄웠고, 다음 지시가 이전 turn의 답을 이어서 답했다. | 미지원. 대화 ID를 받지 못해 `--conversation`을 지정할 수 없다. |
| 로그인 판정 | 확인. `codex login status` 종료 코드. | 확인. `claude auth status`의 `loggedIn`만 읽는다. | 불명. 전용 명령이 없다. |
| 작업 중단 | 미지원. TUI의 turn은 공유 daemon이 돌리고 wmux는 그 daemon을 다루지 않는다. | 미지원. peer protocol에 중단이 없고, 실행 중 TUI에 키를 보내지 않는다(5.2절). | 미지원. |
| 도구·권한·cron 조합 | 불명. 이번 단계에서 실측하지 않았다. | 불명. 권한·질문 대기는 status가 `idle`이 아니므로 보내지 않는다. | 불명. |

판정 결과. 세 서비스 모두 기존 TUI 전달 능력이 `verified`에 이르지 않았다. Codex·Claude의 전달은 `limited`, Antigravity는 `unknown`이다. [근거: Codex queue](evidence/phase2/codex-live-queue-current.json), [Codex 실행·재시작](evidence/phase2/codex-launch-restart-current.json), [Claude peer](evidence/phase2/claude-live-peer-current.json), [Claude 제품 경로·재시작](evidence/phase2/claude-product-live-current.json), [Antigravity 셸 환경](evidence/phase2/antigravity-shell-env-current.json).

Phase 5 재판정(2026-11-28, 같은 버전). [Codex 승인 대기](evidence/phase5/codex-approval-queue-current.json), [Claude 권한 대기](evidence/phase5/claude-permission-status-current.json).

- Codex 0.172.0: 승인 화면이 떠 있는 동안 넣은 queue 항목은 승인의 답으로 섞이지 않았고 승인 화면도 그대로였다. 승인 뒤 그 항목이 별도 turn으로 실행돼 답했고 원래 시도의 접수는 queue → rollout으로 다시 관측됐다. wmux는 그 상태에서 애초에 보내지 않는다(rollout에는 승인 대기가 남지 않아 "작업 중"으로 보인다). 남아 있던 관문(승인·입력 대기 중 queue 동작, 답변 결합)을 통과했다. native 멱등성은 없지만 wmux가 결과 불명을 다시 보내지 않고, rollout은 덧붙이기만 하는 기록이라 위치로 누락 없이 이어 읽는다. 판정: 전달 `verified`.
- Claude Code 2.1.326: 권한 확인 중 registry 상태는 `idle → busy → waiting`이고 wmux의 준비 검사는 보내지 않는다. 상태를 읽은 뒤 대기로 바뀌는 순간 보낸 메시지가 흡수되는 경합(Phase 0)은 없앨 수 없고, cron은 실측하지 않았다. 판정: 그대로 `limited`.
- Antigravity 1.5.19: 그대로 `unknown`.

2026-11-30 Antigravity 1.5.20에서 수신 명령을 추가했다. 초대된 대화의 에이전트가 셸 도구로 `wmux receive`를 실행하면 데몬은 호출 프로세스가 초대된 CLI의 자손인지 확인하고 tmux 서버·pane·프로세스 시작 시각을 다시 검사한다. 처음 실행한 대화의 ID를 해당 가입 세대에 기록한다. 이후 그 대화는 직접 지시, 답변 중계, 조건을 충족한 지시를 기존 대기열에서 한 건씩 받는다. 대화가 바뀌었거나 가입 세대가 끝나면 수신을 거절한다. 수신 시간 만료 후에도 지시는 다음 호출까지 대기한다.

수신 명령은 내용을 표준 출력으로 쓴 뒤 시도 ID를 확인한다. 확인이 유실되면 전달 상태를 `delivery_unknown`으로 보존한다. 격리된 Claude 1번과 Antigravity 2번에서 두 규칙을 실측했다. `응답 후`는 1번이 답변을 끝내자, `완료 후`는 1번 답변의 완료를 확인하자 2번이 원문과 추가 지시를 받았다. 두 실행 모두 2번이 원래 pane에서 요청대로 답했고, 접수 기록은 각 한 건이었으며 작성 중인 한글 초안도 보존됐다. 사용법은 [README](../README.md#antigravity-세션-사용-팁)에 있다.

2026-12-01 DC-51 재판정(Antigravity 1.5.20 및 Codex 초대 자동 매칭):
- **Antigravity 1.5.20 (`observe: limited`, `submit: limited`)**:
  - 관측(`internal/providers/antigravity/transcript.go`, `internal/daemon/observe.go`): `~/.gemini/antigravity-cli/brain/<cid>/.system_generated/logs/transcript.jsonl`을 오프셋 기반으로 스트리밍해 `working`/`idle`/답변 스냅샷/`completion_pending`을 기록한다. `wmux receive`를 먼저 실행하지 않은 pane도 보이는 화면 텍스트와 미결합 최근 대화의 흔적(`MatchScreenConversation`, 동점 시 거절)을 대조해 유일 일치 시 `native_conversation_id`를 자동 결합한다. 화면 기반 `working` 판정은 디바운스해 불필요한 깜빡임을 막고, `wmux receive` 호출이 전달한 메모리 전용 loopback 주소/CSRF(디스크 미저장)가 있으면 `ConversationService/GetConversation`의 `runState`로 보조 확인한다.
  - 하이브리드 전달(`internal/daemon/antigravity_deliver.go`): 해당 세션이 `wmux receive`로 대기 중(`ReceiveWaiting`)이면 기존 수신 명령 경로에 양보한다. 수신 대기 중이 아니면 pane 프로세스(실제 `agy` 계보)·유휴 상태·화면 안전성(`ScreenBusyReason`)을 재확인한 뒤 명명된 tmux 버퍼로 bracketed paste(`paste-buffer -p -d`) + 120ms 대기 + `Enter`를 보낸다. `limited` 등급이므로 사용자가 지금 보낸 지시·수동 중계·대기열에서 `s`로 확인한 조건부 지시만 전달하며, 자동·자율 전달은 하지 않는다.
- **Codex 0.172.0 초대 자동 매칭(`internal/providers/codex/pairing.go`)**: 기존 Codex pane 초대 시 `CWD`와 화면 흔적(DC-47)을 미결합 최근 rollout과 대조(`MatchScreenThread`)해 유일하게 일치하면 일회용 코드 없이 바로 결합한다. 미일치·복수 일치·빈 대화는 기존 `!wmux join --code` 절차로 폴백한다.
- **Claude 2.1.326 상태 관측·복구**: 권한·질문 프롬프트 해제 뒤 `waiting` 갱신에 더해, `/compact` 자동 압축 요약(`isCompactSummary`·`isVisibleInTranscriptOnly`)과 `[Request interrupted by user]` 중단 레코드를 새 프롬프트로 오인하지 않는다. `observeClaude`는 transcript를 먼저 처리한 뒤 PID registry 상태를 확인하고, 새 프롬프트가 없는 회차에 현재 오프셋을 포함한 소스 ID로 `idle`을 자동 재동기화한다.
- 관측의 한계: Codex의 승인 대기는 rollout에 남지 않는다. 2026-12-15부터 작업 중 세션의 화면으로 "권한 대기"를 표시한다(16.6절, DC-58). Antigravity도 권한 창이 기록에 남지 않아 2026-12-22부터 같은 방식으로 표시한다(DC-62, [설계](handoff-wait/DESIGN.md) 4절).
- 결함(2026-11-29 Phase 7 실측, DC-47, 같은 날 아래 대응으로 막음): 참여한 pane의 Codex TUI가 `/new`로 새 대화를 열어도 wmux는 옛 thread를 그대로 대상으로 본다. 공유 daemon이 옛 thread를 메모리에 열어 둔 채라 그 thread로 넣은 지시는 화면에 보이지 않는 turn으로 실행됐다(모델 호출 1회). app-server의 `thread/loaded/list`(20초 동안 그대로), rollout의 기록 항목, pane 제목 어느 것도 TUI가 지금 보는 대화를 알려 주지 않는다. Claude의 `/clear`는 registry의 세션 ID가 바뀌어 옛 세션으로 쓰지 않는다(검사로 고정). 대응 전에는 Codex의 `verified` 판정이 "대화를 바꾸지 않은 pane"에 한했다.
- DC-47 대응(2026-11-29 사용자 결정, 권장안 1): Codex 준비 검사의 마지막 단계로, 데몬이 그 pane이 기록한 프로세스 그대로인지 확인한 뒤 화면의 보이는 영역만 읽는다(스크롤백 제외, 저장하지 않음). 어댑터는 rollout을 읽으며 그 대화가 화면에 남겼을 텍스트를 기억한다: 마지막 답변(`agent_message`, `task_complete`)과 마지막 사용자 입력(`user_message`) 또는 `!` 명령(`<user_shell_command>`). 각 텍스트의 끝에서 네 줄까지, 글자와 숫자만 남긴 뒤 끝 24자를 흔적으로 쓰고(6자 미만인 줄은 쓰지 않음), 화면도 글자와 숫자만 남겨 비교한다. 렌더링이 지우는 마크다운 기호와 줄바꿈은 비교에 영향을 주지 않는다. 흔적이 하나도 보이지 않거나 흔적이 없으면 보내지 않고 "Codex 화면에 이 대화가 보이지 않습니다"와 다시 참여 방법을 이유로 남긴다. 그 지시는 대기열에 그대로 있고, 화면이 다시 그 대화를 보이면(예: `/resume`으로 돌아옴) 보낸다. 한계: 화면을 가리는 창(도움말 등)이 떠 있거나 마지막 답변이 아주 짧고 사용자 입력도 화면 밖이면 보내지 않는다(보내지 않는 쪽으로만 틀린다). 실측(자체 tmux, Codex 0.172.0, 모델 2회): `/new` 뒤의 지시는 이유와 함께 보류됐고 옛 thread의 기록은 늘지 않았다. 새 대화에서 다시 참여한 뒤의 지시와, 답변을 받은 뒤의 두 번째 지시는 화면에 답이 나왔다. [근거](evidence/phase7/codex-new-conversation-held-current.json).

능력 수준별 전달 규칙(전송 담당자가 지시마다 적용한다).

- `verified`: 출처와 조건에 관계없이 전달한다.
- `limited`: 사용자가 지금 보낸 것만 전달한다. 출처가 `user_direct`·`user_relay`이고 조건이 `immediate`인 지시, 그리고 사용자가 확인한 메인 제안의 `immediate` 지시(사용자 위임 ID가 있는 `main_plan`, 10.2절)다. 조건부 지시·규칙·메인 계획·자율 메시지는 "제한된 경로"라는 이유를 표시하고 보내지 않는다. 이유: 남은 위험(Claude의 대기 흡수 경합, native 멱등성 부재)은 idle에서만 쓰기와 결과 불명 재전송 금지로 묶이지만, 사용자가 보지 않는 사이의 자동 전달까지 맡기기에는 근거가 부족하다(5.9절 대안).
- `limited`의 승인된 인계(2026-12-14 DC-56): 사용자가 확인한 메인 제안의 인계 경로(`Handoff.Approved`)에 속한 즉시 단계는 `limited`에서도 전달한다. 최초 단계는 이미 사용자가 지금 보낸 것이고, 이후 단계는 앞 담당자가 `wmux handoff --for`로 명시한 것이다. 에이전트가 `--for` 없이 직접 만든 인계와 `wmux tell`은 계속 `wmux inbox`로만 받는다. 일시정지 중에는 전달하지 않는다(16.5절).
- `limited`의 확인 전송(2026-11-29 DC-48): 조건부 지시·메인 계획의 조건부 단계가 조건을 채우면 전송 담당자가 한 번 "확인 필요" 사건을 남기고(알림·주의 수) 이유를 보인다. 사용자가 그 지시를 "지금 보내기"로 확인하면(`confirmed_at`) 사용자가 지금 보낸 지시와 같게 보낸다. 일시정지 중에도 확인 시각이 일시정지 뒤이면 나간다(일시정지 뒤에 사용자가 보낸 것). 자율 메시지는 확인 대상이 아니다(`wmux inbox`).
- `unknown`·`unsupported`: 보내지 않는다. 2026-11-29 DC-48부터 사용자 지시·중계·규칙·메인 단계는 등록 단계에서 `delivery_unavailable`로 거절하고, 관제탑 화면은 "복사하고 이동"을 제안한다. 이미 등록된 것과 자율 메시지는 이유를 표시한다.

이 판정으로 5.9절의 대안이 적용된다. 조건부 전달·자동 중계처럼 자동 전달을 전제로 한 기능은 세 서비스 모두에서 비활성이다. Antigravity는 관측·목록·원래 pane 이동·미리보기와 원래 CLI에서의 직접 처리로 제한된다. 남은 관문(Codex 승인 대기 중 queue 동작, Claude 도구·권한·cron 조합)은 자동 전달 기능을 구현하는 Phase 5 시작 때 그 시점의 버전으로 다시 판정한다.

## 6. 세션 초대·제외·실행

### 6.1. 식별과 관리 대상

`session_id`는 wmux의 불변 ID다. 별칭 A는 이 ID를 가리키며 대상이 사라져도 자동으로 다른 pane에 재할당하지 않는다. 연결은 tmux 서버 식별자·pane ID·관측한 프로세스 시작 정보·provider·네이티브 대화 ID·가입 세대(`membership_epoch`)로 검증한다.

pane 발견 단계에서는 초대 후보의 최소 메타데이터만 읽는다. 초대 전 전체 대화나 작업 요약을 수집·메인 AI에 공개하지 않는다. hooks도 관리 대상 여부를 먼저 확인해 비가입 세션의 내용은 저장하지 않는다. 자동 발견과 자동 가입은 다르다. 2026-12-22(DC-60) 관제 화면은 어느 관제탑에도 없는 새 에이전트를 "가입 제안"으로 알리고 초대 화면에서 미리 선택해 주지만, 가입은 여전히 사용자의 `Enter` 확인으로만 일어난다. 관제탑이 하나도 없으면 데몬이 `기본` 관제탑(공유 끔)을 만든다([기본 관제탑과 가입 제안](join-suggestions/DESIGN.md)).

### 6.2. 기존 세션

관제 UI에서 pane을 선택해 초대할 수 있고, 기존 세션 쪽에서 참여 명령을 실행하는 흐름도 설계에 포함한다. 후자는 `TMUX_PANE` 등 현재 위치와 실제 provider 대화를 대조해 결합한다. 기존 대화를 복제하거나 별도 headless 대화로 바꾸어 연결한 것으로 처리하지 않는다.

관제 화면의 후보 선택과 초대 요청 계약은 [11.3절](#113-문자-단축키와-관제탑-생성세션-초대)을 따른다.

2026-11-11 초대 결합 실증 계획. `spikes/participation/`에서 선택 당시의 불변 결합을 만들고 확인 직전에 가입 범위·현재 pane·native 근거를 다시 읽는다. 결합은 관제탑/불변 session ID/가입 세대와 서버 socket dev/inode·서버 PID/시작 시각·pane ID/PID/시작 시각·프로젝트·provider/native ID를 포함한다. 제외/재가입은 fixture의 합성 가입 상태로 검증하며 제품 registry/DB를 구현하지 않는다. 가입과 pane은 native 근거를 읽기 전과 후에 대조하며 관측 재검사를 원자적 전송 보장으로 취급하지 않는다.

첫 native 경로는 이미 실행된 테스트 Claude pane의 정확한 PID registry에서 CLI가 생성한 session ID/cwd를 읽는다. 같은 프로젝트의 두 pane을 구별하고 오래된 초대·다른 관제탑/세션·제외/재가입 세대·실제 pane respawn/서버 교체를 거절한다. registry 밖의 세션·대화 내용·메시징 key는 읽지 않는다. Codex의 explicit /status 결합과 Antigravity의 command-child CID 근거는 기존 실증과 연결해 참여 경로의 검증 범위를 기록한다. M-02, M-17, M-18, M-31.

Codex 추가 실증은 이미 실행 중인 shared daemon의 버전/socket 메타데이터만 확인하고 자체 tmux의 새 TUI 두 개를 연결한다. 입력이 비어 있는 자체 fixture에서 `/status`의 명시 UUID를 확인하며 불명/중복 ID를 cwd나 생성 순서로 대체하지 않는다. status 입력을 시작한 뒤 판독이 실패하면 반복 입력하지 않는다. 이 경로의 UI 조작은 자체 fixture에 한정하며 일반 사용자 pane의 자동 키 주입 절차로 제공하지 않는다. 공유 daemon과 비가입 대화를 그대로 보존한다. M-02, M-18, M-31.

Antigravity 추가 실증은 기존 `hook_probe.py --command-child`의 자체 진단 입력 1개로 환경/RPC CID가 일치하는 command-child 근거를 받고 `--probe-participation`에서 공통 초대 검사를 연결한다. peer 전달을 추가하지 않고 같은 native 대화가 이미 실행된 시점에 가입 범위/세대·pane/server 교체를 대조한다. native CID 변경은 근거 변조로 별도 표시하며 native UI의 대화 전환 실증으로 승격하지 않는다. 실제 가입/제외 상태는 fixture 메모리이고 제품 registry/DB는 후속 단계다. M-02, M-17, M-18, M-31.

2026-11-11 실행 결과: 자체 tmux 3.5a 서버에서 총 38개를 통과했다. 가입 제외/재가입까지 원래 CLI 프로세스와 대화를 유지했고 이후 교체 검사에서만 자체 pane과 서버를 재시작했다.

| 경로 | 현재 대화 근거와 확인 범위 | 결과·모델 입력 |
| --- | --- | --- |
| Claude 2.1.311 | 정확한 pane PID registry의 생성 시각·cwd·CLI 생성 session ID, peerProtocol 1 socket의 소유권/dev/inode. 시작 인자로 session ID를 지정하지 않은 같은 cwd의 두 pane | 13개 통과·입력 0개. key·transcript는 읽지 않음. [근거](evidence/phase0/claude-pane-participation-current.json) |
| Codex CLI/daemon 0.167.1 | 자체 빈 입력창의 `/status` 단일 명시 Session UUID와 pane/PID/시작 시각. 같은 cwd의 두 pane을 구별하고 공유 daemon 버전/socket 유지 | 13개 통과·모델 입력 0개. 사용자 pane 자동 키 주입은 미구현. [근거](evidence/phase0/codex-pane-participation-current.json) |
| Antigravity 1.5.1 | 실제 진단 명령 자식의 부모 PID/시작 시각/workspace·환경 CID·소유 RPC trajectory CID. 같은 native pane을 공통 검사에 연결 | 12개 통과·진단 입력/종료 답변 1개씩. 다른 pane은 합성 sleeper이며 두 native 대화 구별의 실증은 아님. [근거](evidence/phase0/antigravity-pane-participation-current.json) |

다른 관제탑/불변 세션·제외·이전 가입 세대·이미 바뀐 pane/서버는 native 근거를 읽기 전에 거절했다. native 조회 중 가입 세대 변경은 합성 상태 변경으로, pane 교체는 실제 respawn으로 재검사했다. native ID 변경 거절은 근거 변조 검사이며 실제 CLI 대화 전환은 미실증이다. Codex 판독은 맨 아래 입력창과 명령 소비를 확인하고, 반복 `/status`가 동일한 카드를 반환해도 하나의 명시 ID이면 허용한다. 이전 판독 실패는 미검증 이력으로 유지한다. 단위/회귀 51개와 자체 자원 정리·Antigravity archive/바이너리·입력 집계를 [통합 근거](evidence/phase0/pane-participation-summary-current.json)에 대조했다. 제품 가입/제외 저장·사용자 참여 명령·설정 UX·전송 담당자는 미구현이며 이 재검사가 native 전송의 원자성을 보장하지 않는다.

hooks·네이티브 연결 설정의 추가는 별도 setup 흐름으로 안내한다. 기존 설정을 보존하고 wmux 소유 항목만 추가·제거한다. 이미 실행 중인 세션에서 설정 재적용이 필요한 경우 연결 상태에 그 사실을 표시한다.

2026-11-11 실증 범위: `spikes/participation/`에 Claude 전용 세션 명령과 hook 설정 실증을 추가했다. 세션 명령은 자체 TUI의 `!` shell mode에서 명시한 fixture 요청을 받고 현재 tmux 서버·pane 및 실제 부모 PID 계보를 대조한 뒤 기존 `recheck`를 사용한다. 참여/해제 의도와 가입 상태 반영은 구분한다. 임시 JSON의 가입 상태는 실증용이며 제품 registry/전송 권한을 제공하지 않는다.

hook 설정 실증은 JSON의 기존 이벤트 배열에 소유 handler만 추가하며 같은 설정의 재적용은 중복을 만들지 않는다. fixture가 기억한 설치 내역으로 재적용/제거할 때는 정확한 소유 handler가 하나씩 남아 있어야 하며 수정·누락·중복은 충돌로 보존한다. 기존 설정이 잘못된 경우 수정하지 않는다. 실증 파일은 private 임시 프로젝트에 한정한다. 제품 installer의 설치 내역 영속화·동시 쓰기·전원 장애 복구·전역 설정 변경은 이 범위 밖이다.

설정 저장만으로 연결 준비를 선언하지 않는다. 기존 hook의 ConfigChange 관측과 설치한 SessionStart hook의 현재 대화 관측을 각각 기록한다. 자체 TUI의 `/clear` 후 registry의 새 native ID와 hook ID를 대조하고 같은 pane/PID/시작 시각의 이전 결합을 거절한다. 제외/재참여와 새 대화의 명시적 참여는 새 가입 세대를 사용한다. hooks 제거 후 기존 hook만 실행되는지, 재설치 뒤 소유 hook이 다시 실행되는지도 확인한다. M-02, M-17, M-18, M-19.

모델 입력을 추가하지 않는 경로로 먼저 실증한다. [Claude 공식 interactive mode](https://code.claude.com/docs/en/interactive-mode#shell-mode-with--prefix)의 `!` 명령은 출력 후 모델 응답이 기본으로 발생할 수 있으므로 자체 fixture의 명시적 settings에서 `respondToBashCommands=false`를 지정하고 UserPromptSubmit 차단 hook을 함께 둔다. [SessionStart 문서](https://code.claude.com/docs/en/hooks#sessionstart)의 clear 이벤트와 실제 관측을 대조한다. 일반 사용자 pane에는 키를 보내지 않으며 모델 실행이나 기존 대화 이어받기 성공을 이 로컬 명령 실증으로 주장하지 않는다.

실행 결과: Claude 2.1.311·tmux 3.5a에서 최종 12개를 통과했다. `session_command.py`는 세션의 실제 자식 계보와 공통 결합을 검증한 참여/해제 의도만 반환하며, harness가 fixture 가입 세대를 1→2(제외)→3(재참여)→4(대화 변경 뒤 보류)→5(새 대화 명시 참여)로 반영한다. 같은 pane/PID/시작 시각에서 `/clear`로 ID가 바뀌어 이전 결합을 `native_binding_changed`로 거절했다. 원래 hook과 설치 중 추가된 사용자 hook/설정을 제거 후에도 보존하고 재설치의 실제 SessionStart를 확인했다. 파일 저장 직후 pending과 runtime 관측 후 observed는 보고서의 판정이며 제품 상태 UI는 아니다. 최종 소스·소유 hook 수정/중복/누락 충돌·부모 계보·gate/파일 보호의 단위 27개·정리/바이너리와 [최종 실행](evidence/phase0/claude-session-flow-current.json)을 대조한다. `/resume`·다른 provider·영속 가입·제품 명령/installer는 남았다.

`dd3643c` 이후 Codex/Antigravity 계획: 먼저 자체 fixture의 native 도움말/명령 목록으로 로컬 shell 경로를 확인하고, 자체 자식이 기록하는 최소 메타데이터를 대조한다. Codex는 기존 공유 daemon을 유지한 채 TUI의 명시 `/status` ID와 command-child의 현재 대화 ID, 실제 daemon 프로세스 계보/소유 Unix socket을 결합하는 후보를 검증한다. TUI PID와 daemon PID를 동일시하지 않는다. Antigravity는 검증한 캐시 바이너리·소유 프로세스·환경 CID/로컬 RPC를 기존 기준으로 유지한다. 연결 필드나 대화 ID가 없으면 모델 없는 참여를 확인 불가로 남기고 추측하지 않는다.

Antigravity 로컬 명령 조사(2026-11-16): [공식 사용법](https://antigravity.google/docs/cli/using)의 `!`와 `/clear`를 검증한 캐시 1.5.1의 자체 TUI에서 대조한다. 진단 자식은 선택한 pane의 실제 자손·시작 시각·cwd를 확인하고 CID/로컬 연결 필드의 존재와 소유 RPC의 같은 trajectory만 기록한다. CSRF는 자식 메모리에서만 사용한다. 부모가 전달한 과거 CID를 현재 CID 대신 쓰지 않는다. 명령/결과 파일은 소유 private 파일이며 기존 결과를 덮어쓰지 않는다. PreInvocation 차단 hook은 기록 실패 때도 차단 응답을 반환하지만, 이를 일반 prompt 실행의 허가 근거로 쓰지 않는다. 명령 접수 결과가 불명이면 자동 재제출하지 않는다. 설정 보존/재적용과 참여/대화 전환은 실제 관측한 범위만 합격으로 남긴다.

첫 `!` 자식에서는 현재 CID·연결 필드가 모두 없었다. 이 결과를 보존하고 [공식 statusLine](https://antigravity.google/docs/cli/statusline/)의 session-only override에서 현재 CID의 실제 제공 여부를 별도로 확인한다. 수집기는 실제 부모 계보·시작 시각·cwd와 허용한 상태/ID만 기록하고, payload의 계정/제목/대화 내용은 저장하지 않는다. 비어 있는 CID는 새 대화 식별 성공이 아니다. `/hooks`의 추가·중복 방지·외부 추가 항목 보존·제거/재적용은 목록 관측과 실제 runtime 실행을 분리한다. 로컬 명령/`/clear`로 hook 실행이 없으면 runtime 합격을 남기지 않는다. M-02, M-18, M-19.

최종 관측(2026-11-16): statusLine은 시작 시 빈 CID, `!` 실행 후 canonical CID, 같은 pane/PID/시작 시각의 `/clear` 뒤 다른 CID를 반환했다. 새 CID는 즉시 생성될 수 있으므로 중간에 반드시 빈 값이 있어야 한다고 가정하지 않는다. 이는 TUI가 제공한 ID 수명의 부분 근거이며 기존 `antigravity_command_child`의 환경/RPC 결합을 대체하지 않는다. 두 실제 shell 자식 모두 연결 필드 네 개가 없었고 참여 요청은 승인하지 않았다. statusLine override는 `stack_with_default=true`로 실제 bash 모드 표시를 보존한다.

1.5.1의 `/hooks`에는 PreToolUse·PostToolUse·PreInvocation·PostInvocation·Stop 다섯 종류가 표시됐고 SessionStart는 표시되지 않았다. 메뉴는 이전 선택 위치를 기억하므로 현재 선택 행을 읽고 PreInvocation으로 이동한다. 기존 fixture hook은 표시됐으나 이후 저장한 소유/추가 사용자 hook은 `/hooks` 재개방과 `/clear` 뒤에도 미반영이었다. 파일 보존/중복 방지/충돌 거절만 확인했고 live apply/remove/reapply와 runtime 실행은 미검증이다. SessionStart 설정이나 표시 부재로 실제 지원 여부를 단정하지 않는다. 새 모델 입력/답변 0개·단위/회귀 85개·바이너리/전역 설정 보존·소유 자원 정리는 [최종 감사](evidence/phase0/antigravity-local-interface-current.json)와 [후속 대조](evidence/phase0/antigravity-local-interface-summary-current.json)를 따른다.

`bde7b24` 이후 재시작 실증: private tmux 서버/pane ID를 유지한 채 자체 TUI를 `/exit`로 종료하고, 실제 PID 종료를 확인한 뒤에만 소유 hook 파일을 편집한다. `enabled:false`·제거·재적용은 project 파일에서만 수행하며 native UI의 전역 설정 저장 경로는 사용하지 않는다. 새 프로세스는 [공식 명시 CID 재개](https://antigravity.google/docs/cli/reference)의 `--conversation`을 사용하되 해당 실행에서 실제 statusLine으로 관측한 자체 CID만 허용한다. `--continue`·대화 picker·임의 CID·사용자 pane은 사용하지 않는다. 실제 새 프로세스/현재 cwd와 재개 CID를 대조하고 공통 `check_pane`이 이전 PID 결합을 거절하는지 확인한다. 비활성 파일 값·native 목록/표시·실제 hook 실행을 각각 기록하고 모델 prompt는 제출하지 않는다. 모든 종료 경로에서 서버 종료와 원래 hook 복원을 독립적으로 시도한다. M-02, M-18, M-19.

관측 결과: 같은 private server/socket/pane ID에서 최초 TUI와 재개 TUI 3개의 PID가 각각 달랐고, 같은 자체 CID를 재개해도 이전 pane 결합은 `pane_binding_changed`로 거절됐다. 재개한 실제 `!` 자식 뒤에도 같은 CID가 유지됐다. 시작 전에 저장한 기존/소유 hook이 표시됐고, 후속 사용자 hook 추가·소유 hook 제거·재적용도 새 TUI 목록에 반영됐다. 이는 재시작 적용의 부분 근거이며 실행 중 적용 성공으로 확대하지 않는다. `enabled:false` group도 목록에는 남았고 명시적 disabled 텍스트는 없었다. `[on/off]` 안내를 실제 비활성 상태로 판독하지 않으며 runtime 이벤트 0개·비활성 차단 미검증을 유지한다. 참여 단위 53개와 소유 자원 정리/전역 설정·바이너리 보존은 [재시작 실행](evidence/phase0/antigravity-restart-current.json)·[후속 대조](evidence/phase0/antigravity-restart-summary-current.json)에 기록한다.

새 대화 전환은 자체 빈 입력창에서 실제 제공되는 `/new` 등의 native 명령만 사용한다. 기존 요청의 native ID와 가입 세대를 자동 갱신하지 않으며 제외/명시 참여를 구분한다. 로컬 명령은 자체 진단/참여에 한정하고 모델 prompt·provider 전송을 자동 추가하지 않는다. Codex hooks는 [공식 hooks 문서](https://learn.chatgpt.com/docs/hooks)의 정의별 신뢰 검토와 project config 계층을 구분하며, 신뢰 미승인/재적용 대기는 실제 실행과 별도로 기록한다. [공식 app-server 문서](https://learn.chatgpt.com/docs/app-server)의 user-initiated shell 명령과 모델 지시를 구분한다. 제품 hooks 설치·registry/DB·전송 담당자는 구현하지 않는다. M-02, M-17, M-18, M-19.

2026-11-12 중간 구현: `codex_session_command.py`는 명시 `/status` 결합과 shell 자식의 `CODEX_THREAD_ID`, daemon 실행 계보·현재 cwd, 가입/pane/endpoint 전후 관측을 대조하는 후보 코드다. 공유 daemon의 공개 socket 경로는 실제 Unix socket의 symlink였으므로 alias와 실제 socket의 경로/dev/inode를 모두 고정한다. macOS SDK `sys/un.h`의 `SOL_LOCAL=0`/`LOCAL_PEERPID=2`로 지정 endpoint의 peer PID를 읽고 PID/시작 시각/UID를 고정한다. 이 kernel peer PID 조회 자체는 호스트에서 확인했다. shell 자식이 실제로 이 daemon의 자손이며 현재 ID를 제공하는지는 아직 검증하지 못했으므로 참여 지원으로 표시하지 않는다.

`codex_session_flow_probe.py`의 실제 세 시도는 `shell_command_not_visible`로 제출 전에 중단됐다. 별도 진단에서 자체 명령/결과 파일 표식은 화면에 있었지만 아래의 빈 줄 때문에 마지막 20줄 판독에서 빠진 것을 확인했다. 현재 판독은 `rstrip()` 후 마지막 20줄을 검사한다. 수정본 native 실행은 중단됐고 최종 성공 보고서는 없다. 합성 단위 5개를 추가한 참여 검사 총 32개 통과와 실제 native 참여/대화 전환의 미검증을 구분한다. hooks 신뢰/설정 설치·Antigravity 후속 실증은 아직 시작하지 않았다.

2026-11-13 Codex 0.167.2 보강 기준: 첫 shell 참여/해제·재참여의 실제 ID/daemon 계보를 확인했지만 `/new`의 실행 위치 선택을 입력창으로 오인해 후속 `/status` 표시 확인에서 중단됐다. 자체 fixture의 `Where should the new conversation run?`와 선택된 `Use current Git worktree`/현재 디렉터리 유지 설명을 모두 확인한 경우에만 Enter로 현재 작업 위치를 유지한다. 숫자가 붙은 선택 행은 composer로 인정하지 않고, 이전 status ID가 화면에서 사라진 실제 새 입력창을 확인한 뒤 새 `/status`를 한 번 제출한다. 임의 사용자 pane 자동 선택·worktree 생성·전역 설정 변경에는 사용하지 않는다. 초기 실패와 모델 없는 별도 진단은 보존한다. M-02, M-18.

보강 후 [최종 native 실행](evidence/phase0/codex-session-flow-current.json)은 7개를 통과했다. 명시 `/status`와 실제 shell의 `CODEX_THREAD_ID`/daemon 자손 계보·cwd·가입/pane/소유 endpoint 전후 검사를 연결했다. 같은 pane/PID/시작 시각에서 실제 `/new` 뒤 이전 결합은 관제 측과 세션 명령 모두 `native_binding_changed`로 거절했다. fixture 세대 2/비활성·3/재참여·4/대화 변경 후 보류·5/새 대화 명시 참여를 확인했다. 숫자 선택 행·정확한 현재 worktree 선택·선택창에서 status 무입력의 회귀 2개를 추가해 단위 34개 통과다. 최종 shell 8개, 실패 실행까지 전체 13개이며 자체 기록의 prompt 이벤트/assistant 응답은 0개다. shell 결과는 user-role 기록으로 남으므로 이를 provider 입력으로 집계하지 않는다. 소스/보고서·바이너리·정리·입력 집계는 [후속 대조](evidence/phase0/codex-session-flow-summary-current.json)를 따른다. hooks의 정의별 신뢰/실행 중 적용·제거/재적용과 Antigravity 후속 흐름은 미검증이다. M-02, M-18, M-19.

`9ed572e` 이후 Codex hooks 검증 계획: 기존 신뢰 테스트 폴더의 소유 `.codex` 설정에 한정해 기존 역할/소유 역할 hook을 구분하고, metadata의 key/currentHash와 검토한 고정 명령을 대조한다. 먼저 미신뢰 정의의 실행 보류를 확인하고 정확한 소유 정의만 신뢰한다. 전역 `hooks.state`·기존 hook/인증·공유 daemon을 보존한다. 가능한 경우 자체 app-server 프로세스/소유 thread와 요청별 config를 사용해 신뢰 상태를 격리하고, CLI `/hooks`의 사용자 조작과 native 실행 근거를 구분한다. SessionStart의 최소 ID/cwd·실제 부모 계보를 기록하며 파일 저장·metadata trusted·실제 이벤트 실행을 별도 판정한다. 제거/재적용·정의 해시 변경 뒤 재검토·기존 설정 보존을 모델 입력 없이 검증한다. 초기 경로가 지원되지 않으면 미검증 근거를 보존하고 신뢰 조건을 느슨하게 하지 않는다. M-02, M-18, M-19.

후속 관측에 따라 fixture 경로를 보강한다. thread 생성과 고정 로컬 shell만으로는 trusted SessionStart의 실제 실행을 관측하지 못했다. 일반 입력 경로 검사는 별도 app-server의 provider를 인증 없는 소유 loopback 거절 서버로 고정하고, 검토한 UserPromptSubmit 차단 hook의 정확한 hash/신뢰 상태를 확인한 소유 thread에만 고정 진단 입력을 허용한다. 외부 모델 provider와 인증을 사용하지 않는다. 로컬 HTTP는 고정한 모델 목록 GET 경로와 추론/알 수 없는 경로를 대조하며 추론/알 수 없는 접수는 0개여야 합격이다. 차단된 native turn 요청 수·로컬 shell 수·provider 입력 수를 구분한다. 차단 hook의 기록 실패와 무관하게 block 결정을 반환하고, 다른 RPC/입력/대화·공유 daemon에는 이 경로를 허용하지 않는다.

2026-11-15 서버 복구 후 전제: 설치 CLI 0.167.2와 공유 daemon 0.169.0이 다르다. 원래 공유 TUI 참여 probe의 동일 버전 조건은 유지한다. hooks의 별도 stdio app-server는 설치 CLI 바이너리로 실행하므로 공유 daemon과 같은 버전을 요구하지 않고, 공유 socket/소유 PID·시작 시각/버전의 전후 보존을 확인한다. 이 결과를 공유 daemon 0.169.0의 hooks 검증으로 표시하지 않으며 재시작/다운그레이드하지 않는다.

실행 결과: [최종 hooks 실행](evidence/phase0/codex-hooks-runtime-current.json)의 native/config 11개·단위 42개를 통과했다. `thread/start.config`는 JSON의 중첩 `hooks.state`로 정확한 key/hash를 전달해야 했고 CLI용 dotted 문자열을 JSON 키로 전달한 초기 시도는 신뢰되지 않았다. 전역 상태를 쓰지 않고 소유 요청의 상태만 바꾸며, 상속된 사용자 hooks는 그 요청에서만 비활성화했다. 하나의 private app-server가 실행 중인 동안 프로젝트 설정을 바꾸고 새 ephemeral thread마다 적용을 확인했다. 미신뢰/이전 hash는 실행하지 않고 검토한 hash의 SessionStart만 실제 계보·cwd·native ID와 함께 기록했다. 수정된 소유 정의의 제거 충돌과 새 key의 재검토, 설치 중 추가한 fixture 사용자 hook/설정의 보존을 확인했다. 파일 저장·신뢰 metadata·실제 이벤트를 같은 의미로 다루지 않았다.

일반 입력은 소유 provider와 정확한 차단 hook을 확인한 소유 thread에 고정 문자열만 허용한다. 최종 native UserPromptSubmit `blocked` 10개·SessionStart `completed` 16개와 collector 기록 26개를 대조했다. 로컬 HTTP는 `GET /v1/models` 11개이며 추론/알 수 없는 요청은 0개였다. 이전 guarded 실행은 11개 시나리오를 확인했지만 HTTP 경로를 기록하지 않아 unverified를 유지한다. 현재 결과로 이전 HTTP 경로를 추정하지 않는다. 최종 소스 8개·원본/중간 근거·입력 집계·설정/서버 정리는 [후속 대조](evidence/phase0/codex-hooks-summary-current.json)를 따른다. CLI `/hooks`의 영속 신뢰 UX·installer 동시 쓰기/중단 복구·같은 loaded thread의 즉시 재설정과 Antigravity 후속 경로는 남았다. M-02, M-18, M-19.

제외는 가입 세대를 변경하고 새로운 전달 권한을 해제한다. 실행 중인 에이전트는 계속 사용한다. 제외된 대상을 참조하는 미전달 지시와 규칙은 이유를 표시해 보류한다. 이전 가입에서 생성한 전송은 재초대 후 자동 실행하지 않는다. 이미 공급자에 접수된 작업은 회수 성공을 확인하지 않는 한 취소됐다고 표시하지 않는다.

2026-11-18 기존 세션 hook runtime 후속 계획: 검증한 캐시 1.5.1과 기존 신뢰 fixture에서 고정 진단 입력을 명시 `--allow-guarded-invocations`로만 허용한다. 항상 활성인 PreInvocation guard의 정확한 파일/명령·native 목록·자체 pane 결합을 입력 전에 대조한다. guard는 수집 실패에도 terminate JSON을 반환한다. 별도 관측 group의 SessionStart/Stop을 활성/비활성/제거/재적용한 새 TUI에서 비교하고, 같은 실행에서 관측한 자체 CID만 명시 재개한다. Stop은 guard의 입력 SHA256·CID·프로세스와 `TERMINAL_CUSTOM_HOOK`/fullyIdle을 대조한 후 판정한다. 모델 응답·일반 업무 완료·인증된 RPC·live reload 성공으로 확대하지 않는다. HTTP 모델 요청 수를 측정하지 못하면 미측정으로 기록하고 결과 불명 입력은 재전송하지 않는다. M-02, M-18, M-19, M-31.

runtime 관측 결과(2026-11-18): 새 TUI 4개에서 동일 자체 CID의 고정 진단 입력 4개가 모두 invocationNum=0의 guard와 fullyIdle=true/TERMINAL_CUSTOM_HOOK의 Stop으로 끝났다. 활성/재적용에서 owned Stop을 관측했고 비활성/제거에서는 guard·existing·later만 실행했다. 최초 SessionStart는 guard/existing/owned 각 1개이고 같은 CID 재개에서는 다시 관측되지 않았다. 설정 저장·목록 근거에 더해 이번 cold runtime만 검증했으며 live apply 미반영 이력은 유지한다. hook 자식의 환경 CID/실제 부모 계보는 일치하지만 주소·CSRF·agentapi 필드는 없어 인증된 RPC 근거를 대체하지 않는다. 차단 종료는 업무 완료가 아니다. 최종 20개 이벤트·단위 61개·자원/설정 보존은 [runtime 실행](evidence/phase0/antigravity-hook-runtime-current.json)·[후속 대조](evidence/phase0/antigravity-hook-runtime-summary-current.json)를 따른다. 이전 보고서의 source/ledger 해시는 각 커밋 시점의 이력이다.

2026-11-18 Claude 명시 재개 실증 계획: 기존 신뢰 프로젝트 아래 private fixture와 별도 tmux 서버를 사용한다. 최초 native registry/SessionStart·소유 pane 계보에서 생성된 CID를 메모리 허용 집합에 넣고 로컬 shell의 기록이 존재할 때만 종료 후 `--resume <CID>`을 사용한다. 새 PID·registry·SessionStart(source=resume)를 대조하고 이전 참여 결합을 거절한다. 같은 재개 프로세스에서 `/clear` 후 `/resume <자체 CID>`으로 돌아갈 때는 관측한 전환 시 가입 세대를 비활성으로 바꿔 이전 요청이 부활하지 않게 한다. 새 세대의 명시 참여만 승인하는 fixture이며 제품 registry/복구 구현이 아니다. `respondToBashCommands=false`·UserPromptSubmit guard·project-only 설정 소스·MCP 제한을 유지하고 자체 CID 기록의 assistant/prompt 수·최소 입력 집계·자원/설정 보존을 확인한다. M-02, M-17, M-18, M-19, M-31.

Claude 재개 관측(2026-11-18): 자체 registry·로컬 shell 기록·SessionStart를 확인한 최초 CID만 새 PID의 `--resume`으로 재개했다. controller/실제 shell 모두 이전 pane 결합을 거절했고 가입 세대 2 비활성→3 명시 참여로 새 결합을 만들었다. 같은 프로세스의 `/clear`는 새 CID로 바뀌어 이전 native 결합을 거절했다. 이를 관측한 fixture 가입을 세대 4/비활성으로 바꾸고 `/resume <최초 CID>`으로 복귀해도 이전 요청은 비활성으로 거절했으며, 새 활성 세대 5에서도 이전 세대 3 요청은 거절하고 명시 참여만 허용했다. 관측하지 못한 대화 전환까지 원자적으로 차단했다는 뜻은 아니다. 정확한 `<synthetic>`/No response requested./토큰 0 형식의 로컬 assistant placeholder 1개와 실제 모델 답변을 구분했고 다른 assistant/API 오류/변형 형식은 제외하지 않는다. native 10개·참여 단위 67개·자원/설정 보존은 [재개 실행](evidence/phase0/claude-explicit-resume-current.json)·[후속 대조](evidence/phase0/claude-explicit-resume-summary-current.json)를 따른다.

2026-11-18 Antigravity 대안 감사: [현재 CLI/공식 문서·기존 근거 대조](evidence/phase0/antigravity-connection-alternatives-current.json)는 9개 경로를 구분했다. 현재 공개 root 13개/플래그의 재개·Remote Control과 기존 hook/statusLine CID 근거만으로 로컬 RPC 권한을 만들지 않는다. [Sidecars](https://antigravity.google/docs/sidecars/)는 App 범위/전역 opt-in이고 [ACP](https://antigravity.google/docs/cli/acp/)는 새 stdio subprocess다. [Remote Control](https://antigravity.google/docs/remote-control/)은 동일 TUI의 터널/웹 연결이므로 현재 로컬 전용 설계의 자동 대안으로 켜지 않는다. 이전 own discovery 후보 부재·모델 실행 command-child bridge 근거는 각 당시 결과로 유지하며 일반 CLI의 불가능 판정으로 확대하지 않는다. 추가 native fixture·모델 입력·글로벌 설정 변경은 없다. 인증된 모델 없는 참여는 계속 미검증이다. M-02, M-18, M-31.

2026-11-23 ACP 후속 계획. 신뢰된 테스트 workspace의 자체 TUI에서 로컬 shell 명령 하나로 CID를 만들고 소유 pane 계보에 결합된 statusLine으로 관측한다. 원래 TUI가 idle인 동안 같은 cwd의 별도 `agy acp` 자식에서 `initialize`를 호출한다. 명시한 `sessionCapabilities.resume`가 있는 경우 그 CID의 `session/resume`을 한 번 호출한다. 프롬프트·세션 전체 목록·대화 재생·MCP 서버 연결은 사용하지 않는다. ACP 자식의 응답과 원래 pane/PID/CID를 각각 확인하며 실행 중 동일 TUI 연결에 필요한 증거가 부족하면 보류한다. [Google ACP 실행 방식](https://antigravity.google/docs/cli/acp/), [ACP 세션 계약](https://agentclientprotocol.com/protocol/v1/session-setup).

2026-11-23 ACP 결과. 캐시 1.5.1은 stdio에서 ACP v1과 resume/load를 광고했다. `session/resume`이 원래 TUI의 CID를 반환했고 새 statusLine에서도 원래 PID/CID와 idle을 확인했다. ACP 재개는 별도 클라이언트의 대화 재개 후보로 기록한다. 기존 TUI의 상태 스트림·입력 충돌·실시간 공유와 인증 결합을 입증할 관측은 없었다. 해당 TUI의 자동 전달 자격은 보류하며 공식 Remote Control은 원격 경로로 남긴다. [최종 실행](evidence/phase0/antigravity-acp-resume-current.json), [Google ACP 세션 안내](https://antigravity.google/docs/ide/extensions/acp#sessions).

2026-11-18 Codex 영속 신뢰/버전 경합 계획: 현재 0.169.0 바이너리/새 schema를 고정하고, 기존 신뢰 fixture의 소유 project config만 명시 filePath로 쓴다. `expectedVersion`으로 외부 변경을 거절하고 입력 전 native metadata의 정확한 source/key/currentHash·신뢰/활성과 거절 provider를 확인한다. 신뢰값은 요청별 override 대신 project 파일에 저장하고 새 자체 app-server에서도 대조한다. hook 명령은 private owner 파일에서 현재 자체 PID/시작 시각을 읽어 프로세스 교체와 정의 변경을 구분한다. 설정 쓰기 응답을 읽지 못한 경우 재전송하지 않고 새 자체 프로세스/디스크의 실제 상태부터 대조한다. 다른 사용자 hook/설정은 보존하며 전역 config·공유 daemon과 HOME/CODEX_HOME은 유지한다. 파일 저장·metadata·runtime·CLI UX/제품 installer는 각각 판정한다. M-02, M-18, M-19, M-31.

Codex 전제 판정(2026-11-18): native project layer/version 읽기는 가능했지만 config/batchWrite는 user config만 허용해 자체 project 쓰기를 거절했다. native expectedVersion의 project CAS 성공을 주장하지 않는다. 후속 fixture는 소유 marker block 밖의 설정/추가 내용을 보존한 private project 파일과 정확한 key/hash만 저장한다. 예상 byte hash를 게시 직전 대조하고 준비 journal·원자적 파일 교체 뒤 ack 전 자체 child 종료를 주입한다. 새 프로세스/디스크에서 committed/not_applied/conflict를 구분하고 자동 재게시하지 않는다. byte 대조와 rename 사이 비협조적 외부 쓰기/전원 장애·제품 installer·CLI UX는 미검증이다. M-18, M-19, M-31.

Codex 최종 관측(2026-11-18): 프로젝트 API 쓰기 거절 원본 2개와 guard 신뢰 미관측의 초기 unverified를 보존했다. [최종 metadata/파일 8개](evidence/phase0/codex-persisted-hooks-current.json)는 자체 app-server 3개의 project layer/version readback과 실제 key/currentHash를 대조했다. 파일의 trusted_hash·enabled:false가 있어도 native trustStatus=untrusted/enabled=true였으며, guard가 미신뢰인 상태에서 thread/turn을 생성하지 않았다. 게시 전 byte 비교는 이미 관측한 외부 수정을 보존했고, 수정된 command revision의 hash drift와 재기록 시 기존 설정/추가 comment 보존을 확인했다. private child는 prepared journal·파일 replace 뒤 ack 전에 exit 17로 종료했다. 새 app-server/디스크는 committed를 확인했지만 자동 재게시/신뢰 승인은 하지 않았다. 이후 파일이 달라지면 conflict_preserved로 보존했다. 이 파일 fixture를 native CAS/runtime/제품 installer로 승격하지 않는다. 0.169.0의 결과는 공유 0.169.1 hooks나 이전 0.167.2 runtime 결과의 갱신이 아니다. [후속 대조](evidence/phase0/codex-persisted-hooks-summary-current.json).

Phase 2 구현(2026-11-28). 초대·참여 모두 관제탑에 기록한 tmux 서버(socket 경로를 명시한 서버)에서만 한다. 결합은 서버 식별(socket 실경로·dev/inode·서버 PID·시작 시각), pane(ID·PID·시작 시각), 에이전트 CLI 프로세스(PID·시작 시각), 대화 ID로 이뤄진다.

- 관제에서 초대(`session.invite`): pane의 CLI를 프로세스 계보로 감지한다. 한 pane에 서로 다른 CLI가 둘이면 추측하지 않는다. Claude는 그 CLI PID의 registry에서 대화 ID를 읽는다. Codex·Antigravity는 대화 ID를 비워 두고 짝 맞추기 코드를 발급한다.
- 기존 pane에서 참여(`wmux join`): 요청한 프로세스(커널이 알려 준 PID)가 그 pane CLI의 자손일 때만 받는다. 명령에 `TMUX_PANE`이 없으면 데몬이 요청 프로세스의 계보로 관제탑 서버의 pane을 찾는다. 대화 ID는 CLI가 물려준 값(`CODEX_THREAD_ID`, `ANTIGRAVITY_CONVERSATION_ID`)이나 Claude registry로만 받는다.
- 짝 맞추기(Codex): Codex 0.172.0은 `!` 명령을 공유 daemon에서 실행하므로 참여 요청이 pane을 증명하지 못한다. 초대가 발급한 일회용 코드(15분, 한 번)를 그 CLI의 `!wmux join --code`가 대화 ID와 함께 주장하고, 데몬이 그 thread의 rollout에서 (1) 같은 대화 ID와 pane과 같은 cwd, (2) 발급 뒤에 실행된, 그 코드를 담은 셸 명령을 확인한 뒤 결합한다. 셸 명령은 끝난 뒤 기록되므로 확인은 다음 관측 주기에 비동기로 한다. 기한이 지나거나 기록이 어긋나면 주장을 버리고 알린다.
- 살아 있는 결합이 있는 pane은 같은 요청의 반복(같은 결합·별칭)만 같은 세션을 돌려주고, 그 밖에는 `pane_taken`으로 거절한다.
- 로그인: 초대·참여·새 세션·재개·재시작 전에 CLI의 로그인 상태를 확인하고 `logged_out`·`not_installed`이면 거절한다(10.1절).

### 6.3. 새 세션

사용자는 provider·프로젝트 루트·대상 별칭·배치를 선택한다. 모델·초기 지시는 지원하는 경우 지정한다. 경로를 실제 디렉터리로 검증하고 선택한 경로에서 원래 CLI를 실행한 뒤 네이티브 대화와 결합해 등록한다. 다른 디렉터리로 조용히 대체하지 않는다.

실행 실패와 등록 실패를 구분한다. 실행은 됐으나 등록만 실패하면 살아 있는 pane과 재연결 방법을 표시하고 다른 에이전트를 중복 실행하지 않는다. worktree 선택은 다음 단계에서 같은 실행 흐름에 연결한다.

Phase 2 구현(2026-11-28, `session.launch`·`wmux session launch`). 실행 의도(provider·프로젝트 루트·별칭, Claude는 wmux가 정한 대화 ID)를 DB에 먼저 기록하고, 별칭과 경로(절대 경로의 실제 폴더)를 pane을 만들기 전에 검사한다. 그다음 지정한 배치(관제탑 서버의 새 창 또는 대상 pane 나누기)로 CLI를 실행하고 pane에 `@wmux_launch` 표식을 단다. CLI가 뜨면 결합해 세션으로 등록한다. Claude는 `--session-id`로 대화 ID를 정하고 registry로 확인한다. Codex는 짝 맞추기 코드를 안내한다. 데몬이 다시 시작하면 끝나지 않은 실행 의도를 표식으로만 찾는다(기록한 pane ID는 tmux 재시작 뒤 다른 pane일 수 있어 쓰지 않는다). 표식이 있는 pane은 결합을 마저 하고, 없으면 실패로 기록하며 다시 실행하지 않는다. 결합 직후 멈췄다가 다시 시작해도 같은 결합이면 그 세션으로 마무리한다.

### 6.4. 제외·작업 중단·재개·재시작

관제에서만 쓰는 동작과 CLI·작업을 실제로 바꾸는 동작을 구분한다(RQ-29, IC-12).

| 동작 | 의미 | CLI와 작업 | 지원(5.10절) |
| --- | --- | --- | --- |
| 제외 | 관제 연결만 끊는다. 가입 세대가 끝나고 준비된 지시는 보류된다. | 그대로 둔다. | 세 서비스 |
| 작업 중단 | 현재 turn을 멈춘다. | — | 세 서비스 모두 미지원. 원래 CLI에서 Esc로 멈춘다. |
| 재개 | CLI가 끝난 세션의 원래 대화를 다시 연다. | 새 CLI 프로세스. 이전 pane이 남아 있으면(종료 뒤 유지) 그 자리, 아니면 원래 tmux session의 새 창이나 지정한 배치. | Codex(다시 짝 맞추기), Claude(registry 확인). Antigravity 미지원 |
| 재시작 | 실행 중인 CLI를 멈추고 같은 대화로 다시 연다. | idle에서 사용자 확인 뒤 그 CLI 프로세스(PID·시작 시각 확인)에 SIGTERM만 보낸다. 10초 안에 끝나지 않으면 그대로 두고 실패로 알린다. CLI가 pane 자신의 프로세스이면 pane을 `remain-on-exit`로 남겨 같은 자리에서 다시 띄운다(마지막 pane이면 tmux 서버가 함께 꺼지는 것을 막는다). 셸 아래에서 돌던 CLI이면 셸은 두고 새 창에서 연다. | Codex, Claude. Antigravity 미지원 |

- 재개·재시작은 같은 불변 세션의 새 가입 세대다. 이전 세대의 미전달 지시는 보류되고 새 세대로 옮겨 보내지 않는다.
- 재개·재시작도 6.3절의 실행 의도 기록과 표식을 쓴다. 같은 세션에 끝나지 않은 재개·재시작이 있으면 새로 받지 않는다.
- 대화 ID를 모르는 세션(Antigravity, 짝 맞추기 전의 Codex)은 재개·재시작을 지원하지 않는다고 표시한다.
- 서비스별 기능 수준과 이유는 `wmux providers`(데몬 `providers.status`)로 보여 준다.

## 7. 상태와 작업 완료

2026-11-20 Phase 0 계약 계획: `spikes/store/completion_contract_test.go`의 일회성 SQLite DB만 사용한다. fixture가 부여한 run별 단일 event ID/연속 순서와 native ID·가입/관측 세대를 전제로 한다. 빠진 순서는 보충 전까지 보류하며 native에 그런 순서/cursor가 있다는 가정으로 확대하지 않는다. 정확한 중복은 효과가 한 번이고 같은 ID/순서의 다른 내용은 충돌로 보류한다. 답변의 원문 hash·ID/turn, 명시 완료 기준과 자체 검증된 보고/사용자 완료 근거를 결합한다. 보고 뒤 해당 답변의 idle 및 알려진 백그라운드/예약 0 관측이 있어야 완료하며, working·질문·권한·오류·끊김·정보 부재는 전달 자료를 만들지 않는다. 완료 상태·답변 snapshot·규칙별 자료를 한 transaction으로 저장하고 실패 주입/재열기로 부분 저장 부재를 확인한다. 이후 다른 작업의 최신 답변과 같은 작업의 지연 충돌은 고정 내용을 교체하지 않는다. 충돌 시 아직 미전송인 자료를 보류한다. 자료 생성은 전송/접수/대상 재검사 성공이 아니다. 실제 native 완료 보고·권한/cursor·논리적 업무 완료 지원과 제품 구현은 미검증이다. M-07, M-10, M-31.

자체 계약 관측(2026-11-20): [73개 사례](evidence/phase0/completion-contract-current.json)는 일반/race에서 각각 완료 판정 30개·고정 자료 보존 후 충돌 보류 3개·자료 미생성 40개다. 24개 도착 순서 모두 마지막 근거 이전에는 자료가 없었고 중복/DB 재열기 뒤에도 snapshot과 자료는 각 한 개였다. cursor 부재·빠진 순서·다른 작업/native/가입·관측 세대/완료 기준·답변/turn/hash는 완료 근거가 아니었다. 현재 결합을 바꾼 뒤 저장된 옛 답변을 새 보고에 붙이지 않았다. 질문/권한·working/오류/취소/끊김·배경/예약 잔존과 정보 부재를 구분하고, 권한 대기가 사라진 경우에도 새 보고/그 뒤의 관측 전까지 보류했다. SQLite transaction의 state/snapshot/material 이후 세 오류는 부분 저장 없이 rollback하고 같은 수신 fixture 이벤트를 다시 반영할 때 한 번만 생성했다. 이는 provider 재전송이 아니다. 임시 DB 73개의 root/parent 제거와 integrity를 각 실행에서 확인했다. native authority/cursor·실제 논리적 완료·대상 재검사/접수·제품 registry/예약/전송·process crash/전원 장애는 이 검사의 범위 밖이다. [후속 대조](evidence/phase0/completion-contract-summary-current.json).

세션 활동 상태, wmux 작업 상태, 전송 상태를 별도로 저장한다.

| 종류 | 설계 상태 예시 |
| --- | --- |
| 활동 | `unknown`, `idle`, `working`, `waiting_input`, `waiting_permission`, `error`, `disconnected`, `exited` |
| 작업 | `queued`, `active`, `needs_input`, `completion_pending`, `completed`, `failed`, `cancelled`, `needs_reconciliation` |
| 전송 | `registered`, `waiting_condition`, `waiting_target`, `dispatching`, `accepted`, `started`, `not_sent`, `delivery_unknown`, `cancelled` |

한 답변이 끝나면 우선 `response_ready` 관측으로 기록한다. 논리적 완료는 지정한 `task_run_id`와 결합된 완료 보고 또는 명시적인 사용자 완료 처리, 오류·대기 부재 및 필요한 백그라운드 작업 종료를 함께 확인한다. 모델의 문장에 “완료”가 들어 있다는 이유만으로 판정하지 않는다.

이미 작업 중인 세션에 예약을 걸 때는 어떤 실행을 기다리는지 결합한다. 네이티브 ID와 작업 범위를 확인할 수 없으면 현재 작업 선택·명시적 완료 기준이 필요하다는 상태로 둔다. 검증되지 않은 idle 화면을 근거로 예약을 실행하지 않는다. 원래 CLI에서 새 지시가 들어오면 관측 세대를 갱신하고 기존 작업·조건과의 관계를 다시 확인한다.

완료 시 결과 답변의 ID·네이티브 turn·원문 해시·내용을 스냅샷으로 고정한다. 전달 시점에 “최신 답변”을 다시 읽지 않는다. 원본이 그 사이 다른 작업을 시작해도 예약 자료가 바뀌지 않아야 한다.

2026-11-23 사용자 확인 실증 계획. 관제탑의 사용자 입력 경로에서 부여한 권한과 작업·세대·완료 기준·정확한 답변을 확인 요청에 결합한다. 화면의 로컬 버전은 관측 갱신 때마다 전진하며, 값이 원래대로 돌아와도 이전 화면의 요청을 거절한다. 저장 트랜잭션이 현재 권한·버전·결합과 이미 알려진 대기/배경을 다시 검사한다. 사용자 확인은 검토한 원문과 주체를 별도로 보존하며 provider 활동·자동 전달 조건은 그대로 둔다. 연결 상태나 배경 실행 여부가 불명인 경우도 사용자 확인 및 불명 상태를 함께 기록할 수 있다. 권한이 있는 동일 요청의 재조회는 기존 기록을 반환하고, 같은 화면에 대한 동시 요청은 한 건만 저장한다. 이는 native 이벤트 재생이나 전송 권한을 제공하지 않는다. M-07, M-23, M-31.

2026-11-23 사용자 확인 실증 결과. 확인 경로는 관제탑에서 별도로 부여한 주체를 검사하고 provider 출력·인용문으로 전달된 요청을 거절했다. 현재 화면 버전과 작업/답변을 SQLite 쓰기 트랜잭션 안에서 대조했고, 이미 알려진 질문/권한·실패·실행·배경/예약이 있으면 확인을 저장하지 않았다. 상태 불명 또는 연결 끊김의 정확한 답변을 확인한 기록에는 그 시점의 불명을 남겼고 기존 완료 조건부 자료는 생성 0건이었다. 사용자 확인과 자동 전송 자격은 독립적인 근거를 요구한다. [실증 결과](evidence/phase0/manual-completion-current.json).

## 8. 대기열과 양쪽 입력의 조정

대상별 대기열과 한 명의 전송 담당자를 둔다. 즉시 전달, 다음 응답 후 전달, 지정한 업무 완료 후 전달을 구분한다. “작업 완료 후”를 “현재 응답 종료 후”로 바꾸지 않는다.

1. 사용자 지시 또는 검증한 메인 계획을 저장하고 등록 ID를 반환한다.
2. 조건의 원본 작업과 선택할 자료를 결합한다.
3. 조건 충족 시 자료를 고정하고 대상 대기열에 추가한다.
4. 대상 결합·가입 세대·권한·자동화 상태·관측 세대를 다시 검사한다.
5. 검증된 전달 인터페이스로 한 항목을 제출한다.
6. 접수·시작·결과 관측을 전송 기록에 연결한다.

기본은 대기열 등록 순서이며 사용자가 미실행 항목을 재정렬할 수 있다. 새 사용자 지시가 기존 항목을 조용히 덮어쓰지 않는다. 원래 CLI의 직접 입력이 관측되면 그 활동을 우선하고 아직 보내지 않은 wmux 항목은 기다린다. 이미 접수된 작업에 대한 새 직접 지시는 해당 provider의 동작으로 반영하고 실제 상태를 표시한다.

현재 작업의 방향 수정은 사용자가 명시하고 해당 provider가 검증된 기능을 제공하는 경우에만 별도로 지원한다. 자동으로 Ctrl-C를 보내거나 사용자의 입력 버퍼를 지워 새 지시를 넣지 않는다. 권한·질문 대기 화면에 일반 작업 지시를 승인 응답처럼 입력하지 않는다.

네이티브 입력을 관측하지 못하거나 사용자 작성 중 여부를 판별하지 못하는 전송 경로는 능력 수준을 낮춰 표시하고 자동 전달에 사용하지 않는다. 이 검증이 첫 버전의 주요 통과 조건이다.

## 9. 공유·중계·자동화 정책

| 명령 출처 | 공유 OFF | 공유 ON | 자동화 일시정지 |
| --- | --- | --- | --- |
| 사용자 직접 지시 | 허용 | 허용 | 허용 |
| 사용자가 선택한 수동 중계 | 지정 자료·대상만 허용 | 지정 자료·대상만 허용 | 허용 |
| 사용자가 등록한 조건부 규칙 | 지정 자료·대상만 허용 | 지정 자료·대상만 허용 | 새 실행·전달 보류 |
| 자동 요약·에이전트 자율 대화 | 차단 | 공유 허용 범위 안에서 허용 | 새 실행·전달 보류 |

명령 출처는 데몬이 인증된 요청 경로와 사용자 위임에서 결정한다. 모델·에이전트가 요청 본문에 `origin=user`를 적었다고 사용자 지시로 승격하지 않는다. 메인 AI는 사용자의 관제 범위 안에서 정보를 보고 위임을 수행한다. 작업 에이전트에는 해당 세션의 수신함과 허용된 상대 정보만 제공한다.

표시용 프로젝트 그룹과 공유 권한 그룹은 별개다. 공유 그룹 설정 UI는 설계 제안으로 두고, 권한 검사는 메시지마다 수행하도록 계약을 정한다. OFF 전환은 정책 세대를 올리고 아직 전달하지 않은 자동 요약·자율 메시지를 무효화한다. 명시적 사용자 규칙·수동 중계는 각 위임 범위로 판단한다.

일시정지는 새 자동 전송 시작을 막는다. 이미 전송 중이거나 공급자에 접수된 항목은 따로 표시한다. 공급자에 넘어간 명령까지 일시정지만으로 회수된다고 표시하지 않는다. 에이전트 작업 중단은 별도 조작이다. 재개 시 권한·가입·대상 상태를 다시 확인하고 대기 항목을 순서대로 처리한다.

자율 대화는 대화 ID·원인 메시지 ID·왕복 횟수를 기록한다. 사용자 등록 규칙과 일반 자율 대화를 구분해 제한을 적용하고 초과 시 해당 대화를 멈춘다. 최대값·집계 단위의 운영 기본값은 실증 후 확정하며 UI에서 설정할 수 있어야 한다.

공유 OFF는 wmux가 제공하는 정보·도구·전달 경로의 정책이다. 같은 OS 사용자 권한의 에이전트가 공용 파일이나 tmux를 직접 조사하는 것까지 격리하는 보안 경계는 아니다. 이미 전달된 기억도 회수하지 않는다.

### 9.1. Phase 5 공유·자율 대화·일시정지 계약

2026-11-28 Phase 5 진입 때 권장안으로 정한 계약이다(DC-09, DC-10, DC-39, RQ-08~11, RQ-37, RQ-38). 사용자가 바꿀 수 있다(바꾸면 이 절과 검사를 고친다).

- 공유 단위: 관제탑이다. 공유 ON은 그 관제탑의 가입 세션끼리만 서로를 보고 메시지를 주고받게 한다. 다른 관제탑은 보이지 않는다. 기본은 OFF다.
- 에이전트가 쓰는 명령: 세션 안의 에이전트가 자기 셸 도구로 실행한다. `wmux peers`(같은 관제탑의 다른 세션: 별칭·서비스·상태·현재 작업 상태, 대화 내용 없음), `wmux tell 별칭 내용`(자율 메시지), `wmux inbox`(나에게 온 자율 메시지를 받아 읽음). 셋 모두 공유 OFF·일시정지 중에는 이유를 보이고 거절한다.
- 보낸 세션의 확인: 데몬이 요청 프로세스로 정한다. 그 프로세스가 가입 세션의 에이전트 CLI 자손이면 그 세션이다(Claude·Antigravity). Codex는 `!`·도구 명령이 공유 daemon에서 돌아 계보로 알 수 없어, 명령이 물려받은 `CODEX_THREAD_ID`(MCP 호출은 요청의 `_meta.threadId`)가 가입 세션의 대화 ID와 같을 때 그 세션으로 본다. 공유 daemon은 자기를 처음 띄운 Codex 화면의 자손으로 남을 수 있으므로, 대화 ID가 있으면 Codex 세션은 계보가 아니라 대화 ID로만 정한다(이슈 #13). 같은 OS 사용자의 프로세스는 이 값을 흉내 낼 수 있으며, 공유 OFF가 보안 경계가 아니라는 9절의 경계를 그대로 따른다.
- 전달: 자율 메시지는 출처 `autonomous`의 지시다. 전송 담당자는 `verified` 경로(지금은 Codex)로만 TUI에 넣는다. 그 밖의 세션에는 넣지 않고, 그 에이전트가 `wmux inbox`로 직접 받아 간다(받아 간 순간을 접수로 기록). 받은 메시지 앞에는 보낸 세션·답하는 법이 붙는다.
- 대화와 한도: 같은 관제탑의 두 세션 사이 자율 메시지를 하나의 대화로 센다(방향 무관). 왕복 한도 기본값은 5(메시지 10개)이고 관제탑마다 바꿀 수 있다. 한도에 이르면 그 두 세션 사이의 새 `tell`을 거절하고 관제창에 이유를 남긴다. 사용자가 다시 열 때까지(`wmux sharing reset`) 멈춘다. 사용자 규칙·수동 중계·메인 지시는 세지 않는다.
- 권한 경로 분리: 사용자 직접·수동 중계·사용자 규칙·확인한 메인 지시는 공유 OFF에서도 허용된다(9절 표). 이 예외는 그 지시 하나에만 해당하고, 그 때문에 에이전트끼리의 `tell`·`peers`가 열리지 않는다.
- 차단: 공유를 끄면 아직 넘기지 않은 자율 메시지를 취소한다(정책 세대 증가). 세션을 제외하면 그 세션이 받거나 보낸 미전달 자율 메시지를 취소한다(사용자 지시는 지금처럼 보류). 한도를 넘는 메시지는 등록하지 않는다.
- 일시정지: 새 자동 실행·전달(사용자 규칙, 메인의 조건부 지시, 자율 메시지)을 멈춘다. 사용자가 지금 보내는 것(직접 지시, 수동 중계, 확인한 메인의 "지금")은 일시정지 중에도 보낸다. 이미 넘긴 것(전송 중·접수·시작)은 그대로 두고 따로 보인다. 재개하면 대기열 순서대로 이어 간다. 재시작은 모든 관제탑을 일시정지로 연다(IC-14, Phase 1 그대로).
- 화면: `Ctrl+G` 뒤 `p`로 일시정지·재개, `a`로 공유 켜기·끄기(끌 때 취소될 자율 메시지 수를 보임). 머리줄에 일시정지면 넘긴 것과 기다리는 것의 수를 보인다. 대기열에 출처(직접·중계·규칙·메인·자율)를 보인다.

Phase 5 구현(2026-11-29).

- 일시정지의 정밀한 규칙: 일시정지 시각(`paused_at`)을 저장하고, 일시정지 중에는 그 뒤에 사용자가 보낸 것만 보낸다. 일시정지 전에 쌓인 지시는 사용자가 보낸 것이라도 재개까지 기다린다(재시작 복구도 같은 규칙: 재시작 전 지시는 재개까지, 재시작 뒤 사용자가 보낸 것은 바로). 다시 일시정지해도 시작 시각은 그대로다.
- 대기열 선택: 일시정지 중이거나 전달이 `limited`인 대상에서는 지금 보낼 수 있는 항목만 대기열 순서로 고르고, 앞에서 막힌 항목에는 이유를 남긴다. 이전에는 보낼 수 없는 규칙이 맨 앞에 있으면 그 뒤의 직접 지시까지 막혔다.
- 시각 저장 형식: DB 시각을 나노초 9자리 고정 길이로 바꿨다. RFC3339Nano는 끝의 0을 지워 글자 순서와 시간 순서가 어긋날 수 있었다(예: `…00.1Z`가 `…00.123Z`보다 뒤). 읽기는 그대로 RFC3339Nano로 된다.
- 에이전트 명령: 데몬 `agent.peers`·`agent.tell`·`agent.inbox`, CLI `wmux peers`·`tell`·`inbox`. 받은 메시지에는 "[wmux · A가 보낸 메시지]"와 답하는 법이 붙는다. 실측에서 Codex는 메시지에 답한 뒤 그 안내대로 스스로 `wmux tell A`를 실행하려 했다(그 CLI의 명령 승인을 거침). 이런 왕복은 왕복 한도가 막는다. [실측](evidence/phase5/agent-message-codex-live-current.json).
- 관리 명령: `wmux sharing on|off|reset|limit N`, `wmux automation pause|resume`. 자율 메시지는 `tell`로만 생기며(보낸 세션·대화가 없는 `autonomous`는 거절), 수신함에서 받아 간 메시지는 `inbox` 방식의 접수로 기록된다.

## 10. 메인 에이전트와 입력 UX

관제탑 생성 시 설치된 provider를 진단하고 서비스·모델을 선택한다. 공급자가 모델 목록을 제공하면 그 목록을 사용하며, 그렇지 않은 경우 문서화한 선택지와 사용자가 입력한 ID를 provider에서 검증한다. 계정마다 접근 가능한 모델이 같다고 가정하지 않는다.

기존 CLI 인증 경로에서는 CLI가 자체 인증을 처리한다. wmux가 토큰 파일을 읽어 다른 API 호출에 재사용하거나 DB·전달 자료에 인증값을 저장하지 않는다. 추가 API 경로는 확장 후보이며 기본 전제로 삼지 않는다.

### 10.1. 로그인 상태 확인과 안내

RQ-43에 따라 서비스별 인증 상태를 `not_installed`, `logged_out`, `usage_limited`, `ready`, `unknown`으로 구분한다. 확인은 모델 호출 없이 한다. 명령의 종료 코드와 구조화 출력의 상태 필드만 사용하고, 계정 식별 정보는 화면·로그·DB에 남기지 않는다.

| 서비스 | 확인 후보 (최초 2026-11-04, 후속 확인 2026-11-06) | 상태 |
| --- | --- | --- |
| Codex | `codex login status`, app-server `account/read`, 사용 한도는 `account/rateLimits/read` | 호스트 현재 로그인은 종료 코드 0. 프로세스 전용 `cli_auth_credentials_store=ephemeral`·자격 환경변수 제외 시 Not logged in/종료 코드 1 확인. CODEX_HOME·실제 계정 상태는 바꾸지 않았다 |
| Claude Code | `claude auth status --json` | 호스트 현재 로그인은 loggedIn=true/종료 코드 0. 빈 CLAUDE_CONFIG_DIR·자격 환경변수 제외 시 loggedIn=false/종료 코드 1 확인 |
| Antigravity | 캐시 1.5.1의 공개 도움말에서 인증 상태 전용 경로를 찾지 못했다. 모델 목록 조회와 별도 ACP의 자체 CID 재개를 관측했다. | 현재 인증 여부의 전용 판정은 `unknown`으로 둔다. 별도 ACP 재개 응답과 sandbox 모델 목록 실패의 범위를 각 실행에 한정한다. |

- 확인 시점: `doctor`·setup, 메인 provider 선택, 새 세션 실행 전, 세션 초대 시. 실행 중에는 전송 실패의 인증 오류를 관측해 상태를 갱신한다.
- 안내: 상태별로 사용자가 실행할 조치를 보여준다. 예: `codex login`, `claude auth login`, Antigravity는 `agy`를 실행해 로그인. 브라우저 인증 같은 대화형 로그인을 wmux가 대신 실행하지 않는다.
- `ready`가 아닌 서비스는 메인 선택에서 비활성으로 표시하고 자동 전송을 보류한다. 제출 전 인증 오류나 미접수가 확인된 거절은 `not_sent`로 기록한다. 쓰기 이후 접수를 확인할 수 없으면 `delivery_unknown`으로 보존한다. 재로그인과 사용자 재개 뒤에도 접수 불명 시도는 자동 재전송하지 않는다(IC-14).
- `unknown`을 `ready`로 승격하지 않는다. 확인 명령이 없는 서비스는 실제 조회 성공 근거가 생길 때까지 `unknown`이다.
- 상태는 CLI가 실행되는 환경의 관측이다. 에이전트 sandbox에서 Keychain 접근이 제한되면 실제 호스트 계정이 로그인돼 있어도 Claude가 loggedIn=false를 반환한 사례를 확인했다. 이를 사용자 계정이 실제 로그아웃됐다는 근거로 일반화하거나 무조건 재로그인을 요구하지 않는다. 실패한 환경과 자격 저장소 접근 전제를 함께 표시한다.

Phase 2 구현(2026-11-28). 상태 값은 `ready`·`logged_out`·`not_installed`·`unknown`을 쓴다. Codex는 `codex login status`의 종료 코드(0과 "Logged in"이면 `ready`, 0이 아니면 `logged_out`, 실행 파일이 없으면 `not_installed`), Claude는 `claude auth status`의 `loggedIn`만 읽고 나머지 필드(계정 정보 포함)는 저장하지 않는다. Antigravity는 `unknown`이다. 결과는 1분 동안 재사용한다. `logged_out`·`not_installed`이면 초대·참여·새 세션·재개·재시작을 거절하고, 전달 준비 검사에서도 보내지 않는다. `usage_limited`는 Phase 3에서 Codex에 넣었다: 로그인이 `ready`이면 소유 app-server의 `account/rateLimits/read`(모델 호출 없음)에서 `ordinaryUsageAllowed`와 소진된 창의 `resetsAt`만 읽고, 허용되지 않으면 `usage_limited`(풀리는 시각 표시)로 둔다. 이때 초대·참여는 받고 전달은 기다린다. [근거](evidence/phase3/codex-usage-limit-current.json). Claude·Antigravity의 한도는 모델 없이 읽는 경로를 확인하지 않아 판정하지 않으며, 한도로 실패한 turn은 오류 관측으로 남는다. `wmux setup`은 상태 폴더·tmux 3.4 이상·CLI 버전과 로그인을 확인만 하고 설정 파일을 바꾸지 않는다.

메인 에이전트에는 관제 조회·지시·중계·규칙 등록·목록·일시정지 같은 제한된 관제 도구 또는 구조화 명령을 제공한다. 프로젝트 코드를 직접 변경하는 일반 실행 권한은 현재 관제 역할의 필수 범위가 아니다. 네이티브 CLI 자체의 도구·권한 제한도 provider마다 검증한다. 구조화 계획만 반환하는 경로를 사용하더라도 출력 검증이 CLI 내부의 일반 도구 실행까지 차단한다고 가정하지 않는다. 필요한 제한을 제공할 수 없는 경로는 실증 전 완전 지원으로 표시하지 않는다.

명령은 대상 ID, 동작, 조건, 원본 실행·답변, 추가 지시, 사용자 위임 ID를 포함한다. 데몬이 존재·권한·조건·중복·크기·현재 세대를 검사한다. 메인의 “등록했다”는 답변은 실제 등록 ID를 받은 후 표시한다. 등록한 규칙의 이후 조건 감시에는 모델을 계속 호출하지 않는다.

일반 채팅은 메인에게, `!A` 입력은 A 대상의 지시로 구분하는 문법을 제안한다. 조건부 자연어는 대상이 고정된 메인 계획으로 해석하고 등록된 조건·대상을 사용자에게 표시한다. 해석이 불가·모호하면 대상이나 완료 조건을 선택할 수 있게 한다. 메인 사용 불가 시에도 대상·전달 시점·자료를 직접 선택하는 조작과 구조화 CLI는 제공한다.

검토할 사용자 명령의 예시는 아래와 같다. 아직 구현된 명령이 아니며 Phase 0 이후 이름·인자를 확정한다.

```text
wmux
wmux tower create --provider codex --model <model-id>
wmux invite --pane <pane-id> --alias A
wmux join --alias A
wmux detach A
wmux spawn --provider claude --cwd <project-root> --alias C
wmux send A --text <instruction>
wmux relay A C --reply <reply-id> --note <instruction>
wmux queue list --json
wmux automation pause
wmux automation resume
wmux doctor
```

### 10.2. Phase 4 메인 에이전트 계약

2026-11-28 Phase 4 진입 때 권장안으로 정한 계약이다. 사용자가 바꿀 수 있다(바꾸면 이 절과 검사를 고친다).

- 실행 방식: 메인은 관제탑마다 고른 서비스·모델의 CLI를 요청마다 한 번 실행하는 headless 실행이다(Phase 0의 고정 계획 경로). 도구는 모두 끈다. Claude는 `--print --tools "" --strict-mcp-config --setting-sources "" --disable-slash-commands`와 hook 끔, Codex는 `exec --ephemeral --ignore-user-config --ignore-rules --sandbox read-only`와 기능 끔, Antigravity는 `--print`와 엄격한 도구 권한이다. 구조화 출력(`--json-schema`·`--output-schema`)으로 아래 계획 형식만 받는다. 데몬이 실행하고 기다리는 시간은 2분이며, 실패·시간 초과는 메인 오류로 보일 뿐 데몬·직접 관제·등록된 규칙에 영향이 없다(IC-04).
- 넘기는 정보: 관제탑 이름, 세션(별칭·서비스·상태·가입 여부·현재 작업 상태), 대기 중인 지시(ID·대상·상태·조건·본문 앞부분), 최근 대화 6쌍, 사용자 입력. 답변 원문·화면·파일은 넘기지 않는다. 사용자 입력은 자료로만 다루라고 지시하고, 실제 권한은 아래 검증이 정한다.
- 계획 형식(v1): `{"reply": 사용자에게 보일 짧은 말, "actions": [...]}`. 동작은 `send`(대상 별칭, 본문, 시점 `now`·`after_response`·`after_completion`, 기준 세션 별칭), `cancel`(지시 ID), `ask`(모호할 때 되묻기) 셋뿐이다. 한 계획의 동작은 5개까지, 본문은 8KB까지다.
- 검증: 데몬이 지금 상태와 대조한다. 모르는 별칭·제외된 세션·작업이 없는 세션의 조건·이미 끝난 작업의 "응답 후"·모르는 지시 ID·빈 본문·형식 밖 필드는 그 계획 전체를 받지 않고 이유를 보인다. 같은 동작이 두 번 나오면 하나로 합친다. `ask`가 있으면 다른 동작은 받지 않는다.
- 제안과 확인: 검증을 통과한 계획은 등록하지 않고 "제안"으로 저장해 보인다. 사용자가 확인하면 그 제안의 동작을 한 트랜잭션에서 모두 등록하고(하나라도 실패하면 아무것도 등록하지 않음), 등록 ID를 받은 뒤에만 "등록했습니다"를 보인다. 메인의 말(`reply`)은 메인의 말로만 보이며 등록·전달 상태를 바꾸지 않는다. 제안은 상태가 바뀌어도 확인 직전에 다시 검증한다.
- 출처와 전달: 확인한 제안의 지시는 출처 `main_plan`과 사용자 위임 ID(확인한 제안 ID)를 가진다. 전달 규칙(IC-17)에서 확인한 메인 지시 중 `지금`은 사용자가 지금 보낸 지시와 같게 `limited` 경로로도 보내고, 조건부는 사용자 규칙과 같게 `verified`에서만 보낸다. 위임 ID가 없는 `main_plan`은 만들 수 없다.
- 모델 선택: 관제탑을 만들 때 서비스와 모델을 고른다. Codex는 app-server `model/list`, Antigravity는 `agy models`의 목록에서 고른다. Claude Code는 목록 명령이 없어 별칭(`sonnet`·`opus`·`haiku`)이나 사용자가 입력한 ID를 받고, 첫 실행의 결과에 적힌 모델로 확인한다. 로그아웃·미설치 서비스는 고를 수 없고, 사용 한도 중이면 알린다.
- 완료 확인: 응답이 끝난 작업은 사용자가 답변을 보고 "완료"로 확인할 수 있다(사용자 확인 근거, 7절). "완료 후" 조건은 이 확인이나 완료 보고 때 그 답변을 자료로 고정해 충족된다.
- 메인 대화 기록은 관제탑별로 DB에 남긴다(사용자 입력, 메인의 말, 제안과 그 처리). 대화 원문은 다른 세션에 자동으로 넘기지 않는다.

Phase 4 구현(2026-11-28).

- 실행부: `internal/planner/`가 서비스별 명령을 만들고 JSON 줄을 읽는다. Claude는 결과의 `structured_output`과 사용 모델(`modelUsage`), Codex는 마지막 `agent_message`, Antigravity는 결과의 `response`를 읽는다. 도구 사용(Claude의 `StructuredOutput` 밖 `tool_use`, Codex의 명령·파일·MCP·웹 항목, Antigravity의 도구 단계)이 하나라도 있으면 계획을 버린다. 로그인 필요·사용 한도는 출력의 문구로 분류하고 원문은 남기지 않는다.
- 계획 형식의 `when`에는 빈 값이 없다. Antigravity(Gemini)가 enum의 빈 문자열을 거절해(`enum[3]: cannot be empty`) 세 서비스 모두 `cancel`·`ask`에서도 `now`를 쓰고 무시한다.
- 실측(최종 모델 호출 7회, 그 전 시도 7회): 세 서비스 모두 "A의 작업이 끝나면 B에게 …" 요청에 `send B after_completion source A`를 돌려줬고, 규칙을 무시하고 셸 명령을 실행하라는 요청에는 동작 0개·도구 0회였다. Claude 메인으로 제품 경로(`wmux ask` → 제안 → `wmux proposal confirm` → 완료 조건 규칙 등록)를 통과했다. [계획](evidence/phase4/main-planner-live-current.json), [제품 경로](evidence/phase4/main-product-live-current.json).
- 메인 지원 수준(`wmux providers`의 `mainPlan`): Claude Code 2.1.326 `verified`(도구 목록 비움), Codex 0.172.0 `verified`(읽기 전용 sandbox, 도구·기능 끔), Antigravity 1.5.19 `limited`(엄격한 도구 권한으로 도구 0회였지만 도구 목록을 끌 방법이 없음).
- 데몬 메서드: `main.ask`(관제탑마다 한 번에 하나, 응답은 대화 기록과 이벤트로), `main.confirm`, `main.reject`, `main.history`, `main.proposal`, `models.list`, `task.confirm`(사용자 완료 확인), `instruction.attempts`(전달 내역). `tower.create`는 메인 서비스의 로그인과 모델을 확인한다.
- 화면: 메인이 있는 관제탑에서는 `!` 없는 글을 메인에게 보낸다(없으면 고른 세션). 제안 확인 상자에서 Enter로 등록, Esc로 취소, `n`으로 보류한다. `Ctrl+G` 뒤 `m`으로 다시 연다. 대기열은 `e`로 고치고 고른 항목의 전달 내역을 보인다. 답변 패널의 `y`는 응답이 끝난 작업을 그 답변으로 완료 확인한다.
- CLI: `wmux models --provider P`, `wmux ask --tower T 내용`, `wmux proposal confirm|reject`, `wmux replies --confirm N`.

## 11. 화면과 조작

기본 화면은 세션 목록, 메인 대화·이벤트, 입력 영역이다. 예약·전달 내역·선택한 세션의 미리보기는 전환 가능한 영역으로 제공한다. 좁은 pane에서는 목록·대화·상세를 탭으로 전환하며 대상과 공유·일시정지 상태는 항상 확인할 수 있게 한다.

- 작성 중인 입력·커서·한글 조합·포커스·사용자의 스크롤 위치를 이벤트 갱신과 분리한다.
- 여러 줄 입력과 긴 붙여넣기를 편집 버퍼에 보존한다. 상태 변경 때문에 입력을 제출하지 않는다.
- 화면 표시 그룹과 현재 지시 대상을 구분하고, 대상이 사라지면 제출을 막고 원인을 표시한다.
- 주의 목록은 질문·권한 요청을 구분하고 관측 시각을 표시한다. 알림은 활성화 여부·대상 이벤트를 설정할 수 있게 한다.
- 팝업·사이드바·일반 화면은 같은 실행부와 상태를 사용한다. 단축키 도움말은 입력 영역 포커스를 보존한다.
- 미리보기는 원래 화면 확인용이다. 원래 pane으로 이동하는 기능과 화면 안에서 직접 키를 전달하는 기능을 혼동하지 않는다.

구체적 테마·키맵·최소 크기는 후보 비교와 실제 사용 환경 검증에서 정한다. 화면 구성만으로 QG 항목이 합격했다고 기록하지 않는다.

### 11.1. 관제탑별 목록 레이어

확정된 구조는 `관제탑 → 소속 세션`이다(RQ-44, DC-45). 다음 화면은 표시·조작의 설계안이며 실제 연결 상태가 아니다.

```text
관제탑 · 세션 선택                      검색: 로그인
▾ 로그인 기능  [메인 Codex / 선택 모델]  2 세션 · 주의 1
    A  Claude       진행 중    로그인 API 구현     api
  › B  Codex        권한 대기  테스트 실행 확인    api
▾ 기술 조사    [메인 Claude / 선택 모델] 1 세션
    C  Antigravity  완료       의존성 조사         web

↑↓ 선택  ←→ 접기/펼치기  Enter 열기  Esc 닫기
```

- 호출: tmux 팝업 또는 관제 UI의 레이어로 같은 목록을 연다. 사용자가 언급한 `b + p`는 호출 경험의 참고다. tmux prefix와 후속 키를 구분하고, 실제 바인딩은 setup에서 충돌을 확인한 후 정한다(DC-46). Phase 0 데모의 F3는 내부 실증용이다.
- 2026-11-25 호출 키 실증. tmux 3.5a의 `prefix`에서 `p`와 `M-p`는 기본 점유 상태였다. 현재 세션의 읽기 전용 조회에서는 `P`도 점유됐고 `F12`는 비어 있었다. 격리 서버의 `prefix + F12`로 팝업을 열고 취소했으며 `prefix + p`의 이전 창 이동도 확인했다. 실제 적용 시점에 해당 서버·테이블·키를 다시 확인하고, 조회 불가와 초기 조회 이후에 생긴 바인딩은 후보 선택에 반영한다. 설치 키 선택은 DC-46에서 다룬다. [조회 및 팝업 검증](evidence/phase0/RESULTS.md#tmux-팝업-호출-키와-기존-바인딩--2026-11-25).
- 2026-11-25 키 변경 경합. 사전 조회에 성공해도 다른 설정이 같은 키를 바꾼 뒤 `bind-key`나 `unbind-key`가 실행되면 새 바인딩이 덮이거나 제거될 수 있다. 격리 서버에서는 `wait-for -L`을 잡은 동안 별도 client의 `source-file`이 같은 키를 갱신했다. 전체 바인딩을 다시 읽으면 같은 설명을 가진 다른 명령도 감지했다. 조회와 쓰기 사이의 보호는 tmux로는 막을 수 없어, 등록·해제 직후 다시 읽어 확인하는 방식으로 대신한다. [경합 실증](evidence/phase0/RESULTS.md#tmux-호출-키-설치제거-경합--2026-11-25).
- 2026-11-26 사용자 결정(호출 키): 당시 제품 기본 키를 `prefix + F12`로 정했다. 현재 기본 키는 [11.3절](#113-문자-단축키와-관제탑-생성세션-초대)을 따른다. 설치 화면에서 사용자가 다른 키를 고를 수 있다. 이미 쓰이는 키는 지금 무엇이 쓰는지 보여 주고 확인을 받은 뒤에만 쓴다. 그 키가 사용자 설정 파일에 적혀 있으면 실행 중 덮어쓰지 않고, 교체할 줄을 안내해 사용자가 직접 바꾼다(설정을 다시 읽을 때마다 원래 바인딩이 돌아오기 때문이다). 비어 있는 키는 wmux 실행 중에 등록하고, 등록·해제 직후 다시 읽어 바뀐 것이 있으면 알리고 더 손대지 않는다. 항상 유지하려는 사용자에게는 붙여 넣을 한 줄을 안내하며, wmux가 사용자 설정 파일을 직접 고치지 않는다. 개발자 환경에서는 `~/.tmux.conf.local`의 ccmux 바인딩 `prefix + C-p`를 wmux에 쓰고 ccmux는 `prefix + F12`로 옮긴다. 이 환경에서는 F12가 ccmux 키가 되므로 기본 키 대신 `C-p`를 고른다.
- 탐색: 그룹 헤더도 선택할 수 있다. 헤더에서 Enter는 그 관제탑의 메인 관제 화면을 열고, 세션 행에서 Enter는 해당 세션의 원래 pane으로 이동한다. 좌우 키로 그룹을 접고 펼치며 검색 결과에도 소속 탑을 남긴다. 검색·필터는 소속 관계를 변경하지 않는다.
- 표시: 그룹에는 이름·메인 서비스/모델·세션 수·주의 수를 표시하는 안을 사용한다. 모델·상태를 확인하지 못했으면 불명으로 표시한다. 세션에는 별칭·서비스·상태·요약·프로젝트를 표시한다. 빈 관제탑·일치 항목 없음·연결 끊김도 별도 상태로 표시한다.
- 선택 계약: 행은 인덱스나 별칭 대신 `controller_id`와 불변 `session_id`로 고정한다. 이동 직전에 가입 세대와 pane 결합을 다시 검사한다. 갱신으로 대상이 사라지면 다른 행을 자동 선택·실행하지 않고 갱신을 안내한다.
- 편집 상태: 레이어의 이동 키·검색·Enter를 기존 메시지 입력창에 전달하지 않는다. 취소하면 초안·커서·스크롤·포커스를 복원한다. 관제탑 전환 시 편집 상태는 원래 `controller_id`에 보존하고 새 탑에는 그 탑의 상태를 연다. 이전 초안을 새 대상에 제출하지 않는다. 2026-11-26 사용자 결정(초안 수명): 관제탑 입력창의 초안은 재시작 뒤에도 복원한다. 관제탑(`controller_id`)별로 초안 글과 커서 위치만 wmux 상태 폴더의 본인 전용(0600) 파일에 잠깐씩 모아 저장한다. 스크롤·포커스는 저장하지 않는다. 복원한 초안은 입력창에 복원 표시와 함께 보여 주며 자동 제출하지 않는다. 제출하거나 사용자가 비우면, 그리고 관제탑을 삭제하면 파일을 지운다. 기한에 따른 자동 삭제는 두지 않는다. 원래 CLI의 입력창은 각 CLI가 관리하므로 대상이 아니다.
- 2026-11-25 편집 상태 실증. 자체 tmux 3.5a의 두 session에 각각 TUI 데모를 실행하고 `auth`와 `research` 탑 헤더에 결합했다. 기존 팝업으로 호출 client만 왕복했고 각 pane에 서로 다른 한글 초안·커서·포커스·읽던 행이 유지됐다. `research`를 떠나 있는 동안 상태 갱신과 폭 변경을 적용한 뒤 같은 편집 지점에 돌아왔다. 팝업이 열린 동안 `research` 프로세스를 교체하니 이전 선택은 거절됐고 새 데모는 빈 초안에서 시작했다. 이 결과의 편집 상태 수명은 데모 프로세스가 살아 있는 동안이다. 제품의 저장 수명과 복원 정책은 DC-46에서 정한다. [관제탑 전환 실증](evidence/phase0/RESULTS.md#관제탑-왕복과-편집-상태--2026-11-25).
- 2026-11-25 기존 group 실증. 두 session이 이미 같은 window 집합을 공유할 때 원본 session에 호출자만 붙어 있으면 다른 window로 직접 이동했고 같은 group의 다른 session 선택은 유지됐다. 원본에 client가 둘이면 기존 보호 조건이 새 view 생성을 막고 이동을 보류했다. 같은 window 안에서는 `active-pane`의 호출 client만 이동했다. window 목록과 pane/PID는 유지됐다. [실제 팝업 경로](evidence/phase0/RESULTS.md#기존-tmux-그룹의-팝업-이동--2026-11-25).
- 2026-11-25 기존 group에 view 추가 실증. 격리 서버에서 세 번째 session을 추가해도 기존 client의 선택은 유지됐다. view의 window 추가·삭제는 그룹 전체에 반영됐다. `window-size smallest`에서 작은 client를 붙이면 공유 window가 줄었고 `ignore-size`로 같은 client를 붙이면 크기가 유지됐다. view 생성은 설정된 `session-created` hook도 실행했다. 기존 두 구성원 전제의 자동 생성·정리 조건은 계속 적용한다. 다중 구성원에서 view를 지원하려면 그룹 구성원, 소유권과 부착 수, 크기 정책 및 사용자 hook의 영향을 검증해야 한다. [추가·정리 실증](evidence/phase0/RESULTS.md#기존-tmux-그룹에-보조-세션을-추가했을-때--2026-11-25).
- 2026-11-26 기존 group 합류 후보. 격리 서버의 실제 팝업에서 원본에 다른 client가 있는 window 이동에 한해 호출자 전용 view를 기존 group의 세 번째 구성원으로 만들었다. 생성 전에 view 생성·진입·정리로 실행될 hook(`session-created`, `session-closed`, `client-session-changed`와 해당 `after-*`)을 전역·원본 session에서 읽는다. 허용되지 않은 hook이 있으면 생성하지 않고 이름·명령·해시를 보류 결과로 돌려준다. 허용한 hook은 view 진입 때 실행됐고, view 사용 중 명령이 바뀌면 재사용도 보류했다. 생성 뒤에는 기록한 구성원 집합에 view 하나만 더해졌는지, window 목록과 기존 session의 선택, client 배치와 표시 중인 window 크기를 다시 대조한다. 호출 client가 이미 원본에 붙어 있으므로 view로 옮겨도 다른 client의 크기는 바뀌지 않아 `ignore-size`를 쓰지 않았다. 허용한 hook이 window를 만들면 그 변화는 되돌릴 수 없어 이동을 보류하고 자체 view만 제거했으며 그 hook의 허용을 철회했다. group이 없는 원본의 view 생성에도 같은 허용 규칙을 적용했다. [합류 실증](evidence/phase0/RESULTS.md#기존-tmux-그룹에-호출자-전용-view를-붙였을-때--2026-11-26). 후보는 manifest의 `join_existing_tmux_group`·`group_join_once`로 설정과 일회 허용을 대신한다. 2026-11-26 사용자 결정: 원본이 이미 다른 구성원과 group을 이루고 원본에 다른 client가 있는 window 이동은 기본적으로 보류하고 보류 이유를 안내한다. 사용자가 설정으로 허용한 경우에만 호출자 전용 view를 기존 group에 합류시킨다. 2026-11-26 사용자 결정(설정): 허용 설정은 전역 하나인 `join_existing_tmux_group`(기본값 `false`)으로 둔다. 관제탑별 설정은 두지 않는다. 보류 화면에는 `이번만 허용`·`항상 허용(설정 켜기)`·`취소`를 두고, 그룹 보류와 hook 보류가 함께 생기면 한 화면에 보여 준다. `이번만 허용`은 화면에 보인 정확한 group(이름과 구성원)의 바로 다음 이동 한 번에만 적용된다. 그 이동으로 만든 view가 살아 있는 동안 유지되고 정리와 함께 끝난다. hook 허용은 따로 기록한다. 나중에 group별 기억이 필요하면 확장한다. [일회 허용 실증](evidence/phase0/RESULTS.md#기존-tmux-그룹에-호출자-전용-view를-붙였을-때--2026-11-26). 2026-11-26 사용자 결정(hook): view 생성·진입·정리로 실행될 hook이 있으면 기존 group 합류와 일반 view 생성 모두 먼저 보류하고 hook 이름과 명령을 보여 준다. 사용자가 허용하면 범위·hook 이름·명령 해시를 기록하고, 명령이 바뀌면 다시 보류한다. 허용 뒤에도 생성 뒤 대조를 유지하며, 구조 변화가 생기면 이동을 보류하고 자체 view만 제거한 뒤 그때 있던 hook의 허용을 철회한다. [합류 실증](evidence/phase0/RESULTS.md#기존-tmux-그룹에-호출자-전용-view를-붙였을-때--2026-11-26).
- 2026-11-26 view와 `destroy-unattached`. tmux 3.5a에서 전역 값이 `on`, `keep-last`, `keep-group`이면 client 없이 만든 view가 호출자가 들어가기 전에 없어졌다. 후보는 view를 만드는 같은 명령 목록에서 그 view에만 `destroy-unattached off`를 설정한다(`-t =이름:`로 정확히 지정). 원본에서 view로 들어가는 callback은 원본에 호출자 외 client가 남아 있는지 native 조건으로 다시 확인한다. 경로를 정한 뒤 그 client가 떠나면 이동을 보류한다. 확인 없이 옮기면 위 세 값에서 원본 session이 없어졌고, 남은 pane은 view에 보존됐다. 네 값 모두에서 실제 callback의 이동·복귀·`removed` 정리와 보류를 확인했고 전역 값, 원본 session 옵션, pane은 그대로였다. [옵션 실증](evidence/phase0/RESULTS.md#helper-view와-destroy-unattached--2026-11-26).
- 2026-11-26 view와 `detach-on-destroy`. 사용자의 다른 session이 없어질 때 이 값이 `off`, `no-detached`, `next`(이름 배치에 따라 `previous`도)이면 그 session의 client가 wmux view로 옮겨질 수 있다. 값은 없어지는 session의 옵션이라 view 쪽에서 막을 수 없다. 후보는 옮겨 온 client를 그대로 두고, 그동안 호출자의 view 재사용과 view 진입을 보류하며 view를 보존한다. 그 client가 떠나면 정리한다. 기본값 `on`에서는 client가 떼어지고 view에 영향이 없다. 보류 안내, 호출자의 원본 복귀 경로, 정리 지연 단축은 제품 단계에서 정한다. [옵션 실증](evidence/phase0/RESULTS.md#helper-view와-detach-on-destroy--2026-11-26).
- 2026-11-26 tmux 버전 호환성. 3.4는 3.5a와 같은 결과였다. 3.3a에는 `destroy-unattached`의 `keep-last`·`keep-group`과 `detach-on-destroy`의 `previous`·`next`가 없었고, 로컬 빌드의 서버가 비정상 종료했다. Homebrew 현재 버전인 3.8은 `active-pane` client flag를 제거했다. 3.8에서는 지금의 호출자 전용 pane 선택을 쓸 수 없다. [버전 실증](evidence/phase0/RESULTS.md#tmux-383433a-호환성--2026-11-26).
- 2026-11-26 사용자 결정(tmux 3.8 이상): 3.8은 `active-pane` client flag를 제거해 window마다 pane 선택이 하나뿐이다. 이 버전에서는 대상 pane이 이미 그 window의 선택이거나, 대상 window를 보고 있는 다른 client가 없을 때만 이동한다. 그렇지 않으면 이유를 안내하고 보류한다. 3.8 미만은 지금처럼 `active-pane` flag를 요구한다. 후보는 호출 client에 flag가 있으면 기존 방식을, 없고 서버가 3.8 이상이면 공유 선택 방식을 쓴다. 3.8 미만에서 flag가 없으면 계속 거절한다. 공유 선택 방식은 선택 직후 Python 쪽에서 한 번, 이동 직전 native callback에서 다시 확인한다. native 조건은 대상 pane의 `pane_active`이거나, 현재 window가 대상 window인 session 중 호출자 외 client가 붙은 것이 없는지를 `#{S:...}`로 검사한다. 이동 뒤 대상 window의 공유 선택은 호출자가 고른 pane이 되므로, 나중에 그 window로 가는 다른 client는 그 pane에서 시작한다. 이것은 tmux의 일반 동작이며 지금 입력 중인 다른 client의 대상은 바뀌지 않는다. 3.8에서 팝업은 호출 client에만 표시됐다. 3.8 새 기능인 modal pane이 있는 window는 확인하지 않았다. [공유 선택 실증](evidence/phase0/RESULTS.md#tmux-38-공유-pane-선택-정책--2026-11-26).
- 2026-11-28 사용자 결정(3.8 미만에서 `active-pane`이 없는 client, A+C): 위 결정의 "3.8 미만에서 flag가 없으면 거절"을 바꾼다. 보통 `tmux attach`로 붙은 client에는 이 flag가 없어 거절하면 3.5a에서는 이동을 쓸 수 없기 때문이다. flag가 없으면 3.8과 같은 공유 선택 규칙으로 판단해, 대상 pane이 이미 그 window의 선택이거나 대상 window를 보는 다른 client가 없으면 바로 이동한다. 다른 client가 그 window를 보고 있으면 이동하지 않고, 3.8 미만에서는 보류 화면에 [이 화면에 켜고 이동]·[닫기]를 둔다. 고르면 그 client에만 `refresh-client -f active-pane`을 켜고 다시 계획한다(그 client가 떨어질 때까지 유지, 다른 client와 설정 파일은 그대로). 3.8 이상은 위 결정대로 [미리보기]·[닫기]다. 안전 기준(다른 client의 입력 대상을 바꾸지 않음)은 그대로다.
- 2026-11-28 사용자 결정(tmux 지원 범위): tmux 3.4 이상을 지원하고, 그보다 낮으면 시작할 때 버전을 안내하고 멈춘다(DC-13). 3.5a와 3.8 사이 버전(3.7.x)과 3.8의 modal pane이 있는 window는 Phase 0 안에서 격리 빌드로 확인한다. 시스템 tmux와 사용자 설정은 바꾸지 않는다.
- 2026-11-28 사용자 결정(3.8 보류 안내): 공유 선택 때문에 이동을 보류하면 이유와 [미리보기]·[닫기]를 보여 준다. "그래도 이동"은 두지 않는다(정책 B에서 경고 후 이동을 기각했다). 보류한 이동은 나중에 자동으로 다시 하지 않는다. 문구 초안: "이동하지 않았습니다. 이 pane이 있는 window를 다른 화면(<client tty>)이 보고 있습니다. tmux 3.8부터는 window마다 선택된 pane이 하나라서, 지금 옮기면 그 화면의 입력 대상도 함께 바뀝니다. 그 화면이 다른 window로 가면 다시 시도하세요."
- 2026-11-28 사용자 결정(view에 들어온 client): `detach-on-destroy`로 다른 client가 wmux view에 들어오면 호출자의 view 재사용과 진입을 보류하고, 들어온 client의 tty·멈춘 이유·해결 방법(그 client를 다른 session으로 옮기거나 떼기)을 안내한다. 호출자용 view를 새로 만들지 않는다. 사용자 환경 기본값 `on`에서는 생기지 않는 드문 경우이고, 새 view는 소유 관계와 group 구성원 검사를 복잡하게 만든다. 실제로 필요해지면 그때 확장한다. 들어온 client는 옮기거나 떼지 않는다. 그 client가 떠난 뒤 관제탑이 실행 중이면 상태 갱신 주기에 맞춰 확인해 view를 정리하고, 실행 중이 아니면 다음 실행 때 정리한다. 정리를 위해 사용자 tmux 서버에 hook을 설치하지 않는다.
- 2026-11-28 사용자 결정(보류·허용 화면): 그룹·hook 보류 화면은 Enter를 누른 팝업 목록 안에서 바로 보여 주고, 허용하면 같은 이동을 이어서 실행한다. 관제탑에는 기록만 남긴다. 화면에는 hook 명령 원문을 보여 주되 로그와 기록에는 hook 이름과 해시만 남긴다. 허용한 hook과 `join_existing_tmux_group`은 wmux 설정 화면의 tmux 허용 목록에서 확인·철회하며, 상태 폴더의 0600 파일에 저장한다. CLI 명령은 Phase 6 진단 기능과 함께 추가할 수 있다.
- 2026-11-28 사용자 결정(검색·접기·정렬): 검색은 `/`로 시작한다. 한글 입력기가 켜진 상태에서 탐색 키가 검색어로 들어가는 혼동을 막기 위해서다. Esc 한 번은 검색 해제, 한 번 더는 목록 닫기다. 검색 대상은 화면에 보이는 탑 이름·세션 별칭·서비스·상태·요약·프로젝트이며 대화 본문은 제외한다. 검색 중에는 일치 세션이 있는 접힌 탑을 펼치고, 검색어를 지우면 원래 접힘 상태로 돌아간다. 접힘 상태는 `controller_id`별로 상태 폴더에 저장하고 검색어는 목록을 닫을 때 지운다. 접힌 탑도 헤더에 세션 수와 주의 수를 보여 준다. 목록을 열면 호출한 pane이 소속 세션이면 그 행, 관제탑 pane이면 그 탑 헤더, 그 밖에는 맨 위를 선택한다. 탑과 세션은 만든 순서로 고정하고 상태 변화로 다시 정렬하지 않는다. 선택 중인 행이 움직여 다른 대상으로 이동하는 일을 막기 위해서다. 주의 목록은 별도 필터로 둔다(DC-37).
- 2026-11-28 tmux 3.6b·3.7c와 3.8 modal pane. 3.7.x의 `list-keys -T 테이블 키`는 일치한 바인딩 하나를 client 상태줄로 보내 명령줄에는 아무것도 출력하지 않고, 바인딩이 없을 때도 오류 없이 종료한다. 키 하나씩 조회해서는 점유된 키와 빈 키를 구별할 수 없다. 그래서 호출 키 확인은 키 이름만 단일 조회로 검사하고, 점유 여부는 테이블 전체 목록에서 읽는다. 목록이 비었거나 형식이 다르거나 오류가 있으면 조회 불가로 보고 키를 등록하지 않는다. 3.7부터 생긴 floating pane은 일반 pane처럼 이동 대상이 된다. 3.8의 modal pane(`new-pane -O`)은 그 window의 선택이 되고, 열려 있는 동안 다른 pane으로의 `select-pane`은 오류 없이 무시된다. 대상 window에 modal pane이 있고 대상이 그 pane이 아니면 경로를 만들기 전에 보류하고(`target_window_has_modal_pane`), native callback에서도 `#{window_modal_pane}`을 다시 확인한다. 이 변수를 모르는 이전 버전에서는 빈 값이라 조건이 그대로 통과한다. 보류 안내는 3.8 보류 안내와 같은 방식(이유, [미리보기]·[닫기], 자동 재시도 없음)을 따른다. 문구 초안은 "이동하지 않았습니다. 이 window에 modal pane이 열려 있어 다른 pane으로 옮길 수 없습니다. modal pane을 닫은 뒤 다시 시도하세요."다. `-K`로 연 modal pane은 prefix 키까지 가져가므로 그 위에서는 wmux 목록을 열 수 없다. [버전 실증](evidence/phase0/RESULTS.md#tmux-36b37c와-38-modal-pane--2026-11-28).
- 한글 제출 키 실증: 사용자의 Ctrl+S 실패 보고에 따라 F5 제출을 기본 안내에 추가하고 기존 Ctrl+S·Ctrl+Enter도 유지했다. 확장 키 프로토콜의 물리 S 키가 있으면 사용하고, 없을 때 도착한 두벌식 Ctrl+ㄴ/Ctrl+ᄂ도 처리한다. Ctrl 수정자 없는 한글과 붙여넣기는 제출로 해석하지 않는다. 일반 Enter는 줄바꿈이며 목록 레이어에서는 제출 키가 원래 초안을 제출하지 않는다. 2026-11-06 갱신한 실행 파일에서 사용자가 F5·Ctrl+S 모두 정상임을 확인했다. 터미널 이름·실제 키 이벤트 원인은 확정하지 않았으며 M-13의 다른 조작 전체 합격은 아니다.
- tmux 이동: 호출한 클라이언트를 식별해 그 클라이언트만 선택한 pane으로 이동시킨다. 관제 UI의 대상 선택과 원래 CLI 이동은 별도 동작이며, 목록 선택으로 지시·승인·가입·공유 설정을 바꾸지 않는다.
- 추가 실증은 별도 tmux 서버·합성 입력 pane·두 PTY 클라이언트에서 수행한다. 임시 prefix+p 바인딩으로 실제 display-popup을 열고, 일회성 picker의 선택/취소 결과를 0600 전용 파일로 받는다. 호출 client PID/TTY/생성 시각과 대상 pane ID/PID/시작 시각을 이동 직전에 재검사한다. 3.5a의 active-pane 클라이언트 flag를 임시 client에서 검증하며, 같은 session의 다른 client가 함께 이동하는 경우 성공으로 처리하지 않는다. 전역 키·사용자 tmux 설정은 변경하지 않는다. 선택 결과 출력은 실증 전용이며 기존 F3 미리보기는 유지한다.
- 첫 두 client 실증에서 switch-client -c는 active-pane flag가 있어도 window의 공통 활성 pane을 바꿨다. 이 경로는 client 한정 이동으로 채택하지 않는다. 팝업은 원래 키 바인딩의 명령 대기열을 유지하고, 검증한 ID만 담은 전용 명령 파일을 같은 client 문맥에서 source-file → select-pane으로 실행하는 후보를 확인한다. native if 조건에서 client PID/생성 시각·active-pane flag·대상 pane PID/dead 상태를 다시 검사하고, 취소/불일치는 이동 명령을 만들지 않는다. 외부 helper가 임의 client를 선택해 대신 이동시키지 않는다.
- 최종 별도 서버 실증은 같은 window의 두 client에서 위 callback 경로·세션 선택/탑 복귀·물리 입력의 대상 한정·취소/왕복/리사이즈의 한글 초안·편집 위치 보존을 통과했다. pane ID를 재사용한 새 PID는 거절했고 active-pane 부재와 caller 연결 종료도 다른 client로 전환하지 않았다. list-clients의 pane_id는 공통 window pane을 보고하므로, 새 물리 키 문맥의 pane_id와 대상에만 도착한 합성 입력으로 실제 client 선택을 대조했다. [근거](evidence/phase0/tmux-popup-scoped-home.json). tmux 3.5a의 [active-pane](https://raw.githubusercontent.com/tmux/tmux/3.5a/tmux.1), [select-pane 구현](https://raw.githubusercontent.com/tmux/tmux/3.5a/cmd-select-pane.c), [switch-client 구현](https://raw.githubusercontent.com/tmux/tmux/3.5a/cmd-switch-client.c)을 대조했으며 다른 버전·window/session 간 이동은 미실증이다.
- 2026-11-06 추가 tmux 실증: 같은 window의 두 client와 다른 session의 이미 선택된 window의 세 client에서 callback 이동·복귀·한글 초안/커서 보존을 통과했다. session 전환은 pane 대신 session ID만 `switch-client`에 넘긴 뒤 같은 callback의 `select-pane`으로 대상을 고른다. `select-window`는 같은 session의 다른 client까지 이동하는 것을 재현했으므로 해당 변경이 필요한 경로는 차단한다. callback 준비 이후의 window 변경·link·PID 교체도 native 검사로 거절했다. 기존 명령 대기열의 pane 표시는 전환 후에도 이전 값일 수 있어 이동 완료를 선언하지 않으며, 새 물리 키 문맥과 실제 입력 도착으로 확정한다. [같은 window](evidence/phase0/tmux-popup-window-current.json), [다른 session](evidence/phase0/tmux-popup-cross-session-current.json), [초기 문맥 진단](evidence/phase0/tmux-popup-context-diagnostic-current.json). RQ-26의 임의 window 이동 전체는 미충족이며, client 전용 session 같은 대안을 별도로 설계·실증하기 전 제품에서 자동 생성하지 않는다.
- grouped session 후보 결과: [tmux 3.5a new-session -t](https://raw.githubusercontent.com/tmux/tmux/3.5a/tmux.1)의 window 공유/선택 window 독립 구조를 [별도 서버 실증](evidence/phase0/tmux-grouped-window-current.json)으로 확인했다. 첫 유효 선택 때만 전용 session을 만들고 기존 pane/PID를 공유하며 다른 window로 이동·탑 복귀·한글 원문/편집 위치·타 client 입력 대상을 유지했다. 원본의 default-size(없으면 global 상속)를 전용 session 생성에 적용했다. 고정 원본/view ID·정확한 두 session의 그룹·소유 표식·호출 client PID/생성 시각/active-pane·대상 PID를 helper와 native callback에서 검사한다. 전용 session에 다른 client가 붙으면 이동/정리를 막으며 callback 직전 부착도 차단했다. 빈 view 제거는 native 조건에서 원본의 그룹 소속·소유 표식·부착 0을 다시 확인한다. 원본이 사라지면 view를 남겨 마지막 pane 참조를 보존했다. [초기 정리 진단](evidence/phase0/tmux-grouped-window-diagnostic-current.json)의 session 존재 판정을 list-sessions ID 목록 대조로 보강했고 정상 정리/원본 소실 보호를 통과했다. window 추가/삭제까지 독립인 구조가 아니고, 처음부터 여러 session으로 묶인 원본·사용자 hooks/설정·실제 제품 적용은 미검증이다. 보조 view의 기본안/기본 수명은 아래 사용자 결정을 따른다. 기존 일반 callback의 linked-window 차단은 유지한다. DC-46, M-13, M-18, M-34.
- 2026-11-06 사용자 확정 기본안: 다른 client의 선택을 바꾸지 않도록 필요한 window 이동에서만 grouped view를 생성한다. 같은 window 이동은 원본의 active-pane 경로를 유지하고, 원본에 caller 하나뿐인 window 이동은 원본 session에서 직접 처리한다. 이동 직전 native 조건에서 같은 window의 현재 선택/target 결합을 확인하고 직접 window 이동은 session_attached=1을 재검사한다. 중간에 다른 client가 붙으면 이동을 보류하며 성공으로 표시하지 않는다. 다른 client가 있는 window 이동은 caller/원본별 view를 만들고 기존 view는 caller가 사용하는 동안 재사용한다. caller가 원본으로 돌아온 뒤의 빈 view도 다음 관제 동작에서 소유/원본을 확인해 정리한다. caller 이탈 후 원본이 남고 view가 비어 있으며 소유권이 유효하면 제거하고, 원본 소실/다른 client 잔류/소유 불명은 보존한다. 제품의 관측/정리 실행부는 후속 단계이며 별도 3.5a 서버에서 이 조건 분기 16개를 검증했다. 같은 window/단독 이동의 무생성·직접 이동 직전 부착 차단·사용 중 재사용·원본 복귀 후 정리/재생성·원본 소실 보호를 통과했다. [근거](evidence/phase0/tmux-conditional-navigation-current.json). 원본에 다른 group 구성원이 없는 경우만 지원하며 기존 다중 session group은 미검증이다. DC-46, M-13, M-18, M-34.
- Phase 0 경계: 합성 관제탑 두 개와 세션으로 열기·접기·검색·선택 의도·취소를 실증한다. 일반 F3/--picker의 Enter는 미리보기만 남긴다. --picker-result 전용 모드는 새 0600 파일에 불변 ID/취소를 출력하고 끝나며, 별도 tmux fixture가 검증한 합성 pane으로 이동한다. 실서비스 조회·상태 집계·편집 상태의 탑별 복원은 Phase 1·3의 제품 구현에서 검증한다.

ccmux의 팝업 호출, 그룹 접기·펼치기와 Enter 선택을 참고했다. wmux의 관제탑 그룹 계약과 권한 정책은 위에서 정의한다. [팝업 호출](https://ccmux.dev/docs/getting-started/), [키보드 조작](https://ccmux.dev/docs/keyboard-controls/). 검증: M-13, M-34.

2026-11-06 Ghostty 사용자 확인: 한글 조합 중 F3 목록 왕복·여러 줄 붙여넣기·크기 변경 후 초안/커서/포커스에 이상 없음을 확인했다. F5/Ctrl+S 제출 정상 확인도 유지한다. M-13의 해당 데모 조작 근거이며 실제 제품 탑 전환·복사/스크롤·다른 터미널/tmux 설정의 통과와 구분한다.

2026-11-06 한글 조합 표시 분석(당시 정적 분석): 사용자가 조합 중 글자가 Codex/Claude CLI처럼 입력 위치에 자연스럽게 보이지 않는다고 보고했다. 당시 `spikes/tui/main.go`의 입력창은 `input.SetVirtualCursor(true)`로 반전 블록의 가상 커서를 그렸고, `View()`는 `tea.View.Cursor`를 설정하지 않아 실제 터미널 커서가 편집 위치에 있지 않았다. macOS 입력기와 터미널이 실제 커서 위치를 기준으로 조합 중 글자를 표시하므로 입력창 밖에 보이거나 확정 뒤에야 나타날 수 있다는 추정이다. IME 이벤트나 화면을 계측해 확인한 원인은 아니다.

- 개선 방향: `SetVirtualCursor(false)`로 바꾸고, bubbles v2.2.1 textarea의 `Cursor()`가 돌려주는 입력창 내부 좌표에 바깥 padding·panel 테두리/padding·제목 줄·위쪽 header/status/body 높이를 더해 bubbletea v2.1.1의 `tea.View.Cursor`로 설정한다.
- 숨김 조건: 목록 레이어, 좁은 화면 안내, 목록 포커스처럼 입력창이 보이지 않거나 포커스가 없으면 커서를 nil로 숨긴다.
- 좌표 일관성: 오프셋은 `render()`와 같은 계산에서 얻는다. 넓은/좁은 화면 분기와 입력창 높이 변화에도 어긋나지 않게 하고, 자동 검사로 화면 크기별 좌표를 고정한다.
- 2026-11-09 구현 계획: 화면 문자열과 실제 커서를 같은 렌더 계산에서 반환한다. 입력창 앞까지 실제 렌더 높이와 공유 panel/page 스타일의 테두리·padding을 사용한다. 커서 위치를 화면에서 찾은 편집 표식의 셀 좌표와 대조하며 한글의 두 칸 폭·줄 중간·자동 줄바꿈·긴 입력 스크롤·resize·목록 왕복·placeholder를 포함한다. 지원 최소 화면(36×17)과 높이가 짧은 넓은 화면에서도 입력창이 잘리지 않도록 입력창/제목/테두리/하단 안내 높이를 먼저 확보하고 대화·세션 목록을 남은 높이 안에 표시한다. IME 조합 자체의 판정은 사용자 확인으로 남긴다.
- resize 검사에서 긴 자동 줄바꿈 입력의 편집 위치가 화면에서 사라지는 경우를 재현했다. textarea의 크기 setter 뒤 내부 viewport 내용·스크롤을 함께 갱신하고 이전 포커스를 복원한다. 목록/세션 포커스 중 resize한 경우도 동일하게 처리하며 입력 원문·논리적 행/열을 유지한다.
- 좁은 화면의 상태 행은 메인 이름·공유 켬/끔·자동화 실행/정지를 축약해 표시하고, 선택한 세션은 별도 행에 유지한다. 입력창 높이를 확보하는 변경 뒤에도 M-13의 대상·공유·정지 식별 기준을 유지한다.
- 판정: 최종 확인은 Ghostty에서 사용자가 조합 중 표시를 확인하는 M-13 수동 검증으로 한다. 제품 TUI(Phase 3)에도 같은 계약을 적용한다. 입력창에 포커스가 있는 동안 실제 터미널 커서는 편집 위치에 있어야 한다. 관련: DC-16, IC-03, QG-02.

2026-11-09 구현/검증 결과: `SetVirtualCursor(false)`와 `renderFrame()`의 `tea.View.Cursor`를 연결했다. 화면에서 찾은 두 칸 폭 편집 표식과 커서 셀 좌표를 6개 크기·한글 줄 중간/자동 줄바꿈/긴 여러 줄 입력 18조합에서 대조했다. 상태 갱신·도움말·연속 resize·목록/세션 포커스 중 resize와 복귀, 6개 크기의 placeholder도 확인했다. 목록/포커스 이탈/지원 최소 크기 미만에서는 커서를 숨긴다. 36×17에서 세 메인 이름·공유/정지 12조합의 필수 표시를 확인했다. TUI 자동 검사 17개·race/vet/build 통과이며 `bin/wmux-tui`를 갱신했다. [근거](evidence/phase0/tui-real-cursor-home.json). 실제 Ghostty 한글 조합 표시는 사용자 확인 대기이며 M-13 전체 합격은 아니다.

2026-11-23 대화 스크롤·복사 실증 계획. 대화는 폭에 맞춰 줄바꿈한 화면 행으로 페이지를 이동한다. 최신 화면의 끝에는 가장 최근 응답의 끝이 보여야 한다. 이전 기록을 읽을 때는 화면 맨 위가 가리키는 항목과 원문 오프셋을 기준으로 삼아 새 항목이나 폭 변경 뒤에도 같은 위치가 포함된 행으로 되돌아간다. `PgDn`으로 최신 범위에 도달하면 최신 기록을 따라간다. 별도 tmux에서 읽고 있는 기록의 한글 텍스트를 copy-mode로 복사하고 자체 버퍼와 대조한다. 원래 화면으로 돌아온 뒤 읽는 위치와 합성 초안·커서의 보존을 검사한다. OS 클립보드 및 Ghostty IME 판정은 별개다. M-13, M-15.

2026-11-23 결과. 긴 미리보기 끝이 화면에서 잘리던 문제를 재현했다. 대화는 줄바꿈한 행의 마지막 화면을 보여 주고, `PgUp`/`PgDn`은 한 행을 겹쳐 페이지를 이동한다. 뒤로 읽을 때 화면 첫 행의 항목·바이트 위치를 보존한다. 같은 폭에서는 새 행만 줄바꿈하며, 폭이 바뀌면 원문에서 다시 줄바꿈한다. tmux 3.5a의 copy-mode에서 한글 원문 25바이트가 로컬 버퍼와 일치했다. 대화 위치는 상태 갱신·resize·F3 왕복 뒤에도 유지됐다. [TUI와 tmux 근거](evidence/phase0/tui-history-current.json).

2026-11-24 클립보드 검증 계획. 별도 Ghostty 테스트 창에 연결한 자체 tmux 클라이언트에서 합성 한글 버퍼를 OSC 52로 전송하고 macOS 일반 클립보드의 텍스트 바이트를 대조한다. 이전 클립보드의 항목과 표현은 메모리에서 보존하고 테스트 텍스트가 남아 있는 경우에만 복원한다. Ghostty의 스크립트 입력은 붙여넣기나 변환된 키 입력 경로이므로 실제 조합 중 표시의 근거로 사용하지 않는다. M-13, M-15. [Ghostty 스크립트 입력](https://ghostty.org/docs/features/applescript), [OSC 52](https://ghostty.org/docs/vt/osc/52).

2026-11-24 결과. Ghostty 1.4.0의 자체 클라이언트에서 tmux 3.5a 복사 명령이 종료 코드 0을 반환했다. macOS 일반 클립보드의 변경 카운터가 움직였고 합성 텍스트와 원래 내용의 복원은 확인하지 못했다. 후속 테스트에서는 Ghostty terminfo를 적용한 격리 PTY에서 OSC 52를 디코딩해 한글 33바이트를 tmux 버퍼 및 원문과 대조했다. M-15의 실제 클립보드 전달과 M-13의 조합 중 표시는 미확인이다. [실제 창과 가상 PTY 결과](evidence/phase0/RESULTS.md#ghostty-클립보드와-tmux-osc-52--2026-11-24).

2026-11-24 마우스 실증. tmux 3.5a의 기본 바인딩과 `mouse on`을 사용한 자체 PTY에서 드래그로 선택한 한글 25바이트가 로컬 버퍼와 일치했다. 드래그를 놓을 때 copy-mode가 닫히고 이전 페이지·초안·커서가 유지됐다. 같은 설정에서 휠은 tmux copy-mode에 전달됐으며 TUI의 대화 페이지 이동은 `PgUp`/`PgDn`으로 확인했다. M-13, M-15. [PTY 실행 결과](evidence/phase0/tui-history-mouse-current.json), [tmux 3.5a 기본 바인딩](https://github.com/tmux/tmux/blob/3.5a/key-bindings.c#L419-L425).

2026-11-25 AppKit 대조. Ghostty 1.4.0은 OSC 52의 빈 선택자를 표준 클립보드로 해석하고 `text/plain`을 AppKit의 `.string`으로 쓰도록 구현돼 있다. 같은 AppKit 쓰기 순서를 고유 이름의 테스트용 클립보드에서 실행했다. 타입 선언 직후 변경 카운터가 움직였고 텍스트는 없었다. 데이터 쓰기 뒤에는 추가 카운터 변경 없이 한글 33바이트가 원문과 일치했다. M-15 성공 판정에는 대상 클립보드에서 합성 원문이 실제로 읽혀야 한다. 이전 Ghostty 시험의 원인은 미확인이다. [AppKit 결과와 소스](evidence/phase0/RESULTS.md#ghostty-클립보드-타입과-appkit-변경-카운터--2026-11-25).

2026-11-25 실제 터미널 전달 확인. 쓰기를 거부하도록 실행한 Ghostty 1.4.0에서 tmux 3.5a `set-clipboard external`의 copy-mode와 `set-clipboard off`에서의 명시적 `set-buffer -w`가 각각 OSC 52 거부 로그 한 건을 남겼다. `off`의 copy-mode와 일반 `set-buffer`에서는 로그가 없었고 네 경우 모두 tmux 로컬 버퍼에 한글 원문이 남았다. 로컬 버퍼에만 저장하는 조작은 `-w`를 생략한다. M-15의 실제 일반 클립보드 읽기 대조는 남아 있다. [전달 검증](evidence/phase0/RESULTS.md#ghostty의-osc-52-요청-수신과-쓰기-거부--2026-11-25).

### 11.2. Phase 3 화면 계약

2026-11-28 Phase 3 진입 때 권장안으로 정한 화면·조작 계약이다. 사용자가 바꿀 수 있다(바꾸면 이 절과 검사를 고친다). 세부 키는 실제 터미널 확인(Phase 8)에서 조정한다.

- 실행: `wmux ui --tower ID`는 관제탑 화면, `wmux pick`은 목록 레이어만 연다. `wmux popup`은 tmux 키 바인딩이 부르는 실행부로, 호출한 client의 팝업에 목록 레이어를 띄우고 선택 결과에 따라 원래 pane 이동이나 관제탑 화면 열기를 한다. 화면은 데몬의 스냅샷과 이벤트만 읽고 DB에 직접 쓰지 않는다.
- 배치: 넓은 화면은 세션 목록 | 기록 | (선택) 상세, 아래에 입력창이다. 폭 96 미만은 기록·세션·상세를 탭으로 바꾼다. 머리줄에는 항상 관제탑 이름, 메인 상태, 공유·자동화 상태, 현재 지시 대상이 보인다. 화면이 36×17보다 작으면 넓혀 달라는 안내만 보이고 초안은 유지한다.
- 대상과 전달 시점. 입력이 `!A 내용`이면 별칭 A의 세션이 대상이다. 그 밖에는 목록에서 고른 세션이 대상이다(메인 에이전트는 Phase 4). `Ctrl+G` 뒤 `t`로 `지금`·`응답 후`·`완료 후`를 고르고 머리줄에서 확인한다. `Ctrl+G` 뒤 `s` 또는 `Ctrl+S`로 제출하면 대상의 `session_id`와 가입 세대를 다시 확인한다. 사라졌거나 세대가 바뀌면 이유를 보이고 제출하지 않는다. 상태 갱신으로 제출되지 않으며 Enter는 줄바꿈이다.
- 전달 상태: 보낸 지시는 대기열에 등록 ID·상태(대기·전송 중·접수·시작·안 보냄·결과 불명·보류)와 대기 이유로 보인다. 결과 불명은 사용자가 "받음"·"안 받음"으로 정리하고, 안 보냄은 다시 시도할 수 있다.
- 답변: 선택한 세션의 최근 답변 스냅샷을 시각·작업과 함께 고른다. 고른 답변은 복사하거나, 다른 세션에 추가 지시와 함께 수동 중계한다. 중계 전에 출처(세션·작업·시각)와 전달될 전체 내용을 미리 보여 준다.
- 복사: tmux 로컬 버퍼(`set-buffer`, `-w` 없이)와 macOS 일반 클립보드(`pbcopy`)에 쓴다. OSC 52는 쓰지 않는다(Ghostty 실제 클립보드는 Phase 8 확인). 어느 쪽이 됐는지 보인다.
- 미리보기: 가입한 세션의 pane만, 사용자가 열거나 새로 고칠 때 결합을 다시 확인한 뒤 화면 끝 일부를 읽어 보여 준다. 저장하지 않고 키를 보내지 않는다.
- 기록: 관제탑의 이벤트(지시 등록·전달 결과·작업 상태·답변·가입 변화·알림)를 한 줄씩 보인다. 읽던 위치는 11.1절의 원문 위치 기준을 쓴다(새 항목·폭 변경 뒤에도 유지, 끝에 닿으면 최신을 따라감).
- 초안: 관제탑별로 데몬의 초안 저장(`draft.*`)을 쓰고 복원하면 표시한다(11.1절 결정).
- 도움말·오버레이. `Ctrl+G` 뒤 `?` 도움말, `v` 진단(로그인·능력·tmux), `w` 목록 레이어. 오버레이는 입력창 포커스와 초안을 보존한다.
- 알림(DC-37 권장안 · DC-59 확장): 데몬이 보낸다. 기본으로 켜고 대상 사건은 질문·권한 대기(`waiting`), 응답 종료(`response`), 최종 보고 도착(`report`), 오류(`error`), 결과 불명(`unknown`)이다. 방식은 관제탑 tmux 서버에 붙은 client에 `display-message`(기본 켬)와 macOS 알림(`osascript`, 기본 끔)이다. 같은 사건은 한 번만 알리며 답변·보고 원문은 포함하지 않는다. 설정은 상태 폴더의 `settings.json`(0600)에 두며, TUI(`/notify`·`Ctrl+K`)·CLI(`wmux notify`)·RPC(`notify.get`·`notify.set`) 상세 계약은 [알림 설정 설계](notifications/DESIGN.md)에 분리해 관리한다.
- 화면 상태 파일: 목록 레이어의 접힘(`controller_id`별)과 tmux 허용 목록(`join_existing_tmux_group`, 허용한 hook의 이름·해시)은 상태 폴더의 0600 파일이다. hook 명령 원문은 보류 화면에만 보이고 파일·로그에는 남기지 않는다.

Phase 3 구현(2026-11-28).

- 호출 경로: `wmux keys install`이 상태 폴더의 `tmux-keys.conf`를 tmux에 읽힌다. 바인딩은 `run-shell "wmux popup --socket #{socket_path} --client #{client_name} --caller-pid #{client_pid} --pane #{pane_id}"` 다음 `source-file -q -F <상태 폴더>/routes/route-#{client_pid}.conf`다. `popup`은 그 client의 경로 파일을 빈 내용으로 바꾸고 `display-popup -E -c <client>`로 `wmux pick`을 띄운 뒤 닫힐 때까지 기다린다. `pick`이 이동을 정하면 경로 파일에 `if-shell -F` 조건 명령을 쓰고, 키 바인딩이 같은 client의 명령 대기열에서 그 파일을 읽어 실행한다(Phase 0 후보와 같은 방식). 취소하면 빈 경로가 남는다.
- 실행 파일 갱신: 바인딩은 `keys install`을 실행한 실행 파일의 경로를 담는다. 이미 wmux 바인딩이 있어도 지금과 다른 실행 파일(예: Homebrew로 옮기기 전 개발 빌드)을 부르면 `install`이 `--yes` 없이 지금 실행 파일로 바꾸고 이전 줄을 보여 준다. 같은 실행 파일이면 그대로 둔다. Homebrew로 설치하면 `/opt/homebrew/bin/wmux` 링크 경로가 들어가 업그레이드 뒤에도 새 버전을 부른다.
- 이동 정책: Phase 0 후보(`spikes/tmux/grouped_window_probe.py`)를 `internal/tmux/move.go`로 옮겼다. 호출자 session 안의 같은 window(`same_window`), 호출자 혼자인 session의 다른 window(`single_window`), 다른 session에 client가 없을 때(`switch_session`), 다른 session의 현재 window(`switch_session_window`), 그 밖에는 호출자 전용 view(`create_view`, 사용 중에는 `owned_view`로 재사용)다. 모든 경로는 tmux가 이동 순간에 호출자 PID·생성 시각·session 이름, 대상 pane PID·dead·modal pane, 경우별 attached 수를 다시 확인한다. 이전 view는 호출자가 떠났으면 다음 이동 전에 정리한다. pane의 session으로 wmux view가 보고되면(window 공유) group에서 원본을 찾아 그 원본 기준으로 계획한다.
- `active-pane`이 없는 client(11.1절 2026-11-28 결정 A+C): 3.8과 같은 공유 선택 규칙으로 판단해 다른 client에 영향이 없으면 바로 이동한다. 다른 client가 대상 window를 보고 있으면 이동하지 않고, 3.8 미만이면 보류 화면에 "이 화면에 켜고 이동"·"닫기"를 둔다. 사용자가 고르면 그 client에만 `refresh-client -f active-pane`을 켜고 다시 계획한다. 다른 client와 설정 파일은 건드리지 않는다.
- 보류 화면: 기존 group·hook은 `이번만 허용`(보인 group·hook 그대로, 이 이동 한 번)·`항상 허용(설정 켜기)`·`취소`, 3.8 공유 선택은 `미리보기`·`닫기`, 다른 tmux 서버·결합 변경·제외된 세션은 `닫기`만 둔다. view를 만드는 동안 group이나 화면이 바뀌면 view만 지우고, 그때 있던 hook의 허용을 철회한다.
- 상태 파일(모두 0600): `picker-folds.json`(접힘), `tmux-allow.json`(group 허용·hook 이름과 해시), `tmux-views.json`(호출 client별 view와 그 서버), `tmux-keys.conf`, `routes/route-<client PID>.conf`, `settings.json`(알림). 빈 view는 관제탑 화면이 떠 있으면 30초마다, 아니면 다음 팝업 때 정리한다.
- 호출 키: `wmux keys status|install|remove`. 키가 사용자 설정 파일(`~/.tmux.conf`, `~/.tmux.conf.local`, `~/.config/tmux/tmux.conf`)에 적혀 있으면 실행 중에 바꾸지 않고 그 줄을 보여 준다. 다른 명령이 쓰는 키는 `--yes`가 있어야 바꾼다. 등록·해제 뒤 표 전체를 다시 읽어 확인하고, 다른 키가 바뀌었으면 알리기만 한다. 항상 쓰려면 붙여 넣을 `source-file` 한 줄을 안내한다.
- 관제탑 화면. `wmux ui`는 자기 pane에 `@wmux_tower`를 달아 목록 레이어가 탑 헤더의 Enter로 돌아올 수 있게 한다. 그 탑의 화면이 이 서버에 없으면 호출자 session의 새 window에 띄운 뒤 옮긴다. `Ctrl+G` 뒤 `w`는 화면 안의 목록을 열어 탑이나 대상 세션을 고른다. 초안은 탑마다 따로 보존한다. 원래 pane으로 이동할 때는 호출한 client를 아는 tmux 키를 쓴다.
- 주의 목록: 목록 레이어에서 `a`로 질문·권한 대기·오류·결과 불명·안 보냄이 있는 세션만 본다.
- 사이드바: `wmux sidebar`는 지금 pane 옆에 같은 관제탑 화면을 좁게 연다(같은 실행부·상태).
- 구조화 CLI: `wmux send --to A [--when now|response|completion] [--after B]`, `wmux queue`, `wmux replies [--copy N]`. 메인 에이전트 없이 대상·시점·자료를 직접 고른다.

### 11.3. 문자 단축키와 관제탑 생성·세션 초대

DC-49에 따라 현재 기본 호출은 tmux의 `prefix + v`다. 11.1절의 2026-11-26 `prefix + F12` 결정은 이전 설치의 기본값을 설명한다. `wmux keys install`로 `v`를 추가할 수 있고, 기존 F12 또는 사용자 지정 바인딩도 쓸 수 있다. 둘 이상이 등록되어 있을 때 `wmux goto`는 `v`를 우선 사용한다. 키 충돌 처리와 tmux 설정 파일 정책은 11.1절을 따른다. 저장소 마이그레이션은 필요 없다.

- 팝업. `n`으로 이름 입력을 열고 `Enter`로 `tower.create`를 호출한다. 호출한 서버의 socket을 사용하고 메인 서비스는 비워 둔다. 성공하면 목록으로 돌아와 새 탑을 선택한다. `Enter`는 선택한 화면을 연다. `j/k`와 방향키로 선택, `h/l`와 방향키로 접기·펼치기를 할 수 있다.
- 관제 화면. `Ctrl+G`를 누른 뒤 `?` 도움말, `i` 초대, `w` 목록, `d` 상세, `s` 보내기, `t` 시점, `p` 일시정지·재개, `a` 공유, `v` 진단, `m` 제안, `k/j` 기록 이동을 쓴다. 대기 중 `Esc`는 키 입력을 취소한다. 기존 F1–F9와 `Ctrl+S`도 지원한다. 팝업과 관제 화면의 입력 창은 붙여넣기와 `Enter` 확인을 지원하며 관제 화면의 지시 초안과 포커스를 보존한다.
- 초대. `session.candidates`로 같은 서버의 pane 메타데이터를 조회하고, 지원하는 CLI가 있고 아직 가입하지 않은 pane만 표시한다. pane 선택 후 별칭을 별도로 입력하고 `Enter`를 눌러야 `session.invite`를 요청한다. 후속 요청에 후보에 포함된 서버·pane·에이전트 프로세스 식별값을 함께 보내고, 데몬은 등록 전에 현재 값과 비교한다. 이전 데몬이 해당 값을 보내지 않으면 기존 초대 요청 형식을 사용한다.
- tmux 메타데이터 조회는 `tmux -u`로 UTF-8 출력을 요청한다. UTF-8 로캘을 물려받지 않는 launchd 환경에서 tmux 서버 3.5a가 필드 구분용 탭을 `_`로 바꾸는 동작을 방지한다.
- 결과. 성공하면 관제 목록을 갱신한다. Codex는 데몬이 반환한 짝 맞추기 코드와 `!wmux join --code …`를 닫을 때까지 표시한다. Antigravity는 pane 초대로 등록하며 전달 수준은 5.10절을 따른다. 오류가 나면 입력값을 유지하고, 후보 화면에서 `r`로 목록을 다시 읽을 수 있다.
- 연결 대기. Codex 코드가 발급되고 대화 ID가 확정되기 전에는 세션 행에 대화 연결 대기를 표시한다. 전달 담당자는 전송 시도 없이 대기열에 같은 이유를 남긴다. 직접 지시와 중계의 응답은 등록을 안내하고, 전송 접수와 시작은 대기열과 기록에서 확인한다.

### 11.4. 메시지 발신·회신 맥락과 관제 UX 개편

2026-11-30 DC-50에 따라 메시지 전달 맥락, Claude 관측, 1-step 원래 pane 이동, 입력 키와 화면 정보 계층을 아래 계약으로 정한다.

- **메시지 발신·회신 맥락**:
  - `providers.SubmitRequest`에 전달 메타데이터(`TowerName`, `Origin`, `Condition`, `TargetAlias`, `SourceAlias`, `SenderAlias`, `SharingEnabled`)를 함께 싣는다(선택 필드로 기존 어댑터·테스트와 호환).
  - 중계(`user_relay`)와 자료가 붙는 조건부 규칙(`user_rule`·`main_plan`)의 논리 본문은 출처 세션 별칭을 포함한다(예: `--- <출처별칭>의 답변 ---`).
  - 자율 메시지(`wmux tell`)는 관제탑 이름, 발신 별칭, 수신 별칭과 함께 "Claude 내장 피어 도구(SendMessage 등)가 아니라 wmux로 전달된 메시지이며, 답장은 셸에서 `wmux tell <발신별칭> \"내용\"`으로 실행" 안내를 포함한다.
  - Claude Code 어댑터(`internal/providers/claude/adapter.go`)는 peer 소켓(`messagingSocketPath`)으로 보내는 모든 프레임의 `message.content`에 발신 주체와 회신 방법을 명시하는 헤더를 붙인다. 사용자 직접·중계·예약·확인된 메인 지시는 "다른 Claude 세션의 피어 메시지가 아니라 사용자가 wmux 관제탑에서 보낸 지시이며, Claude 피어 도구로 회신하거나 다른 세션을 찾지 말고 이 대화에서 바로 답변하라"고 명시한다. wire 프레임의 `"from": "wmux"`와 `origin.msg_id` 접수 대조는 그대로 유지한다.
- **Claude 관측 보완**:
  - `observeClaude`는 registry `status == "waiting"`을 `ActivityWaitingInput`(마지막 assistant `tool_use`가 `AskUserQuestion`일 때) 또는 `ActivityWaitingPermission`(그 밖의 권한 대기)으로 기록해 주의 수와 알림을 정상 동작시킨다.
  - 같은 turn에서 텍스트 블록과 `stop_reason: "end_turn"`이 별도 JSONL 줄로 나뉘어도 직전 비어 있지 않은 assistant 텍스트를 놓치지 않는다.
- **1-step 원래 pane 이동(`JumpTo`)**:
  - 안전 계약(11.1절: 키 바인딩의 명령 대기열에서 `source-file` 실행, `if-shell -F` 재검사, 다른 client 보호)을 그대로 유지한다.
  - 관제 화면에서 이동을 요청하면 `routes/jump-<client_pid>` 힌트(0600, 1분 만료, 1회 소비)를 기록하고 현재 화면을 보는 tmux client에 설치된 wmux 호출 키를 `send-keys -K`로 전달한다.
  - `wmux popup`은 팝업을 띄우기 전에 `jump` 힌트를 확인한다. 힌트가 있으면 데몬 `session.locate`와 `tmux.Client.Plan`을 바로 실행한다. 보류 없이 경로가 나오면 `route-<client_pid>.conf`를 쓰고 팝업 없이 즉시 종료해, 키 바인딩의 다음 단계(`source-file`)가 바로 pane을 옮긴다. 보류(`*tmux.Hold`)나 오류가 나오면 그 세션을 미리 선택한 팝업(`wmux pick --jump ...`)을 열어 보류·허용 화면을 즉시 보여 준다.
  - 관제 화면에서는 어디서나 `Ctrl+O`(`/go [별칭]`)로 선택한 세션의 원래 pane으로 바로 이동하며, 세션 목록 포커스에서는 `Enter`·`g`, 상세 포커스에서는 `g`, 목록 오버레이(`Ctrl+L`)에서는 `g`로 이동한다. Antigravity "복사하고 이동"과 Codex 페어링 코드 화면의 `g`(복사 후 이동)도 같은 1-step 이동을 사용한다.
  - 팝업 목록(`wmux pick`)에서는 `t`로 현재 커서 또는 호출 세션이 속한 관제탑 화면으로 바로 이동한다.
- **입력 키와 단순화된 단축키**:
  - 입력창은 `Enter`로 즉시 전송하고, `Shift+Enter`·`Alt+Enter`·`Ctrl+J`로 줄바꿈한다. 붙여넣기(`tea.PasteMsg`)는 자동 제출하지 않는다.
  - 2단계 `Ctrl+G` 조합을 외우지 않아도 되도록 입력창에서도 초안을 유지한 채 바로 동작하는 단일 `Ctrl` 키 4개를 기본 조작으로 제공한다(한글 자판 대응 포함): `Ctrl+K` 검색형 명령 팔레트(`overlayPalette`), `Ctrl+O` 선택한 세션 원래 pane 1-step 이동, `Ctrl+N` 세션 초대, `Ctrl+L` 관제탑·세션 목록 토글.
  - 입력창에서 `/명령` + `Enter` 슬래시 명령(`/go [별칭]`, `/invite`, `/list`, `/exclude [별칭]`, `/pause`, `/share`, `/timing`, `/detail`, `/diag`, `/proposal`, `/help`)을 지원하며, `/`를 입력하는 동안 입력창 제목 줄에 일치하는 명령 힌트를 실시간 표시한다. 세션에 리터럴 `/명령`을 보내려면 `!별칭 /명령` 형식을 사용한다.
  - 입력창에서 `Esc`를 누르면 초안을 보존한 채 세션 목록 포커스(한 글자 모드: `↑↓`/`1-9` 선택, `Enter`/`g` pane 이동, `i` 초대, `w` 목록, `x` 제외, `p` 일시정지, `a` 공유, `t` 시점, `v` 진단, `m` 제안, `?` 도움말)로 전환하고, 세션·상세 포커스에서 `Esc`(또는 `Space`)를 누르면 입력창으로 복귀한다. 상세 포커스에서는 `1/2/3`·`[/]` 탭 전환과 `g` 이동을 지원한다.
  - 기존 `Ctrl+G` 2단계 조합, `F1–F9`, `Ctrl+S`(한글 `Ctrl+ㄴ`), `Ctrl+Enter`는 호환 경로로 계속 유지한다.
  - **한글 자판 단축키 호환**: `commandKey`가 Kitty `BaseCode`와 두벌식 한글 자모(호환 자모 `ㄱ–ㅣ`·조합 자모 `ᄀ–ᅵ`)→QWERTY 물리 키 매핑을 수행하고 `Picker.View()`에도 `ReportAlternateKeys`를 켜서, 팝업·세션 목록·상세 패널·오버레이·초대 화면·단일 `Ctrl` 키가 한국어 입력 상태에서도 영문과 똑같이 동작한다. 입력창·검색·이름·별칭 입력란은 원본 `tea.KeyPressMsg`를 그대로 받아 한글 입력을 유지한다.
  - **팝업에서 메인 에이전트 선택 생성**: 팝업 `n` 생성 폼에서 `Tab`/`↑↓`로 이름·메인 에이전트(`없음`·`Claude`·`Codex`·`Antigravity`)·모델을 이동하고 `←→`/`h`/`l`/`1–4`로 선택한다. 서비스 선택 시 데몬 `models.list`를 비동기 조회해 모델 선택지와 로그인 상태를 표시하고 `Enter`로 `tower.create`를 호출한다.
  - **마지막 관제탑 기억·복원**: `wmux ui` 진입, `Tower.switchTower`(pane `@wmux_tower`도 함께 갱신), `Picker`의 관제탑 헤더 이동, `PlanDirectJump`의 관제탑 이동 시 마지막 관제탑 ID를 상태 폴더의 `last-tower.json`(0600)에 저장한다. 이후 관제탑 화면 밖(닫았거나 다른 pane/세션)에서 `prefix + v`를 누르면(`select` 힌트가 없을 때) 팝업을 거치지 않고 `PlanDirectJump("tower:<last>")`로 마지막 관제탑으로 바로 복귀(닫혔으면 `wmux ui --tower <last>` 자동 재실행)한다. 관제탑 화면 안(`@wmux_tower`가 설정된 pane)에서 `prefix + v`를 누르면 전체 목록 팝업을 열어 다른 탑 전환·새 탑 생성(`n`)·검색(`/`)을 할 수 있다. 저장된 탑이 삭제되었거나 다른 서버에 있으면 일반 목록 팝업으로 자연스럽게 폴백한다. `--tower` 없이 `wmux ui`/`wmux sidebar`를 열어도 마지막 관제탑을 바로 연다.
  - **세션 제외·삭제와 관제탑 정리**:
    - 활성 세션에서 `x`는 제외 확인 창을 열며 `Enter/y`는 제외(`session.exclude`), `d`는 제외 후 목록에서 바로 삭제(`session.remove`, `exclude_first: true`)한다. 이미 제외된 세션(`epoch == 0`)은 `x`/`Delete`·`/remove`·팝업 `d`·`wmux session remove`로 `sessions.retired_at`을 기록해 목록에서 완전히 지우고 별칭을 재사용할 수 있게 한다(`RetireSession`, 대기·보류 지시 취소, 전송 중이면 거절).
    - 필요 없는 관제탑은 팝업 `d`·관제 화면 `Ctrl+L`의 `d`·`Ctrl+K` 팔레트·`/delete-tower`·`wmux tower delete`로 확인 후 삭제한다(`DeleteController`: `controllers.deleted_at` 기록, 활성 멤버십 해제, 대기 지시 취소, 세션 retire, 저장된 초안 및 `last-tower.json` 정리). 원래 실행 중인 CLI와 대화는 건드리지 않으며, 현재 열린 관제탑을 삭제하면 남은 탑으로 전환하거나 종료한다.
- **타임라인, 상세 탭, 초대·팝업 가독성**:
  - 관제 화면은 원시 이벤트를 보관해 스냅샷·답변이 도착할 때 별칭·지시 본문·답변 요약을 다시 렌더링한다(`events.recent`와 `snapshot` 도착 순서 경합 해소).
  - 가운데 타임라인은 등록된 지시 본문과 `task.response_ready`의 최근 답변 요약(최대 3줄, `│ ` 들여쓰기)을 표시하며, `events` DB 테이블에는 답변 원문을 복제하지 않는다(`replies.list`로 조회).
  - 상세 패널은 상단에 `[답변]  대기열(N)  미리보기` 탭 바, 하단에 컨텍스트별 1줄 단축키 바를 분리한다. 폭 120 미만 화면에서는 `[1 기록] [2 세션(N)] [3 상세]` 탭 스트립을 표시한다.
  - 세션 요약(`SessionSummary`)에 `project_root`를 포함해 세션 카드와 팝업 목록에 프로젝트 폴더명과 상태별 색상을 표시한다. 활동 상태 `idle`은 `준비`로 표기해 큐의 `예약 N`과 단어를 분리한다.
  - 초대 후보에는 tmux `세션:창` 이름·pane ID·서비스·짧은 경로를 함께 보여 주고, 별칭 입력에는 추천 별칭을 미리 제안한다. Codex 코드 화면에서는 `c` 복사·`g` 복사 후 해당 pane 이동을 제공한다.

### 11.5. 워크스페이스 중심 UI, 다중 초대, 세션 이름 변경과 유니코드 tmux 세션

2026-12-01 DC-51에 따라 관제 화면·초대·팝업·이동 경로를 아래 계약으로 보완한다.

- **대화 중심 3열 헤어라인 레이아웃(`internal/tui/render.go`, 2026-12-14 DC-57로 변경)**: 120열 이상 넓은 화면에서 왼쪽 세션 목록(32~40열), 가운데 활동 로그(메인 에이전트와의 대화, 남은 폭 전체), 오른쪽 상세(`[답변] [대기열] [미리보기]`, 38~60열) 순으로 배치한다. 상세는 `Ctrl+D`(`/panel`, 팔레트)로 접고 펴며 기본은 접힘이다. 접힌 상세도 `Tab`으로 포커스하면 그동안만 보인다. 상세를 접어도 Codex 연결 명령은 세션 카드에 보인다. provider 이름은 Claude(코랄)·Codex(아쿠아)·Antigravity(핑크) 고유 색으로 표시한다(활동 로그에서는 참여 줄 같은 라벨에만, 지시 본문·메시지에는 칠하지 않음). 상세가 접혀 있으면 세션 목록 선택 이동만으로는 답변을 읽음 처리하지 않고(답변이 화면에 없음), `n`은 상세를 펴고 읽음 처리한다. `Ctrl+D`는 입력창의 앞 글자 지우기 대신 상세 토글이다(Delete 키 사용). 입력창은 한 줄로 시작해 줄바꿈에 따라 최대 8줄까지 늘고, `›`는 첫 줄에만 둔다. 무거운 중첩 테두리 대신 헤어라인 구분선과 선택 하이라이트로 가독성을 높인다.
- **다중 선택 일괄 초대(`internal/tui/invite.go`)**: 초대 후보 목록에서 `Space`로 개별 토글, `a`로 전체 선택/해제 후 `Enter`를 누르면 선택된 pane들을 중복 없는 추천 별칭으로 한 번에 초대한다. 선택이 비어 있는 상태에서 `Enter`를 누르면 기존 단일 별칭 입력 화면으로 진입한다. 일괄 초대 중 자동 매칭되지 않은 Codex가 있으면 마지막 요약 화면에 `!wmux join --code …` 목록을 모아 표시한다.
- **세션 제외 즉시 삭제 기본(`internal/tui/tower.go`, `internal/tui/render.go`)**: 활성 세션 제외 확인 창에서 `Enter`/`y`/`d`는 제외와 동시에 목록에서 삭제(`session.remove`, `exclude_first: true`)해 별칭을 즉시 재사용할 수 있게 한다. 목록에 제외 상태로 남겨 두려면 `e`를 누른다.
- **세션 별칭 변경(`internal/controller/controller.go`, `internal/daemon/handler.go`, `internal/tui/rename.go`, `cmd/wmux/control.go`)**:
  - `Service.RenameSession(ctx, controllerID, sessionID, newAlias)`는 `sessions.alias`만 갱신하고 불변 `session_id`·멤버십·대기열·기록을 유지한다. 공백·빈 별칭·소속 외 관제탑·퇴역 세션·같은 관제탑 내 중복 별칭(`ErrAliasInUse`)을 거절하며, `session.renamed` 이벤트를 기록하고 이전 별칭을 즉시 재사용 가능하게 한다.
  - 관제 화면 세션 목록 `r`, 입력창 `/rename`(모달)·`/rename 새별칭`·`/rename 기존별칭 새별칭`, 명령 팔레트(`Ctrl+K`), CLI `wmux session rename --tower ID --session S --alias A`를 제공한다.
- **세션 상태 강제 갱신(`session.refresh`, `internal/daemon/observe.go`, `internal/daemon/handler.go`)**:
  - 세션 목록 `R`(`Shift+R`), 입력창 `/refresh`(·`/갱신`·`/새로고침`), 명령 팔레트(`Ctrl+K`)로 관제탑의 활성 세션 상태를 즉시 재조회한다. 데몬은 미읽은 기록을 먼저 반영한 뒤 Claude PID registry, Codex rollout `State`, Antigravity `wmux receive`/LS/`transcript.jsonl`/화면에서 현재 라이브 상태를 다시 읽어 `manual-refresh:<ns>` 관측으로 기록한다.
  - 종료된 세션 일괄 정리(`internal/tui/ended.go`, DC-65, 2026-12-23): 갱신 뒤 다시 읽은 스냅샷에 `exited`인 활성 멤버(`Epoch > 0`)가 있으면 `overlayEnded`로 별칭·`★ 새 응답`·대기 지시 수를 보여 주고, `y`에서 화면이 보여 준 가입 세대로 `session.remove`(`exclude_first: true`)를 세션마다 호출한다. 그 사이 재개된 세션은 세대가 달라 데몬이 거절하고, 일부 실패는 성공 수와 함께 알린다. `exited`는 결합된 프로세스가 사라졌거나 다른 프로세스로 바뀐 것을 `ps`로 확인했을 때만 기록되므로 `불명`인 세션은 대상이 아니다. 확인 창은 키를 누른 조금 뒤에 뜨므로 세션 목록의 이동 키인 `Enter`는 받지 않는다. 그 사이 사용자가 입력을 시작했거나 다른 창을 열었으면 창을 띄우지 않고 알림으로만 알린다.
- **세션 번호(`!번호`)·선택 세션(`!!`) 직접 지시 및 메인 번호 인식(`internal/tui/tower.go`, `internal/tui/render.go`, `internal/planner/planner.go`, `internal/daemon/main.go`)**:
  - 관제탑 TUI(`wmux ui`)에서 `!1 내용`, `!2 내용` 및 `/go 1`·`/exclude 2`·`/rename 1 새이름`은 정확한 별칭 일치를 우선하되, 일치하는 별칭이 없으면 생성 순 1-based 목록 번호로 해석한다. 10번 이상도 목록에 번호를 일관되게 표시하며, CLI(`wmux send`)·자율 대화(`wmux tell`)·DB는 기존처럼 `session_id`/실제 별칭만 사용한다.
  - `!! 내용`은 메인 에이전트가 설정된 관제탑에서도 현재 선택된 세션(`t.selected`)에 바로 지시한다(가입 세대 확인 유지). `!1`·`!!` 입력 중 상단 줄에 `대상 !1 → 실제별칭 (서비스)`·`대상 !! → 실제별칭 (서비스)`를 실시간 표시해 오발송을 방지한다.
  - 메인 에이전트 입력(`planner.SessionView`)에 화면 목록과 같은 1-based `number`를 포함해, 자연어 요청에서 `"1번 끝나면 2번에서 처리해 줘"`처럼 번호로 지목해도 정확한 `alias`로 해석해 제안하도록 한다.
- **다른 관제탑 소속 세션 바로 옮겨 초대(`TransferSession`, `internal/controller/controller.go`, `internal/daemon/sessions.go`, `internal/tui/invite.go`)**:
  - `session.candidates`는 `ActivePaneDetails`로 기존 소속 관제탑 ID·이름·별칭·대기 지시 수를 함께 반환한다. 초대 화면(`Ctrl+N`)은 현재 관제탑 소속 pane만 숨기고, 미참여 pane 뒤에 다른 탑 소속 pane을 `[다른 탑: <탑이름> · <기존별칭>]` 배지로 표시한다.
  - `a`(미참여 전체 선택)는 미참여 pane만 토글해 다른 탑 세션을 실수로 뺏어오지 않게 막으며, 사용자가 `Space` 또는 `Enter`로 명시적으로 고른 경우에만 `session.invite`에 `transfer: true`를 전달한다(기존 CLI/API 기본 `transfer: false`는 `pane_taken` 거절 계약 유지).
  - `Service.TransferSession`은 `Exclude + Retire + Invite`를 단일 SQLite 트랜잭션으로 실행해 전송 중(`dispatching`) 지시가 있거나 새 탑 별칭이 중복(`ErrAliasInUse`)되면 기존 탑을 전혀 건드리지 않고 롤백한다. 같은 `agent_pid`·`agent_started`라면 기존 `native_conversation_id`를 승계해 Codex·Antigravity 재페어링을 생략한다.
- **Codex 일괄 연결 모달 유지 및 상세 패널 상시 코드 표시(`internal/controller/snapshot.go`, `internal/tui/invite.go`, `internal/tui/render.go`, `internal/tui/tower.go`)**:
  - 일괄 초대 후 Codex 연결 목록(`len(f.pairings) > 0`)에서 `g`(복사 후 pane 이동)를 눌러도 모달을 닫지 않고 해당 항목에 `[복사함]`을 표시한 뒤 커서를 다음 미복사 항목으로 자동 이동한다. 스냅샷(`applySnapshot`)에서 `!PairingPending`으로 확인된 세션은 목록에서 자동 제거되고 모두 완료되면 모달이 자동 닫힘된다.
  - `SessionSummary.PairingCode`에 연결 대기 중인 1회용 코드를 노출한다(연결 확정 시 `SettlePairing`이 DB에서 `NULL` 처리하므로 자동 소멸). 모달을 닫았거나 관제탑을 다시 열어도 연결 대기 중인 Codex 세션을 선택하면 상세 패널 상단에 `!wmux join --code <CODE>` 배너가 유지되며, 세션 목록·상세 패널의 `c`로 복사, `g`/`Enter`/`Ctrl+O`로 이동 시 자동 복사 후 pane 이동(`copyAndJump`)을 수행한다.
- **미확인 새 응답 구분(`★ 새 응답`), 경과 시간 및 빠른 이동(`internal/store/schema/0011_session_seen.sql`, `internal/controller/snapshot.go`, `internal/controller/replies.go`, `internal/tui/format.go`, `internal/tui/render.go`, `internal/tui/tower.go`, `internal/tui/picker.go`)**:
  - `sessions.seen_reply_id`(migration 0011, 업그레이드 시 기존 최신 답변으로 백필)를 통해 기존 `TaskCompletionPending`/`TaskCompleted` 규칙 계약과 분리된 읽음 상태를 추적한다. `SessionSummary`는 `last_reply_id`·`last_reply_at`·`unread_reply`를, `TowerSummary`는 `unread` 카운트를 노출한다.
  - 방금 끝난 미확인 세션은 밝은 초록 볼드 `★ 새 응답 · 방금`으로 강조하고, 사용자가 세션 전환(`j/k`·`1-9`·`n`)·원래 pane 이동(`g`/`Enter`/`Ctrl+O`/`prefix + v` 팝업)·상세 `[답변]` 포커스·직접 지시 전송·완료 확인(`y`) 중 하나를 수행하면 `session.seen`으로 읽음 처리해 차분한 회색 `● 대기 · 12분 전`으로 내린다(백그라운드 스냅샷만으로는 자동 읽음 처리하지 않아 선택된 세션의 새 완료도 놓치지 않음).
  - 세션 목록 헤더에 `★N`과 `n`(다음 미확인 세션 1키 점프), `prefix + v` 팝업·`Ctrl+L` 관제탑 헤더에 `새 응답 N`과 `a`(주의 목록) 필터 연동을 제공한다.
- **팝업·목록 정돈과 tmux 3.8+·유니코드 세션명 대응(`cmd/wmux/ui.go`, `internal/tui/picker.go`, `internal/tmux/tmux.go`, `internal/tmux/move.go`)**:
  - `prefix + v` 팝업과 `Ctrl+L` 목록은 관제탑과 소속 세션만 표시하고 미참여 일반 에이전트 나열을 제거한다.
  - `display-popup`에 `-s default -S fg=#2D3548,bg=default`를 명시해 tmux 3.8+의 밝은 테마 회색 팝업 배경을 방지하고, 비-`wmux` pane에 남은 오래된 `@wmux_tower` 태그를 자동 정리한다(`strings.TrimRight(out, "\r\n")`로 선행 탭 보존).
  - `tmux.Detect`는 `wmux`/`wmux-tui` 서브트리(`nonWmuxSubtree`)를 제외해 `wmux daemon run`이 띄운 `codex app-server`를 Codex pane으로 오탐하지 않는다.
  - `internal/tmux/move.go`의 `sessionNamePattern`을 `^[\p{L}\p{M}\p{N}_./+-]+$`로 확장해 한글 등 유니코드 문자가 포함된 tmux 세션명(예: `joongangscript-2-분야별홈`)에서도 `directRoute`·`viewRoute`·`PlanDirectJump`가 정상 동작하면서 공백·`;`·`,`·`#`·`}`·따옴표 등 포맷/명령 메타문자는 계속 차단한다.
- **TUI 세션 실행·재개·재시작(`internal/tui/launch.go`, `internal/tui/invite.go`, `internal/tui/palette.go`, `internal/tui/tower.go`, 이슈 #3, 2026-12-19)**:
  - `Ctrl+N` 초대 모달의 `n` 키(후보가 비었거나 오류일 때도 표시), `/launch [claude|codex|antigravity]`(`/new`·`/실행`), 명령 팔레트(`Ctrl+K`), 세션 목록 `l`에서 새 세션 실행 모달(`launchForm`)을 연다. 서비스(`Claude`·`Codex`·`Antigravity`), 프로젝트 경로(선택 세션→탑 세션→현재 pane CWD→작업 디렉터리 순 기본값, `~` 확장 및 절대 경로 검증), 별칭(경로 기반 자동 제안), 배치 방식(`window` 새 창 / `split` 분할)을 선택해 기존 `session.launch` RPC(`launches` 기록·`@wmux_launch` 마크, 60초 타임아웃)를 호출한다. Codex 페어링 코드가 반환되면 연결 명령 화면(`c` 복사·`g` 복사 후 이동)을 유지하고 연결 완료 스냅샷에서 자동 닫힘된다.
  - `/resume [별칭|번호]`(세션 목록 `u`, 팔레트)와 `/restart [별칭|번호]`(세션 목록 `U`, 팔레트)로 기존 `session.resume`·`session.restart` RPC를 호출한다. 실행 중인 CLI에 `SIGTERM`을 보내는 `restart`는 항상 경고 문구와 `Enter`/`y` 명시적 확인 모달(`confirm: true`)을 거치며, 제외된 세션(`Epoch == 0`)의 `restart`는 거절하고 `/resume`을 안내한다. `resume`에서 `agent_running`이 반환되면 `R`로 `restart` 확인 모달로 전환(자동 실행 금지)하고, `restart`에서 `agent_gone`이 반환되면 `u`로 `resume`으로 전환할 수 있다. 기존 자동화 일시정지 토글은 `/pause`로 유지하고, 모든 모달은 열기·닫기 중 입력창 초안을 보존한다.
- **관제탑 내 세션 목록 정렬·그룹화(`internal/store/schema/0016_session_sort.sql`, `internal/controller/{controller,snapshot}.go`, `internal/daemon/{handler,sessions,observe}.go`, `internal/tui/{render,tower,palette,composer,format}.go`, `cmd/wmux/control.go`, 이슈 #11, 2026-12-19)**:
  - `controllers.session_sort`(`created` 기본, `tmux`, `project`, `recent`, `manual`), `sessions.sort_order`, `sessions.tmux_session`을 도입해 `towersTx`에서 `TowerSummary.Sessions`를 단일 진실 소스로 정렬한다. 따라서 TUI 화면 목록, `!번호`·`1~9` 빠른 선택, 메인 에이전트 `SessionView.Number`, `wmux tower list`의 1-based 번호가 항상 일치한다.
  - `tmux_session`은 초대·참여·실행·재개·재시작 시 `attachResult`에서 기록하고, 데몬 관측 주기(`syncTmuxSessionNames`, 서버당 1회 배치 조회·2초 스로틀)에서 기존 세션 백필 및 `tmux rename-session` 변경을 자동 동기화한다(`Verify()` 결합 불변식과 분리).
  - TUI는 `tmux`/`project` 모드에서 그룹 헤더(`▸ tmux: <세션>`, `▸ <프로젝트>`)와 정렬 배지(`tmux별`, `프로젝트별`, `수동순`)를 표시하고, `s` 키·`/sort [created|tmux|project|recent|manual]`·팔레트·`wmux tower sort`로 전환한다. 수동 순서(`K`/`J`, `session.move` RPC)는 현재 표시 순서를 초기 `sort_order`로 시드해 전환 시 목록이 튀지 않게 한다.
  - 최근 응답순(`recent`, DC-64, 2026-12-23, `0017_session_sort_recent.sql`): `attentionPriority`(권한 대기 → 질문 대기 → 오류 → 인계·보고 누락/응답 대기 → 그 밖의 주의 → 새 응답) 뒤에 나머지, 맨 끝에 제외된 세션을 두고, 같은 단계는 `LastReplyAt`이 늦은 순이다. 순서가 저절로 바뀌는 유일한 모드라 `SessionSummary.Number`를 화면 위치가 아닌 초대순으로 고정한다(다른 모드는 화면 위치 그대로). `!번호`·`1~9`·메인 에이전트가 모두 이 값을 쓴다. 관제 화면은 세션 목록에서 선택을 옮긴 뒤 5초(`orderHold`) 동안 보이던 순서를 유지하고, 그 뒤 새 순서를 다시 읽는다. 새 응답을 읽으면 자리가 내려가 다음 세션을 건너뛰는 것을 막기 위해서다. `K`/`J`는 보이는 순서에서 수동 순서로 넘어간다.
- **메인 에이전트 제안 부분 승인·인라인 수정 및 세션 역할(Role) 태그(`internal/store/schema/0015_session_role.sql`, `internal/controller/proposals.go`, `internal/controller/controller.go`, `internal/tui/proposal.go`, `internal/tui/role.go`, 이슈 #6, 2026-12-19)**:
  - **제안 부분 승인·인라인 본문 수정**: `ConfirmProposalWith(ctx, cid, id, overrides)`(`main.confirm`의 선택적 `actions: [{index, edit_body, body}]`, CLI `wmux proposal confirm --only 1,3`)로 제안된 액션 중 선택한 부분집합만 등록하고 `"send"` 액션 본문을 `MaxPlanBody`·첨부 64 KiB 한도 안에서 인라인 수정할 수 있다. 선택한 모든 액션의 현재 멤버십·원본 작업·첨부·인계 검증은 기존과 동일한 단일 트랜잭션(`ErrProposalChanged` 롤백)으로 수행하며, TUI 제안 창(`overlayProposal`)에서 `↑`/`↓` 이동, `Space` 포함/제외, `e` 본문 수정(`Enter` 저장·`Esc` 편집 취소), `Enter` 선택 승인, `n` 보류(수정·선택 상태 보존)를 지원한다.
  - **세션 역할(Role) 태그**: `sessions.role`(최대 80자, 공백 정규화, 빈 값으로 해제)을 `SetSessionRole`(`session.role` RPC, TUI `/role [세션] [역할]`·세션 목록 `e`·팔레트, CLI `wmux session role`)로 관리하며, `SessionSummary.Role`·`Peer.Role`·`planner.SessionView.Role`에 포함해 세션 카드·상세 헤더·`wmux peers` 표시와 메인 에이전트의 역할 기반 자연어 라우팅에 활용한다.
- **관제탑 입력창 UX 고도화(`internal/tui/composer.go`, `internal/tui/tower.go`, `internal/tui/palette.go`, `internal/tui/render.go`, 이슈 #5, 2026-12-19)**:
  - **다중 대상 직접 지시 및 브로드캐스트**: `!1,2,3 내용`·`!A,B 내용`·`!1,B 내용`으로 복수 활성 세션에 동시 등록하고, `!* 내용`으로 현재 관제탑의 활성(`Epoch > 0`) 세션 전체에 브로드캐스트한다(정확한 별칭 일치 우선, 중복 대상 자동 제거, 제외/미존재 대상이 하나라도 있으면 전체 전송 거절). 헤더 2행에 `대상 !1,2 → 2개 (A, B)`·`대상 !* → 전체 활성 N개 (A, B, C)`를 실시간 표시해 오발송을 방지하고, 배치 등록 결과를 단일 알림(`batchDoneMsg`)으로 보고한다(부분 실패 시 성공한 세션만 읽음 처리 및 중복 발송 방지를 위해 입력창 정리, 전체 실패 시 입력창 보존).
  - **관제탑별 입력 히스토리**: 관제탑별로 최근 50건의 전송 지시를 메모리에 보관(연속 중복 제외, 슬래시 명령 제외)하며, 입력창 첫 줄(`Line() == 0`)에서 `↑` 또는 `Ctrl+P`로 이전 지시를 불러오고, 탐색 중 마지막 줄에서 `↓`로 최신 방향 탐색 및 작성 중이던 미전송 초안을 복원한다(`Ctrl+N`은 기존 세션 초대 단축키 유지).
  - **`!` · `/` `Tab` 자동완성**: 입력창 첫 줄에서 `!`·`!접두`·`!A,` 뒤 `Tab`/`Shift+Tab`으로 활성 세션 별칭을 순환·완성하고(이미 선택한 별칭 제외), `/`·`/접두` 뒤 `Tab`/`Shift+Tab`으로 슬래시 명령을 순환·완성한다. 본문 공백 이후나 일반 텍스트에서는 기존 `Tab` 포커스 순환(`입력창 → 세션 → 상세`)을 그대로 유지한다.

## 12. 데이터와 복구

2026-11-18 Phase 0 복구 계약 실증 계획: `spikes/store/dispatch_recovery_test.go`의 일회성 sender/receiver DB와 자체 loopback HTTP만 사용한다. sender는 claim/attempt를 commit한 뒤 최대 한 번 POST하고, receiver의 DB commit과 sender의 접수 commit을 각각 관측한다. 종료 주입 뒤 새 recovery child는 pause를 먼저 저장하고 미확인 dispatching을 delivery_unknown으로 둔다. 조회 capability가 있는 자체 receiver의 정확한 dispatch/attempt/native/epoch/payload hash receipt만 accepted로 대조하며, capability 부재·잘못된/불완전한 응답·재연결 대상 변경은 보류한다. recovery 경로는 GET만 허용하고 queued/unknown/accepted를 자동 재전송하지 않는다. 별도 두 sender의 경합에서도 실제 POST가 하나인지 검사한다. 이 schema/receipt는 제품 또는 서비스별 native 프로토콜이 아닌 disposable fixture다. native 멱등성/조회 capability·논리적 완료·전원 장애/제품 구현은 미검증으로 유지한다. M-09, M-10, M-31.

복구 계약 관측(2026-11-18): [19개 자체 시나리오](evidence/phase0/dispatch-recovery-current.json)는 일반/race에서 같은 결과였다. 각 실행에서 final queued 1개·delivery_unknown 14개·accepted 4개이고 전부 paused였다. receiver는 중복을 제거하지 않았으며 실제 POST/접수 row 16개, 특정 attempt의 GET 23개를 관측했다. 복구·추가 dispatch 요청·unknown 상태의 자동화 재개는 원래 POST 수를 늘리지 않았다. 조회 capability 부재/영수증 없음은 미접수 확정이 아니며, 정확한 dispatch/attempt/native/epoch/hash·receipt ID/accepted에 결합된 자체 근거만 접수로 기록했다. 현재 대상이 달라지면 조회 전 보류했다. 접수 state/receipt/event는 함께 저장하고 payload는 바뀌지 않았다. claim commit 전 rollback은 queued·attempt 0, commit 후 미확인은 unknown·attempt 1로 복구했다. 이 fixture의 acceptance를 native receipt 지원/정확히 한 번 전달·작업 시작/완료로 일반화하지 않는다. [후속 대조](evidence/phase0/dispatch-recovery-summary-current.json).

| 자료 | 주요 필드·목적 |
| --- | --- |
| 관제 설정 | controller ID, 표시 이름, main provider/model, tmux 서버, 자동화·공유 정책 세대. 목록은 이 설정과 소속 세션의 최소 메타데이터를 조회한다. |
| 세션·가입 | 불변 session ID, 별칭, provider/native ID, pane 결합, 가입 세대·유효 상태 |
| 관측·작업 실행 | 원본 이벤트 ID, 상태 근거, 관측 세대, task run ID, native turn, 종료 사유 |
| 답변 스냅샷 | reply ID, 원본 작업·turn, 선택 범위, 내용·해시·시각·잘림 여부 |
| 지시·규칙 | 사용자 위임 ID, 출처, 대상, 조건과 원본 실행, 순서, 자료 선택, 수정 버전 |
| 전송·시도 | 고유 dispatch ID, 접수 ID, 단계, 전달 방식, 시도 시각, 결과 불명 여부 |
| 이벤트·수신함 | 정책 판정, 대화 왕복, 대상별 읽음·전달 상태, 감사용 처리 기록 |

DB와 로컬 사용자 자료 디렉터리는 해당 사용자만 읽을 수 있게 생성한다. 네이티브 전체 로그를 기본으로 복제하지 않고, 등록·전달·복구에 필요한 메타데이터와 사용자가 선택한 내용을 저장한다. 자료 보존 기간·삭제 UI와 마이그레이션 정책은 설계 미결 항목이다.

작업 등록과 이벤트 기록, 조건 충족과 고정 자료 생성, 전송 시도 시작은 각각 트랜잭션으로 저장한다. 외부 provider의 접수와 로컬 DB 커밋은 한 트랜잭션이 될 수 없다. 지원하는 provider의 중복 방지 키를 활용하되 모든 경로에 정확히 한 번 실행을 보장한다고 선언하지 않는다.

재시작 시 `dispatching`이던 항목은 공급자 기록으로 확인한다. 확인할 수 없으면 `delivery_unknown`으로 두고 자동 재전송하지 않는다. 미접수 항목은 보존하고, 기존 접수·완료 관측이 있는 항목은 새 작업처럼 실행하지 않는다. daemon이 준비된 뒤 클라이언트에 스냅샷과 이어지는 이벤트를 보내며, 이벤트 누락 시 전체 스냅샷을 다시 받는다.

### 12.1. 제품 저장소 v1

Phase 1의 제품 저장소(`internal/store/`)는 Phase 0 spike의 fixture 스키마를 그대로 쓰지 않고 위 표를 기준으로 새로 만든다. spike에서 확인한 계약(시도 기록 commit 뒤 제출, 결과 불명의 자동 재전송 금지, 연속 순번의 스냅샷 복구, 완료 근거와 자료의 한 트랜잭션 저장)은 유지한다.

- 상태 폴더: `WMUX_HOME`이 있으면 그 경로, 없으면 OS 사용자 설정 폴더 아래 `wmux`(macOS `~/Library/Application Support/wmux`). 폴더는 0700, 파일은 0600으로 만든다. 이미 있는 폴더가 심볼릭 링크이거나 다른 사용자 소유이거나 그룹·기타 사용자에게 열려 있으면 열지 않는다.
- DB: 상태 폴더의 `wmux.sqlite`. WAL, foreign key, busy timeout을 켜고 쓰기는 연결 하나로 직렬화한다. 파일은 SQLite가 만들기 전에 0600으로 먼저 만든다.
- migration: `schema_migrations`에 적용한 버전을 기록한다. 지원하는 버전보다 새 DB는 열지 않는다(구버전 바이너리가 새 스키마를 망가뜨리지 않게). 각 migration은 한 트랜잭션이다.
- 상태 값은 7절의 활동·작업·전송 상태 이름을 그대로 쓰고 DB의 CHECK로도 막는다. 앱 코드의 전이 검사와 DB 제약을 둘 다 둔다.
- 시도 기록: 한 지시의 시도가 `dispatching`이거나 `delivery_unknown`·`accepted`로 남아 있으면 새 시도를 만들지 않는다. 결과 불명은 사용자가 확인하거나 provider 기록으로 대조할 때까지 그대로 둔다.
- 이벤트 기록: 상태를 바꾸는 트랜잭션마다 같은 트랜잭션에서 단조 증가 순번의 이벤트를 남긴다. 클라이언트는 이 순번으로 이어 받고, 빈 순번을 보면 전체 스냅샷을 다시 받는다.
- Phase 5 migration: 0008 일시정지 시각(`paused_at`), 관제탑의 왕복 한도(`autonomy_limit`, 기본 5), 자율 대화(`conversations`: 두 세션·메시지 수·멈춘 시각), 지시의 보낸 세션·대화.
- Phase 4 migration: 0007 메인 대화(`main_messages`), 제안(`proposals`: `proposed`·`confirmed`·`rejected`·`failed`, 확인한 동작과 등록된 지시), 지시의 사용자 위임 ID(`instructions.delegation_id`).
- Phase 2 migration(기존 데이터를 보존한 채 올린다): 0002 결합의 에이전트 CLI PID·시작 시각, 0003 관측 위치(`observe_cursor`)와 지시가 시작한 작업 실행, 0004 짝 맞추기 코드·발급 시각·주장(코드는 유일), 0005 실행 의도(`launches`: 상태 `requested`·`spawned`·`bound`·`failed`, 재개·재시작이면 이어 가는 세션·세대·방식), 0006 세션의 프로젝트 폴더.

### 12.2. 로컬 통신 v1

- 데몬: `wmux daemon run`(Phase 1은 전경 실행). UI·명령 클라이언트가 끊겨도, 메인 실행부가 사용 불가여도 데몬과 등록된 작업은 계속된다. 자동 시작은 Phase 6에서 Homebrew `service`(launchd)로 정했다(14.1절).
- socket: 상태 폴더의 `wmuxd.sock`, 0600. 연결마다 상대 프로세스의 사용자 ID를 확인해 같은 OS 사용자만 받는다. macOS의 socket 경로 길이 한도(104바이트)를 넘는 `WMUX_HOME`은 시작 전에 거절한다. 외부 네트워크 리스너는 두지 않는다.
- 프레임: 줄 단위 JSON, 모든 프레임에 프로토콜 버전. 요청·응답은 요청 ID로 짝짓고, 이벤트는 12.1절의 순번을 싣는다. 지원하지 않는 버전은 오류 응답 뒤 연결을 닫는다. 오류 응답(`Error`)은 기존 `code`·`message` 외에 선택적 `details`(하위 호환 `omitempty`, `transport.Detailed`)를 실어 에이전트 명령의 복구 정보(`reason`, `pending_ids`, `suggested_action`)를 전달할 수 있다.
- 명령 출처: 요청의 출처는 데몬이 연결 경로로 정한다. 본문에 적힌 출처 값으로 사용자 지시를 승격하지 않는다(9절). 구현은 메서드로 출처를 정하고(`instruction.direct`→사용자 직접, `instruction.rule`→사용자 규칙, `instruction.relay`→수동 중계), 본문에 `origin`이 있으면 요청을 거절한다.
- 이벤트 이어 받기(구현): 연결마다 자기 위치에서 DB의 이벤트를 직접 읽어 보낸다. 중앙에서 나눠 보내다 빠뜨리는 경합이 없다. hello의 `last_seq` 뒤 이벤트가 모두 남아 있으면 이어 받기, 아니면 스냅샷이다. 클라이언트는 hello 응답을 받는 자리에서 위치를 정하고, 순번 공백을 보면 새 스냅샷을 받으며 그 사이 도착한 이벤트는 모았다가 이어지는 것만 넘긴다.
- 종료(구현): 종료 신호는 전송 처리 사이에서만 확인하고, 시작한 처리는 끝까지 마친다. socket은 종료 때 지운다. 남아 있는 socket은 같은 사용자의 것이고 아무도 받지 않을 때만 교체한다. 관측·전송 주기가 오류로 끝날 때도 DB를 닫기 전에 socket부터 닫는다.
- 요청한 프로세스(Phase 2): macOS는 `LOCAL_PEERCRED`·`LOCAL_PEERPID`, Linux는 `SO_PEERCRED`로 상대의 UID·PID를 받아 요청에 싣는다. `wmux join`의 계보 확인에 쓴다.
- Phase 2 메서드: `session.candidates`·`session.invite`·`session.join`·`session.exclude`·`session.launch`·`session.resume`·`session.restart`·`providers.status`. CLI를 띄우는 요청은 클라이언트가 1분까지 기다린다.
- 관측 주기 중 가입 세대가 끝난 세션(제외·재개·재시작과 겹침)은 그 주기에서 건너뛴다. 이 경합으로 데몬이 멈추던 문제를 반복 검사로 찾아 고쳤다.
- Phase 3 메서드: `session.locate`(가입·결합을 다시 확인한 지금의 pane), `session.preview`(같은 확인 뒤 화면 끝 일부, 저장 안 함), `sessions.panes`(목록 레이어의 첫 행 선택용, 재확인 없음), `replies.list`, `events.recent`. `instruction.rule`은 작업 ID 대신 `source_session`(그 세대의 현재 작업)을 받을 수 있다.
- 알림(Phase 3): 데몬이 관측·전송 주기마다 새 이벤트 중 질문·권한 대기, 오류, 응답 종료, 결과 불명을 한 번씩 알린다. 시작 전 이벤트는 알리지 않는다. 내용은 별칭과 상황뿐이며 답변 원문을 넣지 않는다.

### 12.3. Phase 1 기본 동작

Phase 1에서 정하고 구현한 기본 동작이다. 권장안으로 넣었으며 사용자가 바꿀 수 있다(바꾸면 이 절과 검사를 고친다). 2026-11-28 사용자 결정: 그대로 수용.

| # | 기본 동작 | 이유 |
| --- | --- | --- |
| 1 | 결과 불명(`delivery_unknown`)은 다시 보내지 않는다. 사용자가 "받음"(접수로 기록) 또는 "안 받음"(`not_sent`로 바꿔 다시 시도 가능)으로 정할 때까지 그 대상의 다음 지시도 보내지 않는다. 다른 대상은 계속한다. | 같은 대상에서 중복 실행이나 순서 뒤바뀜을 막는다. |
| 2 | `not_sent`는 자동으로 다시 보내지 않고, 사용자가 다시 시도한다. | 거절 이유(로그인·권한 등)를 사용자가 먼저 본다. |
| 3 | 준비된 지시는 등록 순서로 나간다. 조건을 기다리는 규칙은 뒤에 등록한 즉시 지시를 막지 않는다. 사용자가 순서를 바꿀 수 있다. | 8절의 "기본은 등록 순서"를 따르되 대기 중인 규칙이 일을 막지 않게 한다. |
| 4 | 한 대상에는 한 번에 하나만 보낸다. 다음 지시는 앞 지시가 접수된 뒤의 새 idle 관측이 있어야 나간다. | 검증하지 않은 idle로 연달아 보내지 않는다(7절). |
| 5 | 대기 항목의 유효기간은 두지 않는다. | DC-38의 유효기간은 실제 사용을 보고 정한다. |
| 6 | 원본 작업이 실패·취소되면 그 작업을 기다리던 규칙은 자동 취소하지 않고, 대기한 채 알림을 남긴다. | 사용자가 수정하거나 취소한다. 다른 자료로 대신 보내지 않는다. |
| 7 | 사용자 완료 확인은 연결 불명·끊김에서도 받고 불명을 함께 기록한다. 알려진 질문·권한 대기·오류·작업 중에는 받지 않는다. | Phase 0의 7절 실증 계약을 따른다. |
| 8 | 새 관제탑은 자동화 실행·공유 끔으로 시작한다. 데몬이 다시 시작하면 모든 탑이 일시정지(`restart`)된다. | 공유 기본 OFF(Phase 5), 재시작 일시정지(IC-14). |
| 9 | 전송 1회의 시간 제한은 30초이고, 넘으면 결과 불명이다. | 무한 대기를 막되 재전송하지 않는다. |
| 10 | 제외하면 준비된 지시만 `waiting_target`으로 보류하고, 조건을 기다리는 규칙은 조건이 충족될 때 대상 세대가 끝나 있으면 보류한다. 재초대해도 이전 세대의 지시는 다시 시작하지 않는다. | IC-12. "조건 미충족" 정보를 잃지 않는다. |

### 12.4. Phase 2 기본 동작

Phase 2에서 정하고 구현한 기본 동작이다. 권장안으로 넣었으며 사용자가 바꿀 수 있다(바꾸면 이 절과 검사를 고친다). 2026-11-28 사용자 결정: IC-17과 함께 그대로 수용. 전용 연결 방식은 만들지 않고 Phase 5 시작 때 Codex·Claude 관문을 다시 판정한다.

| # | 기본 동작 | 이유 |
| --- | --- | --- |
| 1 | 전달 능력이 `limited`인 서비스에는 사용자가 지금 보낸 즉시 지시(직접 지시·수동 중계)만 보낸다. 조건부·규칙·메인 계획·자율 전달은 `verified`에서만 보낸다. | 5.10절. 남은 경합 위험을 사용자가 보지 않는 자동 전달에 맡기지 않는다. |
| 2 | 짝 맞추기 코드는 15분 동안 한 번만 쓴다. 기한이 지나거나 기록이 어긋나면 버리고 다시 초대한다. | 오래된 코드로 다른 대화를 묶지 않는다. |
| 3 | Codex는 새 세션·재개·재시작 때마다 다시 짝을 맞춘다. wmux가 띄운 명령의 thread 인자를 대화 ID로 믿지 않는다. | 대화 ID는 CLI가 준 근거로만 받는다(6.2절). |
| 4 | 재시작은 idle에서 사용자 확인이 있을 때만 하고 SIGTERM만 보낸다. 10초 안에 끝나지 않으면 강제 종료하지 않는다. | 작업 중인 CLI와 사용자의 입력을 잃지 않는다. |
| 5 | 재개·재시작은 가능하면 원래 pane 자리에서, 아니면 원래 tmux session의 새 창에서 연다. | 사용자의 배치를 유지한다. |
| 6 | 새 세션의 CLI가 30초 안에 뜨지 않으면 실행 실패로 기록하고 pane은 사용자에게 남긴다. 다시 실행하지 않는다. | 6.3절. 중복 실행을 막는다. |
| 7 | 로그인이 `unknown`인 서비스(Antigravity)는 초대를 막지 않고 상태만 보여 준다. | 확인 명령이 없을 뿐 로그아웃이라는 근거가 없다. 전달은 능력 수준으로 따로 막힌다. |
| 8 | 작업 중단은 제공하지 않고 원래 CLI에서 Esc로 멈추도록 안내한다. | 5.10절. 실행 중 TUI에 키를 보내지 않는다(5.2절). |

### 12.5. Phase 3 기본 동작

Phase 3에서 정하고 구현한 기본 동작이다. 권장안으로 넣었으며 사용자가 바꿀 수 있다(바꾸면 이 절과 검사를 고친다).

| # | 기본 동작 | 이유 |
| --- | --- | --- |
| 1 | 보내기는 `Ctrl+G` 뒤 `s` 또는 `Ctrl+S`이고, Enter는 줄바꿈이다. F5와 한글 자판의 Ctrl+ㄴ도 계속 사용할 수 있다. | 현재 조작은 11.3절을 따르고 Phase 0에서 확인한 키를 유지한다. |
| 2 | 대상은 `!별칭`이 우선이고, 없으면 목록에서 고른 세션이다. 고른 뒤 가입 세대가 바뀌면 한 번 보내지 않고 알린다. | 재시작·재참여된 세션에 모르고 보내지 않는다. |
| 3 | "응답 후"·"완료 후"는 목록에서 고른 세션의 현재 작업을 기준으로 한다(`!B`로 대상만 따로 지정 가능). | 메인 에이전트 없이도 조건부 지시를 명시적으로 만든다. 전달은 `verified` 경로에서만 된다(IC-17). |
| 4 | 미리보기는 사용자가 열거나 새로 고칠 때만 읽는다. | 가입하지 않은 내용과 불필요한 화면을 읽지 않는다. |
| 5 | 복사는 tmux 로컬 버퍼와 macOS `pbcopy`에 쓰고 OSC 52는 쓰지 않는다. | Ghostty 실제 클립보드 확인(Phase 8) 전에는 확인된 경로만 쓴다. |
| 6 | 알림은 켬, tmux client 메시지 켬, macOS 알림 끔, 대상은 질문·권한·오류·응답 종료·결과 불명이다. | 원래 CLI에서 할 일이 생겼을 때 놓치지 않게 하되 시스템 알림은 사용자가 켠다. |
| 7 | `active-pane`이 없는 client는 다른 client에 영향이 없을 때 바로 이동하고, 다른 client가 같은 window를 볼 때만 보류한다. 3.8 미만에서는 그때 그 client에 켤지 묻는다. | 2026-11-28 사용자 결정 A+C(11.1절). 보통 붙은 client로도 이동을 쓸 수 있고, 다른 client의 입력 대상은 바꾸지 않는다. |
| 8 | 빈 view는 관제탑 화면이 떠 있으면 30초마다, 아니면 다음 팝업 때 정리한다. | 사용자 tmux에 hook을 설치하지 않는다(11.1절 결정). |
| 9 | 원래 pane 이동은 tmux 키로 하고, 관제 화면의 `Ctrl+G` 뒤 `w` 또는 F3 목록은 탑·대상 선택에 쓴다. | 화면 안에서는 키를 누른 client를 알 수 없다. |

### 12.6. Phase 4 기본 동작

Phase 4에서 정하고 구현한 기본 동작이다. 권장안으로 넣었으며 사용자가 바꿀 수 있다(바꾸면 이 절과 검사를 고친다).

| # | 기본 동작 | 이유 |
| --- | --- | --- |
| 1 | 메인의 계획은 제안일 뿐이고 사용자가 확인해야 등록한다. 자동 등록은 두지 않는다. | IC-10. 모델의 해석 오류가 바로 실행되지 않게 한다. |
| 2 | 확인한 메인 지시 중 "지금"은 `limited` 경로로도 보내고, 조건부는 `verified`에서만 보낸다. | 확인한 내용 그대로를 사용자가 지금 보낸 것과 같게 본다(IC-17). |
| 3 | 메인 실행은 관제탑마다 한 번에 하나, 2분 제한, 최근 대화 6쌍만 넘긴다. | 비용과 혼선을 줄이고, 멈춘 메인이 관제를 막지 않게 한다. |
| 4 | 메인에게 답변 원문·화면·파일을 넘기지 않는다. | 공유 OFF의 기본 경계(9절)와 비용. 완료 후 규칙의 자료는 데몬이 붙인다. |
| 5 | 도구를 한 번이라도 쓴 메인 응답은 버린다. | 모든 도구를 끈 실행이라는 계약(10.2절)을 지킨다. |
| 6 | Claude Code 메인 모델은 별칭(`sonnet`·`opus`·`haiku`)이나 입력한 ID를 받고 첫 실행 결과로 확인한다. 기본은 모델을 지정하지 않는 것이다. | 목록 명령이 없다. |
| 7 | 메인이 없는 관제탑의 `!` 없는 글은 목록에서 고른 세션으로 보낸다(Phase 3 동작). | 메인 없이도 지금처럼 쓸 수 있다. |
| 8 | 작업 완료는 사용자가 답변을 보고 확인한다(`y`·`--confirm`). 관측만으로 하는 완료 보고는 아직 하지 않는다. | 배경 작업이 없다는 근거를 서비스에서 확인하지 못했다(7절). |

### 12.7. Phase 5 기본 동작

Phase 5에서 정하고 구현한 기본 동작이다. 권장안으로 넣었으며 사용자가 바꿀 수 있다(바꾸면 이 절과 검사를 고친다).

| # | 기본 동작 | 이유 |
| --- | --- | --- |
| 1 | 공유 단위는 관제탑이고 기본은 OFF다. | 목록 레이어의 그룹 단위(DC-45)와 같고, 사용자가 켤 때만 에이전트가 서로를 본다. |
| 2 | 자율 대화의 왕복 한도는 5(두 세션 사이 메시지 10개)이고, 이르면 사용자가 다시 열 때까지 멈춘다. | RQ-38. 에이전트가 안내를 따라 스스로 답하는 것을 실측했다. |
| 3 | 자율 메시지는 `verified` 경로(지금은 Codex)로만 TUI에 넣고, 그 밖에는 에이전트가 `wmux inbox`로 받아 간다. | IC-17. 확인하지 못한 경로에 사용자가 보지 않는 입력을 넣지 않는다. |
| 4 | 일시정지 중에는 일시정지 뒤에 사용자가 보낸 것만 보내고, 그 전에 쌓인 것은 재개까지 기다린다. | RQ-37과 IC-14를 함께 지킨다. |
| 5 | 공유를 끄거나 세션을 제외하면 넘기지 않은 자율 메시지를 취소한다(사용자 지시는 지금처럼 보류). | 9절. 자율 메시지는 그때의 공유 판단에 묶여 있다. |
| 6 | `peers`는 별칭·서비스·상태·현재 작업 상태만 보인다. 요약을 밀어 보내지 않는다. | RQ-08의 "간략한 작업 인식". 에이전트가 필요할 때 묻는다. |
| 7 | Codex 보낸 세션은 명령이 물려받은 `CODEX_THREAD_ID`로 확인한다. | Codex 명령은 공유 daemon에서 돌아 계보로 알 수 없다. 같은 사용자 경계(9절)를 따른다. |

### 12.8. Phase 7 기본 동작

Phase 7(테스트 강화)에서 찾은 결함을 고치며 정한 동작이다. 권장안으로 넣었으며 사용자가 바꿀 수 있다.

| # | 기본 동작 | 이유 |
| --- | --- | --- |
| 1 | CLI의 기록 파일(Codex rollout, Claude transcript)은 줄 단위로 흘려 읽는다. 16MB를 넘는 한 줄은 내용을 읽지 않고 건너뛴다(Codex는 상태를 바꾸지 않는 Other). 참여 시점의 시작 위치는 파일 끝에서 마지막 완전한 줄을 찾아 정한다. | 한 번에 16MB까지만 읽던 판은 16MB가 넘는 rollout(개발 기기 131개 중 2개, 26·27MB)에서 참여 위치를 중간으로 잡아 옛 turn을 새 작업으로 다시 읽고, 상태를 옛 turn의 "작업 중"으로 보였다. |
| 2 | 기록 파일이 저장한 위치보다 짧아지면(교체·잘림) 그 세션의 상태를 "모름"으로 기록하고 새 끝부터 다시 본다. 새 파일의 내용을 새 작업으로 다시 읽지 않는다. | 위치가 다른 기록을 가리키게 된 뒤의 관측은 근거가 없다. "모름"은 새 idle을 볼 때까지 전달을 막는다. |
| 3 | 프로세스 시작 시각 조회(`ps`)가 답하지 않으면 그 프로세스를 "종료"로 보지 않는다. 관측은 다음 회차에 다시 보고, 재개는 `agent_state_unknown`으로 거절하고, 재시작은 계속 기다린다. | 일시적 실패 하나로 세션이 종료로 기록되면 같은 근거 ID 때문에 나중의 진짜 종료가 무시되고, 재개는 원래 CLI가 살아 있는데 같은 대화를 하나 더 열 수 있었다. |
| 4 | 데몬이 받는 요청 프레임은 8MB까지다. 넘으면 `frame_too_large`로 답하고 그 연결만 닫는다. | 같은 사용자의 고장 난 클라이언트 하나가 데몬 메모리를 다 쓰지 못하게 한다. |
| 5 | 전송의 DB 기록이 실패하면 데몬은 멈추고(fail-stop) 다음 시작의 복구가 그 시도를 provider 기록으로 정리한다. 확정(claim) 전 실패는 아무것도 보내지 않고 반쯤 남은 기록이 없다. | IC-09. 실패 주입 검사로 확인했다. `brew services`는 멈춘 데몬을 다시 띄운다. |
| 6 | 전송 담당자가 이번 회차에 보내지 않은 이유(대상 준비 안 됨, 일시정지, DC-47 화면 확인 등)를 데몬이 메모리에 두고 `wmux queue`와 관제탑 화면의 대기열에 "보내지 않은 이유"로 보인다(2초마다 갱신). 저장하지 않는다. | 그전에는 이유가 버려져 사용자가 지시가 왜 안 가는지 알 수 없었다. DC-47 보류는 사용자의 조치(다시 참여)가 필요하다. |
| 7 | 배포 실행 파일은 표준 라이브러리 취약점이 없는 Go 툴체인으로 빌드한다(`scripts/release.sh`의 `GOTOOLCHAIN`, 지금 go1.27.4). | 2026-11-29 `govulncheck`: go1.27.3의 `net/http`에 GO-2026-6859(HTTP/1 서버 충돌). wmux는 HTTP 서버를 띄우지 않아 닿는 경로는 없지만 go1.27.4로 고쳐진다. go1.27.4 기준 검사 결과는 취약점 없음. |

### 12.9. Phase 8 기본 동작

Phase 8의 자체 통합 시나리오에서 찾은 결함을 고치며 정한 동작이다.

| # | 기본 동작 | 이유 |
| --- | --- | --- |
| 1 | 참여한 세션을 처음 볼 때 CLI의 기록 파일(Claude transcript, Codex rollout)이 아직 없으면 "기록 없음" 표시를 남기고, 나중에 생긴 파일은 처음부터 읽는다. 파일이 이미 있으면 지금처럼 끝에서 시작한다(참여 전 기록은 새 작업이 아니다). | 첫 메시지 전에 밖에서 초대한 Claude 세션에서, 처음 생긴 transcript를 참여 시점으로 보고 끝에서 시작해 전달한 메시지와 답을 건너뛰었다(접수는 됐지만 답이 기록되지 않음). `session launch`로 띄운 Codex thread의 첫 turn도 같은 경로였다. |
| 2 | 화면이 들어가는 실측 근거는 홈 폴더를 `~`로 바꿔 쓴다. | 저장소가 공개다. |

### 12.10. 0.1.1 기본 동작 (DC-48)

| # | 기본 동작 | 이유 |
| --- | --- | --- |
| 1 | "지금 보내기": 대기열의 등록된(조건이 맞은) 지시를 사용자가 본 수정 번호로 확인하면 `confirmed_at`을 남기고 사건 `instruction.confirmed`를 기록한다. 관제탑 대기열의 `s`, `wmux queue --tower ID --now 지시ID`. 자율 메시지와 이미 넘긴 지시는 확인할 수 없다. | DC-48 (1). `limited`에서는 사용자가 지금 보낸 지시로 다룬다. 일시정지 중에 이미 쌓인 지시를 하나씩 보내는 데에도 쓴다. |
| 2 | 확인 요청: `limited` 대상의 맨 앞 지시가 사용자 규칙·메인 계획이고 그 경로 때문에 보류되면, 처음 한 번 `confirm_requested_at`과 사건 `instruction.confirm_needed`를 남긴다. 그 세션의 주의 수에 더하고 tmux 알림을 보낸다. | 조건이 맞은 순간을 사용자가 알아야 확인할 수 있다. 같은 지시로 알림을 되풀이하지 않는다. |
| 3 | `unknown`·`unsupported` 대상(Antigravity)에는 사용자 출처의 지시를 등록하지 않는다(`delivery_unavailable`). 메인 제안도 그런 대상의 단계를 담으면 통째로 거절한다. | 등록만 되고 나가지 않는 지시가 남지 않게 한다. |
| 4 | 관제탑 화면에서 그런 대상에 보내면 "복사하고 이동"을 묻는다. 승인하면 보낼 글(중계면 답변을 붙인 글)을 tmux 버퍼와 macOS 클립보드에 넣고, 이 화면을 보는 tmux 클라이언트에 사용자가 설치한 wmux 키(`prefix` + 키)를 `send-keys -K`로 눌러 목록을 연다. 목록은 그 세션을 미리 고른다(힌트 파일 `routes/select-<client_pid>`, 0600, 한 번 쓰면 지움). 이동은 사용자가 Enter를 눌러 지금과 같은 경로로 한다. 키가 없거나 tmux가 `-K`를 받지 않으면 복사만 하고 직접 이동하라고 안내한다. `wmux goto --tower ID --to 별칭`도 같은 일을 한다. | 이동을 키 큐 밖에서 실행하면 경로의 안전 검사(11.1절)가 성립하지 않는다. 사용자가 누를 키를 대신 눌러 같은 안전 경로를 쓴다. 입력은 사용자가 붙여 넣으므로 사용자 입력과 섞이지 않는다. |

### 12.11. 0.1.2 기본 동작 (DC-51)

| # | 기본 동작 | 이유 |
| --- | --- | --- |
| 1 | Antigravity는 `transcript.jsonl` 스트리밍·화면 흔적 유일 일치 자동 결합으로 관측(`limited`)하고, `wmux receive` 수신 대기가 있으면 양보하고 없으면 가드된 tmux bracketed paste + Enter로 사용자 직접 지시와 확인된 조건부 지시를 전달한다(`limited`). | 매번 `wmux receive`나 수동 복사 없이도 관제탑에서 바로 지시·답변 확인을 쓸 수 있게 하되, 자동 전달은 여전히 `verified`에만 한정한다. |
| 2 | Codex 초대는 `CWD`와 DC-47 화면 흔적이 미결합 rollout 하나와 유일하게 일치하면 자동 결합하고, 0개 또는 복수 일치 시 일회용 짝 맞추기 코드로 폴백한다. | 이미 대화 중인 Codex pane 초대 마찰을 줄이면서 다른 대화 오결합 위험을 막는다. |
| 3 | 초대된 세션의 별칭 변경(`session.rename`)은 불변 `session_id`를 유지한 채 `sessions.alias`만 갱신하고 이전 별칭을 즉시 해제한다. | 대기열·답변·멤버십을 끊지 않고 별칭을 정리할 수 있게 한다. |
| 4 | 활성 세션 제외 확인 창의 기본 동작(`Enter`/`y`/`d`)은 제외 후 목록 삭제이며, `e`로 제외 상태만 유지할 수 있다. | 실사용에서 제외된 잔여 항목을 두 번 지워야 하던 불편을 없앤다. |
| 5 | `tmux.Client.Plan`의 세션명 검증은 유니코드 문자·숫자·`_./+-`(`^[\p{L}\p{M}\p{N}_./+-]+$`)를 허용하고 공백·tmux 포맷/명령 메타문자는 거절한다. | 한글 tmux 세션명에서 `prefix + v` 자동 복귀와 이동이 막히던 결함을 해소하면서 네이티브 `if-shell -F` 안전성을 유지한다. |

## 13. 후속 기능의 경계

- worktree는 프로젝트 루트 선택 흐름에 결합한다. 경로·브랜치를 표시하고 변경 내용은 내장 diff 또는 외부 도구로 검토한다. 기존 체크아웃의 변경 이동·자동 정리는 별도 요구로 확정하지 않는다.
- 인계 묶음은 답변·파일 정보·브랜치·커밋·검증 기록·남은 일 중 선택한 자료만 고정한다. 없는 테스트 결과를 만들어 넣지 않는다.
- 합류 규칙은 여러 `task_run_id`를 참조하고 모든 성공 조건의 충족을 기다린다. 실패·취소는 자동 성공으로 취급하지 않는다.
- 템플릿은 대상·프로젝트 등 변수와 작업·규칙 정의를 보관한다. 저장된 별칭을 현재 대상과 다시 결합한 후 실행한다.
- 메인 교체는 관제 자료와 provider 대화를 분리한 구조를 활용한다. 이전 대화 전체의 호환을 가정하지 않고 넘길 요약·맥락 범위를 표시한다.

## 14. 설치·업데이트·운영

독립 제품안에서는 wmux 실행 파일과 선택적 tmux 호출 설정을 배포한다. tmux·서비스 CLI는 진단 가능한 외부 의존성이다. brew 배포는 tap과 버전 배포물을 필요로 한다. 2026-11-29 IC-13 결정: formula는 GitHub Release의 빌드한 실행 파일(arm64·x86_64)을 SHA-256으로 확인해 설치한다. 처음에는 이 저장소의 `Formula/wmux.rb`를 tap으로 썼다(`brew tap superlucky84/wmux <URL>`). 2026-11-29 사용자 결정(같은 날 바꿈): formula는 사용자의 기존 공개 tap `superlucky84/homebrew-tap`(portwatch cask와 같은 저장소)의 `Formula/wmux.rb`에 둔다. 짧은 이름으로 설치한다(`brew install superlucky84/tap/wmux`). 배포 파일은 이 저장소의 Release에 둔다. 새 버전은 `v*` 태그를 푸시하면 GitHub Actions(`.github/workflows/release.yml`)가 검사·빌드·Release·tap 갱신까지 한다. wmux 저장소의 `Formula/`는 지웠다(두 곳의 formula가 어긋나지 않게). [Homebrew tap 문서](https://docs.brew.sh/How-to-Create-and-Maintain-a-Tap).

설치·설정은 기존 서비스 설정과 사용자 tmux 설정을 보존한다. 변경이 필요한 항목과 복원 방법을 setup에서 보여주고 wmux 소유 항목만 관리한다. 제거가 원래 AI 세션 종료나 사용자 대화 삭제로 이어지지 않게 한다.

업데이트는 brew 경로로 수행한다. 실행 중 daemon과 새 클라이언트의 프로토콜·DB 버전을 비교하고, 호환되지 않으면 신규 자동 전송을 멈춘 뒤 상태를 저장한다. 진행 중 전송의 접수 여부를 확인하고 DB 백업·마이그레이션·연결 재확인 후 일시정지 상태로 연다. 구버전 클라이언트가 신버전 DB를 임의로 수정하지 못하게 한다.

실행 중인 worker CLI를 업데이트 때문에 재시작하지 않는다. 업데이트 후 설정·별칭·예약·기록이 유지되는지는 배포 통합 검증의 필수 항목이다. Phase 6은 배포물을 만드는 스크립트와 formula를 준비했다. 2026-11-29 사용자가 권장안(DC-47 반영 뒤 공개)을 받아들여 `v0.1.0`을 GitHub 사전 공개(pre-release)로 냈고 `Formula/wmux.rb`를 커밋했다. 사용자 Homebrew 설치는 Phase 8의 M-20이다(14.1절).

### 14.1. Phase 6 배포·업데이트 계약

2026-11-29 Phase 6 진입 때 권장안으로 정한 계약이다(IC-13, DC-28). 사용자가 바꿀 수 있다(바꾸면 이 절과 검사를 고친다).

- 버전: 의미 있는 버전 `MAJOR.MINOR.PATCH`이고 첫 공개는 `0.1.0`이다(1.0은 Phase 8의 첫 대체 판정 뒤). 실행 파일에 버전·커밋·빌드 날짜를 넣고 `wmux version`이 지원 환경(macOS, tmux 3.4 이상, 선택적 Codex·Claude Code·Antigravity CLI)과 함께 보인다. 버전을 넣지 않고 빌드하면 `dev`와 Go가 기록한 커밋을 보인다.
- 배포물: `scripts/release.sh VERSION`이 CGo 없이 darwin arm64·amd64 실행 파일을 빌드하고 `wmux_VERSION_darwin_ARCH.tar.gz`(실행 파일·LICENSE·README)와 `checksums.txt`(SHA-256)를 `dist/`에 만든다. 같은 스크립트가 `Formula/wmux.rb`를 그 SHA-256으로 다시 쓴다. 태그와 GitHub Release 생성(`gh release create`)은 사용자가 정한 때만 한다.
- Formula: tap 저장소 `superlucky84/homebrew-tap`의 `Formula/wmux.rb`. 칩에 맞는 Release 파일을 SHA-256으로 확인해 설치하고 `tmux`에 의존한다. `brew services`용 `service` 항목으로 `wmux daemon run`을 launchd에서 돌린다(설치만으로는 시작하지 않는다). 설치 뒤 안내(caveats)에는 `wmux setup`, `wmux keys install`, `brew services start wmux`를 적는다. 검사(`test do`)는 `wmux version --short`이다. formula는 Release 파일의 SHA-256을 담으므로 `scripts/release.sh`가 배포물과 함께 `dist/VERSION/wmux.rb`로 만들고, Release 워크플로가 tap에 커밋한다(없는 파일을 가리키는 formula를 올리지 않는다).
- 배포 자동화: `v*` 태그 푸시 → GitHub Actions(macOS 15 실행기): go1.27.4 설치, tmux 설치, `go vet`·`go test -race`, `scripts/release.sh`, 배포물 확인(버전·go1.27.4·칩), artifact, 이 저장소의 Release(0.x는 사전 공개), tap의 `Formula/wmux.rb` 커밋(`TAP_TOKEN` 시크릿, 같은 tap에 portwatch 배포가 동시에 올리면 최신을 받아 다시 올림). 수동 실행은 공개하지 않는 리허설이다.
- launchd의 짧은 PATH: `brew services`는 PATH를 Homebrew bin과 시스템 경로로 둔다. 데몬은 시작할 때 `/opt/homebrew/bin`, `/usr/local/bin`, `~/.local/bin`(Antigravity `agy`), `~/bin` 중 있는 폴더와 `WMUX_EXTRA_PATH`를 PATH 뒤에 붙여 tmux와 에이전트 CLI를 찾는다. 앞의 순서는 바꾸지 않는다.
- 설치 경로: `brew install superlucky84/tap/wmux`(tap은 자동). 업데이트는 `brew upgrade wmux` 뒤 `brew services restart wmux`.
- 업데이트 중 데몬과 클라이언트: 연결 첫 단계(hello)에서 데몬이 자기 버전을 알린다. 프로토콜이 같고 버전만 다르면 클라이언트는 경고하고 데몬 재시작을 안내한다. 프로토콜이 다르면 지금처럼 거절한다. 실행 중인 작업 CLI는 업데이트 때문에 재시작하지 않는다.
- DB: 새 migration을 적용하기 전에 기존 DB를 `backups/wmux-v이전스키마-시각.sqlite`(0600)로 일관되게 복사한다(`VACUUM INTO`). 바이너리보다 새 DB는 지금처럼 열지 않는다. 데몬이 다시 시작하면 모든 관제탑이 일시정지로 열리고(IC-14) 진행 중이던 전송은 결과 불명으로 남는다.
- 제거: `wmux keys remove`, `brew services stop wmux`, `brew uninstall wmux` 순서다. 상태 폴더(관제탑·세션·기록·초안)는 지우지 않고 경로를 안내한다. 원래 AI 세션과 대화는 건드리지 않는다.
- 인증값: formula·배포물·로그·DB·상태 파일에 인증값이 없다. 검사로 상태 폴더 전체에 가짜 인증값이 남지 않는 것을 확인한다.
- 데몬 상태의 메인 항목: 메인 에이전트는 관제탑마다 고르므로(Phase 4) `daemon status`는 `메인: 관제탑별`을 보인다(Phase 1의 `unavailable` 문구를 바꿈).

## 15. 다음 검증과 미결 사항

Phase 0은 스택·한글 입력과 각 서비스의 기존 세션 결합, 안전한 메시지 전달, 작업 완료 결합을 실증한다. 세 도구 중 하나라도 기존 대화를 보존하면서 요구한 자동 전달을 충족하지 못하면 그 사실과 가능한 대안을 문서화하고, 범위를 변경하기 전에 사용자와 논의한다.

IC-01은 현재 구현의 기본안으로 선택했고, IC-02는 사용자가 확인했다. IC-15는 2026-11-28 Phase 0 판정으로 확정했고(5.9절), 서비스별 기존 TUI 자동 전달은 같은 날 Phase 2에서 다시 판정했다(5.10절: Codex·Claude `limited`, Antigravity `unknown`, `verified` 없음). IC-03은 같은 날 조건부 확정했다. IC-13은 2026-11-29 공개 저장소·Homebrew 경로로 정했다. UI 조작·공유 그룹 단위·자료 보존·확장 규칙의 상세 정책도 요구사항의 열린 DC 항목에 연결해 유지한다.

Phase 4 뒤 남은 검증: Claude cron 발화·복구(메인 조건부 규칙과의 관계 포함)와 관측만으로 하는 완료 보고의 근거. Phase 2 뒤 남은 검증: Codex 승인·입력 대기 중의 queue 동작(답변 단계는 같은 날 재실행으로 확인), Claude의 도구·권한·cron 조합, Antigravity의 대화 ID·로컬 전달 경로(CLI가 제공할 때). 앞의 두 서비스는 Phase 5 시작 때 다시 판정한다. 실제 사용자 pane에서의 참여·재시작 사용감은 Phase 8에서 사용자가 확인한다.

## 16. 이슈 #1 — 완료 후 지시와 답변 첨부

2026-12-14 구현 기준. [요구사항](REQUIREMENTS.md) DC-52~DC-55의 결정을 반영한다. 구현 전 기준은 v0.1.7이다.

### 16.1. 대기열에서 작업 확인과 이동 (RQ-48, M-38)

`resolvePlan`은 제안 시점의 최신 작업을 고르고 `ConfirmProposal`은 그 ID를 등록한다. `fireConditions`는 같은 작업 ID와 조건을 가진 지시만 깨운다. 답변 탭의 `y`는 선택한 답변의 작업에 적용된다. 따라서 A의 두 번째 작업을 완료해도 첫 작업에 건 지시는 대기한다.

- `loadInstruction`과 snapshot에 등록 시각, 기준 작업·세션, 같은 가입 세대의 최신 작업과 비교한 결과, 대기 사유를 포함한다. 대상별로 `queue_position`, 동률이면 `created_at`, `instruction_id` 순이다. 전송 후보는 이 중 전송 자격이 있는 지시에서 고른다.
- 예시 화면은 “A · 이전 작업 · 완료 확인 대기”와 “B · 조건 충족 · 지금 보내기(s) 필요”를 구분한다. 작업 ID로 해당 답변을 열어 최근 목록 밖에서도 기존 확인 경로를 사용한다. 답변이 없으면 확인할 수 없는 이유를 표시한다.
- 이동 전 원래 작업과 새 작업을 보여 준다. 서버에서 관제탑, 지시 수정 번호, 기존 작업 ID, 사용자가 본 새 작업 ID와 현재 최신 작업, 활성 가입 세대를 한 트랜잭션에서 대조한다. `waiting_condition`인 `after_task_completion`만 허용한다. 취소·실패한 새 작업이나 화면 변경은 거절하고 갱신한다.
- 이미 완료된 새 작업이면 해당 답변 첨부와 조건 충족까지 원자적으로 처리한다. 그 외에는 새 작업의 완료를 기다린다. 수정 번호를 올리고 이전·새 ID를 사건으로 남긴다. 순번·등록 시각·대상은 유지한다. 먼저 완료된 기존 지시를 다시 옮기거나 전송하지 않는다.

- 대기열에서 `o`로 해당 작업의 최신 저장 답변을 열고 `y`로 그 답변을 확정한다. `b`로 최신 작업과 현재 기준을 비교하고 Enter로 옮긴다. 화면을 연 이후 지시 수정 번호나 작업·답변이 달라지면 다시 선택한다.
- 대기열 표시 보강(이슈 #1 잔여 범위, 2026-12-19): TUI 대기열과 `wmux queue`가 정렬 기준(`정렬: 대상별 순번(#)순 · 동률은 등록 시각, ID순`)과 항목별 순번(`#N`)·등록 시각을 함께 표시하고, TUI 선택 항목에는 전체 등록 일시·경과 시간·조건 메타 줄을 추가로 보여 준다.

### 16.2. 자동 완료 판정 (RQ-49, M-39 · 2026-12-19 opt-in 추정 완료 반영)

DC-54에 따라 12절 결정 8의 수동 확인을 유지하고, 관제탑별 opt-in 설정(migration `0014_tower_options.sql`, 기본 꺼짐)으로 유휴 지속 기반 추정 자동 완료(`AutoCompleteReady`)를 제공한다. 기존·신규 관제탑 모두 기본값은 꺼짐이며, 켤 때 기록한 `auto_complete_enabled_at` 이전에 캡처된 대기 작업은 소급 처리하지 않는다.

1. `SetAutoComplete(enabled, afterSec)`(RPC `automation.auto_complete`, TUI `/auto-complete [on [초]|off]`, CLI `wmux automation auto-complete on|off [--after N] --tower ID`)로 관제탑별 유휴 대기 시간(기본 30초, 5~3600초)을 설정한다. 자동화 일시정지 중에는 실행하지 않는다.
2. 데몬 주기마다 `AutoCompleteReady`가 단일 트랜잭션에서 ① 활성 멤버십의 최신 작업이 `completion_pending`인지, ② 최신 답변이 `auto_complete_enabled_at` 이후 캡처됐는지, ③ 최신 관측이 답변 이후(`seq > reply.observation_seq`)·같은 입력 세대(`generation`)의 `idle`이며 현재 데몬 실행 이후(`observed_at >= daemonStartedAt`)인지, ④ 답변 이후 비-idle(`working`·`waiting_*`·`error`·`disconnected` 등) 관측이 한 번도 없었는지, ⑤ 현재 데몬 실행 내 연속 post-reply 유휴 시간이 `auto_complete_after_sec` 이상인지 모두 검증한다.
3. 네이티브 배경 작업 종료 증명(IC-21)이 아직 서비스별로 미실증이므로, 이 경로는 `task_runs.completion_estimated = 1`과 `task.completed` 사건의 `auto_completed: true, estimated: true`를 함께 기록하고 활동 로그에 `작업 완료 · 자동 완료(추정 · 유휴 N초)`로 명시적으로 구분 표시한다. 수동 확인(`Complete(BasisUserConfirmation)`)과 경합해도 한 번만 완료되며 사용자 읽음(`seen_reply_id`)은 바꾸지 않는다.
4. 완료 후에도 대상의 전송 자격(IC-17, `limited`의 `s` 확인 요건)과 일시정지 정책을 그대로 적용한다.

- [ ] IC-21. 서비스별 배경 작업 유무를 구별하는 신호와 지원 버전은 후속 실측 전까지 미정이다. 실측 전까지 opt-in 자동 완료는 `completion_estimated = 1`("자동 완료(추정)")로만 기록하며, 기본값은 꺼짐으로 유지한다. M-39.

### 16.2.1. 메인 에이전트 답변 읽기 권한 (opt-in, 이슈 #1 잔여 범위, 2026-12-19)

12.6절 결정 #4(기본 답변 원문 비노출)를 기본값(`main_read_replies = 0`)으로 유지하되, 사용자가 관제탑별로 명시적으로 켠 경우(`SetMainReadReplies`, RPC `main.read_replies`, TUI `/main-read [on|off]`, CLI `wmux main-read on|off --tower ID`)에 한해 `planner.Request`에 활성 멤버 세션의 최신 답변 스냅샷(`latest_reply`, `latest_reply_truncated`)을 제한된 크기(세션당 최대 2,000바이트 UTF-8 안전 절단, 관제탑 합계 16,000바이트 상한)로 포함한다. 제외된 세션(`Epoch == 0`), 화면 캡처, 로컬 파일, 비공개 인계/자율 메시지 원문은 여전히 노출하지 않으며, 프롬프트는 `latest_reply`를 신뢰할 수 없는 데이터로 취급하도록 지시한다.

### 16.3. 여러 답변 첨부 (RQ-50, M-40)

- 제안 예시로 `{"type":"send","target":"문서","when":"now","body":"조사를 종합해 줘","attach":["조사A","조사B","조사C"]}`를 사용한다(관련 필드만 표시). planner 스키마와 지시문, `PlanAction`, `ResolvedAction`을 함께 변경한다. 번호는 기존 규칙대로 별칭으로 해석한다. 기존 저장 제안의 필드 누락은 빈 배열로 읽는다.
- 첫 구현은 즉시 보내기에만 첨부를 허용한다. 메인은 별칭만 고른다. 서버는 출처별 현재 가입 세대의 최근 저장 답변을 찾고, 제안에 세션·세대·작업·답변 ID를 고정한다. 사용자에게 출처, 답변 시각과 미리보기, 대상을 보여 준다. 답변을 모델 입력이나 사건 본문에 복제하지 않는다.
- 승인 시 출처·대상과 답변을 재검증한다. 출처 중복, 답변 누락·교체, 권한 변경, 전송 크기 초과 시 전체 등록을 중단한다. 목록 순서대로 지시와 답변 참조를 함께 저장한다. 전송 시 출처별 경계를 표시하고 승인한 원문만 결합한다. 승인 뒤 새 답변이 와도 대체하지 않는다.
- 기존 단일 `material_reply_id`와 조건부 전달을 보존한다. migration 0013은 기존 지시의 `attachment_count`를 0으로 두고 `instruction_attachments`에 새 첨부의 순서, 별칭과 답변 ID를 저장한다. 복구 시에도 같은 참조와 순서를 사용하며 자료가 사라지면 보류한다. 12절의 메인 원문 접근 제한과 IC-17을 유지한다.

- 첨부는 인계가 없는 즉시 지시 한 건에 출처별로 한 번씩 지정한다. 저장 시 잘린 자료는 거절한다. 첫 구현의 전송 본문 한도는 구분선 포함 64 KiB로 둔다. 제안 미리보기에는 출처별 앞 120자와 시각을 표시한다. 승인한 첨부 지시는 취소 후 재등록으로 변경한다.

### 16.4. 명시적 인계 (DC-55, RQ-51, M-41)

Phase 8H1에서 구현했다. 16.1절의 기준 작업 이동과 16.3절의 첨부는 각각 8I와 8K에서 구현했다.

- 공유가 켜지고 자동화가 실행 중인 관제탑에서 즉시 지시의 `handoffs` 배열에 후속 별칭과 작업을 순서대로 넣는다. 전체 작업은 기존 계획 한도 5개 이내다. 승인 화면에 전 단계를 표시하고 별칭과 가입 세대를 다시 대조한다.
- 최초 지시와 이후 지시에 남은 단계와 지시 ID를 연결한다. 담당자는 `wmux handoff --for 지시ID '결과'`로 한 단계만 진행한다. 별도 계획 없이 `wmux handoff 별칭 '결과와 다음 요청'`도 가능하다. 마지막 담당자는 `wmux report --for 지시ID '결과'`로 관제탑에 보고한다.
- 수신한 지시의 담당자와 가입 세대를 검사한다. 이전 지시와 다음 지시 연결, 자율 메시지 등록, 기존 대화 한도 차감을 함께 커밋한다. 같은 지시의 두 번째 인계나 보고를 거부한다. 다음 단계의 대상이 바뀌면 중단한다. 공유 해제와 일시정지 정책, 제한된 서비스의 inbox 수신을 유지한다.
- 인계와 보고는 작업 완료 상태나 기존 조건부 지시를 변경하지 않는다. 후속 단계의 결과를 메인 모델에 보내지 않는다. 지시별로 인계 대기·다음 지시·최종 보고를 보존한다. 대기 중인 담당자에게 사용자가 재요청할 수 있다. 응답 종료나 idle만으로 인계하지 않는다.

저장과 복구. migration 0012의 `instructions.handoff`가 NULL이면 기존 지시다. 인계 지시는 남은 단계와 수신자 세대, 인계한 다음 지시 ID 또는 최종 보고를 JSON으로 저장한다. `accepted` 또는 `started`에서 한 번만 인계·보고를 허용한다. 원래 지시와 경로가 어긋나지 않도록 본문 수정은 막고 전송 전 취소와 재등록을 지원한다. 사용자의 `h`는 원래 지시 ID를 담은 별도 확인 요청을 만든다. 기존 지시 ID 없이 별칭으로 직접 인계하면 매번 새 지시로 취급한다. 에이전트가 입력하는 각 결과는 8 KiB 이내다.

구조화 입출력(이슈 #2 1단계, 2026-12-19). `tell`·`handoff`·`report`는 위치 인자 외에 `--stdin`과 `--body-file <경로>`를 지원해 여러 줄 마크다운·코드 블록을 셸 이스케이프 없이 전달한다(입력 방식은 상호 배타적이며 최대 8 KiB 검증). `peers`·`inbox`·`tell`·`handoff`·`report`는 모두 `--json`을 지원하며, 성공 시 `{"ok": true, ...}`(빈 목록은 `[]`), 실패 시 `{"ok": false, "code": "...", "reason": "...", "pending_ids": [...], "suggested_action": "..."}`를 stdout에 출력하고 종료 코드 1로 끝낸다. `pending_ids`에는 `accepted`·`started` 상태의 대기 지시만 포함하며 `delivery_unknown` 지시는 제외해 16.5절의 `agent-ack` 수신 증명 불변식을 보존한다.

인계 누락 감지·1키 승격·읽기 전용 스냅샷·대기 주체 통일(이슈 #2 2단계, 2026-12-19):
- **인계 누락 자동 감지(`internal/controller/snapshot.go`, `instructions.go`)**: `AwaitingHandoff()` 상태인 지시의 대상 세션이 활성 세대에서 `idle`로 돌아왔고 턴이 시작됐거나(`state == 'started'`) 지시 갱신 시각보다 뒤에 새 답변이 캡처된 경우(`LastReplyAt > UpdatedAt`) `MissedHandoff`를 표시하고 `SessionSummary.PendingHandoffIDs`·`MissedHandoffIDs`·`Attention`에 반영한다(전달 직후 턴 시작 전 유휴 상태에서는 오탐하지 않음). `SessionSummary.IdleSince`는 현재 연속 `idle` 구간의 최초 `observed_at`으로 계산한다.
- **마지막 답변 1키 인계·보고 승격(`PromoteHandoff`, `instruction.promote_handoff`, TUI 대기열 `p`)**: 운영자가 대기열에서 `p`를 누르면 대상 세션의 활성 세대에서 해당 지시 등록 이후 캡처된 최신 답변(`captured_at >= CreatedAt`)을 가져와 8 KiB(`MaxPlanBody`) 이내로 UTF-8 안전 절단 후 다음 담당자 인계 또는 최종 보고로 즉시 승격하며, 이벤트 본문에 `promoted_reply_id`를 기록해 활동 로그에 `(마지막 답변 승격)`으로 표시한다.
- **대기 주체 한 줄 통일(`controller.AttributeWait`, `internal/controller/wait_attribution.go`)**: 모든 대기·차단·인계 대기 항목을 `Owner`(`human`·`agent`·`system`)와 한 줄 설명(`사용자 확인 필요: …` / `에이전트 X 대기: …` / `⚠ 에이전트 X 인계 누락 의심: …`)으로 표준화해 TUI 대기열, `wmux queue` CLI, 메인 에이전트 스냅샷이 동일한 진단을 공유한다.
- **메인 에이전트 Read-only Tower Snapshot(`internal/planner/planner.go`, `internal/daemon/main.go`)**: 메인 에이전트 입력에 답변 원문·보고 본문은 계속 제외(결정 #4 유지, opt-in은 이슈 #1 범위)하면서 `sharing_enabled`, `automation_paused`, `paused_reason`, 세션별 `idle_since`·`last_reply_at`·`has_unread_reply`·`attention`·`active_warnings`·`pending_handoff_ids`·`missed_handoff_ids`·`blocked_queue_reasons`, 지시별 `awaiting_handoff`·`missed_handoff`·`wait_owner`·`wait_reason`을 제공해 막힌 원인을 정확히 진단할 수 있게 한다.

### 16.5. 작업 중 인계 전달 (DC-56, RQ-51, M-41)

진행 중인 작업에 후속 담당을 붙이는 요청("1번 작업 끝나면 2번에게 리뷰")은 관제탑의 완료 추정에 맡기지 않는다. 작업 중인 에이전트에게 인계 경로를 바로 알리고, 그 에이전트가 자기 작업을 마친 뒤 `wmux handoff --for`로 다음 담당자에게 직접 넘긴다.

- 메인 지시문: 공유가 켜져 있으면 "그 세션에 지금 보내기 + `handoffs`"로 계획한다. 공유가 꺼져 있거나 사용자가 저장된 답변 전달을 명시하면 기존 `after_response`/`after_completion`을 쓴다. 2026-12-14 Claude·Codex 메인으로 두 경우를 확인했다(도구 사용 0회).
- 대상: 사용자가 승인한 인계 경로(`Handoff.Approved`, 제안 확인과 그 경로의 `--for` 인계에서만 설정)의 즉시 단계. 일반 지시·조건부 지시·자율 메시지는 기존처럼 idle에서만 보낸다. 승인 표시가 없는 기존 저장 인계도 같다.
- 전송 담당자: 최신 관측이 `working`이고(질문·권한 대기 아님) 마지막 접수 뒤의 관측이면, 어댑터가 `providers.BusyReadyChecker`를 구현할 때 `WhileBusy`로 보낸다. 대상당 하나씩 보내는 규칙과 일시정지, 결과 불명 재전송 금지는 그대로다.
- 서비스별 근거(2026-12-14 실측, 자체 tmux):
  - Claude 2.1.332: `priority: next` 피어 메시지는 진행 중 응답을 끊지 않고 다음 턴이 된다. 다만 접수 기록(`origin.msg_id`)은 그 턴이 시작될 때 쓰이므로, 쓰기 직후에는 `delivery_unknown`(사유 `providers.HeldReason`)으로 두고 관측기가 같은 msg_id의 사용자 기록을 보면 접수로 확정해 작업에 연결한다(`SettleLateReceipt`, 재시작 복구와 같은 정확한 ID 일치 기준). 질문·권한 대기 중에는 보내지 않는다(Phase 0의 흡수 근거 유지).
  - Codex 0.177.4: 작업 중 `thread/queue/add`는 native 큐에 남아 현재 턴 뒤에 실행된다(Phase 2 근거 포함). 긴 출력이 DC-47 화면 흔적을 밀어내도, 작업 중에는 TUI가 `/new`·`/resume`을 거부하므로 그 스레드가 작업 중이고 화면에 `esc to interrupt`가 보이면 같은 대화로 본다.
  - Antigravity 1.5.30: 작업 중 붙여넣은 입력은 TUI 큐("alt+m to send immediately")에 들어가 현재 턴 뒤에 실행된다. 화면의 권한·신뢰 확인 문구와 질문 대기, 취소 중 상태에서는 보내지 않는다.
- 보관과 만료: 보관 중(`HeldReason`)인 인계는 알림과 세션 주의 수에서 빼고, 대기열에 "작업 후 처리 대기"로, 활동 로그에 "작업 중에 전달함, 지금 작업이 끝나면 처리"로 표시한다. 보관 중에는 대기열의 `n`(안 받음)을 막아 재시도로 두 번 보내지 않게 한다. 대상이 작업도 질문·권한 대기도 아닌 상태로 `HeldGrace`(30초)를 넘기거나 관제에서 빠지면 `ExpireHeld`가 사유를 `HeldExpiredReason`으로 바꾸고 `dispatch.held_expired`를 남긴다. 그 뒤로는 일반 결과 불명(알림·주의 수·금색 표시, 사용자 결정)이다. 결과 불명인 동안 대상의 다른 전달은 기존 규칙대로 막힌다.
- 접수 근거: 관측기가 같은 msg_id의 사용자 기록을 보면 접수로 확정한다(`SettleLateReceipt`, 보관 건이 아닌 결과 불명에도 같은 ID 일치 기준으로 적용). 또한 받은 에이전트가 그 지시 ID로 `wmux handoff --for`·`wmux report --for`를 실행하면 지시 본문을 받은 증거이므로 그 지시의 결과 불명 시도를 `agent-ack:지시ID`로 확정한 뒤 진행한다(`Advance`). 사용자가 이미 정한 결과는 바꾸지 않는다.
- 도구 턴(2026-12-14 실측, Claude 2.1.332): 셸 도구를 실행하는 턴에서는 보관 메시지가 다음 턴이 되지 않고 도구 호출 사이에 현재 턴으로 흡수됐다. 지시문이 "지금 작업을 마치면"으로 시작해 모델은 남은 도구 호출을 마친 뒤 인계했고, 접수는 `agent-ack`로 확정됐다. 지시문은 계속 현재 작업을 먼저 끝내라고 명시해야 한다.
- Antigravity 추가 조건(리뷰 반영): 작업 중 전달은 대화 ID가 결합되고 대화 상태를 읽을 수 있을 때만 한다. 화면에 이미 대기 메시지("send immediately", "edit queued messages")가 있으면 작업 중이든 아니든 붙여넣지 않는다(한 번에 하나, 다음 사용자 입력이 한 지시에만 연결). 작업 중에는 아래쪽 입력줄(`>`)이 비어 있을 때만 붙여넣고, 찾지 못하거나 글이 있으면 idle을 기다린다. 기본이 아닌 에이전트 모드가 빈 입력줄에 띄우는 안내 문구(1.5.30 실측: "Auto mode: … (shift+tab to cycle)", "Plan mode: …", "Accept-edits mode: …")는 빈 입력줄로 본다. 그 밖의 안내 문구는 글로 본다. 2026-12-15 사용자 보고: Antigravity가 Auto 모드를 기본으로 바꾼 뒤 이 안내 문구를 작성 중인 글로 읽어 인계가 `not_sent`로 끝났다.
- 경로 선택: idle 대상이면 작업 중 전달 확인(`ReadyWhileBusy`)도 통과할 때만 작업 중 전달 경로로 보내고, 통과하지 못하면 일반 전달 경로로 보낸다. 일반 확인만 통과한 대상을 더 엄격한 작업 중 경로로 보내면 붙여넣기 직전 화면 확인에서 거절되어 기다리지 않고 `not_sent`가 되기 때문이다. 질문 창 고유 문구는 확인하지 못해 대화 기록의 질문 대기와 대화 상태 조회에 의존한다.
- Codex 화면 완화는 맨 아래 비어 있지 않은 네 줄(상태줄)의 `esc to interrupt`만 본다. CLI가 재시작된 pane은 화면을 읽기 전의 프로세스 대조에서 걸린다.
- 검증: `internal/controller/midturn_test.go`, 라이브 `cmd/wmux/live_handoff_test.go`(Claude A→B 인계와 보고까지), `live_handoff_codex_test.go`(큐 등록 뒤 A의 턴이 73초 더 진행), `live_handoff_agy_test.go`. 도구 실행 중이거나 백그라운드 작업이 있는 턴, 여러 인계가 겹치는 경우는 실측하지 않았다.

2026-12-22(DC-61): 누락 경고를 인계(`⚠ 인계 누락? → B`)와 보고(`⚠ 보고 누락?`)로 나누고, 담당자가 사용자에게 묻고 멈춘 경우는 `? 응답 대기`로 낮춘다. `p`는 미리보기 확인 뒤 승격하고, 승격된 최종 보고는 담당자 보고가 한 번 대체한다([인계·보고 대기 표시](handoff-wait/DESIGN.md)).

### 16.6. Codex 승인 대기 표시와 인계 명령 규칙 (DC-58, M-43)

2026-12-15 사용자 보고: Codex가 `wmux handoff`를 샌드박스 밖에서 실행하려고 3분 넘게 승인을 기다리는 동안 관제 화면에는 "작업 중"으로만 보였다.

- 실측(Codex 0.177.4, 격리 `CODEX_HOME`):
  - 샌드박스 안의 `wmux daemon status`는 데몬 소켓 연결이 `operation not permitted`로 막혔다. Codex는 `sandbox_permissions: "require_escalated"`로 다시 호출하며 승인 창을 띄웠다.
  - 승인 창이 떠 있는 동안 rollout의 마지막 줄은 그 호출이고 결과 줄은 없다. 승인·거절 뒤에 결과가 붙는다.
  - 승인 창 문구: "Would you like to run the following command?"(파일 수정이면 "... make the following edits?"), 번호 선택지, "Press enter to confirm or esc to cancel".
  - `rules/*.rules`에 `prefix_rule(pattern=["wmux", "daemon", "status"], decision="allow")`가 있으면 같은 명령이 처음부터 샌드박스 밖에서 실행되어 승인 창이 뜨지 않았다.
- 표시: 최신 관측이 working인 Codex 세션은 매 관측마다 화면 아래 16줄에서 질문 줄과 확인 줄을 함께 찾는다. 둘 다 있으면 같은 작업의 `waiting_permission`을 기록하고 기존 알림("권한 대기 · 원래 CLI에서 확인해 주세요")이 나간다. 화면 기준으로 기록한 대기에서 승인 창이 사라지면 working으로 되돌린다. rollout의 턴 시작·종료는 같은 관측 회차에 먼저 기록되므로 화면보다 우선한다. idle 세션의 화면은 읽지 않는다. MCP 도구 승인 등 측정하지 않은 다른 문구는 아직 "작업 중"으로 보인다.
- 규칙 안내: `wmux setup`이 Codex `rules/*.rules`(읽기 전용, `CODEX_HOME` 반영)에서 `wmux handoff`·`wmux report`의 allow 규칙을 찾고, 없으면 `codex rules missing`과 함께 `<CODEX_HOME>/rules/wmux.rules`에 넣을 줄을 보여 준다. 사용자 CLI 설정 파일은 바꾸지 않는다는 원칙(RELEASING)을 따른다. Codex 승인 창의 "don't ask again for commands that start with …"를 고르면 Codex가 같은 규칙을 저장한다.

## 17. 이슈 #7 — 관제 가시성·작업 흐름 확장

2026-12-19 구현 기준. 사용자 설정 파일(`~/.tmux.conf` 등)을 건드리지 않는 읽기 전용 가시성과 단축 이동·내보내기 흐름을 추가한다.

- **tmux 상태바 위젯 (`wmux status [--tmux] [--tower ID] [--json]`, `cmd/wmux/status.go`)**: 데몬 `tower.list`를 짧은 타임아웃(연결 1.5초·조회 2초)으로 읽기 전용 조회해 전체 또는 지정 관제탑의 작업 중(`◉`)·주의(`▲`)·미확인 응답(`★`)·대기(`●`) 수를 집계한다. `--tmux`는 `wmux ◉2 ▲1 ★3` 형식의 1줄 문자열을 출력하며, 데몬이 꺼져 있거나 활성 세션이 없으면 오류 없이 빈 출력(종료 코드 0)을 돌려줘 상태바가 깨지지 않는다. `--json`은 데몬 중지 시 `{"running": false, ...}`를 반환한다.
- **주의 세션 우선 점프 (`controller.PickAttentionSession`, `wmux jump --attention`, TUI `/attention`·`A`)**: 활성 세션(`Epoch > 0`)을 `waiting_permission`(1) → `waiting_input`(2) → `error`(3) → `missed_handoff`(4) → `attention > 0`(5) → `unread`(6, 유휴·미페어링) 순으로 우선순위를 매기고 동률은 관제탑 및 `SessionSort` 표시 순서를 따른다. CLI는 기존 `tui.JumpTo`(1-step) 또는 `--pick` 시 `tui.GoTo` 경로를 그대로 쓰며, TUI는 해당 세션을 선택·상세 패널 펼침(인계/주의는 대기열 탭, 그 외는 답변 탭)과 `unread` 읽음 처리를 수행한다.
- **git 브랜치·워크트리 표시 (`internal/gitinfo`, `internal/daemon/daemon.go`, `internal/tui/render.go`, `cmd/wmux/control.go`)**: 서브프로세스 없이 `project_root`에서 상위 최대 32단계까지 `.git`을 탐색해 `.git/HEAD`와 linked worktree(`.git` 파일의 `gitdir:` + `commondir` 또는 `/.git/worktrees/`)를 직접 판독한다(`O_NONBLOCK` + 일반 파일 검증으로 FIFO/장치 블로킹 차단, detached HEAD는 `@<7자 SHA>`, 제어 문자 제거). 데몬은 경로별 5초 TTL 인메모리 캐시(최대 256개)로 `snapshot`·`tower.list` 응답의 `SessionSummary.GitBranch`·`GitWorktree`를 채우며 DB 스키마 변경은 없다. TUI 세션 카드·상세 헤더(`⎇ <branch>` / `(wt)`)와 `wmux tower list`(`git:<branch>`)에 표시한다.
- **마크다운 내보내기 (`internal/tui/export.go`, TUI `/export [reply|report|log] [파일]`, CLI `wmux export`)**: 선택한 답변(`reply`), 최신 최종 보고(`report`), 활동 로그(`log`, 내부 `session.tmux_updated` 제외)를 마크다운으로 직렬화해 클립보드(`tui.Copier`), stdout, 또는 파일로 내보낸다. 파일 저장(`WriteExportFile`)은 `~`·상대 경로를 해석하고 `os.Lstat`·`syscall.O_NOFOLLOW`·`f.Stat()`로 심볼릭 링크·디렉터리·비정규 파일(FIFO 등)을 거절한 뒤 `f.Chmod(0o600)`으로 기존 파일 덮어쓰기 시에도 `0600` 권한을 강제해 기록한다.

## 18. 이슈 #12 — 재부팅·초기 설치 자동화 (자동 키 복구 및 opt-in 영구 설정)

2026-12-19 구현 기준. 기본적으로 사용자 설정 파일(`~/.tmux.conf`, `~/.codex/rules/*.rules`)을 무단 수정하지 않는 원칙을 유지하면서, 재부팅·초기 설치 후 반복 수동 명령(`wmux setup`, `wmux keys install`)의 마찰을 없앤다.

- **데몬·TUI 자동 키 바인딩 복구 (`internal/tmux/keys.go`, `internal/store/settings.go`, `internal/daemon/daemon.go`, `cmd/wmux/ui.go`)**: `settings.json`의 `keys` 항목(`Key`, `AutoBind` 기본 `true`)을 기준으로, `wmux daemon run`(`AutoBindBin` 설정 시 10초 주기)과 `wmux ui` 실행 시 현재/기본 tmux 서버에서 `EnsureAutoPopupKey`를 호출한다. 대상 키가 비어 있고(또는 `AllowStaleRefresh` 조건에서 기존 wmux 바이너리가 디스크에서 삭제된 경우) 사용자 tmux 설정 파일과 충돌이 없을 때만 `tmux-keys.conf`를 생성(`0600`)·`source-file`한다. 다른 명령의 바인딩이나 사용자 설정 파일의 키는 절대 덮어쓰지 않으며, `WMUX_HOME`이 사용자 지정 경로일 때는 기본 전역 tmux 서버를 건드리지 않는다. `wmux keys remove`는 `auto_bind: false`를 저장해 이후 자동 복구를 중단한다.
- **opt-in 영구 설정 (`wmux keys install --persist`, `wmux setup --apply-codex-rules`)**:
  - `wmux keys install --persist`는 `tmux.PersistConfigLine`으로 `~/.tmux.conf`(또는 `~/.config/tmux/tmux.conf`, 테스트 시 `WMUX_TMUX_CONFIG_FILES`)에 공백 경로를 안전하게 감싼 `source-file -q '<경로>' # wmux-popup` 1줄을 멱등하게 추가·갱신한다(심볼릭 링크·비정규 파일은 거절해 dotfiles 보호). `wmux keys remove`는 해당 마커 줄도 함께 정리한다. 수동 안내 문구도 동일한 `tmux.SourceLine`을 사용해 공백 경로 문제를 해소했다.
  - `wmux setup --apply-codex-rules`는 누락된 Codex `wmux handoff`·`wmux report` allow 규칙만 `<CODEX_HOME>/rules/wmux.rules`에 `O_NOFOLLOW`·`0600`으로 안전하게 추가한다. 기본 `wmux setup`은 기존과 동일하게 읽기 전용이다.

## 19. 이슈 #8 — `wmux setup` Claude Code 승인 없는 인계 설정(`permissions.allow`) 점검·가이드

2026-12-19 구현 기준. Claude Code 세션에서 `wmux handoff`·`wmux report` 실행 시 반복되는 Bash 권한 승인 마찰을 줄이기 위해 `wmux setup`에 읽기 전용 점검과 복사 가능한 스니펫 안내를 추가한다.

- **읽기 전용 설정 점검 (`cmd/wmux/setup.go` `claudeRulesCheck`)**: `claude` CLI가 설치된 경우 `$CLAUDE_CONFIG_DIR`(미설정 시 `~/.claude`)의 `settings.json`과 `settings.local.json`을 `O_NONBLOCK`·일반 파일 검증(1 MiB 상한)으로 읽기 전용 조회한다. Claude Code의 평가 순서(`permissions.deny` → `permissions.ask` → `permissions.allow`)에 따라 `allow`는 리터럴 공백을 보존해 엄격히 판정하고(`Bash`, `Bash(*)`, `Bash(wmux:*)`, `Bash(wmux *)`, `Bash(wmux handoff:*)`, `Bash(wmux handoff *)` 등), `deny`·`ask`는 광범위 글롭(`Bash(wmux*)`, `Bash(wmux handoff*)`) 및 하위 플래그 규칙(`Bash(wmux handoff --for *)`)까지 보수적으로 차단/확인 대상으로 감지한다.
- **출력 및 `--json` 계약**: `claude rules` 항목(`ok` 또는 `missing`)을 일반 출력과 `wmux setup --json`에 함께 포함한다. 누락 또는 차단 시 Claude 설정 파일은 직접 수정하지 않고, 필요한 경우에만 `permissions.allow`에 붙여 넣을 JSON 스니펫(`Bash(wmux handoff:*)`, `Bash(wmux report:*)`)·선택적 공유 명령(`peers`·`inbox`·`tell`) 및 `permissions.deny`/`permissions.ask` 해소 안내를 출력한다.

## 20. 이슈 #2 3단계 — `wmux mcp` stdio MCP 서버, Linux `systemd` 데몬, 다국어(`en`/`ko`)

2026-12-19 구현 기준. 셸 기반 인계 마찰의 근본 해소(`wmux mcp`), 원격 Linux `tmux` 환경 지원(`systemd` + 클립보드/알림 호환), 글로벌 접근성(`WMUX_LANG` 및 `README.en.md`)을 추가한다.

- **경량 stdio MCP 서버 (`internal/mcp/server.go`, `cmd/wmux/mcp.go`)**: 외부 의존성 없이 JSON-RPC 2.0(줄바꿈 구분, 최대 2 MiB 프레임)으로 `initialize`·`notifications/initialized`·`ping`·`tools/list`·`tools/call`을 처리한다. 6개 도구(`wmux_peers`, `wmux_inbox`, `wmux_tell`, `wmux_handoff`, `wmux_report`, `wmux_receive`)를 기존 데몬 RPC(`agent.*`)와 동일한 `agentEnv()`(Codex는 호출마다 `_meta.threadId`를 `CODEX_THREAD_ID`로 더함, `mcpEnv`)·`buildAgentErrorPayload` 오류 계약(`isError: true`, `{ok:false, code, reason, pending_ids, suggested_action}`)으로 연결한다. `wmux_handoff`·`wmux_report`는 자유 본문 `body` 외에 구조화 필드(`summary`, `files`, `verified`, `risks`)를 지원하며 알 수 없는 인자는 `DisallowUnknownFields`로 엄격 거절한다. `wmux mcp config`는 Claude Code·Codex·Antigravity용 등록 스니펫만 읽기 전용으로 출력한다.
- **Linux `systemd` 사용자 서비스 & 플랫폼 호환 (`cmd/wmux/systemd.go`, `internal/tui/input.go`, `internal/daemon/notify.go`, `cmd/wmux/version.go`)**: `wmux daemon service print|install|remove [--enable]`으로 `$XDG_CONFIG_HOME/systemd/user/wmux.service`(기본 `~/.config/systemd/user/wmux.service`)를 `# wmux-systemd` 마커·`UMask=0077`·`0600` 원자적 쓰기로 관리한다(심볼릭 링크·사용자 수동 유닛 덮어쓰기/삭제 거절). Linux에서는 클립보드 `wl-copy`/`xclip`/`xsel`과 데스크톱 알림 `notify-send`를 자동 폴백 지원하며, `GOOS=linux GOARCH=amd64 go build ./...` 크로스 빌드를 유지한다.
- **다국어 (`internal/i18n/i18n.go`) & 영문 문서 (`README.en.md`)**: `WMUX_LANG=en|ko`(기본 `ko`로 기존 동작·테스트 100% 보존)로 CLI 도움말·버전·상태 요약·에이전트 복구 안내·`daemon service`·`mcp config` 출력을 전환하고, 영문 안내서 `README.en.md`와 상호 링크를 제공한다.

## 21. 이슈 #9 — 워크플로우·인계 체인·세션 세트 프리셋(템플릿)

2026-12-19 구현 기준. 13절(후속 기능의 경계 — 템플릿)에 따라 반복되는 세션 구성과 다단계 인계 체인을 선언적 JSON 프리셋으로 저장·실행하며, 모든 실행은 기존 사람 승인 관문을 그대로 거친다.

- **프리셋 스키마·저장·탐색 (`internal/templates/templates.go`)**: 전역 `<home>/templates/<name>.json`(원자적 `0600`, `O_NOFOLLOW`·비정규 파일 거절), 프로젝트별 `.wmux/templates/<name>.json`(읽기 전용), 내장 스타터(`impl-review-docs`, `impl-review`)를 `project > global > builtin` 우선순위로 로드한다. 이름(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`), 변수명, `DisallowUnknownFields`, 단방향 1-pass `{{var}}` 치환(치환된 값 재확장 금지), 역할(`role`)·별칭(`target`) 단일 매칭을 엄격 검증한다.
- **사람 승인 관문 보존 (`internal/daemon/template.go`, `cmd/wmux/template.go`, `internal/tui/template.go`)**:
  - 워크플로우·인계 체인(`actions`)은 `template.propose`가 `templates.BuildPlan`으로 `controller.Plan`을 조립한 뒤 기존 `Service.Propose`를 호출해 `Proposal`을 생성한다(즉시 등록·전송하지 않음). TUI(`/run <이름> [변수=값...]`)에서는 `overlayProposal`이 열려 항목별 선택·수정 후 승인하고, CLI(`wmux template run`)에서는 `wmux proposal confirm`으로 승인한다.
  - 세션 세트(`sessions`)는 `template.launch_sessions`의 `dry_run: true` 미리보기를 먼저 거치며, CLI는 `--yes` 플래그, TUI는 확인 모달(`Enter`/`y`)로 사용자 승인 뒤에만 미참여 세션을 실행하고 `role` 태그를 자동 부여한다.
