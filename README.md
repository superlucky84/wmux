# wmux

tmux 안에서 돌아가는 여러 AI 에이전트 CLI 세션(Codex CLI, Claude Code, Antigravity)을 한 곳에서 지휘하는 관제 도구입니다. 원래 CLI는 그대로 쓰고, 관제탑에서 세션 상태를 보고 지시를 보내고 답변을 넘기며, 필요하면 원래 pane으로 바로 이동합니다.

> 상태: `0.x` 사전 공개입니다. 첫 대체 판정(1.0)은 실제 사용 환경 확인 뒤에 합니다. 서비스별 지원 수준은 아래 표와 `wmux providers`로 확인하세요.

## 할 수 있는 일

- **관제탑 화면** (`wmux ui`): 세션 목록과 상태, 기록, 최근 답변, 대기열, 미리보기. `!A 내용`으로 세션 A에 바로 지시하고, 지금·응답 후·완료 후 같은 시점을 고릅니다.
- **원래 pane으로 이동**: tmux 키(기본 `prefix + F12`)로 목록을 열고 Enter. 키를 누른 화면만 움직이고 같은 window를 보는 다른 화면은 그대로 둡니다.
- **답변 중계와 완료 확인**: 한 세션의 답변을 골라 다른 세션에 추가 지시와 함께 넘기고, 응답이 끝난 작업을 그 답변으로 완료 확인합니다.
- **메인 에이전트**: 관제탑마다 고른 서비스·모델에 자연어로 맡기면 계획을 **제안**만 합니다. 사용자가 확인해야 등록됩니다.
- **공유(선택)**: 켜면 같은 관제탑의 에이전트가 `wmux peers`·`tell`·`inbox`로 서로의 상태를 보고 메시지를 주고받습니다. 왕복 한도와 일시정지로 멈출 수 있습니다.
- **서비스마다 다른 전달**: Claude에는 조건부 지시를 자동으로 보내지 않습니다. 조건이 맞으면 알리고, 대기열에서 `s`(지금 보내기)로 확인하면 보냅니다. Antigravity에는 보낼 수 없어서, 관제탑이 내용을 복사하고 그 세션을 고른 목록을 열어 줍니다(`wmux goto`).
- **안전 장치**: 결과를 모르는 전달은 다시 보내지 않습니다. 재시작하면 자동화가 일시정지로 열립니다. 대상 pane이 바뀌면 보내지 않습니다. 사용자 tmux·CLI 설정 파일은 고치지 않습니다.

## 지원 수준

| 서비스 | 결합 | 기존 TUI로 전달 | 메인 에이전트 |
| --- | --- | --- | --- |
| Codex CLI 0.172 | 짝 맞추기 코드 | `verified`: 지시·규칙·에이전트 메시지 | `verified` |
| Claude Code 2.1.326 | PID 기록 | `limited`: 지금 보낸 지시, 확인한 조건부 지시 | `verified` |
| Antigravity 1.5.19 | pane만 | `unknown`: 보내지 않음(복사하고 이동) | `limited` |

`limited`·`unknown` 경로로는 조건부·자동 전달을 하지 않습니다. 근거와 버전은 [설계 5.10절](docs/DESIGN.md#510-phase-2-서비스별-관문-판정)에 있습니다.

## 설치

macOS와 tmux 3.4 이상이 필요합니다.

```sh
brew install superlucky84/tap/wmux
brew services start wmux     # 관제 데몬(launchd). 직접 띄우려면 wmux daemon run
wmux setup                   # tmux·CLI 버전과 로그인 확인 (설정은 바꾸지 않음)
wmux keys install            # tmux 목록 키 (prefix + F12, 다른 키는 --key)
```

tmux를 이미 brew로 쓰고 있고 버전이 최신이 아니면 `brew install`이 tmux도 함께 올립니다. 지금 버전을 그대로 두려면 `brew install --ignore-dependencies superlucky84/tap/wmux`로 설치하세요(tmux 3.4 이상이면 됩니다).

업데이트는 `brew upgrade wmux` 뒤 `brew services restart wmux`입니다. DB는 바뀌기 전에 상태 폴더의 `backups/`에 복사됩니다.

## 빠르게 써 보기

```sh
wmux tower create 로그인기능 --main-provider claude      # 관제탑 (메인은 선택)
wmux session candidates --tower <ID>                     # 이 tmux 서버의 pane 후보
wmux session invite --tower <ID> --pane %3 --alias A     # 관제에서 초대
#   또는 그 CLI 안에서: !wmux join --tower <ID> --alias A
wmux ui --tower <ID>                                     # 관제탑 화면
wmux send --tower <ID> --to A "테스트를 작성해 줘"        # 화면 없이 보내기
```

Codex는 `!` 명령이 공유 daemon에서 돌아 pane을 증명할 수 없어서, 초대가 주는 코드로 `!wmux join --code 코드`를 한 번 실행해 연결합니다. 전체 명령은 `wmux help`에 있습니다.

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
