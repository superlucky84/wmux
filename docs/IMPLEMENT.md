# wmux 구현 계획

- 상태: Phase 0 진행 중. 실행 가능한 진단·프로토콜·UI 실증 코드를 작성하며, 후속 제품 구현 단계는 미착수다. 실제 검증 결과와 미실행 항목을 구분해 기록한다.
- 갱신: 2026-11-06
- 기준 문서: [요구사항](REQUIREMENTS.md), [설계](DESIGN.md), [수동 검증](MANUAL_TEST_CHECKLIST.md)
- 스택과 서비스별 연동 가능성은 Phase 0의 검증 항목이다. 이후 후보 코드 경로는 선정 결과에 따라 갱신한다.

## 진행 규칙

- 단계 진입 시 실제 변경 전 Git 상태를 기록하고, 종료 시 해당 단계가 바꾼 파일을 Git 근거로 `Files:` 블록에 기록한다. 현재 계획 단계에는 `Files:` 블록을 만들지 않는다.
- 계약 변경은 요구사항·설계에 먼저 반영하고 관련 검증 ID를 갱신한다.
- 테스트 결과는 명령·환경·결과·관측 근거를 기록한다. 미실행과 통과를 구분한다.
- CLI 도움말·문서 확인은 기존 대화 연결이나 전달 성공의 증거가 아니다.
- 실제 검증은 별도 테스트용 프로젝트·세션에서 수행한다. 기존 사용 세션을 임의로 초대·중단하거나 설정을 덮어쓰지 않는다.
- 단계 완료 후 리뷰 여부와 다음 단계 진행은 사용자 의사에 따른다. 이 계획의 작성은 구현 또는 외부 배포를 시작했다는 의미가 아니다.

## Phase 0 — 기술·UX·기존 세션 연동 실증: 진행 중

Refs: RQ-02, RQ-03, RQ-12, RQ-13, RQ-14, RQ-21, RQ-22, RQ-23, RQ-26, RQ-36, RQ-43, RQ-44, IC-01, IC-02, IC-03, IC-15, IC-16, DC-44, DC-45, DC-46, M-01, M-02, M-04, M-07, M-13, M-18, M-30, M-31, M-33, M-34, RQ-34, IC-09, M-10

진입 조건: 네 문서의 초안과 제품 우선순위를 확인하고, IC-01·IC-02의 사용자 선호를 반영한다. 코드 작업을 기록할 정상 Git 환경을 확보한다. 사용자의 구현 계속 요청에 따라 독립 제품·기존 CLI 인증 우선안을 작업 가정으로 유지한다.

후보 범위: `docs/evidence/phase0/`, 임시 실증 코드. 실제 채택할 소스 구조는 이 단계에서 정한다.

착수 기록: 2026-11-04 사용자가 구현 진행을 요청했다. 사용자가 일반 터미널에서 Go와 Git을 준비했고 Go 1.27.3 darwin/arm64와 `main` 초기화를 확인했다. 최초 Git 상태는 커밋이 없는 저장소의 `docs/` 미추적 상태다. 루트 Go 모듈은 표준 라이브러리 기반 진단 도구, `spikes/tui/`는 Bubble Tea 후보 실증용 별도 모듈로 분리한다. 에이전트 쉘의 Go 모듈 프록시 호스트 조회는 실패했으며 의존성 준비와 실제 테스트 결과를 구분해 기록한다.

2026-11-05 재개 기록: 사용자가 `doc-driven-designer-v1`으로 계속 진행하도록 요청했다. 시작 HEAD는 `90eaaa2`이며 `git status --short --branch`에서 `main...origin/main`, 변경 파일 없음으로 확인했다. Antigravity 공식 manifest의 macOS ARM64 바이너리를 프로젝트 캐시에 내려받아 SHA512를 검증하고, 버전·도움말·모델 호출 없는 인증/연결 전제부터 확인한다. 로그인·workspace 신뢰가 필요하면 해당 지점과 독립적으로 가능한 Claude 관측 실증을 구분한다. Phase 0 종료 후 멈추는 사용자 요청을 유지한다.

추가 재개 기록: 사용자가 계속 진행하며 인증에 필요한 도움을 물었다. 시작 HEAD는 동일한 `90eaaa2`, 이전 턴의 35개 변경/미추적 파일을 보존한다. 현재 계정 모델 실행은 확인돼 추가 로그인 전제가 아니라 동일 TUI의 로컬 RPC 결합 문제로 다룬다. 설치 바이너리의 discovery metadata 경로를 확인하고 자체 fixture PID·시작 시각·포트·파일 소유권이 일치하는 경우에만 로컬 CSRF를 메모리에서 사용한다. Codex 오류는 모델 입력 전에 동일 실행 구성의 무입력 초기화로 원인을 좁힌다.

저장 후 재개: 사용자가 2026-11-05 계속 진행하도록 요청했다. 시작 HEAD는 `67dce12654a71917f72cf6d388654270d2f7aece`, `main...origin/main`이며 작업 트리는 clean이다. 기존 미검증 항목 중 Claude의 자체 loopback TUI API 오류와 파일 신호로 제어하는 배경 완료 후 재개부터 검증한다. Antigravity는 공식 Remote Control이 역방향 터널·웹 대시보드와 동일 TUI를 동기화함을 확인하되 로컬 연결 대안으로 승인 없이 활성화하지 않는다.

추가 발견: Antigravity TUI의 hook 자식에는 로컬 연결 필드가 없었지만 run_command의 자체 명령 자식에는 주소·CSRF·agentapi가 제공됐다. 명령의 실제 cwd·부모 PID·대화 ID·리스너 소유권을 대조해 같은 TUI의 대화를 HTTP 200으로 조회했다. 다음은 이 정보의 메모리 전용 bridge에서 메시지 1회·한글 초안 보존/원문 제출을 확인하는 실증이며 기존 TUI 전달의 합격은 아직 아니다.

저장 후보 검증 계획: `spikes/store/`의 별도 Go 모듈에서 고정한 modernc.org/sqlite와 합성 임시 DB만 사용한다. CGo 비활성 실행·트랜잭션/제약·WAL snapshot·commit 후 프로세스 종료 복구를 확인한다. 제품 저장 계층·스키마·migration이나 재전송 담당자를 구현하는 Phase 1과 구분한다.

다음 재개: 사용자의 계속 진행 요청으로 HEAD `67dce12`와 기존 45개 변경/미추적 파일을 보존하고 시작했다. 합성 pane·두 PTY client·별도 tmux 서버에서 popup의 선택/취소·호출 client 한정 이동·입력 위치 보존·대상 재시작 거절을 검증한다. Antigravity는 기존 idle 전달을 반복하는 대신 작업 중 전달의 원래 응답/후속 응답·초안 보존을 확인한다. 모든 변경은 Phase 0 실증 범위다.

