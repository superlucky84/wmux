# wmux

tmux 안에서 돌아가는 여러 AI 에이전트 CLI 세션(Codex CLI, Claude Code, Antigravity)을 한 곳에서 지휘하는 관제 도구입니다. 원래 CLI는 그대로 쓰고, 관제탑에서 세션 상태를 보고 지시를 보내고 답변을 넘기며, 필요하면 원래 pane으로 바로 이동합니다.

> 상태: `0.x` 사전 공개입니다. 첫 대체 판정(1.0)은 실제 사용 환경 확인 뒤에 합니다. 서비스별 지원 수준은 아래 표와 `wmux providers`로 확인하세요.

## 할 수 있는 일

- **관제탑 화면** (`wmux ui`): 왼쪽 세션 목록·중앙 상세 영역(`[답변] [대기열] [미리보기]`)·오른쪽 활동 로그로 구성된 헤어라인 워크스페이스. `Enter`로 바로 지시하고(`Shift+Enter`·`Alt+Enter`·`Ctrl+J` 줄바꿈), `!A 내용`·`!1 내용`(목록 번호)·`!! 내용`(현재 선택 세션)으로 직접 지시합니다.
- **관제탑·세션 목록** (`prefix + v` / `Ctrl+L`): 관제탑과 소속 세션의 상태(대기·작업 중·권한/질문 대기·`★ 새 응답`·작업 완료)와 마지막 응답 경과 시간(`방금`, `12분 전`)을 한눈에 보고 전환·이동·삭제합니다. 방금 끝난 미확인 세션은 `★ 새 응답`으로 강조되고 확인(선택·pane 이동·새 지시)하면 차분한 `● 대기`로 전환되며, 세션 목록에서 `n`으로 다음 미확인 세션에 바로 이동합니다. 관제 화면 밖에서 `prefix + v`를 누르면 마지막으로 열었던 관제탑으로 바로 복귀하며, 한글이 포함된 tmux 세션명에서도 정상 동작합니다.
- **원래 pane 1-step 이동**: 관제 화면에서 `Ctrl+O`(`/go`) 또는 세션 목록의 `Enter`/`g`를 누르면 팝업을 거치지 않고 선택한 세션의 원래 pane으로 바로 이동합니다. 원래 pane에서 돌아올 때는 `prefix + v` 뒤 `t`로 소속 관제탑을 바로 엽니다. 키를 누른 화면만 움직이고 같은 window를 보는 다른 화면은 그대로 둡니다.
- **다중 초대·관제탑 간 이동·별칭 변경·빠른 정리**: `Ctrl+N` 초대 화면에서 `Space`/`a`로 미참여 pane을 한 번에 초대할 수 있고, 다른 관제탑에 속한 pane도 `[다른 탑: …]` 표시를 보고 직접 선택하면 기존 탑에서 자동 제외·삭제 후 안전하게 옮겨옵니다. 세션 목록 `r` 또는 `/rename [기존] 새별칭`으로 이름을 바꿀 수 있으며, 활성 세션 제외 확인 창에서는 `Enter`/`y`로 제외와 동시에 목록에서 정리합니다(`e`는 제외만).
- **답변 중계와 완료 확인**: 한 세션의 답변을 골라 다른 세션에 추가 지시와 함께 넘기고, 응답이 끝난 작업을 그 답변으로 완료 확인합니다.
- **메인 에이전트**: 관제탑마다 고른 서비스·모델에 자연어로 맡기면 계획을 **제안**만 합니다. 사용자가 확인해야 등록됩니다.
- **공유(선택)**: 켜면 같은 관제탑의 에이전트가 `wmux peers`·`tell`·`inbox`로 서로의 상태를 보고 메시지를 주고받습니다. 왕복 한도와 일시정지로 멈출 수 있습니다.
- **서비스마다 다른 전달**: Codex는 `verified` 경로로 지시·규칙·자율 메시지를 전달하며, 초대 시 화면 흔적으로 자동 결합(모호할 때만 일회용 코드 폴백)합니다. Claude와 Antigravity는 `limited` 경로로 지금 보낸 지시와 대기열에서 `s`(지금 보내기)로 확인한 조건부 지시를 전달합니다. Antigravity는 `transcript.jsonl`로 상태·답변을 자동 관측하고, `wmux receive`가 대기 중이면 우선 전달하며 아닐 때는 가드된 tmux 붙여넣기로 전달합니다.
- **안전 장치**: 결과를 모르는 전달은 다시 보내지 않습니다. 재시작하면 자동화가 일시정지로 열립니다. 대상 pane이 바뀌면 보내지 않습니다. 사용자 tmux·CLI 설정 파일은 고치지 않습니다.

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

