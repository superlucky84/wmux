# wmux

> [English README](README.en.md) · **기존 CLI 위에 얹는 사람 승인 기반 멀티에이전트 인계·취합 관제탑**

tmux 안에서 돌아가는 여러 AI 에이전트 CLI 세션(Codex CLI, Claude Code, Antigravity)을 한 곳에서 지휘하는 관제 도구입니다. 원래 CLI는 그대로 쓰고, 관제탑에서 세션 상태를 보고 지시를 보내고 답변을 넘기며, 필요하면 원래 pane으로 바로 이동합니다.

> 상태: `0.x` 사전 공개입니다. 첫 대체 판정(1.0)은 실제 사용 환경 확인 뒤에 합니다. 서비스별 지원 수준은 아래 표와 `wmux providers`로 확인하세요.

## 이벤트 V2 문서 기반 팀 미리보기 (개발 브랜치)

Go와 tmux가 설치된 Mac에서 [event-v2-preview.command](scripts/event-v2-preview.command)를 더블클릭하세요. `Tab`으로 이동하고 `← →`로 Phase와 설계자 유형을 선택합니다. 맨 아래에서 Enter를 누르면 격리된 모의 팀이 열립니다. `F3`은 최근 설정을 불러옵니다. [자세한 조작법](docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md#v2-setup)을 참고하세요.

**자동 반복 체험**은 모의 팀을 연 뒤 `cycle`을 입력하고 선택한 Phase를 확인한 다음 `approve`를 입력합니다. 구현자 B와 리뷰어 C의 창에서 합계 함수 예시의 구현·반려·수정·재검토를 확인할 수 있습니다. `pass`로 사용자 테스트 통과를 기록하면 다음 Phase는 다시 승인을 기다립니다. [설계 질문과 재승인 시험](docs/autonomous-tower/MANUAL_TEST_CHECKLIST.md#v2-cycle)도 가능합니다.

수동 개입 체험은 별도 실행에서 모의 팀을 연 뒤 `run` → `4` → `work` → `2` → `timeline` 순서로 확인하세요. 각 입력 뒤 Enter를 누릅니다. `pause`로 멈추고 `resume`으로 새 요청을 시작하거나 `abort`로 중단할 수 있습니다. `restart`는 실험용 관제 프로세스만 다시 시작합니다.

모의 자동 반복 중 응답 대기가 끝나면 `report`로 프로젝트 밖에 인계 기록을 저장합니다. `handoff`로 설계자와 기록 전체를 확인한 뒤 `deliver`를 입력해야 해당 모의 창에 전달됩니다. 기록은 실험 종료 후에도 남습니다.

실제 문서는 읽기만 합니다. 외부 설계자도 실험용 일반 관제탑에서 생성한 모의 세션입니다. 운영 중인 세션이나 모델에 작업을 전송하지 않습니다.

## 이벤트 협업 관제탑 체험 (macOS)

소스에서 Go와 tmux가 설치된 Mac이라면 Finder에서 [event-preview.command](scripts/event-preview.command)를 더블클릭하세요. 별도 tmux 서버와 상태 폴더를 사용합니다. 일반 관제탑에서 `Ctrl+L` → `n` → `Ctrl+E` 두 번으로 **데모**를 고르고 이름을 입력한 뒤 Enter를 누르세요. 모델 호출 없이 임시 폴더에서 설계, Phase 승인, 자동 수정과 재검토를 체험할 수 있습니다.

`Ctrl+E` 한 번으로 실제 이벤트 협업을 선택합니다. 기본은 설계·구현과 리뷰를 나눈 2인 팀입니다. `Ctrl+T` 또는 `F3`으로 설계자·개발자·리뷰어 3인 팀으로 전환합니다. 리뷰어가 설계와 구현을 각각 검토하며 수정 요청은 해당 단계의 작성자에게 돌아갑니다. 새 3인 팀은 2인 전용 버전의 목록에 표시되지 않습니다. `wmux`와 `wmux-duo`를 함께 업데이트하세요.

**2인 교차 리뷰**는 실사용 생성 화면에서 `Ctrl+R`로 선택합니다. 다시 누르면 기본 2인 팀으로 돌아갑니다. A가 설계를 작성하고 B가 검토합니다. 사용자가 Phase와 대상 파일을 승인하면 B가 구현하고 A가 검토합니다. 반려하면 작성자가 수정하고 상대가 다시 검토합니다. 기존 `IMPLEMENT.md`를 선택하면 설계 검토를 건너뜁니다.

두 에이전트의 작업은 매번 별도 모델 호출로 실행합니다. 실행 중에는 설계와 현재 Phase의 최근 검토·수정 요청을 각 10건까지 함께 보냅니다. 검토 기록은 화면을 완전히 닫으면 사라집니다. 자동 수정 3회 후 다시 반려되면 작업이 중단됩니다. 새 작업을 시작하기 전까지 **마지막 반려 사유와 검토 기록 읽기**에서 마지막 의견 전문을 다시 볼 수 있습니다.

`Tab`으로 프로젝트 경로와 각 역할의 서비스·모델·추론 수준을 차례로 선택하고 `←` `→`로 바꿉니다. 여러 역할에 같은 서비스를 써도 됩니다. 모델은 Codex·Antigravity 목록 또는 Claude 별칭에서 선택하며 기본값을 두면 각 CLI가 결정합니다. `Enter`로 생성하면 역할별 세션이 시작되고 역할별 설정이 고정됩니다. Antigravity가 프로젝트 신뢰를 요청하면 해당 역할 창에서 확인한 뒤 관제탑에서 ‘연결 다시 확인’을 선택하세요. 승인한 파일은 전체 교체됩니다. 먼저 복사본을 쓰세요. `Ctrl+B` 다음 `D`로 화면만 분리하면 다시 실행해 이어갈 수 있습니다.

**추론 수준**은 에이전트마다 따로 지정합니다. 예를 들어 3인 팀에서 설계자 `xhigh`, 개발자 `medium`, 리뷰어 `low`를 선택할 수 있습니다. 교차 리뷰에서는 각 에이전트가 검토할 때도 자신의 설정을 유지합니다. 서비스나 모델을 변경하면 해당 역할의 추론 설정이 기본값으로 돌아갑니다. 기본값은 추론 옵션을 생략합니다. 화면의 요청값은 역할 창과 별도 과제 실행 양쪽에 전달합니다. 실제 지원 범위는 CLI 버전과 모델에 따라 달라지며, 추론 지정 팀은 저장 전 CLI 옵션을 검사합니다. 검사 실패 시 입력 화면에서 설정을 바꿀 수 있습니다. 구버전에서 추론 지정 팀을 열 수 없으므로 두 실행 파일을 함께 업데이트하세요.

구현 리뷰가 끝나면 직접 테스트하고 **테스트 통과 · 다음 Phase 선택** 또는 **테스트 반려 · 수정 요청**을 고르세요. 오류 전문은 **마지막 오류와 적용 내역 보기**에서 다시 볼 수 있습니다. 기본 tmux 설정에서 역할 창만 분리하려면 `Ctrl+B` → `Ctrl+B` → `d`를 누르세요.

연결이 끊긴 팀은 화면을 닫은 뒤 목록에서 `d`로 등록만 해제할 수 있습니다. 세션과 파일은 유지되며 목록에서 다시 연결할 수 없게 됩니다. 실행 중인 팀까지 종료하려면 협업 화면의 종료 메뉴를 사용하세요.

## 할 수 있는 일

- **관제탑 화면** (`wmux ui`): 왼쪽 세션 목록·가운데 활동 로그(메인 에이전트와의 대화)·오른쪽 상세(`[답변] [대기열] [미리보기]`)로 구성된 헤어라인 워크스페이스. 상세는 `Ctrl+D`(`/panel`)로 접고 펴며 기본은 접혀 있어 활동 로그가 넓게 쓰입니다. 세션 카드와 상세 헤더에는 역할 태그(`[role]`)·tmux 세션·프로젝트 경로와 함께 현재 git 브랜치/워크트리(`⎇ <브랜치>`, 워크트리는 `(wt)`)가 표시됩니다. 세션 목록은 `/sort`(또는 세션 목록 `s`, CLI `wmux tower sort`)로 **초대순·tmux 세션별·프로젝트별·최근 응답순·수동 순서(`K`/`J`)**로 정렬·묶기할 수 있으며, 화면 표시 순서에 맞춰 `!1`·`1~9`·메인 번호가 함께 유지됩니다. 최근 응답순(`/sort recent`)은 확인이 필요한 세션과 새 응답을 위에 두며, 순서가 바뀌어도 번호는 세션마다 그대로입니다. Claude·Codex·Antigravity는 각자의 색으로 표시되고, 입력창은 한 줄로 시작해 줄바꿈하면 늘어납니다. `Enter`로 바로 지시하고(`Shift+Enter`·`Alt+Enter`·`Ctrl+J` 줄바꿈), `!A 내용`·`!1 내용`(목록 번호)·`!1,2 내용`/`!A,B 내용`(다중 대상)·`!* 내용`(활성 전체 브로드캐스트)·`!! 내용`(현재 선택 세션)으로 직접 지시합니다. `!`·`/` 뒤 `Tab` 자동완성과 `↑`/`↓`(또는 `Ctrl+P`) 관제탑별 입력 히스토리를 지원합니다.
- **관제탑·세션 목록 & 주의 세션 점프** (`prefix + v` / `Ctrl+L` / `wmux jump --attention`): 관제탑과 소속 세션의 상태(대기·작업 중·권한/질문 대기·`★ 새 응답`·작업 완료)와 마지막 응답 경과 시간(`방금`, `12분 전`)을 한눈에 보고 전환·이동·삭제합니다. 방금 끝난 미확인 세션은 `★ 새 응답`으로 강조되고 확인(선택·pane 이동·새 지시)하면 차분한 `● 대기`로 전환되며, 세션 목록에서 `A`(또는 `/attention`)로 **권한 대기 → 질문 대기 → 오류 → 인계/주의 → 새 응답** 우선순위 1위 세션으로 바로 이동하고, `n`으로 다음 미확인 세션에 이동합니다. 셸이나 tmux 키에서는 `wmux jump --attention`으로 같은 우선순위 세션의 원래 pane으로 1-step 이동합니다. 관제 화면 밖에서 `prefix + v`를 누르면 마지막으로 열었던 관제탑으로 바로 복귀하며, 한글이 포함된 tmux 세션명에서도 정상 동작합니다.
- **tmux 상태바 위젯 (`wmux status --tmux`) · 마크다운 내보내기 (`/export`) · 워크플로우 프리셋 (`/run`)**: `wmux status --tmux`는 읽기 전용 1줄 요약(`wmux ◉2 ▲1 ★3`, 데몬 중지·활성 세션 없음 시 빈 출력)을 반환해 `~/.tmux.conf`의 `status-right`에 선택적으로 붙일 수 있고, `wmux status --json`으로 구조화된 요약을 조회합니다. 관제 화면의 `/export [reply|report|log] [파일]`이나 `wmux export --tower ID [--kind reply|report|log] [--to A] [--out 파일] [--copy]`로 선택한 답변·최종 보고·활동 로그를 PR 설명이나 노트용 마크다운으로 복사하거나 `0600` 파일로 저장합니다. 자주 쓰는 세션 세트와 역할 기반 다단계 인계 체인은 프리셋 JSON(`<상태폴더>/templates/*.json`, 프로젝트별 `.wmux/templates/*.json`, 내장 `impl-review-docs`·`impl-review`)으로 관리하며, TUI `/run [프리셋] [변수=값...]` 또는 `wmux template list|show|save|delete|run`으로 실행합니다(세션 실행 확인 및 기존 메인 제안 승인 단계를 그대로 거칩니다).
- **원래 pane 1-step 이동**: 관제 화면에서 `Ctrl+O`(`/go`) 또는 세션 목록의 `Enter`/`g`를 누르면 팝업을 거치지 않고 선택한 세션의 원래 pane으로 바로 이동합니다. 원래 pane에서 돌아올 때는 `prefix + v` 뒤 `t`로 소속 관제탑을 바로 엽니다. 키를 누른 화면만 움직이고 같은 window를 보는 다른 화면은 그대로 둡니다.
- **다중 초대·새 세션 실행·재개·재시작·빠른 정리**: `Ctrl+N` 초대 화면에서 `Space`/`a`로 미참여 pane을 한 번에 초대하거나 `n`(또는 `/launch`)으로 Claude·Codex·Antigravity 새 세션을 바로 실행할 수 있고, 다른 관제탑에 속한 pane도 `[다른 탑: …]` 표시를 보고 직접 선택하면 기존 탑에서 자동 제외·삭제 후 안전하게 옮겨옵니다. 제외·종료된 세션은 `/resume`(세션 목록 `u`)으로 원래 대화를 복구하고, 실행 중인 유휴 CLI는 `/restart`(세션 목록 `U`)로 확인 모달을 거쳐 안전하게 재시작합니다. 세션 목록 `r` 또는 `/rename [기존] 새별칭`으로 이름을 바꿀 수 있으며, 활성 세션 제외 확인 창에서는 `Enter`/`y`로 제외와 동시에 목록에서 정리합니다(`e`는 제외만).
- **답변 중계와 완료 확인**: 한 세션의 답변을 골라 다른 세션에 추가 지시와 함께 넘기고, 응답이 끝난 작업을 그 답변으로 완료 확인합니다.
- **메인 에이전트**: 관제탑마다 고른 서비스·모델에 자연어로 맡기면 계획을 **제안**만 합니다. 사용자가 확인해야 등록되며, 제안 창에서 `↑`/`↓`로 동작을 이동하고 `Space`로 개별 동작을 포함·제외하거나 `e`로 본문을 인라인 수정한 뒤 선택 승인할 수 있습니다(CLI `wmux proposal confirm --only 1,3`). 각 세션에 `/role [세션] 역할`(세션 목록 `e`·`wmux session role`)로 역할 태그(예: `backend`, `reviewer`, `docs`)를 달아 두면 세션 카드·`wmux peers`에 표시되고 메인 에이전트가 역할 기반 자연어를 정확히 해석합니다. 기본은 답변 원문 비노출이며, 필요하면 관제탑별로 `/main-read`(또는 `wmux main-read on --tower ID`)를 켜서 세션별 최신 답변(최대 2KB, 총 16KB 한도)을 메인이 직접 읽고 비교·요약하게 할 수 있습니다.
- **공유(선택) & MCP 서버 (`wmux mcp`)**: 켜면 같은 관제탑의 에이전트가 `wmux peers`·`tell`·`inbox`·`handoff`·`report`로 서로의 상태를 보고 메시지를 주고받습니다. `peers`·`inbox`·`tell`·`handoff`·`report` 모두 `--json` 구조화 출력(실패 시 `code`·`reason`·`pending_ids`·`suggested_action` 포함)을 지원하며, `tell`·`handoff`·`report`는 `--stdin`·`--body-file <경로>`로 여러 줄 마크다운·코드 블록을 셸 이스케이프 없이 전달할 수 있습니다. 셸 승인·이스케이프 마찰을 없애려면 `wmux mcp`(stdio MCP 서버: `wmux_peers`, `wmux_tell`, `wmux_handoff`, `wmux_report`, `wmux_inbox`, `wmux_receive` + 구조화 필드 `summary`/`files`/`verified`/`risks`)를 등록할 수 있습니다(`wmux mcp config`로 Claude·Codex·Antigravity 스니펫 출력). 왕복 한도와 일시정지로 멈출 수 있습니다.
- **서비스마다 다른 전달**: Codex는 `verified` 경로로 지시·규칙·자율 메시지를 전달하며, 초대 시 화면 흔적으로 자동 결합(모호할 때만 일회용 코드 폴백)합니다. Claude와 Antigravity는 `limited` 경로로 지금 보낸 지시와 대기열에서 `s`(지금 보내기)로 확인한 조건부 지시를 전달합니다. Antigravity는 `transcript.jsonl`로 상태·답변을 자동 관측하고, `wmux receive`가 대기 중이면 우선 전달하며 아닐 때는 가드된 tmux 붙여넣기로 전달합니다.
- **알림 설정 (`/notify` · `wmux notify`)**: 질문·권한·조건 확인 대기(`waiting`), 응답 종료(`response`), 최종 보고 도착(`report`), 오류(`error`), 전달 결과 불명(`unknown`) 알림을 관제탑 tmux 메시지(기본 켬)와 macOS/Linux 데스크톱 알림(기본 끔)으로 받습니다. 관제 화면의 `/notify`(또는 `Ctrl+K` 명령 팔레트)와 셸의 `wmux notify status|on|off|reset`으로 바로 켜고 끌 수 있으며, macOS 알림은 Homebrew가 함께 설치하는 wmux 알림 앱이 wmux 이름·아이콘으로 보냅니다(처음 한 번 `wmux notify test`로 알림을 허용). 알림에는 세션과 사건만 표시하고 답변·보고 원문은 포함하지 않습니다.
- **남은 한도 (`/usage` · `wmux usage`)**: Codex·Antigravity·Claude Code의 5시간·주간 한도가 얼마나 남았는지 관제 화면 머리줄에 보이고, 20% 미만이면 `⚠`로 강조합니다. `/usage`에서 초기화 시각까지 확인합니다. 모델을 호출하거나 로그인 정보를 읽지 않고 각 CLI가 알려 주는 값을 씁니다. 세션마다 계정이 다르면 계정별로 나눠 어느 세션의 한도인지 보여 줍니다. Codex는 설정이 필요 없고, Claude와 Antigravity(1.5.22 이상)의 세션별 값은 `/usage`에서 `c`(Claude)·`a`(Antigravity)를 눌러 켜고 끕니다. 바꿀 설정 파일을 먼저 보여 주고 `y`를 눌러야 바꾸며, 이미 쓰는 상태줄은 건드리지 않습니다.
- **토큰 한도 자동 릴레이 & 자동 승격 (`/relay` · `wmux relay`, opt-in)**: 관제탑에서 명시적으로 켜면 작업 중인 세션의 5시간·주간 남은 한도가 임계값(기본 5%) 이하로 떨어질 때 선제 정리 요청 후 다음 유휴 후보 세션(다른 계정·서비스 우선)으로 자동 인계하며, 유예 초과나 갑작스런 한도 소진(0% / rate-limit) 시에는 원래 지시·`git status/diff --stat`·마지막 답변 요약을 담은 긴급 인계 패키지로 이어 달립니다. 승인된 인계 체인에서 에이전트가 질문 대기(`?`) 없이 응답을 끝내고 유휴 상태가 지속되면 자동으로 다음 단계로 승격하는 `auto_promote`, 후보 부재 시 새 세션을 띄우는 `auto_launch`, 폭주를 막는 회로 차단기(최대 릴레이 횟수·시간·연속 실패)와 중복 방지 멱등성을 함께 제공합니다([설계 문서](docs/auto-relay/DESIGN.md)).
- **안전 장치**: 결과를 모르는 전달은 다시 보내지 않습니다. 재시작하면 자동화가 일시정지로 열립니다. 대상 pane이 바뀌면 보내지 않습니다. 기본적으로 사용자 tmux·CLI 설정 파일은 고치지 않습니다.

## 작업 인계

관제탑에서 `/share`로 공유를 켜고 자동화를 실행한 상태에서 메인에게 “A가 구현을 마치면 B에게 검토를 맡기고, B가 검토한 뒤 C가 문서화하도록 순서대로 인계해 줘”라고 요청합니다. 제안에 A의 지시 아래 B와 C가 **인계**로 표시되는지 확인하고 승인하세요. 첫 지시만 등록됩니다.

- A와 B는 받은 지시에 적힌 `wmux handoff --for 지시ID '결과와 다음 담당자가 알아야 할 사항'`을 각자 자기 셸에서 실행합니다. 여러 줄 요약이나 코드 블록은 `--stdin`(heredoc) 또는 `--body-file 파일`로 넘길 수 있고, `--json`을 붙이면 구조화된 결과·복구 힌트(`pending_ids`, `suggested_action`)를 받습니다. 다음 담당자는 지정된 작업과 직전 담당자의 요약을 받습니다.
- 마지막 담당자 C는 `wmux report --for 지시ID '최종 결과'`(또는 `--stdin` / `--body-file`)로 관제탑에 보고합니다. 메인 모델에는 보고 원문을 보내지 않습니다.
- 별도 계획 없이 직접 인계하려면 참여한 에이전트가 `wmux handoff B '구현 완료. 변경 사항을 검토해 줘'`(또는 `--stdin` / `--body-file`)를 실행합니다. 별칭으로 보내면 매번 새 지시가 생깁니다.

승인한 인계 경로의 단계는 세 서비스 모두 자동으로 전달됩니다. “1번 작업 끝나면 2번에게 리뷰해 줘”처럼 이미 작업 중인 세션에 이어 붙이면, 관제탑이 완료 시점을 추측하지 않고 작업 중인 1번에게 인계 지시를 바로 넘깁니다. 1번의 CLI가 그 지시를 보관했다가 지금 작업을 마친 뒤 처리하고, 1번이 직접 2번에게 넘깁니다. 대기열에는 그동안 “작업 후 처리 대기”로 보이며, 질문·권한 대기 중에는 보내지 않습니다. 승인 없이 에이전트가 별칭으로 직접 보낸 인계는 Claude·Antigravity에서 여전히 `wmux inbox`로 받습니다. 셸 명령 실행에는 서비스별 승인이 필요할 수 있습니다. 담당자가 응답을 마치고 유휴 상태로 돌아왔는데 인계·보고를 빠뜨리면 세션 카드에 `⚠ 인계 누락? → 다음 담당` 또는 `⚠ 보고 누락?`과 주의 표시가 뜨며, 관제탑 대기열(`2`)에서 대기 주체(사용자 확인 필요 / 에이전트 대기)를 한 줄로 확인하고 `h`로 재요청하거나 `p`로 그 세션의 마지막 답변을 인계·보고로 승격할 수 있습니다. `p`는 보낼 곳과 답변 미리보기를 먼저 보여 주고 `Enter`로 확정합니다. 담당자가 "진행할까요?"처럼 사용자에게 묻고 멈췄다면 누락 경고 대신 `? 응답 대기`로 보이니, 원래 pane에서 답해 주면 이어서 진행합니다. 묻는 답변을 `p`로 보고 처리했더라도 담당자가 나중에 낸 진짜 보고가 한 번 그 자리를 대신합니다([인계·보고 대기 표시](docs/handoff-wait/DESIGN.md)). 메인 에이전트도 답변 원문을 넘기지 않는 읽기 전용 관제탑 스냅샷(활성 경고·대기 사유·인계 누락 ID)으로 막힌 상태를 바로 진단합니다. 전체 보고는 `wmux queue --tower ID`에서도 읽을 수 있습니다. 작업 완료 확인(`y`)과 인계는 독립적으로 동작합니다. 공유를 끄면 미전달 자율 메시지는 취소됩니다.

## 이전 작업 확인과 답변 취합

- **완료 후 지시가 계속 대기할 때** 대상 세션의 대기열(`2`)에서 순번(`#1`, `#2`)·정렬 기준(`대상별 순번(#)순 · 동률은 등록 시각, ID순`)·등록 시각·기준 작업과 사유를 확인합니다. `o`로 해당 작업의 답변을 열고 `y`로 완료를 확정하면 같은 작업에 걸린 모든 완료 후 지시가 조건을 충족합니다. 선택한 지시만 최신 작업으로 옮기려면 `b`로 두 작업을 비교한 뒤 Enter를 누릅니다. 이미 완료된 작업으로 옮기면 그 작업에서 확정한 답변이 붙습니다.
- **유휴 자동 완료 (opt-in)**: 매번 `y`를 누르기 번거로운 관제탑에서는 `/auto-complete on [초]`(또는 `wmux automation auto-complete on --after 30 --tower ID`, 기본 꺼짐)을 켤 수 있습니다. 켠 이후 새로 캡처된 답변에서 중단 없는 유휴 상태가 지정 시간(기본 30초, 5~3600초) 지속되면 `자동 완료(추정)`으로 완료 처리해 `after_completion` 규칙을 깨웁니다(기존 대기 작업은 소급하지 않으며, 일시정지·새 입력·권한/질문 대기·재시작 시에는 보류하고 `★ 새 응답` 읽음 표시도 유지합니다).
- **여러 답변이 이미 나왔을 때** 메인에게 “1·2·3번의 마지막 답변을 첨부해 4번에 정리를 맡겨 줘”라고 요청합니다. 제안에서 대상과 첨부 순서, 시각, 미리보기를 확인합니다. 승인 전에 답변이 바뀌면 다시 제안받습니다. 승인 후에는 지정한 답변만 한 번에 전달합니다. 일부만 저장된 답변과 합계 64 KiB를 넘는 지시는 등록되지 않습니다. 첨부는 인계 없는 즉시 지시에 사용할 수 있습니다.

## 지원 수준

| 서비스 | 결합 | 관측 | 기존 TUI로 전달 | 메인 에이전트 |
| --- | --- | --- | --- | --- |
| Codex CLI 0.172 | 화면 흔적 자동 매칭 (미일치 시 짝 맞추기 코드) | `verified` | `verified`: 지시·규칙·에이전트 메시지 | `verified` |
| Claude Code 2.1.326 | PID 기록 | `verified` | `limited`: 지금 보낸 지시, 확인한 조건부 지시 | `verified` |
| Antigravity 1.5.20 | 화면 흔적 자동 매칭 · `wmux receive` 대화 ID | `limited` (`transcript.jsonl`) | `limited`: `wmux receive` 우선 · 가드된 tmux 붙여넣기 (지금 보낸 지시·확인한 조건부 지시) | `limited` |

`wmux providers`의 `submit`은 관제탑이 원래 CLI로 전달하는 기능 수준입니다. [서비스별 검증 결과](docs/DESIGN.md#510-phase-2-서비스별-관문-판정)

### Antigravity 세션 사용 팁

- **기본 사용 (`wmux receive` 없이)**: 이미 대화 중인 Antigravity pane을 초대하면 wmux가 로컬 `transcript.jsonl`과 화면 흔적을 대조해 대화를 자동 결합합니다. 관제탑에서 `!별칭 내용`을 보내면 pane 프로세스·유휴 상태를 확인한 뒤 안전하게 전달되고, 응답이 끝나면 관제탑 `[답변]` 탭과 활동 로그에 답변이 기록되어 다른 세션으로 중계(`m`)할 수 있습니다.
- **수신 명령 병행 (`wmux receive`)**: Antigravity 대화창에서 **“셸에서 `wmux receive --wait 10m`를 실행하고, 도착한 관제 지시를 처리해 줘”**라고 열어 두면, wmux가 붙여넣기 대신 `wmux receive` 경로로 우선 전달합니다. 대화를 새로 바꿨다면 해당 세션을 제외하고 다시 초대하세요.

## 설치

macOS 또는 Linux와 tmux 3.4 이상이 필요합니다. (`WMUX_LANG=en`으로 영문 CLI 출력을 사용할 수 있습니다.)

```sh
# macOS (Homebrew + launchd)
brew install superlucky84/tap/wmux
brew services start wmux     # 관제 데몬(launchd). 실행 중이면 재부팅 후에도 빈 prefix + v 자동 복구
wmux setup                   # (선택) tmux·CLI 버전·로그인과 Codex·Claude 인계 규칙 확인 (읽기 전용)
wmux setup --apply-codex-rules   # (선택) 누락된 Codex allow 규칙을 ~/.codex/rules/wmux.rules에 자동 추가
wmux setup --apply-claude-statusline --apply-antigravity-statusline   # (선택) 상태줄을 등록해 세션별 남은 한도 받기 (관제 화면 /usage의 c·a와 같음 · 끄기: --remove-…)
wmux keys install            # (선택) 즉시 등록·다른 키(--key)·~/.tmux.conf 영구 추가(--persist)
wmux mcp config              # (선택) Claude·Codex·Antigravity용 stdio MCP 서버 등록 스니펫 출력

# Linux (systemd --user)
wmux daemon service install --enable   # ~/.config/systemd/user/wmux.service 생성 및 시작 (print/remove 지원)
```

`brew services start wmux`로 데몬이 실행 중이면, 사용자가 `wmux keys remove`로 명시 해제하지 않은 한 새 tmux 서버(재부팅 포함)에서 `prefix + v`가 비어 있고 `~/.tmux.conf`와 충돌이 없을 때 자동으로 키를 등록합니다(`wmux ui` 실행 시에도 즉시 보강). `~/.tmux.conf`에 영구 등록하고 싶다면 `wmux keys install --persist`를 실행하세요(`wmux keys remove` 시 자동 복구 해제와 함께 해당 줄도 정리합니다).

Codex 세션이 승인 없이 인계·보고하려면 `wmux setup --apply-codex-rules`를 한 번 실행하거나 `wmux setup`이 안내하는 두 줄을 `~/.codex/rules/wmux.rules`에 넣으세요. Codex 샌드박스가 wmux 데몬 소켓을 막아, 규칙이 없으면 인계할 때마다 Codex가 승인을 묻습니다(관제 화면에는 "권한 대기"로 보입니다). Claude Code 역시 `wmux setup`이 `~/.claude/settings.json`(`settings.local.json` 포함)을 읽기 전용으로 점검해 `permissions.allow`에 넣을 `Bash(wmux handoff:*)`·`Bash(wmux report:*)` 스니펫을 안내합니다.

tmux를 이미 brew로 쓰고 있고 버전이 최신이 아니면 `brew install`이 tmux도 함께 올립니다. 지금 버전을 그대로 두려면 `brew install --ignore-dependencies superlucky84/tap/wmux`로 설치하세요(tmux 3.4 이상이면 됩니다).

업데이트는 `brew upgrade wmux` 뒤 `brew services restart wmux`입니다. DB는 바뀌기 전에 상태 폴더의 `backups/`에 복사됩니다.

## 빠르게 써 보기

1. 처음 실행하면 데몬이 `기본` 관제탑(공유 끔)을 만들어 두므로 `wmux ui`로 바로 열 수 있습니다. 메인 에이전트가 없는 관제탑에는 `⚠ 메인 없음`이 보이며, `/main`으로 서비스와 모델을 고르면 자연어로 시킬 수 있습니다. 관제탑을 더 만들려면 tmux에서 `prefix`와 `v`를 차례로 눌러 목록을 엽니다. `n`을 누르고 관제탑 이름을 입력한 뒤 `Tab`/`↓`로 메인 에이전트(`없음`·`Claude`·`Codex`·`Antigravity`)와 모델을 고르고 `Enter`로 만듭니다.
2. 새 관제탑이 선택되면 `Enter`로 엽니다. 한 번 들어간 관제탑은 기억되므로 닫거나 다른 pane으로 이동했다가 `prefix + v`(또는 `wmux ui`)를 누르면 목록 팝업을 거치지 않고 마지막 관제탑으로 바로 복귀합니다. 다른 탑으로 바꾸거나 새 탑을 만들려면 관제 화면 안에서 `prefix + v` 또는 `Ctrl+L`을 누르세요.
3. 관제 화면을 열어 둔 채 tmux에서 에이전트를 새로 띄우면 상단에 `◆ 새 에이전트 N개 · Ctrl+N 추가`가 뜹니다. `Ctrl+N`을 누르면 새 에이전트들이 미리 선택된 채 열리고 `Enter` 한 번으로 모두 초대됩니다(자동 가입은 하지 않으며, 한 번 본 에이전트는 다시 묻지 않습니다). 그 밖의 에이전트는 `Ctrl+N`(또는 `/invite`)을 눌러 pane을 고르고(`Space`/`a`로 여러 pane 일괄 선택 가능) 별칭을 입력해 초대합니다. 아직 실행 중인 pane이 없다면 초대 화면에서 `n`을 누르거나 `/launch`로 서비스(Claude·Codex·Antigravity)·프로젝트 경로·별칭·배치(새 창/분할)를 골라 바로 실행할 수 있습니다. Codex는 이미 대화 중이면 화면 흔적으로 자동 결합되며, 미일치 시에만 `!wmux join --code …` 코드 화면이 표시됩니다(`c` 복사, `g` 복사 후 이동).
4. 입력창에 지시를 쓰고 `Enter`로 보냅니다(`Shift+Enter`·`Alt+Enter`·`Ctrl+J` 줄바꿈). 메인 에이전트가 있는 관제탑에서는 `!` 없이 자연어로 말하면 메인 에이전트에게(`"1번 끝나면 2번에서 처리해 줘"`처럼 목록 번호로도 지목 가능), `!별칭 내용`·`!1 내용`·`!1,2 내용`(다중)·`!* 내용`(활성 전체 브로드캐스트)·`!! 내용`(선택 세션)은 해당 세션에 직접 전달됩니다. 헤더 2행에서 실제 전송 대상을 실시간 확인하고, `!`·`/` 뒤 `Tab`으로 별칭·명령을 자동완성하거나 `↑`/`↓`(`Ctrl+P`)로 직전 지시를 불러와 수정해 재전송할 수 있습니다.
5. 관제 화면의 모든 기능은 `Ctrl+K` 명령 팔레트나 `/go`·`/attention`·`/export`·`/run`·`/invite`·`/launch`·`/resume`·`/restart`·`/rename`·`/role`·`/sort`·`/refresh`·`/list`·`/pause`·`/share`·`/main`·`/main-read`·`/auto-complete`·`/relay`·`/notify`·`/usage` 슬래시 명령으로 바로 실행할 수 있습니다. 자주 쓰는 키는 한 번에 누릅니다(`Ctrl+O` 원래 pane 이동, `Ctrl+N` 초대, `Ctrl+L` 목록, `Esc` 세션 목록 1키 모드 전환 → `A` 주의 세션 우선 이동, `n` 다음 새 응답, `s` 정렬 전환, `K`/`J` 수동 순서 이동, `l` 새 세션 실행, `u` 대화 재개, `U` CLI 재시작, `r` 이름 변경, `e` 역할 설정, `R` 상태 강제 갱신과 종료된 세션 일괄 정리(`y`로 확인), `x` 제외/삭제). 관제 화면과 팝업의 모든 단축키는 한국어 자판 상태에서도 그대로 동작합니다.

도움말은 `/help` 또는 `Ctrl+K`에서 볼 수 있습니다(이전 `Ctrl+G` 조합과 `F1–F9`도 호환 유지). 기존 F12 바인딩이 있다면 업데이트 후에도 사용할 수 있고, `wmux keys install`을 실행하면 새 기본 키를 추가합니다.

tmux 상태바에 wmux 요약을 선택적으로 띄우려면 `~/.tmux.conf`에 아래처럼 추가하세요(wmux는 `~/.tmux.conf`를 자동으로 수정하지 않습니다).

```tmux
set -g status-right "#(wmux status --tmux) %H:%M"
```

셸에서 설정하거나 생성할 때 메인 서비스·모델을 고르려면 아래 명령을 사용하세요.

```sh
wmux tower create 로그인기능 --main-provider claude      # 관제탑 (메인은 선택)
wmux tower main claude --model opus --tower <ID>         # 메인 없는 관제탑의 메인 고르기
wmux session candidates --tower <ID>                     # 이 tmux 서버의 pane 후보
wmux session invite --tower <ID> --pane %3 --alias A     # 관제에서 초대
#   또는 그 CLI 안에서: !wmux join --tower <ID> --alias A
wmux ui --tower <ID>                                     # 관제탑 화면
wmux send --tower <ID> --to A "테스트를 작성해 줘"        # 화면 없이 보내기
wmux status --tmux                                       # tmux status-right용 1줄 요약
wmux jump --attention                                    # 주의·새 응답 우선순위 1위 pane으로 1-step 이동
wmux export --tower <ID> --kind reply --to A --out a.md  # 답변·보고·로그 마크다운 내보내기
wmux template list                                       # 워크플로우·세션 세트 프리셋 목록
wmux template run impl-review-docs --tower <ID> --var topic="로그인 개선"  # 인계 체인 제안 생성
```

Codex는 초대가 주는 코드로 `!wmux join --code 코드`를 해당 CLI에서 한 번 실행해 대화를 연결합니다. 여러 Codex를 한꺼번에 초대했을 때 연결 목록에서 `g`(복사 후 pane 바로 이동)를 눌러도 목록은 닫히지 않고 다음 미복사 항목으로 이동하며, 연결이 끝난 세션은 자동으로 사라집니다. 연결 목록을 닫았더라도 연결 대기 중인 Codex 세션을 선택하면 관제탑 상세 패널에 코드가 계속 표시되며(`c` 복사, `g`/`Enter` 자동 복사 후 이동), 15분이 지났으면 같은 pane과 별칭으로 다시 초대해 코드를 재발급받으세요. 연결이 끝나기 전에 등록한 지시는 대기열에 표시됩니다. 전체 명령은 `wmux help`에 있습니다.

> **Codex에서 대화를 바꾸면 다시 참여하세요.** 참여한 pane에서 `/new`나 `/resume`으로 다른 대화를 열면, wmux는 보내기 직전에 화면에서 참여한 대화가 보이지 않는 것을 확인하고 보내지 않습니다(`wmux queue`와 관제탑 대기열에 이유가 나옵니다). `wmux session exclude` 뒤 다시 초대하세요. (Claude Code의 `/clear`도 wmux가 알아채고 보내지 않습니다.)

## 제거

```sh
wmux keys remove
brew services stop wmux
brew uninstall wmux
```

상태 폴더(`~/Library/Application Support/wmux`: 관제탑·세션·기록·초안)는 지우지 않습니다. 원래 AI 세션과 대화도 건드리지 않습니다.

## 개발

Go 1.26 이상.

```sh
go test -race ./...
make test vet
scripts/release.sh 0.1.0     # 배포물과 formula를 dist/에 (공개는 v* 태그의 Release 워크플로, docs/RELEASING.md)
```

설계와 진행 기록은 [docs/](docs/)에 있습니다: [요구사항](docs/REQUIREMENTS.md), [설계](docs/DESIGN.md), [구현 계획](docs/IMPLEMENT.md), [수동 검증](docs/MANUAL_TEST_CHECKLIST.md), [실증 도구](docs/PROBES.md).

## 라이선스

MIT