이전 작업의 시작 상태(90eaaa2 저장 전): HEAD 3a655e8, 이전 턴의 문서·목록 데모·Codex 입력 보강·증거 16개 파일이 미커밋 상태다. 기존 변경을 유지하면서 공유 실증과 관측 클라이언트 범위 검사만 추가한다.

- [x] 설치 버전·CLI 인터페이스·실제 테스트 환경과 지원 기능 표를 기록한다. 미실증 기능을 확인된 것으로 표시하지 않는다.
- [ ] Go 도구와 TUI 후보의 한글 입력·붙여넣기·스크롤·포커스·좁은 pane 동작을 비교 검증한다.
- [ ] 합성 관제탑별 소속 세션 목록 레이어의 열기·접기·검색·선택 의도·취소를 실증한다(RQ-44, IC-16). 데모에서는 실제 관제탑·pane·전송 대상을 바꾸지 않는다. 전역 tmux 바인딩과 실제 이동의 합격은 별도다.
  - [x] F3/--picker 데모, 그룹별 소속·검색·접기·선택 미리보기·빈 탑·대상 소실·초안과 포커스 보존·좁은 화면 자동 검사, 80×24 PTY에서 세션 선택 미리보기와 정상 종료를 확인했다. 실제 입력기·제품 라우팅은 남았다.
  - [x] spikes/tmux의 별도 3.5a 서버·같은 window의 두 PTY client에서 실제 팝업·호출 client 한정 세션 이동/탑 복귀와 물리 입력 대상을 확인했다. 취소/왕복/리사이즈의 한글 초안·커서 보존, 같은 pane ID/새 PID 거절·active-pane 부재 차단·caller 연결 종료의 무전환을 통과했다. switch-client -c는 공통 pane을 바꿔 실패했으며 원래 키 대기열의 source-file/select-pane으로 보강했다. 전역 제품 키·다른 tmux 버전/window/session·실제 소속/가입 세대는 별도다.
- [ ] Codex의 기존 thread 결합·대기열·이벤트와 메인 실행 후보를 검증한다. 초기 실행은 사용 한도로 차단됐고, 집 PC에서 입력 보강 후 격리 대기열 실증을 통과했다. 공유 daemon의 기존 pane 대응·메인 구조화 명령은 남았다.
  - 2026-11-04 집 PC 재실행: 사용 한도는 회복했지만 첫 turn이 저장되지 않았다. 빠른 합성 키 입력이 TUI에 실제 제출됐는지 확인하도록 실증 입력을 bracketed paste와 composer 표시 확인으로 보강한다. 화면 원문·계정 정보는 증거에 저장하지 않는다.
  - [x] 보강 후 격리 서버에서 결합·초안 보존·초안 원문 제출·대기열 clientId/답변 결합·진행 중 turn 이후 순서 검증 통과. 모델 호출 5회, thread 보관 완료. 공유 daemon의 기존 세션·pane 대응은 남았다.
  - [x] `probe codex-shared`에서 기존 daemon을 유지한 채 같은 cwd의 테스트 TUI 두 개를 pane ID·PID·시작 시각과 명시적 대화 ID로 결합한다. 확인한 fixture thread만 RPC·이벤트·승인 응답 범위에 넣고, 대기열의 정확한 대상과 다른 fixture의 무변경을 확인한다. /status의 단일 Session 필드와 원본 turn·cwd 대조로 통과했다. 모델 호출 3회, 테스트 thread 2개 보관, 공유 daemon 유지. 임의 사용자 pane의 자동 결합은 미구현이다.

이전 작업의 시작 상태(90eaaa2 저장 전): HEAD 3a655e8, 이전 턴의 문서·목록 데모·Codex 입력 보강·증거 16개 파일이 미커밋 상태다. 기존 변경을 유지하면서 공유 실증과 관측 클라이언트 범위 검사만 추가한다.
- [ ] Claude의 기존 대화 식별·hooks 적용 시점·관측·안전한 전달·메인 스트림을 검증한다.
  - [x] 모델 호출 없이 격리 TUI fixture의 명시적 session ID·pane PID와 해당 PID의 Claude registry만 대조해 peerProtocol 소켓 제공 여부를 확인한다. 신뢰·로그인 차단은 별도로 기록하고 키 파일·기존 사용자 대화는 읽지 않는다.
  - [x] 2026-11-05 사용자 승인 후 테스트 폴더만 Claude에서 신뢰했다. 터미널 fixture의 registry PID/sessionId/cwd와 peerProtocol 1·소켓·idle을 모델 0회로 확인했다.
  - [x] Python 표준 라이브러리 기반 `spikes/claude/probe.py`에서 직접 입력 → idle·답변 → 미제출 한글 초안 → 로컬 peer 소켓 전달 → transcript의 입력·답변·idle·초안 비병합을 확인한다. 키는 메모리에서만 쓰고 전송 후 불명 상태를 자동 재시도하지 않는다.
  - [x] `--extended`에서 origin.msg_id·송신 PID·native user UUID 접수 결합과 parentUuid/end_turn 답변 결합을 모델 5회로 확인했다. 한글 초안 원문 제출과 native busy 중 전달 후 별도 turn(4→5)의 응답 순서를 통과했다. 누락·중복·다른 세션·깨진 parent 연결의 자동 검사 4개도 통과했다. hooks·권한·질문·실패 조합은 남았다.
  - [x] `hooks_probe.py`로 SessionStart·UserPromptSubmit·Stop과 원본 입력 UUID/답변 ID를 2개 입력으로 대조했다. `--settings` 파일 수정은 실행 중 반영되지 않았고, 프로젝트 설정 watcher는 ConfigChange 후 변경 hook을 적용했다(추가 모델 0회).
  - [x] 권한 대기와 질문은 모두 native `waiting`이며 tool 이름·이벤트를 함께 봐야 한다. 권한 Esc 취소에는 오류 tool_result와 Stop 부재가 남았다. Read 실패에는 PostToolUseFailure 뒤 Stop/end_turn이 발생했다. 각 fixture 입력 1개이며 오류 결과를 업무 성공으로 승격하지 않는다.
  - [x] 실패 fixture에서 user형 tool_result를 새 사용자 지시로 오인하는 답변 결합 결함을 수정했다. 실제 기록 재생과 7개 Python 검사로 검증했다. 다른 입력·알 수 없는 도구 ID·혼합 메시지는 건너뛰지 않는다.
  - [ ] cron·일반 논리적 업무 완료와 권한 대기 중 peer 전달의 조합은 남았다. 질문 대기 중 전달의 별도 turn 보장은 아래 제한 판정을 따른다.
  - [x] 배경 fixture 입력 1개에서 Stop/end_turn 뒤에도 shell task가 running임을 확인했다. 즉시 transcript 조회의 경합을 보강하고 기존 기록 재생으로 native backgroundTaskId·입력·답변·Stop을 결합했다. TUI와 자체 child를 정리했으며 모델 재호출은 하지 않았다.
  - [x] 자체 loopback HTTP 400·더미 key의 print fixture에서 Stop/StopFailure 없이 native result의 subtype=success/is_error=true·종료 코드 1을 확인했다. 실계정/실제 모델 추론 0이며 headless 실패 판정만 검증했다.
  - [x] 자체 loopback HTTP 400의 TUI에서 native isApiErrorMessage/apiErrorStatus=400·원본 입력/첨부 parent 연결·StopFailure의 답변 해시·idle을 확인했다. Stop은 없고 실제 계정/모델 추론은 0이다.
  - [x] 파일 신호로 자체 배경 작업을 종료한 뒤 completed task ID·자동 알림 입력 UUID·후속 답변/Stop·배경 목록 0을 확인했다. 수동 입력 1개와 자동 후속 turn 1개를 구분한다.
  - [x] 일반 native hooks 구성의 peerProtocol 1을 모델 0회로 사전 확인했다. 질문 waiting 중 next 메시지 1개는 질문을 유지했지만 해소 뒤 queued_command 첨부로 흡수됐고 독립 peer user/답변이 없었다. 기존 기록 재생으로 msg_id·native delivery ID·흡수 이유·원래 질문 답변/Stop을 대조했다. 해당 상태는 자동 전달 자격이 없다.
  - [ ] cron·권한 대기 중 peer 전달·일반 업무 완료 전체와 상태 경합에서의 안전한 보류/복구는 남았다.