macOS와 tmux 3.4 이상이 필요합니다.

```sh
brew install superlucky84/tap/wmux
brew services start wmux     # 관제 데몬(launchd). 직접 띄우려면 wmux daemon run
wmux setup                   # tmux·CLI 버전과 로그인 확인 (설정은 바꾸지 않음)
wmux keys install            # tmux 목록 키 (prefix + v, 다른 키는 --key)
```

tmux를 이미 brew로 쓰고 있고 버전이 최신이 아니면 `brew install`이 tmux도 함께 올립니다. 지금 버전을 그대로 두려면 `brew install --ignore-dependencies superlucky84/tap/wmux`로 설치하세요(tmux 3.4 이상이면 됩니다).

업데이트는 `brew upgrade wmux` 뒤 `brew services restart wmux`입니다. DB는 바뀌기 전에 상태 폴더의 `backups/`에 복사됩니다.

## 빠르게 써 보기

1. tmux에서 `prefix`와 `v`를 차례로 눌러 목록을 엽니다. `n`을 누르고 관제탑 이름을 입력한 뒤 `Tab`/`↓`로 메인 에이전트(`없음`·`Claude`·`Codex`·`Antigravity`)와 모델을 고르고 `Enter`로 만듭니다.
2. 새 관제탑이 선택되면 `Enter`로 엽니다. 한 번 들어간 관제탑은 기억되므로 닫거나 다른 pane으로 이동했다가 `prefix + v`(또는 `wmux ui`)를 누르면 목록 팝업을 거치지 않고 마지막 관제탑으로 바로 복귀합니다. 다른 탑으로 바꾸거나 새 탑을 만들려면 관제 화면 안에서 `prefix + v` 또는 `Ctrl+L`을 누르세요.
3. 관제탑에서 지시를 보낼 에이전트는 `Ctrl+N`(또는 `/invite`)을 눌러 pane을 고르고(`Space`/`a`로 여러 pane 일괄 선택 가능) 별칭을 입력해 초대합니다. Codex는 이미 대화 중이면 화면 흔적으로 자동 결합되며, 미일치 시에만 `!wmux join --code …` 코드 화면이 표시됩니다(`c` 복사, `g` 복사 후 이동).
4. 입력창에 지시를 쓰고 `Enter`로 보냅니다(`Shift+Enter`·`Alt+Enter`·`Ctrl+J` 줄바꿈). 메인 에이전트가 있는 관제탑에서는 `!` 없이 자연어로 말하면 메인 에이전트에게(`"1번 끝나면 2번에서 처리해 줘"`처럼 목록 번호로도 지목 가능), `!별칭 내용`·`!1 내용`·`!! 내용`(선택 세션)은 해당 세션에 직접 전달됩니다.
5. 관제 화면의 모든 기능은 `Ctrl+K` 명령 팔레트나 `/go`·`/invite`·`/rename`·`/refresh`·`/list`·`/pause`·`/share` 슬래시 명령으로 바로 실행할 수 있습니다. 자주 쓰는 키는 한 번에 누릅니다(`Ctrl+O` 원래 pane 이동, `Ctrl+N` 초대, `Ctrl+L` 목록, `Esc` 세션 목록 1키 모드 전환 → `r` 이름 변경, `R` 상태 강제 갱신, `x` 제외/삭제). 관제 화면과 팝업의 모든 단축키는 한국어 자판 상태에서도 그대로 동작합니다.

도움말은 `/help` 또는 `Ctrl+K`에서 볼 수 있습니다(이전 `Ctrl+G` 조합과 `F1–F9`도 호환 유지). 기존 F12 바인딩이 있다면 업데이트 후에도 사용할 수 있고, `wmux keys install`을 실행하면 새 기본 키를 추가합니다.

셸에서 설정하거나 생성할 때 메인 서비스·모델을 고르려면 아래 명령을 사용하세요.

```sh
wmux tower create 로그인기능 --main-provider claude      # 관제탑 (메인은 선택)
wmux session candidates --tower <ID>                     # 이 tmux 서버의 pane 후보
wmux session invite --tower <ID> --pane %3 --alias A     # 관제에서 초대
#   또는 그 CLI 안에서: !wmux join --tower <ID> --alias A
wmux ui --tower <ID>                                     # 관제탑 화면
wmux send --tower <ID> --to A "테스트를 작성해 줘"        # 화면 없이 보내기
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
