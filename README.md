# wmux

tmux 안에서 돌아가는 여러 AI 에이전트 CLI 세션(Codex CLI, Claude Code, Antigravity)을 한 곳에서 지휘하는 관제 도구입니다. 원래 CLI는 그대로 쓰고, 관제탑에서 세션 상태를 보고 지시를 보내고 답변을 넘기며, 필요하면 원래 pane으로 바로 이동합니다.

> 상태: `0.x` 사전 공개입니다. 첫 대체 판정(1.0)은 실제 사용 환경 확인 뒤에 합니다. 서비스별 지원 수준은 아래 표와 `wmux providers`로 확인하세요.

## 할 수 있는 일

- **관제탑 화면** (`wmux ui`): 세션 목록·타임라인(보낸 지시와 답변 미리보기)·상세 탭(`[답변] [대기열] [미리보기]`). `Enter`로 바로 지시하고(`Shift+Enter`·`Alt+Enter`·`Ctrl+J` 줄바꿈), `!A 내용`으로 세션 A에 직접 지시합니다.
- **실행 중인 에이전트**는 `Ctrl+L`(`/list`)이나 tmux 팝업에서 찾을 수 있습니다. 현재 tmux 서버의 모든 세션에서 실행 중인 Claude·Codex·Antigravity가 보입니다. 관제 세션에는 작업 중·대기·응답 완료·작업 완료 등을 표시합니다. 상태를 확인할 수 있는 미참여 Claude에는 작업 중이나 대기 상태를 표시합니다. `u`로 첫 미참여 에이전트를 고르고 `Enter`로 초대 없이 원래 pane으로 이동합니다. `r`로 목록을 갱신합니다.
- **원래 pane 1-step 이동**: 관제 화면에서 `Ctrl+O`(`/go`) 또는 세션 목록의 `Enter`/`g`를 누르면 팝업을 거치지 않고 선택한 세션의 원래 pane으로 바로 이동합니다. 원래 pane에서 돌아올 때는 `prefix + v` 뒤 `t`로 소속 관제탑을 바로 엽니다. 키를 누른 화면만 움직이고 같은 window를 보는 다른 화면은 그대로 둡니다.
- **답변 중계와 완료 확인**: 한 세션의 답변을 골라 다른 세션에 추가 지시와 함께 넘기고, 응답이 끝난 작업을 그 답변으로 완료 확인합니다.
- **메인 에이전트**: 관제탑마다 고른 서비스·모델에 자연어로 맡기면 계획을 **제안**만 합니다. 사용자가 확인해야 등록됩니다.
- **공유(선택)**: 켜면 같은 관제탑의 에이전트가 `wmux peers`·`tell`·`inbox`로 서로의 상태를 보고 메시지를 주고받습니다. 왕복 한도와 일시정지로 멈출 수 있습니다.
- **서비스마다 다른 전달**: Claude에는 조건부 지시를 자동으로 보내지 않습니다. 조건이 맞으면 알리고, 대기열에서 `s`(지금 보내기)로 확인하면 보냅니다. Antigravity는 대화에서 `wmux receive`를 실행해 관제 지시를 받을 수 있습니다. 수신을 켜기 전에는 복사하고 이동할 수 있습니다.
- **안전 장치**: 결과를 모르는 전달은 다시 보내지 않습니다. 재시작하면 자동화가 일시정지로 열립니다. 대상 pane이 바뀌면 보내지 않습니다. 사용자 tmux·CLI 설정 파일은 고치지 않습니다.

## 지원 수준

| 서비스 | 결합 | 기존 TUI로 전달 | 메인 에이전트 |
| --- | --- | --- | --- |
| Codex CLI 0.172 | 짝 맞추기 코드 | `verified`: 지시·규칙·에이전트 메시지 | `verified` |
| Claude Code 2.1.326 | PID 기록 | `limited`: 지금 보낸 지시, 확인한 조건부 지시 | `verified` |
| Antigravity 1.5.20 | 초대된 pane과 수신 명령의 대화 ID | `wmux receive`로 직접 지시·답변 중계·조건부 지시 수신 | `limited` |

`wmux providers`의 `submit`은 관제탑이 원래 CLI로 직접 전송하는 기능입니다. Antigravity의 `wmux receive`는 대화 안에서 에이전트가 지시를 가져옵니다. [서비스별 검증 결과](docs/DESIGN.md#510-phase-2-서비스별-관문-판정)

### Antigravity를 2번으로 초대했을 때

1. Antigravity 대화창에 **“셸에서 `wmux receive --wait 10m`를 실행하고, 도착한 관제 지시를 처리해 줘”**라고 입력합니다. Antigravity가 명령 실행 권한을 요청하면 확인합니다.
2. 관제탑에서 `!2 변경 사항을 검토해 줘`를 보냅니다. 1번 답변을 넘길 때는 답변 탭에서 `m`으로 2번을 고르고 추가 지시를 적습니다. 예약된 지시도 조건이 충족되면 같은 경로로 전달됩니다.
3. `wmux receive` 한 번에 한 건을 받습니다. 기본 대기 시간은 5분입니다. 처음 수신을 켠 뒤 명령이 끝나도 새 지시는 대기열에 남아 같은 대화에서 다음번에 명령을 실행할 때 전달됩니다. 대화를 바꾸면 해당 pane을 제외하고 새 대화로 다시 초대합니다.

관제탑의 접수 표시는 지시가 Antigravity의 명령 출력으로 전달됐다는 뜻입니다. 처리 결과는 원래 Antigravity 창에서 확인합니다.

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
3. 관제탑에서 지시를 보낼 에이전트는 `Ctrl+N`(또는 `/invite`)을 눌러 pane을 고르고 별칭(`Tab`으로 추천 별칭 자동입력)을 입력해 초대합니다. Codex는 코드 화면에서 `c` 복사 또는 `g` 복사 후 바로 이동으로 `!wmux join --code …`를 해당 CLI에서 실행합니다.
4. 입력창에 지시를 쓰고 `Enter`로 보냅니다(`Shift+Enter`·`Alt+Enter`·`Ctrl+J` 줄바꿈). 메인 에이전트가 있는 관제탑에서는 `!` 없이 자연어로 말하면 메인 에이전트에게, `!별칭 내용`은 해당 세션에 직접 전달됩니다.
5. 관제 화면의 모든 기능은 `Ctrl+K` 명령 팔레트나 `/go`·`/invite`·`/list`·`/pause`·`/share` 슬래시 명령으로 바로 실행할 수 있습니다. 자주 쓰는 키는 한 번에 누릅니다(`Ctrl+O` 원래 pane 이동, `Ctrl+N` 초대, `Ctrl+L` 목록, `Esc` 세션 목록 1키 모드 전환). 관제 화면과 팝업의 모든 단축키는 한국어 자판 상태에서도 그대로 동작합니다.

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

Codex는 초대가 주는 코드로 `!wmux join --code 코드`를 해당 CLI에서 한 번 실행해 대화를 연결합니다. 코드 화면을 닫았거나 15분이 지났으면 같은 pane과 별칭으로 `wmux session invite`를 다시 실행해 코드를 발급받으세요. 연결이 끝나기 전에 등록한 지시는 대기열에 표시됩니다. 전체 명령은 `wmux help`에 있습니다.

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