- [ ] Antigravity의 기존 대화 결합·종료·백그라운드 작업·안전한 전달·메인 스트림을 검증한다.
  - [x] 공식 manifest의 1.5.0 macOS ARM64 archive와 추출 바이너리를 SHA512로 대조해 `.cache/antigravity/agy`에 준비했다. 버전·도움말·모델 6개·빈 stream-json 초기화·`/usage`를 모델 0회로 확인했다. native install·shell 설정 변경은 하지 않았다.
  - [x] strict headless에서 `gemini-3.8-flash-low`의 고정 JSON 계획을 1개 입력으로 확인했다. 모델 목록 조회만으로 로그인 준비를 확정하지 않는다.
  - [x] 사용자 승인 후 정확한 테스트 폴더만 TUI에서 신뢰했다. 자체 PID의 리스너 2개를 확인했지만 일반 TUI의 인증값 없는 RPC는 401이었다. 자체 CSRF를 넣은 별도 서버의 빈 registry는 조회됐으나 실제 TUI 입력 경로는 확인하지 못했다. 이 준비·차단 확인은 모델 0회·전달 0회다.
  - [ ] 임의 사용자 TUI의 참여 UX·일반 업무 완료/백그라운드/권한/질문/실패와 상태 경합은 남았다. 아래의 같은 TUI 전달·순서 실증과 구분하며 내부 flag의 별도 서버를 기존 TUI 결합 성공으로 처리하지 않는다.
  - [x] 자체 프로젝트 hook의 SessionStart·PreInvocation 차단·Stop을 같은 대화 ID/부모 PID로 결합했다(모델 0회). run_command 자식에는 로컬 주소/CSRF/agentapi가 있었고, 자체 TUI 소유 포트에서 그 대화의 GetCascadeTrajectory HTTP 200을 확인했다. hook 자식의 필드 부재와 구분한다.
  - [x] 메모리 전용 bridge에서 native helper의 도움말/prefix를 대조하고 메시지 1회·한글 초안 보존/비병합·원문 Enter 제출을 입력 3개로 확인했다. 같은 대화의 step 0→3, 4→5(system message), 6→7과 idle을 결합했다. worker/TUI 정리·hooks 원복 완료. 임의 pane 참여·상태 조합·구조화 dispatch ID/idempotency는 남았다.
  - [x] --during-work의 입력 4개에서 전송 직전 RUNNING·원래 숫자 1~400 전체 답변 step 4→5·별도 system message 답변 6→7·한글 초안 원문 8→9를 확인했다. bootstrap에서 응답/수정본 중복으로 중단한 입력 1개는 자체 종료 DB/descriptor 재생으로 원인을 확인했다. 답변 결합은 plannerResponse.response로 고정했고 상태가 바뀌면 전송 전 차단한다. 두 실행의 worker/TUI 정리·hooks 복원도 확인했다.
- [ ] 원래 CLI에서 입력 중인 상태와 관제 지시가 겹칠 때 원문과 대화 맥락이 보존되는지 확인한다.
- [ ] 완료·응답 종료·질문·권한 요청·실패를 구분하고 마지막 답변을 원본 작업에 결합할 수 있는지 검증한다.
- [ ] 구조화된 메인 명령 반환과 provider별 모델 선택·인증 경로를 검증한다. 서비스별 로그인 상태 확인 명령의 로그인·미로그인 출력과 종료 코드, Antigravity의 간접 확인 가능 여부를 모델 호출 없이 확인한다(설계 10.1절).
  - [x] `spikes/planner/`의 고정 가상 ID/실행/조건 JSON Schema에서 Claude·Antigravity 각 1개 입력이 계획 검증·일반 도구 실행 0으로 통과했다. Codex는 2개 입력 모두 계획 반환은 통과했으나 native error item이 있어 전체 경로는 미검증이다. 두 번째 입력에서 오류 이벤트를 도구로 잘못 집계한 진단 코드를 수정했고 추가 모델 재호출은 하지 않았다.
  - [x] 추가 Codex 진단 입력 1개로 native error가 비활성화한 code_mode_host의 고정 제한 알림임을 확인했다. 정확한 알림 해시·실제 비활성 구성·도구 사용 0·유효한 계획을 재생해 현재 구성의 계획 반환을 통과로 판정했다. 다른 native 오류·구성은 계속 차단한다.
  - [x] `spikes/auth/`로 실제 호스트의 Codex·Claude 로그인(종료 코드 0)과 격리된 미로그인(종료 코드 1)을 모델 0회로 확인했다. 실제 logout·인증 파일 읽기·CODEX_HOME 변경은 하지 않았다. 제한된 sandbox의 자격 접근 실패와 호스트 계정 상태를 구분한다.
  - [ ] 실제 등록 ID·사용자 위임·모호한 지시·모델 선택 UI와 적대적 도구 제한, 로그인/미로그인 전 조합은 남았다.

현재 구현·검증:

