# wmux 구현 계획

- 상태: v0.1.7 공개. [이슈 #1](https://github.com/superlucky84/wmux/issues/1) 명시적 인계, 기준 작업 선택과 여러 답변 첨부 구현. 실사용 검증은 M-38·M-40·M-41에 남아 있다. 기존 수동 검증의 미확인 항목은 유지한다.
- 갱신일 2026-12-15
- 기준 문서: [요구사항](REQUIREMENTS.md), [설계](DESIGN.md), [수동 검증](MANUAL_TEST_CHECKLIST.md)
- 스택과 서비스별 연동 가능성은 Phase 0의 검증 항목이다. 이후 후보 코드 경로는 선정 결과에 따라 갱신한다.

## 진행 규칙

- 단계 진입 시 실제 변경 전 Git 상태를 기록하고, 종료 시 해당 단계가 바꾼 파일을 Git 근거로 `Files:` 블록에 기록한다. 현재 계획 단계에는 `Files:` 블록을 만들지 않는다.
- 계약 변경은 요구사항·설계에 먼저 반영하고 관련 검증 ID를 갱신한다.
- 2026-11-06 사용자 확인: 일정이 더 걸려도 기반의 완성도를 우선한다. Phase 0의 핵심 식별·전달·완료/복구 계약을 충분히 검증하고 이후 구현의 근거로 남긴다. 단계 종료를 서두르려고 필수 요구를 축소하지 않는다.
- 테스트 결과는 명령·환경·결과·관측 근거를 기록한다. 미실행과 통과를 구분한다.
- CLI 도움말·문서 확인은 기존 대화 연결이나 전달 성공의 증거가 아니다.
- 실제 검증은 별도 테스트용 프로젝트·세션에서 수행한다. 기존 사용 세션을 임의로 초대·중단하거나 설정을 덮어쓰지 않는다.
- 단계 완료 후 리뷰 여부와 다음 단계 진행은 사용자 의사에 따른다. 이 계획의 작성은 구현 또는 외부 배포를 시작했다는 의미가 아니다.
- 2026-11-28 사용자 결정: 사용자가 직접 해야 하는 확인은 모두 Phase 8에서 한다. 실제 Ghostty 입력기·물리 마우스·macOS 일반 클립보드·실제 사용 환경의 tmux 설정과 키 변경이 여기에 해당한다. Phase 0~7의 종료 조건은 자동 검사와 격리 실증으로 판정하고, 남은 사용자 확인은 Phase 8의 "사용자 직접 확인" 목록으로 옮긴다. 자동 검사나 격리 실증을 사용자 확인의 합격으로 쓰지 않는다.

## Phase 0 — 기술·UX·기존 세션 연동 실증: 완료(2026-11-28)

Refs: RQ-02, RQ-03, RQ-12, RQ-13, RQ-14, RQ-15, RQ-21, RQ-22, RQ-23, RQ-24, RQ-26, RQ-36, RQ-43, RQ-44, IC-01, IC-02, IC-03, IC-05, IC-12, IC-15, IC-16, DC-44, DC-45, DC-46, M-01, M-02, M-04, M-07, M-13, M-17, M-18, M-19, M-30, M-31, M-33, M-34, RQ-34, RQ-35, IC-09, M-10, DC-16, RQ-37, M-09, RQ-05, RQ-06, RQ-29

2026-11-25 M-15 진단. `5b48bf0`까지 `origin/main`에 푸시한 뒤 고유 이름의 AppKit 클립보드에서 Ghostty의 타입 선언·데이터 쓰기 순서를 대조했다. 선언 직후에는 텍스트 없이 카운터만 바뀌었고 실제 쓰기 뒤에 한글 33바이트가 일치했다. 실제 Ghostty의 일반 클립보드 전달은 미확인이다. [실증 기록](evidence/phase0/RESULTS.md#ghostty-클립보드-타입과-appkit-변경-카운터--2026-11-25).

2026-11-25 M-15 후속. 별도 Ghostty 1.4.0을 클립보드 읽기·쓰기 거부로 실행해 자체 tmux 3.5a의 copy-mode와 `set-buffer`를 대조했다. 네 경우에 로컬 버퍼를 확인했고 그중 두 요청이 실제 Ghostty의 거부 로그로 확인됐다. 일반 클립보드에 합성 원문이 남는지 확인하는 검증은 열어 둔다. [실증 기록](evidence/phase0/RESULTS.md#ghostty의-osc-52-요청-수신과-쓰기-거부--2026-11-25).

2026-11-25 M-34 후속. 자체 tmux의 두 session에 있는 실제 TUI 데모를 기존 팝업의 관제탑 ID에 각각 연결했다. 취소·탑 왕복·비활성 탑 상태 갱신·크기 변경·대상 pane PID 교체를 포함한 여섯 관측을 통과했다. 편집 상태는 살아 있는 데모의 메모리 범위이며 제품의 저장 수명은 미결이다. [실증 기록](evidence/phase0/RESULTS.md#관제탑-왕복과-편집-상태--2026-11-25).

2026-11-25 DC-46 호출 키 실증. 현재 tmux에서 `p`·`M-p`·`P`는 점유, `F12`는 빈 슬롯으로 관측했다. 격리 서버에서는 `F12` 팝업과 기존 `p`의 이전 창 이동, 같은 키의 다른 테이블, 나중에 생긴 충돌, 서버 종료와 조회 오류를 포함한 여덟 관측을 통과했다. 현재 세션의 실제 키 설치와 제품 키 결정은 남아 있다. [실증 기록](evidence/phase0/RESULTS.md#tmux-팝업-호출-키와-기존-바인딩--2026-11-25).

2026-11-25 DC-46 키 변경 경합. `418e3eb`를 `origin/main`에 푸시한 뒤 자체 tmux 3.5a에서 조회와 변경 사이에 다른 client의 설정을 읽어들이게 했다. 명명 잠금 중에도 그 설정을 적용할 수 있었고 이전 조회 결과로 진행한 설치·제거가 각각 새 바인딩을 덮거나 지웠다. 기존 `p`는 보존됐다. 설치·제거의 동시 변경 보호는 미결이다. [실증 기록](evidence/phase0/RESULTS.md#tmux-호출-키-설치제거-경합--2026-11-25).

2026-11-25 기존 tmux 그룹 실증. 기존 두 session이 window를 공유하는 환경에서 실제 팝업으로 단독 원본 client의 다른 window 이동, 복귀 후 한글 편집 위치, 원본 공유 중 다른 window 이동 보류, 같은 window의 호출자 한정 이동을 확인했다. 그룹 구성과 pane 프로세스를 포함한 여섯 관측이 통과했다. DC-46, M-34. [실증 기록](evidence/phase0/RESULTS.md#기존-tmux-그룹의-팝업-이동--2026-11-25).

2026-11-25 기존 그룹의 보조 세션 후속. `5dcff57`을 푸시한 뒤 자체 tmux 3.5a에 세 번째 session을 추가했다. 독립적인 window 선택, 공유 크기와 window 목록, 생성 hook, 기존 정리 조건의 보류를 포함해 아홉 관측을 확인했다. 실제 설정에서의 자동 추가·정리 정책은 DC-46에 남긴다. [실증 기록](evidence/phase0/RESULTS.md#기존-tmux-그룹에-보조-세션을-추가했을-때--2026-11-25).

2026-11-26 기존 그룹 합류와 hook 허용. `638d2a7`와 origin/main이 일치하는 상태에서 `grouped_window_probe.py`에 선택형 기존 group 합류와 view hook 허용 규칙을 추가했다. 허용되지 않은 hook은 생성 전에 보류하고, 허용은 범위·hook·명령 해시로 고정한다. 생성 뒤 구성원·window·선택·client·표시 크기가 달라지면 자체 view를 제거하고 그때 있던 hook의 허용을 철회한다. group이 없는 원본에도 같은 규칙을 쓴다. 실제 팝업에서 열 관측을 다섯 번 연속 확인했고 기존 조건부 이동·그룹 경계·보조 세션 probe와 단위 검사 14개도 다시 통과했다. 기존 group 기본 보류·설정 허용과 hook 허용 방식은 2026-11-26 사용자 결정이며, 설정 이름·범위와 일회 허용 병행은 DC-46에 남긴다. [실증 기록](evidence/phase0/RESULTS.md#기존-tmux-그룹에-호출자-전용-view를-붙였을-때--2026-11-26).

2026-11-26 기존 group 허용 설정과 일회 허용. 사용자 결정에 따라 전역 `join_existing_tmux_group`(기본 `false`)과 보류 화면의 `이번만 허용`을 후보에 넣었다. 그룹 보류와 hook 보류는 한 결과로 함께 돌려준다. 일회 허용은 보인 group의 이름과 구성원에 묶이고 다음 이동 한 번에 소비되며, 만든 view의 정리와 함께 끝난다. 실제 팝업 13개 항목이 세 번 연속 통과했고 기존 probe 4종과 단위 검사 19개도 다시 통과했다. [실증 기록](evidence/phase0/RESULTS.md#기존-tmux-그룹에-호출자-전용-view를-붙였을-때--2026-11-26).

2026-11-26 view와 `destroy-unattached`. 읽기 전용으로 확인한 현재 tmux 서버에는 group과 view 관련 hook이 없고 `destroy-unattached off`였다. 격리 서버에서는 이 옵션이 `off`가 아니면 client 없는 view가 즉시 없어졌다. 후보를 두 가지로 고쳤다. 생성 명령 목록에서 자체 view에만 옵션을 덮어쓰고, callback 직전에 원본의 다른 client를 다시 확인한다. 네 값 모두 통과했다. [실증 기록](evidence/phase0/RESULTS.md#helper-view와-destroy-unattached--2026-11-26).

2026-11-24 Ghostty 클립보드 실증. `52d8685`과 origin/main이 일치하는 상태에서 자체 Ghostty 1.4.0 창과 tmux 3.5a를 사용했다. 별도 PTY에서 OSC 52를 디코딩해 원래 한글 입력 33바이트와 일치함을 확인했다. 실제 Ghostty 테스트에서는 일반 클립보드 변경 카운터가 움직였고 합성 텍스트와 원래 내용의 복원은 확인하지 못했다. 실제 IME 조합은 실행하지 않았다. M-13, M-15. [실증 기록](evidence/phase0/RESULTS.md#ghostty-클립보드와-tmux-osc-52--2026-11-24).

2026-11-24 tmux 마우스 실증. `cf17499`에서 기존 대화 기록 검사에 자체 PTY의 SGR 드래그·휠을 추가했다. 드래그 복사의 한글 25바이트와 복귀 뒤 초안·커서·읽던 행을 대조했고 휠의 tmux copy-mode 진입·복귀를 확인했다. 기존 6개를 포함해 8개 관측이 통과했다. M-13, M-15. [실증 기록](evidence/phase0/RESULTS.md#tmux-마우스-드래그-복사와-휠--2026-11-24).

2026-11-23 M-13 스크롤·복사 실증. `2919ccb`와 기존 미커밋 변경을 보존한 상태에서 긴 미리보기의 최신 끝·페이지 이동과 상태 갱신·폭 변경 뒤 읽는 위치를 확인한다. 필요한 데모 수정을 회귀 검사하고 별도 tmux에서 한글 선택 복사·초안 및 커서 보존을 대조한다. 합성 입력만 사용하며 IME 조합 중 표시와 OS 클립보드는 별도 근거가 필요하다. M-13, M-15.

- [x] 긴 미리보기의 마지막 줄 잘림을 수정하고 화면 행 단위 페이지를 적용했다. TUI 상위 테스트 18개가 일반/race에서 각각 통과했고 vet/build와 tmux 3.5a 자체 화면/복사 6개도 확인했다. `bin/wmux-tui`를 갱신했다. [실증 기록](evidence/phase0/RESULTS.md#관제-대화-스크롤과-tmux-복사--2026-11-23).

2026-11-23 서비스 운영 기본값. `2919ccb` 위의 미커밋 사용자 완료 확인 실증을 포함해 기존 근거를 대조했다. 세 서비스 모두 기존 TUI 자동 전달 기본 보류를 적용하고 가능한 관측·재개 범위, 쓰기 전 보내지 않음과 쓰기 후 결과 불명, 재시작 및 완료 조건의 처리 기준을 5.8절에 기록했다. 실제 지원 버전·터미널의 통합 출시 검증은 열어 둔다. [운영 판정](DESIGN.md#58-서비스별-운영-기본값). IC-15, M-04, M-07, M-10, M-13, M-31, M-33.

2026-11-23 사용자 완료 확인 실증. `2919ccb`의 clean 상태에서 자체 SQLite를 사용한다. 권한 있는 사용자 입력과 화면 버전·작업/답변 결합, 상태 불명 또는 알려진 대기, 세대 교체·권한 철회·동시 확인·rollback과 재열기를 검증한다. 사용자 확인을 기록하더라도 provider 활동·기존 자동 완료 조건을 바꾸지 않는다. 일반 및 race 실행 결과를 남긴다. M-07, M-23, M-31.

- [x] 자체 SQLite 사용자 확인 33개 사례가 일반/race에서 각각 통과했다. 동시 확인 별도 반복 20개에서 매번 한 건만 기록했다. 시퀀스가 없는 완료 조건부 규칙의 snapshot 및 전달 자료는 생성 0건이었다. [실증 기록](evidence/phase0/RESULTS.md#연속-관측이-불명일-때-사용자-완료-확인--2026-11-23).

2026-11-23 관측 재동기화 실증. Antigravity 결과를 `18af5bd`에 커밋한 뒤 clean에서 시작했다. 기존 SQLite 드라이버와 완료 판정기를 사용한다. WAL 읽기 중 쓰기, 두 읽기 사이와 후속 읽기 뒤의 이벤트, 누락/중복/충돌·세대 변경·쓰기 rollback을 검증한다. 완성된 순서에서만 완료를 판정하고 연결 중 대기 이벤트가 옛 보고를 무효화하는지 확인한다. 자체 테스트 일반 및 race 실행의 원본과 세 서비스의 기존 관측 범위를 기록한다. M-07, M-23, M-24, M-31.

- [x] 자체 SQLite 관측 28개 사례를 일반/race에서 통과했다. 스냅샷과 후속 읽기의 순번, 중간 쓰기/가지치기/rollback, 상태와 완료 근거의 복구를 확인했다. 기존 완료 계약 회귀도 통과했다. [실증 기록](evidence/phase0/RESULTS.md#연결-중단-뒤-관측-재동기화--2026-11-23).

2026-11-23 Antigravity 공개 ACP 실증. Claude 결과를 `abb5ace`에 커밋한 뒤 작업 트리 clean에서 시작했다. archive로 검증한 캐시 1.5.1과 별도 설치 1.5.4를 구분한다. 기존 대안 감사의 ACP 항목을 실제 stdio 협상과 이 실행에서 관측한 자체 CID 재개로 좁혀 검증한다. M-02, M-18, M-31.

- [x] ACP v1의 `initialize`와 `session/resume` 두 요청을 대조했다. 별도 프로세스에서 자체 CID 재개 성공, 원래 TUI의 PID/CID·idle 유지, 프롬프트 제출 0건이다. ACP 결합 범위와 아직 검증되지 않은 기존 TUI 실시간 연결을 기록했다. 참여 검사 132개(신규 6개) 통과. [실증 기록](evidence/phase0/RESULTS.md#antigravity-공개-acp의-자체-cid-재개--2026-11-23).

2026-11-23 Claude 재개 후 peer 수신 대조. 사용자 계속 요청으로 `0e0c29f`의 clean 상태에서 시작했다. 기존 peer 수신 탐색기·소유 PID/registry 결합·자체 CID 재개를 사용하고, 더미 키와 loopback 응답기를 갖춘 private fixture 한 개를 실행한다. 기존 Claude 단위 검사와 대조 회귀를 통과하고, 같은 CID의 새 PID에서 원래 수신·답변 일치 및 재개 후 전송 0을 확인하면 이 실증 범위를 완료한다. 실패 시 그 단계와 관측값을 보존한다. M-10, M-31.

- [x] Claude 2.1.323의 자체 CID 재개 후 한 건의 수신·답변 기록을 대조했다. 최종 peer 전송 1건·로컬 고정 응답 1건이며 재개 후 peer 전송·로컬 메시지 요청은 0건이다. 참여 검사 126개(신규 10개)와 Claude 검사 29개가 통과했다. [검증 기록](evidence/phase0/RESULTS.md#claude-자체-cid-재개-후-peer-수신-대조--2026-11-23).

진행률 추정(2026-11-16, 사용자 요청): 종료 조건과 현재 근거를 기준으로 약 65%, 범위 60~70%로 본다. 체크박스/테스트 개수의 자동 집계나 제품 전체 완성률이 아니다. 기본 기술·tmux/TUI·세 서비스의 식별/전달·초안 보존 근거가 쌓였지만 상태/논리적 완료·중단/재연결·결과 불명 복구의 일반 경계가 남아 있다. Antigravity의 hook runtime/참여용 연결·Codex 영속 신뢰/설치 복구·Claude 재개 수명과 최종 IC-03/IC-15 지원 판정도 미완료다. 남은 약 35%는 이 검증과 기술/지원 범위 확정이며 Phase 1의 제품 registry/DB/전송 담당자 구현을 포함해 계산하지 않는다. 새 근거에 따라 다시 추정하고, 이 수치를 종료 조건 완화에 사용하지 않는다.

2026-11-11 참여 명령·설정 흐름 재개: 사용자 계속 요청으로 HEAD `33860d123a96c679adf2af96a5073c31daa4f6e2`, `main...origin/main`의 clean 상태에서 시작했다. Claude의 자체 TUI 한 개와 private 임시 프로젝트에서 세션 쪽 로컬 참여/해제 요청, 부모 계보·공통 결합, 제외/재참여, 실제 `/clear` 이후 이전 결합 거절을 검증했다. 기존 hook 보존·중복 없는 setup·설치 중 설정 변경 보존·실행 중 적용 대기/관측·제거/재설치를 함께 확인했다. 모델 응답 자동 실행을 명시 설정과 prompt 차단으로 막고 신규 provider 입력/답변 0개로 최종 12개를 통과했다. 제품 registry/전송 담당자·다른 provider는 이 작업에 포함하지 않는다.

- [x] 기존 hooks/설정 보존·설정 충돌·중복 설치/제거를 단위 검사한다. 기존 14개와 새 13개를 합쳐 27개 통과.
- [x] 실제 세션 내부 명령의 부모 계보와 관제 초대의 동일 결합, 해제/새 가입 세대·오래된 요청 거절을 확인한다. 최종 로컬 shell 명령 6개.
- [x] 같은 프로세스의 실제 대화 전환·이전 결합 차단과 hooks 적용/제거/재적용을 native 근거로 확인한다. 최종 12개 통과. 초기 `/clear` 미관측은 unverified로 보존.
- [x] 소스/바이너리 해시·최소 입력 집계·자체 자원 정리를 기록하고 문서 네 종과 결과·현재 인계 상태를 동기화한다. 최종 근거는 `claude-session-flow-current.json`이며 Phase 0은 계속 진행 중이다.

2026-11-11 Codex/Antigravity 재개: 사용자의 커밋·푸시 후 다음 대상 진행 요청으로 Claude 변경 16개를 `dd3643c`에 저장하고 origin/main에 푸시했다. HEAD=origin/main·작업 트리 clean에서 시작한다. 자체 native 로컬 명령/현재 대화 근거부터 확인하며 기존 공유 daemon과 전역 설정을 유지한다.

2026-11-12 중간 저장: 사용자 요청으로 Codex 후보 코드·단위 검사·실패 이력·문서를 커밋·푸시하고 ctxbin에 인계한다. 참여 단위 32개 통과, native 시도 3개는 입력 표시 판독에서 제출 전에 unverified다. `rstrip()` 수정은 파일에 반영됐지만 서버 재시작/실행 요청 중단 이후 최종 native 실행·보고서는 없다. Antigravity는 후속 문서 계획과 기존 코드/근거 확인까지이며 새로운 native 검증을 하지 않았다. 이번 저장 요청만으로 새 실증을 시작하지 않는다.

2026-11-13 재개: 사용자의 이후 작업 진행 요청으로 `3c76eda`·`main...origin/main`·clean 상태에서 시작했다. 현재 CLI/공유 daemon은 0.167.2로 같고, 기존 fixture 디렉터리와 최종 보고서는 없다. 지정 socket alias/실제 socket·kernel peer PID/시작 시각을 새로 확인했다. 새 자체 fixture에서 판독 수정본의 첫 로컬 shell 제출과 실제 자식 근거를 검증하고, 확인된 범위만 문서화한다. 공유 daemon/전역 설정과 과거 미검증 보고서를 보존하며 Phase 1에는 진입하지 않는다.

Codex 부분 완료(2026-11-13): 첫 실행은 실제 shell 5개로 참여/해제·재참여 3개를 통과한 뒤 `/new` 위치 선택을 composer로 오인해 중단됐다. 모델/shell 없는 별도 진단으로 선택 화면을 확인하고 현재 Git worktree 유지 항목만 선택하도록 보강했다. 새 fixture의 최종 native 7개·shell 8개와 단위 34개를 통과했다. 실제 `/new` 뒤 이전 ID 결합은 관제/세션 양쪽에서 거절했고 새 가입 세대로만 참여했다. 소스/보고서·자체 기록·정리·daemon/CLI·입력 집계를 [후속 대조](evidence/phase0/codex-session-flow-summary-current.json)에 기록했다. hooks의 정의별 신뢰/적용과 Antigravity는 남았으므로 아래 공통 항목 전체를 완료 처리하지 않는다.

사용자 요청에 따라 위 변경 13개를 `9ed572e`에 커밋했다. 원격보다 1개 앞선 clean 상태에서 Codex hooks를 계속한다. 전역 신뢰/사용자 설정을 바꾸지 않는 자체 app-server/요청 config 경로부터 확인하고 미신뢰 보류·검토한 해시의 실제 실행·변경 후 재검토·제거/재적용을 대조한다. 초기 metadata/생성/로컬 shell 경로는 실제 hook 미관측으로 보존한다. 일반 입력 경로는 외부 provider 대신 소유 loopback 거절 서버를 고정한 별도 프로세스에서 정확한 신뢰 hash의 차단 hook을 확인하고 나서만 허용하며, 로컬 추론/알 수 없는 HTTP 접수 0개·실제 차단 이벤트를 대조한다. 실행 불가/부족한 근거를 성공으로 기록하지 않는다.

2026-11-15 hooks 부분 완료: native/config 11개·단위 42개 통과. 전역 신뢰 변경 없이 정확한 key/hash의 요청별 신뢰와 미신뢰/변경된 정의의 실행 차단·재검토·설정 보존/제거/재적용을 확인했다. 새 ephemeral thread 10개에서 SessionStart 완료 16개·prompt 차단 10개, 로컬 `GET /v1/models` 11개·추론 요청 0개를 대조했다. CLI 0.167.2의 별도 app-server와 HTTP 서버/프로젝트 설정/임시 경로를 정리했고 공유 daemon 0.169.0을 보존했다. 초기 4개 runtime 미관측과 guarded HTTP 경로 미기록은 unverified로 유지한다. 서버 중단 후 최종 파일/잔여물 부재와 과거 자체 PID 6개 부재를 확인하고, 현재 endpoint를 새로 고정한 마지막 실행만 최종 근거로 사용했다. [실행](evidence/phase0/codex-hooks-runtime-current.json), [후속 대조](evidence/phase0/codex-hooks-summary-current.json).

- [x] 자체 Codex/Antigravity TUI의 실제 로컬 명령 경로와 최소 command-child 메타데이터를 모델 입력 없이 확인한다. 2026-11-28 Phase 0 종료 판정: Codex는 0.167.2의 실제 shell 자식에서 thread ID·daemon 계보·cwd를 모델 입력 없이 확인했다. Antigravity는 command-child의 CID·trajectory 결합을 확인했지만 진단 입력 1개를 썼고, 모델 없는 `!` shell 경로에는 필요한 필드가 없었다. Antigravity의 모델 없는 기존 TUI 결합은 Phase 2로 옮겼다.
- [x] 확인한 provider별 근거를 참여·해제/재참여·실제 native 대화 전환 뒤 오래된 요청 차단과 연결한다. 근거가 부족한 경로는 미검증으로 보존한다. 2026-11-28 Phase 0 종료 판정: Claude(`/clear`·명시 재개)와 Codex(`/new`)는 실제 대화 전환 뒤 이전 결합 거절을 확인했다. Antigravity는 자체 CID 명시 재개까지 확인했고, 두 native 대화를 구별한 실증은 Phase 2로 옮겼다.
- [x] hooks 설치/신뢰/적용 시점과 기존 설정 보존·제거/재적용의 가능한 경로를 구분해 기록한다. 2026-11-28 Phase 0 종료 판정: Claude의 실행 중 적용·제거, Codex 0.167.2의 요청별 신뢰와 0.169.0의 project 신뢰 쓰기 거절, Antigravity의 cold 활성·비활성과 live 반영 실패를 RESULTS와 DESIGN 5.4·5.9절에 구분해 기록했다. 제품 설치기는 Phase 2·6에서 구현한다.
- [x] 최소 입력 집계·바이너리/소스·자체 자원 정리와 단위 검사·문서/인계 상태를 동기화한다. 2026-11-28 Phase 0 종료 때 문서 네 종과 인계 상태를 동기화했다. 누적 provider 입력·답변은 54/47에서 바뀌지 않았다.

2026-11-16 Antigravity 재개: 사용자 계속 요청으로 HEAD `da37b16`·`main...origin/main`·clean 상태에서 시작했다. 저장된 ctx의 미푸시 두 커밋 기록과 달리 현재 원격 추적 브랜치는 HEAD와 같다. 캐시 1.5.1의 기존 공식 archive SHA512와 실행 파일 SHA256을 대조했고 잔여 `wmux-agy-*` 임시 경로/프로젝트 fixture는 없다. 공식 `!` 로컬 명령·`/clear`부터 자체 TUI에서 확인한다. 모델 prompt를 추가하지 않으며 연결 필드 부재/미관측은 미검증으로 유지한다. 기존 사용자 설정과 원본 근거를 보존하고 Phase 1·formal review·다중 에이전트는 시작하지 않는다.

첫 native 진단: 시작 화면 판독 실패는 명령 미제출 이력으로 남겼다. 판독을 보강한 실제 `!` 자식은 pane 계보/cwd가 일치했으나 CID·RPC 연결 필드 네 개가 모두 없었다. 모델 없는 참여는 미검증이다. 다음 독립 검사는 session-only statusLine에서 현재 CID의 제공 여부, `/clear` 뒤 상태와 `/hooks`의 설정 추가/제거/재적용 목록이다. runtime hook 관측과 새 native CID가 없으면 해당 부분을 합격으로 확대하지 않는다.

Antigravity 부분 완료(2026-11-16): 최종 감사 10개 항목 중 6개 부분 조건을 확인하고 목록 재적용 4개는 미검증으로 남겼다. 실제 `!` 자식 계보/cwd·기존 hook 표시·중복 방지·제거 시 기존/추가 사용자 hook 파일 보존·같은 프로세스 `/clear`와 statusLine의 새 CID를 확인했다. shell 자식의 CID/RPC 필드는 없고 hook runtime 이벤트는 0개다. 실행 중 추가/제거/재적용과 `/clear` 뒤 목록은 저장 파일과 달랐다. 최종 shell 2개·전체 시도 8개, 새 provider 입력/답변 0개이며 누적 54개/47개를 유지한다. 원본/중간 9개와 최초 즉시 PID 종료 미확인 이력을 보존하고 후속 대조에서 자체 프로세스의 부재를 확인한다. 참여 51개·Antigravity 34개, 총 85개 검사와 문서/입력 집계를 동기화한다. Phase 0 진행 중·Phase 1 미착수다.

재개 저장점 `bde7b24`: 사용자 요청으로 위 19개 파일을 커밋·origin/main에 푸시했고 clean 상태에서 후속을 시작했다. 새 자체 TUI의 최초 hook 로드와 같은 실증에서 만든 CID의 명시 재개부터 확인한다. TUI 종료/PID 부재 후 설정을 비활성화·제거·재적용한 각 시작에서 native 목록을 대조하고, 같은 CID라도 새 PID의 이전 결합 거절을 확인한다. 일반 prompt/모델 입력·전역 설정 변경·다른 대화 조회는 추가하지 않는다. 실시간 적용 실패/기존 85개 결과를 이유 없이 반복하지 않는다.

재시작 부분 완료: 최초 TUI와 같은 자체 CID의 재개 3개에서 native 7개를 통과했다. 최초 hook 로드·재개 CID 일치·새 PID의 이전 pane 결합 거절·재개 shell의 CID 유지·기존/추가 사용자 hook 보존·제거/재적용 목록을 확인했다. 비활성화 파일의 `enabled:false`는 보존됐지만 group은 목록에 남았고 명시적 비활성 텍스트/실제 차단은 미검증이다. 참여 단위 53개(기존 51+신규 2), 로컬 shell 2개·provider 입력/답변 추가 0개·누적 54개/47개다. 자체 pane PID 4개/server 1개와 임시 디렉터리/프로젝트 hooks를 정리했고 바이너리/전역 설정을 보존했다. 근거는 `antigravity-restart-current.json`·`antigravity-restart-summary-current.json`이다. 사용자 요청으로 이 후속 변경을 커밋·푸시하며 Phase 0은 계속 진행 중이다.

2026-11-18 runtime 재개: 사용자 계속 요청으로 HEAD=origin/main=`6b31c7d`·clean 상태에서 시작했다. 캐시 1.5.1/archive digest·Python 3.13.1·소유 fixture 잔여물 부재를 확인했다. 새 `antigravity_hook_runtime_probe.py`에서 항상 활성인 PreInvocation guard와 별도 관측 group의 SessionStart/Stop을 대조한다. 시작 전 활성/비활성/제거/재적용과 자체 CID 명시 재개만 수행하며, 고정 차단 입력·최소 수집/집계·자원 정리·문서 동기화를 검증한다. 실제 모델 호출·Phase 1·formal review/다중 에이전트는 시작하지 않는다.

runtime 부분 완료: 최종 native 4개·참여 단위 61개가 통과했다. 자체 CID 하나를 명시 재개한 네 TUI에서 활성/비활성/제거/재적용의 Stop 역할을 대조했고 guard의 invocationNum=0·입력 hash·계보·fullyIdle/TERMINAL_CUSTOM_HOOK 종료를 확인했다. 최종 이벤트는 SessionStart 3개/PreInvocation 4개/Stop 13개다. 최초 성공 실행을 보존하고 로그 무결성/서버 오류에도 hook 복원을 시도하도록 보강한 최종 코드로 다시 확인했다. 차단 입력은 최종 4개/두 실행 전체 8개이며 추가 provider 입력/답변 0개·누적 54개/47개다. 두 실행의 소유 PID 10개/전역 설정·바이너리/원래 hook 보존을 후속 대조하며 cold runtime 외 live reload·인증된 RPC·installer/복구는 남긴다. Phase 0 진행 중·Phase 1 미착수다.

2026-11-18 추가 후속: Antigravity 공개 도움말·공식 문서/기존 근거에서 연결 대안 9개를 감사했지만 인증된 모델 없는 RPC 참여는 미검증이다. 이어 Claude 자체 대화의 CLI/native 명시 재개를 최종 10개로 확인했다. 새 PID 이전 결합 거절, 같은 PID의 원래 CID 복귀 후에도 비활성/이전 가입 세대 요청 거절과 새 명시 참여를 확인했다. 최초 합성 assistant 오분류의 raw unverified는 보존했고 정확한 placeholder 판독 회귀를 추가해 참여 단위 67개를 통과했다. 최종 shell 7개/전체 14개·추가 provider 입력/실제 모델 답변 0개·누적 54개/47개다. 사용자 picker/임의 CID·새 모델 입력 없이 원래 PID 6개 종료·임시 경로/설정·바이너리 보존을 후속 대조했다. Phase 0 진행 중·Phase 1 미착수다.

2026-11-18 Codex 후속 부분 완료: CLI 0.169.0의 experimental schema와 project layer/version은 확인했지만 native config API는 user config 쓰기만 허용했다. project 파일의 hooks.state도 native 신뢰/비활성으로 반영되지 않아 일반 입력은 제출하지 않았다. 최종 metadata/파일 8개·참여 단위 75개로 새 프로세스의 저장 상태/정의 hash readback·관측된 stale 변경 보존·게시 뒤 ack 전 child exit 17과 committed 재대조/재게시 금지·복구 중 외부 수정 보존을 확인했다. 초기 거절/guard 미신뢰 원본을 유지하며 전역 설정/공유 daemon 0.169.1과 자체 자원 정리를 후속 대조했다. native 영속 신뢰/runtime·installer/전원 장애와 Phase 1은 미검증/미착수다.

2026-11-18 전달/복구 부분 완료: `3b6a06e`·clean에서 기존 SQLite driver fixture를 확장했다. sender claim·receiver 접수·sender 접수 commit 경계의 child 종료와 응답 유실, 반복 복구/자동화 재개·잘못된 receipt/대상 변경·두 sender 경합의 19개 시나리오를 CGO 비활성/race로 확인했다. 각 실행 POST 16개·GET 23개·child 68개 회수/exit 17 18개·최종 전부 pause·복구 재전송 0개다. 고정 의존성의 캐시 부재 setup 실패는 raw로 보존하고 같은 버전만 준비했다. 제품 DB/daemon·native receipt/멱등성·논리적 완료·전원 장애는 미검증이며 Phase 0 진행 중이다.

2026-11-20 완료/고정 자료 부분 완료: `aee84b7`의 clean 저장점에서 자체 SQLite 계약 73개와 같은 사례의 race를 통과했다. 24개 도착 순서·중복/누락/충돌·대기/오류/배경/결합 보류, 완료 답변/규칙 자료 고정과 세 지점 transaction rollback/재열기를 확인했다. 실제 provider/모델/전송 0개이며 native authority/cursor·일반 논리적 완료·제품 scheduler/전송·process crash/전원 장애는 별도 미검증이다. Phase 0 진행 중이다.

진입 조건: 네 문서의 초안과 제품 우선순위를 확인하고, IC-01·IC-02의 사용자 선호를 반영한다. 코드 작업을 기록할 정상 Git 환경을 확보한다. 사용자의 구현 계속 요청에 따라 독립 제품·기존 CLI 인증 우선안을 작업 가정으로 유지한다.

후보 범위: `docs/evidence/phase0/`, 임시 실증 코드. 실제 채택할 소스 구조는 이 단계에서 정한다.

착수 기록: 2026-11-04 사용자가 구현 진행을 요청했다. 사용자가 일반 터미널에서 Go와 Git을 준비했고 Go 1.27.3 darwin/arm64와 `main` 초기화를 확인했다. 최초 Git 상태는 커밋이 없는 저장소의 `docs/` 미추적 상태다. 루트 Go 모듈은 표준 라이브러리 기반 진단 도구, `spikes/tui/`는 Bubble Tea 후보 실증용 별도 모듈로 분리한다. 에이전트 쉘의 Go 모듈 프록시 호스트 조회는 실패했으며 의존성 준비와 실제 테스트 결과를 구분해 기록한다.

2026-11-05 재개 기록: 사용자가 `doc-driven-designer-v1`으로 계속 진행하도록 요청했다. 시작 HEAD는 `5a3de08`이며 `git status --short --branch`에서 `main...origin/main`, 변경 파일 없음으로 확인했다. Antigravity 공식 manifest의 macOS ARM64 바이너리를 프로젝트 캐시에 내려받아 SHA512를 검증하고, 버전·도움말·모델 호출 없는 인증/연결 전제부터 확인한다. 로그인·workspace 신뢰가 필요하면 해당 지점과 독립적으로 가능한 Claude 관측 실증을 구분한다. Phase 0 종료 후 멈추는 사용자 요청을 유지한다.

추가 재개 기록: 사용자가 계속 진행하며 인증에 필요한 도움을 물었다. 시작 HEAD는 동일한 `5a3de08`, 이전 턴의 35개 변경/미추적 파일을 보존한다. 현재 계정 모델 실행은 확인돼 추가 로그인 전제가 아니라 동일 TUI의 로컬 RPC 결합 문제로 다룬다. 설치 바이너리의 discovery metadata 경로를 확인하고 자체 fixture PID·시작 시각·포트·파일 소유권이 일치하는 경우에만 로컬 CSRF를 메모리에서 사용한다. Codex 오류는 모델 입력 전에 동일 실행 구성의 무입력 초기화로 원인을 좁힌다.

저장 후 재개: 사용자가 2026-11-05 계속 진행하도록 요청했다. 시작 HEAD는 `4f415589d386ba8b3d63d3eeacc784dcdcd128d2`, `main...origin/main`이며 작업 트리는 clean이다. 기존 미검증 항목 중 Claude의 자체 loopback TUI API 오류와 파일 신호로 제어하는 배경 완료 후 재개부터 검증한다. Antigravity는 공식 Remote Control이 역방향 터널·웹 대시보드와 동일 TUI를 동기화함을 확인하되 로컬 연결 대안으로 승인 없이 활성화하지 않는다.

추가 발견: Antigravity TUI의 hook 자식에는 로컬 연결 필드가 없었지만 run_command의 자체 명령 자식에는 주소·CSRF·agentapi가 제공됐다. 명령의 실제 cwd·부모 PID·대화 ID·리스너 소유권을 대조해 같은 TUI의 대화를 HTTP 200으로 조회했다. 다음은 이 정보의 메모리 전용 bridge에서 메시지 1회·한글 초안 보존/원문 제출을 확인하는 실증이며 기존 TUI 전달의 합격은 아직 아니다.

저장 후보 검증 계획: `spikes/store/`의 별도 Go 모듈에서 고정한 modernc.org/sqlite와 합성 임시 DB만 사용한다. CGo 비활성 실행·트랜잭션/제약·WAL snapshot·commit 후 프로세스 종료 복구를 확인한다. 제품 저장 계층·스키마·migration이나 재전송 담당자를 구현하는 Phase 1과 구분한다.

다음 재개: 사용자의 계속 진행 요청으로 HEAD `4f41558`와 기존 45개 변경/미추적 파일을 보존하고 시작했다. 합성 pane·두 PTY client·별도 tmux 서버에서 popup의 선택/취소·호출 client 한정 이동·입력 위치 보존·대상 재시작 거절을 검증한다. Antigravity는 기존 idle 전달을 반복하는 대신 작업 중 전달의 원래 응답/후속 응답·초안 보존을 확인한다. 모든 변경은 Phase 0 실증 범위다.

2026-11-06 다른 PC 재개: 시작 HEAD는 `741a28ff677dd73e5507cca1c7a8d7410905200c`, `main...origin/main`이며 작업 트리는 clean이다. 경로는 `/Users/n250109005/project/t-multi-agent`이고 Go 1.27.3·tmux 3.5a·Python 3.13.1·설치 Antigravity 1.4.5를 확인했다. 다른 PC의 `.cache/antigravity/agy`는 이 PC에 없으므로 1.5.x 실증을 현재 설치본의 합격으로 옮기지 않는다. 먼저 모델 0회로 tmux의 다른 window/session 이동과 거절 경계를 확장한다. 다른 window의 공유 선택을 호출 client 한정 이동으로 표시하지 않으며 native callback과 실제 물리 입력으로 대조한다. Phase 1에는 진입하지 않는다.

사용자 입력기 피드백: 한글 상태에서 Ctrl+S가 동작하지 않아 불편하다고 보고했다. F5 제출 키·한글/물리 Ctrl+S 이벤트를 보강했고 Enter 줄바꿈·paste/목록의 비제출을 회귀 검사했다. 갱신한 실행 파일에서 사용자가 F5·Ctrl+S 모두 정상이라고 재확인했다. M-13 전체의 조합·포커스·스크롤 합격으로 확대하지 않는다.

권한 waiting 추가 계획: 현재 PC의 Claude hooks/peerProtocol 1 메타데이터는 모델 0회로 통과했다. 권한 전용 fixture로 `/usr/bin/true` 요청 1개와 peer 입력 1개를 시도한다. 권한 화면을 유지한 상태에서 전달한 뒤 Esc로 자체 요청만 취소하고 접수·흡수·보류·불명을 구분한다. 원래 작업은 실행하지 않고 자동 재전송하지 않는다. 기존 성공 실증은 반복하지 않는다.

2026-11-06 5016fc8 이후 계속: 사용자 요청으로 이전 변경 23개 파일을 `5016fc85e151babdf3b2a8f969f232b8ca214fb0`에 커밋했고 작업 트리 clean을 확인했다. Phase 0에서 Antigravity 전송 결과 불명/재시작 경계를 모델 없이 검증한다. 이전 공식 1.5.0 archive URL/SHA512로 프로젝트 캐시만 준비하며 설치 1.4.5·PATH·shell 설정은 바꾸지 않는다. 외부 provider 대신 자체 loopback trajectory 서버·합성 helper·실제 Unix socket worker로 helper 실패/시간 초과/응답 유실·같은 worker 재요청·worker 재시작을 검증한다. 제품 DB/전송 담당자는 Phase 1에 남긴다.

2026-11-06 grouped window 재개: HEAD `5016fc85e151babdf3b2a8f969f232b8ca214fb0`, origin/main보다 1개 앞서며 기존 Antigravity 코드·문서·근거 16개 변경/미추적 파일을 보존한다. 별도 tmux 3.5a 서버에서 호출 client의 전용 grouped session으로 다른 window 선택·왕복·초안/커서 보존·타 client 무전환·표식/대상/부착 client 변경 차단·정리를 모델 0회로 검증한다. 원본 session 소실 시 전용 session을 정리해 CLI까지 종료하지 않도록 확인한다. 제품에서 자동 생성하는 결정은 DC-46에 남기고 Phase 1에는 진입하지 않는다.

2026-11-06 추천안 확정 후 재개: 시작 HEAD `be5de7255959fb4328c5ca6f1c46a05cc7b25659`, origin/main보다 2개 앞서며 작업 트리는 clean이다. 사용자가 전용 tmux session 추천안을 채택하고 계속 진행하도록 요청했다. 같은 window/단독 client에서는 view를 만들지 않고, 다른 client가 있는 window 이동에서만 생성·사용 중 재사용·caller 이탈 후 조건부 정리·원본 소실 시 보존하는 분기를 Phase 0 별도 서버에서 검증한다. 단독 이동 결정 뒤 다른 client 부착 경합도 native 조건으로 막는다. 실제 제품 daemon/사용자 tmux 설치와 Phase 1은 미착수다.

2026-11-06 조건부 tmux 정책 저장 후: 사용자 요청으로 9개 파일을 `43070ce8965bd887aacb7ab955da65419819a47d`에 커밋했다. origin/main보다 3개 앞서며 시작 작업 트리는 clean이다. 다음 Phase 0은 Claude 권한 waiting 중 next 전달 후 정확한 foreground `/usr/bin/true`를 일회 승인해 원래 업무 유지와 peer의 독립 입력/답변 또는 흡수를 구분한다. 실행 전에 exact-command/한 번만 허용/명시 flag/답변-Stop 결합을 자동 검증하고 기존 신뢰한 테스트 프로젝트에서 입력 2개로 실증한다. waiting 기본 보류·재전송 금지·Phase 0 종료 후 중단을 유지한다.

2026-11-06 권한 승인 제한 저장 후: 사용자가 커밋하고 계속 진행하도록 요청해 15개 파일을 `dea3db97a1498af9204cb3140be35dab0a2ca4f2`에 저장했다. origin/main보다 4개 앞서며 시작 작업 트리는 clean이다. 다음 Phase 0은 Claude peer의 전송 전 상태 재검사와 실제 socket 쓰기 사이 경합이다. 공통 쓰기 helper·자체 Unix socket/상태 장벽으로 쓰기 전 보류·대상 변경·최종 관측 뒤 waiting 전환·EOF/응답 유실의 결과 불명을 확인한다. 실제 provider/model 제출 0회로 진행하며 Phase 1의 제품 대기열/영속 dispatch/복구는 구현하지 않는다.

2026-11-06 전송 경합 저장 후: 사용자 요청으로 12개 파일을 `0bac739c9515358c6bca0d4270c0e8a9ab4bab76`에 커밋했고 origin/main보다 5개 앞선 clean 상태에서 재개했다. 다음 Phase 0은 Claude cron이 남은 Stop과 원본 업무 완료의 구분이다. 정확한 이틀 뒤 예약 1개만 생성·ID를 확인해 즉시 삭제하는 두 입력 fixture를 구현하고 gate/도구 결과/Stop 결합을 먼저 자동 검증한다. 사용자는 Ghostty에서 한글 조합 중 F3 열기/닫기·여러 줄 붙여넣기·크기 변경에 문제 없음을 확인했다. 전체 M-13/Phase 0 완료로 확대하지 않고 Phase 1에는 진입하지 않는다.

2026-11-06 cron/Ghostty 저장 후: 사용자 요청으로 15개 파일을 `53adbef8edf887d78dc66d158d08cf04efc91a49`에 커밋했고 origin/main보다 6개 앞선 clean 상태에서 재개했다. 다음 Phase 0은 Antigravity 모델 0회 인증 인터페이스 조사다. 검증한 archive/캐시를 고정하고 공개 도움말의 실제 명령만 감사한다. 공식 auto-update opt-out을 메타데이터 자식 환경에 적용해 조회 중 교체 위험을 줄이고 digest guard를 유지한다. 광고되지 않은 auth/status 실행·모델 입력·로그인/로그아웃·전역 설정 변경은 하지 않는다. 전용 경로를 찾지 못하면 unknown을 유지하고 Phase 1에는 진입하지 않는다.

2026-11-06 커밋/푸시 후: 사용자 요청으로 Antigravity 메타데이터 14개 파일을 `e511a36b87f20af3ff5cc48dd195ad91e0732583`에 저장했고 741a28f 이후 7개 커밋을 origin/main에 정상 push했다. 시작 HEAD와 원격은 일치하고 작업 트리는 clean이다. 사용자는 일정이 더 걸려도 기반 완성도를 우선함을 확인했다. 다음 Phase 0은 Antigravity bridge의 실제 준비/소유 결합이다. anonymous pipe readiness·PID/CID/socket identity·기존 경로 보존·자신의 socket만 정리·실패 worker 회수를 모델 없이 검증한다. 제품 가입/복구 DB와 Phase 1은 미착수다.

2026-11-09 집 PC 재개: 사용자 요청으로 ctxbin `wmux/main`과 기준 문서를 읽었다. 시작 HEAD는 `3af9396406beaaa92687d8dc1c2f9311f0cca1e3`, `main...origin/main`이며 `git status --porcelain -uall`은 비어 있다. Python 3.9.6에서 먼저 bootstrap 실패 3개의 예상 거절 이유를 고정하고, 단위 검사·bootstrap 실제 IPC 13개·기존 장애 8개를 별도 자체 서버에서 실행한다. 이후 한글 조합 표시의 실제 커서 전환·좌표 검사를 진행한다. 모델 fixture·로그인·전역 설정은 이번 검증에 필요하지 않다. Phase 0 종료 후 중단 요청을 유지한다.

이전 작업의 시작 상태(5a3de08 저장 전): HEAD 3700933, 이전 턴의 문서·목록 데모·Codex 입력 보강·증거 16개 파일이 미커밋 상태다. 기존 변경을 유지하면서 공유 실증과 관측 클라이언트 범위 검사만 추가한다.

2026-11-10 회사 PC 재개: ctxbin `wmux/main`을 불러왔고 시작 HEAD는 `d6d319b7b93199f1f64e14b608fb634fc8735a27`, `main...origin/main`이며 작업 트리는 clean이다. Python 3.13.1을 확인했다. command-child의 환경 CID가 현재는 기록만 되고 HTTP 200만으로 bridge 시작을 허용하는 경계를 보강한다. 실제 collector 자식·자체 HTTP/helper/IPC로 환경/응답 CID·구조 불일치의 worker 생성 전 차단과 정상 readiness·snapshot/quit·회수를 검증한다. 모델/native CLI·로그인·사용자 설정은 실행하지 않는다. Ghostty 조합 표시는 사용자 확인 대기를 유지하고 Phase 1에는 진입하지 않는다.

2026-11-10 대화 결합 저장 후: 사용자가 커밋 후 계속 진행하도록 요청해 이전 변경 11개 파일을 `c4e1c77f35c005a7716379568d2d862b268e7a93`에 저장했다. origin/main보다 1개 앞서며 새 작업 시작 시 작업 트리는 clean이다. 다음은 bridge 준비 이후 등록 파일 열기·쓰기·짧은 쓰기 실패 시 직접 시작한 worker 회수다. 기존 socket identity와 교체 경로 보존·부분 기록 비승격을 자체 collector/HTTP/helper/IPC로 검증하며 모델/native CLI·사용자 설정은 실행하지 않는다. Phase 0 종료 후 중단·Phase 1 미착수를 유지한다.

2026-11-11 등록 실패 회수 저장 후. 사용자가 커밋 후 계속 진행하도록 요청해 이전 12개 파일을 `505b496139e8903f3ed081cc1dc3c3810377b8e7`에 저장했다. origin/main보다 2개 앞선 clean 상태에서 hook fixture의 종료 처리 실패를 검증한다. 프로세스 조회/종료 오류가 자체 서버 종료와 hook 복원을 건너뛰는 경계를 보강하고, 조회 불가와 프로세스 소멸·현재 설정 변경을 구분한다. 자체 fixture·모델/provider 입력 0회로 진행한다.

2026-11-11 실제 통합 검증 착수. 사용자가 Antigravity 통합 검증을 진행하도록 요청했다. 시작 HEAD는 `108dc8f`이며 origin/main보다 3개 앞선 clean 상태다. 기존 신뢰 테스트 폴더 `.cache/phase0-codex/proj`와 검증한 캐시 1.5.1 archive/manifest를 사용한다. 실행 전 버전·해시·모델 목록을 확인하고 자식 환경에 update opt-out을 적용한다. 별도 tmux 세션에서 bootstrap → 고정 메시지 1회 전달 → 한글 초안 보존/원문 제출 → bridge/서버 종료와 hook 복원을 정상 경로 테스트 입력 3개로 확인한다. 결과 불명 전송은 재전송하지 않으며 실제 제출/답변 수를 근거와 함께 집계한다. Phase 0 종료 조건은 계속 추적한다.

첫 실행은 `fixture_trust_required`로 모델 입력 0개에서 중단했고 자체 서버/원본 hook 복원을 확인했다. 이전 사용자 허용 범위인 같은 테스트 폴더의 신뢰를 기존 probe와 같은 명시 flag·화면 경로/Yes 선택·PID/시작 시각 검증으로 연결한다. 초기 보고서는 `antigravity-native-integration-trust-initial-current.json`으로 보존한다.

2026-11-11 pane 참여 검증 착수. 사용자가 기존 pane 참여·세션 식별 검증을 진행하도록 요청했다. 시작 HEAD는 `eb1c7e0`이며 origin/main보다 4개 앞선 clean 상태다. `spikes/participation/`의 임시 결합 검증과 별도 tmux 서버를 사용한다. 첫 native 경로에서 같은 cwd의 이미 실행된 Claude 테스트 pane 두 개의 PID registry를 읽고, 제외/재가입 세대와 실제 pane/server 교체를 검증한다. 모델 입력 없이 시작하며 서비스별 현재 대화 근거와 미검증 참여 UX를 기록한다. Phase 0에서 제품 DB/가입 registry를 만들지 않는다.

pane 참여 결과: Claude 2.1.311의 정확한 PID registry와 Codex CLI/공유 daemon 0.167.1의 자체 `/status`에서 CLI 생성 대화 ID 두 개를 구별했다. Antigravity 1.5.1은 실제 명령 자식의 환경/RPC CID를 같은 실행 pane에 결합했다. 공통 검증은 잘못된 관제탑/세션·제외/재가입 세대·native 조회 중 가입 변경·실제 pane respawn/동일 socket 경로 서버 교체를 검사한다. 총 38개(13/13/12)와 단위/회귀 51개(참여 14·Antigravity 34·popup 3)를 통과했다. Claude/Codex 모델 입력 0개·Antigravity 진단 입력/답변 1개씩이며 누적 입력/답변은 54개/47개다. 실제 자원/설정 정리와 바이너리 전후 해시를 확인했다. 가입 상태와 native ID 변조는 fixture 범위이며 제품 registry/참여 명령·설정 UX는 미구현이다. [통합 근거](evidence/phase0/pane-participation-summary-current.json), [실증 기록](evidence/phase0/RESULTS.md).

- [x] 설치 버전·CLI 인터페이스·실제 테스트 환경과 지원 기능 표를 기록한다. 미실증 기능을 확인된 것으로 표시하지 않는다.
- [x] Go 도구와 TUI 후보의 한글 입력·붙여넣기·스크롤·포커스·좁은 pane 동작을 비교 검증한다. 2026-11-28 IC-03 조건부 확정으로 Phase 0 범위를 닫았다. 실제 입력기 확인은 Phase 8에서 한다.
  - [x] 2026-11-09 실제 커서 전환·공통 렌더의 좌표 결합·입력창 높이 확보·긴 자동 줄바꿈 resize의 viewport 갱신을 구현했다. 6개 크기/3개 입력 18조합·placeholder·목록/포커스 이탈 중 resize와 복귀·좁은 화면 상태 식별을 포함해 TUI 17개 자동 검사/race/vet/build를 통과했다. `tui-real-cursor-home.json` 참조.
  - Phase 8로 옮김(2026-11-28 사용자 결정): Ghostty의 한글 조합 중 표시 확인(M-13). 실제 입력기 조합은 자동 검사로 판정하지 않는다.
- [x] 합성 관제탑별 소속 세션 목록 레이어의 열기·접기·검색·선택 의도·취소를 실증한다(RQ-44, IC-16). 데모에서는 실제 관제탑·pane·전송 대상을 바꾸지 않는다. 전역 tmux 바인딩과 실제 이동의 합격은 별도다. 2026-11-28 Phase 0 종료 판정: 아래 합성 실증과 tmux 3.4~3.8 이동 후보로 Phase 0 범위를 닫았다. 실제 조회 연결은 Phase 3, 실제 입력기 확인은 Phase 8에서 한다.
  - [x] F3/--picker 데모, 그룹별 소속·검색·접기·선택 미리보기·빈 탑·대상 소실·초안과 포커스 보존·좁은 화면 자동 검사, 80×24 PTY에서 세션 선택 미리보기와 정상 종료를 확인했다. 실제 입력기·제품 라우팅은 남았다.
  - [x] spikes/tmux의 별도 3.5a 서버·같은 window의 두 PTY client에서 실제 팝업·호출 client 한정 세션 이동/탑 복귀와 물리 입력 대상을 확인했다. 취소/왕복/리사이즈의 한글 초안·커서 보존, 같은 pane ID/새 PID 거절·active-pane 부재 차단·caller 연결 종료의 무전환을 통과했다. switch-client -c는 공통 pane을 바꿔 실패했으며 원래 키 대기열의 source-file/select-pane으로 보강했다. 전역 제품 키·다른 tmux 버전/window/session·실제 소속/가입 세대는 별도다.
  - [x] 2026-11-06 grouped 후보: 처음부터 그룹이 없는 원본에 호출 client 전용 session을 첫 유효 선택에서만 만들고 다른 window 이동·탑 복귀·원문 초안/편집 위치·두 client 실제 입력을 확인했다. 대상 PID/소유 표식/필수 flag/다른 client 부착 거절·native 최종 client 수 검사·빈 view 정리·원본 소실 시 마지막 pane 참조 보존도 통과했다. 기본안/기본 수명은 후속 사용자 결정으로 확정했다. 실제 제품 적용·기존 다중 session group·사용자 설정·다른 버전은 별도다.
  - [x] 2026-11-06 확정 추천안: 같은 window/단독 client 무생성·다른 client가 있는 window 이동만 view 생성·단독 이동 직전 부착 차단·caller 사용 중 재사용·caller 원본 복귀 후 빈 view 정리/재생성·원본 소실 보존을 별도 3.5a 서버에서 확인했다. 자동 검사 9개/관측 16개·서버/client 정리 true·모델 0회. `tmux-conditional-navigation-current.json` 참조. 제품 daemon/설치와 Phase 1은 미착수다.

- [x] Codex의 기존 thread 결합·대기열·이벤트와 메인 실행 후보를 검증한다. 초기 실행은 사용 한도로 차단됐고, 집 PC에서 입력 보강 후 격리 대기열 실증을 통과했다. 공유 daemon의 기존 pane 대응·메인 구조화 명령은 남았다. 2026-11-28 Phase 0 종료 판정: 공유 daemon 0.167.1의 pane 초대와 메인 계획 반환(code_mode_host 알림 포함)을 이후 확인했다. 사용 중인 TUI의 queued ID 재관측·멱등성·상태 경합은 Phase 2로 옮겼다.
  - 2026-11-04 집 PC 재실행: 사용 한도는 회복했지만 첫 turn이 저장되지 않았다. 빠른 합성 키 입력이 TUI에 실제 제출됐는지 확인하도록 실증 입력을 bracketed paste와 composer 표시 확인으로 보강한다. 화면 원문·계정 정보는 증거에 저장하지 않는다.
  - [x] 보강 후 격리 서버에서 결합·초안 보존·초안 원문 제출·대기열 clientId/답변 결합·진행 중 turn 이후 순서 검증 통과. 모델 호출 5회, thread 보관 완료. 공유 daemon의 기존 세션·pane 대응은 남았다.
  - [x] `probe codex-shared`에서 기존 daemon을 유지한 채 같은 cwd의 테스트 TUI 두 개를 pane ID·PID·시작 시각과 명시적 대화 ID로 결합한다. 확인한 fixture thread만 RPC·이벤트·승인 응답 범위에 넣고, 대기열의 정확한 대상과 다른 fixture의 무변경을 확인한다. /status의 단일 Session 필드와 원본 turn·cwd 대조로 통과했다. 모델 호출 3회, 테스트 thread 2개 보관, 공유 daemon 유지. 임의 사용자 pane의 자동 결합은 미구현이다.

이전 작업의 시작 상태(5a3de08 저장 전): HEAD 3700933, 이전 턴의 문서·목록 데모·Codex 입력 보강·증거 16개 파일이 미커밋 상태다. 기존 변경을 유지하면서 공유 실증과 관측 클라이언트 범위 검사만 추가한다.
- [x] Claude의 기존 대화 식별·hooks 적용 시점·관측·안전한 전달·메인 스트림을 검증한다. 2026-11-28 Phase 0 종료 판정: 아래 확인 범위로 닫고, 남은 두 항목은 Phase 2·4로 옮겼다.
  - [x] 모델 호출 없이 격리 TUI fixture의 명시적 session ID·pane PID와 해당 PID의 Claude registry만 대조해 peerProtocol 소켓 제공 여부를 확인한다. 신뢰·로그인 차단은 별도로 기록하고 키 파일·기존 사용자 대화는 읽지 않는다.
  - [x] 2026-11-05 사용자 승인 후 테스트 폴더만 Claude에서 신뢰했다. 터미널 fixture의 registry PID/sessionId/cwd와 peerProtocol 1·소켓·idle을 모델 0회로 확인했다.
  - [x] Python 표준 라이브러리 기반 `spikes/claude/probe.py`에서 직접 입력 → idle·답변 → 미제출 한글 초안 → 로컬 peer 소켓 전달 → transcript의 입력·답변·idle·초안 비병합을 확인한다. 키는 메모리에서만 쓰고 전송 후 불명 상태를 자동 재시도하지 않는다.
  - [x] `--extended`에서 origin.msg_id·송신 PID·native user UUID 접수 결합과 parentUuid/end_turn 답변 결합을 모델 5회로 확인했다. 한글 초안 원문 제출과 native busy 중 전달 후 별도 turn(4→5)의 응답 순서를 통과했다. 누락·중복·다른 세션·깨진 parent 연결의 자동 검사 4개도 통과했다. hooks·권한·질문·실패 조합은 남았다.
  - [x] `hooks_probe.py`로 SessionStart·UserPromptSubmit·Stop과 원본 입력 UUID/답변 ID를 2개 입력으로 대조했다. `--settings` 파일 수정은 실행 중 반영되지 않았고, 프로젝트 설정 watcher는 ConfigChange 후 변경 hook을 적용했다(추가 모델 0회).
  - [x] 권한 대기와 질문은 모두 native `waiting`이며 tool 이름·이벤트를 함께 봐야 한다. 권한 Esc 취소에는 오류 tool_result와 Stop 부재가 남았다. Read 실패에는 PostToolUseFailure 뒤 Stop/end_turn이 발생했다. 각 fixture 입력 1개이며 오류 결과를 업무 성공으로 승격하지 않는다.
  - [x] 실패 fixture에서 user형 tool_result를 새 사용자 지시로 오인하는 답변 결합 결함을 수정했다. 실제 기록 재생과 7개 Python 검사로 검증했다. 다른 입력·알 수 없는 도구 ID·혼합 메시지는 건너뛰지 않는다.
  - Phase 2·4로 옮김(2026-11-28): cron 발화/복구·일반 논리적 업무 완료와 일반 권한/도구 조합. 정확한 true 일회 승인 조합은 아래 후속 제한 판정을 따른다. 권한 waiting에서 peer를 보낸 뒤 자체 Esc 취소한 결과는 아래 최신 인계를 따른다. 질문 대기 중 전달의 별도 turn 보장은 아래 제한 판정을 따른다.
  - [x] 배경 fixture 입력 1개에서 Stop/end_turn 뒤에도 shell task가 running임을 확인했다. 즉시 transcript 조회의 경합을 보강하고 기존 기록 재생으로 native backgroundTaskId·입력·답변·Stop을 결합했다. TUI와 자체 child를 정리했으며 모델 재호출은 하지 않았다.
  - [x] 자체 loopback HTTP 400·더미 key의 print fixture에서 Stop/StopFailure 없이 native result의 subtype=success/is_error=true·종료 코드 1을 확인했다. 실계정/실제 모델 추론 0이며 headless 실패 판정만 검증했다.
  - [x] 자체 loopback HTTP 400의 TUI에서 native isApiErrorMessage/apiErrorStatus=400·원본 입력/첨부 parent 연결·StopFailure의 답변 해시·idle을 확인했다. Stop은 없고 실제 계정/모델 추론은 0이다.
  - [x] 파일 신호로 자체 배경 작업을 종료한 뒤 completed task ID·자동 알림 입력 UUID·후속 답변/Stop·배경 목록 0을 확인했다. 수동 입력 1개와 자동 후속 turn 1개를 구분한다.
  - [x] 일반 native hooks 구성의 peerProtocol 1을 모델 0회로 사전 확인했다. 질문 waiting 중 next 메시지 1개는 질문을 유지했지만 해소 뒤 queued_command 첨부로 흡수됐고 독립 peer user/답변이 없었다. 기존 기록 재생으로 msg_id·native delivery ID·흡수 이유·원래 질문 답변/Stop을 대조했다. 해당 상태는 자동 전달 자격이 없다.
  - Phase 2·4로 옮김(2026-11-28): cron 발화/복구·일반 도구/권한 조합·일반 업무 완료 전체와 상태 경합의 보류/복구. 권한 Esc 취소와 true 일회 승인 결과는 서로 구분한다.
  - [x] 43070ce 이후 정확한 foreground `/usr/bin/true` 첫 요청만 일회 승인하는 추가 실증을 수행했다. 도구는 성공했지만 peer가 현재 turn에 흡수돼 원본 예상 답변과 독립 peer turn이 없었다. 원본 부모 관계에 연결된 peer 답변/Stop을 모델 0회 재생으로 확인했다. waiting은 계속 보류하며 입력 2개·종료 답변 1개·재전송 0·TUI/서버 종료/PID 소멸을 확인했다. 자동 검사 20개와 실행 flag 차단 4개 통과. `claude-permission-approval-current.json`, `claude-permission-approval-bound-current.json` 참조.
  - [x] dea3db9 이후 idle/working probe의 공통 쓰기 helper와 실제 합성 Unix socket에서 상태/대상 재검사·쓰기 전 차단·마지막 관측 뒤 waiting 전환·EOF/시간 초과/예상 밖 응답의 경계 7개를 검증했다. 최종 관측 뒤 waiting으로 바뀌면 frame이 도착해 재검사만으로 원자적 전송을 보장할 수 없었다. native 조건부 전송과 제품 영속 복구는 미검증이며 모델/provider 제출 0·thread/socket/directory 정리 true다. `claude-peer-write-races-current.json` 참조.
  - [x] 0bac739 이후 실제 2.1.311에서 고정된 이틀 뒤 cron 하나를 생성하고 그 native ID만 즉시 삭제했다. 두 입력/답변·도구 결과/PostToolUse·Stop의 예약 개수 1→0을 결합했고 원본 업무 완료로 승격하지 않았다. 모델 0회 재생/기록 변조 거절과 후속 PID 소멸을 확인했다. 실제 발화/복구·제품 엔진은 별도다. `claude-cron-stop-initial-current.json`, `claude-cron-stop-bound-current.json` 참조.
- [x] Antigravity의 기존 대화 결합·종료·백그라운드 작업·안전한 전달·메인 스트림을 검증한다. 2026-11-28 Phase 0 종료 판정: 아래 확인 범위로 닫고, 남은 항목은 Phase 2로 옮겼다.
  - [x] 공식 manifest의 1.5.0 macOS ARM64 archive와 추출 바이너리를 SHA512로 대조해 `.cache/antigravity/agy`에 준비했다. 버전·도움말·모델 6개·빈 stream-json 초기화·`/usage`를 모델 0회로 확인했다. native install·shell 설정 변경은 하지 않았다.
  - [x] 53adbef 이후 캐시 1.5.1의 공개 version/help와 명령 13개를 감사했다. 인증 상태 전용 root는 없었고 임의 인증 조회/프롬프트를 실행하지 않았다. 공유 메타데이터 runner의 process-only update opt-out·명령 allowlist·archive/전후 해시를 확인했다. 호스트 모델 목록 6개와 sandbox 실패를 구분하며 인증은 unknown이다. 자동 검사 15개·모델/provider 입력 0회. `antigravity-auth-interface-current.json`, `antigravity-metadata-optout-current.json` 참조.
  - [x] strict headless에서 `gemini-3.8-flash-low`의 고정 JSON 계획을 1개 입력으로 확인했다. 모델 목록 조회만으로 로그인 준비를 확정하지 않는다.
  - [x] 사용자 승인 후 정확한 테스트 폴더만 TUI에서 신뢰했다. 자체 PID의 리스너 2개를 확인했지만 일반 TUI의 인증값 없는 RPC는 401이었다. 자체 CSRF를 넣은 별도 서버의 빈 registry는 조회됐으나 실제 TUI 입력 경로는 확인하지 못했다. 이 준비·차단 확인은 모델 0회·전달 0회다.
  - Phase 2로 옮김(2026-11-28): 임의 사용자 TUI의 참여 UX·일반 업무 완료/백그라운드/권한/질문/실패와 상태 경합. 아래의 같은 TUI 전달·순서 실증과 구분하며 내부 flag의 별도 서버를 기존 TUI 결합 성공으로 처리하지 않는다.
  - [x] 자체 프로젝트 hook의 SessionStart·PreInvocation 차단·Stop을 같은 대화 ID/부모 PID로 결합했다(모델 0회). run_command 자식에는 로컬 주소/CSRF/agentapi가 있었고, 자체 TUI 소유 포트에서 그 대화의 GetCascadeTrajectory HTTP 200을 확인했다. hook 자식의 필드 부재와 구분한다.
  - [x] 메모리 전용 bridge에서 native helper의 도움말/prefix를 대조하고 메시지 1회·한글 초안 보존/비병합·원문 Enter 제출을 입력 3개로 확인했다. 같은 대화의 step 0→3, 4→5(system message), 6→7과 idle을 결합했다. worker/TUI 정리·hooks 원복 완료. 임의 pane 참여·상태 조합·구조화 dispatch ID/idempotency는 남았다.
  - [x] --during-work의 입력 4개에서 전송 직전 RUNNING·원래 숫자 1~400 전체 답변 step 4→5·별도 system message 답변 6→7·한글 초안 원문 8→9를 확인했다. bootstrap에서 응답/수정본 중복으로 중단한 입력 1개는 자체 종료 DB/descriptor 재생으로 원인을 확인했다. 답변 결합은 plannerResponse.response로 고정했고 상태가 바뀌면 전송 전 차단한다. 두 실행의 worker/TUI 정리·hooks 복원도 확인했다.
  - [x] 2026-11-09 bootstrap 실패 이유 구분·private readiness·충돌/교체 경로 보존·worker 회수를 모델 없이 검증했다. Python 3.9.6 단위 19개·실제 bootstrap IPC 13개·기존 전송 장애 8개 통과, 모든 자체 worker/서버 정리 확인. native hook 전체·임의 pane 가입/영속 복구는 남았다. `antigravity-bridge-bootstrap-home.json`, `antigravity-bridge-faults-home.json` 참조.
  - [x] 2026-11-11 현재 PC의 캐시 1.5.1에서 strict bootstrap 명령 1회·private readiness·native peer·한글 초안 원문 제출의 입력/답변 3개씩을 확인했다. raw 보고서는 종료 판독 RuntimeError로 unverified를 유지하며 실제 TUI/worker 부재·hook 복원은 후속 모델 0개 검사로 확인했다. 종료 관측 경합을 별도로 재현/수정했고 자동 34개를 통과했다. 실제 당시 오류 분기는 미기록이다. `antigravity-native-integration-current.json`, `antigravity-native-integration-postflight-current.json` 참조.
- [x] 원래 CLI에서 입력 중인 상태와 관제 지시가 겹칠 때 원문과 대화 맥락이 보존되는지 확인한다. 2026-11-28 Phase 0 종료 판정: 세 서비스 모두 자체 fixture의 idle·도구 없는 작업 중에 한글 초안 보존과 비병합·원문 제출을 확인했다. 질문·권한 대기에서는 Claude가 입력을 현재 turn에 흡수해 자동 전달을 보류한다(DESIGN 5.8·5.9절). raw tmux 입력은 충돌을 막지 못해 자동 전달에 쓰지 않는다. 사용 중인 TUI의 통합 확인은 Phase 2와 Phase 8에서 한다.
- [x] 완료·응답 종료·질문·권한 요청·실패를 구분하고 마지막 답변을 원본 작업에 결합할 수 있는지 검증한다. 2026-11-28 Phase 0 종료 판정: 응답 종료·질문·권한·실패·배경 상태의 구분과 답변 결합을 서비스별 자체 fixture에서, 완료 계약 73개와 사용자 완료 확인 33개를 자체 SQLite에서 확인했다. 응답 종료는 업무 완료가 아니며, 일반 업무 완료의 근거는 Phase 2(서비스별)와 Phase 4(조건부 규칙)로 옮겼다.
- [x] 구조화된 메인 명령 반환과 provider별 모델 선택·인증 경로를 검증한다. 서비스별 로그인 상태 확인 명령의 로그인·미로그인 출력과 종료 코드, Antigravity의 간접 확인 가능 여부를 모델 호출 없이 확인한다(설계 10.1절). 2026-11-28 Phase 0 종료 판정: 세 서비스의 고정 계획 반환과 Codex·Claude의 로그인·미로그인 종료 코드를 확인했다. Antigravity에는 인증 상태 전용 명령이 없어 로그인 판정은 불명이다. 남은 항목은 Phase 4로 옮겼다.
  - [x] `spikes/planner/`의 고정 가상 ID/실행/조건 JSON Schema에서 Claude·Antigravity 각 1개 입력이 계획 검증·일반 도구 실행 0으로 통과했다. Codex는 2개 입력 모두 계획 반환은 통과했으나 native error item이 있어 전체 경로는 미검증이다. 두 번째 입력에서 오류 이벤트를 도구로 잘못 집계한 진단 코드를 수정했고 추가 모델 재호출은 하지 않았다.
  - [x] 추가 Codex 진단 입력 1개로 native error가 비활성화한 code_mode_host의 고정 제한 알림임을 확인했다. 정확한 알림 해시·실제 비활성 구성·도구 사용 0·유효한 계획을 재생해 현재 구성의 계획 반환을 통과로 판정했다. 다른 native 오류·구성은 계속 차단한다.
  - [x] `spikes/auth/`로 실제 호스트의 Codex·Claude 로그인(종료 코드 0)과 격리된 미로그인(종료 코드 1)을 모델 0회로 확인했다. 실제 logout·인증 파일 읽기·CODEX_HOME 변경은 하지 않았다. 제한된 sandbox의 자격 접근 실패와 호스트 계정 상태를 구분한다.
  - Phase 4로 옮김(2026-11-28): 실제 등록 ID·사용자 위임·모호한 지시·모델 선택 UI와 적대적 도구 제한, 로그인/미로그인 전 조합.

현재 구현·검증:

- `cmd/wmux/`, `internal/probe/`: 버전·도움말 기반 doctor, 메타데이터 전용 Codex JSONL 초기화·모델 목록 진단, 임시 tmux 소켓과 합성 입력 fixture.
- `internal/probe/ws.go`, `liverpc.go`, `isotmux.go`, `codexlive.go`: Unix socket WebSocket 최소 클라이언트, 허용 목록·서버 요청 거절 방식의 관측 RPC, 공용 격리 tmux 헬퍼, `probe codex-live` 실시간 실증. 공유 daemon에는 연결하지 않고 매 실행 격리 app-server를 띄운다. 모델 호출 전 사용 한도를 확인하고 `--allow-model-calls` 없이 실행하지 않는다.
- Codex 실시간 실증은 초기 폴더 신뢰·사용 한도 차단을 확인했고, 집 PC에서도 별도 승인 후 해당 테스트 경로만 신뢰 설정에 추가했다. bracketed paste·composer 표시 확인 후 격리 TUI thread·대기열·초안·답변·순서 검증을 모델 호출 5회로 통과했다.
- `spikes/tui/`: 데모 세션·대화·여러 줄 입력·상태 갱신·포커스·기록 이동·크기 변경을 실증하는 별도 모듈. 실제 에이전트 전송 기능은 없다.
- `spikes/participation/`: 선택한 pane의 서버/socket·PID/시작 시각·provider/native 대화와 관제탑/불변 session ID/가입 세대를 전후 재검사한다. 자체 Claude/Codex 각각 13개, Antigravity 명령 자식 연결 12개 통과. 합성 가입 상태이며 제품 저장·참여 명령을 구현한 것은 아니다.
- 루트·TUI 두 모듈의 빌드, `go test -race`, `go vet` 통과(2026-11-04 WebSocket·관측 RPC·입력창 판정 테스트 추가 후 재확인). TUI는 한글·영문 300줄의 붙여넣기 후 추가 줄바꿈, 갱신·리사이즈·포커스 전환 시 초안 보존, 기록 위치와 화면 크기를 검사했다.
- PTY에 한글·영문 두 줄을 붙여넣고 상태 갱신 뒤 보존, Ctrl+C 정상 종료를 확인했다. 실제 macOS 입력기 조합·사용자 tmux 내 UI 검증은 남았다.
- Codex stdio 메타데이터와 raw tmux 입력 충돌, 격리/공유 daemon의 자체 TUI thread 결합·전달·초안 보존은 확인했다. 이번 0.167.1 pane 초대는 모델 입력 없이 확인했다. 임의 사용자 pane 참여·논리적 업무 완료 전체는 미검증이며 메인 구조화 계획의 제한은 RESULTS를 따른다.
- 세부 명령·출처·지원 표: [Phase 0 실증 기록](evidence/phase0/RESULTS.md).

기준 검증: 합성 이벤트만으로 추측하지 않고 테스트 세션에서 식별·전달·원래 입력·완료 근거를 관측한다. 사용한 입력과 기대 결과를 반복 가능한 형태로 기록한다. 실사용 대화·인증값은 증거 파일에 넣지 않는다.

종료 조건: IC-03을 확정하거나 대체 후보를 기록하고, 세 서비스별 지원·미지원·불명 기능과 자동 전송 자격을 제시한다. raw tmux 입력만으로 입력 충돌을 보장할 수 없는 경우 성공으로 처리하지 않는다. 필수 요구를 충족할 경로가 없으면 대안과 영향을 정리하고 해당 연동을 전제로 한 구현에 진입하지 않는다.

Phase 0 종료 판정(2026-11-28). 사용자가 남은 결정을 모두 권장안으로 정한 뒤 Phase 0을 닫았다. IC-03은 조건부 확정했다. 세 서비스의 확인·미지원·불명과 자동 전달 자격(세 서비스 모두 기존 TUI 자동 전달 보류)은 [DESIGN 5.9절](DESIGN.md#59-phase-0-종료-판정)에 정리했다. 그 절에 관문을 넘지 못할 때의 대안과 영향도 적었다. 자동 전달을 전제로 한 구현은 Phase 2의 서비스별 관문을 통과한 뒤에만 켠다. 남은 검증은 Phase 2(서비스 관문), Phase 4(메인 위임·로그인 조합), Phase 8(사용자 직접 확인)로 옮겼다. 누적 provider 입력·답변은 54/47이다.

Files: Git 기준 `5b3c750`(Phase 0 진입 전, 문서만 있던 상태)부터 2026-11-28 작업 트리까지 373개(추가 372, 수정 1). 전체 목록은 `git diff --name-status 5b3c750 <Phase 0 종료 커밋>`으로 확인한다.

```text
M  docs/REQUIREMENTS.md
A  docs/DESIGN.md, docs/IMPLEMENT.md, docs/MANUAL_TEST_CHECKLIST.md
A  docs/evidence/phase0/            231 (RESULTS.md와 근거 JSON·JSONL·텍스트)
A  .gitignore, Makefile, README.md, go.mod, package.json
A  cmd/wmux/                          2
A  internal/probe/                   14
A  spikes/antigravity/               15
A  spikes/auth/                       2
A  spikes/claude/                    20
A  spikes/participation/             45
A  spikes/planner/                    2
A  spikes/store/                      7
A  spikes/tmux/                      19
A  spikes/tui/                        7
```

## Phase 1 — 관제 실행부·저장·통신 계약: 완료(2026-11-28)

Refs: RQ-01, RQ-04, RQ-05, RQ-06, RQ-07, RQ-14, RQ-34, RQ-35, RQ-36, IC-04, IC-05, IC-06, IC-07, IC-09, IC-14, M-07, M-10, M-11, M-12, M-18, M-23, M-24, RQ-44, IC-16, DC-45, DC-46, M-34

진입 조건: Phase 0에서 스택·식별·자동 전송 계약을 정했다.

후보 범위: `cmd/wmux/`, `internal/controller/`, `internal/store/`, `internal/transport/`, provider 공통 계약.

2026-11-28 진입 기록. 사용자가 Phase 0 커밋·푸시 뒤 Phase 1 시작을 요청했다. 시작 HEAD는 `ab8c395`(Phase 0 종료 커밋, Phase 0 `Files:` 블록의 종료 커밋)이고 `main...origin/main`, 작업 트리는 clean이다. Go 1.27.3 darwin/arm64, 루트 모듈 go 1.26.0. 실제 provider·tmux 서버·사용자 설정은 쓰지 않고 가짜 provider와 임시 폴더로만 검증한다.

작업 단계. 설계는 [DESIGN 12.1·12.2절](DESIGN.md#121-제품-저장소-v1)을 따른다. 각 단계는 단위·race 검사를 통과한 뒤 다음으로 넘어간다.

1. 저장소 기반: 상태 폴더 권한 확인, SQLite 열기(WAL·foreign key·쓰기 연결 하나), 스키마 v1과 migration 기록, 지원보다 새 스키마 거부.
2. 관제탑·세션·가입: `controller_id` 범위, 불변 `session_id`와 별칭, 가입 세대 증가·제외·재초대, pane 결합 사실 기록.
3. 관측·작업·답변 스냅샷: 원본 이벤트 ID 중복의 효과 한 번, 관측 세대, 작업 실행 상태 전이, 응답 종료와 완료의 구분, 스냅샷 고정.
4. 지시·조건·대기열: 등록 ID 반환, 결정적 조건 평가, 대상별 순서와 재정렬, 수정 버전과 취소 경합.
5. 전송 담당자와 가짜 provider: 5.1절의 공통 계약, 대상별 단일 전송 담당자, 시도 기록 commit 뒤 제출, 재시작 복구(자동화 일시정지, `dispatching`을 `delivery_unknown`으로, 자동 재전송 없음).
6. 데몬과 로컬 통신: `wmux daemon run`, 사용자 전용 Unix socket, 버전 있는 JSON 프레임, 스냅샷과 이벤트 순번, 누락 시 전체 스냅샷, UI·메인 실행부 종료와 데몬 분리.
7. 관제탑 목록과 편집 상태 계약: 목록 조회, `controller_id`별 초안 파일(0600), 다른 탑의 지시가 초안을 바꾸지 않음.

진행 기록.

- 1단계 완료(2026-11-28). `internal/store/`에 상태 폴더 확인(0700·0600, 심볼릭 링크·다른 소유자·열린 권한 거부, 기존 권한을 고치지 않음), SQLite 열기(WAL·foreign key·synchronous FULL·쓰기 연결 하나), `schema_migrations`와 스키마 v1(`schema/0001_init.sql`)을 넣었다. 지원보다 새 스키마는 파일을 바꾸지 않고 거부한다. 7절의 상태 이름과 가입·시도 규칙은 CHECK와 부분 unique index로도 막는다. 미정 시도(`dispatching`·`accepted`·`delivery_unknown`)가 있는 지시에는 새 시도를 만들 수 없고, `not_sent`만 다시 시도할 수 있다. 루트 모듈에 `modernc.org/sqlite v1.61.1`을 추가했다(spike와 같은 의존 버전). 검사 8개가 일반·race·CGo 비활성에서 통과했다.
- 2단계 완료(2026-11-28). `internal/controller/`에 관제탑 생성, 초대(불변 `session_id`, 세대 1), 제외, 재초대(새 세대), 결합 대조를 넣었다. 별칭은 한 탑 안에서 살아 있는 세션 하나만 가리킨다. 이전 세대와 다른 탑 범위의 요청은 아무것도 바꾸지 않고 거절한다. pane 재사용·native 대화 전환·다른 tmux 서버는 `ErrBindingChanged`로 알리고 다시 결합하지 않는다. 제외하면 provider에 넘기지 않은 지시를 `waiting_target`으로 보류하고, 재초대해도 이전 세대에 묶인 채 다시 시작하지 않는다(IC-12). 바뀔 때마다 같은 트랜잭션에서 이벤트를 하나 남긴다. 동시 재초대 8개 중 하나만 성공했다. 검사 7개가 일반·race에서 통과했다.
- 3·4단계 완료(2026-11-28). 관측은 원본 이벤트 ID별로 효과가 한 번이고, 같은 ID의 다른 내용은 거부한다. 원래 CLI의 직접 입력은 관측 세대를 올린다. 작업 상태는 관측을 따르지만(작업 중→`active`, 질문·권한→`needs_input`, 오류·끊김·불명→`needs_reconciliation`) idle만으로는 완료하지 않는다. 응답이 끝나면 답변을 불변 스냅샷으로 고정하고 `completion_pending`이 된다. 완료 보고에는 답변 뒤의 idle 관측, 그 사이 새 직접 입력 없음, 알려진 배경 작업 없음이 필요하다. 사용자 확인은 알려진 대기·오류·작업 중에는 거부하고 불명·끊김에서는 받되 불명을 함께 기록한다. 지시는 등록 ID를 돌려주고, 출처별로 공유 정책을 검사한다(공유 OFF에서 자율 메시지 거부, 끌 때 미전달 자율 메시지 취소). "응답 후" 규칙은 그 응답의, "완료 후" 규칙은 그 완료의 정확한 스냅샷을 같은 트랜잭션에서 자료로 고정한다. 원본 작업이 실패·취소되면 규칙은 대기한 채 알림만 남긴다. 수정·취소는 본 버전과 provider에 넘기기 전 상태에서만 된다. 제외의 보류 규칙을 고쳤다: 준비된 지시만 `waiting_target`으로 보류하고, 조건을 기다리는 규칙은 조건이 충족될 때 대상 세대가 끝나 있으면 보류한다.
- 5단계 완료(2026-11-28). `internal/providers/`에 5.1절 계약과 `fake/` 가짜 provider를 넣었다. 전송 담당자는 대상마다 대기열 순서의 첫 준비 지시를 고르고, 트랜잭션 안에서 일시정지·가입 세대·전송 중이거나 결과 불명인 지시 부재·idle·지시 버전과 내용을 다시 확인한 뒤 시도를 commit하고 나서 제출한다. 다음 지시는 앞 지시 접수 뒤의 새 idle 관측이 있어야 나간다. 영수증 없는 접수·오류·시간 초과는 `delivery_unknown`이고 다시 보내지 않으며 그 대상의 다음 지시도 사용자가 정리할 때까지 기다린다(다른 대상은 계속). `not_sent`는 사용자가 다시 시도할 때만 다시 나간다. 시작 때 복구는 모든 탑을 일시정지하고, 남은 `dispatching` 시도를 provider 기록과 정확히 대조될 때만 `accepted`, 아니면 `delivery_unknown`으로 둔다. 제출은 하지 않는다.
- 6·7단계 완료(2026-11-28). `internal/transport/`(socket 0600·같은 사용자 확인·버전 프레임·연결별 이벤트 이어 받기·공백 감지 재동기화), `internal/daemon/`(복구 → socket → 전송 주기, 출처는 메서드로 결정), CLI `daemon run|status`, `tower create|list`를 넣었다. 관제탑 목록은 탑별 설정과 소속 세션의 최소 메타데이터·주의 수를 주고, 같은 이름의 탑을 합치지 않는다. 초안은 `controller_id`별 0600 파일에 글과 커서만 원자적으로 저장하고, 비우면 지운다. 결과와 실행 방법은 [Phase 1 실증 기록](evidence/phase1/RESULTS.md)에 있다.

- [x] 불변 세션 ID·가입 세대·작업 실행·답변 스냅샷·전송 상태를 구현한다. 1~3단계.
- [x] 로컬 클라이언트 통신과 스냅샷·이벤트 재연결을 구현한다. 6단계.
- [x] 작업·규칙·대기열·전송 시도의 트랜잭션 저장과 복구를 구현한다. 1·4·5단계.
- [x] 대상별 전송 담당자와 결정적 조건 평가를 가짜 provider로 검증한다. 4·5단계.
- [x] 모델 프로세스 사용 불가와 UI 종료를 관제 실행부의 종료와 분리한다. 6단계. 메인 실행부는 상태 보고뿐이며 없어도 직접 지시와 규칙이 전송된다.
- [x] 관제탑별 이름·메인 설정·소속 세션의 목록 조회와 `controller_id` 범위를 구현한다(RQ-44, IC-16, M-34). UI 편집 상태가 다른 탑의 지시로 바뀌지 않는 계약을 정한다. 2·7단계. 화면 연결은 Phase 3이다.

기준 검증: 조건 미충족 시 비실행, 중복 이벤트, 가입 세대 변경, 같은 대상의 여러 항목, DB 저장 전후 중단, 전송 결과 불명 복구, 이벤트 누락 후 스냅샷 복원 등 상태 불변식을 테스트한다.

종료 조건: 가짜 provider로 대기열·복구·확인 불가 표시가 재현되고, DB만으로 규칙 상태를 복원한다. 외부 전송과 DB 커밋의 원자성을 가정하는 코드가 없어야 한다.

Phase 1 종료 판정(2026-11-28). 기준 검증의 항목은 모두 자동 검사로 재현했다: 조건 미충족 시 비실행, 중복 이벤트, 가입 세대 변경, 같은 대상의 여러 항목, DB 저장 전후 중단(실패 주입·DB 재열기), 전송 결과 불명 복구, 이벤트 누락 뒤 스냅샷 복원. 종료 조건도 충족했다: 가짜 provider로 대기열·복구·`delivery_unknown` 표시를 재현했고, DB를 다시 열어 대기열과 규칙을 복원했다. provider 제출은 항상 시도 commit 뒤 트랜잭션 밖에서 하고, 결과는 별도 트랜잭션으로 기록하며, 기록에 실패하면 시도는 `dispatching`으로 남아 다음 시작의 복구가 정리한다. 새 검사는 최상위 58개와 하위 9개이며 일반·race·CGo 비활성에서 통과했다. 정한 기본 동작은 [DESIGN 12.3절](DESIGN.md#123-phase-1-기본-동작)에 모았다.

Files: Git 기준 `ab8c395`(Phase 0 종료 커밋)부터 2026-11-28 작업 트리까지 35개(추가 28, 수정 7). 전체 목록은 `git diff --name-status ab8c395 <Phase 1 종료 커밋>`으로 확인한다.

```text
M  cmd/wmux/main.go, cmd/wmux/main_test.go
M  docs/DESIGN.md, docs/IMPLEMENT.md, docs/MANUAL_TEST_CHECKLIST.md, docs/REQUIREMENTS.md
M  go.mod
A  go.sum, cmd/wmux/control.go, docs/evidence/phase1/RESULTS.md
A  internal/store/          6 (paths.go, store.go, drafts.go, schema/0001_init.sql, 검사 2)
A  internal/controller/     9 (controller.go, tasks.go, instructions.go, dispatch.go, snapshot.go, 검사 4)
A  internal/providers/      2 (providers.go, fake/fake.go)
A  internal/transport/      5 (transport.go, client.go, peer_darwin.go, peer_linux.go, 검사 1)
A  internal/daemon/         3 (daemon.go, handler.go, 검사 1)
```

## Phase 2 — tmux와 세 서비스의 기존·새 세션 연결: 완료(2026-11-28)

Refs: RQ-02, RQ-03, RQ-12, RQ-13, RQ-14, RQ-15, RQ-16, RQ-17, RQ-19, RQ-29, RQ-32, RQ-43, IC-05, IC-06, IC-07, IC-11, IC-12, IC-15, M-02, M-03, M-04, M-16, M-17, M-18, M-19, M-22, M-31, M-33

진입 조건: Phase 1 통과, 해당 서비스의 실증 경로와 호환 버전이 정해졌다.

후보 범위: `internal/tmux/`, `internal/providers/`, 초기 설정·hooks 연결부.

2026-11-28 진입 기록. 사용자가 Phase 1 커밋을 푸시(`ab8c395..9ee75ed`)하게 한 뒤 Phase 2 진행을 요청했고, 이번 세션에서는 모델 호출이 필요할 때 따로 묻지 않고 실행하도록 허락했다. 시작 HEAD는 `9ee75ed`, `main...origin/main`, 작업 트리 clean. 설치 버전은 tmux 3.5a, Codex CLI 0.172.0, Claude Code 2.1.326, Antigravity(`agy`) 1.5.16이다(진행 중 같은 날 1.5.19로 자동 업데이트되어 Antigravity 판정은 1.5.19로 했다). 세 서비스 모두 Phase 0에서 검증한 버전보다 새것이므로 5.9절의 관문을 이 버전으로 다시 검증한다. 사용 중인 사용자 pane·대화·공유 daemon·전역 설정은 바꾸지 않고, 자체 tmux 서버와 테스트 폴더에서 검증한다.

작업 단계. 각 단계는 단위·race 검사와 자체 tmux 실증을 통과한 뒤 넘어간다.

1. tmux 연결부(`internal/tmux/`): 명시한 서버의 식별(socket 경로·dev/inode·서버 PID·시작 시각), pane 최소 메타데이터, 프로세스 계보, provider CLI 감지, 결합 캡처와 재검사. 화면 내용은 읽지 않는다.
2. 초대·참여 흐름: 관제탑의 tmux 서버에서 후보 조회, 관제에서 초대(pane 결합), 기존 pane에서 `wmux join`(호출 프로세스가 그 pane CLI의 자손인지 데몬이 확인하고, native ID는 CLI가 준 근거로만 받는다), 이전 결합 거절.
3. 서비스 어댑터: 로그인 상태 구분(RQ-43), 능력 보고, 관측과 응답 읽기. Codex → Claude → Antigravity.
4. 서비스별 관문 실증(실제 CLI·모델 호출): 통과한 서비스만 기존 TUI 자동 전달 능력을 `verified`로 올린다. 통과 못 한 경로는 `limited`·`unknown`으로 두고 자동 전달을 막는다.
5. 새 세션 실행: provider·프로젝트 루트·배치 지정, 실행 의도를 먼저 기록하고 재시작 때 표식으로 찾아 중복 실행하지 않는다.
6. 제외와 작업 중단·재개·재시작을 구분하고 지원 불가 기능을 표시한다.
7. 초기 설정·진단: 기존 설정 보존, 서비스별 로그인 구분, 미로그인 대상의 초대·새 세션·자동 전달 차단.

진행 기록.

- 1단계 완료(2026-11-28). `internal/proc/`(ps의 PID·부모·시작 시각·실행 파일, 계보), `internal/tmux/`(socket 경로를 명시한 서버만 사용, 서버 식별 키 `socket|dev:inode|pid|시작 시각`, pane 메타데이터, 정확한 pane 조회, provider CLI 감지)를 넣었다. 화면 내용은 읽지 않는다. tmux 3.5a는 없는 pane을 조회하면 오류 대신 빈 값을 돌려주므로 이를 `ErrPaneGone`으로 본다. 한 pane에 서로 다른 CLI가 둘 있으면 추측하지 않고 모호함으로 알린다. 같은 socket 경로의 새 서버, pane respawn을 다른 결합으로 구별했다. macOS에서 시스템 바이너리(`/bin/sleep`)의 복사본은 코드 서명 때문에 SIGKILL되므로, 가짜 CLI는 검사 바이너리의 복사본으로 만든다.
- 2단계 완료(2026-11-28). 결합에 에이전트 CLI 프로세스(PID·시작 시각)를 더했다(migration 0002, v1 DB를 데이터 보존한 채 올림). 통신 계층은 연결한 프로세스의 UID·PID를 요청에 싣는다(macOS `LOCAL_PEERCRED`·`LOCAL_PEERPID`). 데몬 메서드 `session.candidates`·`session.invite`·`session.join`·`session.exclude`와 CLI `wmux join`, `wmux session candidates|invite`, `tower create --tmux-socket`을 넣었다. 참여는 요청 프로세스가 그 pane 에이전트 CLI의 자손일 때만 받는다. 대화 ID는 Claude는 CLI PID의 레지스트리(같은 PID·pane과 같은 cwd·peerProtocol 1·사용자 소유 socket을 그 프로세스가 연 것을 `lsof`로 확인, 키 파일은 읽지 않음), Codex·Antigravity는 참여 명령이 CLI에게서 물려받은 `CODEX_THREAD_ID`·`ANTIGRAVITY_CONVERSATION_ID`로만 받는다. 관제에서 초대한 Codex·Antigravity pane은 대화 ID를 비워 두고 추측하지 않는다. 살아 있는 결합이 있는 pane은 같은 요청의 반복만 같은 세션을 돌려주고, 그 밖에는 `pane_taken`으로 거절한다. 자체 tmux와 가짜 CLI로 통합 검사 3개를 통과했다.
- 3단계 Codex(2026-11-28). Codex 0.172.0 실측: wmux가 띄운 stdio app-server의 `thread/queue/add`(우리가 정한 `clientUserMessageId`)를 실행 중인 일반 TUI가 가져가 실행했고 rollout의 `client_id`가 그 값과 같았다. 작업 중 넣은 항목은 `thread/queue/list`에 보였다가 현재 작업 뒤에 실행됐다. [근거](evidence/phase2/codex-live-queue-current.json). `internal/providers/codex/`(app-server 클라이언트·허용 메서드 3개, rollout 읽기, 시도별 결정적 client id, 제출·준비·접수 조회)와 데몬 관측(작업 시작·사용자 입력·응답 종료·실패한 turn 구분)을 넣었다. 실측으로 바뀐 설계: Codex 0.172.0은 `!` 명령을 TUI가 아니라 공유 daemon에서 실행한다(부모 계보가 daemon, `$TMUX`는 사용자 기본 서버, `TMUX_PANE` 없음). 그래서 Codex는 계보로 pane을 증명할 수 없어, 관제 초대가 일회용 짝 맞추기 코드를 발급하고 그 CLI의 `!wmux join --code`가 대화 ID를 주장하며, 데몬이 rollout에서 발급 뒤 그 코드가 든 셸 명령과 pane과 같은 cwd를 확인한 뒤 결합한다(migration 0004). 실제 제품 경로 검사는 짝 맞추기 확인·전송·TUI 소비·"시작됨"까지 통과했고, 답변 단계는 사용자 Codex 계정의 사용 한도로 모델이 답하지 못해 미확인이다(한도가 풀리면 다시 실행). 이때 오류로 끝난 turn은 답변 없이 `error`로 기록되도록 고쳤다.
- 3단계 Claude(2026-11-28). Claude Code 2.1.326 실측: `!` 명령이 CLI의 자식으로 돌고 `TMUX_PANE`이 있다. idle에서 보낸 peer 메시지는 기록에 `origin.msg_id`가 같은 별도 turn이 되고 답변이 그 항목을 부모로 이어졌다. 초안도 보존됐다. [근거](evidence/phase2/claude-live-peer-current.json). `internal/providers/claude/`(제출은 idle에서만, 쓴 뒤 기록의 접수 항목을 기다림, 시도별 결정적 msg_id, 접수 조회, 기록 읽기)와 데몬 관측(레지스트리 상태, 사용자 항목, `end_turn` 답변)을 넣었다. 실제 제품 경로 검사(`!wmux join` → 직접 지시 → peer 전달 → 접수 → "시작됨" → 답변 스냅샷 → `completion_pending`)를 통과했다. [근거](evidence/phase2/claude-product-live-current.json).
- 3단계 Antigravity(2026-11-28). `!` 명령은 CLI의 자식으로 돌지만 대화 ID가 없다. 업데이트 전후의 첫 실측에서는 `TMUX_PANE`도 없었고, 1.5.19에서는 `TMUX_PANE`이 있었다. [근거](evidence/phase2/antigravity-shell-env-current.json). 참여 요청에 pane이 없으면 데몬이 요청 프로세스의 계보로 관제탑 서버의 pane을 찾도록 일반화했다. Antigravity는 pane만 결합하고 대화 ID는 비워 두며, 기존 TUI로의 로컬 전달 경로가 없어 제출 능력은 `unknown`으로 보고한다. 전송 담당자는 제출 능력이 `verified`·`limited`가 아니면 보내지 않는다. `wmux daemon run`은 세 어댑터를 붙여 실행한다.
- 3단계 로그인(2026-11-28). 상태 값을 DESIGN 10.1절 이름(`ready`·`logged_out`·`not_installed`·`unknown`)으로 정했다. Codex는 `codex login status` 종료 코드, Claude는 `claude auth status`의 `loggedIn`만 읽고(계정 필드는 버림), Antigravity는 `unknown`이다. 1분 캐시를 두고 전달 준비 검사에서도 확인한다.
- 4단계 관문 판정(2026-11-28). 실제 CLI로 판정했다: [DESIGN 5.10절](DESIGN.md#510-phase-2-서비스별-관문-판정). 세 서비스 모두 `verified`에 이르지 않았다(Codex·Claude 전달 `limited`, Antigravity `unknown`). 전송 담당자는 `limited` 경로로 사용자가 지금 보낸 지시(`user_direct`·`user_relay`, 조건 `immediate`)만 보내고, 조건부·규칙·메인 계획·자율 전달은 이유를 표시해 대기시킨다. Claude 제품 경로는 같은 pane 재시작 뒤 이어지는 답까지 통과했다. Codex 답변 단계는 계정 사용 한도로 미확인이다.
- 5단계 새 세션 실행(2026-11-28). `session.launch`·`wmux session launch`: 실행 의도를 먼저 기록하고(migration 0005), 별칭·절대 경로를 pane 생성 전에 검사한 뒤 새 창이나 나눈 pane에서 CLI를 실행하고 `@wmux_launch` 표식을 단다. Claude는 `--session-id`로 대화 ID를 정해 registry로 확인하고, Codex는 짝 맞추기 코드를 안내한다. 재시작 때는 표식으로만 찾아 마저 결합하고, 표식이 없으면 실패로 남겨 다시 띄우지 않는다. 결합 직후 멈춘 경우도 같은 결합이면 그 세션으로 마무리한다.
- 6단계 제외·중단·재개·재시작(2026-11-28). [DESIGN 6.4절](DESIGN.md#64-제외작업-중단재개재시작). 재개·재시작은 같은 세션의 새 가입 세대이고 이전 세대 지시를 보류한다(`Continue`). 재시작은 idle·사용자 확인 뒤 검증한 CLI에 SIGTERM만 보내고, CLI가 pane 자신이면 `remain-on-exit`로 pane을 남겨 같은 자리에서 다시 띄운다(자체 서버의 하나뿐인 pane에서 서버가 함께 꺼지는 것을 실측으로 찾았다). 작업 중단은 세 서비스 모두 미지원으로 보고한다. `wmux providers`가 능력 수준과 이유를 보여 준다. 실측: Claude 재시작 뒤 이어지는 답, Codex 실행·재시작 뒤 같은 thread 재확인(모델 호출 0회).
- 7단계 초기 설정·진단(2026-11-28). `wmux setup`은 상태 폴더·tmux 3.4 이상·CLI 버전과 로그인을 확인만 하고 설정 파일을 바꾸지 않는다. 데몬도 시작 때 tmux 3.4 이상을 확인한다. 로그아웃·미설치 서비스는 초대·참여·새 세션·재개·재시작을 거절한다.
- 마무리 수정(2026-11-28). 반복 실행에서 재개·재시작 검사가 6회 중 3회 실패했다. 관측 주기가 막 끝난 가입 세대에 기록하려다 오류가 났고, 그 오류로 데몬이 멈췄으며 socket이 열린 채 "database is closed"를 응답했다. 끝난 세대는 그 주기에서 건너뛰고(짝 맞추기 확인도 같음), 데몬은 어떤 이유로 멈추든 DB보다 socket을 먼저 닫는다. 수정 뒤 race 20회와 전체 묶음 4회가 통과했다. 짝 맞추기의 단위 검사(codex·controller)를 더했다.

- [x] 명시한 tmux 서버에서 최소 메타데이터로 초대 후보를 찾는다. 1·2단계.
- [x] 관제에서 초대하는 흐름과 기존 pane에서 참여하는 흐름을 구현한다. 2·3단계(Codex는 짝 맞추기 코드).
- [x] Codex, Claude, Antigravity 순서로 연결·이벤트·응답 읽기·전달 기능을 구현하고 각각 증거를 기록한다. 3단계. Antigravity는 pane 결합만 되고 나머지는 `unknown`·미지원으로 보고한다.
- [x] Phase 0에서 옮긴 서비스별 관문(2026-11-28). 그 시점의 CLI 버전에서 [DESIGN 5.9절](DESIGN.md#59-phase-0-종료-판정)의 "불명"과 5.8절의 해제 조건을 검증한다. 통과 전까지 그 서비스의 기존 TUI 자동 전달은 꺼 둔다.
  - [x] Codex: 사용 중인 TUI에서 원래 시도와 queued ID의 재관측, 입력·초안·상태 경합, 멱등성, 일반 업무 완료. 판정 `limited`(5.10절). 재관측·queue 경합·답변 결합 확인(답변은 한도가 풀린 뒤 재실행), native 멱등성 미지원, 승인 대기 중 queue 미확인.
  - [x] Claude: 일반 재개 복구, 허용 상태의 독립 전달과 상태 경합 보류, cron 발화/복구, 일반 도구·권한 조합, 일반 업무 완료. 판정 `limited`(5.10절). 재시작 뒤 이어지는 답·idle 독립 전달·답변 스냅샷 확인, 대기 흡수 경합은 idle에서만 써서 피함, cron·도구·권한 조합 미확인.
  - [x] Antigravity: 모델 없는 기존 TUI 인증 결합, 두 native 대화의 구별, 구조화 dispatch ID와 재접속 접수, 임의 TUI 참여 UX, 업무 완료·백그라운드·권한·질문·실패와 상태 경합, 로그인 판정. 판정 `unknown`(5.10절). `!wmux join`으로 pane은 결합되지만 대화 ID가 없어 나머지는 판정할 수 없다. 로그인도 `unknown`.
- [x] provider·프로젝트 루트·배치를 지정한 새 세션 실행과 중복 실행 없는 등록 복구를 구현한다. 5단계.
- [x] 제외와 작업 중단·재개·재시작을 구분하고 지원 불가 기능을 표시한다. 6단계.
- [x] 기존 설정을 보존하는 초기 설정·연동 진단을 제공한다. 서비스별 로그인 상태를 구분하고 미로그인 대상의 초대·새 세션 실행·자동 전달을 막는다(RQ-43). 3·7단계.

기준 검증: 세 서비스별 기존 대화 유지, 네이티브 ID 결합, 직접 입력과 관제 입력의 교차 사용, pane 재사용, 잘못된 cwd, 권한 대기 중 전달, 제외 후 오래된 전송 차단을 검증한다.

종료 조건: 세 서비스의 검증표에 근거가 있고, 가입하지 않은 세션의 내용을 수집하지 않는다. 불명 상태에서 자동 전송하지 않으며, 지원하지 못한 필수 기능이 있으면 후속 단계에서 해결된 것으로 가정하지 않는다.

Phase 2 종료 판정(2026-11-28). 기준 검증: 세 서비스별 기존 대화 유지(초대·참여가 CLI를 건드리지 않음, Claude·Codex 재시작 뒤 같은 대화), 네이티브 ID 결합(Claude registry, Codex 짝 맞추기, Antigravity는 없음), 직접 입력과 관제 입력의 교차(Claude idle 전달, Codex queue, 직접 입력은 새 입력으로 관측), pane 재사용(`pane_taken`, 같은 socket의 새 서버·respawn 구별), 잘못된 cwd(짝 맞추기의 cwd 불일치 거절, 상대 경로 실행 거절), 권한 대기 중 전달(Claude는 status가 idle일 때만, Codex는 대기 상태에서 보내지 않음), 제외 후 오래된 전송 차단(제외·재개·재시작 때 이전 세대 지시 보류)을 자동 검사와 자체 실측으로 확인했다. 종료 조건: 세 서비스의 검증표와 근거는 [DESIGN 5.10절](DESIGN.md#510-phase-2-서비스별-관문-판정)과 [Phase 2 실증 기록](evidence/phase2/RESULTS.md)에 있다. 관측은 가입한 세션의 대화 기록만 읽는다. 전송 담당자는 `unknown`·`unsupported`에서 보내지 않고, `limited`에서는 사용자가 지금 보낸 지시만 보낸다. 충족하지 못한 필수 기능(세 서비스의 `verified` 전달, 작업 중단, Antigravity의 대화 결합)은 해결된 것으로 가정하지 않고 5.10절에 남겼다. 남은 실측이던 Codex 답변 단계는 같은 날 한도가 풀린 뒤 다시 실행해 통과했다([근거](evidence/phase2/codex-product-live-current.json)). 정한 기본 동작은 [DESIGN 12.4절](DESIGN.md#124-phase-2-기본-동작)에 모았다.

Files: Git 기준 `9ee75ed`(Phase 1 종료 커밋)부터 2026-11-28 작업 트리까지 70개(추가 52, 수정 18). 전체 목록은 `git diff --name-status 9ee75ed <Phase 2 종료 커밋>`으로 확인한다.

```text
M  cmd/wmux/control.go, cmd/wmux/main.go
M  docs/DESIGN.md, docs/IMPLEMENT.md, docs/MANUAL_TEST_CHECKLIST.md, docs/REQUIREMENTS.md
M  internal/controller/controller.go, dispatch.go, dispatch_test.go
M  internal/daemon/daemon.go, handler.go
M  internal/providers/providers.go, fake/fake.go
M  internal/store/store_test.go
M  internal/transport/transport.go, peer_darwin.go, peer_linux.go, transport_test.go
A  cmd/wmux/                 6 (setup.go, 검사 5: join, launch, live_claude, live_codex, live_codex_restart)
A  docs/evidence/phase2/     6 (RESULTS.md, 근거 JSON 5)
A  internal/controller/      5 (observing.go, pairing.go, launches.go, resume.go, 검사 1)
A  internal/daemon/          5 (sessions.go, observe.go, launch.go, continue.go, 검사 1)
A  internal/proc/            2 (proc.go, 검사 1)
A  internal/tmux/            4 (tmux.go, version.go, 검사 2)
A  internal/providers/      16 (login.go, 검사 1, codex/ 8, claude/ 4, antigravity/ 2)
A  internal/store/schema/    5 (0002~0006)
A  spikes/codex/ 2, spikes/claude/phase2_probe.py
```

## Phase 3 — 기본 관제 UI·명령·알림: 완료(2026-11-28)

Refs: RQ-01, RQ-04, RQ-06, RQ-07, RQ-18, RQ-19, RQ-20, RQ-26, RQ-27, RQ-28, RQ-30, RQ-31, RQ-32, RQ-43, QG-01, QG-02, QG-03, QG-04, QG-05, M-05, M-13, M-14, M-15, M-19, M-24, M-33, RQ-44, IC-16, DC-45, DC-46, M-34

진입 조건: Phase 0의 UI 선정과 Phase 2의 세션 조회·전달 계약이 확정되었다.

후보 범위: `internal/tui/`, CLI 하위 명령, 알림·클립보드 연결부.

2026-11-28 진입 기록. 사용자가 Phase 2 커밋 푸시(`9ee75ed..0cc7fd0`)와 권장안대로 진행을 요청했다. 함께 정한 것: 12.3절(Phase 1)·12.4절(Phase 2) 기본 동작과 IC-17을 그대로 수용, wmux 전용 연결 방식은 지금 만들지 않고 Codex·Claude 관문은 Phase 5 시작 때 다시 판정, Codex 답변 단계는 사용 한도가 풀린 뒤 다시 실행(20:22 재실행 통과), Phase 3 진입. 시작 HEAD는 `0cc7fd0`, `main...origin/main`, 작업 트리 clean. 화면 계약은 [DESIGN 11.2절](DESIGN.md#112-phase-3-화면-계약)을 따른다. 사용자 tmux 서버에는 키를 등록하지 않고 자체 tmux 서버에서만 검사한다.

작업 단계. 각 단계는 단위·race 검사와 자체 tmux 실증을 통과한 뒤 넘어간다.

1. 데몬 읽기 API: 최근 답변 목록, 미리보기(가입한 세션의 pane만, 결합 재검사 뒤), 이동 대상 확인.
2. 관제탑 화면(`wmux ui`): 세션 목록·상태·주의, 이벤트 기록, 입력창(`!A` 대상 문법, 전달 시점 선택, 초안 복원), 대기열, 답변 선택·복사·중계, 미리보기, 좁은 화면 탭, 도움말.
3. 목록 레이어(`wmux pick`)와 팝업(`wmux popup`): 관제탑 → 세션, `/` 검색, 접기 저장, 탑 선택·세션 이동·취소 구분.
4. 원래 pane 이동: Phase 0 이동 후보(직접 이동, 호출자 전용 view, 3.8 공유 선택, modal pane, 보류·허용 화면)를 Go로 옮기고 자체 서버에서 확인한다.
5. 호출 키: `wmux keys status|install|remove`(11.1절 규칙). 자체 서버에서만 검사한다.
6. 알림과 진단 화면: 완료·질문·권한·결과 불명 알림, 설정, 로그인·능력 표시.
7. 구조화 CLI: `wmux send`, `wmux queue`, `wmux replies`.

진행 기록.

- 1단계 데몬 읽기 API(2026-11-28). `session.locate`(가입과 결합을 지금의 pane과 다시 대조, 바뀌었으면 거절), `session.preview`(같은 확인 뒤 화면 끝 일부, 저장 안 함), `replies.list`, `events.recent`, `sessions.panes`를 넣었다. `instruction.rule`은 `source_session`(그 세대의 현재 작업)을 받는다.
- 2단계 관제탑 화면(2026-11-28). `internal/tui/`의 관제탑 화면: 세션 목록(생성 순서 고정, 상태·주의·대기 수), 기록(이벤트를 한 줄씩, 원문 위치 기준 스크롤), 상세(답변/대기열/미리보기), 입력창(`!별칭` 대상, F7 시점, F5/Ctrl+S, 초안 복원 표시), 좁은 화면 탭, 도움말·진단(F8)·중계 확인·F3 목록. 고른 세션의 가입 세대가 바뀌면 한 번 보내지 않고 알린다. Phase 0 데모의 실제 커서 연결과 기록 뷰를 옮겨 왔다.
- 3·4단계 목록 레이어와 이동(2026-11-28). `wmux pick`(탑 → 세션, `/` 검색, 접기 저장, `a` 주의 목록, 보류 화면), `wmux popup`(호출 client의 팝업, 경로 파일), `internal/tmux/move.go`(Phase 0 이동 후보의 Go 판). 3.5a와 3.8 자체 서버에서 경로 5종·view 수명·보류를 실제 client로 확인했다. 3.8 검사를 위해 공식 소스를 Phase 0과 같은 설정으로 다시 빌드했다(scratch 폴더). `active-pane`이 없는 client는 처음에 보류 화면에서 켤지 묻게 했다가, 사용자 결정 A+C(아래)로 바꿨다.
- 5단계 호출 키(2026-11-28). `wmux keys status|install|remove`: 사용자 설정 파일에 적힌 키는 실행 중에 바꾸지 않고, 쓰이는 키는 `--yes`가 있어야 바꾸며, 등록·해제 뒤 다시 읽는다. 실제 팝업 끝단 검사(키 → 팝업 → 선택 → 그 client만 이동, Esc 취소)를 3.5a·3.8에서 통과했다. 사용자 tmux 서버에는 등록하지 않았다.
- 6단계 알림과 진단(2026-11-28). 데몬이 질문·권한 대기, 오류, 응답 종료, 결과 불명을 한 번씩 알린다(관제탑 tmux client 메시지 기본 켬, macOS 알림 기본 끔, `settings.json`). 진단 화면은 서비스별 로그인과 능력 수준·이유를 보여 준다.
- 7단계 구조화 CLI(2026-11-28). `wmux send`·`queue`·`replies`, `wmux sidebar`.
- Codex 답변 단계 재실행(2026-11-28 20:22). 한도가 풀린 뒤 `TestLiveCodexDeliveryThroughTheProduct`가 queue 전달 → 시작됨 → 답변 스냅샷 → `completion_pending`까지 통과했다(모델 호출 1회). Phase 2 판정표(DESIGN 5.10절)의 Codex 답변 칸을 "확인"으로 고쳤다. 전달 능력은 다른 관문 때문에 그대로 `limited`다. [근거](evidence/phase2/codex-product-live-current.json).
- 사용 한도(2026-11-28). Codex 계정이 실제로 한도에 걸린 동안 소유 app-server의 `account/rateLimits/read`가 모델 호출 없이 `ordinaryUsageAllowed: false`와 풀리는 시각을 돌려주는 것을 확인했다. Codex 로그인 상태에 `usage_limited`를 더해 전달은 기다리고 초대·참여는 받는다. `wmux setup`과 진단 화면에 풀리는 시각이 보인다. [근거](evidence/phase3/codex-usage-limit-current.json).
- 사용자 결정 A+C(2026-11-28, Phase 3 커밋 `ea3bb94` 뒤). 3.8 미만에서 `active-pane`이 없는 client도 3.8 공유 선택 규칙으로 판단해, 다른 client가 대상 window를 보지 않으면 바로 이동한다. 볼 때만 보류하고 그 client에 켤지 묻는다. 3.5a에서 보통 붙은 client로 같은 window·다른 window 이동, 다른 client가 볼 때의 보류와 켠 뒤 이동(다른 client는 그대로)을 검사했다. 팝업 끝단 검사도 보통 붙은 client로 바꿔 3.5a·3.8에서 통과했다. [DESIGN 11.1·12.5절](DESIGN.md#111-관제탑별-목록-레이어).
- 결과와 실행 방법은 [Phase 3 실증 기록](evidence/phase3/RESULTS.md)에 있다.

- [x] 목록·검색·그룹·상태 필터·주의 목록과 작업 요약을 구현한다. 2·3단계. 작업 요약은 상태·주의·대기 수다(자연어 요약은 Phase 4).
- [x] 원래 pane으로 이동, 미리보기, 명시적 대상·전달 시점 선택을 제공한다. 2~4단계.
- [x] 최근 답변 선택·복사·추가 지시·출처 및 전달 내용 확인을 구현한다. 2단계.
- [x] 팝업·사이드바·도움말과 입력 버퍼·스크롤·포커스 유지 동작을 구현한다. 2·3·7단계.
- [x] 관제탑 → 소속 세션 목록 레이어를 실제 조회에 연결하고, 탑 선택·pane 이동·취소를 구분한다. 안정된 ID·가입 세대를 재검사하고 탑별 초안과 검색·접기 상태를 보존한다(RQ-44, IC-16, M-34). 3·4단계. 검색어는 목록을 닫을 때 지운다(11.1절 결정).
- [x] 완료·질문·권한 알림과 진단 화면을 연결한다. 로그인 필요·사용 한도 소진 상태와 조치 안내를 표시한다. 6단계. 사용 한도는 Codex만 판정한다(모델 호출 없이 `account/rateLimits/read`, 풀리는 시각 표시). Claude·Antigravity는 한도로 실패한 turn을 오류로 알린다.

기준 검증: 상태 갱신 중 편집 값·커서·스크롤이 유지되는지, 사라진 대상에 지시가 잘못 전달되지 않는지 검증한다. 한글 조합과 실제 붙여넣기·키 전달은 이 Phase에서 자동 검사와 격리 PTY로 확인하고, 실제 터미널의 사용자 수동 검증은 Phase 8에서 한다.

종료 조건: 사용자가 원래 CLI와 관제 UI를 오가며 직접 지시·수동 중계를 할 수 있다. QG 항목은 실제 관측 근거로 판정한다.

Phase 3 종료 판정(2026-11-28). 기준 검증: 상태 갱신·폭 변경 중 편집 값·커서·스크롤 유지(자동 검사), 사라진 대상·바뀐 세대·제외된 세션에 보내지 않음(화면과 목록 레이어 모두), 한글 커서 좌표·붙여넣기·키 전달은 자동 검사와 `script`로 붙인 실제 tmux client로 확인했다. 실제 터미널의 사용자 확인은 Phase 8이다. 종료 조건: 원래 CLI(tmux 키로 pane 이동)와 관제 화면(직접 지시·수동 중계·대기열 정리)을 오가는 경로를 끝단 검사로 확인했다. QG 항목은 자동 검사 근거만 있고 실제 관측 판정은 Phase 8에 남긴다(진행 규칙). 정한 기본 동작은 [DESIGN 12.5절](DESIGN.md#125-phase-3-기본-동작)에 모았다.

Files: Git 기준 `0cc7fd0`(Phase 2 종료 커밋)부터 2026-11-28 작업 트리까지 41개(추가 24, 수정 17). 전체 목록은 `git diff --name-status 0cc7fd0 <Phase 3 종료 커밋>`으로 확인한다.

```text
M  cmd/wmux/main.go, setup.go, launch_test.go
M  docs/DESIGN.md, docs/IMPLEMENT.md, docs/MANUAL_TEST_CHECKLIST.md, docs/REQUIREMENTS.md, docs/evidence/phase2/RESULTS.md
M  go.mod, go.sum (Bubble Tea v2.1.1·Bubbles v2.2.1·Lip Gloss v2.0.5, Phase 0 데모와 같은 판)
M  internal/daemon/daemon.go, handler.go, daemon_test.go
M  internal/providers/login.go, codex/appserver.go, codex/login.go, codex/codex_test.go
A  cmd/wmux/                 4 (ui.go, keys.go, send.go, popup_test.go)
A  docs/evidence/phase2/     1 (codex-product-live-current.json)
A  docs/evidence/phase3/     2 (RESULTS.md, codex-usage-limit-current.json)
A  internal/controller/      1 (replies.go)
A  internal/daemon/          3 (view.go, notify.go, notify_test.go)
A  internal/store/           1 (private.go)
A  internal/tmux/            2 (move.go, move_test.go)
A  internal/tui/            10 (history, format, backend, tower, render, input, picker, 검사 3)
```

## Phase 4 — 선택 가능한 메인 에이전트와 자연어 예약: 완료(2026-11-28)

Refs: RQ-05, RQ-21, RQ-22, RQ-23, RQ-34, RQ-35, RQ-36, RQ-43, IC-02, IC-06, IC-10, M-01, M-07, M-10, M-11, M-30, M-33

진입 조건: Phase 0의 메인 CLI·인증·구조화 출력 경로와 Phase 1의 작업 계약이 정해졌다.

후보 범위: `internal/planner/`, 관제 도구·명령 검증, 대화 UI와 예약 편집.

2026-11-28 진입 기록. 사용자가 A+C 변경의 커밋·푸시(`ea3bb94..9235911`) 뒤 Phase 4 진행을 요청했다. 시작 HEAD는 `9235911`, `main...origin/main`, 작업 트리 clean. 계약은 [DESIGN 10.2절](DESIGN.md#102-phase-4-메인-에이전트-계약)을 따른다. 모델 호출은 이번 세션의 허락대로 테스트 문구로만 한다.

작업 단계.

1. 저장: 메인 대화·제안 표, 지시의 사용자 위임 ID(migration 0007).
2. 제안과 확인: 계획 검증, 제안 저장, 확인 때 한 트랜잭션 등록, 다시 검증, 거절·취소. 전달 규칙에 확인한 메인 지시 반영.
3. 메인 실행부(`internal/planner/`): 서비스별 headless 실행, 구조화 출력 판독, 도구 사용 감지, 오류 분류.
4. 데몬과 화면: `main.ask`·`main.confirm`·`main.reject`·`main.history`, 모델 목록, 완료 확인(`task.confirm`), 지시 수정과 전달 내역. 관제탑 화면의 메인 대화와 제안 확인, 대기열 수정, 답변의 완료 확인.
5. 실제 CLI 실측: 세 서비스의 자연어 계획, 적대적 입력에서 도구 사용 0, 메인 실패 중 직접 관제·규칙 유지.

진행 기록.

- 1·2단계 저장과 제안(2026-11-28). migration 0007. `internal/controller/proposals.go`: 계획을 지금 상태와 대조해 모르는 별칭·제외된 세션·작업 없는 조건·끝난 작업의 "응답 후"·모르는 지시·빈 본문·형식 밖 동작·5개 초과·8KB 초과를 계획 전체 거절로, 같은 동작은 하나로, `ask`는 되묻기로 다룬다. 확인은 한 트랜잭션에서 다시 검증하며 모두 등록하거나 아무것도 등록하지 않는다(`registerTx`·`cancelTx`로 나눔). `main_plan`은 확인한 제안 ID(사용자 위임)가 있어야만 만들 수 있다. 전송 담당자는 확인한 메인 지시 중 "지금"만 `limited`로 보낸다.
- 3단계 메인 실행부(2026-11-28). `internal/planner/`: 서비스별 headless 명령, JSON 줄 판독, 도구 사용 감지(하나라도 있으면 계획 버림), 2분 제한, 오류 분류. 실측 중 Antigravity가 빈 enum 값을 거절해 계획 형식에서 뺐다.
- 4단계 데몬과 화면(2026-11-28). `main.*`·`models.list`·`task.confirm`·`instruction.attempts`, 관제탑 생성 때 메인 확인. 화면의 메인 대화·제안 확인·대기열 수정과 전달 내역·답변의 완료 확인, CLI `models`·`ask`·`proposal`·`replies --confirm`. 서비스별 메인 지원 수준(`mainPlan`)을 `wmux providers`와 진단 화면에 보인다. `wmux queue`를 `--to` 없이 쓰면 실패하던 Phase 3 결함(대기열 조회가 세션을 꼭 요구)도 고쳤다.
- 5단계 실제 CLI 실측(2026-11-28). 세 서비스의 계획(정확)과 적대적 입력(동작 0·도구 0), Claude 메인의 제품 경로(제안 → 확인 → 완료 조건 규칙 등록). 최종 모델 호출 7회(그 전 schema 수정 전후 시도 7회). [계획](evidence/phase4/main-planner-live-current.json), [제품 경로](evidence/phase4/main-product-live-current.json).
- 결과와 실행 방법은 [Phase 4 실증 기록](evidence/phase4/RESULTS.md)에 있다.

- [x] 관제탑 생성 시 서비스·모델 선택과 사용 가능한 모델 검증을 구현한다. 로그인되지 않은 서비스는 이유와 함께 비활성으로 표시한다. `wmux models`(로그인 상태 포함)와 `tower create`의 확인. 고르는 화면은 CLI이고, 관제탑 만들기 화면은 Phase 6 설정과 함께 정한다.
- [x] 자연어를 대상·작업 실행·자료·조건이 있는 명령으로 변환한다. 3단계. 자료는 완료 후 규칙에서 데몬이 붙인다.
- [x] 실제 등록 ID·오류를 받은 뒤 등록·실행 상태를 표시한다. 2·4단계. 메인의 말은 상태를 바꾸지 않는다.
- [x] 현재 작업 완료와 마지막 답변 결합, 규칙 수정·취소와 전달 내역을 연결한다. 4단계(사용자 완료 확인 → 조건 충족과 자료 고정).
- [x] 메인 AI 사용 불가 시 직접 조작과 기존 규칙 감시·전달을 유지한다. 메인 오류·로그아웃·사용 한도·실행 중 데몬 종료에서 직접 지시와 규칙이 그대로인 것을 검사했다.
- [x] Phase 0에서 옮김(2026-11-28): 실제 등록 ID·사용자 위임·모호한 지시·모델 선택 UI와 적대적 도구 제한, 로그인/미로그인 전 조합, 조건부 규칙에 쓸 일반 업무 완료 근거, Claude cron 발화/복구. 앞의 여섯은 처리했고, 완료 근거는 사용자 확인으로 둔다. Claude cron 발화/복구는 실측하지 않아 DESIGN 15절의 남은 검증으로 옮겼다.

기준 검증: 모호한 대상·없는 작업·상충한 조건·형식이 잘못된 계획·위조한 사용자 출처·중복 도구 요청을 다룬다. 모델이 보낸 성공 문장만으로 등록·전달 상태가 바뀌지 않아야 한다.

종료 조건: 세 main provider 후보의 지원 수준을 표시하고, 사용자가 선택한 메인으로 조건부 지시를 등록할 수 있다. 메인 프로세스가 중단돼도 직접 관제와 등록된 규칙이 유지된다.

Phase 4 종료 판정(2026-11-28). 기준 검증: 모호한 대상(되묻기·거절), 없는 작업, 상충한 조건(끝난 작업의 "응답 후"), 형식이 잘못된 계획(모르는 동작·빈 본문·시점·개수·크기), 위조한 사용자 출처(위임 없는 `main_plan`, 위임 달린 사용자 지시 거절), 중복 도구 요청(같은 동작 합치기, 도구 쓴 응답 버리기)을 자동 검사와 실측으로 다뤘다. 모델의 "등록했습니다"는 상태를 바꾸지 않는다(검사). 종료 조건: 세 main provider의 지원 수준을 `wmux providers`·진단 화면에 보이고, Claude 메인으로 조건부 지시를 제안·확인·등록했으며, 메인 오류·로그아웃·한도·종료 중에도 직접 관제와 규칙이 유지된다. 정한 기본 동작은 [DESIGN 12.6절](DESIGN.md#126-phase-4-기본-동작)에 모았다.

Files: Git 기준 `9235911`(A+C 변경 커밋)부터 2026-11-28 작업 트리까지 40개(추가 13, 수정 27). 전체 목록은 `git diff --name-status 9235911 <Phase 4 종료 커밋>`으로 확인한다.

```text
M  cmd/wmux/control.go, main.go, send.go, main_test.go, launch_test.go
M  docs/DESIGN.md, docs/IMPLEMENT.md, docs/MANUAL_TEST_CHECKLIST.md, docs/REQUIREMENTS.md
M  internal/controller/dispatch.go, instructions.go, replies.go
M  internal/daemon/daemon.go, handler.go
M  internal/providers/providers.go, antigravity/adapter.go, claude/adapter.go, codex/adapter.go, codex/appserver.go, codex/login.go, codex/codex_test.go
M  internal/tui/backend.go, format.go, render.go, tower.go, tower_test.go, picker_test.go
A  cmd/wmux/                 2 (mainagent.go, mainagent_test.go)
A  docs/evidence/phase4/     3 (RESULTS.md, main-planner-live-current.json, main-product-live-current.json)
A  internal/controller/      2 (proposals.go, proposals_test.go)
A  internal/daemon/          2 (main.go, main_test.go)
A  internal/planner/         3 (planner.go, planner_test.go, live_test.go)
A  internal/store/schema/    1 (0007_main_agent.sql)
```

## Phase 5 — 공유 정책·자동 대화·일시정지와 복구 통합: 완료(2026-11-29)

Refs: RQ-08, RQ-09, RQ-10, RQ-11, RQ-14, RQ-18, RQ-22, RQ-34, RQ-35, RQ-37, RQ-38, IC-07, IC-08, IC-09, IC-14, M-06, M-08, M-09, M-10, M-17, M-23, M-32

진입 조건: 대기열·전송 기록과 메인 사용자 위임이 구현되어 있다. 공유 대상 설정 단위를 결정했다.

후보 범위: 공유 정책·수신함·자율 대화·대기열·자동화 제어·복구 경로.

2026-11-28 진입 기록. 사용자가 Phase 4 커밋 푸시(`9235911..3aee2cc`)와 남은 결정을 모두 권장안으로 하고 계속 진행하라고 했다(12.6절 수용, Phase 5 진입). 시작 HEAD는 `3aee2cc`, `main...origin/main`, 작업 트리 clean. 공유 단위는 관제탑으로 정했다(진입 조건). 계약은 [DESIGN 9.1절](DESIGN.md#91-phase-5-공유자율-대화일시정지-계약)을 따른다.

작업 단계.

1. 관문 재판정(실제 CLI): Codex 승인 대기 중 queue, Claude 권한 대기 중 상태. 결과를 5.10절에 반영하고 능력 수준을 고친다.
2. 일시정지 의미 바로잡기: 사용자가 지금 보내는 것은 일시정지 중에도 보내고, 자동 전달만 멈춘다.
3. 자율 대화: 대화·한도 저장(migration 0008), `tell`·`peers`·`inbox`와 보낸 세션 확인, 수신함 받아 가기, 공유 OFF·제외·한도의 차단.
4. 화면·CLI: F4·F6, 일시정지 중 넘긴 것과 기다리는 것, 대기열의 출처, `wmux sharing`·`wmux automation`.
5. 조합 검사: 공유 ON/OFF × 출처 × 대상 상태 × 일시정지, 전환 순간의 경합.

진행 기록.

- 1단계 관문 재판정(2026-11-28). Codex 0.172.0: 승인 화면이 떠 있는 동안 넣은 queue 항목이 승인 답으로 섞이지 않고 승인 뒤 별도 turn으로 실행돼 답했다(모델 2회). Claude 2.1.326: 권한 확인 중 registry 상태 `waiting`, 준비 검사는 보내지 않음(모델 1회). Codex 전달을 `verified`로 올렸고 Claude는 `limited`, Antigravity는 `unknown` 그대로다. Codex 승인 대기는 rollout에 남지 않는다는 관측의 한계도 기록했다. [Codex](evidence/phase5/codex-approval-queue-current.json), [Claude](evidence/phase5/claude-permission-status-current.json).

- 2단계 일시정지(2026-11-28). 일시정지 중에는 일시정지 뒤에 사용자가 보낸 것(직접·중계·확인한 메인 "지금")만 보내고 나머지는 재개까지 기다리게 했다(migration 0008의 `paused_at`, 재시작 복구도 같음). 일시정지·`limited` 대상에서 보낼 수 없는 규칙이 맨 앞에 있으면 직접 지시까지 막던 결함을 고쳤다. 이를 고치며 DB 시각의 글자 순서가 시간 순서와 어긋날 수 있는 결함(RFC3339Nano의 0 생략)도 찾아 고정 길이로 바꿨다.
- 3단계 자율 대화(2026-11-28). `internal/controller/autonomy.go`(`Tell`·`Peers`·`Inbox`, 두 세션 사이 대화와 왕복 한도, 다시 열기), 제외 때 자율 메시지 취소, 보낸 세션 없는 `autonomous` 거절. 데몬은 요청 프로세스의 계보(Claude·Antigravity)나 물려받은 대화 ID(Codex)로 보낸 세션을 정한다.
- 4단계 화면·CLI(2026-11-28). F4 일시정지·재개, F6 공유, 일시정지 중 기다림·전송 중·결과 불명 수, 대기열의 출처, 자율 대화 기록. CLI `peers`·`tell`·`inbox`·`sharing`·`automation`.
- 5단계 조합 검사와 실측(2026-11-29). 출처 5종 × 공유 ON/OFF × 일시정지 × 대상 상태 40경우, 고른 뒤 공유를 끄는 경합, 재시작 뒤 규칙. 가짜 에이전트가 `wmux`를 자식으로 실행하는 끝단 검사. 실제 Codex로 에이전트 메시지가 verified 경로로 전달되고 답하는 것을 확인했다(모델 2회). [실측](evidence/phase5/agent-message-codex-live-current.json).
- 결과와 실행 방법은 [Phase 5 실증 기록](evidence/phase5/RESULTS.md)에 있다.

- [x] 기본 OFF와 명시적 공유 허용 범위, 세션별 수신함을 구현한다. 3단계(관제탑 단위, `inbox`).
- [x] 수동 중계·사용자 규칙·자동 공유·자율 대화의 권한 경로를 분리한다. 3·5단계. 사용자 규칙이 있어도 공유 OFF에서 `tell`·`peers`는 열리지 않는다.
- [x] 공유 OFF 전환·가입 해제·왕복 한도 초과 시 미전달 자동 메시지를 차단한다. 3·5단계.
- [x] 자동화 일시정지와 기존 전송 중 항목 표시, 순차 재개를 구현한다. 2·4단계.
- [x] 재시작 시 보존된 예약과 결과 불명 전송을 일시정지 상태로 복구한다. Phase 1의 복구에 일시정지 시각을 더했다(2단계).

기준 검증: 공유 ON/OFF × 명령 출처 × 대상 상태 × 일시정지의 주요 조합과 전환 순간의 경합을 검증한다. 사용자 규칙 예외가 일반 peer 권한으로 확대되지 않아야 한다.

종료 조건: 모델 응답이나 프롬프트 준수에 의존하지 않고 데몬에서 정책이 적용된다. 이미 접수된 작업과 아직 보내지 않은 항목을 구분해 표시한다.

Phase 5 종료 판정(2026-11-29). 기준 검증: 공유 ON/OFF × 명령 출처 × 대상 상태 × 일시정지 40경우와 전환 순간의 경합(고른 뒤 공유 OFF, 일시정지 중 조건 충족, 다시 일시정지)을 자동 검사로 확인했다. 사용자 규칙 예외는 에이전트끼리의 권한으로 넓어지지 않는다(검사). 종료 조건: 정책은 데몬이 등록·선택·확보 단계에서 적용하며 모델의 응답에 기대지 않는다(Codex가 안내를 따라 `tell`을 시도해도 한도·공유·일시정지가 막는다). 화면과 `wmux queue`는 접수·시작과 아직 보내지 않은 항목을 상태와 출처로 구분하고, 일시정지 중 머리줄에 기다림·전송 중·결과 불명 수를 보인다. 관문 재판정으로 Codex 전달이 `verified`가 되어 조건부 지시·메인 규칙·자율 메시지가 Codex 대상에서 전달된다. 정한 기본 동작은 [DESIGN 12.7절](DESIGN.md#127-phase-5-기본-동작)에 모았다.

Files: Git 기준 `3aee2cc`(Phase 4 종료 커밋)부터 2026-11-29 작업 트리까지 29개(추가 12, 수정 17). 전체 목록은 `git diff --name-status 3aee2cc <Phase 5 종료 커밋>`으로 확인한다.

```text
M  cmd/wmux/main.go, join_test.go
M  docs/DESIGN.md, docs/IMPLEMENT.md, docs/MANUAL_TEST_CHECKLIST.md, docs/REQUIREMENTS.md
M  internal/controller/controller.go, dispatch.go, instructions.go, dispatch_test.go, instructions_test.go
M  internal/daemon/handler.go
M  internal/providers/codex/adapter.go
M  internal/tui/format.go, render.go, tower.go, tower_test.go
A  cmd/wmux/                 4 (sharing.go, sharing_test.go, live_gates_test.go, live_sharing_test.go)
A  docs/evidence/phase5/     4 (RESULTS.md, 근거 JSON 3)
A  internal/controller/      2 (autonomy.go, autonomy_test.go)
A  internal/daemon/          1 (agents.go)
A  internal/store/schema/    1 (0008_sharing.sql)
```

## Phase 6 — Homebrew 배포·설정·업데이트 준비: 완료

Refs: RQ-24, RQ-25, RQ-31, RQ-32, RQ-34, IC-03, IC-13, IC-14, M-19, M-20, M-21, RQ-44, IC-16, DC-45, DC-46, M-34

진입 조건: 스택·빌드 방식·지원 환경과 private 배포 인증 방식을 정했다.

후보 범위: 빌드·버전 정보, 배포 정의, setup·진단·DB 마이그레이션·프로토콜 호환 검사.

2026-11-29 진입 기록. 사용자가 저장소를 공개로 바꾸고, 커밋 작성자를 사용자 계정(`superlucky84`)으로 다시 쓰고(문서의 해시도 새것으로 바꿈, 강제 푸시 `bfa6a80...008ad16`), MIT 라이선스·공개 Homebrew 경로를 권장안대로 정한 뒤(`008ad16..ca57f4a`) Phase 6 진행을 요청했다. 시작 HEAD는 `ca57f4a`, `main...origin/main`, 작업 트리 clean. 진입 조건의 배포 인증 방식은 공개 저장소라 인증 없음으로 정했다(IC-13). 계약은 [DESIGN 14.1절](DESIGN.md#141-phase-6-배포업데이트-계약)을 따른다. 사용자 Homebrew에 설치하지 않고, 태그·Release는 사용자가 정할 때 만든다.

작업 단계.

1. 버전과 빌드 정보: 실행 파일의 버전·커밋·날짜, `wmux version`의 지원 환경.
2. 배포물과 formula: `scripts/release.sh`, `Formula/wmux.rb`(service·caveats·test), `brew style` 검사, 풀어 낸 배포물의 실행 확인.
3. 업데이트 정책: hello의 데몬 버전과 클라이언트 경고, migration 전 DB 백업, 구버전 DB에서 올리기.
4. 설정·제거와 호출 키: 사용자 설정 파일에 적힌 키(ccmux 키 포함)를 덮어쓰지 않음, 제거 안내.
5. 인증값 점검: 상태 폴더·배포물·formula에 인증값이 없음.

진행 기록.

- [x] 버전과 지원 환경을 표시하는 배포물을 준비한다. 실행 파일에 버전·커밋·빌드 날짜를 넣고(`-ldflags -X`), `wmux version`이 Go·OS/칩·지원 환경을, `--short`가 버전만 보인다. 넣지 않은 빌드는 `dev`와 Go가 기록한 커밋이다.
- [x] 선택한 Homebrew 경로의 formula와 설치·업데이트 검증 절차를 준비한다. `scripts/release.sh VERSION`이 CGo 없는 darwin arm64·amd64 묶음과 `checksums.txt`, 그 SHA-256을 담은 formula(service·caveats·test)를 만든다. 생성한 formula는 `ruby -c`와 `brew style`(위반 0)을 통과했다. 풀어 낸 실행 파일이 launchd의 짧은 PATH와 새 상태 폴더에서 데몬을 띄우고 tmux를 찾는 것을 검사한다. 절차는 [RELEASING](RELEASING.md). formula 커밋·태그·Release는 공개 결정과 함께 한다.
- [x] 기존 hooks·tmux 설정을 보존하는 설정·제거 동작을 검증한다. `setup`은 바꾸지 않는 진단이고(Phase 2), 키는 실행 중 tmux에만 등록·제거하며 사용자 설정 파일을 읽기만 한다. 제거 안내는 README·caveats에 있고 상태 폴더와 원래 대화는 지우지 않는다. hooks 설치기는 제품에 없다(Phase 0의 자체 fixture 실증만).
- [x] 목록 레이어 호출 키의 충돌을 확인하고 사용자가 선택한 바인딩만 설치·제거한다. 기존 ccmux 호출 키를 임의로 덮어쓰지 않는다(RQ-44, DC-46, M-34). 사용자 설정 파일에 `prefix + C-p`가 있으면 `--yes`로도 설치·제거를 거절하고 tmux 키와 파일을 그대로 둔다. 설정 줄 판독은 `-T`·`-N`·`-n`·`-r` 플래그를 읽고 prefix 표만 센다.
- [x] 실행 중 전송·DB 백업·마이그레이션·새 클라이언트 연결 정책을 구현한다. 기존 DB에 새 migration을 적용하기 전 `backups/wmux-v이전-시각.sqlite`(0600, `VACUUM INTO`)를 만든다. hello가 데몬 버전을 알리고 다른 버전의 클라이언트는 `brew services restart wmux`를 안내한다. 재시작 뒤 일시정지·결과 불명 보존은 Phase 1·5 그대로다.
- [x] 인증값이 패키지 정의·로그·DB에 포함되지 않는지 확인한다. 가짜 Claude 세션의 peer key 토큰과 로그인 출력의 이메일로 실제 전송 경로를 지난 뒤 상태 폴더의 모든 파일에 둘 다 없음을 검사한다. formula·스크립트에는 인증값을 넣는 곳이 없다.

Phase 6 완료 기록(2026-11-29). 기준 검증 중 깨끗한 환경의 설치·업데이트는 Release가 있어야 하므로 Phase 8의 M-20·M-21로 넘긴다. 이 Phase에서 확인한 것은 같은 내용을 임시 폴더에서 재현한 검사다: 배포 묶음 생성과 checksum·formula 일치, 풀어 낸 실행 파일의 version·데몬 시작·상태 폴더 권한, 구버전(v1) DB에서 올리며 자료 보존과 백업, 사용자 설정의 키 보존, 인증값 부재. [근거](evidence/phase6/RESULTS.md).

Files (Phase 6):

```text
A  docs/PROBES.md(이전 README), docs/RELEASING.md, docs/evidence/phase6/RESULTS.md
M  README.md(제품 안내로 새로 씀)
A  scripts/release.sh, cmd/wmux/version.go, cmd/wmux/release_test.go, cmd/wmux/secrets_test.go
M  cmd/wmux/main.go(version), cmd/wmux/control.go(hello 버전 안내, PATH 보강), cmd/wmux/keys.go(설정 줄 판독)
M  internal/store/store.go(migration 전 백업), internal/transport/transport.go(HelloResult.Version), internal/daemon/handler.go, internal/daemon/daemon.go
M  tests: internal/store/store_test.go, internal/daemon/daemon_test.go, cmd/wmux/popup_test.go, cmd/wmux/main_test.go
M  docs/REQUIREMENTS.md, docs/DESIGN.md, docs/IMPLEMENT.md, docs/MANUAL_TEST_CHECKLIST.md
```

기준 검증: 깨끗한 테스트 환경에서 설치·의존성 진단·재설정과 구버전에서의 업데이트를 검증한다. 기존 AI 세션, 별칭, 예약·처리 기록, 사용자 설정 보존을 확인한다.

종료 조건: 패키지와 검증 근거가 준비된다. public 전환·새 외부 저장소 생성·배포 공개는 사용자가 정한 범위에서 별도로 수행하며, 준비 완료를 실제 공개 완료로 기록하지 않는다.

## Phase 7 — Test Hardening: 완료

Refs: RQ-12, RQ-13, RQ-14, RQ-15, RQ-22, RQ-34, RQ-35, RQ-36, RQ-37, RQ-38, IC-05, IC-06, IC-07, IC-08, IC-09, M-04, M-07, M-09, M-10, M-17, M-18, M-22, M-23, M-24, M-31, M-32

진입 조건: 첫 버전 기능과 배포 준비가 끝나고 기존 테스트가 통과했다.

후보 범위: 상태·저장·정책·provider fixture·장애 주입 테스트와 발견된 결함 수정.

2026-11-29 진입 기록. Phase 6을 푸시(`ca57f4a..647c697`)한 뒤 사용자가 다음 Phase 진행을 요청했다. 시작 HEAD `647c697`, `main...origin/main`, 작업 트리 clean. 실제 CLI는 자체 tmux 서버와 테스트 폴더에서만, 모델 호출은 이 세션의 허락 범위에서 쓴다. 같은 날 사용자 요청으로 Phase 6의 `brew style`이 받았던 `homebrew/core` tap을 지웠다(`brew untap homebrew/core`, 1.5GB).

- [x] 중복·역순·누락 이벤트와 provider 재시작을 재현한다. 중복 관측은 Phase 1 검사가 있다. 이번에 기록 파일이 교체·잘린 경우(저장 위치보다 짧음)를 재현했고, 고친 뒤 상태를 "모름"으로 두고 새 끝부터 읽는다(Codex·Claude, 데몬 수준 검사 포함). CLI가 끝나거나 PID가 다른 프로세스로 재사용되면 보내지 않는다(실제 자식 프로세스). 이 과정에서 `ps`가 답하지 않는 일시적 실패를 "종료"로 보던 결함을 찾아 고쳤다(관측·재개·재시작 세 곳).
- [x] native 입력과 제출, 일시정지와 제출, 제외와 재초대의 경합을 재현한다. 준비 검사와 전송 호출 안에서 사용자 동작을 일으켜 정확한 순서를 만든다: 고른 뒤 확정 전의 제외·일시정지·수정·취소·CLI 입력·재참여 6가지는 그 회차에 보내지 않고, 이후에는 동작별 규칙대로만 보낸다. 전송 중 제외는 결과를 잃지 않는다.
- [x] 전송 직전·직후와 DB 커밋 경계에서 실패를 주입한다. SQLite 트리거로 확정 전 3곳·결과 기록 3곳에서 실패시켰다(결과 기록은 provider 기록 조회 있음·없음 각각). 실제 데몬은 결과 기록 실패에서 멈추고 다시 시작하면 일시정지로 열려 provider 기록으로 접수 처리했다. 모두 다시 보내지 않았다.
- [x] 잘린·큰·낯선 출력, 대화 ID 변경, 오래된 상태 근거를 테스트한다. 결함: Codex rollout을 한 번에 16MB까지만 읽어, 16MB가 넘는 기록(개발 기기 131개 중 2개)에서 참여 위치를 중간으로 잡고 옛 turn을 새 작업으로 읽었다. 줄 단위 읽기(`internal/providers/lines`)로 고쳤다. 큰 한 줄은 건너뛴다. 요청 프레임은 8MB 상한. 퍼즈 검사 4개. 대화 ID 변경: Claude `/clear`는 보내지 않음(검사). **Codex `/new` 결함**: 실제 TUI에서 옛 thread로 보낸 지시가 화면에 보이지 않게 실행됐고, Codex 0.172에서 화면 말고는 감지할 값을 찾지 못했다(DC-47). 같은 날 사용자가 권장안 (1)을 채택해, 보내기 직전 화면 확인으로 막았다(아래 후속 기록).
- [x] 실제 실패에서 발견한 회귀 사례를 남기고 구현을 그대로 재작성하는 테스트는 피한다. 고정 너비 시각의 정렬(Phase 5)과 계획 스키마의 빈 enum(Phase 4)에 회귀 검사를 더했다. 이번 결함 검사는 옛 코드에서 실패하는 것을 확인했다(rollout: 옛 코드는 `old15`를 작업 중으로 읽음).
- [x] 간헐 실패를 반복 실행으로 찾는다. Phase 6 중 한 번 실패한 `cmd/wmux`는 캐시 없는 실행 16회(전체 11회, `cmd/wmux`만 5회)와 CPU를 좁힌(GOMAXPROCS=2) 병렬 부하 실행 3회에서 재현되지 않았다. 실패 이름이 남지 않아 원인은 모른다. 기록만 남기고 Phase 8에서도 반복 실행한다.

정적 검사: `go vet`·`-race` 통과. `govulncheck`는 처음에 자동 모드에서 막혔고, 사용자 요청으로 다시 실행했다(아래 후속 기록).

Phase 7 완료 기록(2026-11-29). 종료 조건 중 "결과 불명 전송이 자동 중복 실행으로 이어지지 않는다"는 실패 주입·경합 검사로 확인했다. 커밋 `2f7c0ba` 때는 Codex 대화 전환(DC-47)을 미해결로 남겼다. [근거](evidence/phase7/RESULTS.md).

후속 기록(2026-11-29, `2f7c0ba` 푸시 뒤 사용자가 "권장안대로 진행, 의존성 취약성 검사도 실행"을 요청).

- [x] DC-47 권장안 (1): Codex 준비 검사의 마지막에 그 pane의 보이는 화면에 참여한 대화의 흔적(마지막 답변·사용자 입력·`!` 명령의 끝)이 있는지 확인한다(DESIGN 5.2절 예외, 5.10절). 자체 tmux의 실제 Codex(모델 2회): `/new` 뒤 보류·전송 시도 0·옛 thread 변화 없음, 다시 참여 뒤와 답변 뒤 두 번째 지시는 화면에 답. 단위 검사(흔적·화면 비교·준비 검사).
- [x] 보내지 않은 이유를 대기열에 보인다(`queue.waiting`, `wmux queue`, 관제탑 대기열). 그전에는 이유가 버려졌다.
- [x] 짝 맞추기 확인도 줄 읽기 도우미로 읽는다(16MB를 넘는 한 줄에서 오류가 나던 곳).
- [x] `govulncheck`(golang.org/x/vuln v1.10.0): go1.27.3의 `net/http`에 GO-2026-6859(HTTP/1 서버 충돌, go1.27.4에서 고침) 1건, 의존 모듈에는 없음. wmux는 HTTP 서버가 없어 영향 경로는 없다. 배포 빌드는 go1.27.4로 하도록 `scripts/release.sh`에 `GOTOOLCHAIN`을 넣었고(시스템 Go는 그대로, 모듈 캐시에 받음), 배포 검사가 확인한다. go1.27.4 기준 재검사: 취약점 없음.

Files (Phase 7):

```text
A  internal/providers/lines/lines.go, lines_test.go
M  internal/providers/codex/rollout.go, adapter.go; internal/providers/claude/adapter.go(줄 단위 읽기, 교체 감지)
M  internal/daemon/observe.go(교체된 기록, ps 무응답), internal/daemon/continue.go(재개·재시작의 ps 무응답), internal/proc/proc.go(StartTime)
M  internal/transport/transport.go(요청 프레임 상한), internal/probe/codexshared.go(SharedLoadedThreads, 실측용)
A  tests: internal/controller/faults_test.go, races_test.go; internal/daemon/observe_test.go; internal/providers/{codex,claude}/fuzz_test.go;
   internal/planner/fuzz_test.go; cmd/wmux/live_codex_new_test.go
M  tests: internal/providers/codex/codex_test.go, internal/providers/claude/claude_test.go, internal/transport/transport_test.go, internal/proc/proc_test.go
M  README.md, docs/REQUIREMENTS.md(DC-47), docs/DESIGN.md(5.10, 12.8), docs/IMPLEMENT.md, docs/MANUAL_TEST_CHECKLIST.md
A  docs/evidence/phase7/RESULTS.md, codex-new-conversation-send-current.json, codex-new-conversation-loaded-current.json
```

2026-11-29 Phase 6 중 `make test` 한 번에서 `cmd/wmux`가 실패했고 이름을 남기지 못했다. 캐시 없는 재실행에서는 재현되지 않았다([Phase 6 기록](evidence/phase6/RESULTS.md)).

기준 검증: 채택 스택의 단위·통합 테스트와 정적 검사를 수행한다. 자동 검사만으로 실제 한글 입력이나 세 서비스 동시 사용을 통과 처리하지 않는다.

종료 조건: 주요 불변식이 재현 가능한 테스트로 보호되고 결과 불명 전송이 자동 중복 실행으로 이어지지 않는다. 미해결 필수 결함을 통과로 표시하지 않는다.

## Phase 8 — Integration Test 및 첫 대체 버전 판정: 진행 중(사용자 확인 대기)

Refs: RQ-01, RQ-02, RQ-03, RQ-04, RQ-05, RQ-06, RQ-07, RQ-08, RQ-09, RQ-10, RQ-11, RQ-12, RQ-13, RQ-14, RQ-15, RQ-16, RQ-17, RQ-18, RQ-19, RQ-20, RQ-21, RQ-22, RQ-23, RQ-24, RQ-25, RQ-26, RQ-27, RQ-28, RQ-29, RQ-30, RQ-31, RQ-32, RQ-34, RQ-35, RQ-36, RQ-37, RQ-38, RQ-43, QG-01, QG-02, QG-03, QG-04, QG-05, M-01, M-02, M-03, M-04, M-05, M-06, M-07, M-08, M-09, M-10, M-11, M-12, M-13, M-14, M-15, M-16, M-17, M-18, M-19, M-20, M-21, M-22, M-23, M-24, M-30, M-31, M-32, M-33, RQ-44, IC-16, DC-45, DC-46, M-34

진입 조건: Test Hardening 통과, 실제 테스트용 세션과 지원 환경·배포물이 준비되었다.

2026-11-29 진입 기록. 사용자가 "권장안대로 진행"(DC-47 반영 → v0.1.0 공개 → Phase 8)을 요청했다. 시작 HEAD `f296e1c`(코드는 `v0.1.0` = `c684dc0`과 같음), `main...origin/main`. 진입 조건: Phase 7 통과, `v0.1.0` 사전 공개와 tap formula 준비, 자체 테스트 폴더(Codex·Claude 신뢰). 범위 나눔: (가) 에이전트가 자체 tmux 서버와 테스트 폴더에서 하는 실제 CLI 확인(지금까지의 실측 전부를 v0.1.0 코드로 다시 실행 + 세 서비스를 한 관제탑에서 이어 쓰는 시나리오), (나) 사용자가 자기 환경에서 하는 확인(아래 "사용자 직접 확인", 순서는 [MANUAL_TEST_CHECKLIST](MANUAL_TEST_CHECKLIST.md#phase-8-사용자-확인-순서)). 사용자 설정 파일과 사용자 세션은 (나)에서 사용자 승인 뒤에만 다룬다.

에이전트 몫 진행 기록(2026-11-29, 자체 tmux 서버와 테스트 폴더, v0.1.0 코드).

- 지금까지의 실제 CLI 실측 9개를 다시 실행해 모두 통과했다: Codex 제품 경로, Codex 실행·재시작, Claude 제품 경로와 재시작, Codex 승인 대기 중 queue, Claude 권한 대기 상태, 에이전트 메시지(Codex), 메인 제품 경로(Claude), 세 서비스의 메인 계획. 같은 날 Codex `/new` 실측(DC-47)도 이 코드로 통과했다.
- 세 서비스 통합 시나리오(`TestLiveFirstVersionScenario`, 모델 4회): Codex A·B와 Claude C, Antigravity G를 한 관제탑에 두고 A 직접 지시 → A 작업 중 "A 응답 후 B" 규칙 → 일시정지 중 보류(이유 표시) → 재개 뒤 B 전달·답 → A 답변을 C로 중계·답 → G 전달 거절(이유 표시) → 데몬 재시작 뒤 일시정지·재전송 없음. 첫 실행에서 C의 답이 기록되지 않는 결함을 찾아 고쳤다(DESIGN 12.9절 1번). 고친 뒤 전부 통과.
- 화면이 들어가는 근거의 홈 폴더를 `~`로 바꾼다(권한 대기 근거에 테스트 폴더 경로가 들어갔다).

- [ ] Claude·Codex·Antigravity 각각의 기존 세션 초대와 새 세션 실행을 검증한다. 자체 환경: 세 서비스 초대(Codex 코드, Claude 밖에서·안에서, Antigravity pane)와 Codex·Claude 새 세션·재개·재시작 확인. 사용자 환경 확인 남음.
- [ ] 사용자 직접 입력·관제 직접 지시·메인 자연어·수동 중계·조건부 전달을 이어 사용한다.
- [ ] 공유 OFF/ON과 자동화 일시정지, 질문·권한 대기·실패·메인 AI 사용 불가를 검증한다.
- [ ] 재시작·제외·재초대·업데이트와 전송 결과 불명 상황을 검증한다.
- [ ] 실제 터미널과 tmux에서 입력·스크롤·팝업·사이드바·알림을 확인한다.
- [ ] 여러 관제탑과 같은 별칭·프로젝트의 세션을 두고 목록 호출·그룹 탐색·전환·취소·대상 소실·다중 tmux 클라이언트를 확인한다(RQ-44, M-34).
- [ ] 수동 체크리스트의 첫 버전 항목에 버전·증거·판정을 기록한다.
- [ ] 사용자 직접 확인(2026-11-28 사용자 결정으로 앞 Phase에서 옮겼다. 앞 Phase에서 새로 생기는 사용자 확인도 여기에 모은다).
  - [ ] M-13: 제품 TUI의 Ghostty 한글 조합 중 표시(ㅎ→하→한)가 편집 위치에 바로 보이고, 여러 줄·줄 중간 편집·창 크기 변경·목록 왕복 뒤에도 같다. 실제 Ghostty 창의 물리 마우스 드래그와 휠도 확인한다.
  - [ ] M-15: 실제 Ghostty와 tmux에서 복사한 테스트 텍스트가 macOS 일반 클립보드에 원문 그대로 들어간다. 테스트용 텍스트를 준비해 확인한다.
  - [ ] M-34: 실제 Ghostty에서 관제탑 목록 호출·검색·접기·왕복과 탑별 초안 복원, 그룹·hook 보류·허용 화면, tmux 3.8 보류 안내를 확인한다.
  - [ ] 개발자 환경의 호출 키 변경: `~/.tmux.conf.local`을 백업하고 사용자 승인을 받은 뒤 ccmux를 `prefix + F12`로 옮기고 wmux가 `prefix + C-p`를 쓴다.
  - [ ] 사용자가 실제로 쓰는 tmux 버전과 설정(`detach-on-destroy`, `destroy-unattached`, hook)에서 목록 호출·이동·view 정리를 확인한다.

기준 검증: 각 서비스의 필수 전달·기존 대화 보존·직접 입력 병행은 모두 실제로 확인한다. 조합은 위험도가 높은 경계를 우선하되 한 서비스의 합격으로 다른 서비스의 합격을 대신하지 않는다.

종료 조건: 첫 버전 요구사항과 QG의 판정 근거가 있고 필수 미지원·실패가 해소되었다. 결과가 불충분하면 ccmux를 완전히 대체할 수 있다고 표시하지 않는다. 다음 단계 기능을 첫 버전 합격에 필요한 것처럼 섞지 않는다.

## Phase 8A — 관제탑 생성·초대와 문자 단축키: 개발 검증 완료(2026-11-30)

Refs: RQ-02, RQ-23, RQ-31, RQ-44, RQ-45, DC-49, IC-18, M-34, M-35

진입 조건. v0.1.1 사용 중 요청한 관제탑 생성·기존 pane 초대와 macOS의 F키 사용 불편을 반영한다.

- [x] 기본 tmux 호출을 `prefix + v`로 바꾸고 기존 F키와 사용자 지정 키를 지원한다.
- [x] 팝업의 `n`으로 생성하고, 관제 화면의 `Ctrl+G` 뒤 `i`로 기존 pane을 초대한다.
- [x] 후보 식별값을 데몬에서 대조하고 Codex 코드를 초대 화면에 표시한다.
- [x] Test Hardening. 폼 취소·빈 입력·중복 제출 방지·초안 보존과 Codex 코드 표시를 TUI에서 확인했다. 기존 F키 회귀 검사도 통과했다.
- [x] Integration Test. 격리 tmux 3.8과 실제 PTY에서 기본 호출과 F12 바인딩 공존, 관제탑 생성, 합성 `agy`의 대상 교체 거절, 후보 재조회·초대·원래 pane 이동을 확인했다.
- [x] Homebrew 데몬 초대 조회 회귀. 사용 중인 tmux 3.5a 서버에서 로캘 없는 프로세스의 조회가 탭 대신 `_`를 반환하는 것을 재현했다. `tmux -u` 적용 뒤 임시 데몬이 같은 서버의 실제 `agy`를 초대 후보로 찾았다. 사용자 데몬과 관제 데이터는 검증에 사용하지 않았다.
- [x] Codex 연결 대기 표시. 실제로 시도 0회인 지시에 「보냈습니다」가 표시된 사례를 확인했다. 등록 안내를 바꾸고, 대화가 연결되기 전에는 세션 행과 대기열에 대기 이유를 표시한다. 테스트에서 코드 신청만 한 상태는 대기를 유지했고, 연결 확정과 대기 관측 뒤 기존 등록 지시를 처리했다.

기준 검증 `make test vet`를 통과했다. 제품·TUI 실증·저장소 실증의 race 검사와 `go vet`를 실행했다. 로컬 `bin/wmux`를 빌드했고, 변경 파일 목록과 네 문서의 단축키를 작업 트리와 대조했다. 사용자 Ghostty와 평소 tmux 설정의 확인은 M-35에 남긴다.

Files:
- `README.md` (modified)
- `cmd/wmux/keys.go` (modified)
- `cmd/wmux/popup_test.go` (modified)
- `cmd/wmux/ui.go` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/REQUIREMENTS.md` (modified)
- `internal/controller/dispatch.go` (modified)
- `internal/controller/dispatch_test.go` (modified)
- `internal/controller/pairing.go` (modified)
- `internal/controller/snapshot.go` (modified)
- `internal/daemon/sessions.go` (modified)
- `internal/tmux/popupkey.go` (modified)
- `internal/tmux/tmux.go` (modified)
- `internal/tmux/tmux_test.go` (modified)
- `internal/tui/format.go` (modified)
- `internal/tui/input.go` (modified)
- `internal/tui/invite.go` (added)
- `internal/tui/picker.go` (modified)
- `internal/tui/picker_test.go` (modified)
- `internal/tui/prompt.go` (added)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)
- `scripts/release.sh` (modified)

## Phase 8B — 메시지 발신·회신 맥락과 관제 UX 개편: 개발 검증 완료(2026-11-30)

Refs: RQ-04, RQ-06, RQ-09, RQ-18, RQ-26, RQ-46, UC-27, DC-50, IC-19, M-36

진입 조건: Phase 8A 개발 검증 완료, 2026-11-30 실사용 테스트에서 보고된 Claude 피어 오인 결함과 이동·입력·단축키·가독성 개선 방향(DC-50)을 확정했다.

- [x] `providers.SubmitRequest`에 발신·출처 메타데이터(`DeliveryMeta`)를 추가하고, `dispatch.go`·`autonomy.go`·`claude/adapter.go`·`codex/adapter.go`에 출처·회신 방법 봉투를 적용했다(Claude peer 소켓 오인 방지, 중계·예약 `--- <출처>의 답변 ---` 표기, `wmux tell` 회신 안내 보강).
- [x] `observeClaude`에서 Claude registry `waiting` 상태를 권한/질문 대기(`ActivityWaitingInput`·`ActivityWaitingPermission`)로 관측하고, 분할된 assistant 레코드의 텍스트 유실을 방지했다.
- [x] `SessionSummary`에 `project_root`를 포함하고, `session.candidates`에 tmux `세션:창` 이름을 함께 제공했다.
- [x] 기존 tmux 키 큐 안전 경로를 유지한 1-step 직접 이동(`JumpTo`, `routes/jump-<pid>`, 보류 시 팝업 폴백)을 구현하고 관제 화면(`Ctrl+O`, `/go [별칭]`, 세션 `Enter`/`g`, 상세 `g`, 목록 `g`), Antigravity 복사 후 이동, Codex 코드 화면 `g`, `wmux goto` 기본 동작에 연결했다.
- [x] 관제 화면 입력창(`Enter` 전송, `Shift+Enter`·`Alt+Enter`·`Ctrl+J` 줄바꿈, 붙여넣기 비제출), 단순화된 단일 단축키(`Ctrl+K` 검색형 명령 팔레트, `Ctrl+O` pane 이동, `Ctrl+N` 초대, `Ctrl+L` 목록, `/명령` 슬래시 명령과 실시간 힌트, `Esc` 입력↔세션 1키 모드 전환, 기존 `Ctrl+G`·`F1–F9`·`Ctrl+S` 호환 유지), 두벌식 한글 자판 단축키 호환(`commandKey` + `Picker` `ReportAlternateKeys`), 팝업 `n` 관제탑 생성 시 메인 에이전트·모델 선택, 마지막 관제탑 기억·복원(`last-tower.json` 0600, `wmux ui`·`wmux sidebar`·`prefix + v`·`@wmux_tower` 동기화), 세션 제외 확인 오버레이, 초대 추천 별칭·Codex 코드 복사/이동, 타임라인 지시·답변 미리보기 및 경합 수정, 상세 탭 바·반응형 탭 스트립·상태 배지·팝업 UI를 개편했다.
- [x] 제외된 세션 완전 삭제(`RetireSession` / `session.remove` / `wmux session remove`, 활성 세션 제외 창 `d` 1-step 삭제 포함)와 관제탑 삭제·정리(`DeleteController` / `tower.delete` / `wmux tower delete`, 팝업 `d`·`Ctrl+L` `d`·`/delete-tower`, 초안 및 `last-tower.json` 정리, 원래 CLI 유지)를 구현했다.
- [x] Test Hardening: Claude 봉투별 형식·waiting 분류, 분할 assistant 관측, 중계/자율 출처 표기, `JumpTo` 직접 이동·보류 폴백·만료, Enter/줄바꿈/붙여넣기·한글 제출, `Ctrl+K` 팔레트·`Ctrl+O/N/L`·`/` 슬래시 명령·`Esc` 전환, 한글 자판 단축키(팝업·관제 화면), 팝업 메인 에이전트·모델 선택 생성, 마지막 관제탑 기억·복원(`Picker`·`wmux ui`·`prefix + v`), 제외 세션 삭제·관제탑 삭제(`controller`·`Picker`·`Tower`·CLI), 타임라인 경합·답변 미리보기, 세션 제외·초대 편의성 단위 검사를 추가하고 통과했다.
- [x] Integration Test: 격리 tmux 서버와 실제 PTY 클라이언트(`TestDirectJumpMovesWithoutPopupAndTowerShortcutReturns` 등)에서 관제 화면 → 1-step 원래 pane 즉시 이동(팝업 생략)과 팝업 `t` 탑 복귀를 검증했다.

기준 검증: `go test -race ./...`(전체 14개 패키지 통과), `go vet ./...`, `go -C spikes/tui test -race ./...`, `go -C spikes/tui vet ./...`, `go -C spikes/store test -race ./...`, `go -C spikes/store vet ./...`, `make build`(`bin/wmux`, `bin/wmux-tui`)를 모두 통과했다. 실제 Claude 다중 세션 환경과 Ghostty 확인은 M-36에 남긴다.

종료 조건: 메시지 발신·회신 오인 결함과 Claude `waiting` 누락이 해소되고, 1-step 이동·단순화 단축키·Enter 전송·타임라인·상세 탭·팝업 UX가 자동·통합 검사로 검증되며 문서 4종과 `Files:`·인계 상태가 동기화되었다.

Files: Git 기준 미커밋 Phase 8A 작업 트리(`78e15cf` 위)에서 Phase 8B가 수정·추가한 파일 38개(추가 1, 수정 37; Phase 8A 전용 미커밋 6개 제외).
- `README.md` (modified)
- `cmd/wmux/control.go` (modified)
- `cmd/wmux/launch_test.go` (modified)
- `cmd/wmux/popup_test.go` (modified)
- `cmd/wmux/send.go` (modified)
- `cmd/wmux/ui.go` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/REQUIREMENTS.md` (modified)
- `internal/controller/autonomy.go` (modified)
- `internal/controller/confirm_test.go` (modified)
- `internal/controller/controller.go` (modified)
- `internal/controller/dispatch.go` (modified)
- `internal/controller/dispatch_test.go` (modified)
- `internal/controller/replies.go` (modified)
- `internal/controller/snapshot.go` (modified)
- `internal/daemon/daemon_test.go` (modified)
- `internal/daemon/handler.go` (modified)
- `internal/daemon/observe.go` (modified)
- `internal/daemon/observe_test.go` (modified)
- `internal/daemon/sessions.go` (modified)
- `internal/providers/claude/adapter.go` (modified)
- `internal/providers/claude/claude_test.go` (modified)
- `internal/providers/codex/adapter.go` (modified)
- `internal/providers/providers.go` (modified)
- `internal/tmux/tmux.go` (modified)
- `internal/tui/format.go` (modified)
- `internal/tui/goto.go` (modified)
- `internal/tui/history.go` (modified)
- `internal/tui/input.go` (modified)
- `internal/tui/invite.go` (modified)
- `internal/tui/palette.go` (added)
- `internal/tui/picker.go` (modified)
- `internal/tui/picker_test.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 8C — Antigravity 관측·하이브리드 전달, Codex 자동 매칭, 세션 이름 변경 및 UX 정돈: 개발 검증 완료(2026-12-01)

Refs: RQ-47, DC-51, IC-20, M-37

진입 조건: Phase 8B 커밋(`2bc4e01`) 이후 실사용 테스트에서 확인된 Antigravity 관측·전달·수신, Codex 초대 자동 매칭, Claude 대기 상태 갱신, 다중 초대·세션 별칭 변경·UI 레이아웃·한글 tmux 세션명 이동 개선 범위(DC-51)를 확정했다.

- [x] Antigravity `wmux receive` 수신 명령(`0010_receive.sql`, `receive.go`, `cmd/wmux/receive.go`), 로컬 `transcript.jsonl` 스트리밍 관측·화면 흔적 자동 결합(`MatchScreenConversation`, `observeAntigravity`, 디바운스·선택적 loopback `runState` 보조 확인), 하이브리드 전달(`antigravityDeliver`: `wmux receive` 대기 우선 양보, 미대기 시 가드된 bracketed paste + Enter)을 구현했다(`observe: limited`, `submit: limited`).
- [x] Codex 초대 시 `CWD` + DC-47 화면 흔적 단일 일치 자동 매칭(`MatchScreenThread`) 및 미일치·중복 시 일회용 짝 맞추기 코드 폴백을 구현했다.
- [x] Claude 권한·질문 프롬프트 해제 후 대기열 해제 및 새 입력 뒤 `waiting` 상태 갱신 결함을 수정했다(`aec9ad5`, `47dcaa9`).
- [x] 관제탑 워크스페이스 중심 3열 헤어라인 레이아웃(상세 중앙·활동 로그 우측 최대 48열), 초대 다중 선택 일괄 초대(`Space`/`a`), 활성 세션 제외 즉시 삭제 기본(`Enter`/`y`/`d`, `e` 제외만), 팝업·`Ctrl+L` 미참여 목록 제거 및 tmux 3.8+ `-s default` 팝업 스타일, `wmux` 서브트리 프로세스 오탐 제외(`nonWmuxSubtree`), 오래된 `@wmux_tower` 정리와 선행 탭 파싱 버그 수정을 반영했다.
- [x] 초대된 세션 별칭 변경(`Service.RenameSession`, `session.rename`, 세션 목록 `r`, `/rename [기존] 새별칭`, `Ctrl+K` 팔레트, `wmux session rename`, `session.renamed` 활동 로그)을 구현했다.
- [x] `internal/tmux/move.go`의 `sessionNamePattern`을 `^[\p{L}\p{M}\p{N}_./+-]+$`로 확장해 한글·유니코드 tmux 세션명에서의 1-step 이동·`prefix + v` 마지막 관제탑 복귀·보조 view 생성을 수정했다.
- [x] Test Hardening & Integration Test: Antigravity transcript/화면 매칭/하이브리드 수신·전달 단위 검사, Codex 자동 매칭 단위 검사, `tmux.Detect` `wmux` 서브트리 제외 검사, `RenameSession`·TUI 이름 변경 모달·슬래시 명령 검사, 실제 tmux 3.8 한글 세션명(`joongangscript-2-분야별홈`) 이동·view 통합 검사(`TestMoveWorksFromUnicodeSessionName`) 및 팝업 통합 검사(`TestPopup*`)를 통과했다.

기준 검증: 전체 `go vet ./...`, `go test -race ./...`, `git diff --check`, `go build -o bin/wmux ./cmd/wmux` 통과.

종료 조건: Antigravity·Codex·Claude 세 서비스의 초대·관측·전달·별칭 변경·한글 tmux 세션 이동이 자동·통합 검사로 검증되었고, 문서 4종·README·`Files:`·인계 상태가 동기화되었다.

Files:
- `README.md` (modified)
- `cmd/wmux/control.go` (modified)
- `cmd/wmux/join_test.go` (modified)
- `cmd/wmux/main.go` (modified)
- `cmd/wmux/popup_test.go` (modified)
- `cmd/wmux/receive.go` (added)
- `cmd/wmux/send_test.go` (modified)
- `cmd/wmux/sharing.go` (modified)
- `cmd/wmux/ui.go` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/REQUIREMENTS.md` (modified)
- `internal/controller/controller.go` (modified)
- `internal/controller/controller_test.go` (modified)
- `internal/controller/dispatch.go` (modified)
- `internal/controller/instructions.go` (modified)
- `internal/controller/observing.go` (modified)
- `internal/controller/proposals.go` (modified)
- `internal/controller/receive.go` (added)
- `internal/controller/receive_test.go` (added)
- `internal/controller/snapshot.go` (modified)
- `internal/controller/tasks_test.go` (modified)
- `internal/daemon/agents.go` (modified)
- `internal/daemon/antigravity_deliver.go` (added)
- `internal/daemon/daemon.go` (modified)
- `internal/daemon/handler.go` (modified)
- `internal/daemon/launch.go` (modified)
- `internal/daemon/observe.go` (modified)
- `internal/daemon/observe_test.go` (modified)
- `internal/daemon/sessions.go` (modified)
- `internal/daemon/view.go` (modified)
- `internal/providers/antigravity/adapter.go` (modified)
- `internal/providers/antigravity/transcript.go` (added)
- `internal/providers/antigravity/transcript_test.go` (added)
- `internal/providers/claude/adapter.go` (modified)
- `internal/providers/claude/claude_test.go` (modified)
- `internal/providers/claude/registry.go` (modified)
- `internal/providers/codex/pairing.go` (modified)
- `internal/providers/codex/pairing_test.go` (modified)
- `internal/store/schema/0010_receive.sql` (added)
- `internal/tmux/move.go` (modified)
- `internal/tmux/move_test.go` (modified)
- `internal/tmux/tmux.go` (modified)
- `internal/tmux/tmux_test.go` (modified)
- `internal/tui/agents.go` (added)
- `internal/tui/format.go` (modified)
- `internal/tui/goto.go` (modified)
- `internal/tui/invite.go` (modified)
- `internal/tui/palette.go` (modified)
- `internal/tui/picker.go` (modified)
- `internal/tui/picker_test.go` (modified)
- `internal/tui/rename.go` (added)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 8D — Claude 압축(`isCompactSummary`) 상태 고착 수정 및 수동 강제 갱신(`session.refresh`): 개발 검증 완료(2026-12-01)

Refs: RQ-47, DC-51, IC-20, M-37

진입 조건: `v0.1.2` 실사용 중 Claude 세션에서 `/compact`(자동 압축) 직후 작업이 끝났는데도 관제탑에 `작업 중`으로 영구 고착되는 현상과 수동 상태 강제 갱신 요구가 보고됐다.

- [x] `internal/providers/claude/adapter.go`의 `parseRecord`가 `isCompactSummary`, `isVisibleInTranscriptOnly`, `[Request interrupted by user]`를 새 프롬프트(`Prompt: true`)로 오인하지 않도록 수정했다.
- [x] `internal/daemon/observe.go`의 `observeClaude` 순서를 transcript 소비 후 PID registry 반영으로 조정하고, 새 프롬프트가 없는 회차에 현재 transcript 오프셋을 포함한 소스 ID로 `idle` 상태를 자동 재동기화하도록 수정했다.
- [x] `Daemon.RefreshSessions` / `session.refresh` RPC와 관제 화면 강제 갱신(`focusSessions` `Shift+R`, `/refresh`, `Ctrl+K` 명령 팔레트)을 구현해 Claude·Codex·Antigravity의 라이브 상태를 즉시 재조회할 수 있게 했다.
- [x] 회귀 테스트(`TestClaudeWaitingStatusAndSplitAssistantReplyAreObserved` compaction + `session.refresh`, `TestSessionRenameViaModalAndSlashCommand` `/refresh` + `Shift+R`)를 추가했다.

기준 검증: `go vet ./...`, `go test -race -count=1 ./...`, `git diff --check`, `go build -o bin/wmux ./cmd/wmux` 통과.

종료 조건: Claude 압축·중단 뒤 `작업 중` 고착이 재발하지 않고, 수동 강제 갱신 경로가 자동 검사로 검증되며 문서가 동기화되었다.

Files:
- `README.md` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `internal/daemon/handler.go` (modified)
- `internal/daemon/observe.go` (modified)
- `internal/daemon/observe_test.go` (modified)
- `internal/providers/claude/adapter.go` (modified)
- `internal/tui/palette.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 8E — 세션 번호(`!1`)·선택 세션(`!!`) 직접 지시 및 메인 번호 인식: 개발 검증 완료(2026-12-02)

Refs: RQ-47, DC-51, IC-20, M-37

진입 조건: 별칭이 긴 세션에 매번 `!별칭`을 입력하는 불편을 줄이기 위해, 목록 번호(`!1`)·선택 세션(`!!`) 직접 지시와 메인 에이전트의 번호(`1번`, `2번`) 인식을 추가한다.

- [x] `internal/tui/tower.go`의 `byAlias`·`target`·`splitBangTarget`을 확장해 정확한 별칭 일치 우선 후 1-based 목록 번호(`!1`, `/go 1`, `/exclude 2`, `/rename 1 새이름`), 현재 선택 세션 직접 지시(`!! 내용`), 줄바꿈 본문(`!1\n…`)을 지원했다.
- [x] `internal/tui/render.go`에서 입력 중 상단 줄에 `대상 !1 → 실제별칭 (서비스)`·`대상 !! → 실제별칭 (서비스)`·`대상 !9 (세션 없음)`을 실시간 표시하고, 10번 이상 세션에도 목록 번호를 일관되게 표시했다.
- [x] `internal/planner/planner.go`의 `SessionView`에 1-based `number` 필드를 추가하고 `internal/daemon/main.go`에서 채워 넣어, 메인 에이전트가 `"1번 끝나면 2번에서 처리해 줘"` 같은 자연어 번호 지목을 정확한 `alias`로 해석하도록 했다.
- [x] 단위 테스트(`TestBangNumberAndDoubleBangDirectTargeting`, `TestSchemaAndPromptCarryOnlyTheStateWeChose`)를 추가했다.

기준 검증: `go vet ./...`, `go test -race -count=1 ./...`, `git diff --check`, `go build -o bin/wmux ./cmd/wmux` 통과.

종료 조건: `!번호`·`!!` 직접 지시, 실시간 상단 미리보기, 메인 번호 인식이 자동 검사로 검증되고 문서가 동기화되었다.

Files:
- `README.md` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `internal/daemon/main.go` (modified)
- `internal/planner/planner.go` (modified)
- `internal/planner/planner_test.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 8F — 다른 관제탑 소속 세션 원자적 이동 초대(`TransferSession`): 개발 검증 완료(2026-12-02)

Refs: RQ-47, DC-51, IC-20, M-37

진입 조건: 다른 관제탑으로 세션을 옮길 때 기존 탑을 찾아 제외·삭제한 뒤 다시 초대해야 하는 번거로움을 없애되, 전송 중 지시·별칭 중복·실수 전체 선택에 의한 사이드 이팩트를 차단한다.

- [x] `internal/controller/controller.go`에 `ActivePaneDetails`와 단일 SQLite 트랜잭션 기반 `TransferSession`(전송 중 `dispatching` 차단, 새 탑 별칭 중복 선검사·롤백, 기존 탑 `Exclude+Retire` 및 대기 지시 취소, 새 탑 `Invite`)을 구현했다.
- [x] `internal/daemon/sessions.go`의 `session.candidates`가 기존 소속 관제탑 ID·이름·별칭·대기 지시 수를 반환하고, `session.invite`가 `transfer: true`일 때 동일 프로세스의 `native_conversation_id`를 승계하며 원자적으로 이동하도록 확장했다(`transfer: false` 기본값은 기존 `pane_taken` 거절 유지).
- [x] `internal/tui/invite.go`·`internal/tui/tower.go`에서 미참여 pane 뒤에 다른 탑 소속 pane을 `[다른 탑: <탑이름> · <기존별칭>]` 배지로 표시하고, `a` 전체 선택은 미참여 pane만 대상으로 제한하며, 별칭 입력 화면에 기존 별칭 추천과 자동 제외·삭제 경고 배너를 추가했다.
- [x] 단위 테스트(`TestTransferSessionIsAtomicAndChecksConstraints`, `TestInviteShowsOtherTowerPanesAndTransfersSafely`)를 추가했다.

기준 검증: `go vet ./...`, `go test -race -count=1 ./...`, `git diff --check`, `go build -o bin/wmux ./cmd/wmux` 통과.

종료 조건: 다른 관제탑 소속 세션의 표시·원자적 이동·대화 ID 승계·실수 방지 가드가 자동 검사로 검증되고 문서가 동기화되었다.

Files:
- `README.md` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `internal/controller/controller.go` (modified)
- `internal/controller/controller_test.go` (modified)
- `internal/daemon/sessions.go` (modified)
- `internal/tui/invite.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 8G — Codex 일괄 초대 연결 모달 유지 및 상세 패널 상시 코드 표시: 개발 검증 완료(2026-12-03)

Refs: RQ-47, DC-51, IC-20, M-37

진입 조건: 여러 Codex 세션을 일괄 초대한 뒤 첫 번째 세션에서 `g`(복사 후 pane 이동)를 눌러 이동했다 돌아오면 연결 모달이 닫혀 나머지 세션의 `!wmux join --code` 명령이 유실되던 결함을 해소한다.

- [x] `internal/tui/invite.go`·`internal/tui/tower.go`에서 일괄 연결 목록(`len(f.pairings) > 0`)의 `g` 동작 시 모달을 닫지 않고 `[복사함]` 표시 후 다음 미복사 항목으로 커서를 자동 이동하며, `applySnapshot`에서 연결이 완료된(`!PairingPending`) 항목을 자동 제거하고 모두 끝나면 모달을 자동 닫도록 수정했다.
- [x] `internal/controller/snapshot.go`의 `SessionSummary`에 연결 대기 중 살아 있는 `PairingCode`를 포함했다(연결 완료 시 `SettlePairing`으로 DB `NULL` 처리되어 자동 소멸).
- [x] `internal/tui/render.go`·`internal/tui/tower.go`에서 연결 대기 중인 Codex 세션 선택 시 상세 패널 상단에 `!wmux join --code <CODE>` 배너를 상시 표시하고, 세션 목록·상세 패널의 `c`(명령 복사) 및 `g`/`Enter`/`Ctrl+O`(자동 복사 후 pane 이동)를 연동했다.
- [x] 회귀 테스트(`TestSnapshotExposesPairingCodeUntilSettled`, `TestBatchPairingKeepsModalOpenAutoPrunesAndPersistsInDetail`)를 추가했다.

기준 검증: `go vet ./...`, `go build -o bin/wmux ./cmd/wmux`, `git diff --check`, `go test -race ./internal/controller`, `go test -race ./internal/tui -skip TestCleanup` 통과.

종료 조건: 일괄 초대 Codex 연결 모달 유지·자동 정리와 상세 패널 상시 코드 표시·자동 복사 이동이 자동 검사로 검증되고 문서가 동기화되었다.

Files:
- `README.md` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `internal/controller/pairing_test.go` (modified)
- `internal/controller/snapshot.go` (modified)
- `internal/tui/invite.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 8H — 미확인 새 응답(`★ 새 응답`) 구분·경과 시간·`n` 빠른 이동 및 자동 읽음 처리: 개발 검증 완료(2026-12-03)

Refs: RQ-47, DC-51, IC-20, M-37

진입 조건: 작업이 끝난 세션들이 예전에 확인한 세션과 똑같이 초록 `● 응답 완료`로 남아 마지막에 확인해야 할 세션을 구분하기 어렵던 UX 불편을 해소한다.

- [x] `internal/store/schema/0011_session_seen.sql`(기존 최신 답변 백필 포함), `internal/controller/snapshot.go`(`LastReplyID`·`LastReplyAt`·`UnreadReply`·`TowerSummary.Unread`), `internal/controller/replies.go`(`MarkSessionSeen`), `internal/daemon/handler.go`(`session.seen`), `internal/controller/instructions.go`·`tasks.go`(직접 지시·완료 확인 시 자동 읽음)를 구현했다.
- [x] `internal/tui/format.go`·`render.go`·`picker.go`에서 미확인 세션을 밝은 초록 볼드 `★ 새 응답 · 방금`으로 강조하고 확인 후 차분한 회색 `● 대기 · N분 전`으로 전환하며, 세션 목록 헤더(`★N`)와 `prefix + v` 팝업·`Ctrl+L` 관제탑 헤더(`새 응답 N`, `a` 필터 포함)에 미확인 카운트를 추가했다.
- [x] `internal/tui/tower.go`·`picker.go`에서 세션 전환·pane 이동·상세 답변 포커스·직접 지시 시 자동 읽음 처리(`seenLocally` 깜빡임 방지, 백그라운드 스냅샷 비자동 읽음)와 세션 목록 `n`(다음 미확인 세션 1키 점프)을 구현했다.
- [x] 회귀 테스트(`TestSnapshotUnreadReplyAndMarkSessionSeen`, `TestPickerRefreshesTaskStatusAndKeepsTheSelectedSession` 확장, `TestUnreadReplyBadgeElapsedTimeNextJumpAndAutoSeen`)를 추가했다.

기준 검증: `go vet ./...`, `go build -o bin/wmux ./cmd/wmux`, `git diff --check`, `go test -race ./internal/store`, `go test -race ./internal/controller`, `go test -race ./internal/tui -skip TestCleanup` 통과.

종료 조건: 미확인 응답 강조·상대 경과 시간·자동 읽음 처리·`n` 다음 미확인 점프·팝업 카운트가 자동 검사로 검증되고 문서가 동기화되었다.

Files:
- `README.md` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `internal/controller/instructions.go` (modified)
- `internal/controller/replies.go` (modified)
- `internal/controller/snapshot.go` (modified)
- `internal/controller/tasks.go` (modified)
- `internal/controller/tasks_test.go` (modified)
- `internal/daemon/handler.go` (modified)
- `internal/store/schema/0011_session_seen.sql` (added)
- `internal/tui/format.go` (modified)
- `internal/tui/picker.go` (modified)
- `internal/tui/picker_test.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 8H1 — 에이전트 명시적 인계 (구현 완료, 실제 모델 확인 대기)

Refs: RQ-51, DC-55, M-41

진입 조건은 DC-55 확정과 기존 공유·수신함 경로 확인이다.

- [x] 메인 제안과 승인, 단계별 인계와 최종 보고, 대기열과 재요청을 구현한다.
- [x] 공유·일시정지·왕복 제한, 재가입과 중복 인계, 기존 완료 규칙 독립성을 검증한다.

기준 검증은 `go test ./...`와 관련 패키지 race 검사다. M-41의 실제 서비스 검증 결과를 별도로 기록한다.

2026-12-14 검증. `go test ./...`, `go test -race -count=1 ./...`, `go vet ./...` 통과. 재시작·재가입 검사 추가 후 관련 패키지의 인계 테스트도 race 옵션으로 재검증했다. 격리된 tmux의 가짜 에이전트로 CLI → daemon → inbox → 보고를 확인했다. controller에서 A → B → C 순차 인계, 수동 완료와의 독립성, 경합과 대상 재가입을 확인했다. daemon 재시작과 planner 입력 분리, TUI 제안·재요청 검사도 통과했다. 실제 모델 실측은 미실행이다.

Files:
- `README.md` (modified)
- `cmd/wmux/main.go` (modified)
- `cmd/wmux/mainagent.go` (modified)
- `cmd/wmux/send.go` (modified)
- `cmd/wmux/sharing.go` (modified)
- `cmd/wmux/sharing_test.go` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/REQUIREMENTS.md` (modified)
- `internal/controller/autonomy.go` (modified)
- `internal/controller/instructions.go` (modified)
- `internal/controller/proposals.go` (modified)
- `internal/daemon/handler.go` (modified)
- `internal/daemon/main.go` (modified)
- `internal/daemon/main_test.go` (modified)
- `internal/planner/planner.go` (modified)
- `internal/planner/planner_test.go` (modified)
- `internal/tui/format.go` (modified)
- `internal/tui/palette.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)
- `internal/controller/handoff.go` (added)
- `internal/controller/handoff_test.go` (added)
- `internal/store/schema/0012_handoff.sql` (added)

## Phase 8I — 대기 원인과 기준 작업 선택 (구현 완료, 실사용 확인 대기)

Refs: RQ-48, DC-52, DC-53, M-38

진입 조건은 v0.1.7에서 두 턴의 재현 순서를 확인하는 것이다.

- [x] `internal/controller`에서 이전 턴 대기 회귀 테스트를 추가하고 지시 조회와 이동 트랜잭션을 구현한다.
- [x] `internal/daemon`과 `internal/tui`에서 대기 사유, 정렬, 답변 열기, 이동 확인과 충돌 시 갱신을 연결한다.

기준 검증은 `go test ./internal/controller ./internal/daemon ./internal/tui`다. 이전 작업 확인과 명시적 이동 각각에서 올바른 답변 하나만 연결되면 종료한다.

자동 검사에서 이전 작업 확정, 최신 작업으로 이동, 완료 전과 후의 이동, 오래된 선택 거절, 키 조작을 확인했다.

Files:
- `README.md` (modified)
- `cmd/wmux/send.go` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `internal/controller/instructions.go` (modified)
- `internal/controller/rule_source.go` (added)
- `internal/controller/rule_source_test.go` (added)
- `internal/controller/tasks.go` (modified)
- `internal/daemon/handler.go` (modified)
- `internal/tui/backend.go` (modified)
- `internal/tui/format.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 8J — 자동 완료 옵션 (DC-55로 보류)

Refs: RQ-49, DC-54, M-39

재개에는 별도 결정이 필요하다. 현 단계의 관측은 누락 표시만 허용한다.

- [ ] `internal/providers`와 `internal/daemon/observe.go`에서 서비스별 완료 근거와 누락 사례를 수집한다. 설계 16.2절에 지원 판정을 기록한다.
- [ ] 설정 저장·복구와 관제탑 조작을 구현하고 `internal/controller/tasks.go`의 완료 처리에 연결한다.

기준 검증은 `go test ./internal/...`와 가짜 시계를 사용한 경계 시점 검사다. 지원 경로에서 한 번만 발동하고 근거 부족 시 이유가 표시되며 기존 수동 확인이 유지되면 종료한다.

## Phase 8K — 메인 제안의 여러 답변 첨부 (구현 완료, 실사용 확인 대기)

Refs: RQ-50, DC-52, M-40

진입 조건은 설계 16.3절의 예시와 기존 단일 답변 전송 테스트 확인이다. 8J의 서비스 실측과 독립적으로 진행할 수 있다.

- [x] `internal/planner`, `internal/controller/proposals.go`, `internal/tui`에서 출처 선택·미리보기·승인 검사를 구현한다.
- [x] `internal/store`의 마이그레이션과 `internal/controller/dispatch.go`의 자료 결합 및 복구를 검증한다.

기준 검증은 `go test ./internal/...`다. 세 답변이 지정 순서로 한 지시에 들어가고 변경된 제안은 부분 등록 없이 거절되면 종료한다.

자동 검사에서 세 출처의 순서, 잘림과 용량 초과 거절, 승인 전 교체 시 전체 취소, 승인 후 고정과 자료 누락 보류를 확인했다.

Files:
- `README.md` (modified)
- `cmd/wmux/mainagent.go` (modified)
- `cmd/wmux/send.go` (modified)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `internal/controller/attachments.go` (added)
- `internal/controller/attachments_test.go` (added)
- `internal/controller/dispatch.go` (modified)
- `internal/controller/instructions.go` (modified)
- `internal/controller/proposals.go` (modified)
- `internal/controller/receive.go` (modified)
- `internal/planner/planner.go` (modified)
- `internal/store/schema/0013_attachments.sql` (added)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)

## Phase 8L — Test Hardening (구현 완료, 실사용 확인 대기)

Refs: RQ-48, RQ-50, RQ-51, DC-53, DC-55, M-38, M-40, M-41

진입 조건은 8H1·8I·8K의 기능별 테스트 통과다.

- [x] 완료·이동·취소 경합, 중복 관측, 재가입, 설정 해제, 재시작, 이전 DB와 저장 제안, 첨부 유실을 자동 검사한다.

기준 검증은 `go test -race -count=1 ./...`와 `go vet ./...`다. 중복 발동·다른 답변 전달·원문 노출이 없고 회귀 검사가 통과하면 종료한다.

구버전 DB에서 기존 지시 보존, 메인 입력과 인계 자료 분리, 신규 입력과 취소·이동 경합을 검증한다. 전체 검사 결과는 아래 통합 기록을 따른다.

Files:
- `docs/IMPLEMENT.md` (modified)
- `docs/REQUIREMENTS.md` (modified)
- `internal/controller/attachments_test.go` (added)
- `internal/controller/rule_source_test.go` (added)
- `internal/planner/planner_test.go` (modified)
- `internal/store/store_test.go` (modified)

## Phase 8M — Integration Test (자동 검사 완료, 실사용 대기)

Refs: RQ-48, RQ-50, RQ-51, DC-48, DC-51, DC-52, DC-53, DC-55, M-38, M-40, M-41

진입 조건은 8L 통과와 격리된 tmux 관제탑 준비다.

- [ ] `go test ./...` 후 실제 서비스별로 M-38·M-40·M-41을 수행한다. 서비스 버전, 완료 근거, 확인 횟수와 실제 전송 수를 기록한다.
- [x] README와 도움말에 지원 범위와 보류 시 조작을 반영했다.

지원 대상으로 명시한 경로가 통과하고 미실행·미지원 경로를 구분해 기록하면 종료한다.

2026-12-14 `go test ./...`, `go test -race -count=1 ./...`, `go vet ./...`, 임시 경로의 CLI 빌드가 통과했다. 통합 리뷰 후 스크롤 범위를 수정하고 `go test -race -count=1 ./internal/tui`를 다시 통과했다. 자동 통합 검사에서 CLI 제안 미리보기와 승인, 소켓을 통한 답변 조회·이동·확정, 재시작 후 승인된 자료 전달을 확인했다. 실제 모델 실행은 미검증이다.

Files:
- `cmd/wmux/mainagent_test.go` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `internal/daemon/main_test.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

## Phase 8N — 작업 중 인계 전달과 대화 중심 관제 화면 (구현 완료, 실사용 확인 대기)

Refs: RQ-47, RQ-51, DC-56, DC-57, M-41, M-42

진입 조건: 8M 자동 검사 통과. 진입 시 Git 상태는 `main`, 기준 커밋 `4bc684f`, 작업 트리 깨끗함.

- [x] DC-57 화면: 세션 · 활동 로그 · 상세 순서, 세션 32~40열, 상세 `Ctrl+D`·`/panel` 접기(기본 접힘, `Tab` 엿보기), provider 색, 한 줄에서 늘어나는 입력창, 접힌 상세에서의 읽음 처리 조정.
- [x] DC-56 전달: `Handoff.Approved`, limited 경로의 승인 단계 전달, `providers.BusyReadyChecker`와 서비스별 작업 중 준비 검사, Claude 보관(`HeldReason`)·늦은 접수 확정·`agent-ack`·보관 만료(`ExpireHeld`), Antigravity 대기·초안·대화 결합 조건, Codex 상태줄 완화, 메인 지시문.
- [x] 리뷰 반영(`/code-review`, doc-driven-reviewer): 보관 건의 알림·주의 수·`n` 처리, 만료, `--for` 접수, Antigravity 한 번에 하나·초안·질문, Codex 상태줄, 읽음 처리, 문서 동기화.
- [ ] M-41(DC-56 항목)·M-42 실사용 확인.

검증(2026-12-15): `go vet ./...`, `go test ./...`, `go test -race`(controller, providers, tui) 통과. 라이브(격리 tmux, 실제 모델): `WMUX_LIVE_HANDOFF=1` Claude 2.1.332 도구 없는 턴·`WMUX_LIVE_HANDOFF_TOOLS=1` 셸 도구 턴 모두 A→B 인계와 B 보고 완료, `WMUX_LIVE_HANDOFF_CODEX=1` Codex 0.177.4 큐 등록 뒤 A 턴 73초 진행 후 시작, `WMUX_LIVE_HANDOFF_AGY=1` Antigravity 1.5.30 큐 표시 후 시작. 메인 지시문은 Claude·Codex 메인으로 공유 켬/끔 두 경우를 확인했다(임시 검사, 도구 사용 0회). 미실측: 권한 승인이 끼는 턴, 백그라운드 작업, 여러 인계의 겹침, Antigravity 질문 창 문구.

Files:
- `README.md` (modified)
- `cmd/wmux/launch_test.go` (modified)
- `cmd/wmux/live_handoff_agy_test.go` (added)
- `cmd/wmux/live_handoff_codex_test.go` (added)
- `cmd/wmux/live_handoff_test.go` (added)
- `docs/DESIGN.md` (modified)
- `docs/IMPLEMENT.md` (modified)
- `docs/MANUAL_TEST_CHECKLIST.md` (modified)
- `docs/REQUIREMENTS.md` (modified)
- `internal/controller/dispatch.go` (modified)
- `internal/controller/handoff.go` (modified)
- `internal/controller/midturn_test.go` (added)
- `internal/controller/observing.go` (modified)
- `internal/controller/proposals.go` (modified)
- `internal/controller/snapshot.go` (modified)
- `internal/daemon/antigravity_deliver.go` (modified)
- `internal/daemon/daemon.go` (modified)
- `internal/daemon/handler.go` (modified)
- `internal/daemon/notify.go` (modified)
- `internal/daemon/observe.go` (modified)
- `internal/planner/planner.go` (modified)
- `internal/providers/antigravity/adapter.go` (modified)
- `internal/providers/antigravity/transcript_test.go` (modified)
- `internal/providers/claude/adapter.go` (modified)
- `internal/providers/codex/adapter.go` (modified)
- `internal/providers/codex/codex_test.go` (modified)
- `internal/providers/fake/fake.go` (modified)
- `internal/providers/providers.go` (modified)
- `internal/tui/format.go` (modified)
- `internal/tui/input.go` (modified)
- `internal/tui/palette.go` (modified)
- `internal/tui/render.go` (modified)
- `internal/tui/tower.go` (modified)
- `internal/tui/tower_test.go` (modified)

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

- 세션별 한도를 화면에서 켜고 끄기(2026-12-24, 사용자 요청, RQ-57·DC-67·M-52): `/usage`의 `c`(Claude)·`a`(Antigravity)로 상태줄 등록을 켜고 끈다. 확인 화면을 거치고 `wmux setup`과 같은 등록·해제 함수를 쓴다. RPC와 DB는 바꾸지 않았다. 브랜치 `feat/usage-toggle`, 배포 전([남은 한도 표시](usage-limits/IMPLEMENT.md)).
- 서비스별 남은 한도 표시(2026-12-24, 사용자 요청, 이슈 #16, RQ-57·DC-66·M-50·M-51): Codex·Antigravity·Claude의 5시간·주간 남은 비율을 세션이 쓰는 계정별로 머리줄·`/usage`·`wmux usage`에 보인다. 브랜치 `feat/usage-limits`, 배포 전. 서로 다른 실제 계정 두 개로는 확인하지 않았다([남은 한도 표시](usage-limits/IMPLEMENT.md)).
- v0.2.10 공개(2026-12-23, 사용자 요청). 태그 `v0.2.10`(`51e8982`, 종료된 세션 일괄 정리와 세션 삭제 중 데몬이 멈추던 결함 수정)을 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/51278794951), 실행기 대기 10분 뒤 4m53s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.2.10)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`95edc7c`) 완료.
- 종료된 세션 일괄 정리(2026-12-23, 사용자 요청, DC-65·M-49): 세션 목록 `R`·`/refresh`·팔레트의 상태 갱신 뒤 종료된 세션을 모아 보여 주고 `y`로 한 번에 정리한다([DESIGN](DESIGN.md) 세션 상태 강제 갱신 절). RPC와 DB는 바꾸지 않았다. 검사: `internal/tui/ended_test.go`, 실제 데몬·tmux·프로세스 종료를 쓰는 `TestRefreshClearsTheEndedSessionsOnly`.
- 세션 삭제와 겹치면 데몬이 멈추던 결함 수정(2026-12-23, 위 작업의 검사에서 발견): 관측 한 바퀴가 도는 중에 그 세션이 삭제되면 `requireActive`가 `ErrNotFound`만 돌려줘 `observe: not found: session …`으로 데몬이 끝났다(launchd가 다시 띄우지만 자동화가 일시정지로 남는다). 실제 사용 로그에도 3회 있었다. 삭제된 세션도 `ErrStaleMembership`으로 알리게 했고, 클라이언트가 받는 코드는 `not_found` 그대로다. 검사: `TestASessionRemovedDuringAPassIsAnEndedMembership`(수정 전 실패), 위 tmux 검사를 동시 부하에서 30회 반복(수정 전에는 간헐 실패).
- v0.2.9 공개(2026-12-23, 사용자 요청). 태그 `v0.2.9`(`84b95cb`, 이슈 #13 Codex 호출 세션 식별 수정과 최근 응답순 정렬). [Release 워크플로](https://github.com/superlucky84/wmux/actions/runs/51262065730)는 GitHub가 macOS 실행기를 배정하지 못해 두 번 모두 시작 전에 끝났으므로, [수동 절차](RELEASING.md)로 냈다: 태그의 깨끗한 사본에서 go1.27.4로 `go vet`·`go test -race -count=1`(전체 패키지)·`scripts/release.sh`·배포물 검사, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.2.9)(사전 공개, arm64·amd64·checksums, 다시 내려받아 해시 대조), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`fa54111`). 이 태그의 워크플로는 다시 실행하지 않는다(Release가 이미 있어 실패한다).
- 최근 응답순 정렬(2026-12-23, 사용자 요청, DC-64·M-48): migration `0017_session_sort_recent.sql`, `sortTowerSessions`의 `recent`, 세션에 붙는 `SessionSummary.Number`, 목록을 훑는 동안의 순서 고정(`orderHold`)을 구현했다([DESIGN](DESIGN.md) 관제탑 내 세션 목록 정렬 절). 검사: `TestRecentSortPutsWhatWaitsThenNewRepliesThenTheLatestReplyFirst`, `TestRecentSortKeepsNumbersWithTheirSessionsAndHoldsStillWhileBrowsing`, `TestSessionSortKeepsItsValueWhenRecentIsAdded`. 실제 상태 DB의 복사본에서 17 적용과 무결성을 확인했다.
- 이슈 #13 수정(2026-12-23, 사용자 요청). Codex의 `wmux mcp` 호출이 `not_member`로 거절되던 결함과, 공유 Codex daemon을 처음 띄운 화면이 멤버이면 다른 Codex 세션의 `wmux` 명령·MCP 호출이 그 멤버로 기록되던 결함을 함께 고쳤다. Codex는 MCP 호출마다 `_meta.threadId`를 보내므로(0.179.0 실측, 0.180.0 소스 확인) 이슈에 적힌 `cwd` 추정은 쓰지 않았다. 검사: `TestMCPFindsTheCodexSessionByTheThreadOfEachCall`, `TestSharedCodexDaemonDoesNotSpeakForTheMemberThatStartedIt`(둘 다 수정 전 실패), `TestToolCallCarriesTheClientsThreadID`. 실측(별도 상태 폴더·tmux·app-server, Codex 0.179.0): 같은 app-server의 자식으로 뜬 v0.2.8 `wmux mcp`는 `not_member`, 고친 빌드는 `wmux_peers` 성공, 그 서버를 함께 쓰는 두 세션 사이 `wmux_tell`이 `D → C`로 기록됐다. 남은 확인: Codex 셸의 `TMUX_PANE`은 공유 daemon 것이라, 코드 없는 `!wmux join --tower`가 daemon을 띄운 pane을 잡을 수 있다(코드 확인만, 미수정. `--code` 연결은 해당 없음).
- v0.2.8 공개(2026-12-23, 사용자 요청). 태그 `v0.2.8`(`aa56bf2`, 메인이 없는 관제탑에서 나중에 메인을 고르는 `/main`·`wmux tower main`과 `⚠ 메인 없음` 경고 — [메인 나중에 고르기](main-choice/IMPLEMENT.md), RQ-56·DC-63·M-47)을 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/51221416521), 5m2s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.2.8)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`cd78122`) 완료.
- v0.2.7 공개(2026-12-23, 사용자 요청). 태그 `v0.2.7`(`1f4cf09`, tmux 서버가 비어 있는 기본 관제탑에서 원래 pane 이동·미리보기가 거절되고 tmux 알림이 빠지던 결함 수정 — [가입 제안](join-suggestions/IMPLEMENT.md))을 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/51218816843), 5m7s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.2.7)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`0b160e9`) 완료.
- v0.2.6 공개(2026-12-22, 사용자 요청). `v0.2.5`(`e21e6c3`) 태그의 Release 검사는 v0.2.4 가입 제안의 시간 경쟁으로 `TestLetterShortcutsCreateTowerAndInvitePane`이 실패해 Release·tap 없이 끝났고, 태그는 옮기지 않고 그대로 둔다. 수정(`7ac706b`, 초대 목록을 다시 읽을 때 사용자 선택 유지 — [가입 제안](join-suggestions/IMPLEMENT.md))을 더해 태그 `v0.2.6`(`7ac706b`)을 푸시했다. 포함 기능: 인계·보고 누락 경고 구분, 묻고 멈춘 담당자의 `? 응답 대기`, `p` 승격 확인 화면, 승격된 최종 보고를 담당자 보고가 한 번 대체, Antigravity 권한 대기 표시 ([인계·보고 대기 표시](handoff-wait/IMPLEMENT.md), RQ-54·RQ-55·DC-61·DC-62·M-46). 첫 실행은 macOS 실행 서버를 15분 동안 배정받지 못해 GitHub가 취소했고(코드 무관), 다시 실행해 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/51011259086), 2번째 시도): macOS 러너 `go vet`·`go test -race -count=1 ./...`, 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.2.6)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`170fe4c`) 완료.
- v0.2.4 공개(2026-12-22, 사용자 요청). 태그 `v0.2.4`(`2bea5da`, 관제탑이 없을 때 데몬이 `기본` 관제탑(공유 끔)을 만들고, 관제 화면이 어느 관제탑에도 없는 새 에이전트를 가입 제안(`Ctrl+N` 미리 선택 → `Enter` 일괄 초대, 본 것은 다시 묻지 않음) — [기본 관제탑과 가입 제안](join-suggestions/IMPLEMENT.md), RQ-53·DC-60·M-45)을 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/50997046951)): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.2.4)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`ef4b988`) 완료.
- v0.2.3 공개(2026-12-22, 사용자 요청). 태그 `v0.2.3`(`b9e1f3c`, macOS 알림을 wmux 이름·아이콘으로 보내는 `wmux-notifier.app`(Swift, ad hoc 서명, universal) 추가 — 데몬은 있으면 이 앱, 없으면 `osascript`; `wmux notify test`, `notify status`의 알림 방식 표시 — [알림 설계](notifications/DESIGN.md) 2절)을 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/50991492851), 4m35s): macOS 러너 `go vet`·`go test -race -count=1 ./...`(배포 묶음의 알림 앱 서명·아키텍처·버전 검사 포함), `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.2.3)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`87deefa`, `libexec.install "wmux-notifier.app"`) 완료. 같은 날 `brew upgrade` 뒤 `libexec/wmux-notifier.app` 서명 검증과 `wmux notify test`(wmux 앱 방식) 알림 전달을 확인했다.
- v0.2.2 공개(2026-12-22, 사용자 요청). 태그 `v0.2.2`(`f8d074b`, Claude registry status `shell`(백그라운드 셸만 남은 턴 종료)을 `unknown` 대신 idle로 관측·전달 — [실측](evidence/phase2/claude-shell-status-current.json))을 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/50973217663), 4m34s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.2.2)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`d600471`) 완료.
- v0.2.1 공개(2026-12-20, 사용자 요청). 태그 `v0.2.1`(`a7c16e2`, Codex `alternate_screen = "never"` 오매칭 방지 + `wmux mcp config` Antigravity 경로 `~/.gemini/config/mcp_config.json` 수정 포함)을 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/50509342185), 4m26s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.2.1)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`a6d489a`) 완료.
- v0.2.0 공개(2026-12-20, 사용자 요청). 태그 `v0.2.0`(`7a4501d`, 로드맵 #10 P1→P2→P3 전체 — #1~#9, #11, #12 완료 포함)을 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/50503891890), 4m31s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.2.0)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`8be42f4`) 완료.
- 이슈 #11 관제탑 내 에이전트 목록 정렬·그룹화(2026-12-19, 로드맵 #10 P2): migration `0016_session_sort.sql`(`controllers.session_sort`, `sessions.sort_order`, `sessions.tmux_session`), `SetSessionSort`·`MoveSession`·`SetSessionTmuxName`과 `towersTx` 단일 소스 정렬(`created`·`tmux`·`project`·`manual`), 데몬 `tower.sort`·`session.move` RPC 및 `attachResult`/`syncTmuxSessionNames` 자동 동기화, TUI 그룹 헤더(`▸ tmux: …`·`▸ <프로젝트>`)·정렬 배지·`s`/`K`/`J`·`/sort`·팔레트, CLI `wmux tower sort`를 구현했다(`internal/store/schema/0016_session_sort.sql`, `internal/controller/{controller,snapshot}.go`, `internal/daemon/{daemon,handler,sessions,observe}.go`, `internal/tui/{render,tower,palette,composer,format}.go`, `cmd/wmux/control.go`). 자동 검증 완료(`TestSessionSortModesAndManualMove`, `TestTowerSortAndSessionMoveRPCsSyncPlannerNumbers`, `TestSessionSortGroupingHeadersShortcutsAndManualMove`, `TestTowerSortCLIAndTmuxSessionRecording`).
- 이슈 #6 메인 에이전트 제안 부분 승인·수정 및 세션 역할(Role) 태그(2026-12-19, 로드맵 #10 P2): migration `0015_session_role.sql`(`sessions.role`), `SetSessionRole`(`session.role` RPC, `SessionSummary.Role`·`Peer.Role`·`planner.SessionView.Role`, TUI `/role`·세션 목록 `e` 모달·카드/헤더 표시, CLI `wmux session role`), `ConfirmProposalWith` + `ActionOverride`(`main.confirm`의 선택적 `actions` 배열, TUI 제안 오버레이 `↑`/`↓`·`Space` 포함/제외·`e` 본문 인라인 수정·보류 재열기 시 상태 유지, CLI `wmux proposal confirm --only`)를 구현했다(`internal/store/schema/0015_session_role.sql`, `internal/controller/{controller,snapshot,autonomy,proposals,attachments}.go`, `internal/planner/planner.go`, `internal/daemon/{handler,main}.go`, `internal/tui/{proposal,role,tower,render,format,palette,composer}.go`, `cmd/wmux/{control,mainagent,sharing}.go`). 자동 검증 완료(`TestProposalPartialApprovalAndInlineBodyEdit`, `TestProposalInlineEditPreservesAttachmentsHandoffsAndRollback`, `TestSessionRoleTagAndPeerVisibility`, `TestSessionRoleRPCAndPartialProposalConfirmRPC`, `TestProposalPartialApprovalAndInlineEditTUI`, `TestSessionRoleModalSlashCommandAndCardDisplay`, `TestSessionRoleAndProposalPartialConfirmThroughCLI`).
- 이슈 #1 잔여 범위 — 대기열 순번/등록 시각 표시·메인 답변 읽기(opt-in)·유휴 자동 완료(opt-in) (2026-12-19, 로드맵 #10 P2): migration `0014_tower_options.sql`(`controllers.main_read_replies`·`auto_complete`·`auto_complete_after_sec`·`auto_complete_enabled_at`, `task_runs.completion_estimated`), 관제탑별 opt-in `SetMainReadReplies`(RPC `main.read_replies`, 세션당 최대 2,000B/총 16,000B UTF-8 안전 절단, 기본 꺼짐 유지)·`SetAutoComplete` + `AutoCompleteReady`(RPC `automation.auto_complete`, 기본 꺼짐·소급 방지·일시정지/새 입력/중간 비-idle/재시작 가드·`completion_estimated = 1` "자동 완료(추정)"·읽음 미변경), TUI·`wmux queue`의 `#순번`·등록 시각/정렬 기준 표시 및 `/main-read`·`/auto-complete`·`wmux main-read`·`wmux automation auto-complete`를 구현했다(`internal/store/schema/0014_tower_options.sql`, `internal/controller/{controller,snapshot,replies,handoff,tasks}.go`, `internal/planner/planner.go`, `internal/daemon/{daemon,handler,main}.go`, `internal/tui/{render,format,palette,composer,tower}.go`, `cmd/wmux/{main,mainagent,sharing,send,control}.go`). 자동 검증 완료(`TestAutoCompleteOptInAndSafetyGuards`, `TestMainReadRepliesOptInAndBounds`, `TestDaemonAutoCompleteEndToEnd`, `TestQueueDisplaysSortCriteriaPositionAndRegistrationTime`, `TestMainReadAndAutoCompleteSlashCommandsAndFormatting`, `TestMainReadAutoCompleteAndQueueOrderThroughCLI`).
- 이슈 #2 2단계 범위 — 인계 누락 자동 감지·1키 승격·메인 Read-only Tower Snapshot·대기 주체 한 줄 통일(2026-12-19, 로드맵 #10 P2): `SessionSummary`(`idle_since`·`pending_handoff_ids`·`missed_handoff`·`missed_handoff_ids`)·`Instruction.MissedHandoff` 자동 감지, `PromoteHandoff`(`instruction.promote_handoff` RPC, TUI 대기열 `p` 1키 승격, UTF-8 안전 8 KiB 절단), `controller.AttributeWait` 한 줄 대기 주체 통일(TUI·`wmux queue`·메인 공유), 답변 원문 비노출 원칙을 유지한 메인 에이전트 Read-only Tower Snapshot을 구현했다(`internal/controller/{snapshot,instructions,handoff,wait_attribution}.go`, `internal/planner/planner.go`, `internal/daemon/{main,handler}.go`, `internal/tui/{tower,render,format}.go`, `cmd/wmux/send.go`). 자동 검증 완료(`TestMissedHandoffDetectionAndPromoteLastReply`, `TestAttributeWaitCoversAllBlockedStates`, `TestMainAgentReadOnlyTowerSnapshotAndPromoteHandoffRPC`, `TestMissedHandoffBadgeUnifiedWaitLineAndOneKeyPromote`).
- 이슈 #5 관제탑 입력창 UX 고도화(2026-12-19, 로드맵 #10 P1): 다중 대상 직접 지시(`!1,2,3`·`!A,B`) 및 활성 세션 브로드캐스트(`!*`, 헤더 2행 실시간 대상·개수 미리보기), 관제탑별 입력 히스토리 탐색(`↑`/`↓`·`Ctrl+P`, 미전송 초안 복원), `!`·`/` `Tab`/`Shift+Tab` 자동완성을 구현했다(`internal/tui/composer.go`, `internal/tui/tower.go`, `internal/tui/palette.go`, `internal/tui/render.go`). 자동 검증 완료(`internal/tui/composer_test.go`).
- 이슈 #3 TUI 새 에이전트 세션 실행·재개·재시작(2026-12-19, 로드맵 #10 P1): 기존 백엔드 `session.launch`·`session.resume`·`session.restart` RPC에 연결하는 TUI 모달(`internal/tui/launch.go`), `Ctrl+N` 내 `n` 진입점(`internal/tui/invite.go`), `/launch`·`/resume`·`/restart` 슬래시 명령·명령 팔레트(`internal/tui/palette.go`), 세션 목록 `l`·`u`·`U` 단축키(`internal/tui/tower.go`, `internal/tui/render.go`)를 구현했다. `restart`는 명시적 확인 모달(`confirm: true`)을 거치며, 자동 검증 완료(`internal/tui/launch_test.go`).
- 이슈 #2 1단계 범위 — 에이전트 CLI 구조화 I/O(2026-12-19, 로드맵 #10 P1): `handoff`·`report`·`tell`에 `--stdin`·`--body-file <경로>` 다중 행 안전 입력을 추가하고, `peers`·`inbox`·`handoff`·`report`·`tell` 전반에 `--json` 기계 판독 출력과 자가 복구 가능한 구조화 오류(`code`, `reason`, `pending_ids`, `suggested_action`)를 구현했다(`internal/transport/transport.go`, `internal/controller/autonomy.go`, `internal/controller/handoff.go`, `internal/daemon/daemon.go`, `internal/daemon/agents.go`, `cmd/wmux/sharing.go`, `cmd/wmux/main.go`). 단위·통합 검증 완료(`TestDetailedErrorsRoundTripStructuredDetails`, `TestStructuredAgentErrorsCarryPendingIDsAndRecoveryHints`, `TestAgentStructuredIOValidation`, `TestAgentStructuredIOEndToEnd`).
- 이슈 #4 알림 설정 노출 및 최종 보고 알림(2026-12-19, RQ-52·DC-59·M-44): 기능별 문서 세트를 [`docs/notifications/`](notifications/IMPLEMENT.md)로 분리해 구현·리뷰·자동 검증 완료.
- v0.1.8 공개(2026-12-15, 사용자 요청). 태그 `v0.1.8`(`bb31a2e`, 8H1~8N 포함)를 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/49325528675), 대기 포함 9m08s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.8)(사전 공개), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`baf1384`) 완료.
- 0.1.8 이후(2026-12-15, 사용자 보고): 업그레이드 뒤에도 `prefix+v`가 예전 개발 빌드(`bin/wmux`)를 띄워 새 화면이 보이지 않았다. `keys install`이 이미 wmux 바인딩이면 경로를 비교하지 않고 끝냈기 때문이다. 이제 다른 실행 파일을 가리키는 wmux 바인딩은 지금 실행 파일로 바꾼다(`cmd/wmux/keys.go`, `TestPopupKeyMovesTheCallingClientToTheChosenSession`, DESIGN 11.1). 다음 배포에 포함된다.
- 0.1.8 이후(2026-12-15, 사용자 보고): Claude → Codex → Antigravity 3단계 인계에서 마지막 단계가 `not_sent`("입력창에 작성 중인 글")로 끝났다. 원인 두 가지: Antigravity가 Auto 모드를 기본으로 바꾸며 빈 입력줄에 띄운 안내 문구를 글로 읽었고, idle 대상도 작업 중 전달 경로로 보내 일반 준비 확인에 없던 입력줄 검사로 거절됐다. 모드 안내 문구를 빈 입력줄로 보고(`ScreenDraftReason`, 1.5.30에서 네 모드 실측), 작업 중 경로는 그 확인이 통과할 때만 쓴다(`Dispatcher.RunOnce`, `TestIdleTargetTakesTheMidTurnPathOnlyWhenItsCheckPasses`, DESIGN 16.5). 다음 배포에 포함된다.
- v0.1.9 공개(2026-12-15, 사용자 요청). 태그 `v0.1.9`(`5db82d7`, 위 두 0.1.8 이후 수정 포함)를 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/49442605150), 대기 포함 9m09s): [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.9)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`2eed73d`) 완료.
- 0.1.9 이후(2026-12-15, 사용자 보고·결정 DC-58): Codex가 `wmux handoff` 실행 승인을 3분 넘게 기다리는 동안 "작업 중"으로만 보였다. Codex 샌드박스가 데몬 소켓을 막아 인계·보고마다 승인이 필요했다. 작업 중 Codex 세션의 화면에서 승인 창을 찾아 `waiting_permission`으로 기록하고(`codex.ApprovalShown`, `Daemon.codexApproval`, `Service.LatestObservation`), `wmux setup`이 `codex rules`를 검사해 넣을 allow 규칙을 안내한다(`codexRulesCheck`). 0.177.4 실측(격리 `CODEX_HOME`, 승인 창 문구·rollout 공백·allow 규칙으로 승인 없이 실행), 테스트 `TestCodexApprovalPromptOnScreenIsWaitingPermission`, `TestApprovalShownNeedsTheQuestionAndTheFooterAtTheBottom`, `TestCodexRulesCheckFindsOnlyTheMissingAllowRules`. DESIGN 16.6, M-43. 다음 배포에 포함된다.
- v0.1.10 공개(2026-12-15, 사용자 요청). 태그 `v0.1.10`(`6a7cceb`, 위 DC-58 수정 포함)를 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/49500368496), 대기 포함 7m43s): [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.10)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`64034ff`) 완료.
- v0.1.11 공개(2026-12-18, 사용자 요청). 태그 `v0.1.11`(`5167cdb`, 빈 Codex TUI 가드 자동 페어링·세션 목록 스크롤 뷰포트 포함)를 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/50248237371), 3m57s): [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.11)(사전 공개, arm64·amd64·checksums), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신(`cc71221`) 완료.
- 2026-12-15 · 기준 커밋 `4bc684f`. Phase 8N(DC-56 작업 중 인계 전달, DC-57 대화 중심 화면)을 구현하고 두 리뷰의 지적을 반영했다. 자동 검사와 세 서비스 라이브 검사는 통과했고, M-41(DC-56 항목)·M-42 실사용 확인이 남아 있다. 미커밋 변경이며 설치된 바이너리와 실행 중인 관제탑은 변경하지 않았다.
- 2026-12-14 · 기준 커밋 `947b737` · [이슈 #1](https://github.com/superlucky84/wmux/issues/1). 명시적 인계(8H1), 이전 작업 확인과 이동(8I), 여러 답변 첨부(8K), 회귀 검사(8L)를 구현했다. 8J 자동 완료는 DC-55로 보류한다. 미커밋 변경이며 8M에서 실제 서비스의 M-38·M-40·M-41을 확인해야 한다. 설치된 바이너리와 실행 중인 관제탑은 변경하지 않았다.


- v0.1.7 공개(2026-12-03, 사용자 요청). 태그 `v0.1.7`(`af5f66d`)를 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/47074374785), 2m24s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.7)(사전 공개), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신 완료.
- Phase 8H 개발 검증 및 v0.1.7 배포 준비(2026-12-03). `sessions.seen_reply_id`(migration 0011)와 `session.seen` API를 추가해 방금 끝난 미확인 세션을 `★ 새 응답 · 방금`(밝은 초록 볼드)으로 강조하고 확인 후 차분한 `● 대기 · N분 전`으로 전환하며, 세션 목록 `n`(다음 미확인 세션 1키 점프) 및 `prefix + v` 팝업·`Ctrl+L` 관제탑 헤더의 `새 응답 N` 카운트를 구현했다. 다음 작업: `v0.1.7` 태그 푸시로 GitHub Release 및 `superlucky84/homebrew-tap` 갱신 완료.
- v0.1.6 공개(2026-12-03, 사용자 요청). 태그 `v0.1.6`(`163f4c0`)를 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/47066146771), 2m49s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.6)(사전 공개), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신 완료.
- Phase 8G 개발 검증 및 v0.1.6 배포 준비(2026-12-03). 여러 Codex 세션 일괄 초대 후 연결 목록에서 `g`로 이동해도 모달이 닫히지 않고 `[복사함]` 표시 및 다음 미복사 항목으로 자동 이동하며 연결 완료 세션이 자동 제거되도록 수정하고, `SessionSummary.PairingCode` 노출과 상세 패널 `!wmux join --code` 상시 배너(`c` 복사·`g`/`Enter` 자동 복사 후 이동)를 추가했다. 다음 작업: `v0.1.6` 태그 푸시로 GitHub Release 및 `superlucky84/homebrew-tap` 갱신 완료.
- v0.1.5 공개(2026-12-02, 사용자 요청). 태그 `v0.1.5`(`12ebe2b`)를 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/46824532728), 2m27s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.5)(사전 공개), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신 완료.
- Phase 8F 개발 검증 및 v0.1.5 배포 준비(2026-12-02). 초대 화면(`Ctrl+N`)에서 다른 관제탑 소속 pane을 `[다른 탑: <탑이름> · <기존별칭>]`으로 표시하고 직접 선택 시 단일 SQLite 트랜잭션(`TransferSession`)으로 기존 탑 제외·삭제 후 현재 탑으로 원자적 이동(동일 프로세스 `native_conversation_id` 승계, `a` 전체 선택 제외, 전송 중·별칭 중복 시 롤백)하도록 구현했다. 다음 작업: `v0.1.5` 태그 푸시로 GitHub Release 및 `superlucky84/homebrew-tap` 갱신 완료.
- v0.1.4 공개(2026-12-02, 사용자 요청). 태그 `v0.1.4`(`5a45d38`)를 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/46799744464), 2m24s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.4)(사전 공개), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신 완료.
- Phase 8E 개발 검증 및 v0.1.4 배포 준비(2026-12-02). 관제탑 TUI에 `!번호` 직접 지시(`/go 1`·`/exclude 2`·`/rename 1` 연동, 정확한 별칭 일치 우선), `!! 내용` 현재 선택 세션 직접 지시, 상단 실시간 해석 미리보기(`대상 !1 → 실제별칭`), 그리고 메인 에이전트 `SessionView.Number` 기반 번호 지목(`"1번 끝나면 2번에서 처리"`) 지원을 추가했다. 다음 작업: `v0.1.4` 태그 푸시로 GitHub Release 및 `superlucky84/homebrew-tap` 갱신 완료.
- v0.1.3 공개(2026-12-01, 사용자 요청). 태그 `v0.1.3`(`e52daba`)를 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/46613186626), 2m16s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.3)(사전 공개), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신 완료.
- Phase 8D 개발 검증 및 v0.1.3 배포 준비(2026-12-01). Claude 자동 `/compact`(`isCompactSummary`·`isVisibleInTranscriptOnly`) 및 `Esc` 중단 시 `working` 고착 원인을 수정하고(`parseRecord` 필터링 + `observeClaude` transcript 후 registry 재동기화), 전 서비스 수동 강제 갱신(`session.refresh`, 세션 목록 `Shift+R`·`/refresh`·`Ctrl+K`)을 추가했다. 다음 작업: `v0.1.3` 태그 푸시로 GitHub Release 및 `superlucky84/homebrew-tap` 갱신 완료.
- v0.1.2 공개(2026-12-01, 사용자 요청). 태그 `v0.1.2`(`c28cf17`)를 푸시해 Release 워크플로가 끝까지 자동으로 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/46597201236), 2m13s): macOS 러너 `go vet`·`go test -race -count=1 ./...`, `go1.27.4` 빌드·배포물 검증, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.2)(사전 공개), `superlucky84/homebrew-tap` `Formula/wmux.rb` 갱신 완료. 설치·업데이트는 `brew update && brew upgrade wmux && brew services restart wmux` 또는 `brew install superlucky84/tap/wmux`.
- Phase 8C 개발 검증 및 v0.1.2 배포 준비(2026-12-01). Antigravity `transcript.jsonl` 스트리밍 관측·화면 흔적 자동 결합과 하이브리드 전달(`wmux receive` 우선·가드된 bracketed paste 폴백, `observe`/`submit` 모두 `limited`), Codex 초대 시 `CWD`+화면 흔적 자동 매칭 및 코드 폴백, Claude 대기 상태 갱신, 워크스페이스 중심 3열 헤어라인 UI(상세 중앙·활동 로그 우측), 다중 선택 일괄 초대(`Space`/`a`), 활성 세션 제외 즉시 삭제 기본(`Enter`/`y`/`d`, `e` 제외만), 초대 세션 별칭 변경(`session.rename`, `r`/`/rename`/`Ctrl+K`/`wmux session rename`), 팝업·`Ctrl+L` 미참여 목록 제거 및 tmux 3.8+ 기본 배경, `wmux` 서브트리 프로세스 오탐 제외, 한글·유니코드 tmux 세션명 이동 지원(`TestMoveWorksFromUnicodeSessionName`)을 완료하고 문서 4종(`REQUIREMENTS.md` RQ-47·DC-51, `DESIGN.md` IC-20·5.10·11.5·12.11, `IMPLEMENT.md` Phase 8C, `MANUAL_TEST_CHECKLIST.md` M-37)과 `README.md`를 동기화했다. 다음 작업: `v0.1.2` 태그 푸시로 GitHub Release 및 `superlucky84/homebrew-tap` Homebrew 배포를 진행하고, 실사용 환경에서 M-36·M-37·M-20/M-21 업데이트 확인을 마친다.
- Phase 8B 개발 검증(2026-11-30). 실사용 테스트에서 보고된 Claude 피어 메시지 오인(발신자 불명으로 답장 거부), 2단계 팝업 이동 불편, `Ctrl+G` 2단계 단축키 복잡성, 한글 자판 단축키 미작동, 팝업 생성 시 메인 에이전트 부재, 마지막 관제탑 미기억, 입력·타임라인·상세 UI 가독성을 일괄 개편했다(DC-50, RQ-46, IC-19). (1) Claude peer 소켓 봉투(`FormatPeerMessage`)·중계/예약 출처(`PayloadWithSource`)·`wmux tell` 회신 안내 보강 및 `observeClaude` `waiting` 관측·분할 assistant 보완, (2) 기존 tmux 키 큐 안전 계약을 유지한 팝업 없는 1-step 원래 pane 이동(`JumpTo`) 및 팝업 `t` 관제탑 바로 복귀, (3) `Enter` 전송(`Shift+Enter`·`Alt+Enter`·`Ctrl+J` 줄바꿈), 단일 키(`Ctrl+K` 검색형 명령 팔레트, `Ctrl+O` pane 이동, `Ctrl+N` 초대, `Ctrl+L` 목록), 슬래시 명령(`/go [별칭]`·`/invite`·`/list`·`/pause`·`/share`·`/exclude`·`/help`), `Esc` 입력↔세션 1키 모드 전환, 두벌식 한글 자판 단축키 호환(`commandKey` + `ReportAlternateKeys`, 기존 `Ctrl+G`·`F1–F9`·`Ctrl+S` 호환 유지), (4) 팝업 `n` 관제탑 생성 시 메인 에이전트(`없음`·`Claude`·`Codex`·`Antigravity`)·모델 선택 및 `last-tower.json`(0600) 기반 마지막 관제탑 자동 복원·`(최근)` 기본 선택, (5) 타임라인 보낸 지시·답변 미리보기(`│ `), `[답변] 대기열(N) 미리보기` 탭 바, 세션 제외 확인, 초대 `세션:창`·추천 별칭·Codex `c`/`g`를 구현했다. 전체 `go test -race ./...`, `spikes/tui`·`spikes/store` race/vet, `go vet ./...`, `make build`를 모두 통과했다. 실사용 확인은 [M-36](MANUAL_TEST_CHECKLIST.md#m-36-메시지-발신회신-맥락-1-step-pane-이동-및-관제-ux)에 있으며, Phase 8A·8B 변경이 모두 미커밋 작업 트리에 있고 최신 커밋은 `78e15cfaf0611a4c315fab6c9fde5068625f29c1`이다.
- Phase 8A 개발 검증(2026-11-30). 기본 호출 `prefix + v`, 팝업 `n` 생성, 관제 화면 `Ctrl+G` 뒤 `i` 초대를 구현했다. Homebrew 데몬에서 보고된 tmux 3.5a 조회 실패를 수정하고 로캘 없는 임시 데몬에서 실제 `agy` 후보를 확인했다. Codex 연결 대기와 지시 등록 안내를 보강했다. 사용자 Ghostty의 확인 절차는 [M-35](MANUAL_TEST_CHECKLIST.md#m-35-macos에서-문자-키로-관제탑-만들기와-pane-초대)에 있다. 이 변경은 작업 트리에 있고 최신 커밋은 `78e15cfaf0611a4c315fab6c9fde5068625f29c1`이다.
- v0.1.1 공개(2026-11-29, 사용자 요청). 사용자가 `TAP_TOKEN`을 등록한 뒤 태그 `v0.1.1`(`0c52bdd`)을 올렸고, Release 워크플로가 처음으로 끝까지 자동으로 돌았다([실행](https://github.com/superlucky84/wmux/actions/runs/46210335876)): 검사, go1.27.4 빌드, [Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.1)(사전 공개), tap 커밋 `7988ab9` `wmux 0.1.1`(github-actions[bot]). tap formula의 주소에서 받은 두 묶음의 SHA-256이 formula와 같고, 풀어 낸 실행 파일이 `wmux 0.1.1 · go1.27.4`를 보였다.
- 0.1.1 작업(2026-11-29, 사용자 결정 DC-48). Claude 같은 `limited` 대상의 조건부 지시는 조건이 맞으면 한 번 "확인 필요"(사건·알림·주의 수)로 멈추고, 사용자가 "지금 보내기"(관제탑 대기열 `s`, `wmux queue --now`)로 확인하면 보낸다(migration 0009 `confirmed_at`·`confirm_requested_at`, 수정하면 다시 확인). Antigravity 같은 `unknown` 대상에는 사용자 지시·중계·규칙·메인 단계를 등록하지 않고(`delivery_unavailable`), 관제탑 화면은 "복사하고 이동"(복사 → 사용자의 wmux 키를 `send-keys -K`로 대신 눌러 그 세션을 미리 고른 목록)을, CLI는 `wmux goto`를 안내한다. tmux 3.8에서 `send-keys -K`가 팝업이 닫힐 때까지 돌아오지 않아 기다리지 않게 했다. 검사: 컨트롤러 5개, 관제탑 화면 1개, 실제 tmux(3.5a·3.8)의 GoTo 1개, CLI 거절 1개, 세 서비스 시나리오(모델 6회, [근거](evidence/phase8/first-version-scenario-0.1.1-current.json)).
- tap 이전과 배포 자동화(2026-11-29, 사용자 요청). 짧은 이름을 쓰려고 formula를 사용자의 기존 tap `superlucky84/homebrew-tap`의 `Formula/wmux.rb`로 옮겼다(tap 커밋 `c834dd2` `wmux 0.1.0`, README 항목). wmux 저장소의 `Formula/`는 지웠다. `.github/workflows/release.yml`: `v*` 태그 → 검사·go1.27.4 빌드·Release·tap 갱신(`TAP_TOKEN`), 수동 실행은 리허설. 설치는 `brew install superlucky84/tap/wmux`. 절차는 [RELEASING](RELEASING.md). 리허설 실행 2회(공개 없음): 첫 번째는 CI 실행기에 `TERM`이 없어 tmux 클라이언트를 붙이는 검사 2개가 실패했고(tmux 3.8), 검사가 붙이는 터미널에 `TERM`을 정해 고쳤다(`2ac19c0`). 두 번째는 검사·빌드·배포물 확인·artifact가 통과했다([실행](https://github.com/superlucky84/wmux/actions/runs/46207079617)). 공개 단계에 필요한 `TAP_TOKEN` 시크릿은 사용자가 wmux 저장소에 등록한다.
- Phase 8 에이전트 몫(2026-11-29). 실측 9개 재실행과 세 서비스 통합 시나리오가 통과했고, 그 과정에서 기록 파일이 참여 뒤에 생기는 세션의 첫 답을 놓치던 결함을 고쳤다. [근거](evidence/phase8/RESULTS.md). 남은 것은 사용자 확인([순서](MANUAL_TEST_CHECKLIST.md#phase-8-사용자-확인-순서))과 그 결과에 따른 첫 대체 판정이다.
- v0.1.0 사전 공개(2026-11-29). 태그 `v0.1.0`(`c684dc0`), [GitHub Release](https://github.com/superlucky84/wmux/releases/tag/v0.1.0)(pre-release, arm64·amd64 묶음과 `checksums.txt`, go1.27.4 빌드), `Formula/wmux.rb` 커밋. formula의 주소에서 받은 두 묶음의 SHA-256이 formula와 같고, 생성한 formula는 `ruby -c`·`brew style` 통과. 사용자 Homebrew 설치·업데이트 확인은 Phase 8(M-20·M-21).
- DC-47 대응과 취약점 검사(2026-11-29, Phase 7 후속). Codex에 넣기 직전 화면 확인, 보내지 않은 이유 표시, 배포 툴체인 go1.27.4. 다음은 v0.1.0 공개와 Phase 8.
- Phase 7 종료(2026-11-29). 실제 결함 3개를 고쳤다(16MB가 넘는 Codex rollout의 참여 위치·상태, `ps` 무응답을 종료로 본 판정, 요청 프레임 무제한). 교체된 기록 감지, DB 실패 주입, 경합 순서, 퍼즈, 회귀 검사를 더했다. 실제 Codex로 `/new` 뒤 옛 thread로 보낸 지시가 화면에 보이지 않게 실행되는 결함을 재현했고 사용자 결정(DC-47)으로 남겼다. 결과는 [Phase 7 실증 기록](evidence/phase7/RESULTS.md), 기본 동작은 [DESIGN 12.8절](DESIGN.md#128-phase-7-기본-동작)에 있다. 다음은 DC-47 결정과 Phase 8(통합 검증·첫 대체 판정)이며 진입은 사용자 결정에 따른다.
- Phase 6 종료(2026-11-29). 실행 파일의 버전·빌드 정보와 `wmux version`, 배포 묶음과 formula를 만드는 `scripts/release.sh`(service·caveats·test, `brew style` 통과), launchd의 짧은 PATH 보강, migration 전 DB 백업, hello의 데몬 버전과 버전 차이 안내, 사용자 설정 키 보존 검사, 인증값 부재 검사, 제품 README와 [RELEASING](RELEASING.md)을 넣었다. 결과는 [Phase 6 실증 기록](evidence/phase6/RESULTS.md), 계약은 [DESIGN 14.1절](DESIGN.md#141-phase-6-배포업데이트-계약)에 있다. 태그·Release·formula 커밋은 공개 결정에 따르고, 실제 설치·업데이트 확인은 Phase 8의 M-20·M-21이다. 다음은 Phase 7(Test Hardening)이며 진입은 사용자 결정에 따른다.
- Phase 5 종료(2026-11-29). 관문 재판정(Codex `verified`, Claude `limited`), 일시정지의 정밀한 규칙과 대기열 선택 결함 수정, 시각 저장 형식 결함 수정, 관제탑 단위 공유와 에이전트 명령(`peers`·`tell`·`inbox`)·왕복 한도, F4·F6을 넣었다. 실제 Codex로 승인 대기 중 queue 동작과 에이전트 메시지 전달을 확인했다. 결과는 [Phase 5 실증 기록](evidence/phase5/RESULTS.md), 계약은 [DESIGN 9.1절](DESIGN.md#91-phase-5-공유자율-대화일시정지-계약), 기본 동작은 [DESIGN 12.7절](DESIGN.md#127-phase-5-기본-동작)에 있다. 다음은 Phase 6(Homebrew 배포·설정·업데이트)이며 진입은 사용자 결정에 따른다.
- Phase 4 종료(2026-11-28). 메인 에이전트(서비스·모델 선택과 확인, 도구 없는 headless 계획, 데몬 검증·제안·사용자 확인 뒤 한 번에 등록), 완료 확인과 대기열 수정·전달 내역을 넣었다. 세 서비스의 계획과 적대적 입력, Claude 메인의 제품 경로를 실측했다(최종 모델 호출 7회). 결과는 [Phase 4 실증 기록](evidence/phase4/RESULTS.md), 계약은 [DESIGN 10.2절](DESIGN.md#102-phase-4-메인-에이전트-계약), 기본 동작은 [DESIGN 12.6절](DESIGN.md#126-phase-4-기본-동작)에 있다. 다음은 Phase 5(공유 정책·자동 대화·일시정지와 복구 통합, Codex·Claude 관문 재판정)이며 진입은 사용자 결정에 따른다.
- 사용자 결정 A+C(2026-11-28, `ea3bb94` 푸시 뒤). `active-pane`이 없는 client의 이동을 3.8 공유 선택 규칙으로 바꿨다(위 Phase 3 진행 기록).
- Phase 3 종료(2026-11-28). 관제탑 화면(`wmux ui`), 목록 레이어와 팝업(`wmux pick`·`popup`), 원래 pane 이동(Phase 0 후보의 Go 판, 3.5a·3.8 자체 서버 확인), 호출 키(`wmux keys`), 알림과 진단, 구조화 CLI(`send`·`queue`·`replies`·`sidebar`), Codex 사용 한도 판정을 넣었다. 같은 날 Codex 답변 단계를 다시 실행해 Phase 2 판정표의 미확인 칸을 채웠다. 결과는 [Phase 3 실증 기록](evidence/phase3/RESULTS.md), 화면 계약은 [DESIGN 11.2절](DESIGN.md#112-phase-3-화면-계약), 기본 동작은 [DESIGN 12.5절](DESIGN.md#125-phase-3-기본-동작)에 있다. 실제 터미널·사용자 tmux 확인은 Phase 8이다. 다음은 Phase 4(메인 에이전트와 자연어 예약)이며 진입은 사용자 결정에 따른다.
- 사용자 결정(2026-11-28, Phase 2 뒤). 푸시(`9ee75ed..0cc7fd0`) 뒤 권장안대로 진행: 12.3·12.4절 기본 동작과 IC-17 수용, 전용 연결 방식은 만들지 않음(Phase 5 시작 때 Codex·Claude 재판정), Codex 답변 단계는 사용 한도가 풀린 뒤 재실행, Phase 3 진입.
- Phase 2 종료(2026-11-28). tmux 연결부, 초대·참여(Codex는 짝 맞추기 코드), 세 서비스 어댑터, 새 세션 실행, 재개·재시작, 로그인 확인과 `wmux setup`을 구현했다. 관문 판정은 [DESIGN 5.10절](DESIGN.md#510-phase-2-서비스별-관문-판정): 세 서비스 모두 `verified`가 아니어서 조건부 전달·자동 중계는 비활성이고, `limited`(Codex·Claude)에는 사용자가 지금 보낸 지시만 보낸다. 결과는 [Phase 2 실증 기록](evidence/phase2/RESULTS.md), 기본 동작은 [DESIGN 12.4절](DESIGN.md#124-phase-2-기본-동작)에 있다. Codex 답변 단계는 같은 날 재실행으로 확인했다. 다음은 Phase 3(기본 관제 UI)이며 진입과 위 판정의 수용은 사용자 결정에 따른다.
- Phase 1 종료(2026-11-28). 관제 실행부·저장·통신 계약을 가짜 provider로 구현·검증했다. 결과는 [Phase 1 실증 기록](evidence/phase1/RESULTS.md), 정한 기본 동작은 [DESIGN 12.3절](DESIGN.md#123-phase-1-기본-동작)에 있다. 다음은 Phase 2(tmux와 세 서비스 연결)이며 진입은 사용자 결정에 따른다.
- Phase 0 종료(2026-11-28). 남은 Phase 0 체크 항목에 처리 내용을 적고 닫았다. 서비스별 판정은 [DESIGN 5.9절](DESIGN.md#59-phase-0-종료-판정)에 있고, 남은 검증은 Phase 2·4·8 목록으로 옮겼다. `Files:` 블록은 Phase 0 절 끝에 있다. Phase 1 진입, 리뷰, 커밋은 사용자 결정에 따른다.
- 남은 결정 일괄 채택(2026-11-28). 사용자가 남은 결정 14개를 모두 권장안으로 정했다. DC-13은 macOS와 로컬 tmux 3.4 이상, DC-17·DC-43은 첫 버전 제외다. DC-46의 나머지는 3.8 보류 안내, view에 들어온 client의 보류와 주기 정리, 팝업 안 보류·허용 화면, 설정 화면의 허용 목록, `/` 검색·접힘 저장·고정 정렬·첫 선택 위치다. IC-03은 조건부 확정, IC-15는 지금의 자동 전달 보류를 Phase 0 판정으로 두고 Phase 2에서 다시 판정한다. 사용자 직접 확인은 모두 Phase 8로 옮겼다. 구현은 제품 단계에서 한다.
- tmux 3.6b·3.7c와 3.8 modal pane(2026-11-28). 결정 2번에 따라 두 계열의 마지막 판과 modal pane을 확인했다. 3.7.x의 `list-keys` 단일 조회 회귀로 호출 키 점유를 구별할 수 없어 테이블 전체 목록으로 바꿨다. 3.8 modal pane이 있는 window의 다른 pane으로 가는 이동은 오류 없이 무시되므로, 경로를 만들기 전과 native callback에서 보류한다. 3.4·3.5a에서 다른 client가 붙은 직후 prefix 키가 사라지는 fixture 타이밍 문제도 고쳤다(HEAD 코드에서도 재현). 바뀐 코드로 3.8·3.7c·3.6b·3.5a·3.4에서 probe 11종을 다시 실행했고, tmux 단위 검사 28개가 통과했다. [실증 기록](evidence/phase0/RESULTS.md#tmux-36b37c와-38-modal-pane--2026-11-28), [버전 요약](evidence/phase0/tmux-version-matrix-current.json).
- tmux 버전 호환성(2026-11-26). 3.8·3.4·3.3a를 임시 폴더에 빌드해 DC-46 probe 9종을 실행했다. 3.4는 모두 통과했다. 3.3a는 일부 옵션 값이 없고 로컬 빌드의 서버가 비정상 종료했다. Homebrew 현재 버전 3.8은 `active-pane` flag를 제거했다. [요약](evidence/phase0/tmux-version-matrix-current.json).
- tmux 3.8 공유 선택 정책(2026-11-26). 사용자 결정 B에 따라 3.8 이상에서는 대상 pane이 이미 선택돼 있거나 대상 window를 보는 다른 client가 없을 때만 이동하고 그 밖에는 보류한다. 후보에 넣고 3.8 서버의 실제 팝업으로 8개 항목을 확인했다. 기존 probe 9종은 3.5a와 3.4에서 계속 통과했다. 3.8에서는 옵션 probe 2종도 통과했고, 다른 client가 보는 window로 옮기는 기존 probe 3종은 의도한 보류에서 멈췄다. 3.7.x와 modal pane은 확인하지 않았다. [검증 결과](evidence/phase0/tmux-shared-pane-current.json).
- 사용자 직접 확인은 Phase 8로(2026-11-28 사용자 결정). 2026-11-26에 최종 확인으로 미룬 개발자 환경 키 변경과 M-13·M-15 확인을 포함해, 사용자가 직접 해야 하는 확인은 모두 Phase 8의 "사용자 직접 확인" 목록에서 한다. 그 전에는 사용자 설정 파일을 바꾸지 않는다.
- view와 `detach-on-destroy`(2026-11-26). 다른 사용자 session이 없어질 때 `off`, `no-detached`, `next`에서는 그 client가 wmux view로 옮겨졌다. 후보는 그동안 호출자의 이동을 보류하고 view를 보존했으며, 그 client가 떠난 뒤 정리했다. 현재 사용자 환경은 기본값 `on`이라 해당이 없다. 후보 코드는 바꾸지 않았다. [검증 결과](evidence/phase0/tmux-view-detach-on-destroy-current.json), [첫 fixture 기록](evidence/phase0/tmux-view-detach-on-destroy-initial-current.json).
- DC-46 초안 수명 결정(2026-11-26). 관제탑 입력창의 초안 글과 커서를 관제탑별 0600 파일에 저장해 재시작 뒤 복원 표시와 함께 보여 준다. 자동 제출은 없고, 제출·비움·관제탑 삭제 때 지운다. 구현과 검증은 제품 단계에서 한다.
- DC-46 호출 키 결정(2026-11-26). 당시 제품 기본 키를 `prefix + F12`로 정했고(현재는 DC-49), 사용자가 이미 쓰이는 키도 확인을 받아 고를 수 있다. 설정 파일에 적힌 키는 교체할 줄을 안내만 하고, 빈 키는 실행 중 등록한 뒤 다시 읽어 확인한다. 개발자 환경에서는 ccmux를 `prefix + F12`로 옮기고 wmux가 `prefix + C-p`를 쓴다. 실제 사용자 설정 파일은 바꾸지 않았고, 사용자 요청에 따라 최종 확인 때 바꾼다. 설치 화면과 등록·해제 구현은 제품 단계에서 한다.
- 기존 group 허용 설정과 일회 허용(2026-11-26). 설정 없이 기존 group으로 이동하면 group 구성원 수와 허용되지 않은 hook을 한 보류 결과로 돌려준다. `이번만 허용`으로 view가 합류했고, 사용 중 재사용 뒤 원본 복귀 때 정리되면서 허용도 끝나 다음 이동은 다시 보류됐다. 허용 뒤 구성원이 늘어난 group에는 적용되지 않았다. 설정을 켜면 묻지 않고 합류하고 정리됐다. 보류·허용 화면 자체는 제품 구현 전이다. [검증 결과](evidence/phase0/tmux-existing-group-join-current.json).
- view와 `destroy-unattached`(2026-11-26). 현재 서버는 `off`라 영향이 없지만 `on`·`keep-last`·`keep-group`에서는 client 없이 만든 view가 즉시 없어졌다. 같은 명령 목록에서 자체 view에만 `off`를 설정해 네 값 모두 유지·정리됐고 전역 설정은 그대로였다. 경로를 정한 뒤 원본의 다른 client가 떠나면 callback이 이동을 보류했다. 확인 없이 옮긴 비교에서는 세 값에서 원본 session이 없어졌다. 첫 실행은 `-t =이름` 지정이 tmux에서 거절돼 멈췄고, 그 기록을 보존했다. [검증 결과](evidence/phase0/tmux-view-destroy-unattached-current.json), [초기 실패](evidence/phase0/tmux-view-destroy-unattached-initial-current.json).
- 기존 그룹 합류와 hook 허용(2026-11-26). 원본에 다른 client가 있는 window 이동에서 호출자 전용 view를 기존 group의 세 번째 구성원으로 만들었다. 호출자만 view로 옮겨졌고 다른 두 client의 session·pane·window 크기와 기존 구성원의 선택은 유지됐다. 사용 중 재사용과 원본 복귀 뒤 정리로 원래 두 구성원으로 돌아왔다. 허용되지 않은 hook은 생성 전에 보류했고, 허용한 hook은 실행됐으며, 명령이 바뀌면 다시 보류했다. 허용한 hook이 window를 만든 경우 자체 view만 제거하고 허용을 철회해 다음 시도는 생성 전에 보류했다. group이 없는 원본에도 같은 규칙을 확인했다. 사용자 결정: 기존 group은 기본 보류·전역 설정 또는 일회 허용, view hook은 명령 단위 허용. 첫 실행들은 시험용 입력 프로그램(libedit)의 크기 변경 뒤 커서 표시 문제로 후보 코드 전에 멈췄고 첫 실패 기록을 보존했다. [검증 결과](evidence/phase0/tmux-existing-group-join-current.json), [초기 실패](evidence/phase0/tmux-existing-group-join-initial-current.json).
- 기존 그룹의 보조 세션(2026-11-25). 세 번째 자체 session에서 선택은 독립적이고 window 생성·삭제와 작은 client의 크기는 그룹에 반영됐다. 작은 client의 `ignore-size`와 생성 hook 실행을 확인했다. 기존 정리 조건은 세 구성원 그룹에서 보조 session을 보존했다. 빈 자체 view를 명시적으로 제거한 뒤 기존 두 session과 pane PID를 재확인했다. [검증 결과](evidence/phase0/tmux-preexisting-group-view-current.json).
- 기존 tmux 그룹(2026-11-25). 원본이 단독 client이면 다른 group member가 붙어 있어도 팝업의 직접 이동을 확인했다. 원본에 두 client가 붙으면 cross-window 이동을 보류하고 추가 view를 만들지 않았다. 같은 window에서는 호출자만 이동했다. 두 group member와 window·pane PID가 보존됐다. [검증 결과](evidence/phase0/tmux-preexisting-group-current.json).
- DC-46 키 변경 경합(2026-11-25). 자체 서버에서 사전 조회 뒤 재로드, 같은 설명의 다른 명령 교체, 이전 조회를 근거로 한 덮어쓰기·제거를 재현했다. 명명 잠금은 따로 실행한 `source-file`을 막지 않았다. 현재 실제 서버와 사용자 설정에는 변경을 적용하지 않았다. [격리 결과](evidence/phase0/tmux-popup-key-races-current.json).
- DC-46 호출 키(2026-11-25). 현재 `prefix` 테이블에서는 `F12`가 비어 있었다. 자체 PTY의 팝업·취소와 기존 `p` 이전 창 이동을 확인했다. 같은 키의 `root` 점유는 별도였고, 서버·테이블 오류는 조회 불가로 분류했다. 현재 서버는 읽기 조회만 했으며 키 선택·설치는 미결이다. [격리 결과](evidence/phase0/tmux-popup-key-current.json).
- M-34 관제탑 왕복(2026-11-25). 두 TUI의 한글 두 줄 초안·읽던 행·커서·포커스 보존을 기존 팝업으로 확인했다. 호출 client만 이동했고 타이핑은 현재 탑에만 반영됐다. 같은 pane의 새 PID에 이전 선택을 적용하지 않았고 새 데모 시작 시 이전 초안은 남아 있지 않았다. 제품 재시작 후 복원과 설치 키는 미결이다. [관측 6개](evidence/phase0/tui-tower-drafts-current.json).
- M-13/M-15 인계(2026-11-25). `52d8685`의 스크롤·키보드 복사, `cf17499`의 OSC 52 바이트 대조, `5b48bf0`의 tmux 드래그·휠 실증이 `origin/main`에 있다. 후속 AppKit 실행에서 타입 선언과 실제 데이터 읽기를 확인했고, 쓰기를 거부한 실제 Ghostty에서도 복사 요청 두 건을 확인했다. 실제 한글 조합 중 표시와 일반 클립보드 원문 확인은 남아 있다. [AppKit 결과](evidence/phase0/ghostty-pasteboard-lifecycle-current.json), [Ghostty 거부 결과](evidence/phase0/ghostty-clipboard-policy-current.json).
- 운영 판정(2026-11-23). 세 서비스의 기존 TUI 자동 전달은 기본 보류하고, 검증된 범위의 관측과 원래 CLI에서 직접 확인하는 경로를 둔다. 제출 전 차단은 보내지 않음, 쓰기 시작 뒤 접수를 확인할 수 없으면 결과 불명으로 보존한다. 재로그인·관측 복구·재개 뒤에도 결과 불명 시도는 자동 재전송하지 않는다. 이 검토의 새 CLI 실행·provider 입력·전송은 0건이다. IC-15는 지원 버전·터미널의 통합 검증까지 열어 둔다. [당시 판정과 출처](evidence/phase0/provider-operating-defaults-current.json).
- 사용자 완료 확인(2026-11-23). `2919ccb`에서 별도 사용자 확인 기록의 SQLite 계약을 실증했다. 작업/답변 결합, 불명 상태 보존, 대기 상태·오래된 화면·권한 철회 거절, 원문 고정·중복/동시 요청/rollback을 검증했다. 일반/race에서 같은 33개 사례가 통과했고 동시 요청 별도 20회도 한 건씩 저장했다. 연속 관측이 없으면 기존 조건부 규칙은 `needs_reconciliation`을 유지하며 전달 자료는 0건이다. 이 실증과 운영 판정을 작업 트리에 함께 두었다. [당시 결과](evidence/phase0/manual-completion-current.json).
- 관측 재동기화(2026-11-23)는 `2919ccb`에 커밋했다. 자체 SQLite의 순번·스냅샷·후속 읽기와 기존 완료 판정기를 연결해 28개를 일반/race에서 통과했다. 늦게 관측된 대기·배경 실행 또는 누락·충돌은 기존 완료를 보류했다. 실제 provider 커서·제품 전송 및 화면은 별도다. [당시 결과](evidence/phase0/observation-recovery-current.json).
- Antigravity ACP(2026-11-23)는 `18af5bd`에 커밋했다. 별도 ACP 프로세스가 캐시 1.5.1의 자체 TUI CID를 재개했고, 원래 TUI는 같은 PID/CID의 idle 상태를 유지했다. 프롬프트 제출 0건, 참여 검사 132개와 Antigravity 검사 34개가 통과했다. 기존 TUI의 실시간 공유·인증 연결은 미검증이다. [당시 대조](evidence/phase0/antigravity-acp-resume-summary-current.json).
- Claude 수신 대조(2026-11-23)는 `abb5ace`에 커밋했다. Claude 2.1.323의 새 PID·같은 CID에서 수신 UUID·입력 해시·로컬 고정 답변의 연결이 보존됐다. 재개 후 peer 전송·loopback POST는 각각 0건이다. 참여 검사 126개와 Claude 검사 29개가 통과했다. [당시 대조](evidence/phase0/claude-peer-resume-summary-current.json).
- Codex 항목별 읽기(2026-11-20)는 `0e0c29f`에 저장해 origin/main에 푸시했다. 0.169.0의 저장 schema로 단위 18개와 자체 native items/list→정확한 items/read를 통과했다. metadata·같은 turn/client ID·전체 원문 hash를 대조했고 전후 turn 상태는 interrupted였다. 원본은 `codex-item-receipt-current.json`이며 당시의 소스/집계/문서 해시는 `codex-item-receipt-summary-current.json`에 있다.
- 실제 native 항목/페이지는 각 1개이고 목록/정확한 read의 entry hash가 같았다. 출력 지연 flag는 생략됐으므로 다중 페이지·지연 내용 hydrate는 합성 단위 근거로만 남긴다. queued ID는 원래 add 응답, attempt/가입 세대는 로컬 기록에서 연결했으며 native item에서 재관측하지 않았다. 입력 재관측을 queued ID 영속 복구·pending 보존·멱등성·native 일관된 snapshot/cursor·논리적 완료·실제 사용자 TUI/초안으로 올리지 않는다. 이전 queue 두 raw의 unverified·정리 flag를 그대로 보존했다.
- 저장된 ClientRequest의 queue 6경로/params에는 자동 시작 금지·일시정지 필드를 찾지 못했지만 전체 내부/freeform config 기능 부재를 주장하지 않는다. readState의 revision은 읽음/안 읽음 수정용이며 전송/완료 CAS가 아니다. queue/add를 전송 경계로 취급하고 조건 대기는 wmux 책임으로 둔 기존 설계를 확인했다. 이 제품 정책을 구현한 것은 아니다.
- 새 RPC는 initialize/read/turns list/items list/items read/turns list/read만 7개다. queue/start/resume/turn/쓰기·새 provider 입력/답변 0개이고 누적 54개/47개를 유지한다. 로컬 models GET 1개·inference/unknown 0이며 native turn 시작 알림은 없다. 자체 app-server Wait 회수/HTTP 서버 종료·설정/바이너리/schema/공유 daemon·원래 두 raw 보존을 확인했다. 과거 PID의 재사용 가능성을 피해 Wait 결과로 원래 자식 종료를 대조했다. 이전 queue 단위 23개·참여 75개·DB/race는 재실행하지 않았다.

- 최신 Codex queue 부분 결과(2026-11-20): 지원 표/원본/문서 8개를 `9f34d5b`에 커밋했고 이번 요청 범위대로 푸시는 추가하지 않았다. HEAD는 origin/main보다 1개 앞선 이 커밋이며 clean에서 시작했다. 동일 0.169.0 바이너리 hash/저장된 config schema anchor를 고정했다. 새 parser/범위 18개·후속 읽기 전용 5개가 통과했다. 이번 code/원본/문서/집계는 미커밋·Phase 0 진행 중·Phase 1 미착수다. 최신 source·원본·ledger/문서 대조는 `codex-queue-receipt-summary-current.json`을 따른다.
- 첫 native raw는 add 두 응답의 서로 다른 nonempty queued ID/client ID·입력·exact attempt/native/가입 세대/hash metadata를 확인했다. 그러나 headless에서도 queue/start/turn/start RPC 없이 native turn/started·turn/completed가 각 하나 생겼고 live 목록에는 두 번째 항목 하나만 남았다. 미실행 queue 유지/재시작 대조 전제를 충족하지 않아 status=unverified다. 첫 delete=false와 cleanup_complete=false를 보존하고 두 번째 항목 삭제·자기 thread archive·자체 app-server/HTTP 서버 종료·임시 경로와 전역 설정/공유 daemon 보존을 별도로 기록했다.
- 새 app-server의 read-only 진단은 같은 자기 보관 thread의 metadata와 첫 clientId/원문 입력 hash를 interrupted turn의 userMessage 하나에서 확인했다. 새 history에 native queued ID 필드는 없으며 원래 add 응답과 연결한 값이다. pending queue/list는 -32600으로 거절돼 진단 raw도 unverified다. pending empty·미접수/재제출·native queued ID 영속 조회/멱등성·일관된 관측·일반 완료·기존 사용자 TUI/초안은 미검증이다. 최초 계획의 미실행 queue 재시작 검사는 미완료이고 두 raw를 성공으로 덮어쓰지 않았다.
- 등록 시도/검증 응답 2개·자체 자동 turn 1개는 별도 집계한다. 소유 거절 endpoint의 GET /v1/models는 총 3개·inference/unknown 경로 0개이고 provider 입력/실제 모델 답변 추가 0개·누적 54개/47개를 유지한다. 전체 HTTP 모델 요청은 미측정이다. 후속은 initialize/read/turns list/queue list만 호출해 add/start/resume/delete/archive/turn RPC 0개다. 두 자체 app-server는 Wait 회수/종료했으며 원본 정리 오류와 새 진단 정리 true를 분리한다. 이전 참여 75개·공통 DB 19/73개와 race는 재실행하지 않았다.
- 최신 서비스 지원 근거(2026-11-20): 완료/고정 자료 11개 파일을 `588228e`로 커밋·origin/main 푸시하고 HEAD=origin/main·clean에서 시작했다. provider 관련 관측·재생·감사/합성 socket 기록 16개·공통 DB 계약 2개·검사 소스 4개를 읽어 DESIGN 5.4절에 30항목의 표를 만들었다. 제한 14개·미검증 16개이며 새 실행/테스트 개수나 진행률이 아니다. 실제 버전·scope·원본 필드/source SHA256은 `provider-support-current.json`, 최신 ledger/문서 대조는 `provider-support-summary-current.json`을 따른다. 이번 표/문서/집계는 미커밋·Phase 0 진행 중·Phase 1 미착수다.
- Codex의 native queue 전달은 0.166.0의 근거다. 0.167.2 shell/hook runtime·0.169.0 project 신뢰 경계/당시 공유 0.169.1을 현재 queue 합격으로 합치지 않는다. clientId/답변은 확인했지만 queue/list는 허용 목록뿐이고 자동 시작 보고서의 queued ID 보존/항상 비어 있지 않은 검사는 없다. 재접속 receipt·멱등성/원자적 상태 전송은 미검증이다. Claude 2.1.311의 live origin/PID/session→native UUID와 shell-only 재개도 별개이며, 질문/일회 권한 중 peer 흡수는 계속 부적격이다. Antigravity 1.5.1의 모델 command-child bootstrap/marker/trajectory와 cold hook/모델 없는 연결 감사는 구분하고 구조화 dispatch ID·모델 없는 인증 결합은 미검증이다. native raw의 unverified도 후속 정리로 덮어쓰지 않았다.
- 세 서비스의 기존 candidate/fixture_candidate를 보존하지만 일반 자동 전달 출시 자격은 확정하지 않는다. 미검증은 기능 부재가 아니며 정보 부족 시 보류·불명 자동 재전송 금지를 유지한다. 자체 DB 19개/완료 73개는 native receipt/멱등성/완료 권한/cursor 지원의 근거가 아니다. 일관된 snapshot 재동기화와 명시 사용자 완료는 향후 검증할 대안이지 구현/검증된 기능이 아니다. IC-15/IC-03은 미결이다.
- 이번 후속은 읽기 전용이며 새 CLI/metadata·provider/모델 입력/답변·전송·HTTP·설정/자격 증명 조작 0개다. 누적 provider 입력/답변 54개/47개를 유지했다. 기존 raw/소스 해시·실패/버전 구분을 보존하고 최신 ledger/문서 링크·ID·whitespace를 후속 대조했다. 이전 completion/dispatch 요약의 ledger/doc 해시는 해당 저장 시점의 이력이다.

- 최신 완료/고정 자료 결과(2026-11-20): HEAD=origin/main=`aee84b7`·clean에서 시작했다. 직전 전달 복구 코드·원본·문서 12개는 이 커밋으로 푸시 완료다. 새 `spikes/store/completion_contract_test.go`의 자체 SQLite 계약 73개가 CGO 비활성/race에서 각각 통과했다. 각 실행 top-level 10개/subtest 70개·Go pass event 80개이며, 일반/race는 같은 73개이지 146개 독립 사례가 아니다. 원본/실행 source는 `completion-contract-current.json`, 최신 ledger/문서 대조는 `completion-contract-summary-current.json`을 따른다. 이번 변경은 미커밋·Phase 0 진행 중·Phase 1 미착수다.
- 네 근거의 도착 순서 24개 모두 마지막 근거 이전에는 자료가 없었고 정확한 중복·부분/완료 DB 재열기에도 한 개였다. 단순 Stop/idle/접수/완료 문구는 미완료다. 명시 run/native/가입·관측 세대/완료 기준과 답변 ID/turn/hash에 결합된 자체 보고 또는 자체 사용자 완료 근거, 그 뒤의 idle·알려진 배경/예약 0을 함께 요구한다. 질문/권한·working/오류/취소/끊김·배경 잔존/정보 부재·순서 공백/미지원/충돌·대상 변경은 보류했다. 권한 대기 해소만으로 옛 보고를 재사용하지 않으며 새 보고/후속 상태 근거를 대조했다.
- 각 실행 최종 완료 30개·고정 자료 보존 후 충돌 보류 3개·자료 미생성 40개다. snapshot/자료는 총 각 33개이고 답변 원문/ID/turn/hash·규칙의 대상/지시를 유지했다. 다른 작업의 최신 답변으로 교체하지 않았고 같은 작업의 늦은 충돌은 자료를 보존한 채 held였다. state/snapshot/material 뒤 세 오류 주입에서 재열기 후 부분 저장 0개, 같은 수신 fixture 이벤트의 재반영은 한 번이었다. provider 재전송이 아니다. 각 실행 73개 임시 root/parent 제거·integrity와 source/raw 해시·고정 의존성/gofmt/문서 대조를 확인했다.
- 자체 순서/cursor·검증된 보고/사용자 권한은 fixture 전제다. 실제 native authority/cursor·일반 논리적 완료/상태 경합·대상 재검사/접수·제품 registry/예약/전송·이번 transaction 오류의 process crash/전원 장애 내구성은 미검증이다. 이전 cron/배경/흡수 peer 근거 세 개는 읽기 전용 문맥이며 새 native 실행/adapter 재생이 아니다. 새 provider 입력/답변·실제 전송·fixture HTTP는 0개이고 누적 54개/47개를 유지한다. 기존 전달 복구 19개/race와 참여 단위 75개는 재실행하지 않았다.

- 최신 전달 복구 결과(2026-11-18): HEAD=origin/main=`3b6a06e`·clean에서 시작했다. 새 `spikes/store/dispatch_recovery_test.go`의 실제 sender/receiver SQLite·loopback HTTP·별도 child 19개를 CGO 비활성/race에서 통과했다. 일반 top-level 10개(기존 driver 5+신규 5)/subtest 18개·race 신규 top-level 5개/subtest 18개이며 같은 19개 시나리오의 두 실행이다. 원본/현재 source·집계는 `dispatch-recovery-current.json`, 최신 ledger/문서 대조는 `dispatch-recovery-summary-current.json`을 따른다. 이번 변경은 미커밋이고 Phase 0 진행 중·Phase 1 미착수다.
- 복구는 pause를 먼저 저장한다. claim commit 전 child 종료는 queued·attempt 0이고 commit 후 근거 미확인은 delivery_unknown·attempt 1이다. 자체 receiver의 exact dispatch/attempt/native/epoch/hash와 nonempty receipt ID/accepted가 모두 일치할 때만 accepted로 복구한다. 조회 capability/receipt 부재·응답 유실/불일치·현재 대상 변경은 보류하며 receipt 조회/회복은 POST를 하지 않는다. 두 실제 sender가 같은 claim 장벽에서 시작해도 원래 POST는 하나였다.
- 일반/race 각각 final queued 1개·unknown 14개·accepted 4개이며 전부 pause다. 각 실제 POST/receiver row 16개·receipt GET 23개·child 68개 회수·exit 17 18개, 복구/추가 dispatch/unknown 자동화 재개 뒤 재전송은 0개다. 두 실행은 같은 19개를 검증하며 38개 독립 사례가 아니다. source payload·accepted state/receipt/event를 보존했지만 실제 native provider의 receipt 조회·멱등성/논리적 완료·제품 registry/전송 담당자·전원 장애를 검증한 것은 아니다.
- 첫 raw는 고정 의존성이 캐시에 없고 GOPROXY=off라 setup 실패·실행 검사 0개였다. 동일 go.mod/go.sum 의존성만 준비했고 버전은 바꾸지 않았다. Go 1.27.3·modernc.org/sqlite v1.61.1/실제 SQLite 3.54.1이다. 중단 전 실행 중이던 race는 재개 후 원래 세션의 exit 0/원본 pass를 확인했고 다시 실행하지 않았다. Go JSON Output이 긴 t.Log를 나눠 내므로 test별 조각을 연결한 뒤 evidence JSON을 판독했다. 각 테스트 임시 root/parent 부재와 child Wait 회수를 후속 대조로 확인했다. 추가 provider 입력/실제 모델 답변 0개·누적 54개/47개를 유지한다. 이전 참여 단위 75개는 3b6a06e 근거이며 이번에 재실행하지 않았다.
- 저장 요청(2026-11-18): 사용자가 현재 변경의 커밋·푸시와 ctxbin 업데이트를 요청했다. Antigravity runtime/대안 감사·Claude 자체 CID 재개·Codex project 신뢰 경계/파일 복구의 코드·근거·문서 29개를 한 커밋으로 저장하고 origin/main에 푸시한다. 최종 SHA/원격 동기화는 Git 기록과 ctxbin `wmux/main`을 따른다. 이번 저장 자체로 새 native 검증·Phase 1·리뷰/다중 에이전트를 시작하지 않는다.
- 검증 범위 해석: 이번 Codex 후속은 이전까지 미검증이었던 영속 저장/재시작·설치 중단/복구 경계를 조사한 것이다. 설치 버전 변경을 관측했지만 큰 변경이 확인돼 기존 검증을 다시 수행한 것은 아니다. 발견한 project 신뢰 제한이 0.169.0의 신규 변경인지 이전부터의 제약인지는 비교 검증하지 않았다. 버전 변경 자체로 Phase 0 범위를 계속 늘리거나 기존 성공 검증 전체를 반복하지 않는다.
- 최신 Codex 후속(2026-11-18): 시작 HEAD=`6b31c7d`·origin/main 일치와 미커밋 19개를 보존했다. 현재 CLI 0.169.0/SHA256 `739cda86e15d30a6e2b40cf8dcbbfb988aaf48b305b27065573bb8e9fd41d002`·공유 daemon 0.169.1을 새로 확인했다. 최종 metadata/파일 8개·참여 단위 75개 통과이며 최신 해시/집계는 `codex-persisted-hooks-summary-current.json`을 따른다. 사용자 저장 요청으로 이번 변경을 커밋·푸시하며 Phase 0 진행 중·Phase 1 미착수다.
- native 한계: project layer/version 읽기는 가능하지만 API project batchWrite는 -32600/Only writes to the user config are allowed로 거절됐다. 자체 project 파일의 key/hash/enabled 값도 native trustStatus=untrusted/enabled=true여서 guard를 승인하지 않았고 thread/turn·로컬 shell·hook runtime 실행은 0개다. 전역 config 쓰기·HOME/CODEX_HOME 변경·hook trust bypass로 대체하지 않았다. preflight 2개와 초기 persisted_guard_not_trusted의 unverified는 그대로 보존한다.
- 파일 fixture 부분 결과: 저장값/정의 hash의 새 프로세스 readback·관측된 stale byte snapshot 거절·marker 밖 설정/추가 comment 보존·command hash drift를 확인했다. journal 준비/파일 replace 뒤 ack 전 자체 child exit 17을 실제 주입했고 새 프로세스/디스크에서 committed를 확인했으며 게시 시도 1개/재게시 0개다. 이후 외부 수정은 conflict_preserved로 보존했다. native CAS/신뢰/runtime·비협조적 writer 원자성·전원 장애·제품 installer의 합격은 아니다.
- 이번 최종 private app-server 3개+게시 child 1개, 두 preflight와 초기 실행까지 원래 PID 7개 부재·전역 설정/바이너리·공유 daemon의 alias/socket/PID/시작 시각/버전을 후속 대조했다. 최종 HTTP는 로컬 GET /v1/models 3개·추론/불명 0개다. 앞선 초기 metadata 실행은 GET 1개이고 preflight의 HTTP 경로는 미기록이다. 추가 provider 입력/실제 모델 답변 0개·누적 54개/47개이며 전체 HTTP 모델 요청 수는 미측정이다.
- Claude 재개: 최초 registry·로컬 shell로 만든 자체 CID만 `--resume`했고 새 PID의 이전 pane 결합은 controller/실제 shell 양쪽에서 거절했다. `/clear` 전환을 관측해 세대 4/비활성으로 바꾼 뒤 같은 PID의 `/resume <최초 CID>`으로 돌아와도 보류를 유지했다. 세대 5/활성에서도 이전 세대 3 요청은 거절하고 새 결합의 명시 참여만 통과했다. 제품 registry/설치·미관측 전환의 원자적 탐지는 미검증이다.
- 최종 shell 7개/최초 포함 전체 14개·추가 provider 입력/실제 모델 답변 0개·누적 54개/47개다. 최종 hook은 SessionStart startup 3개/resume 6개/clear 3개이며 UserPromptSubmit은 0개다. `/resume`이 정확한 `<synthetic>`/No response requested./토큰 0 assistant placeholder 1개를 추가하므로 raw assistant 개수를 실제 답변 수로 쓰지 않는다. 첫 실행의 `unverified/unexpected_assistant_records`는 보존했고, 최종 단위 67개는 정확한 placeholder만 제외하고 다른 모델/API 오류/변형을 거절한다. 자체 CID 네 개의 후속 최소 기록 대조·원래 PID 6개 부재/임시 경로 제거·설정/바이너리 보존을 확인했다.
- Antigravity 감사: 공개 root 13개와 공식 문서/기존 근거에서 9개 대안을 구분했다. hook/statusLine CID·명시 재개는 인증된 RPC가 아니며, App Sidecars·ACP 새 subprocess·Remote Control 터널은 현재 로컬 TUI 참여의 대체 성공으로 쓰지 않는다. 이전 discovery 후보 부재와 모델-run command-child bridge는 당시 근거로 유지한다. 원격 연결/전역 설정·새 native fixture를 만들지 않았다.
- 직전 Claude/대안 감사 결과(2026-11-18): HEAD=origin/main=`6b31c7d`와 직전 runtime 변경 13개를 보존하고 시작했다. Antigravity 연결 대안 9개 감사는 모델 없는 인증된 RPC 참여를 확인하지 못했으며 새 native fixture/모델 입력은 없다. Claude 2.1.311의 자체 CID 명시 재개·새 PID 결합 거절·같은 프로세스 원래 CID 복귀 후 가입 세대 요구는 최종 native 10개·참여 단위 67개로 확인했다. 코드/근거/문서는 미커밋이며 최신 해시/집계는 `claude-explicit-resume-summary-current.json`을 따른다.
- 직전 hook runtime 결과(2026-11-18): 시작 HEAD=origin/main=`6b31c7d`·clean. 이번 hook runtime 코드/근거/문서 변경은 아직 커밋하지 않았다. 최종 `antigravity-hook-runtime-current.json`은 native 4개·참여 단위 61개와 cold 활성/비활성/제거/재적용을 확인한다. 원본/중간·현재 ledger의 해시는 `antigravity-hook-runtime-summary-current.json`을 따른다. Phase 0 진행률은 기존 약 65%(60~70%) 추정을 유지하며 Phase 1 미착수·종료 후 중단이다.
- 이번 runtime은 최종 SessionStart 3개·PreInvocation 4개·Stop 13개다. 고정 입력 4개 모두 모델 호출 직전에 차단됐고 비활성/제거의 owned Stop 부재·재적용 복귀·기존/추가 fixture hook을 확인했다. 최초 성공 실행과 최종 실행 전체 차단 입력은 8개이며 provider 입력/답변 추가 0개·누적 54개/47개다. 내부 HTTP 요청은 미측정이다. 환경 CID는 hook payload와 일치하지만 LS_ADDRESS/CSRF/AGENTAPI는 없어 인증된 RPC 참여를 승인하지 않는다.
- 로그가 잘리거나 서버 정리가 실패해도 나머지 정리를 시도하는 실패 주입 2개를 포함해 신규 단위 8개를 추가했다. 최종/최초 자체 PID 10개 종료·임시 경로/프로젝트 hooks 원복·전역 설정/바이너리 보존을 후속 대조했다. 아래 이전 보고서/ledger/source 해시는 각 실행/커밋 시점의 이력이며 이번 결과로 당시 runtime 미검증/live apply 실패를 덮어쓰지 않는다.
- 이전 저장 상태(2026-11-16): Antigravity 로컬 명령 감사 19개 파일은 `bde7b24`에, 재시작/명시 CID 재개 후속 10개 파일은 `6b31c7d`에 커밋·origin/main 푸시 완료다. 이번 재개 시작 시 HEAD=origin/main·작업 트리 clean이었다. 당시 native 7개·참여 단위 53개 결과를 유지하며 이번 변경은 미커밋이다.
- 이전 Antigravity 재시작(2026-11-16): 새 TUI 4개의 최초 hook 로드·자체 CID 재개·새 PID의 이전 pane 결합 거절·재개 shell CID 유지·제거/재적용 목록과 사용자 hook 보존을 native 7개로 확인했다. 참여 단위 53개 통과·로컬 shell 2개·추가 provider 입력/답변 0개다. `enabled:false` 파일은 보존됐으나 native 목록의 명시 비활성 표시는 없고 runtime 이벤트도 0개여서 비활성 실제 차단/실시간 적용은 미검증이다. 소유 PID 5개 종료·원래 hook/전역 설정·바이너리 보존을 확인했다. 당시 근거는 `antigravity-restart-current.json`·`antigravity-restart-summary-current.json`이며 당시 ledger/source 해시는 해당 요약의 이력이며 현재 해시는 위 runtime 요약을 따른다.
- Antigravity 최종: 캐시 1.5.1의 archive/실행 파일 해시를 고정하고 실제 `!` 자식의 pane 계보/cwd와 세션 한정 statusLine의 `/clear` 전후 CID 변경을 확인했다. shell 두 개 모두 CID/로컬 연결 필드가 없어 참여 승인·인증된 RPC 결합은 미검증이다. hook 기존 표시·파일 보존/중복 방지/충돌 거절은 확인했지만 실행 중 저장한 정의는 `/hooks` 재개방과 `/clear` 뒤에도 미반영이고 runtime 이벤트는 0개였다. 최종 감사는 제한을 명시한 완료이며 제품 참여/installer 합격이 아니다. 근거는 `antigravity-local-interface-current.json`·`antigravity-local-interface-summary-current.json`과 RESULTS의 최신 절이다.
- Antigravity 원본/중간 9개를 보존했다. 최종 감사 10개 항목 중 6개 부분 조건 확인·목록 반영 4개 미검증이며, 참여 51개+Antigravity 34개=85개 검사를 통과했다. 최종 shell 2개/전체 8개·추가 provider 입력/답변 0개·누적 54개/47개다. 전역 설정/바이너리와 원래 프로젝트 hooks를 보존하고 소유 pane/server/임시 디렉터리를 정리했다. 최초 보고서의 즉시 PID 부재 false는 그대로 두고 후속 대조의 현재 부재와 구분한다. 이전 Codex/Claude 요약의 ledger 해시는 당시 파일 이력이며 현재 ledger 해시는 새 Antigravity 요약을 따른다.
- Codex hooks 최종: 별도 CLI 0.167.2 stdio app-server에서 정확한 요청별 key/hash 신뢰·미신뢰 보류·setup/중복 방지·정의 변경 뒤 차단/재검토·기존/추가 fixture hook과 설정 보존·제거/재적용·요청별 비활성화를 native/config 11개로 확인했다. 단위 42개 통과다. 하나의 private server가 실행 중인 동안 파일을 편집하고 새 ephemeral thread마다 적용했다. CLI `/hooks` 조작·영속 신뢰/installer·같은 loaded thread의 즉시 갱신은 미검증이다.
- 최종 `codex-hooks-runtime-current.json`: 소유 thread 10개에서 SessionStart completed 16개·UserPromptSubmit blocked 10개와 collector 기록 26개를 대조했다. 실제 부모 계보/PID·시작 시각·cwd/native ID가 일치했다. 소유 인증 없는 loopback 거절 provider의 HTTP는 GET /v1/models 11개·추론/알 수 없는 요청 0개다. 정확한 guard 신뢰/활성·고정 provider/model을 확인한 소유 thread에 고정 문자열만 허용한다. 포괄적 hook trust 우회는 하지 않았다.
- 이번 guarded turn 요청은 최종 10개/두 시도 전체 20개이며 앞선 로컬 shell 진단은 2개 제출이다. 실제 provider 입력/종료 답변 추가는 0개·기존 누적 54개/47개를 유지한다. 전체 세션의 내부 HTTP 모델 요청 수는 미측정이며 최종 소유 provider의 추론 0개와 구분한다. 결과 불명 provider 전달 재시도는 없다. 현재 ledger와 요약은 `codex-hooks-summary-current.json`을 따른다. 이전 session-flow 요약의 ledger 해시는 당시 파일 이력이다.
- 메타데이터 조회와 초기 runtime 4개·guarded 중간 1개·복구 전제/최종의 근거 8개를 보존했다. 초기 4개는 이벤트 미관측이며 중간 guarded는 11개 시나리오/HTTP 11개를 확인했지만 route 미기록으로 unverified다. 최종 코드에서 method/route와 실제 native blocked 상태를 추가했다. 현재 최종 결과로 과거 HTTP 경로를 추정하지 않는다.
- 서버 중단 뒤 최종 결과/임시 디렉터리/프로젝트 설정 부재와 과거 자체 PID 6개 부재를 확인했다. 복구 후 CLI 0.167.2·공유 daemon 0.169.0의 버전 차이를 preflight에서 기록했다. 공유 TUI probe의 동일 버전 조건은 유지하고 별도 hooks probe만 공유 daemon의 endpoint/소유 PID·시작 시각/버전 보존을 감시한다. 재시작 전 PID/socket을 재사용하거나 공유 daemon을 시작/종료/다운그레이드하지 않았다.
- `codex-hooks-summary-current.json`에서 최종 소스 8개/근거 8개·입력 집계 해시·native 상태/collector 기록·전역 설정 해시를 대조했다. 모든 native 시도의 자체 server 종료·임시 경로/프로젝트 설정 제거·바이너리 일치·공유 daemon/전역 설정 보존은 true다. 기록된 자체 app-server PID 7개 부재와 최종 자체 HTTP server 종료를 확인했다. 새 Python 4개의 3.9 문법도 통과했다.
- 문서 네 종과 RESULTS를 동기화했고 변경 JSON 10개·로컬 링크 304개·기준 ID 165개와 참조·whitespace를 확인했다. Phase 0 종료 전이므로 `Files:` 블록은 추가하지 않았다.
- 이전 Codex TUI 참여 결과는 `codex-session-flow-current.json`의 native 7개·shell 8개와 `codex-session-flow-summary-current.json`을 유지한다. 같은 프로세스 `/new` 뒤 이전 결합을 관제/세션 양쪽에서 거절했고 새 가입 세대의 명시 참여만 확인했다. 당시 공유 daemon/CLI 0.167.2의 결과를 현재 공유 0.169.0 지원으로 확대하지 않는다.
- 이전 후속 계획 중 Antigravity cold hook runtime은 위 4개로 부분 완료했고, 모델 없는 인증된 RPC 참여는 대안 감사 후에도 미검증이다. 이미 확인한 runtime·`!` 필드 부재·live reload 실패·명시 재개를 이유 없이 반복하지 않는다. statusLine/hook CID만으로 참여를 승인하지 않으며 모델 bootstrap이나 원격 경로를 자동 추가하지 않는다.
- 이전 Claude 후속(2026-11-11, `33860d1` 이후): 사용자의 다음 진행 요청으로 Claude 세션 내부 로컬 참여/해제·설정 보존/재적용·실제 `/clear` 대화 수명을 검증했다. 최종 native 12개·참여 단위 27개 통과, 자체 TUI/pane·서버와 임시 프로젝트/디렉터리 정리 true·CLI 해시 전후 일치다. 최종 로컬 명령은 6개이며 provider 입력/답변 0개다. 최초 미관측과 충돌 보강 전 성공을 별도 보고서로 보존했고, 최종 소스로 새 fixture를 실행했다. 이번 전체 로컬 shell 명령은 12개(성공 실행 두 번)이며 모델 입력 누적은 54개/47개를 유지한다. 상세는 RESULTS의 최신 절과 `claude-session-flow-current.json`을 읽는다. 후속 사용자 요청에 따라 이 검증 변경을 커밋·푸시하고 Codex/Antigravity 검증을 계속한다. 최종 저장점은 Git에서 확인한다.
- `session-flow-summary-current.json`의 후속 대조에서 최종 실행 소스 6개/보고서 해시, 변경 Python 6개의 3.9 문법, 새 raw JSON 3개·입력 집계·파생 요약, 로컬 Markdown 링크 269개·기준 문서 ID 165개/참조를 확인했다. 세 실행의 자체 PID 6개 부재·명시한 자체 native UUID 11개의 assistant 기록 0개도 추가 모델 입력 없이 대조했다.
- 새 실증 코드는 `spikes/participation/session_command.py`, `fixture_hook.py`, `hook_settings.py`, `session_flow_probe.py`와 단위 검사 두 파일이다. shell mode 안의 실제 자식 계보와 관제 초대의 공통 결합을 대조한다. 명령은 참여/해제 의도만 반환하고 가입 세대 변경·보류/재참여는 임시 fixture가 수행한다. 제품 registry/전송 담당자·일반 사용자 명령/설정 UI·설치 내역의 영속화는 미구현이다. 같은 프로세스 `/clear`에서 이전 native ID 결합 거절을 실제로 확인했지만 `/resume`과 다른 provider의 같은 경로는 남았다.
- 2026-11-11 기존 pane 초대·세션 식별의 후속 결과를 갱신했다. Claude 13개·Codex 13개·Antigravity 12개의 실제 자체 pane 검사를 통과했다. 관제탑/세션/가입 세대·native 근거·실제 pane/server 교체를 대조했고 단위/회귀 51개·자원 정리·hook 복원을 확인했다. 가입 상태는 fixture 메모리이며 일반 사용자 참여 명령·설정 UX와 제품 registry는 미구현이다. Phase 0 진행 중이며 기반 완성도 우선·Phase 0 종료 후 중단 요청을 유지한다. 이전 native 통합의 raw unverified/후속 정리 확인 이력과 Ghostty 확인 대기는 유지한다.
- 2026-11-06 후속(문서만): 이전 작업자가 `3b545a3a7bc1c10acc5aed96616043d00c1a7c03` 커밋·push 뒤 ctxbin 저장 전에 중단했다. 다른 세션이 ctxbin `wmux/main`을 3b545a3 기준으로 갱신했다. 이어서 사용자 보고에 따라 TUI 한글 조합 중 표시 문제의 원인 추정과 개선 방향을 REQUIREMENTS/DESIGN/IMPLEMENT/MANUAL_TEST_CHECKLIST/RESULTS에만 기록하고 커밋·push했다. 코드·바이너리 변경과 모델 호출은 없다. 이 문서 커밋의 SHA는 ctxbin 인계에 기록한다.
- 이번 pane 참여 작업의 기준 커밋은 `eb1c7e0`이며 origin/main보다 4개 앞선 clean 상태에서 시작했다. 이전 신뢰 처리/종료 관측 수정·native 통합 근거는 해당 커밋에 저장됐다. 후속 사용자 요청에 따라 이번 참여 코드·근거·문서를 이번 커밋에 저장하고 기존 로컬 커밋과 함께 origin/main에 푸시한다. 최종 저장점과 원격 추적 브랜치와의 차이는 `git log -1 --format=%H`와 `git status --short --branch`로 확인한다. grouped view 기본안/기본 수명은 사용자 확정이다.
- 현재 PC는 `/Users/n250109005/project/t-multi-agent`, Python 3.13.1·tmux 3.5a·macOS arm64다. 이번 참여에는 Claude 2.1.311·Codex CLI/daemon 0.167.1·검증된 캐시 Antigravity 1.5.1·`gemini-3.8-flash-low`와 기존 CLI 로그인을 사용했다. 공유 daemon을 유지했고 각 CLI의 실행 전/후 해시를 대조했다. Antigravity archive SHA512/추출 바이너리 일치·process-only update opt-out과 hook 복원을 확인했다. 앞서 허용한 정확한 테스트 폴더만 사용했다. Go/TUI와 다른 CLI 버전의 기존 근거는 해당 환경의 기록으로 유지한다.
- command-child 결합 보강: 기존 환경 CID 일치 여부가 기록만 되고 RPC HTTP 200만으로 worker를 시작하던 경계를 재현했다. 환경 CID 불일치/누락은 RPC 전에, HTTP 200의 trajectory CID·steps/JSON/크기 불일치는 worker 전에 차단한다. 공통 `checked_trajectory`를 사용하며 준비 등록에 `rpc_trajectory_bound=true`를 남긴다. `hook_binding_probe.py`는 실제 collector 자식을 실행하고 정상 worker 1개를 직접 waitpid로 회수한다. 수정 전 7개 오등록 재현과 수정 후 9개 통과·단위 21개를 확인했다. 정상 readiness/snapshot/quit·자체 HTTP/디렉터리 정리 true·강제 종료/helper send/모델/provider 입력 0회다. `antigravity-hook-binding-initial-current.json`, `antigravity-hook-binding-current.json` 참조. native hook 전체/실제 pane 가입/영속 복구는 별도다.
- 등록 실패 회수는 `append_event`가 전체 기록 길이를 확인하고 OSError/짧은 쓰기 시 collector가 직접 시작한 worker를 회수하도록 보강했다. 실패 이유는 `bridge_registration_failed`로 반환하며 최초 socket identity만 정리한다. 수정 전 5개 실패의 잔존 worker와 짧은 쓰기의 성공 반환을 재현했고, 수정 후 실패 5개 모두 반환 전에 회수했다. 정상 등록/snapshot/quit 포함 6개·대화 결합 회귀 9개를 통과했다. 교체 socket/출력 링크·디렉터리/기존 기록·부분 기록을 보존했고 실증 도구의 추가 회수와 helper send는 0개다. `antigravity-hook-registration-initial-current.json`, `antigravity-hook-registration-current.json`, `antigravity-hook-binding-after-registration-current.json` 참조.
- 부분 로그는 `read_event_log`에서 완전한 소유 event만 반환하고 무결성 false로 표시한다. 실행 중 판독은 오류로 중단하고 finally는 전체 판정을 unverified로 내려 자체 fixture 정리/hook 복원 경로를 진행한다. 단위 검사에서 기존 event·잘린 줄·잘못된 JSON/UTF-8/구조·읽기 실패를 확인했고 실증에서도 짧은 쓰기 기록의 무결성 false를 확인했다. native hook 전체의 종료/복원 재실증은 후속 검증 항목이다.
- 종료 처리의 `ps` 시간 초과·signal 오류가 서버 종료/설정 복원을 건너뛰고, 실행 중 바뀐 hook을 덮어쓰던 경계를 재현했다. `cleanup_fixture`가 각 정리를 각각 시도하고 `cleanup_complete`/단계별 예외 종류로 판정한다. 프로세스 조회 실패를 종료 성공으로 표시하지 않으며 소유 명령 일치와 중복 없는 등록을 확인한다. hook 내용이 설치한 값과 다르면 보존한다. 새 `test_hook_cleanup.py`는 main 초기 실패 경로와 자체 tmux 3.5a 서버/worker의 정상·조회 오류 분기를 검증했다. 전체 31개 통과·provider 입력 0회이며 실제 native hook 전체는 후속 검증 항목이다.
- 실제 통합은 첫 신뢰 화면과 신뢰 직후 hook 미확인의 2개 준비 시도에서 모델 입력 0개였다. 신뢰된 새 자체 TUI에서 직접 입력 2개/peer 1개와 답변/fullyIdle Stop 3개를 step 0→3, 4→5, 6→7로 결합했고 초안 보존·비병합·원문 제출을 확인했다. quit 응답 뒤 raw 종료 판독은 RuntimeError로 남았으나 후속 실제 PID 조회에서 worker/TUI가 없고 hook/디렉터리는 원래 상태였다. raw unverified를 보존하고 별도 후속 검사를 기록했다. 실제 오류 세부 분기는 미기록이며 종료 관측 경합은 별도 모델 0개 회귀로 재현/수정했다. `antigravity-native-integration-current.json`, `antigravity-native-integration-postflight-current.json` 참조.
- 한글 조합 표시 변경: `SetVirtualCursor(false)`와 `renderFrame()`의 실제 커서를 연결했다. 입력창 앞 실제 렌더 높이·공유 panel/page 스타일의 테두리/padding을 사용한다. 작은 화면에서도 입력창을 먼저 확보하며 긴 자동 줄바꿈 resize는 viewport 내용을 갱신한 뒤 포커스를 복원한다. 한글/두 칸 폭·줄 중간·자동 줄바꿈·긴 여러 줄·연속 resize·목록/세션 포커스 중 resize·placeholder의 실제 화면 셀 좌표를 대조했다. TUI 17개/race/vet/build 통과, `bin/wmux-tui` 갱신. 실제 Ghostty 한글 조합 표시는 사용자 확인 대기다. `tui-real-cursor-home.json` 참조.
- 한글 제출 해결: 사용자가 한글 상태 Ctrl+S 실패를 보고해 F5 제출과 한글/물리 Ctrl+S 처리를 추가했다. Ctrl+Enter·Enter 줄바꿈·paste/목록의 비제출을 유지했다. race/vet/빌드 뒤 사용자가 F5·Ctrl+S 모두 정상임을 확인했다. `bin/wmux-tui`는 새 코드로 갱신됐다. 후속 사용자가 Ghostty에서 한글 조합 중 F3 왕복·여러 줄 붙여넣기·크기 변경 후 초안/커서/포커스에 이상 없음을 확인했다. 초기 실패의 정확한 IME 이벤트 원인·복사/스크롤·실제 제품·다른 환경 전체는 별도다. 근거 `tui-submit-korean-current.json`.
- tmux 현재 결과: 같은 window 두 client와 다른 session의 이미 선택된 window 세 client에서 호출 client만 이동/복귀하고 실제 입력 대상·원래 한글 초안/편집 위치를 보존했다. 세션 전환은 session ID만 switch-client에 전달한 뒤 원래 callback의 select-pane으로 선택한다. 취소/리사이즈·respawn/flag 부재/caller 연결 종료 보호를 유지했다. `tmux-popup-window-current.json`, `tmux-popup-cross-session-current.json` 모두 server/client 정리 true다.
- tmux 제한/발견: 원래 session의 select-window는 같은 session의 두 client를 함께 이동시켜 기존 경로에서는 거절한다. 기존 대기열/list-clients의 pane 표시는 실제 client 선택과 다를 수 있어 새 물리 키 문맥/입력으로 확정한다. 일반 callback의 linked-window 차단은 유지했다. grouped view의 조건부 기본안/기본 수명은 확정했다. 실제 제품 적용·다중 session group·다른 tmux 버전·실제 탑/가입 세대·전역 키는 별도다.
- tmux 확정 정책 결과: `spikes/tmux/grouped_window_probe.py`는 같은 window·단독 client의 window 이동에 view를 만들지 않는다. 다른 client가 있는 원본의 window 이동에만 view를 만들고 기존 pane/PID를 공유한다. caller view와 원본 client의 선택/실제 입력을 분리하고 원문 한글 초안·커서 위치를 보존했다. 직접 이동 준비 뒤 다른 client가 붙으면 native session_attached=1 조건이 이동을 보류했다. 다른 원본 client가 떠나도 caller가 view에 있는 동안 재사용한다. caller가 원본에 수동 복귀하면 다음 관제 동작에서 빈 view를 정리하고 후속 공유 window 이동 때 다시 만들었다. 원본에 다른 group 구성원이 없는 경우만 다룬다. `tmux-conditional-navigation-current.json` 16개 관측 참조. 이전 무조건 생성 후보 결과는 `tmux-grouped-window-current.json`에 별도 보존했다.
- grouped 보호/수명: 대상 PID 교체·소유 표식·필수 active-pane 부재·view의 다른 client를 거절했다. callback 직전 다른 client 부착도 native 조건이 막았다. 비어 있는 view 제거 뒤 원래 window 집합과 A/B PID/시작 시각을 유지했고, 원본 session 소실 시에는 마지막 view/pane 참조를 남겼다. session 존재는 list-sessions의 ID 목록/표시 ID를 함께 검사하며 부재와 표시 불일치를 구분한다. 초기 정리 진단은 따로 보존했다. 원본의 default-size(상속이면 global)를 view 생성에 적용한다. window 집합 자체는 공유하며 기본안은 확정했으나 제품의 자동 설치/정리 daemon·실제 이름 규칙·다중 session group·사용자 설정은 아직 합격이 아니다.
- Claude 권한 peer: 현재 PC의 hooks/peerProtocol 1 사전 메타데이터를 모델 0회로 확인했다. Bash만 허용한 `/usr/bin/true` 입력 1개와 next peer 1개에서 권한 화면 유지 → Esc 취소/오류 tool_result/명령 무실행 → 별도 peer user/turn 2/답변/Stop을 확인했다. 원래 turn 1은 취소됐고 종료 답변이 없다. 질문 waiting의 현재 turn 흡수와 다르지만 원래 업무 취소가 전제라 권한 waiting 자동 전달도 계속 로컬 보류다. 재전송 없고 fixture도 종료했다.
- Claude 승인 peer: 정확한 foreground `/usr/bin/true` 첫 요청만 ask하고 다른 명령/반복은 deny하는 gate와 명시적 `--approve-permission-once`를 추가했다. waiting 중 next 전송 후 일회 Yes 승인에서 도구 성공/tool_result/PostToolUse를 확인했으나 peer는 queued_command로 현재 turn에 흡수됐다. 원본 예상 토큰 답변과 독립 peer turn은 없고 peer 토큰 답변/Stop만 원본 부모 관계에 연결됐다. `permission_approval.py`와 승인/취소 분기 `permission_replay.py`가 이를 구분한다. 실제 보고서는 blocked/흡수이며 재생 verified를 전달 합격으로 쓰지 않는다. 추가 모델 재호출/재전송 0·영구 권한 추가 0·TUI/서버 종료/PID 소멸 확인. 코드/문서/근거는 dea3db9에 저장했고 `claude-permission-approval-current.json`, `claude-permission-approval-bound-current.json` 참조.
- Claude 전송 경합: 기존 idle/working `probe.py`가 `peer_transport.py`의 처음/연결 뒤 재검사와 쓰기 시작 전 기록을 사용한다. native callback은 고정 registry/session/cwd·pane PID/시작 시각·endpoint와 idle/명시한 working 상태를 확인한다. 실제 Claude 호출은 이번에 반복하지 않았고 공통 helper의 자체 socket 7개를 검증했다. 마지막 idle 관측 뒤 상태 전환은 waiting 수신측까지 frame이 도착했으므로 재검사를 원자적 보장으로 올리지 않는다. EOF/시간 초과/예상 밖 응답·모의 부분 쓰기는 결과 불명이며 자동 재전송하지 않는다. 첫 검사/연결 뒤 발견한 waiting·합성 대상 교체는 write_started=false/frame 0이다. native 원자적 조건부 접수의 존재/부재·제품 보류/영속 복구는 미확정이다. `claude-peer-write-races-current.json` 참조. 경합 코드/문서/근거는 0bac739에 저장했다.
- Claude cron: `cron_probe.py`가 정확한 이틀 뒤 일회 예약만 생성하고 같은 native ID만 즉시 삭제한다. 첫 답변/Stop에 예약 1개, 삭제 뒤 답변/Stop에 0개를 두 입력/답변과 도구 성공/PostToolUse에 결합했다. `cron_replay.py`는 명시한 자체 transcript의 ID/부모/순서·Stop을 모델 0회로 대조하며 예약이 남은 응답 종료를 업무 완료로 쓰지 않는다. 실제 발화/복구·제품 예약 엔진은 미검증이다. 초기 종료 직후 PID 검사 false는 재생의 후속 PID 소멸 true와 구분하며, 이후 코드는 3초 한도에서 종료를 기다린다. 모델을 다시 호출하지 않았다. `claude-cron-stop-initial-current.json`, `claude-cron-stop-bound-current.json` 참조. cron/사용자 UX 근거는 53adbef에 저장했다.
- Stop 결합 정정: 초기 권한 보고서의 permission_cancel.stop_event_observed=true는 session 전체에 peer의 Stop이 있다는 뜻이다. `bound_terminal_stop`과 자체 transcript 재생에서 원본 답변/Stop false·peer true를 확인했다. 원본 입력 → Bash 호출 → 같은 tool ID의 취소 결과 → peer 입력 → peer 답변의 실제 순서를 대조했다. `permission_replay.py`는 명시한 자체 session transcript만 모델 호출 없이 재생한다. 다른 입력/세션·StopFailure·중복 Stop을 완료로 쓰지 않는 회귀를 추가했다.
- Antigravity bridge 새 결과: 자체 HTTP trajectory 서버·합성 helper·실제 Unix socket worker로 시작 전 상태 변경/실행 파일 소실/소유 PID 종료는 not_sent, 시작 뒤 코드 0/2·20초 시간 초과·응답 유실은 unknown으로 구분했다. BridgeCallError가 전달 결과/attempted를 보존하며 응답이 없으면 unknown/attempted=null이다. 동일 worker 재요청은 새 helper를 실행하지 않는다. snapshot/send는 소유권을 재검사하고 고정 CID/전용 socket의 로컬 quit은 owner 종료 뒤에도 자체 worker를 정리한다. `antigravity-bridge-faults-current.json`을 따른다.
- bridge 재시작 한계: worker를 재시작하자 같은 합성 dispatch가 총 2회 실행돼 메모리 장벽의 비영속성을 확인했다. 실제 provider 전송/접수·native 멱등성·제품 복구의 합격은 아니다. Phase 1의 영속 dispatching 기록·재시작 일시정지 계약을 유지한다. owner 종료 때의 차단 이유를 잘못 기대한 초기 진단은 별도 보존했다.
- 캐시 바이너리 발견: 공식 1.5.0 archive를 검증해 처음 추출한 hash는 e61679...였고 --version=1.5.0 뒤에도 같았다. 이후 메타데이터 조회 전후 cache가 공식 1.5.1의 5ce7fb...로 바뀌었다. 교체 주체/정확한 시점은 원자적으로 관측하지 않았다. 초기 보고서를 고정 1.5.0 전체 합격으로 쓰지 않는다. metadata.py는 archive의 원본 digest로 각 명령 전후를 검사해 변경/소실이면 metadata_artifact_changed/인증 unknown으로 내린다. 현재 1.5.1의 stable report는 전후 hash까지 통과했고 모델 6개를 조회했지만 로그인 준비 판정은 unknown이다. `antigravity-binary-provenance-current.json`, `antigravity-metadata-stable-current.json` 참조.
- Antigravity 인증 감사: 검증한 archive/cache 1.5.1의 version/help에서 공개 root 13개를 확인했다. 인증 상태 전용 root는 없었고 추측 명령을 실행하지 않았다. `auth_interface_probe.py`의 감사 완료는 로그인 준비 판정이 아니며 authentication=unknown·자동 전달 미확정을 유지한다. 메타데이터 runner는 version/help/models/help-topic만 허용하고 자식 환경에 AGY_CLI_DISABLE_AUTO_UPDATE=true를 전달한다. archive/전후 해시 검사도 유지했다. 호스트 models는 6개/종료 0, sandbox는 종료 1이었으며 이를 계정 로그아웃으로 보지 않는다. native 모델/provider 입력·추가 로그인/로그아웃·shell 설정 변경은 0회다. 이전 cache 교체의 정확한 원인/주체는 미확정이다. 세 JSON과 메타데이터 코드/문서는 e511a36에 저장하고 원격에 push했다.
- 이전 집 PC bootstrap WIP 재개 결과(d6d319b): `bridge_bootstrap_probe.py`가 실패 3개의 예상 이유를 대조하도록 보강했다. 첫 호스트 실행에서 bind 실패를 identity mismatch로 뭉뚱그리는 분류를 발견했고 child의 시작 단계/예외 종류만 부모에 전달해 구분했다. 단위 19개·실제 bootstrap IPC 13개·기존 장애 8개 통과다. 준비 worker 4개/실패 child 3개 회수·기존 장애 worker 9개 quit/종료·강제 종료 0·자체 서버/임시 디렉터리 정리를 확인했다. `antigravity-bridge-bootstrap-home.json`, `antigravity-bridge-faults-home.json` 참조. 초기 분류 실패와 sandbox 준비 실패는 별도 JSON으로 보존했다. 당시 `hook_probe.py`의 readiness 연결은 변경하지 않았고 native hook 전체/모델 재실증은 하지 않았다. 누적 provider 입력/답변 50개/43개 유지.
- 이번 pane 참여: `binding.py`의 불변 결합과 전후 가입/pane 검사에 Claude PID registry·Codex 명시 `/status`·Antigravity 명령 자식 근거를 연결했다. 같은 cwd의 Claude/Codex 두 대화는 시작 시 ID를 지정하지 않았다. 제외/재가입까지 같은 프로세스를 보존하고 이후 실제 respawn/서버 재시작으로 오래된 초대의 native 조회 0개를 확인했다. native ID 변경은 합성 변조이며 실제 CLI 대화 전환은 미실증이다. Codex 초기 parser 실패는 별도 3개 JSON의 unverified로 보존했다. 최종 parser는 맨 아래 입력창과 명령 소비·동일 상태 카드 반환을 처리한다. `pane-participation-summary-current.json` 및 각 provider 근거를 따른다.
- 기존 provider 결과 유지: Codex 격리 5개/공유 daemon 3개 입력의 queue/clientId/초안/답변·타 대상 무변경, Claude 초기/확장 peer의 origin/PID/native UUID/parent/end_turn·idle/도구 없는 busy 순서를 유지한다. 공유 RPC는 fixture 밖의 조회/제출/보관과 식별 불가 승인 응답을 차단한다. 임의 사용자 pane/하위 session tree 참여는 미구현이다.
- 기존 Claude 결과 유지: hooks 적용 시점·권한/질문 waiting 분류·Read 실패·TUI/print API 오류·배경 완료/자동 후속 답변을 RESULTS에서 확인한다. 질문 peer는 queued_command 첨부로 현재 turn에 흡수돼 부적격이다. 정확한 true 승인 후 peer 흡수는 위 제한 판정을 따른다. cron 생성/삭제/Stop 경계는 위 결과를 따른다. cron 발화/복구·일반 도구/권한·일반 논리적 완료·상태 경합 보류/복구는 미실증이다.
- 기존 Antigravity 결과 유지: 다른 PC 1.5.x의 hook/자체 명령 자식이 제공한 로컬 연결을 메모리 bridge로 결합했고 idle·도구 없는 RUNNING의 native system message/답변·초안 보존/원문 제출을 확인했다. bootstrap은 자체 명령 1개만 native 승인했으며 영구 권한을 추가하지 않았다. 일반 401 탐색/계정 재로그인을 반복할 이유는 없다. 임의 pane 참여 UX·구조화 native dispatch ID/idempotency·결과 불명/재시작 복구·권한/질문/배경/실패 조합·모델 0회 로그인 판정은 남았다.
- 저장/계획 유지: modernc.org/sqlite의 CGo 비활성 합성 DB 5개 검사와 두 대상 cross compile, 세 provider의 고정 가상 계획 반환 근거를 유지한다. Codex는 정확한 code_mode_host 비활성 알림/구성/해시만 예상 제한으로 분류한다. 실제 저장 스키마·migration·등록/위임·공유/예약 실행은 후속 제품 단계다.
- 입력 집계는 확인 provider 입력 54개/종료 답변 47개다. 이전 native 통합 3개/3개에 이어 이번 Antigravity 진단 1개/1개를 추가했다. Claude/Codex pane 참여·Antigravity 가입 검사 자체·정리/회귀에는 모델 입력이 없다. `resume-input-ledger-current.json`에 각 범위와 추가 peer 0개·재전송 0개를 기록했다. 내부 HTTP 모델 요청 수는 측정하지 않았다. 기존 접수 불명 전송 1개는 제외한다.
- 이번 자동 검사는 실제 자체 pane 38개와 단위/회귀 51개(참여 14·Antigravity 34·popup 3)다. 최종 소스 해시·38개 예상 이유·정리/바이너리·입력 집계를 통합 JSON으로 대조했다. Python 9개의 3.9 문법·JSON 8개·로컬 문서 링크 275개·문서 ID 165개/참조·whitespace도 확인했다. 자세한 근거는 RESULTS에 기록했다. 이전 등록 실패 6개·대화 결합 9개·bootstrap IPC 13개·장애 8개·TUI 17개/race/vet/build·Claude 29개·cron/Ghostty·tmux/루트/store의 근거도 유지한다.
- 다음 작업. Phase 0·1은 2026-11-28에 닫았다. 사용자가 정하면 Phase 2를 Codex부터 시작한다(IC-11 순서). DESIGN 5.9절의 서비스별 관문을 그 시점의 CLI 버전으로 검증하고, 통과 전에는 기존 TUI 자동 전달을 꺼 둔다. M-13·M-15의 실제 Ghostty 확인은 Phase 8에서 한다. 자체 PTY의 tmux 드래그 복사·휠 결과는 위 실증 기록을 따른다.
- 미결: IC-13 private 배포(Phase 6)·서비스별 자동 전달 자격(Phase 2에서 재판정)·DC-46 구현(호출 키 설치, 탑별 초안 저장, 보류·허용 화면, 허용 목록, 검색·접기 저장. 정책은 2026-11-26·2026-11-28 확정). IC-03은 2026-11-28 조건부 확정, IC-15는 같은 날 Phase 0 판정으로 확정했다. 현재 합성 fixture와 일부 사용자 확인을 요구 44개·시나리오 25개·수동 검증 34개 전체 합격으로 표시하지 않는다.
