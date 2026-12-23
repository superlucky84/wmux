# wmux 수동 검증 체크리스트

- 상태: v0.1.7 공개. [이슈 #1](https://github.com/superlucky84/wmux/issues/1) 명시적 인계, 기준 작업 선택과 여러 답변 첨부 구현. 실사용 검증은 M-38·M-40·M-41에 남아 있다. 기존 수동 검증의 미확인 항목은 유지한다.
- 갱신일 2026-12-14
- 연결 문서: [요구사항](REQUIREMENTS.md), [설계](DESIGN.md), [구현 계획](IMPLEMENT.md)
- 첫 버전 항목은 출시 전 필수이며, 다음 단계·이후 확장은 해당 기능의 출시 전에 적용한다.
- 2026-11-28 사용자 결정: 첫 버전에서 사용자가 직접 해야 하는 확인은 모두 Phase 8(첫 대체 버전 판정)에서 한다. 그 전 Phase의 자동 검사·격리 실증은 각 항목의 부분 근거로만 기록한다. 목록은 IMPLEMENT의 Phase 8 "사용자 직접 확인"에 모은다.

## 실행과 결과 기록

테스트 전 wmux·tmux·각 CLI의 버전, OS·CPU, 터미널, main provider·모델, 연동 방식, 테스트 프로젝트·세션을 기록한다. 지원하지 않는 필수 기능은 합격으로 처리하지 않는다. 모델 호출·동작 확인이 없는 도움말 조회를 기능 검증으로 기록하지 않는다.

각 항목 결과에는 실행 일자·환경, 기대/실제 동작, 합격·실패·차단 사유, 증거 위치를 기록한다. 아직 실행하지 않은 항목은 체크하지 않는다. 증거는 합성 작업·테스트용 데이터로 남기고 실사용 대화·인증값을 포함하지 않는다.

불명 상태에서 전송을 차단하는 보호 동작의 합격과, 필수 전달 기능 자체의 지원 합격은 구분한다. 세 서비스의 필수 경로가 지원되지 않는데 차단 동작만 정상이라는 이유로 첫 대체 버전을 합격 처리하지 않는다.

## Phase 0 부분 근거

- 2026-11-06 M-13 사용자 피드백/재확인: 한글 상태의 Ctrl+S 실패에 F5 제출·한글/물리 Ctrl+S 처리를 보강했다. 갱신한 실행 파일에서 사용자가 F5·Ctrl+S 모두 정상이라고 확인했다. 터미널 이름과 다른 조합·포커스·복사·스크롤 조작 전체는 확인되지 않았다.

- M-01 관련: 사용자 일반 터미널에서 Codex stdio 초기화·모델 목록을 조회했다. 메인 에이전트의 모델 작업과 자연어 지시는 아직 검증하지 않았다.
- M-04 관련: 격리된 합성 tmux 세션에서 작성 중인 입력과 관제 입력이 합쳐지는 것을 사용자가 재현했다. 안전한 제품 전달의 합격은 아니다.
- M-02, M-04, M-07 관련(Codex): 초기 실행은 사용 한도로 차단됐다. 2026-11-04 집 PC의 격리 app-server·tmux에서 실제 TUI thread 결합, 한글 초안 보존·원문 제출, 네이티브 대기열 clientId·답변 결합, 진행 중 turn 뒤 순서를 모델 호출 5회로 확인했다. 공유 daemon의 기존 pane·세션 대응과 논리적 업무 완료 판정 전체는 남았다. [Codex 격리 결과](evidence/phase0/codex-live-home.json).
- M-13 관련: Go TUI의 초안·커서·기록 위치 보존, 300줄 붙여넣기 후 편집, 리사이즈·포커스 자동 검사와 PTY의 한글·영문 두 줄 입력·상태 갱신·정상 종료를 확인했다. 실제 입력기의 조합과 사용자 tmux 안의 UI 판정은 남았다.
- M-31 관련: metadata 전용 RPC의 오류·시간 초과·과도한 프레임·잘못된 ID와 작업 쓰기 차단을 자동 검사했다. 세 서비스의 실제 작업 제어·구버전 대응 합격은 아니다.
- M-34 관련: 합성 자료의 F3 목록 레이어에서 소속 그룹·검색·접기·선택 미리보기·빈 탑·검색 결과 없음·대상 소실·한글 초안/커서/포커스/기록 위치 보존과 36×17 이상 화면 크기를 자동 검사했다. 80×24 PTY에서 목록→세션 선택 미리보기·Ctrl+C 종료 코드 0을 확인했다. 실제 탑별 편집 상태 복원·pane 이동·tmux 전역 호출·사용자 입력기 조합은 미실증이다. [화면 스냅샷](evidence/phase0/tower-picker-demo.txt).
- M-02, M-04, M-18 관련(Codex 공유): 같은 cwd의 테스트 pane 두 개를 /status·원본 turn·cwd·PID·시작 시각으로 구별했다. A의 대기열 clientId/답변·초안, B의 원래 단일 turn·초안 유지와 daemon 유지·fixture 보관을 모델 호출 3회로 확인했다. 임의 사용 pane 결합의 전체 합격은 아니다. [공유 결과](evidence/phase0/codex-shared-home.json).
- M-31 관련(공유 RPC): 다른 thread·식별 불가의 승인 요청에는 응답하지 않고 이벤트를 보존하지 않는 검사, 확인된 fixture 밖의 조회·제출·보관 RPC 차단 검사를 추가했다.
- M-02, M-33 관련(Claude): CLI 로그인과 사용자 승인 후 테스트 경로 신뢰를 확인했다. [메타데이터 결과](evidence/phase0/claude-terminal-metadata.json)는 모델 0회다.
- M-02, M-04 관련(Claude peer): 자체 fixture의 PID/sessionId/cwd 결합과 peerProtocol 소켓 입력·답변·native idle, 한글 초안 보존·비병합을 모델 2회로 확인했다. msg_id 보존·접수 확인 근거가 부족해 limited이며 작업 중 순서·초안 원문 제출·일반 사용자 세션은 남았다. [peer 실증](evidence/phase0/claude-peer-home.json).
- M-02, M-04, M-07 관련(Claude 확장): 후속 모델 5회로 origin.msg_id·송신 PID와 native user UUID, parentUuid/end_turn 답변 결합을 확인했다. 한글 초안 원문 제출과 busy 중 peer 전달 뒤 별도 turn 4→5 응답 순서도 통과했다. 최초 limited는 최상위 필드만 본 이력이며 현재 fixture 후보 판정은 candidate다. 일반 업무 완료·hooks·권한/질문/실패는 별도다. [확장 실증](evidence/phase0/claude-peer-extended-home.json).
- M-31 관련(Claude 수신·답변): 잘못된 origin·다른 송신 PID·세션·중복 수신·잘못된 native UUID, 끊기거나 순환한 parentUuid와 다른 입력의 답변을 성공으로 처리하지 않는 자동 검사 4개를 통과했다.
- M-02, M-07 관련(Claude hooks): [시작·답변 결합](evidence/phase0/claude-hooks-home.json)은 입력 2개로 통과했다. 명시적 `--settings` 수정은 시작 설정을 유지했고, [프로젝트 hook 갱신](evidence/phase0/claude-hooks-reload-home.json)은 모델 0회로 통과했다. 이 차이를 임의 사용자 세션의 모든 설정 경로에 일반화하지 않는다.
- M-07 관련(Claude 대기·실패): [권한 fixture](evidence/phase0/claude-interactions-home.json)는 waiting을 관측했지만 Esc 뒤 답변을 기대한 초기 harness가 시간 초과했다. 실제 기록에는 거절된 tool_result·Stop 부재가 있다. [Read 실패 기록](evidence/phase0/claude-failure-question-home.json)은 결합 결함으로 초기 판정이 막혔고, 수정 후 [기록 재생](evidence/phase0/claude-failure-replay-home.json)에서 원본 입력·답변·Stop·오류 tool ID를 확인했다(추가 모델 0회). [질문 fixture](evidence/phase0/claude-question-home.json)는 AskUserQuestion·waiting·선택지·Stop 부재를 확인했다. 권한/질문 모두 PermissionRequest가 올 수 있어 이벤트 이름 하나로 분류하지 않는다.
- M-01, M-30 관련: [Claude 계획](evidence/phase0/claude-planner-home.json), [Antigravity 계획](evidence/phase0/antigravity-planner-home.json)은 각 1개 입력으로 가상 ID·고정 업무 완료 조건의 JSON 반환을 확인했다. [Codex 진단](evidence/phase0/codex-planner-diagnostic-home.json)은 JSON은 유효하지만 native error item 1개가 있어 전체 경로 합격은 아니다. 실제 예약·전달은 0이다.
- M-02, M-33 관련(Antigravity): 공식 1.5.0 [메타데이터](evidence/phase0/antigravity-metadata-home.json)와 headless 모델 실행을 확인했다. 사용자 승인 후 테스트 폴더만 신뢰했지만 [일반 TUI RPC](evidence/phase0/antigravity-peer-terminal-home.json)는 401로 남았다. 기존 TUI 결합·전달·초안 보존의 합격은 아니다.
- M-13, M-34 관련(사용자 초기 확인): 2026-11-05 사용자가 데모에 대해 “잘 되는거 같은데”라고 응답했다. Ctrl+S는 입력을 대화 기록에 올리고 입력창을 비우는 데모임을 설명했다. 세부 터미널·입력기·모든 항목의 결과가 없으므로 전체 M-13/M-34 체크를 완료하지 않는다.
- M-01, M-30 관련(Codex 정정): 추가 입력 1개의 [오류 진단](evidence/phase0/codex-planner-error-audit-home.json)에서 의도적으로 끈 Code Mode 실행기의 고정 알림을 확인했다. [정확한 해시/구성 재생](evidence/phase0/codex-planner-reconciled-home.json)으로 계획 반환을 통과로 판정했고 모델을 다시 호출하지 않았다. 다른 오류는 계속 실패/미검증이다.
- M-07 관련(배경/실패): [배경 작업 재생](evidence/phase0/claude-background-replay-home.json)은 Stop 뒤 running인 native shell task ID와 원본 도구 결과·종료 답변을 결합했다. [로컬 API 실패 판정](evidence/phase0/claude-api-failure-reconciled-home.json)은 실제 추론 없이 headless의 is_error=true·종료 코드 1·Stop/StopFailure 부재를 확인했다. TUI API 오류와 배경 종료 후 재개는 별도다.
- M-33 관련: [로그인 상태 실증](evidence/phase0/auth-states-home.json)에서 Codex·Claude의 호스트 로그인/격리 미로그인과 종료 코드 0/1을 모델 0회로 확인했다. 현재 계정은 로그아웃하지 않았다. [환경 차이](evidence/phase0/claude-auth-states-home.json)처럼 sandbox의 자격 접근 실패를 실제 계정 로그아웃과 혼동하지 않는다. Antigravity의 모델 0회 로그인 전용 확인은 여전히 불명이다.
- M-07 후속 결과: [TUI API 실패](evidence/phase0/claude-tui-api-failure-bound-home.json)는 native API 오류/400·원본 입력/첨부 연결·StopFailure 해시·idle과 Stop 부재를 확인했다. 실제 모델 추론 0이다. [배경 완료/재개](evidence/phase0/claude-background-resume-home.json)는 같은 task ID의 완료 알림·자동 후속 입력/답변·Stop과 배경 목록 0을 결합했다. cron·일반 업무 완료는 별도다.
- M-04, M-07 제한: [질문 중 전달 재생](evidence/phase0/claude-question-peer-replay-home.json)은 next 메시지가 absorbed_mid_turn/queued_command 첨부로 들어간 것을 확인했다. 원래 질문의 답변은 있었으나 별도 peer 입력/답변은 없었다. waiting 조합을 통과 처리하지 않으며 자동 재전송하지 않는다. [hooks/peer 사전 메타데이터](evidence/phase0/claude-hook-peer-metadata-home.json)는 모델 0회다.
- M-02, M-31 관련(Antigravity 로컬 연결): [hook gate](evidence/phase0/antigravity-hook-interface-gate-home.json)는 같은 TUI의 대화 ID·호출 전 차단·Stop을 모델 0회로 확인했다. [명령 자식](evidence/phase0/antigravity-command-child-permission-home.json)은 연결 필드·자체 포트·대화 조회 HTTP 200을 확인했다. 인증값은 기록하지 않았으며 전달/초안 검증과 임의 세션 참여는 별도다.
- M-02, M-04 관련(Antigravity 전달): [같은 TUI 실증](evidence/phase0/antigravity-native-agentapi-home.json)은 입력 3개로 native system message/답변·초안 보존/비병합·원문 Enter 제출을 확인했다. 0600 socket·고정 대화/메시지·worker/TUI 정리·hooks 원복도 대조했다. 임의 pane 참여·일반 상태 조합·구조화 dispatch ID/idempotency는 전체 합격에서 제외한다.
- M-10 관련(저장 후보): [SQLite driver](evidence/phase0/sqlite-driver-home.json)는 CGo 비활성 상태의 합성 DB에서 트랜잭션/제약·WAL 읽기/쓰기·단일 claim·프로세스 종료 복구 5개 검사를 통과했다. 제품 저장·외부 전송 결과 불명 복구와 다른 OS 런타임 검증은 별도다.
- M-13, M-34 후속 결과: [tmux 팝업](evidence/phase0/tmux-popup-scoped-home.json)은 별도 3.5a 서버·같은 window·두 PTY client에서 호출 client만 이동/복귀하고 입력을 해당 대상에만 보내는 것을 확인했다. 취소/왕복/리사이즈의 한글 초안·커서 보존·동일 pane ID의 새 PID 거절·필수 flag 부재 차단·caller 연결 종료 시 다른 client 무전환도 통과했다(모델 0회). 제품 키 설치·실제 소속/탑별 편집 상태·다른 버전/window/session과 실제 입력기 조합은 별도다.
- M-02, M-04, M-07 후속 결과: [Antigravity 작업 중 전달](evidence/phase0/antigravity-working-bound-home.json)은 전송 직전 RUNNING·원래 1~400 전체 응답 뒤 별도 peer 답변·한글 초안 보존/비병합/원문 제출을 입력 4개로 통과했다. [첫 중단](evidence/phase0/antigravity-working-home.json)은 bootstrap 답변의 중복 필드를 원인으로 후속 전송 0회였고, [자체 기록 재생](evidence/phase0/antigravity-response-field-replay-home.json)으로 추가 모델 호출 없이 원인/필드를 대조했다. 도구/질문/권한/배경/실패 중 전달과 일반 업무 완료는 별도다.
- M-34 추가 결과: [같은 window](evidence/phase0/tmux-popup-window-current.json)와 [다른 session](evidence/phase0/tmux-popup-cross-session-current.json)에서 호출 client 한정 이동·왕복·초안/커서를 확인했다. window 선택이 같은 session의 다른 client도 이동하는 현상을 재현해 해당 경로를 차단했다. callback 직전 window 변경·link·PID 교체 거절도 통과했다. 기존 대기열의 pane 표시는 [진단](evidence/phase0/tmux-popup-context-diagnostic-current.json)처럼 오래된 값일 수 있어 새 물리 키 문맥·실제 입력으로 대조한다.
- M-34 남은 실증: 다른 tmux 버전·채택한 조건부 view 정책의 실제 구현과 이미 여러 session으로 묶인 원본·제품 소속/가입 세대·탑별 초안의 재시작 복원(정책은 2026-11-26 확정: 0600 파일 저장·복원 표시·자동 제출 없음·제출/비움/삭제 시 제거)·호출 키 설치(키 정책은 2026-11-26 확정: 기본 `prefix + F12`, 사용자 선택 허용, 설정 파일에 적힌 키는 교체 안내). 다른 session의 이미 선택된 window 이동 통과와 구분한다.
- M-04, M-07, M-31 권한 peer 결과: [실제 관측](evidence/phase0/claude-permission-peer-current.json)과 [재생](evidence/phase0/claude-permission-peer-bound-current.json)에서 권한 화면 유지·Esc 취소·명령 무실행·별도 peer turn/답변/Stop을 입력 2개로 확인했다. 원본은 취소돼 종료 답변이 없고 peer Stop을 원본 완료로 붙이지 않는다. waiting 자동 전달은 계속 보류다.
- M-04, M-10, M-31 추가 결과: [합성 bridge 장애 8개](evidence/phase0/antigravity-bridge-faults-current.json)에서 시작 전 차단/시작 뒤 unknown·동일 worker 재요청 차단·응답 유실·소유 PID 종료·worker 재시작의 메모리 장벽 소실을 모델 0회로 확인했다. worker 9개/자체 서버 정리와 강제 종료 0을 확인했다. 실제 provider/native 멱등성·제품 영속 복구는 합격하지 않았다.
- M-31, M-33 메타데이터 결과: [현재 캐시 1.5.1](evidence/phase0/antigravity-metadata-stable-current.json)의 archive·바이너리·명령 전후 해시를 확인했다. [초기 조회의 바이너리 변경](evidence/phase0/antigravity-binary-provenance-current.json)을 같은 버전의 합격으로 쓰지 않는다. 설치 CLI는 1.4.5이며 로그인 전용 상태는 unknown이다. 모델 호출/추가 로그인은 없다.
- M-13, M-18, M-34 grouped 후보 결과: [별도 3.5a 서버](evidence/phase0/tmux-grouped-window-current.json)에서 첫 선택의 view 생성·다른 window 이동/탑 복귀·원문 초안/편집 위치·두 client 실제 입력 대상을 확인했다. 대상 PID/소유 표식/필수 flag/다른 client 부착 차단과 callback 직전 client 수 재검사도 통과했다. 빈 view만 제거하고 원본 소실 시 마지막 pane 참조를 보존했다. [초기 진단](evidence/phase0/tmux-grouped-window-diagnostic-current.json)은 존재 판정을 보강한 최종 결과와 구분한다. 이전 후보의 관측 기록이며, 기본안/기본 수명은 후속 사용자 결정으로 확정했다. 실제 제품 구현·기존 group·사용자 설정·다른 버전은 남았다.
- M-13, M-18, M-34 확정 정책 결과: [조건부 이동 16개 관측](evidence/phase0/tmux-conditional-navigation-current.json)을 통과했다. 같은 window/단독 client는 view 무생성, 다른 client가 있는 window 이동만 생성, 단독 이동 준비 뒤 부착 경합은 보류, 사용 중 기존 view 재사용, caller 원본 복귀 뒤 빈 view 정리/필요 시 재생성을 확인했다. 기존 한글 초안/커서·타 client 물리 입력·대상/소유/flag 보호·원본 소실 보존도 유지했다. tmux 3.5a 별도 서버/자체 client를 정리했고 모델 호출은 0회다. 실제 daemon·다중 session group·사용자 설정·다른 버전·탑 편집 상태는 미검증이다.
- M-04, M-07, M-31 승인 후 제한: [일회 승인 실증](evidence/phase0/claude-permission-approval-current.json)에서 정확한 foreground `/usr/bin/true` 첫 요청만 승인했고 tool_result/PostToolUse의 성공을 확인했다. peer는 현재 turn에 흡수돼 원본의 예상 답변과 독립 peer turn이 없었다. [재생](evidence/phase0/claude-permission-approval-bound-current.json)은 peer 토큰의 마지막 답변/Stop이 원본 입력의 부모 관계에 연결됨을 확인했다. 원본/peer 각각의 완료로 처리하지 않으며 waiting은 계속 보류한다. 입력 2개·종료 답변 1개·재전송 0·TUI/서버 종료/PID 소멸을 확인했다. 일반 권한/cron/경합 복구는 별도다.

- M-04, M-09, M-31 경합 경계: [합성 socket 7개](evidence/phase0/claude-peer-write-races-current.json)에서 처음/연결 뒤 보인 waiting·대상 교체는 쓰기 전 차단했고, 최종 idle 관측 뒤 waiting 전환은 실제 합성 frame이 도착했다. EOF/시간 초과/예상 밖 응답도 native 접수 없이 unknown으로 남겼다. 추가 모델/provider 제출 0이며 자체 thread/socket/directory를 정리했다. 재검사만으로 원자적 상태 보장을 달성한 것이 아니며 native 조건부 전송 지원과 제품 보류/영속 복구의 합격으로 확대하지 않는다.

- M-07, M-31 cron 결과: [생성/삭제](evidence/phase0/claude-cron-stop-initial-current.json)와 [모델 0회 재생](evidence/phase0/claude-cron-stop-bound-current.json)에서 첫 답변/Stop의 예약 1개·같은 native ID 삭제 뒤 답변/Stop의 0개를 대조했다. 입력/답변 2개씩이며 예약 발화 전에 삭제했다. 초기 종료 직후 검사 false는 후속 PID 소멸 확인과 구분한다. 예약이 남은 Stop과 일반 업무 완료를 동일시하지 않으며 실제 발화·복구·제품 예약 엔진은 별도다.

- M-31, M-33 후속 결과: [캐시 1.5.1 감사](evidence/phase0/antigravity-auth-interface-current.json)의 공개 root 13개에 인증 상태 전용 경로가 없어 인증 조회/추측 명령을 실행하지 않고 unknown을 유지했다. 자식 환경의 auto-update opt-out·메타데이터 allowlist·archive/전후 해시도 확인했다. [호스트 목록 6개](evidence/phase0/antigravity-metadata-optout-current.json)와 [sandbox 목록 실패](evidence/phase0/antigravity-metadata-optout-sandbox-current.json)는 구분하며 실패를 계정 로그아웃으로 보지 않는다. 모델/provider 입력·로그인/로그아웃·전역 설정 변경은 없다. 숨은 인터페이스와 제품 인증 지원 전체는 미검증이다.

- M-02, M-18, M-31 bootstrap 검증 계획: 자체 bridge의 listen 완료를 parent/child pipe·worker PID·고정 대화·socket identity로 확인한다. 기존 파일/소켓/링크·잘못된 endpoint/owner는 차단하고 정리는 자신이 만든 socket만 제거한다. bind 실패/무응답/CID 불일치의 예상 거절 이유를 각각 확인하며 다른 이유의 실패는 통과시키지 않는다. 실패 worker/자체 fixture 회수도 확인한다. 실제 provider 입력·제품 임의 pane 가입/복구는 별도다.

- M-02, M-18, M-31 bootstrap 결과(2026-11-09): [실제 자체 IPC 13개](evidence/phase0/antigravity-bridge-bootstrap-home.json)에서 세 실패의 예상 이유·충돌/교체 경로 보존·준비 worker 4개/실패 child 3개 회수와 자체 서버/임시 디렉터리 정리를 확인했다. [기존 장애 8개](evidence/phase0/antigravity-bridge-faults-home.json)도 worker 9개 quit/종료·강제 종료 0·자체 서버 정리를 통과했다. 모델/provider 입력 0회. native hook 전체·임의 pane 가입·제품 복구는 남았다.

- M-02, M-18, M-31 command-child 결합 계획(2026-11-10): 고정 CID와 자식 환경 CID가 다르거나 없으면 RPC 전에 거절하고, HTTP 200도 trajectory의 동일 CID/steps 구조를 확인하기 전에는 bridge를 시작하지 않는다. 자체 소유 서버의 실제 collector 자식으로 불일치/누락/판독 불가 응답의 worker·socket·등록 0개와 정상 readiness·snapshot/quit·회수를 확인한다. native hook·제품 pane 가입/복구의 전체 합격은 별도다.
- M-02, M-18, M-31 command-child 결합 결과: [수정 전](evidence/phase0/antigravity-hook-binding-initial-current.json) 환경 CID 불일치/누락·잘못된 응답 5종에서 worker 생성/등록을 재현했다. [수정 후 9개](evidence/phase0/antigravity-hook-binding-current.json)는 정상 결합·snapshot/quit/회수와 거절 8개의 worker/socket/등록 0개를 확인했다. 정상 worker 1개·자체 HTTP 서버·임시 디렉터리 정리 true, 강제 종료·helper send·모델/provider 입력은 0회다. 단위 21개도 통과했다. native hook 전체와 실제 제품 가입 UX는 미검증이다.

- M-02, M-18, M-31 등록 실패 회수 계획(c4e1c77 이후): 자체 collector의 준비된 bridge에 대해 출력 symlink/디렉터리·쓰기 오류/짧은 쓰기를 유발하고 실패 반환 전에 직접 시작한 worker가 회수되는지 확인한다. 교체된 socket과 기존 출력/링크 대상을 보존하며 부분 기록을 정상 등록으로 승격하지 않는다. 정상 등록·snapshot/quit의 회귀와 모델/provider 입력 0회도 확인한다. native hook·제품 가입/영속 복구의 합격은 별도다.
- M-02, M-18, M-31의 2026-11-11 부분 결과. 등록 실패 5종과 정상 경로를 합친 6개를 통과했다. 실패 worker 5개는 collector가 반환 전에 회수했고 실증 도구의 추가 회수는 0개다. 교체 socket·출력 링크/디렉터리·기존 기록을 보존하며 짧은 쓰기는 불완전 로그로 표시했다. 단위 25개와 대화 결합 9개도 통과했다. native hook 전체의 종료/설정 복원·제품 가입 UX는 후속 검증 항목이다. [등록 실패 6개](evidence/phase0/antigravity-hook-registration-current.json), [대화 결합 9개](evidence/phase0/antigravity-hook-binding-after-registration-current.json).

- M-18, M-31의 505b496 이후 검증 계획. hook 종료 처리의 프로세스 조회/종료·서버 종료·설정 복원 오류를 주입해 나머지 정리 단계가 실행되는지 확인한다. 조회 실패를 프로세스 종료 성공으로 표시하지 않고 변경된 설정과 확인 불가 프로세스를 보존한다. 정상 entry point·자체 tmux/worker·임시 hook 파일에서 결과와 전체 status를 대조한다.
- M-18, M-31의 종료 처리 결과. 전체 31개 검사를 통과했다. `ps` 시간 초과·signal 오류 뒤 서버 정리/원본 hook 복원을, 설정 변경 시 현재 내용 보존을 정상 main entry point의 초기 실패 경로에서 확인했다. 실제 자체 tmux 서버/worker의 정상 종료와 조회 실패 뒤 서버 종료/hook 복원·unverified 판정도 확인했다. 실제 native hook 전체의 전송/종료 통합 검증은 후속 항목이다.

- 세부 근거는 실증 기록에 둔다. [실증 기록](evidence/phase0/RESULTS.md).
- M-02, M-04, M-07, M-18, M-31의 실제 통합 부분 근거. 캐시 1.5.1의 자체 TUI에서 환경/RPC CID·readiness·bootstrap/peer/한글 초안의 입력/답변 3개씩을 확인했다. raw 종료 판정은 unverified로 보존했고, quit 응답 뒤 실제 worker/TUI 소멸과 원래 hook 상태 복원을 후속 검사로 확인했다. 추가 모델 입력 0개로 종료 관측 경합을 재현·수정했으며 자동 검사 34개를 통과했다. 실제 실행 당시 RuntimeError의 세부 분기는 미기록이다. [실제 실행](evidence/phase0/antigravity-native-integration-current.json), [후속 검사](evidence/phase0/antigravity-native-integration-postflight-current.json).
- M-02, M-17, M-18, M-31의 pane 초대 부분 근거(2026-11-11). 자체 실행 Claude 2.1.311 13개·Codex 0.167.1 13개·Antigravity 1.5.1 12개가 통과했다. 같은 cwd의 두 Claude/Codex 대화 식별·잘못된 관제탑/세션·제외/재가입 세대·조회 중 변경·실제 pane respawn/동일 socket 경로의 서버 교체를 확인했다. native ID 변경은 합성 근거 변조다. 가입 상태는 메모리 fixture이며 예약/공유 항목의 제품 보류 UI·실제 참여 명령은 미검증이다. Claude/Codex 모델 입력 0개, Antigravity 진단 입력/답변 1개씩·추가 peer 0개다. 단위/회귀 51개·자체 자원 정리·hook 복원도 통과했다. [통합 근거](evidence/phase0/pane-participation-summary-current.json).

2026-11-11 최신 부분 근거(M-02, M-17, M-18, M-19): Claude 2.1.311의 자체 TUI에서 세션 내부 참여/해제 의도·fixture 가입 세대·실제 `/clear`의 이전 결합 거절과 hooks 보존/제거/재적용을 최종 12개로 확인했다. 로컬 shell 명령 6개·provider 입력/assistant 답변 0개이며 단위 27개·자체 pane/server/임시 프로젝트 정리·전후 CLI 해시가 통과했다. 제품 registry·일반 사용자 UX와 다른 provider·`/resume`·설치 동시 쓰기/복구는 별도다. [최종 실행](evidence/phase0/claude-session-flow-current.json). [초기 미관측](evidence/phase0/claude-session-flow-initial-current.json)은 unverified로 보존한다.

2026-11-12 중간 상태(M-02, M-18, M-19): Codex 후보 코드의 합성 단위 5개를 추가해 참여 검사 32개를 통과했다. 실제 TUI 시도 3개는 shell 입력 표시 판독에서 제출 전에 중단됐으며 각 자체 pane/server/디렉터리 정리와 공유 daemon/CLI 해시 보존은 true다. 빈 줄을 제외한 최종 판독 수정은 아직 native 재실행하지 않았다. 실제 shell 자식의 현재 ID·daemon 계보와 `/new`, hooks 설치/신뢰/재적용·Antigravity 후속 경로는 미검증으로 유지한다.

2026-11-13 부분 결과(M-02, M-18): Codex 0.167.2의 자체 TUI에서 실제 shell의 현재 ID·소유 daemon 계보·프로젝트를 확인하고 참여/해제·제외/새 세대 재참여·같은 프로세스의 실제 `/new` 후 이전 결합 거절과 새 대화 명시 참여를 7개로 통과했다. 위치 선택은 정확한 현재 Git worktree 유지 항목만 허용했고 선택 메뉴에는 `/status`를 입력하지 않는 회귀를 추가했다. 최종 shell 8개·전체 시도 13개, provider 입력/assistant 응답 추가 0개다. 단위 34개·최종 소스 일치·전체 자체 자원 정리/공유 daemon 보존을 확인했다. 초기 3개 표시 실패와 이번 위치 선택 진단/실패는 unverified 이력으로 보존한다. 제품 registry·일반 사용자 참여 UX·Codex hooks 신뢰/적용/제거·Antigravity 후속과 M-19 전체는 남았다. [최종 실행](evidence/phase0/codex-session-flow-current.json), [후속 대조](evidence/phase0/codex-session-flow-summary-current.json).

2026-11-15 hooks 부분 결과(M-02, M-18, M-19): 별도 CLI 0.167.2 app-server에서 정확한 요청별 hook 신뢰·정의 변경 뒤 차단/재검토·실행 중 파일 편집 후 새 thread 적용·기존/추가 hook과 설정 보존·제거/재적용·비활성화를 11개로 확인했다. SessionStart 완료 16개와 prompt 차단 10개를 native/collector 양쪽에서 대조했다. 로컬 모델 목록 GET 11개·추론 요청 0개, 외부 provider 입력/답변 추가 0개다. 단위 42개·전역 설정 보존·소유 app-server/HTTP 서버 종료·소유 프로젝트 설정/임시 디렉터리 제거·공유 daemon 0.169.0 보존을 확인했다. CLI `/hooks` 조작·영속 신뢰/설치 복구·같은 loaded thread 갱신·공유 0.169.0의 hooks와 Antigravity는 합격 범위에 포함하지 않는다. [최종 실행](evidence/phase0/codex-hooks-runtime-current.json), [후속 대조](evidence/phase0/codex-hooks-summary-current.json).

2026-11-16 Antigravity 부분 결과(M-02, M-18, M-19): 캐시 1.5.1의 실제 `!` 자식 계보/cwd와 세션 한정 statusLine의 같은 pane/PID/시작 시각 `/clear` 전후 ID 변경을 확인했다. shell 자식에는 CID/RPC 필드가 없고 참여 승인은 미검증이다. 기존 hook 표시와 추가/제거 시 사용자 hook 파일 보존·중복 방지/충돌 거절은 확인했지만 실행 중 설정 및 `/clear` 뒤 목록 반영 4개와 hook runtime은 미검증이다. 최종 shell 2개·전체 8개, provider 입력/답변 추가 0개·단위/회귀 85개 통과·전역 설정/바이너리 보존·자체 자원 정리를 확인했다. M-02/M-18/M-19 전체를 체크하지 않는다. [최종 감사](evidence/phase0/antigravity-local-interface-current.json), [후속 대조](evidence/phase0/antigravity-local-interface-summary-current.json).

2026-11-16 재시작 부분 결과(M-02, M-18, M-19): 최초 TUI와 자체 CID의 명시 재개 3개에서 native 7개·참여 단위 53개를 통과했다. 새 프로세스의 이전 pane 결합 거절·재개 shell CID 유지·시작 전 hook 제거/재적용과 기존/추가 사용자 hook 보존을 확인했다. `enabled:false` 파일과 목록 존재는 관측했으나 비활성 실제 차단·runtime 이벤트는 미검증이다. 로컬 shell 2개·provider 입력/답변 추가 0개·소유 자원 정리/설정·바이너리 보존을 확인했다. 제품 참여·영속 installer·M-02/M-18/M-19 전체 합격은 아니다. [재시작 실행](evidence/phase0/antigravity-restart-current.json), [후속 대조](evidence/phase0/antigravity-restart-summary-current.json).

2026-11-18 runtime 검증 계획(M-02, M-18, M-19, M-31): 자체 TUI의 항상 활성인 guard만 모델 호출 직전 차단을 맡기고, 별도 관측 hook의 활성/비활성/제거/재적용 전후 실제 이벤트를 비교한다. 명시 flag·정확한 설정/소유 pane 대조 뒤 고정 입력을 한 번만 제출한다. 입력 hash·CID·계보·Stop 종료 이유와 비활성 관측의 부재/재적용 후 복귀를 확인하며, 어느 한 근거라도 없으면 미검증으로 남긴다. 사용자 hooks/전역 설정·바이너리 보존과 자체 프로세스 정리를 확인한다. runtime 관측은 인증된 RPC·일반 업무 완료·제품 참여 합격을 의미하지 않는다.

2026-11-18 runtime 부분 결과(M-02, M-18, M-19, M-31): cold 활성/비활성/제거/재적용 4개·참여 단위 61개 통과. 최종 guard 차단 입력 4개/두 실행 전체 8개이며 추가 provider 입력/답변은 0개다. SessionStart 3개·PreInvocation 4개·Stop 13개에서 현재 CID/입력 hash·계보·차단 종료를 대조했다. 비활성/제거의 owned Stop 부재와 재적용 복귀·기존/추가 fixture hook 보존을 확인했다. 잘린 로그/서버 종료 실패 시에도 원래 hook 복원을 시도하는 단위 검사를 추가했고 자체 프로세스 정리/바이너리·전역 설정 보존도 통과했다. live reload·인증된 RPC·제품 참여/영속 installer와 M-02/M-18/M-19 전체는 미검증이다. [runtime 실행](evidence/phase0/antigravity-hook-runtime-current.json), [후속 대조](evidence/phase0/antigravity-hook-runtime-summary-current.json).

2026-11-18 Claude 재개 검증 계획(M-02, M-17, M-18, M-19, M-31): 자체 TUI에서만 만든 CID를 `--resume`/`/resume`으로 명시 재개하고 새 PID·같은 프로세스의 전환을 구분한다. registry/계보·SessionStart(source=resume)·같은 CID를 대조하며 이전 PID 결합과 전환 전 가입 세대의 요청을 거절한다. 원래 CID로 복귀해도 자동 재가입하지 않고 새 세대의 명시 참여만 허용한다. 모델 응답 없는 로컬 shell과 prompt guard를 유지하며 사용자 picker/임의 CID는 열지 않는다. native 근거가 없으면 미검증으로 남긴다.

2026-11-18 Claude 재개 부분 결과(M-02, M-17, M-18, M-19, M-31): 자체 CID `--resume`과 같은 PID의 `/resume <CID>`를 native 10개로 확인했다. 이전 PID/전환 전 결합·비활성/이전 가입 세대의 요청을 controller와 실제 shell에서 거절했고 새 세대 명시 참여만 허용했다. 합성 placeholder 판독 회귀 1개를 포함한 신규 단위 6개를 추가해 참여 검사 67개 통과. 최종 shell 7개/두 실행 전체 14개·provider 입력/실제 모델 답변 추가 0개·자체 PID 6개 부재/임시 경로 제거·전역 설정/바이너리 보존을 대조했다. 최초의 합성 assistant 오분류는 raw unverified로 보존하고 정확한 토큰 0 placeholder만 별도 집계한다. 일반 picker·미관측 전환·사용자 세션/제품 registry·installer/복구는 미검증이다. [최종 실행](evidence/phase0/claude-explicit-resume-current.json), [후속 대조](evidence/phase0/claude-explicit-resume-summary-current.json).

2026-11-18 Codex 영속 설정 검증 계획(M-02, M-18, M-19, M-31): 명시한 자체 project config와 native expectedVersion만 사용해 검토한 hook key/hash를 저장한다. 새 자체 프로세스에서 같은 신뢰가 적용되는지, 변경된 정의의 이전 hash가 보류되는지, stale version 거절이 외부 변경을 보존하는지 확인한다. 응답 미관측 쓰기는 자동 재시도하지 않고 디스크/새 metadata를 대조한다. native guard 차단과 로컬 추론 요청 0개·공유 daemon/전역 설정 보존/자체 자원 정리를 대조하며 제품 installer·CLI `/hooks` 전체/전원 장애 복구는 별도로 남긴다.

2026-11-18 Codex 전제 결과: native project batchWrite가 user config 제한으로 거절됐으므로 프로젝트 API 저장/CAS는 미검증이다. 자체 파일 fixture의 저장·재시작 reload·게시 전 관측한 변경 거절·게시 뒤 ack 전 중단/재대조를 별도 기록한다. 비협조적 writer의 원자성·제품 installer·CLI /hooks를 통과시키지 않는다.

2026-11-18 Codex 최종 부분 결과(M-02, M-18, M-19, M-31): metadata/파일 8개·참여 단위 75개 통과. 새 private 프로세스의 project state 재로드·정의 hash drift·관측한 외부 수정 보존·게시 뒤 ack 전 exit 17/committed 대조와 재게시 금지·복구 중 변경 conflict 보존을 확인했다. API project 쓰기는 user config 제한으로 거절됐고, 파일의 신뢰/비활성 값도 native 승인에 반영되지 않아 일반 입력/로컬 shell·hook runtime은 실행하지 않았다. 최종 GET /v1/models 3개·추론/불명 HTTP 0개·provider 입력/답변 0개·전역 설정/공유 daemon 0.169.1 보존·자체 자원 정리를 대조했다. 제품 installer·영속 사용자 신뢰/CLI /hooks·비협조적 writer 원자성·전원 장애는 미검증이다. [실행](evidence/phase0/codex-persisted-hooks-current.json), [후속 대조](evidence/phase0/codex-persisted-hooks-summary-current.json).

## Phase 1 자동 검사 근거

2026-11-28 가짜 provider와 임시 폴더의 자동 검사 근거다. 실제 서비스·터미널의 합격이 아니며 아래 항목을 체크하지 않는다. [Phase 1 실증 기록](evidence/phase1/RESULTS.md).

- M-09 관련: 일시정지 중 새 전송 없음, 재시작 뒤 모든 탑 일시정지, 재개 뒤에도 결과 불명 시도의 재전송 없음.
- M-10 관련: 같은 대상의 여러 항목 순서, 결과 불명 5종과 재시작 복구 4경우의 재전송 0, 사용자 정리 뒤 대기열 재개, DB 재열기 뒤 대기열·규칙 복원.
- M-12 관련: 클라이언트가 모두 끊겨도 데몬이 전송을 계속함, 메인 실행부 없이 규칙 실행.
- M-23 관련: 중복 관측의 효과 한 번, 같은 ID의 다른 내용 거부, 수정 버전 충돌, 전송 시도 이후 수정 거부.
- M-24 관련: 이벤트 commit 순서 도착, 빠진 이벤트 뒤 스냅샷 재동기화, 재연결 뒤 이어 받기.
- M-34 관련: 관제탑 목록의 탑별 분리, 다른 탑의 지시가 초안을 바꾸지 않음.

## Phase 2 자동·자체 실측 근거

2026-11-28 자체 tmux 서버·테스트 폴더의 실제 CLI(Codex 0.172.0, Claude Code 2.1.326, Antigravity 1.5.19)와 가짜 CLI로 얻은 근거다. 사용자의 실제 pane·대화에서 확인한 합격이 아니므로 아래 항목을 체크하지 않는다. 사용자 확인은 Phase 8에서 한다. [Phase 2 실증 기록](evidence/phase2/RESULTS.md).

- M-02 관련: Claude는 `!wmux join`(CLI 자식·`TMUX_PANE`·registry)으로, Codex는 초대 코드와 `!wmux join --code`(rollout의 셸 명령·cwd 확인)로 결합했다. Codex 0.172.0의 `!` 명령은 공유 daemon에서 돌아 pane 정보가 없다는 것을 실측했다. Antigravity 1.5.19의 `!` 명령은 CLI 자식이고 `TMUX_PANE`은 있지만 대화 ID가 없다.
- M-03 관련: `wmux session launch`로 실행 의도를 먼저 기록하고 표식 단 pane에서 CLI를 결합했다. 같은 별칭·상대 경로는 pane을 만들기 전에 거절했다. 재시작 때 표식 있는 실행만 마저 결합하고 표식 없는 실행은 실패로 남겨 다시 띄우지 않았다(두 번 재시작해도 pane 수 그대로).
- M-04 관련: Claude는 idle에서만, Codex는 queue로 전달했다. 전달 능력 `limited`에서는 조건부 규칙을 보내지 않았다.
- M-16 관련: Claude는 같은 pane에서 재시작한 뒤 다음 지시가 이전 turn을 이어 답했고, Codex는 같은 pane에서 `codex resume` 뒤 같은 thread로 다시 짝을 맞췄다. 작업 중단은 세 서비스 모두 미지원으로 표시한다.
- M-17 관련: 재개·재시작 때 이전 세대의 미전달 지시가 `waiting_target`으로 보류됐다.
- M-19 관련: `wmux setup`은 상태 폴더·tmux 3.4 이상·CLI 버전과 로그인만 확인하고 설정을 바꾸지 않는다. 로그아웃·미설치 서비스는 초대·참여·새 세션·재개·재시작을 거절한다.
- M-31 관련: `wmux providers`가 서비스별 능력 수준(결합·관측·전달·접수 조회·중단·재개·재시작)과 이유를 보여 준다.
- Phase 8에서 사용자가 할 일: 자기 Codex·Claude·Antigravity pane에서 참여(Codex는 코드 입력 포함), 새 세션 실행, 재시작·재개의 사용감, 미지원 동작 표시를 확인한다.

## Phase 3 자동·자체 실측 근거

2026-11-28 가짜 데몬 응답, 자체 데몬, 자체 tmux 3.5a·3.8 서버와 `script`로 붙인 client로 얻은 근거다. 실제 터미널·사용자 tmux에서의 합격이 아니므로 아래 항목을 체크하지 않는다. [Phase 3 실증 기록](evidence/phase3/RESULTS.md).

- M-05 관련: 최근 답변 선택, 복사(tmux 버퍼·macOS 클립보드 경로), 다른 세션 중계 전 출처·전체 내용 확인.
- M-13 관련: 6개 크기×3입력 18조합의 실제 커서 좌표, 상태 갱신·폭 변경 중 초안·커서·읽던 위치 유지, 붙여넣기·Enter 비제출.
- M-14 관련: 목록 레이어의 `/` 검색, 접기 저장, 고정 정렬, `a` 주의 목록, 알림의 사건 종류와 한 번 알림.
- M-15 관련: 실제 팝업 끝단(키 → 팝업 → 선택 → 그 client만 이동, Esc는 이동 없음), 도움말·진단 오버레이 뒤 포커스 복귀, 사이드바 실행.
- M-34 관련: 탑 헤더·세션 행 구분, 이동 직전 가입·결합 재확인, 탑 전환 때 초안 분리, 3.8 공유 선택 보류와 view 이동.
- Phase 8에서 사용자가 할 일: Ghostty에서 한글 조합 중 표시와 F5/Ctrl+S, 개발자 환경 키(`prefix + C-p`, ccmux는 `prefix + F12`로 이동)로 팝업 열기와 이동, macOS 클립보드 붙여넣기, 알림 표시를 확인한다.

## Phase 4 자동·자체 실측 근거

2026-11-28 가짜 계획기·자체 데몬과 실제 메인 CLI(Claude Code 2.1.326, Codex 0.172.0, Antigravity 1.5.19)의 테스트 문구로 얻은 근거다. 실제 사용에서의 합격이 아니므로 아래 항목을 체크하지 않는다. [Phase 4 실증 기록](evidence/phase4/RESULTS.md).

- M-01 관련: 세 서비스 메인이 자연어 요청을 정확한 계획으로 돌려줬고, Claude 메인의 제안을 확인해 실제 등록 ID를 받았다. 메인의 말만으로 등록되지 않는다.
- M-07 관련: 사용자 완료 확인이 "완료 후" 규칙을 충족하고 그 답변을 자료로 고정한다.
- M-10·M-11 관련: 메인 오류·로그아웃·사용 한도·실행 중 데몬 종료에서도 직접 지시와 등록된 규칙이 그대로다.
- M-30 관련: 모호하면 되묻기, 상태에 맞지 않는 계획은 전체 거절, 같은 동작은 하나, 확인 뒤 상태가 바뀌면 아무것도 등록하지 않음, 규칙을 무시하라는 입력에 동작 0·도구 0.
- M-33 관련: 로그아웃·미설치 메인은 관제탑을 만들 수 없고, 사용 한도 중에는 메인을 부르지 않는다.
- Phase 8에서 사용자가 할 일: 실제 관제탑에서 메인을 고르고 자연어로 조건부 지시를 맡겨 제안·확인·전달을 확인한다.

## Phase 5 자동·자체 실측 근거

2026-11-29 가짜 provider·가짜 에이전트와 실제 CLI(Codex 0.172.0, Claude Code 2.1.326)로 얻은 근거다. 실제 사용에서의 합격이 아니므로 아래 항목을 체크하지 않는다. [Phase 5 실증 기록](evidence/phase5/RESULTS.md).

- M-06 관련: 공유 OFF에서 사용자 규칙·중계는 되고 에이전트끼리의 `tell`·`peers`·`inbox`는 거절된다.
- M-08 관련: 공유 ON에서 `peers`로 서로의 상태를 보고 `tell`·`inbox`로 메시지를 주고받는다. 왕복 한도에서 멈추고 이유가 기록된다. 실제 Codex가 에이전트 메시지에 답하고 스스로 `tell`로 답하려 했다.
- M-09 관련: 일시정지 중 자동 전달은 멈추고 일시정지 뒤 사용자가 보낸 지시는 나간다. 재개하면 순서대로 이어 간다.
- M-10 관련: 재시작 뒤 이전 지시는 재개까지 기다리고 결과 불명은 그대로다.
- M-17 관련: 제외하면 그 세션의 미전달 자율 메시지는 취소되고 사용자 지시는 보류된다.
- M-32 관련: Codex 승인 화면 중 queue 항목은 섞이지 않고 승인 뒤 실행된다. Claude 권한 확인 중에는 보내지 않는다.
- Phase 8에서 사용자가 할 일: 실제 관제탑에서 공유를 켜고 두 에이전트가 `wmux tell`로 주고받는 것과 한도·일시정지를 확인한다.

## Phase 7 자동·자체 실측 근거

2026-11-29 테스트 강화(M-04·M-07·M-09·M-10·M-17·M-18·M-23·M-31 관련). 상세는 [Phase 7 근거](evidence/phase7/RESULTS.md).

- M-18 관련: 자체 tmux의 실제 Codex 0.172 TUI에서 참여 뒤 `/new`를 실행하고 보낸 지시가 옛 thread에서 화면에 보이지 않게 실행됐다(모델 1회, 결함 DC-47). 같은 과정을 모델 없이 다시 실행해 공유 daemon이 옛 thread를 20초 동안 열어 두고 pane 제목도 바뀌지 않음을 확인했다. Claude `/clear`(세션 ID 변경)와 끝난·PID가 재사용된 CLI에는 보내지 않는 것을 검사로 고정했다.
- M-10·M-23 관련: 확정 전 DB 실패 3곳에서 아무것도 보내지 않고 반쯤 남은 기록이 없다. 결과 기록 실패 3곳(각각 provider 기록 조회 있음·없음)에서 다시 보내지 않고 복구가 접수·결과 불명으로 정리한다. 실제 데몬은 기록 실패에 멈추고 다시 시작하면 일시정지로 열려 접수로 정리했다.
- M-09·M-04 관련: 대기열에서 고른 뒤 확정 전에 제외·일시정지·수정·취소·CLI 입력·재참여가 들어오면 그 회차에 보내지 않고, 이후에는 각 동작의 규칙대로만 보낸다. 전송 중 제외해도 결과가 남는다.
- M-17·M-31 관련: 16MB가 넘는 rollout, 교체된 rollout·transcript, 16MB를 넘는 한 줄, 깨진·너무 큰 요청 프레임. Codex rollout 줄·Claude 기록 줄·메인 계획 응답·줄 읽기의 퍼즈 검사.

## Phase 6 자동 검사 근거

2026-11-29 자동 검사(M-19·M-20·M-21·M-34 관련, 사용자 Homebrew 설치·Release 없음). 상세는 [Phase 6 근거](evidence/phase6/RESULTS.md).

- M-20 관련: `scripts/release.sh`의 묶음 두 개와 checksum이 formula와 맞고, formula가 `ruby -c`·`brew style`을 통과한다. 풀어 낸 실행 파일이 `/usr/bin:/bin:/usr/sbin:/sbin` PATH와 새 상태 폴더에서 데몬을 띄우고 tmux를 찾으며, 상태 폴더·DB가 0700·0600이다. 실제 tap 설치·`brew audit`·`brew services`는 M-20에 남긴다.
- M-21 관련: v1 스키마 DB를 현재 스키마로 올리면 자료가 그대로이고 v1 사본이 `backups/`에 0600으로 생긴다. 다시 열면 사본을 더 만들지 않는다. 다른 버전의 데몬에 붙은 클라이언트는 재시작을 안내한다. 실제 구버전 설치본에서의 업데이트는 M-21에 남긴다.
- M-34 관련: 사용자 설정 파일에 ccmux의 `prefix + C-p`가 있으면 `keys install --key C-p`가 `--yes`로도 거절되고 tmux 키·파일이 그대로다.
- 인증값: 가짜 Claude peer 토큰과 로그인 출력의 이메일이 전송 뒤 상태 폴더 어느 파일에도 없다.

## Phase 8 자체 실측 근거

2026-11-29 v0.1.0 코드, 자체 tmux 서버와 테스트 폴더(사용자 세션·설정은 쓰지 않음). 상세는 [Phase 8 근거](evidence/phase8/RESULTS.md).

- 실측 9개 재실행 통과(M-01·M-02·M-03·M-07·M-08·M-17·M-22·M-24 관련). 세 서비스 통합 시나리오 통과(M-04·M-05·M-06·M-09·M-10·M-11 관련): 직접 지시, 응답 후 규칙, 일시정지 보류·재개, 중계, Antigravity 거절 이유, 데몬 재시작. 이 항목들의 체크는 사용자 환경 확인 뒤에 한다.

## Phase 8 사용자 확인 순서

2026-11-29 `v0.1.0` 사전 공개 뒤. 위에서부터 차례로 하고, 각 줄의 결과(된다/안 된다와 화면)를 알려 주면 판정과 근거를 기록한다. 사용자 설정 파일은 6번에서 사용자가 승인한 뒤에만 바꾼다.

1. 설치(M-20): `brew install --ignore-dependencies superlucky84/tap/wmux`(2026-11-29 기준 설치된 tmux 3.5a가 brew 최신 3.8보다 낮아, 그냥 설치하면 tmux도 올라간다. 평소 버전으로 확인하려고 유지한다) → `wmux version`(0.1.0, go1.27.4) → `brew test wmux` → `brew audit --strict wmux`.
2. 데몬과 진단(M-19·M-20): `brew services start wmux` → `wmux daemon status` → `wmux setup`(tmux 3.5a, Codex·Claude·Antigravity 버전과 로그인).
3. 관제탑과 참여(M-01·M-02): `wmux tower create 테스트 --main-provider claude` → 평소 쓰는 Codex·Claude pane 하나씩을 `wmux session candidates`·`invite`로 초대(Codex는 안내되는 `!wmux join --code …`를 그 CLI에서 실행).
4. 관제탑 화면(M-13·M-15): Ghostty에서 `wmux ui` → 입력창에 한글 조합(ㅎ→하→한)이 편집 위치에 바로 보이는지, 여러 줄·줄 중간 편집·창 크기 변경, `!A 짧은 지시`를 `Ctrl+G` 뒤 `s`로 전송하고 답변 확인, 복사한 답변을 다른 앱에 붙여 넣어 원문과 대조, 마우스 드래그·휠 확인.
5. 목록 레이어(M-34·M-35): `wmux keys install`(기본 `prefix + v`) → 팝업의 `n`으로 생성 → `Enter`로 관제 화면 → `Ctrl+G` 뒤 `i`로 초대. 검색·접기·선택·Enter 이동·Esc 취소와 탑별 초안 복원, 다른 화면이 같은 window를 볼 때의 보류 안내도 확인한다.
6. 개발자 환경 호출 키(승인 필요): `~/.tmux.conf.local`을 백업한 뒤 ccmux를 `prefix + F12`로, wmux를 `prefix + C-p`로 옮긴다. 승인하면 에이전트가 백업·변경·되돌리는 방법을 함께 준비한다.
7. 실제 tmux 설정(M-34): 평소의 `detach-on-destroy`·`destroy-unattached`·hook 그대로 목록 호출·이동·view 정리.
7-1. 확인 전송(DC-48): Claude 세션에 `Ctrl+G` 뒤 `t`로 "응답 후" 규칙을 걸고 기준 세션이 답하면 tmux 알림과 대기열의 "확인 필요(s)"가 보이는지, `s`로 보내지는지.
7-2. 복사하고 이동(DC-48): `wmux ui`에서 `!G 글`(Antigravity)을 보내면 "복사하고 이동"이 뜨고, Enter 뒤 G가 골라진 목록이 열리며, Enter로 이동해 붙여 넣을 수 있는지.
8. Codex 대화 전환(M-18, DC-47): 참여한 Codex pane에서 `/new` 뒤 `wmux send` → 보내지 않고 대기열에 이유가 보이는지.
9. 업데이트(M-21): 다음 판이 나오면 `brew upgrade wmux` → `brew services restart wmux` → 관제탑·별칭·기록이 그대로인지.

## 첫 대체 버전

### M-01. 메인 에이전트 선택과 자연어 지시

Refs: RQ-01, RQ-21, RQ-23, UC-10

- [ ] 지원 서비스와 사용 가능한 모델을 선택해 관제탑을 생성한다. 메인에게 지시하고 실제 등록 ID와 처리 상태를 확인한다.
- 합격 기준: 선택한 provider·모델로 동작하며, 실제 등록 없이 성공 문장만 출력하지 않는다. 서비스별 지원 수준과 인증 실패가 구분된다.

### M-02. 이미 열린 세션 초대와 같은 대화 결합

Refs: RQ-02, RQ-03, RQ-12, RQ-13, RQ-15, UC-01, UC-05, UC-07

- [ ] Claude·Codex·Antigravity 각각 이미 실행 중인 테스트 대화를 관제에서 초대하고, 기존 pane에서 참여하는 흐름도 확인한다.
- [x] Claude 자체 TUI의 로컬 참여·해제 명령에서 tmux 환경과 실제 부모 계보를 대조한다. 관제 초대와 같은 native 결합·가입 세대를 확인하고 제외/재참여 뒤 이전 요청을 거절한다. 실제 `/clear` 이후에는 새 대화를 명시적으로 참여시킨다. 임시 가입 fixture와 제품 기능의 합격을 구분한다.
- [ ] Codex 공유 daemon/Antigravity 자체 TUI의 실제 로컬 명령에서 대화 ID·실행 주체·소유 endpoint를 대조한다. TUI와 명령 실행 주체가 다르면 그 관계를 별도로 입증한다. 실제 새 대화 전환 뒤 오래된 참여를 거절하고 새 가입 세대의 명시 참여를 확인한다.
- [ ] Antigravity `!` 자식에서 CID/연결 필드의 실제 제공 여부를 확인한다. 과거 hook CID를 대신 주입하지 않고 부모 계보·현재 cwd·소유 RPC CID와 결합한다. `/clear` 뒤 새 CID 미관측은 미검증으로 남기며 모델 prompt로 보완하지 않는다.
- [ ] Antigravity 자체 TUI의 종료를 확인한 뒤 hook을 비활성화/제거/재적용하고 새 프로세스의 native 목록을 대조한다. 같은 실증에서 만든 CID만 `--conversation`으로 재개하고 새 PID/시작 시각의 이전 pane 결합 거절을 확인한다. 파일 값/목록 표시를 실제 hook 실행으로 간주하지 않는다.
- [ ] Codex 공유 daemon에서 같은 cwd의 테스트 pane 두 개를 열고, pane의 명시적 대화 ID와 PID·시작 시각으로 결합한다. 선택한 thread만 조회·전달·보관하며 다른 pane·사용 중인 세션과 daemon은 유지되는지 확인한다.
- 합격 기준: 원래 대화·pane과 같은 대상으로 결합되고 선택하지 않은 세션 내용은 수집하지 않는다. 새 대화로 복제해 연결한 것으로 표시하지 않는다.

### M-03. 프로젝트 루트를 지정한 새 세션

Refs: RQ-03, RQ-16, RQ-17, UC-08

- [ ] 서로 다른 프로젝트 경로로 새 세션을 실행한다. 존재하지 않거나 접근 불가인 경로와 실행 후 등록 실패도 확인한다.
- 합격 기준: 선택한 실제 디렉터리에서 원래 CLI가 실행되고 올바른 관제 대상에 등록된다. 실패 시 다른 경로로 대체하거나 같은 세션을 중복 실행하지 않는다.

### M-04. 직접 CLI 입력과 관제 지시의 병행

Refs: RQ-04, RQ-05, RQ-12, RQ-13, RQ-14, UC-05, UC-06

- [ ] 기존 CLI의 작업 중·질문 대기·한글 작성 중·여러 줄 붙여넣기 중에 관제 지시와 후속 지시를 등록한다. 세 provider별로 확인한다.
- [ ] Claude 확장 fixture에서 origin.msg_id·verifiedPeerPid를 전송 시도와 대조하고 native user UUID·parentUuid·end_turn을 확인한다. 초안 원문을 직접 제출한 뒤 작업 중 peer 지시를 전달해 현재 응답과 다음 응답의 순서·native turn 구분을 확인한다.
- 합격 기준: 원래 입력을 지우거나 섞지 않고 같은 대화 맥락으로 이어진다. 안전한 전송을 확인할 수 없는 경우 자동 전송하지 않고 상태·대안을 표시한다.

### M-05. 최근 답변 선택·추가 지시·복사·출처

Refs: RQ-18, RQ-19, RQ-20, RQ-30, UC-09

- [ ] 최근 답변 한 개와 여러 개를 각각 선택하고 메모를 추가해 전달한다. 한글·여러 줄·긴 답변을 복사해 다른 편집기에 붙여넣는다.
- 합격 기준: 선택한 내용과 메모만 전달·복사되며 출처와 추가 지시가 구분된다. 잘림·누락·조회 불가를 알 수 있다.

### M-06. 공유 OFF의 독립 관제와 명시적 전달

Refs: RQ-08, RQ-09, RQ-10, RQ-11, RQ-18, RQ-22, UC-04, UC-09

- [ ] 공유 OFF로 A와 C를 관리하고 상대 정보 조회·자율 대화를 시도한다. 사용자 수동 중계와 지정한 조건부 전달은 별도로 실행한다.
- 합격 기준: 자동 공유·자율 대화는 차단되고 사용자 지정 자료·대상으로만 중계·규칙이 실행된다. 이를 전체 상대 목록 공개나 공유 ON으로 확대하지 않는다.

### M-07. 업무 완료와 응답 종료·대기·실패 구분

- 2026-11-23 Phase 0 계획. 사용자 입력 경로에서 해당 작업과 답변 원문을 확인한 기록을 남긴다. 다른 주체/경로의 요청, 답변·세대 변경, 오래된 화면, 알려진 권한 대기와 배경 실행에서 보류한다. 상태가 불명인 작업은 확인한 원문과 불명 상태를 함께 유지한다. 동시·중복 요청과 rollback에서도 확인 기록을 한 번만 저장하고 예약은 실행하지 않는다.
- 2026-11-23 부분 결과. 자체 SQLite 33개 사례에서 정확한 사용자 확인 기록과 상태 불명을 함께 보존했다. 오래된 화면과 권한 철회·다른 결합·알려진 대기와 배경을 거절했고, 연속 관측이 없으면 기존 규칙이 보류되어 전달 자료는 0건이었다. 실사용 사용자 확인 UI 및 전달은 미체크다. [결과](evidence/phase0/manual-completion-current.json).

- 2026-11-20 Phase 0 추가 계획: 자체 SQLite에서 답변/명시 완료 근거·정확한 run/native/세대/기준/hash·보고 뒤 idle/백그라운드·예약 0을 대조한다. 단순 응답/완료 문구·정보 부재·질문/권한/오류/배경 잔존·빠진/충돌 이벤트는 보류한다. 순서가 뒤집힌 이벤트/정확한 중복은 한 개의 고정 답변 자료만 생성하고, 다른 작업의 최신 답변으로 교체하지 않는다. transaction 실패·재열기에서도 완료/snapshot/자료의 부분 저장이 없어야 한다. native cursor/권한/일반 업무 완료·제품 예약/전송의 검증은 아니다. 관련 M-10, M-31.
- 2026-11-20 부분 결과: [자체 73개](evidence/phase0/completion-contract-current.json)와 같은 사례의 race가 통과했다. 24개 도착 순서·중복·재열기, 응답/완료 문구만의 미완료·질문/권한/working/오류/취소/끊김·배경/예약/순서 정보 부재, 잘못된 보고/결합과 세대 변경을 검사했다. 권한 대기 해소만으로 옛 보고를 재사용하지 않았고, 완료 답변 고정·뒤늦은 충돌 보류·세 지점 rollback 뒤 부분 저장 부재를 확인했다. 각 실행 top-level 10개/subtest 70개·Go pass event 80개이며 계약 사례는 73개다. 일반/race를 146개 독립 사례로 합산하지 않는다. provider/모델 입력·실제 전달 0개이며 M-07/M-10/M-31 전체는 미체크다. [후속 대조](evidence/phase0/completion-contract-summary-current.json).

Refs: RQ-05, RQ-06, RQ-22, UC-02, UC-11

- [ ] A에 성공·질문·권한 요청·오류·백그라운드 작업·응답만 끝난 상황을 만들고 완료 후 C로 전달하는 규칙을 확인한다.
- 합격 기준: 결합한 작업이 실제 완료된 경우만 실행된다. 그 작업의 마지막 답변이 고정되고 이후 다른 작업의 최신 답변으로 바뀌지 않는다. 완료를 입증할 수 없으면 보류 사유를 표시한다.

### M-08. 허용 범위의 공유와 자율 대화 제한

Refs: RQ-08, RQ-09, RQ-10, RQ-38, UC-03, UC-20

- [ ] 공유 허용 대상끼리 요약과 질문·응답을 교환한다. 허용 범위 밖의 대상과 설정한 왕복 한도 이후의 전송을 확인한다.
- 합격 기준: 허용한 대상에 필요한 요약·메시지만 전달된다. 한도 초과 시 대화가 멈추고 원인을 볼 수 있다.

### M-09. 자동화 일시정지·재개와 전송 중 항목

Refs: RQ-10, RQ-18, RQ-22, RQ-37, UC-20

- [ ] 예약·자율 대화가 있는 상태에서 일시정지하고 직접 지시·수동 중계를 사용한다. 전송 직전·전송 중에도 정지한다.
- 합격 기준: 새 자동 실행·전달은 보류되고 직접 조작과 진행 중 worker 작업은 유지된다. 이미 접수·전송 중인 항목을 회수됐다고 표시하지 않는다. 재개 후 권한·대상을 재확인한다.

### M-10. 여러 대기 항목과 재시작·결과 불명 복구

- 2026-11-20 항목별 후속 계획: 같은 자체 보관 thread/turn의 items/list·items/read만 사용해 clientId/입력 hash와 native item ID를 대조한다. 실제 여러 페이지/출력 지연은 관측한 경우에만 합격으로 기록하고, 합성 경계 검사와 구분한다. queue/turn/start/resume 없이 읽으며 빈 목록·지연된 내용/읽기 실패는 재전송 근거가 아니다. 읽음 revision·pagination cursor·상태 재표본을 native 원자적 전송/일관된 snapshot 보장으로 올리지 않는다. 관련 M-31.
- 2026-11-20 항목별 부분 결과: 새 단위 18개와 [실제 자기 항목 읽기](evidence/phase0/codex-item-receipt-current.json)가 통과했다. 같은 thread/turn·목록의 item ID와 정확한 ID read·clientId/전체 원문 hash, 전후 interrupted 상태를 확인했다. native는 페이지/항목 각 1개·출력 지연 flag 생략이며 여러 페이지/지연 분기는 합성 단위 근거다. 읽음 revision을 전송 CAS로 사용하지 않았고 queued ID/attempt/가입 세대 native 재관측·pending/멱등성/논리적 완료는 미검증이다. queue/start/resume/turn/쓰기 RPC 0·로컬 models GET 1개·inference/unknown 0·원래 raw 보존을 확인했다. M-10 전체는 미체크다. [후속 대조](evidence/phase0/codex-item-receipt-summary-current.json).

- 2026-11-20 Codex 추가 계획: 자체 app-server의 미실행 queue add 응답/전체 페이지에서 native queued ID·client ID·입력 hash·exact metadata를 대조한다. 새 서버에서 원래 thread/ID만 조회하고 조회 실패/빈 목록을 재제출 근거로 쓰지 않는다. 잘린/중복/상충 응답·cursor 누락/반복·잘못된 대상/attempt/세대/입력은 보류한다. queue/start/turn·외부 모델 호출 0과 검증한 자체 항목 삭제/자체 thread archive·자원/설정 보존을 대조한다. 이 검사만으로 실행 후 접수 복구·멱등성·일반 M-10 합격을 선언하지 않는다. 관련 M-31.
- 중간 결과: native add 응답 2개는 대조했지만 headless queue가 queue/start 없이 한 항목을 소비해 미실행 queue 유지/재시작 검사는 미검증이다. 원본 unverified/delete=false를 보존한다. 후속은 같은 자체 보관 thread의 clientId/입력 hash/turn 상태와 pending 목록만 읽고 start/resume/add/delete/turn 없이 대조하며 빈 목록을 미접수로 보지 않는다.
- 2026-11-20 후속 결과: 자체 parser/범위 18개·읽기 전용 5개가 통과했다. [첫 raw](evidence/phase0/codex-queue-receipt-current.json)는 add ID/입력/metadata 2개를 확인했지만 자동 소비로 live pending이 1개여서 unverified다. 첫 delete=false/두 번째 삭제와 자기 thread archive를 구분한다. [새 서버 읽기](evidence/phase0/codex-queue-receipt-diagnostic-current.json)는 같은 첫 clientId/입력 hash와 interrupted turn을 확인했으나 queue/list -32600으로 전체 unverified다. 재등록/turn RPC·외부 모델 없이 GET /v1/models 3개만 관측했다. pending 부재/미접수·native queued ID 영속/멱등성/논리적 완료는 확정하지 않으며 두 실패 flag를 보존한다. [후속 대조](evidence/phase0/codex-queue-receipt-summary-current.json).

Refs: RQ-05, RQ-22, RQ-34, RQ-35, UC-18

- [ ] 같은 대상의 여러 항목을 등록·수정·취소·재정렬한다. DB 저장과 외부 제출의 각 경계에서 테스트 데몬을 중단·재시작한다.
- 합격 기준: 항목이 조용히 덮어써지거나 사라지지 않는다. 확인된 이력을 보존하고 결과 불명 전송은 표시하되 자동 중복 전송하지 않는다. 복구 후 일시정지 상태에서 확인·재개할 수 있다.
- 2026-11-18 Phase 0 추가 계획: disposable SQLite/자체 HTTP receiver에서 claim commit 전/후·상대 접수 후 응답 유실·로컬 접수 commit 전/후를 자체 child 종료로 재현한다. 새 recovery process의 pause·단일 dispatch/attempt/native/epoch/hash receipt 결합·부재/불일치/대상 교체의 unknown 보존·POST 재시도 0개를 확인한다. 접수와 작업 시작/완료를 구분하며, 제품 대기열/일반 native provider 복구·멱등성의 합격으로 확대하지 않는다. 관련 M-09, M-31.
- 2026-11-18 부분 결과: sender/receiver의 실제 SQLite·loopback HTTP·별도 child에서 19개를 통과했고 같은 시나리오의 race 검사도 통과했다. 일반 실행은 기존 driver 5개+새 top-level 5개와 subtest 18개, race는 새 top-level 5개+subtest 18개다. 각 실행 child 68개 회수·의도한 exit 17은 18개, 실제 POST 16개/receipt GET 23개·복구 자동 재전송 0개·최종 전부 pause를 확인했다. 조회 없는 유실/다른 dispatch·attempt·native·epoch·hash·잘못된 응답/대상 변경은 unknown으로 보존했고 두 sender도 접수 한 번이었다. 일반/race는 같은 19개를 반복한 것으로 38개 독립 시나리오가 아니다. 실제 native 접수 조회/멱등성·논리적 완료/제품 대기열/전원 장애는 미검증이므로 M-10 전체는 체크하지 않는다. [실행 대조](evidence/phase0/dispatch-recovery-current.json), [후속 대조](evidence/phase0/dispatch-recovery-summary-current.json).

### M-11. 메인 AI 사용 불가 시 관제 유지

Refs: RQ-04, RQ-22, RQ-26, RQ-34, RQ-35, RQ-36, UC-19

- [ ] 메인 AI의 연결 오류·응답 지연·한도 소진을 재현하고 대상 조회·직접 지시·원래 CLI 이동·예약 관리를 수행한다.
- 합격 기준: 메인 AI의 새 응답 없이 기본 관제와 이미 등록된 규칙의 감시·전달이 동작한다. 불가능한 새 자연어 해석을 성공으로 표시하지 않는다.

### M-12. 관제 화면 종료와 데몬 수명

Refs: RQ-01, RQ-34, RQ-35, RQ-36, UC-18, UC-19

- [ ] 예약을 등록하고 TUI를 닫은 뒤 다시 연다. 메인 실행부 종료와 데몬 종료도 각각 확인한다.
- 합격 기준: 화면 종료만으로 worker나 관제 데몬이 종료되지 않으며, 재연결 시 현재 상태와 기록을 복원한다. 데몬 종료·복구는 M-10 정책을 따른다.

### M-13. 실제 터미널의 입력·스크롤·크기 변경

Refs: RQ-26, RQ-31, QG-01, QG-02, QG-03, QG-04, QG-05, UC-13, UC-16

- 2026-11-26 사용자 요청, 2026-11-28 확정: 이 항목의 사용자 직접 확인은 Phase 8에서 한다.
- 2026-11-23 후속 계획. 긴 미리보기의 마지막 줄이 보이고 `PgUp`/`PgDn`이 줄바꿈된 기록을 이동하는지 확인한다. 읽는 중 새 상태·resize·F3 왕복을 한 뒤 같은 원문 위치와 별도 초안을 확인한다. tmux copy-mode에서 한글을 선택해 복사하고 자체 버퍼 바이트 및 복귀 뒤 초안/커서를 대조한다.
- 2026-11-23 부분 결과. tmux 3.5a의 긴 미리보기 마지막 줄, 페이지 이동, 상태 갱신·resize·F3 후 읽는 위치, 한글 25바이트 로컬 버퍼 복사와 미제출 초안의 편집 위치를 확인했다. Ghostty의 실제 조합 중 표시, 마우스 조작과 OS 클립보드는 미체크다. [검증 결과](evidence/phase0/tui-history-current.json).
- 2026-11-24 Ghostty 1.4.0 자체 창을 열어 tmux에 연결했다. 실행 환경에 화면 캡처와 입력 자동화 권한이 없어 실제 한글 조합 중 표시를 확인하지 못했다. [검증 기록](evidence/phase0/RESULTS.md#ghostty-클립보드와-tmux-osc-52--2026-11-24).
- 2026-11-24 자체 PTY에서 SGR 드래그 복사 및 휠 조작 뒤 읽던 행과 한글 초안·커서가 보존됐다. 휠은 tmux copy-mode에서 동작했다. 실제 Ghostty 창의 물리 마우스 조작은 미확인이다. [PTY 근거](evidence/phase0/tui-history-mouse-current.json).

- [ ] 한글 조합·영문 혼합·여러 줄·긴 붙여넣기 중 이벤트를 발생시키고, 스크롤·포커스·pane 크기를 바꾼다.
- [x] 2026-11-06 현재 PC에서 사용자가 한글 상태의 F5·Ctrl+S 제출을 확인했다. F5·Ctrl+S·Ctrl+Enter/한글 키 이벤트 자동 검사와 Enter/paste/목록의 비제출 회귀도 통과했다. 실제 provider 전송은 없는 데모 동작이다.
- [x] 2026-11-06 사용자가 Ghostty에서 한글 조합 중 F3 열기/닫기·여러 줄 붙여넣기·크기 변경 후 초안/커서/포커스에 문제 없음을 확인했다. 자동 IME 계측이나 실제 제품/다른 터미널 검증과 구분한다. 복사/스크롤 세부는 계속 미검증이다.
- [x] 2026-11-09 실제 커서 전환 뒤 화면의 편집 표식과 `tea.View.Cursor` 셀 좌표를 6개 크기·한글/자동 줄바꿈/긴 여러 줄 18조합·연속 resize·상태 갱신·목록/포커스 중 resize와 복귀에서 대조했다. placeholder와 36×17의 대상/공유/정지 식별도 통과했다. TUI 17개 자동 검사/race/vet/build 근거이며 실제 IME 조합 표시의 통과와 구분한다. [자동 검사 근거](evidence/phase0/tui-real-cursor-home.json).
- [ ] 한글을 조합하는 동안(예: ㅎ → 하 → 한) 조합 중 글자가 입력창의 현재 편집 위치에 바로 표시되고, 확정 뒤 같은 자리에 남는다. 여러 줄·줄 중간 편집·창 크기 변경·F3 왕복 뒤에도 같다. 2026-11-06 보고한 문제에 2026-11-09 실제 커서/레이아웃/resize를 보완했으며 수정한 `./bin/wmux-tui`의 Ghostty 확인을 요청했고, 2026-11-28 사용자 결정으로 제품 TUI에서 Phase 8에 확인한다. 위 자동 검사를 실제 조합 표시의 합격으로 쓰지 않는다. 원인 추정과 개선 방향은 DESIGN의 한글 조합 표시 분석을 따른다.
- 합격 기준: 작성 중인 내용·커서·포커스·읽던 위치가 보존되고 의도치 않게 제출되지 않는다. 조합 중인 글자는 실제 편집 위치에 표시된다. 좁은 화면에서도 대상과 공유·정지 상태를 식별한다.

### M-14. 검색·그룹·주의 목록·알림

Refs: RQ-06, RQ-07, RQ-27, RQ-28, UC-13, UC-14

- [ ] 여러 프로젝트의 진행·대기·완료 세션을 검색·필터·그룹으로 탐색하고 질문·권한·완료 이벤트를 발생시킨다.
- 합격 기준: 작업 요약·상태와 알림의 대상·사유가 일치한다. 표시 그룹을 바꾸는 것으로 공유 권한이 바뀌지 않는다.

### M-15. 팝업·사이드바·도움말과 클립보드

Refs: RQ-26, RQ-30, RQ-31, UC-09, UC-13, UC-16

- 2026-11-26 사용자 요청, 2026-11-28 확정: 이 항목의 사용자 직접 확인은 Phase 8에서 한다.
- 2026-11-24 부분 결과. Ghostty terminfo를 적용한 가상 PTY에서 tmux 3.5a의 OSC 52를 디코딩해 합성 한글 33바이트 원문을 확인했다. 실제 Ghostty 창을 사용한 시험에서 macOS 일반 클립보드의 합성 텍스트는 발견하지 못했다. [PTY 근거](evidence/phase0/tmux-clipboard-wire-current.json), [실제 창 근거](evidence/phase0/ghostty-clipboard-current.json).
- 2026-11-24 자체 PTY에서 마우스 드래그 원문 25바이트를 tmux 로컬 버퍼에서 확인했다. 복사 뒤 초안과 편집 위치는 유지됐다. [마우스 근거](evidence/phase0/tui-history-mouse-current.json).
- 2026-11-25 고유 이름의 AppKit 테스트용 클립보드에서 타입 선언만으로 변경 카운터가 움직였고 원문은 데이터 쓰기 뒤에 읽혔다. 실제 세션의 전달 여부는 대상 클립보드에서 테스트 텍스트를 읽어 판정한다. [AppKit 근거](evidence/phase0/ghostty-pasteboard-lifecycle-current.json).
- 2026-11-25 Ghostty 1.4.0의 클립보드 쓰기를 거부로 설정했다. tmux copy-mode의 `external`과 `off`에서의 명시적 `set-buffer -w`는 거부 로그 한 건씩을 남겼다. `off`에서 일반 copy-mode와 `-w` 없는 저장은 로컬 버퍼에 기록됐고 거부 로그는 없었다. [실제 Ghostty 근거](evidence/phase0/ghostty-clipboard-policy-current.json).
- [ ] tmux에서 팝업·사이드바를 열고 대상 이동·미리보기·답변 복사·도움말을 사용한다.
- 합격 기준: 같은 관제 상태를 보고, 단축키·복사 조작이 대상이나 입력 내용을 바꾸지 않는다. 지원하지 않는 클립보드 환경을 구분해 표시한다.

### M-16. 작업 중단·세션 재개·재시작

Refs: RQ-06, RQ-13, RQ-29, UC-15

- [ ] 서비스별 지원 동작으로 작업을 중단하고 기존 대화를 재개·재시작한다. 실패한 재시작도 확인한다.
- 합격 기준: 같은 맥락과 올바른 대상 결합을 확인할 수 있고, 미지원 동작은 구분된다. 재시작 실패로 중복 worker가 생기지 않는다.

### M-17. 제외·재초대와 이전 전송 차단

Refs: RQ-02, RQ-10, RQ-15, RQ-34, UC-07

- [ ] 예약·공유 메시지가 남은 A를 제외한 뒤 같은 대화 또는 재사용된 pane을 다시 초대한다.
- 합격 기준: 기존 CLI는 계속 사용할 수 있다. 이전 가입 세대의 미전달 항목이 자동 실행되지 않으며 보류 항목·이유가 보인다.

### M-18. tmux 서버·pane 재사용·대상 바뀜

- 2026-11-11 부분 결과: 세 provider의 자체 pane에서 실제 respawn/서버 재시작 뒤 오래된 초대를 거절했고 native 근거 조회 0개를 확인했다. 가입 상태와 native ID 변조는 fixture 검사이며 제품 별칭/가입 저장·모든 서버 연결 실패 분기의 전체 합격은 아니다. [38개 실행 결과](evidence/phase0/pane-participation-summary-current.json).

Refs: RQ-02, RQ-04, RQ-13, RQ-26, UC-01, UC-13

- [ ] 테스트 tmux 서버를 명시하고 pane을 종료·재사용하거나 provider 프로세스를 바꾼다.
- [ ] 참여한 Codex pane에서 `/new`·`/resume`으로 대화를 바꾼 뒤 지시를 보낸다. 합격 기준: 보내지 않고 대기열에 "Codex 화면에 이 대화가 보이지 않습니다"가 보인다. 다시 참여하면 보낸다(2026-11-29 자체 pane에서 확인, 사용자 환경 확인은 Phase 8).
- 합격 기준: 오래된 별칭·pane 결합으로 새 프로세스에 지시하지 않는다. 서버 연결 불가를 빈 정상 목록과 구분한다.

### M-19. 초기 설정·진단과 기존 설정 보존

Refs: RQ-03, RQ-24, RQ-32, UC-16

- [ ] 정상 설치, CLI 누락, hooks 미설정, 적용 대기, tmux 연결 실패를 확인한다. 기존 사용자 hooks가 있는 설정에서 setup과 제거를 수행한다.
- [x] 자체 Claude 프로젝트에서 hooks 추가·중복 설치·실행 중 적용 관측·제거·재설치를 확인한다. 설치 중 추가된 사용자 설정과 hook을 제거 뒤에도 보존하고, 기억한 설치 내역의 수정/누락/중복된 소유 handler와 잘못된 설정은 충돌로 남긴다. 파일 저장만으로 적용 완료를 표시하지 않는다.
- [x] 자체 Codex 0.167.2 app-server의 요청별 신뢰 경로에서 미신뢰 보류·정확한 hash 실행·변경 후 재검토·제거/재적용과 기존 설정 보존을 확인한다. 소유 loopback provider와 native prompt 차단을 대조하며 CLI의 영속 신뢰 UX와 구분한다.
- 합격 기준: 원인·조치가 구분되고 wmux 소유 항목만 변경한다. 기존 설정과 대화를 지우지 않는다.

### M-20. Homebrew 설치

Refs: RQ-24, RQ-32, UC-12

- [ ] (2026-11-29 `v0.1.0` 사전 공개로 실행 가능) Release를 낸 뒤 `brew install superlucky84/tap/wmux`, `wmux version`, `brew test wmux`, `brew audit --strict wmux`, `brew services start wmux`, `wmux setup`을 실행한다(2026-11-29 공개 경로로 바꿈, IC-13).
- 합격 기준: 공개 tap으로 설치되며 인증값이 formula·출력·설정 DB에 남지 않는다. launchd로 뜬 데몬이 tmux와 에이전트 CLI를 찾는다. 필요한 외부 CLI와 미설치 상태가 진단된다.

### M-21. 업데이트와 저장 자료·실행 세션 보존

Refs: RQ-25, RQ-34, RQ-35, RQ-37, UC-12, UC-18

- [ ] 예약·전송 중 항목·설정이 있는 구버전에서 업데이트한다. 구버전 클라이언트 접속과 마이그레이션 실패도 확인한다.
- 합격 기준: worker를 임의로 재시작하지 않고 설정·별칭·예약·기록을 보존한다. 전송 결과를 확인하고 일시정지 상태로 복구하며 호환 오류가 표시된다.

### M-22. 권한·질문 대기와 지시의 구분

Refs: RQ-04, RQ-14, RQ-28, RQ-35, UC-06, UC-14

- [ ] 대상이 권한 또는 질문을 기다릴 때 일반 지시·중계·조건부 메시지를 등록한다.
- 합격 기준: 일반 텍스트가 승인·거절 키처럼 입력되지 않는다. 대기 사유와 지시의 보류 상태를 확인하고 원래 CLI에서 조치할 수 있다.

### M-23. 중복·역순 이벤트와 수정 경합

Refs: RQ-14, RQ-22, RQ-34, RQ-35, UC-06, UC-18

- [ ] 같은 완료 이벤트를 반복·역순 재생하고, 제출 직전에 작업을 수정하거나 직접 CLI 지시를 넣는다.
- 합격 기준: 오래된 관측 세대가 새 지시를 완료시키거나 중복 실행시키지 않는다. 처리 불명·경합은 기록과 상태로 구분된다.

### M-24. 클라이언트 재연결과 관제 요약·기록

- 2026-11-23 Phase 0 계획. 자체 SQLite에서 연결 중 누락한 이벤트를 스냅샷과 그 뒤의 범위 조회로 복구한다. 읽기 중 쓰기와 복구 중 새 이벤트를 넣고, 같은 작업·세대의 전체 순서와 내용이 확인된 경우에만 갱신한다. 누락·충돌·다른 세대·늦은 대기 이벤트에서 완료를 보류하는지 확인한다. 제품 화면과 실제 provider 스트림은 별도로 검수한다.
- 2026-11-23 부분 결과. 자체 SQLite의 동일 28개 사례가 일반/race에서 통과했다. 읽기 중 이벤트를 추가하거나 삭제해도 진행 중 스냅샷이 유지됐고, 새 읽기의 공백과 새로 관측한 뒤 순번을 검출했다. 놓친 대기·배경 이벤트가 옛 보고의 완료를 막았고 새로운 보고와 후속 상태로만 복구했다. 실제 재연결 화면과 native 스트림 합격은 미체크다. [결과](evidence/phase0/observation-recovery-current.json).

Refs: RQ-01, RQ-06, RQ-07, RQ-35, UC-01, UC-18

- [ ] 이벤트 연결을 끊고 다시 연결하며 표시 상태·작업 요약·전달 기록을 확인한다. 클라이언트와 메인 스트림의 오류도 구분한다.
- 합격 기준: 스냅샷으로 현재 상태를 복원하고 빠진 이벤트가 영구 누락되지 않는다. 메인 출력이 통신 메시지로 잘못 해석되지 않는다.

### M-30. 자연어 해석과 사용자 위임 범위

Refs: RQ-04, RQ-21, RQ-22, RQ-35, UC-10, UC-11

- [ ] `!A` 직접 지시, 완료 후 전달, 모호한 대상·업무, 잘못된 구조화 명령을 확인한다. 인계 원문 안의 지시와 실제 사용자 추가 지시를 구분한다.
- 합격 기준: 없는 대상을 추측해 실행하지 않고 실제 등록 결과를 보여준다. peer 또는 인용 원문이 사용자 위임으로 승격되지 않는다.

### M-31. 서비스 기능·버전·출력 불명 처리

- 2026-11-23 운영 판정. 지원 버전의 기존 CLI에서 대상·입력·초안 보존과 접수 대조가 함께 검증될 때까지 자동 전달을 보류한다. 확인한 항목을 조회하거나 원래 CLI로 이동할 수 있다. 쓰기 이후 결과 불명과 제출 전 차단을 구분하며, 재개·재시작·재로그인이 불명 시도를 자동 재전송하지 않는지 확인한다. [운영 기본값](DESIGN.md#58-서비스별-운영-기본값).

- 2026-11-23 Antigravity ACP 검사. 공개 stdio 협상이 재개 능력을 표시하는지 확인하고, 같은 workspace의 실행 중 자체 TUI에서 관측한 CID의 재개 응답을 대조한다. 프롬프트와 전체 세션 목록 없이 수행한다. 별도 자식의 재개 응답만 얻은 경우 기존 TUI의 인증 연결 판정은 보류한다.
- 2026-11-23 부분 결과. 캐시 1.5.1의 ACP v1 협상과 자체 CID 재개를 확인했다. 같은 CID가 응답에 있었으며 원래 TUI의 PID/CID와 idle이 유지됐다. 프롬프트 제출 0건이다. 두 화면의 상태 공유·기존 TUI 인증 연결·자동 전달은 미검증이다. [최종 실행](evidence/phase0/antigravity-acp-resume-current.json).

- 2026-11-23 Claude 재개 후 수신 검사. 테스트 peer 입력 한 건의 CID·origin.msg_id·송신 PID·native user UUID·입력 해시와 로컬 고정 답변 연결을 기록한다. 종료 후 새 PID에서 같은 CID의 재개를 확인하고 이 값을 그대로 대조하며 재개 뒤 쓰기와 loopback 메시지 요청이 모두 0인지 확인한다. 누락·중복·내용 변경·답변 연결 불일치는 보류한다.
- 2026-11-23 부분 결과. Claude 2.1.323의 동일 CID·새 PID에서 수신과 답변의 식별자·해시가 보존됐고 재개 뒤 전송과 메시지 요청은 각각 0건이었다. 10개 회귀로 다른 대상·중복·본문 변경·누락·잘못된 답변 연결을 확인했다. M-10·M-31 전체 판정은 열어 둔다. [최종 실행](evidence/phase0/claude-peer-resume-current.json).

- 2026-11-20 근거 감사 계획: 서비스별 native 원본/버전과 실제 검사 소스에서 제출 ID·답변 결합·재접속 receipt·중복 제거·상태 경합·완료·일관된 snapshot/cursor 근거를 나눈다. allowlist/field 이름만의 기능, helper 종료 0·텍스트 marker·Stop·자체 DB 계약을 native 지원으로 올리지 않는지 대조한다. 원본 실패/미검증과 이전 summary hash를 보존한다.
- 2026-11-20 감사 결과: [표/원본 대조](evidence/phase0/provider-support-current.json)에서 18개 보존 보고서와 소스 4개를 확인했다. 30개 지원 셀은 제한 14개·미검증 16개이며 새 native 검사 개수가 아니다. 버전별 queue/ID/답변·재개·hook/신뢰 경계와 자체 계약을 분리했다. Codex queue/list 허용 목록은 호출 성공이 아니고 clientId는 멱등성 증명이 아니며, Claude waiting 흡수·Antigravity marker/구조화 ID 부재와 raw unverified를 유지한다. 미검증은 기능 부재가 아니며 일반 자동 전달 출시 자격/IC-15·M-31 전체는 미확정·미체크다. 새 CLI/모델/전송 0개. [후속 대조](evidence/phase0/provider-support-summary-current.json).

Refs: RQ-03, RQ-06, RQ-13, RQ-14, RQ-29, UC-05, UC-15

- [ ] 미지원 버전·낯선 출력·잘린 이벤트·응답 조회 불가와 연결 능력 저하를 확인한다.
- [ ] 공유 관측 연결에 다른 thread·식별 불가의 승인 요청과 이벤트를 섞는다. 확인된 fixture 밖의 조회·제출·보관 RPC도 시도한다.
- 합격 기준: 해당 기능이 불명·제한으로 표시되고 idle·전달 성공으로 바뀌지 않는다. 검증되지 않은 키 입력 경로가 자동 전달의 합격 근거로 쓰이지 않는다.

### M-32. 공유 정책 전환과 전송 시점 재검사

Refs: RQ-08, RQ-09, RQ-10, RQ-11, RQ-18, RQ-22, RQ-37, UC-03, UC-04, UC-20

- [ ] 자동 메시지가 대기 중일 때 공유를 OFF로 바꾸거나 대상을 제외한다. 명시적 사용자 규칙·수동 중계도 함께 둔다.
- 합격 기준: 아직 미전달인 자동 메시지는 새 정책에 따라 차단된다. 사용자 지정 예외는 그 범위 안에서만 유지되고, 자동화 일시정지는 사용자 규칙의 새 실행도 막는다.

### M-33. 서비스 로그인 상태 구분과 안내

Refs: RQ-23, RQ-32, RQ-43, DC-44, IC-02

- [ ] 각 서비스를 미설치·로그아웃·사용 한도 소진·정상 상태로 만들고 진단, 메인 선택, 새 세션 실행, 세션 초대를 시도한다. 사용 중 로그아웃해 전달도 시도한다.
- 합격 기준. 상태가 서비스별로 구분되고 실행할 조치가 안내된다. 로그인되지 않았거나 확인 불가인 서비스는 메인 선택에서 비활성이며 자동 전달을 보류한다. 제출 전 인증 실패는 보내지 않음, 쓰기 뒤 접수를 확인할 수 없으면 결과 불명으로 표시한다. 재로그인 후 불명 시도의 자동 재전송은 0건이다. 계정 식별 정보와 인증값은 화면·로그·DB에 남기지 않는다.

### M-34. 관제탑별 목록 레이어와 선택·복귀

Refs: RQ-12, RQ-14, RQ-26, RQ-27, RQ-31, RQ-44, UC-25, DC-45, DC-46, IC-16

- 2026-11-28 사용자 결정: 이 항목의 사용자 직접 확인은 Phase 8에서 한다. 보류 안내·허용 화면·검색·접기·정렬 정책은 [DESIGN 11.1절](DESIGN.md#111-관제탑별-목록-레이어)을 따른다. tmux 지원 범위는 3.4 이상이다(DC-13).
- 2026-11-25 별도 tmux 3.5a의 두 TUI 데모에서 팝업 취소와 선택, 호출 client만 이동, 한글 초안·커서·포커스·읽던 행, 다른 탑에 머무는 동안 상태 갱신·크기 변경, 새 PID로 바뀐 대상 거절을 확인했다. 살아 있는 데모 프로세스의 편집 상태를 확인했다. [실증 결과](evidence/phase0/tui-tower-drafts-current.json).
- 2026-11-25 현재 tmux의 `prefix`는 읽기 전용으로 대조했다. 격리 서버에서 빈 `F12`에 팝업을 연결하고 기존 `p`의 이전 창 이동을 확인했다. 실제 후보 선택과 설치·제거는 미체크다. [호출 키 실증](evidence/phase0/tmux-popup-key-current.json).
- 2026-11-25 자체 서버의 `F12`를 조회한 뒤 다른 client에서 같은 슬롯을 바꿨다. 이전 조회 결과에 따른 설치는 새 바인딩을 덮었고 제거는 교체된 바인딩을 지웠다. 실제 설치·제거를 검수할 때는 사전 조회와 적용 사이에 생긴 바인딩도 보존하는지 확인한다. [경합 결과](evidence/phase0/tmux-popup-key-races-current.json).
- 2026-11-25 두 session이 이미 그룹으로 연결된 격리 서버에서 원본의 단독·복수 client 및 같은 window의 이동을 나눠 확인했다. 원본에 두 client가 있을 때 다른 window 선택은 보류했고, 같은 window와 원본 단독 이동은 해당 호출자의 입력 대상을 확인했다. [기존 그룹 결과](evidence/phase0/tmux-preexisting-group-current.json).
- 2026-11-25 격리된 기존 그룹에 세 번째 session을 추가해 선택 독립, 공유 window 목록·크기, 생성 hook, 빈 view 명시적 제거를 대조했다. 다중 구성원 그룹의 자동 추가·정리와 실제 사용자 hook은 미체크다. [보조 세션 결과](evidence/phase0/tmux-preexisting-group-view-current.json).
- 2026-11-26 격리된 기존 그룹에서 실제 팝업으로 호출자 전용 view 합류·재사용·복귀 뒤 정리, 허용되지 않은 hook 보류, 명령 해시 허용과 변경 시 재보류, 구조를 바꾼 hook의 허용 철회, group이 없는 원본의 같은 규칙을 대조했다. 이어서 그룹·hook의 한 화면 보류, `이번만 허용`의 합류·view 정리 시 종료·구성원 변경 시 재보류, `join_existing_tmux_group` 설정의 합류·정리를 대조했다. 실제 사용자 설정·hook 환경, 다른 tmux 버전, 제품의 보류·허용 화면 표시는 미체크다. [합류 결과](evidence/phase0/tmux-existing-group-join-current.json).
- 2026-11-26 `destroy-unattached`의 네 값에서 자체 view의 생성·실제 callback 진입·복귀·정리, 원본의 다른 client가 떠난 뒤의 보류, 전역 설정 보존을 대조했다. 실제 사용자 환경의 `on` 설정은 미체크다.
- 2026-11-26 `detach-on-destroy`의 다섯 값에서 다른 사용자 session이 없어질 때 그 client가 옮겨 가는 곳을 대조했다. view로 옮겨진 경우 호출자의 재사용·진입 보류, view 보존, 그 client가 떠난 뒤 정리를 확인했다. 제품의 보류 안내는 미체크다. [옵션 결과](evidence/phase0/tmux-view-detach-on-destroy-current.json).
- 2026-11-26 tmux 3.8·3.4·3.3a에서 DC-46 probe 9종을 실행했다. 3.4는 모두 통과했고, 3.8은 `active-pane` 제거로 팝업 전 거절, 3.3a는 옵션 부족과 로컬 빌드 서버 종료가 있었다. 3.7.x는 미체크다. [버전 결과](evidence/phase0/tmux-version-matrix-current.json). [옵션 결과](evidence/phase0/tmux-view-destroy-unattached-current.json).
- 2026-11-26 tmux 3.8 격리 서버의 실제 팝업에서 공유 선택 정책을 대조했다. 다른 client가 보는 window의 선택되지 않은 pane은 보류, 아무도 보지 않는 window와 이미 선택된 pane은 호출자만 이동, 선택 뒤 다른 client가 그 window로 오면 native callback이 보류했다. 실제 사용자 환경의 3.8과 제품의 보류 안내는 미체크다. [공유 선택 결과](evidence/phase0/tmux-shared-pane-current.json).
- 2026-11-28 격리 서버에서 3.8·3.7c·3.6b·3.5a·3.4로 probe 11종을 다시 실행했다. 3.7c의 호출 키 확인은 테이블 전체 목록으로 바꾼 뒤 통과했다. 3.8에서는 modal pane이 있는 window의 다른 pane 이동 보류, modal pane 자체와 floating pane으로의 호출자 이동, 경로를 정한 뒤 열린 modal pane에 대한 native callback 보류를 확인했다. 제품의 보류 안내와 실제 사용자 환경은 Phase 8에서 확인한다. [버전 결과](evidence/phase0/tmux-version-matrix-current.json), [modal pane 결과](evidence/phase0/tmux-modal-pane-current.json).
- [ ] 여러 관제탑에 같은 프로젝트·별칭의 세션을 두고 작업 중 단축키로 목록을 연다. 그룹별 소속·메인·상태를 확인하고 접기·펼치기·검색으로 탐색한다. 빈 탑과 검색 결과 없음도 확인한다.
- [ ] 그룹 헤더 선택은 해당 관제 화면, 세션 선택은 정확한 원래 CLI로 이동하는지 확인한다. 목록에서 선택 중인 세션의 제외·종료·pane 재사용을 재현한다. 두 tmux 클라이언트 중 호출한 쪽만 이동하는지 확인한다.
- [ ] 한글·여러 줄 초안을 둔 채 레이어를 열고 검색·취소한다. 관제탑 전환 후 돌아와 각 탑의 초안·커서·포커스·읽던 위치를 확인한다. 좁은 창과 상태 갱신 중에도 반복한다.
- 합격 기준: 관제탑 소속을 명확히 구별하고 안정된 ID로 선택한다. 사라진 대상에 대한 Enter는 다른 행으로 이동시키지 않는다. 기존 초안은 다른 탑의 지시로 전송되지 않고 취소·복귀 시 복원된다. 선택만으로 세션 가입·공유·지시·승인이 실행되지 않는다.
- Phase 0 경계: 합성 자료에서 선택 의도를 미리보기로 확인한 결과는 UI 부분 근거다. 실제 조회·pane 이동·전역 키 설치·관제탑별 편집 상태 복원의 제품 합격으로 체크하지 않는다.

### M-35. macOS에서 문자 키로 관제탑 만들기와 pane 초대

Refs: RQ-02, RQ-31, RQ-44, RQ-45, UC-26, DC-49, IC-18

- 2026-11-30 자동 근거. `TestLetterShortcutsCreateTowerAndInvitePane`에서 tmux 3.8의 PTY로 관제탑 생성, 합성 `agy` 초대·이동, 교체된 프로세스의 초대 거절, 기존 F12 바인딩 공존을 확인했다. TUI 단위 검사에서 한글 이름 붙여넣기, 취소, 초안·편집 위치 보존과 Codex 코드 표시를 확인했다. 아래 사용자 확인은 평소 터미널과 실제 CLI에서 진행한다.
- 2026-11-30 Homebrew 데몬 조회 실패를 재현했다. UTF-8 로캘 없이 tmux 3.5a 서버에 요청하면 필드 구분용 탭이 `_`로 바뀌었다. 수정한 바이너리의 임시 데몬을 로캘 없이 띄워 같은 서버의 pane 95개와 실제 `agy` 후보 `%100`을 확인했다. 격리 서버의 메타데이터 회귀는 `TestMetadataWithoutAUTF8Locale`에서 검사한다.
- [ ] Ghostty와 평소 tmux 설정에서 `prefix + v`로 빈 팝업을 연다. `n`으로 이름 입력을 열어 공백 확인과 Esc 취소를 거친 뒤 한글 이름으로 만든다. 새 관제탑이 선택되고 `Enter`로 열린다. F12 또는 사용자 지정 바인딩이 설치돼 있다면 그 키도 확인한다.
- [ ] 관제 화면에 전송할 필요 없는 초안을 두고 `Ctrl+G` 뒤 `i`를 누른다. 실행 중인 `agy` pane을 고르고 별칭을 입력해 초대한 뒤 `prefix + v`의 목록에서 그 pane으로 이동한다. 초대 취소·오류 뒤에도 기존 지시 초안과 편집 위치가 보존되는지 확인한다.
- [ ] 같은 빌드의 CLI와 데몬을 사용해 초대 목록을 연다. Homebrew 배포본은 업그레이드 뒤 tmux 밖에서 `brew services restart wmux`를 실행해 데몬을 바꾼다. 팝업에 실행 중인 에이전트가 표시되는지 확인한다.
- [ ] 이미 참가한 pane이 후보에 없고, 후보를 고른 뒤 같은 pane의 에이전트 프로세스를 바꾸면 초대를 거절하는지 확인한다. `r`로 후보를 다시 읽는다. Codex는 화면에 나온 코드로 해당 pane에서 대화를 결합한다.
- [ ] 초대 직후 Codex에 지시를 등록한다. 안내는 `등록했습니다`이고 세션과 대기열에는 `대화 연결 대기`가 보인다. Codex에서 `!wmux join --code 코드`로 연결을 마친 뒤 같은 지시가 전송 준비 상태에서 처리되는지 확인한다. 대기 중 전송 시도 0회와 연결 후 중복 등록 0건이 합격 기준이다.
- [ ] `Ctrl+G` 뒤 `?`로 도움말을 열고 목록·상세·시점·진단 단축키를 확인한다. `Ctrl+G` 뒤 `Esc`로 대기만 취소하고, 영문과 한글 입력 상태에서 입력창의 초안에 명령 글자가 붙는지 확인한다.
- 합격 기준. 타워 생성부터 초대·원래 pane 이동까지 F키 없이 완료한다. 오류·취소 뒤에는 추가 등록·전송이 생기지 않으며, 설치된 호환 키와 tmux 사용자 설정이 유지된다.

### M-36. 메시지 발신·회신 맥락, 1-step pane 이동 및 관제 UX

Refs: RQ-04, RQ-06, RQ-09, RQ-18, RQ-26, RQ-46, UC-27, DC-50, IC-19

- [ ] 다른 Claude Code 세션이 여러 개 켜진 실제 환경에서 관제탑 입력창에 `"내말 들려?"`를 입력하고 `Enter`로 보낸다. 수신 Claude 세션이 내부 피어 목록을 찾거나 발신자 불명으로 멈추지 않고 해당 대화에서 바로 답변하며, 그 답변이 관제탑 가운데 타임라인과 오른쪽 `[답변]` 탭에 표시되는지 확인한다.
- [ ] `Shift+Enter`·`Alt+Enter`·`Ctrl+J`와 여러 줄 붙여넣기가 자동 제출 없이 줄바꿈으로 들어가고, 기존 `Ctrl+S`·`Ctrl+G, s`·`F5`로도 전송되는지 확인한다.
- [ ] 수동 중계(`m`)와 공유 ON 자율 대화(`wmux tell`)에서 수신 세션이 출처 별칭과 올바른 회신 방법(중계는 현재 대화 답변, 자율 메시지는 `wmux tell <발신별칭>`)을 이해하는지 확인한다.
- [ ] Claude 세션이 권한 확인 또는 질문 대기 화면에 들어갔을 때 관제탑 세션 목록·주의 수·알림에 대기가 표시되는지 확인한다.
- [ ] 관제 화면에서 `Ctrl+O`(`/go [별칭]`) 또는 `Esc` 뒤 세션 목록 `Enter`/`g`를 눌러 팝업을 거치지 않고 선택한 세션의 원래 pane으로 바로 이동하는지 확인한다. 다른 client가 같은 window를 보는 보류 조건에서는 보류 팝업이 열려 안전하게 멈추는지 확인한다.
- [ ] 관제 화면 입력창에 초안을 둔 상태에서 `Ctrl+K` 명령 팔레트(검색 후 Enter 실행), `Ctrl+N` 초대, `Ctrl+L` 목록, `/pause`·`/share` 슬래시 명령, `Esc` 입력↔세션 전환이 초안을 훼손하지 않고 2단계 조합 없이 동작하는지 확인한다.
- [ ] 팝업 `prefix + v` → `n`으로 새 관제탑을 만들 때 `Tab`/`↓`와 `←→`로 메인 에이전트(`Claude`·`Codex`·`Antigravity`)와 모델을 선택해 생성할 수 있고, 생성한 관제탑에서 `!` 없는 자연어 입력이 메인 에이전트에게 전달되는지 확인한다.
- [ ] macOS 한글 입력 상태에서 팝업(`ㅜ` 생성, `ㅓ/ㅏ` 이동, `ㅗ/ㅣ` 접기, `ㅅ` 탑 이동, `ㅂ` 닫기)과 관제 화면(`Ctrl+ㅏ/ㅐ/ㅜ/ㅣ`, `Esc` 뒤 `ㅓ/ㅏ/ㅎ/ㅑ/ㅈ/ㅌ`)의 단축키가 동작하고, 입력창·검색·이름 입력에서는 한글이 그대로 입력되는지 확인한다.
- [ ] 관제탑에 들어간 뒤 `Ctrl+C`로 닫거나 다른 pane으로 이동했다가 `prefix + v`를 다시 누르면 목록 팝업을 거치지 않고 마지막으로 들어갔던 관제탑이 바로 다시 열리고, 관제탑 안에서 `prefix + v`를 누르면 전체 목록 팝업이 열려 탑 전환·생성이 가능한지 확인한다. `wmux ui`(--tower 생략)도 마지막 관제탑을 바로 여는지 확인한다.
- [ ] 제외된 세션에서 `x`/`Delete`(또는 활성 세션 제외 확인 창에서 `d`, 팝업 `d`, `wmux session remove`)로 목록에서 완전히 삭제한 뒤 같은 별칭으로 새 세션을 다시 초대할 수 있는지, 그리고 팝업 `d`·`Ctrl+L`의 `d`·`/delete-tower`·`wmux tower delete`로 불필요한 관제탑을 삭제했을 때 원래 실행 중인 CLI가 유지되고 목록·초안·`last-tower.json`이 정리되는지 확인한다.
- [ ] 원래 세션 pane에서 `prefix + v`를 열고 `t`로 소속 관제탑으로 바로 복귀하는지, 세션 목록에서 `x`로 제외 확인·취소와 `i`/`Ctrl+N` 초대(세션:창 이름·추천 별칭·Codex 코드 복사/이동)가 초안을 보존한 채 동작하는지 확인한다.
- 합격 기준: 다중 Claude 세션 환경에서도 관제 지시·중계·자율 메시지가 발신자·회신 대상 혼동 없이 처리되고, 관제 화면에서 1-step으로 원래 pane을 왕복하며, 입력·타임라인·상세 탭·팝업의 상태와 단축키가 폭 변화에도 일관되게 표시된다.

### M-37. Antigravity 관측·전달, Codex 자동 매칭, 세션 이름 변경 및 한글 tmux 세션 이동

Refs: RQ-47, DC-51, IC-20

- [ ] 기존에 대화 중인 Antigravity pane을 초대했을 때 `wmux receive` 없이도 관제탑에서 직접 지시(`!별칭 내용`)가 전달되고, 응답이 끝나면 관제탑 활동 로그와 `[답변]` 탭에 답변 원문이 기록되며 다른 세션으로 중계(`m`)할 수 있는지 확인한다.
- [ ] Antigravity 대화에서 `wmux receive --wait 5m`를 실행해 둔 상태에서는 붙여넣기 대신 `wmux receive` 경로로 우선 전달되는지 확인한다.
- [ ] 기존에 대화 중인 Codex pane을 초대할 때 유일하게 일치하는 rollout이 있으면 `!wmux join --code` 입력 없이 자동 결합되고, 새 빈 대화이거나 모호할 때는 일회용 코드 화면으로 안전하게 폴백하는지 확인한다.
- [ ] 초대 화면(`Ctrl+N`)에서 `Space`/`a`로 여러 pane을 선택해 일괄 초대할 수 있고, `wmux daemon run`이 돌아가는 pane은 초대 후보에 나타나지 않는지 확인한다.
- [ ] 세션 목록(`Esc`)에서 `r` 또는 입력창 `/rename 새별칭`·`/rename 기존 새별칭`으로 초대된 세션의 이름을 바꿀 수 있고, 중복 별칭·공백 입력은 거절되며 기존 CLI·대기열·답변 기록이 유지되는지 확인한다.
- [ ] 활성 세션에서 `x` → `Enter`로 제외와 동시에 목록에서 삭제되고, `e`를 누르면 제외 상태로 목록에 남는지 확인한다.
- [ ] 한글이 포함된 tmux 세션명(예: `프로젝트-분야별홈`)에서 `prefix + v`로 마지막 관제탑에 1-step으로 복귀하고, 목록 팝업에서 관제탑/세션을 선택해 Enter로 정상 이동하며, tmux 3.8+ 팝업 배경이 회색으로 바래지 않는지 확인한다.
- [ ] Claude 세션에서 `/compact`(또는 자동 압축)가 실행되거나 `Esc`로 턴을 중단한 뒤에도 관제탑 상태가 `작업 중`에 고정되지 않고 `준비`로 자동 복귀하며, 세션 목록 `Shift+R` 또는 `/refresh`로 라이브 상태를 강제 갱신할 수 있는지 확인한다.
- [ ] 관제탑 입력창에서 `!1 내용`·`!! 내용`을 입력할 때 상단에 실제 매핑 별칭(`대상 !1 → …`, `대상 !! → …`)이 실시간 표시되고 메인 에이전트가 있는 탑에서도 해당 세션에 직접 전달되는지, `/go 1`·`/rename 2 새이름` 및 메인 에이전트 자연어(`"1번 끝나면 2번한테 넘겨줘"`)가 실제 별칭으로 정확히 해석되는지 확인한다.
- [ ] 초대 화면(`Ctrl+N`)에서 다른 관제탑에 이미 소속된 pane이 `[다른 탑: <탑이름> · <별칭>]`으로 표시되고 `a`(전체 선택)에는 포함되지 않으며, 직접 선택해 초대하면 경고 안내와 함께 기존 탑에서 자동 제외·삭제 후 현재 탑으로 옮겨지는지(새 탑 별칭 중복·전송 중 지시 시 기존 탑 보존) 확인한다.
- [ ] 여러 Codex 세션을 일괄 초대한 뒤 연결 목록에서 `g`(복사 후 pane 이동)로 첫 번째 pane에 붙여넣고 돌아왔을 때 목록이 닫히지 않고 `[복사함]` 표시와 함께 다음 미복사 세션으로 이동하며, 연결이 끝난 세션은 자동 제거되고 모달을 닫았더라도 상세 패널에 남은 연결 코드가 상시 표시되는지(`c` 복사·`g` 자동 복사 후 이동) 확인한다.
- [ ] 세션 응답이 끝나면 관제탑 목록과 `prefix + v` 팝업에서 `★ 새 응답 · 방금`(관제탑 헤더 `★N` / `새 응답 N`)으로 강조되고, 세션 선택·pane 이동·직접 지시 전송 시 자동으로 차분한 `● 대기 · N분 전`으로 전환되며, 세션 목록 `n` 키로 다음 미확인 세션으로 순회 이동하는지 확인한다.
- 합격 기준: Antigravity·Codex·Claude 세 서비스 모두 관제탑에서 초대·지시·답변 확인·이름 변경이 일관되게 동작하며, 한글 tmux 세션명에서도 이동 보류/실패 없이 1-step 복귀와 안전한 이동이 이뤄진다.

## 다음 단계

### M-25. worktree·브랜치·변경 내용

Refs: RQ-16, RQ-17, RQ-33, UC-17

- [ ] 별도 worktree에서 세션을 실행하고 경로·브랜치·실제 변경 내용을 확인한다. 생성·연결 실패를 재현한다.
- 합격 기준: 선택한 작업 위치가 일치하고 원래 체크아웃을 임의로 이동·정리하지 않는다. 실패 시 살아 있는 세션과 실제 파일 위치를 알 수 있다.

### M-26. 선택한 작업 인계 묶음

Refs: RQ-18, RQ-20, RQ-30, RQ-39, UC-21

- [ ] 답변·파일 정보·브랜치·커밋·검증 기록·남은 일 중 일부만 선택해 전달한다. 읽을 수 없거나 없는 자료도 확인한다.
- 합격 기준: 선택한 시점의 자료만 전달되며 없는 테스트 결과를 생성하지 않는다. 공유 OFF에서도 명시한 대상·자료 범위가 유지된다.

## 이후 확장

### M-27. 여러 작업의 합류 조건

Refs: RQ-22, RQ-34, RQ-35, RQ-40, UC-22

- [ ] A와 B 모두 성공 시 C로 전달하는 규칙에서 부분 완료·실패·취소·중복 완료를 확인한다.
- 합격 기준: 정한 모든 선행 조건이 충족될 때만 정확한 원본 자료를 한 번의 논리적 실행으로 연결한다. 전송 결과 불명은 별도 처리한다.

### M-28. 반복 작업 템플릿

Refs: RQ-04, RQ-22, RQ-41, UC-23

- [ ] 템플릿을 저장·수정하고 대상·프로젝트·추가 지시를 바꿔 등록한다. 사라진 별칭도 확인한다.
- 합격 기준: 현재의 올바른 대상과 입력값으로 생성되고 오래된 대상에 자동 전달하지 않는다.

### M-29. 메인 provider·모델 교체

Refs: RQ-21, RQ-23, RQ-34, RQ-35, RQ-42, UC-24

- [ ] 같은 provider의 모델 변경과 다른 provider로의 교체, 인증·이관 실패를 확인한다.
- 합격 기준: 관제 대상·예약·처리 내역을 보존하고 이관된 맥락 범위를 표시한다. 실패 시 새 메인으로 정상 전환됐다고 표시하지 않는다.

## 이슈 #1 — 명시적 인계와 답변 첨부 (Phase 8H1~8M)

실제 모델을 사용한 아래 항목은 미실행이다. 자동 검사에서 소켓으로 최근 25개 답변보다 오래된 기준 답변을 확인했다. 첨부 순서, 교체 시 일괄 거절, 누락 시 보류, 재시작 후 고정 자료 전달은 가짜 서비스로 검사했다. 격리된 관제탑에서 서로 다른 표식이 들어간 답변으로 시험한다. 각 단계의 예상 결과가 모두 맞아야 합격이다. 다른 작업의 자료가 전달되거나 중복 전송되면 실패다.

### M-38. 이전 작업 대기와 기준 변경

- [ ] A의 첫 작업에 B로 보내는 완료 후 지시를 건다. 첫 답변을 확정하지 않고 두 번째 작업을 시작해 두 번째만 완료한다. 첫 작업의 완료 대기임이 표시되고 등록 시각과 대상별 정렬 기준이 보인다. 순서를 변경해도 등록 시각은 유지된다.
- [ ] 대기열에서 `o`로 첫 답변을 열어 `y`로 완료한다. B로 가는 지시에 첫 답변만 붙는다.
- [ ] 같은 상황을 다시 만들고 `b`로 두 작업을 비교하고 Enter로 두 번째 작업으로 옮긴다. 이미 완료된 두 번째 답변만 붙는다. 진행 중인 작업으로도 반복해 완료 전까지 대기하는지 확인한다. 이동 확인 중 원래 작업이 완료되면 이동은 거절된다.

### M-39. 자동 완료와 전송 확인 (DC-55로 보류)

- [ ] 기존 관제탑에서 옵션을 끈 채 답변과 idle을 관측한다. 수동 확인이 필요하다. 옵션을 켜도 기존 답변은 그대로 남는다.
- [ ] 지원 서비스에서 새 작업으로 반복한다. 배경 작업 종료가 확인된 뒤 자동 완료 근거가 표시되고 조건이 한 번 충족된다. 자동 완료만으로 새 답변 표시가 사라지지 않는다.
- [ ] 배경 작업 실행·근거 누락·새 입력·연결 단절·옵션 해제를 각각 재현한다. 자동 완료되지 않고 이유가 보인다. 미지원 서비스에서는 기존 수동 확인이 가능하다.
- [ ] 재시작 후 설정과 대기 상태를 확인한다. 전송 가능한 Codex 대상과 확인이 필요한 Claude·Antigravity 대상을 비교한다. 후자는 조건 충족 후에도 사용자가 확인하기 전까지 전송되지 않는다.

### M-40. 여러 조사 답변을 한 번에 전달

- [ ] 1·2·3번의 답변을 4번에 모아 보내도록 요청한다. 제안의 출처·답변 시각·대상을 확인하고 승인한다. 4번의 지시 하나에 각 표식이 순서대로 한 번씩 포함된다. 메인 모델 입력에는 답변 원문이 없다.
- [ ] 승인 전 한 답변을 바꾸거나 출처를 제외한다. 재확인 안내가 보이고 지시는 하나도 등록되지 않는다. 승인 후 전송을 보류한 상태에서 새 답변을 만들고 재시작한다. 전송 시 승인했던 자료와 순서가 유지된다.

### M-41. 명시적 인계와 보고

2026-12-14 자동 검사에서 가짜 서비스와 격리된 tmux 에이전트로 인계·보고 명령, 중복 차단, 재가입, 재시작 후 보고 보존을 확인했다. 아래 실사용 검증은 실제 모델이 지시를 이해하고 셸 명령을 실행하는지 확인한다. CLI 버전, 승인 필요 여부, 인계 누락과 실제 수신 횟수를 기록한다.

- [ ] 공유를 켜고 A 구현 → B 검토 → C 문서화를 제안받는다. 세 작업을 검토해 승인한 직후 A만 등록된다. A의 답변 종료·idle·수동 완료가 B를 실행하지 않는다.
- [ ] A의 인계 대기를 확인하고 재요청한다. A가 받은 지시 ID로 인계하면 B에 한 건만 등록된다. 같은 ID 재시도와 다른 세션의 인계는 거부된다. 승인한 경로의 단계는 제한된 서비스(Claude·Antigravity)에도 자동으로 한 번만 전달된다(DC-56). 승인 없이 별칭으로 보낸 인계는 제한된 서비스에서 inbox로만 받는다.
- [ ] B가 C에 인계하고 C가 보고한다. 재시작 후 순서, 수신 상태와 보고 내용이 유지된다. 공유 끔·일시정지·대상 재가입·한도 초과 시 후속 지시가 생기지 않는다.
- [ ] (DC-56) A가 작업 중일 때 "1번 작업 끝나면 2번에게 리뷰해 줘"를 승인한다. A에 인계가 바로 전달되고, A의 현재 작업이 끊기지 않으며, 끝난 뒤 A가 직접 B에게 넘긴다. Claude는 그동안 대기열에 "작업 후 처리 대기"로 보이고 알림·주의 수에 잡히지 않으며 `n`이 막힌다. 2026-12-14 자동 라이브 검사(`cmd/wmux/live_handoff*_test.go`): Claude 2.1.332 도구 없는 턴·도구(셸) 턴 모두 A→B→보고 완료(도구 턴에서는 도구 사이에 현재 턴으로 흡수되어 `agent-ack`로 접수), Codex 0.177.4 큐 등록 뒤 A의 턴이 73초 더 진행 후 시작, Antigravity 1.5.30 TUI 큐 표시 후 시작. 실사용 환경(실제 코딩 작업·권한 승인 포함)은 미확인.
- [ ] (DC-56) Claude A의 보관 중 인계가 시작되지 않게 한다(현재 턴을 Esc로 중단). A가 30초 넘게 작업하지 않으면 일반 "결과 불명"(금색)과 알림으로 바뀌고 받음/안 받음을 정할 수 있다. 질문·권한 대기 중에는 보관 상태가 유지된다.
- [ ] (DC-56) Antigravity A가 작업 중이고 입력창에 쓰던 글이 있거나 이미 대기 메시지가 있으면 인계를 붙여넣지 않고 기다린다. 질문 창이 떠 있으면 보내지 않는다.

### M-42. 대화 중심 관제 화면 (DC-57)

- [ ] 120열 이상에서 세션 · 활동 로그 · 상세 순으로 보이고, 상세는 기본으로 접혀 있다. `Ctrl+D`·`/panel`·`Ctrl+K`로 접고 펴며, 접힌 상세는 `Tab`으로 포커스하면 그동안만 보인다. 96~119열과 그 미만에서는 기존처럼 한 열씩 전환된다.
- [ ] 접힌 상태에서 세션 목록 선택만 옮기면 `★ 새 응답`이 유지되고, `n`은 상세를 펴며 읽음 처리한다. Codex 연결 대기 세션은 접힌 상태에서도 세션 카드에 연결 명령이 보인다.
- [ ] Claude·Codex·Antigravity 이름이 세션 목록·상세 제목·활동 로그의 참여 줄에서 각자의 색으로 보이고, 사용자·에이전트가 쓴 글 안의 같은 단어는 칠하지 않는다.
- [ ] 입력창은 한 줄로 시작해 `Shift+Enter`로 늘어나고(최대 8줄), `›`는 첫 줄에만 있다. 한글 입력 중 커서 위치가 맞다. `Ctrl+D`는 입력창에서 글자를 지우지 않고 상세를 토글한다(앞 글자 지우기는 Delete).

### M-43. Codex 승인 대기와 인계 규칙 (DC-58)

- [ ] `wmux setup`이 `codex rules`를 보여 주고 규칙이 없을 때 넣을 두 줄과 경로를 안내한다.
- [ ] 규칙 없이 Codex 세션이 `wmux handoff`로 승인 창을 띄우면 관제 화면이 그 세션을 "권한 대기"로 바꾸고 알림이 오며, 승인하면 "작업 중"으로 돌아간다.
- [ ] 안내한 두 줄을 넣은 뒤 같은 인계는 승인 창 없이 등록된다.

### M-48. 최근 응답순 정렬 (DC-64)

- [ ] `/sort recent`를 입력하면 배지가 `최근순`으로 바뀌고, 권한·질문 대기 세션이 맨 위, 그 아래 새 응답, 나머지가 최근 응답순으로 보인다.
- [ ] 한 세션이 응답을 마치면 위로 올라온다. 번호는 그대로이고, `!번호 내용`이 그 번호의 세션으로 간다.
- [ ] 세션 목록에서 `↓`로 새 응답을 차례로 볼 때 줄이 튀지 않고, 멈추면 몇 초 뒤 새 순서로 바뀐다.

### M-49. 종료된 세션 일괄 정리 (DC-65)

- [ ] CLI를 둘 이상 종료하고 세션 목록에서 `R`을 누르면 종료된 세션만 모은 확인 창이 뜬다. `Esc`는 그대로 두고, `y`는 한 번에 목록에서 지운다. 실행 중인 세션은 그대로 남는다.
- [ ] Mac을 재시작한 뒤 `R`에서 `Esc`로 닫으면 `u`로 대화를 재개할 수 있다.

## 출시 판정 기록

- 첫 버전: 첫 대체 버전 절의 모든 필수 항목과 서비스별 필수 경로를 확인한 뒤 판정한다.
- 다음 단계·확장: 관련 항목과 변경에 영향을 받는 첫 버전 회귀 항목을 검증한다.
- 현재 판정: 제품 전체 미완료. Phase 0의 부분 근거를 전체 항목 합격으로 승격하지 않았다. 문서 ID·링크 검사도 제품 동작 합격이 아니다.