- `cmd/wmux/`, `internal/probe/`: 버전·도움말 기반 doctor, 메타데이터 전용 Codex JSONL 초기화·모델 목록 진단, 임시 tmux 소켓과 합성 입력 fixture.
- `internal/probe/ws.go`, `liverpc.go`, `isotmux.go`, `codexlive.go`: Unix socket WebSocket 최소 클라이언트, 허용 목록·서버 요청 거절 방식의 관측 RPC, 공용 격리 tmux 헬퍼, `probe codex-live` 실시간 실증. 공유 daemon에는 연결하지 않고 매 실행 격리 app-server를 띄운다. 모델 호출 전 사용 한도를 확인하고 `--allow-model-calls` 없이 실행하지 않는다.
- Codex 실시간 실증은 초기 폴더 신뢰·사용 한도 차단을 확인했고, 집 PC에서도 별도 승인 후 해당 테스트 경로만 신뢰 설정에 추가했다. bracketed paste·composer 표시 확인 후 격리 TUI thread·대기열·초안·답변·순서 검증을 모델 호출 5회로 통과했다.
- `spikes/tui/`: 데모 세션·대화·여러 줄 입력·상태 갱신·포커스·기록 이동·크기 변경을 실증하는 별도 모듈. 실제 에이전트 전송 기능은 없다.
- 루트·TUI 두 모듈의 빌드, `go test -race`, `go vet` 통과(2026-11-04 WebSocket·관측 RPC·입력창 판정 테스트 추가 후 재확인). TUI는 한글·영문 300줄의 붙여넣기 후 추가 줄바꿈, 갱신·리사이즈·포커스 전환 시 초안 보존, 기록 위치와 화면 크기를 검사했다.
- PTY에 한글·영문 두 줄을 붙여넣고 상태 갱신 뒤 보존, Ctrl+C 정상 종료를 확인했다. 실제 macOS 입력기 조합·사용자 tmux 내 UI 검증은 남았다.
- Codex stdio 메타데이터와 raw tmux 입력 충돌, 격리 서버에서의 같은 TUI thread·전달·초안 보존은 확인했다. 공유 daemon의 기존 pane 대응·논리적 업무 완료 전체·메인 구조화 명령은 미실증이다.
- 세부 명령·출처·지원 표: [Phase 0 실증 기록](evidence/phase0/RESULTS.md).

기준 검증: 합성 이벤트만으로 추측하지 않고 테스트 세션에서 식별·전달·원래 입력·완료 근거를 관측한다. 사용한 입력과 기대 결과를 반복 가능한 형태로 기록한다. 실사용 대화·인증값은 증거 파일에 넣지 않는다.

종료 조건: IC-03을 확정하거나 대체 후보를 기록하고, 세 서비스별 지원·미지원·불명 기능과 자동 전송 자격을 제시한다. raw tmux 입력만으로 입력 충돌을 보장할 수 없는 경우 성공으로 처리하지 않는다. 필수 요구를 충족할 경로가 없으면 대안과 영향을 정리하고 해당 연동을 전제로 한 구현에 진입하지 않는다.

## Phase 1 — 관제 실행부·저장·통신 계약: 미착수

Refs: RQ-01, RQ-04, RQ-05, RQ-06, RQ-07, RQ-14, RQ-34, RQ-35, RQ-36, IC-04, IC-05, IC-06, IC-07, IC-09, IC-14, M-07, M-10, M-11, M-12, M-18, M-23, M-24, RQ-44, IC-16, DC-45, DC-46, M-34

진입 조건: Phase 0에서 스택·식별·자동 전송 계약을 정했다.

후보 범위: `cmd/wmux/`, `internal/controller/`, `internal/store/`, `internal/transport/`, provider 공통 계약.

- [ ] 불변 세션 ID·가입 세대·작업 실행·답변 스냅샷·전송 상태를 구현한다.
- [ ] 로컬 클라이언트 통신과 스냅샷·이벤트 재연결을 구현한다.
- [ ] 작업·규칙·대기열·전송 시도의 트랜잭션 저장과 복구를 구현한다.
- [ ] 대상별 전송 담당자와 결정적 조건 평가를 가짜 provider로 검증한다.
- [ ] 모델 프로세스 사용 불가와 UI 종료를 관제 실행부의 종료와 분리한다.
- [ ] 관제탑별 이름·메인 설정·소속 세션의 목록 조회와 `controller_id` 범위를 구현한다(RQ-44, IC-16, M-34). UI 편집 상태가 다른 탑의 지시로 바뀌지 않는 계약을 정한다.

기준 검증: 조건 미충족 시 비실행, 중복 이벤트, 가입 세대 변경, 같은 대상의 여러 항목, DB 저장 전후 중단, 전송 결과 불명 복구, 이벤트 누락 후 스냅샷 복원 등 상태 불변식을 테스트한다.

종료 조건: 가짜 provider로 대기열·복구·확인 불가 표시가 재현되고, DB만으로 규칙 상태를 복원한다. 외부 전송과 DB 커밋의 원자성을 가정하는 코드가 없어야 한다.

## Phase 2 — tmux와 세 서비스의 기존·새 세션 연결: 미착수

Refs: RQ-02, RQ-03, RQ-12, RQ-13, RQ-14, RQ-15, RQ-16, RQ-17, RQ-19, RQ-29, RQ-32, RQ-43, IC-05, IC-06, IC-07, IC-11, IC-12, IC-15, M-02, M-03, M-04, M-16, M-17, M-18, M-19, M-22, M-31, M-33

진입 조건: Phase 1 통과, 해당 서비스의 실증 경로와 호환 버전이 정해졌다.

후보 범위: `internal/tmux/`, `internal/providers/`, 초기 설정·hooks 연결부.

- [ ] 명시한 tmux 서버에서 최소 메타데이터로 초대 후보를 찾는다.
- [ ] 관제에서 초대하는 흐름과 기존 pane에서 참여하는 흐름을 구현한다.
- [ ] Codex, Claude, Antigravity 순서로 연결·이벤트·응답 읽기·전달 기능을 구현하고 각각 증거를 기록한다.
- [ ] provider·프로젝트 루트·배치를 지정한 새 세션 실행과 중복 실행 없는 등록 복구를 구현한다.
- [ ] 제외와 작업 중단·재개·재시작을 구분하고 지원 불가 기능을 표시한다.
- [ ] 기존 설정을 보존하는 초기 설정·연동 진단을 제공한다. 서비스별 로그인 상태를 구분하고 미로그인 대상의 초대·새 세션 실행·자동 전달을 막는다(RQ-43).

기준 검증: 세 서비스별 기존 대화 유지, 네이티브 ID 결합, 직접 입력과 관제 입력의 교차 사용, pane 재사용, 잘못된 cwd, 권한 대기 중 전달, 제외 후 오래된 전송 차단을 검증한다.

종료 조건: 세 서비스의 검증표에 근거가 있고, 가입하지 않은 세션의 내용을 수집하지 않는다. 불명 상태에서 자동 전송하지 않으며, 지원하지 못한 필수 기능이 있으면 후속 단계에서 해결된 것으로 가정하지 않는다.

## Phase 3 — 기본 관제 UI·명령·알림: 미착수

Refs: RQ-01, RQ-04, RQ-06, RQ-07, RQ-18, RQ-19, RQ-20, RQ-26, RQ-27, RQ-28, RQ-30, RQ-31, RQ-32, RQ-43, QG-01, QG-02, QG-03, QG-04, QG-05, M-05, M-13, M-14, M-15, M-19, M-24, M-33, RQ-44, IC-16, DC-45, DC-46, M-34

진입 조건: Phase 0의 UI 선정과 Phase 2의 세션 조회·전달 계약이 확정되었다.

후보 범위: `internal/tui/`, CLI 하위 명령, 알림·클립보드 연결부.

- [ ] 목록·검색·그룹·상태 필터·주의 목록과 작업 요약을 구현한다.
- [ ] 원래 pane으로 이동, 미리보기, 명시적 대상·전달 시점 선택을 제공한다.
- [ ] 최근 답변 선택·복사·추가 지시·출처 및 전달 내용 확인을 구현한다.
- [ ] 팝업·사이드바·도움말과 입력 버퍼·스크롤·포커스 유지 동작을 구현한다.
- [ ] 관제탑 → 소속 세션 목록 레이어를 실제 조회에 연결하고, 탑 선택·pane 이동·취소를 구분한다. 안정된 ID·가입 세대를 재검사하고 탑별 초안과 검색·접기 상태를 보존한다(RQ-44, IC-16, M-34).
- [ ] 완료·질문·권한 알림과 진단 화면을 연결한다. 로그인 필요·사용 한도 소진 상태와 조치 안내를 표시한다.

기준 검증: 상태 갱신 중 편집 값·커서·스크롤이 유지되는지, 사라진 대상에 지시가 잘못 전달되지 않는지 검증한다. 한글 조합과 실제 붙여넣기·키 전달은 실제 터미널·tmux에서 수동 검증한다.

종료 조건: 사용자가 원래 CLI와 관제 UI를 오가며 직접 지시·수동 중계를 할 수 있다. QG 항목은 실제 관측 근거로 판정한다.

## Phase 4 — 선택 가능한 메인 에이전트와 자연어 예약: 미착수

Refs: RQ-05, RQ-21, RQ-22, RQ-23, RQ-34, RQ-35, RQ-36, RQ-43, IC-02, IC-06, IC-10, M-01, M-07, M-10, M-11, M-30, M-33

진입 조건: Phase 0의 메인 CLI·인증·구조화 출력 경로와 Phase 1의 작업 계약이 정해졌다.

후보 범위: `internal/planner/`, 관제 도구·명령 검증, 대화 UI와 예약 편집.

- [ ] 관제탑 생성 시 서비스·모델 선택과 사용 가능한 모델 검증을 구현한다. 로그인되지 않은 서비스는 이유와 함께 비활성으로 표시한다.
- [ ] 자연어를 대상·작업 실행·자료·조건이 있는 명령으로 변환한다.
- [ ] 실제 등록 ID·오류를 받은 뒤 등록·실행 상태를 표시한다.
- [ ] 현재 작업 완료와 마지막 답변 결합, 규칙 수정·취소와 전달 내역을 연결한다.
- [ ] 메인 AI 사용 불가 시 직접 조작과 기존 규칙 감시·전달을 유지한다.

기준 검증: 모호한 대상·없는 작업·상충한 조건·형식이 잘못된 계획·위조한 사용자 출처·중복 도구 요청을 다룬다. 모델이 보낸 성공 문장만으로 등록·전달 상태가 바뀌지 않아야 한다.

종료 조건: 세 main provider 후보의 지원 수준을 표시하고, 사용자가 선택한 메인으로 조건부 지시를 등록할 수 있다. 메인 프로세스가 중단돼도 직접 관제와 등록된 규칙이 유지된다.

## Phase 5 — 공유 정책·자동 대화·일시정지와 복구 통합: 미착수

Refs: RQ-08, RQ-09, RQ-10, RQ-11, RQ-14, RQ-18, RQ-22, RQ-34, RQ-35, RQ-37, RQ-38, IC-07, IC-08, IC-09, IC-14, M-06, M-08, M-09, M-10, M-17, M-23, M-32

진입 조건: 대기열·전송 기록과 메인 사용자 위임이 구현되어 있다. 공유 대상 설정 단위를 결정했다.

후보 범위: 공유 정책·수신함·자율 대화·대기열·자동화 제어·복구 경로.

- [ ] 기본 OFF와 명시적 공유 허용 범위, 세션별 수신함을 구현한다.
- [ ] 수동 중계·사용자 규칙·자동 공유·자율 대화의 권한 경로를 분리한다.
- [ ] 공유 OFF 전환·가입 해제·왕복 한도 초과 시 미전달 자동 메시지를 차단한다.
- [ ] 자동화 일시정지와 기존 전송 중 항목 표시, 순차 재개를 구현한다.
- [ ] 재시작 시 보존된 예약과 결과 불명 전송을 일시정지 상태로 복구한다.

기준 검증: 공유 ON/OFF × 명령 출처 × 대상 상태 × 일시정지의 주요 조합과 전환 순간의 경합을 검증한다. 사용자 규칙 예외가 일반 peer 권한으로 확대되지 않아야 한다.

종료 조건: 모델 응답이나 프롬프트 준수에 의존하지 않고 데몬에서 정책이 적용된다. 이미 접수된 작업과 아직 보내지 않은 항목을 구분해 표시한다.

## Phase 6 — Homebrew 배포·설정·업데이트 준비: 미착수

Refs: RQ-24, RQ-25, RQ-31, RQ-32, RQ-34, IC-03, IC-13, IC-14, M-19, M-20, M-21, RQ-44, IC-16, DC-45, DC-46, M-34

진입 조건: 스택·빌드 방식·지원 환경과 private 배포 인증 방식을 정했다.

후보 범위: 빌드·버전 정보, 배포 정의, setup·진단·DB 마이그레이션·프로토콜 호환 검사.

- [ ] 버전과 지원 환경을 표시하는 배포물을 준비한다.
- [ ] 선택한 Homebrew 경로의 formula와 설치·업데이트 검증 절차를 준비한다.
- [ ] 기존 hooks·tmux 설정을 보존하는 설정·제거 동작을 검증한다.
- [ ] 목록 레이어 호출 키의 충돌을 확인하고 사용자가 선택한 바인딩만 설치·제거한다. 기존 ccmux 호출 키를 임의로 덮어쓰지 않는다(RQ-44, DC-46, M-34).
- [ ] 실행 중 전송·DB 백업·마이그레이션·새 클라이언트 연결 정책을 구현한다.
- [ ] 인증값이 패키지 정의·로그·DB에 포함되지 않는지 확인한다.

기준 검증: 깨끗한 테스트 환경에서 설치·의존성 진단·재설정과 구버전에서의 업데이트를 검증한다. 기존 AI 세션, 별칭, 예약·처리 기록, 사용자 설정 보존을 확인한다.

종료 조건: 패키지와 검증 근거가 준비된다. public 전환·새 외부 저장소 생성·배포 공개는 사용자가 정한 범위에서 별도로 수행하며, 준비 완료를 실제 공개 완료로 기록하지 않는다.

## Phase 7 — Test Hardening: 미착수

Refs: RQ-12, RQ-13, RQ-14, RQ-15, RQ-22, RQ-34, RQ-35, RQ-36, RQ-37, RQ-38, IC-05, IC-06, IC-07, IC-08, IC-09, M-04, M-07, M-09, M-10, M-17, M-18, M-22, M-23, M-24, M-31, M-32

진입 조건: 첫 버전 기능과 배포 준비가 끝나고 기존 테스트가 통과했다.

후보 범위: 상태·저장·정책·provider fixture·장애 주입 테스트와 발견된 결함 수정.

- [ ] 중복·역순·누락 이벤트와 provider 재시작을 재현한다.
- [ ] native 입력과 제출, 일시정지와 제출, 제외와 재초대의 경합을 재현한다.
- [ ] 전송 직전·직후와 DB 커밋 경계에서 실패를 주입한다.
- [ ] 잘린·큰·낯선 출력, 대화 ID 변경, 오래된 상태 근거를 테스트한다.
- [ ] 실제 실패에서 발견한 회귀 사례를 남기고 구현을 그대로 재작성하는 테스트는 피한다.

기준 검증: 채택 스택의 단위·통합 테스트와 정적 검사를 수행한다. 자동 검사만으로 실제 한글 입력이나 세 서비스 동시 사용을 통과 처리하지 않는다.

종료 조건: 주요 불변식이 재현 가능한 테스트로 보호되고 결과 불명 전송이 자동 중복 실행으로 이어지지 않는다. 미해결 필수 결함을 통과로 표시하지 않는다.

## Phase 8 — Integration Test 및 첫 대체 버전 판정: 미착수

Refs: RQ-01, RQ-02, RQ-03, RQ-04, RQ-05, RQ-06, RQ-07, RQ-08, RQ-09, RQ-10, RQ-11, RQ-12, RQ-13, RQ-14, RQ-15, RQ-16, RQ-17, RQ-18, RQ-19, RQ-20, RQ-21, RQ-22, RQ-23, RQ-24, RQ-25, RQ-26, RQ-27, RQ-28, RQ-29, RQ-30, RQ-31, RQ-32, RQ-34, RQ-35, RQ-36, RQ-37, RQ-38, RQ-43, QG-01, QG-02, QG-03, QG-04, QG-05, M-01, M-02, M-03, M-04, M-05, M-06, M-07, M-08, M-09, M-10, M-11, M-12, M-13, M-14, M-15, M-16, M-17, M-18, M-19, M-20, M-21, M-22, M-23, M-24, M-30, M-31, M-32, M-33, RQ-44, IC-16, DC-45, DC-46, M-34

진입 조건: Test Hardening 통과, 실제 테스트용 세션과 지원 환경·배포물이 준비되었다.

- [ ] Claude·Codex·Antigravity 각각의 기존 세션 초대와 새 세션 실행을 검증한다.
- [ ] 사용자 직접 입력·관제 직접 지시·메인 자연어·수동 중계·조건부 전달을 이어 사용한다.
- [ ] 공유 OFF/ON과 자동화 일시정지, 질문·권한 대기·실패·메인 AI 사용 불가를 검증한다.
- [ ] 재시작·제외·재초대·업데이트와 전송 결과 불명 상황을 검증한다.
- [ ] 실제 터미널과 tmux에서 입력·스크롤·팝업·사이드바·알림을 확인한다.
- [ ] 여러 관제탑과 같은 별칭·프로젝트의 세션을 두고 목록 호출·그룹 탐색·전환·취소·대상 소실·다중 tmux 클라이언트를 확인한다(RQ-44, M-34).
- [ ] 수동 체크리스트의 첫 버전 항목에 버전·증거·판정을 기록한다.

기준 검증: 각 서비스의 필수 전달·기존 대화 보존·직접 입력 병행은 모두 실제로 확인한다. 조합은 위험도가 높은 경계를 우선하되 한 서비스의 합격으로 다른 서비스의 합격을 대신하지 않는다.

종료 조건: 첫 버전 요구사항과 QG의 판정 근거가 있고 필수 미지원·실패가 해소되었다. 결과가 불충분하면 ccmux를 완전히 대체할 수 있다고 표시하지 않는다. 다음 단계 기능을 첫 버전 합격에 필요한 것처럼 섞지 않는다.

## Phase 9 — 다음 단계: worktree와 인계 묶음: 미착수

Refs: RQ-16, RQ-17, RQ-18, RQ-20, RQ-30, RQ-33, RQ-39, DC-14, DC-40, M-03, M-05, M-25, M-26

진입 조건: 첫 대체 버전 판정 후 worktree 경로·브랜치와 자료 수집 정책을 정했다.

- [ ] worktree 선택·생성·실행과 경로·브랜치·변경 내용 확인을 구현한다.
- [ ] 선택된 답변·파일 정보·커밋·검증 결과·남은 일의 스냅샷을 구현한다.
- [ ] 없는 자료·잘림·경로 변경과 원래 체크아웃 보존을 검증한다.

기준 검증: M-25, M-26과 영향을 받는 실행·중계·공유·복구 회귀 검증을 수행한다. 새로 발견한 실패를 강화 테스트에 추가하고 실제 세션 통합을 검증한다.

종료 조건: 다음 단계 요구의 수동·자동 검증 근거가 있다. 첫 버전의 입력·공유·복구 계약이 유지된다.

## Phase 10 — 이후 확장: 합류·템플릿·메인 교체: 미착수

Refs: RQ-21, RQ-22, RQ-23, RQ-34, RQ-35, RQ-40, RQ-41, RQ-42, DC-41, DC-42, M-07, M-10, M-11, M-27, M-28, M-29

진입 조건: 다음 단계 이후의 확장 정책과 실패·취소·이관 범위를 정했다.

- [ ] 여러 선행 작업의 합류와 결과 자료 결합을 구현한다.
- [ ] 변수와 현재 대상 결합을 포함한 반복 작업 템플릿을 구현한다.
- [ ] 관제 자료를 보존하며 메인 provider·모델을 교체하는 흐름을 구현한다.
- [ ] 실패·취소·재시작·중복 이벤트·이전 대화 비호환을 검증한다.

기준 검증: M-27, M-28, M-29와 규칙·저장·대상·메인 사용 불가 관련 회귀 검증을 수행한다. 새 기능도 장애 주입과 실제 provider 통합 검증을 거친다.

종료 조건: 확장 요구의 근거가 있고 변경된 계약·사용법·수동 검증이 동기화되었다. 원격 관제·PR 연동·자동 서비스 교체 후보를 승인 없이 이 단계에 추가하지 않는다.

## 현재 인계 상태

- 갱신: 2026-11-06 사용자의 계속 진행 요청으로 tmux 팝업/호출 client 한정 이동과 Antigravity 작업 중 전달을 추가 검증했다. Phase 0 진행 중이며 Phase 1에는 진입하지 않았다. 종료 조건이 남아 `Files:` 블록을 작성하지 않는다. phase 완료 시 멈추고 코드·문서를 동기화한다는 요청을 유지한다.
- Git 기준: 이번 작업의 기준 커밋은 `67dce12654a71917f72cf6d388654270d2f7aece`이며 그 뒤의 이전 변경 45개를 보존하고 이어서 작업했다. 사용자가 2026-11-06 코드·문서·근거의 커밋과 origin/main 푸시를 요청했다. 이 저장점을 포함한 최신 SHA는 `git log -1 --format=%H`로 확인한다. ctxbin `wmux/main`은 이전 67dce12 저장점이며 현재 인계는 이 문서가 최신이다.
- 기존 결과 유지: Codex 격리 입력 5개·공유 daemon 3개에서 queue/clientId/답변·초안 보존/원문 제출·busy 전달 순서를 확인했다. Claude 초기 peer 2개·확장 5개의 origin.msg_id/verifiedPeerPid/native UUID/parent/end_turn·초안/순서 근거를 유지한다. 공유 RPC는 fixture 밖의 thread 조회/제출/보관과 식별 불가 승인 응답을 차단한다. 임의 pane 참여·하위 session tree는 미구현이다.
- Claude 기존 hooks/실패: 시작·입력·Stop과 원본 답변, 프로젝트 settings watcher 갱신을 확인했다. 명시적 --settings 수정은 실행 중 미반영이었다. 권한/질문 모두 waiting/PermissionRequest가 올 수 있어 도구 이름과 함께 분류한다. Esc 권한 취소는 오류 tool_result/Stop 부재, Read 실패는 PostToolUseFailure/Stop을 관측했다. 확인된 parent tool_use ID에 대응하는 순수 tool_result만 원본 입력의 연속으로 처리한다.
- Claude API 오류: 새 임시 설정·더미 키·자체 HTTP 400의 TUI에서 native isApiErrorMessage/apiErrorStatus=400·원본 입력/첨부 parent·StopFailure의 마지막 답변 해시·idle을 결합했다. Stop은 없었고 실제 계정/모델 추론은 0이다. print의 subtype=success/is_error=true·StopFailure 부재와 구분한다. bound_api_errors는 다른 입력/세션·중복/순환 UUID를 거절한다.
- Claude 배경 완료: 파일 신호로 자체 child를 종료해 첫 Stop의 running task → 같은 ID의 completed 알림 UUID → 자동 후속 답변/Stop·배경 목록 0을 확인했다. 수동 입력 1개와 자동 후속 turn 1개다. fixture TUI/child는 정리됐다. cron·일반 업무 완료 전체는 미실증이다.
- Claude 질문 중 전달: restricted fixture에는 peer 인터페이스가 없어 전송 전에 중단했다. 일반 native 구성(설정 소스 제외·명시적 hooks·도구/MCP 제한)의 hooks/peerProtocol 1은 --peer-metadata-only로 모델 0회에 확인했다. 질문 waiting 중 보낸 next 메시지는 Alpha 선택 뒤 queue.remove/reason=absorbed_mid_turn과 queued_command 첨부가 됐다. 원래 답변/Stop은 있지만 별도 peer user/답변은 없었다. 기존 기록 재생으로 msg_id/source_uuid/delivery_id를 확인했으며 추가 모델 호출은 없었다. peer_queued_attachment를 독립 접수로 승격하지 않고 waiting 상태의 자동 전달은 로컬 보류 대상으로 설계했다. 실제 보류 실행부는 Phase 1이다.
- Antigravity 준비/버전: 공식 1.5.0 archive SHA512와 캐시 실행 파일을 대조했고 .cache/antigravity/agy에 있다. 최신 fixture의 TUI 표시는 1.5.1이고 캐시 SHA256은 이전 정적 조사와 동일했다. 표시 차이의 원인은 확인하지 않았다. PATH/native install/shell profile 변경 없이 CLI 인증을 사용했다.
- Antigravity 발견: 일반 TUI argv/log/discovery에서는 연결 키를 찾지 못했던 초기 결과를 보존한다. 새 hook gate는 같은 TUI의 부모 PID/workspace/대화 ID·SessionStart/PreInvocation 차단/Stop을 모델 0회로 결합했다. hook 자식에는 연결 필드가 없지만 run_command의 자체 명령 자식에는 LS 주소/CSRF/agentapi가 있었다. 실제 cwd·CID·자체 TUI의 포트 소유권과 GetCascadeTrajectory HTTP 200을 확인했다. 계정 파일·다른 프로세스 키·private process memory를 조사하지 않았다.
- Antigravity 전달: 명령 자식이 로컬 연결 정보를 메모리에서만 보유하는 0600 Unix socket bridge를 시작했다. 고정 CID 조회/메시지 1회만 허용하고 매 요청의 PID/시작 시각/포트 소유권을 검사한다. 제공된 helper의 도움말에서 main 실행 파일 + agentapi prefix를 확인했다. 같은 TUI의 bootstrap step 0→3, native system message 4→5, 한글 초안 Enter 제출 6→7과 idle을 입력 3개로 검증했다. 초안 보존/비병합/원문 제출·worker/TUI 종료·hooks 원복을 확인했다. idle 근거는 antigravity-native-agentapi-home.json이다. 추가 antigravity-working-bound-home.json은 전송 직전 RUNNING·원래 숫자 1~400 전체 응답 4→5·peer 답변 6→7·한글 초안 원문 8→9를 입력 4개로 확인했다. bootstrap 중단 입력 1개는 종료한 자체 DB/설치본 descriptor를 모델 0회로 재생해 response/modifiedResponse 중복을 확인했고 primary response로 결합했다. 두 실행 모두 정리/복원을 확인했다.
- Antigravity 제한: bootstrap은 자체 명령 1개에 대한 native 권한 확인을 요구했다. strict에서는 auto_approve hook 뒤에도 화면이 나왔고 gate·전체 명령·PID·Yes 선택을 대조해 그 명령만 허용했다. 영구 권한은 추가하지 않았다. PreToolUse는 matcher/hooks 구조이며 실제 Cwd 생략은 workspace/명령 토큰/실행 cwd 검사로 제한한다. 도구 없는 RUNNING 이외의 임의 pane 참여 UX·권한/질문/실패/배경 조합·구조화 dispatch ID/idempotency·재시작 복구는 미실증이다. 전송 직전 RUNNING 조회와 실제 native 접수는 원자적 상태 잠금이 아니다. 현재 dispatch UUID는 fixture 텍스트 표식이다. 공식 ACP는 새 subprocess, Remote Control은 역방향 터널/웹 흐름이며 활성화하지 않았다. 같은 401 탐색을 반복할 필요가 없다.
- tmux 팝업: spikes/tmux/popup_probe.py의 별도 3.5a 서버·같은 window·두 PTY client에서 호출 client만 선택/복귀하고 물리 입력도 대상에만 도착했다. 취소/왕복/리사이즈의 한글 초안/편집 위치 보존·같은 pane ID/새 PID 거절·active-pane 부재 차단·caller 연결 종료 시 다른 client 무전환을 통과했다. 외부 switch-client -c는 공통 pane을 바꿔 실패했고 원래 키 대기열의 source-file/select-pane으로 보강했다. list-clients pane_id는 공통 선택이므로 새 물리 키 문맥/실제 입력 도착으로 대조했다. tmux-popup-scoped-home.json의 server/clients 정리 true를 확인했다. 실제 사용자 키·탑 조회/가입 세대·다른 window/session은 별도다.
- 저장 후보: spikes/store 별도 Go 모듈의 modernc.org/sqlite v1.61.1/libc v1.79.0/SQLite 3.54.1을 기본 후보로 골랐다. CGo 비활성 macOS arm64에서 rollback/재열기·한글 원문·제약·WAL snapshot/동시 writer·단일 claim·Close 없이 exit 17한 프로세스 복구 5개 검사를 통과했다. commit된 dispatching은 남고 uncommitted accepted는 반영되지 않았다. darwin/amd64·linux/amd64 cross compile도 통과했으며 해당 플랫폼 런타임 합격은 아니다. 제품 저장/스키마/migration/재전송 담당자는 아직 구현하지 않았다.
- 메인 계획: Codex/Claude/Antigravity의 고정 가상 계획 반환 근거를 유지한다. Codex는 정확한 code_mode_host 비활성 알림/구성/해시만 예상 제한으로 분류하고 다른 native 오류는 차단한다. 일반 도구 0·유효한 계획/종료 결과를 확인했으며 실제 등록/위임은 미실증이다.
- 사용자 UI/인증: 사용자가 데모가 대체로 정상이라고 응답했으나 M-13/M-34 전체 세부 판정은 남았다. Ctrl+S는 데모 기록 추가/입력창 비우기이며 제품 provider 전송은 없다. 제품의 실제 탑 조회·세션 이동·전역 키 설치는 미구현이다. 별도 서버의 합성 pane 이동 실증과 구분한다. 호스트 Codex/Claude 로그인은 정상이고 격리 미로그인과 구별했다. sandbox의 Claude loggedIn=false를 실제 로그아웃으로 안내하지 않는다. 추가 계정 로그인/토큰 제공을 요청할 이유는 없다.
- 사용자 신뢰 범위: /Users/superlucky84/project/wmux/.cache/phase0-codex/proj만 세 CLI에서 각각 허용한 신뢰를 유지한다. 이번 Claude 오류용 신뢰/더미 키 허용은 새 임시 설정 안에만 썼다. 실제 logout·CODEX_HOME 변경·전역 hooks/plugins/권한 변경은 없다. 다른 PC /Users/n250109005/project/t-multi-agent/.cache/phase0-codex/proj 설정은 별개이며 임의로 삭제하지 않는다.
- 입력 집계: 67dce12 이후 확인된 provider fixture 입력 18개를 더해 누적 44개다. 종료 답변은 39개이며 자동 배경 알림 후속 1개를 포함한다. 이번 추가는 Antigravity bootstrap 중단 1개와 working fixture 4개이고 종료 답변도 5개다. tmux 팝업은 모델 0회다. helper 종료 코드 2 전송 시도 1개는 접수가 확인되지 않아 확인 입력 수에서 제외했다. 합성 TUI 오류 CLI 입력 3개·이전 headless 2개·Antigravity 호출 전 차단 1개는 실제 추론과 별도다. HTTP 모델 요청 수가 아니다. 상세는 resume-input-ledger-home.json을 따른다.
- 검증: Python Claude 14개/Antigravity 6개/planner 5개/auth 2개/tmux 2개(29개), CGo 비활성 SQLite 5개, GOCACHE=/tmp/wmux-go-build GOPROXY=off make build test vet의 루트·TUI·store 세 모듈 검사와 두 대상 cross compile이 통과했다. Makefile test/vet에 store를 연결했다. 모듈 stat cache의 sandbox 쓰기 경고가 있었으나 최종 명령은 exit 0이었다. 실증/검증 예시는 README와 RESULTS에 둔다. 새 PC는 git에 없는 .cache/bin·CLI 인증/신뢰·모듈 다운로드를 준비한다.
- 다음: (1) Antigravity의 bootstrap 참여 UX·구조화 native 전송 ID/결과 불명·미실증 상태 조합·모델 0회 로그인 판정을 확인한다. 현재 idle/도구 없는 RUNNING fixture를 모든 상태의 자동 전송 자격으로 확대하지 않는다. (2) Claude 권한/cron·질문 흡수의 보류/경합 복구와 일반 업무 완료를 구체화한다. (3) 실제 입력기/tmux UX와 지원표/운영 기본값 IC-03·IC-15, DC-46을 마무리한다. Phase 0 종료 조건을 충족하기 전 Phase 1에 진입하지 않는다.
- 미결: IC-03의 실제 UX/전체 배포 환경, IC-13 private 배포, IC-15 서비스별 자격/기본값, DC-46 전역 키·다른 tmux 버전/window/session·탑별 편집 상태 수명. 같은 window의 호출 client 한정 이동은 3.5a에서 부분 실증했다. 요구 44개/시나리오 25개/수동 검증 34개 전체 합격은 아니다. 다른 세션과 혼동한 delete/undefined 문장 수정은 이 범위가 아니다. [실증 기록](evidence/phase0/RESULTS.md)을 최신 판정으로 읽는다.
