# 알림 설정 노출 및 최종 보고 알림 설계 (이슈 #4)

- 기준 요구사항: [REQUIREMENTS.md](REQUIREMENTS.md) (`RQ-52`)
- 상위 기준 문서: [전체 설계 11.2절](../DESIGN.md#112-phase-3-화면-계약) (DC-37)

## 결정 체크리스트

- [x] **DC-59. 최종 보고 알림 사건 분류 및 CLI 실행 경로**
  - **사건 이름**: `handoff.reported`는 기존 `response`에 합치지 않고 독립 사건 키 `"report"`로 분리한다. 이유: 일반 턴 응답 종료(`response`)는 잦아 끄고 싶더라도 인계 체인 최종 보고 도착(`report`)은 따로 켜 둘 수 있어야 한다. 기본값(`DefaultNotifySettings`)에는 5종(`waiting`, `response`, `report`, `error`, `unknown`)을 모두 포함한다.
  - **CLI 저장 경로**: `wmux notify`는 데몬 실행 여부와 무관하게 `internal/store`의 원자적 `SaveNotifySettings`로 `settings.json`(0600)을 직접 갱신한다. 이유: 데몬(`notifyNew`)이 매 이벤트 배치마다 `settings.json`을 읽으므로 실행 중 데몬에도 즉시 반영되며, 데몬 기동 전 초기 설정도 가능하다. TUI는 기존 아키텍처 원칙(화면이 상태 파일을 직접 쓰지 않음)에 따라 데몬 RPC(`notify.get`, `notify.set`)를 경유한다.
  - **기존 `settings.json` 호환**: `settings.json`의 `notifications` 외 최상위 키는 `map[string]json.RawMessage`로 읽어 보존한다. `events`가 빈 배열이면 JSON에 `null` 대신 `[]`로 직렬화하고, 저장 시 정규 순서(`waiting`, `response`, `report`, `error`, `unknown`)로 중복 제거·정렬한다.

## 아키텍처 및 계약

### 1. 공유 저장 계약 (`internal/store/settings.go`)

```go
var NotifyEventKinds = []string{"waiting", "response", "report", "error", "unknown"}

type NotifySettings struct {
    Enabled bool     `json:"enabled"`
    Tmux    bool     `json:"tmux"`
    MacOS   bool     `json:"macos"`
    Events  []string `json:"events"`
}
```

- `DefaultNotifySettings()`: `Enabled: true, Tmux: true, MacOS: false, Events: ["waiting", "response", "report", "error", "unknown"]`.
- `NormalizeNotifySettings(s)`: 소문자/공백 정리, 알 수 없는 사건명 거절, 중복 제거 및 정규 순서 정렬.
- `ApplyNotifyToggle(s, on, targets)`:
  - `targets`가 비면 마스터 `Enabled = on`.
  - `tmux` / `macos`는 해당 채널 토글, `all`은 5개 사건 전체 켜기/끄기, 개별 사건 키는 해당 사건 추가/제거.
- `LoadNotifySettings(home)` / `SaveNotifySettings(home, s)`: `ReadPrivateJSON`·`WritePrivateJSON` 사용(0600, 임시 파일 + `Sync` + `Rename`), 미지정 최상위 키 보존.

### 2. 데몬 알림 및 RPC (`internal/daemon/notify.go`, `handler.go`, `daemon.go`)

- `daemon.NotifySettings`는 `store.NotifySettings`의 타입 별칭으로 유지해 기존 호출부 호환성을 보존한다.
- `Daemon.notice()`에 `handoff.reported` 분기 추가:
  - `d.svc.InstructionSession(ctx, e.Subject)`로 보고 세션 별칭 조회.
  - `Kind = "report"`, `Text = alias(session) + " 최종 보고 도착 · 관제탑 대기열에서 확인해 주세요"` (원문 비노출).
  - macOS 알림은 `internal/desknotify`가 보낸다. `bin/wmux` 옆 `../libexec/wmux-notifier.app`(Homebrew) 또는 `bin/wmux-notifier.app`(개발 빌드, `make notifier`)이 있으면 그 앱으로, 없으면 `osascript`로 보낸다. 어느 쪽이든 문구는 문자열 보간 없이 인자로 넘겨 개행·따옴표·특수문자에 안전하다.
  - Homebrew 설치·업데이트 후 `post_install`에서 `wmux-notifier --register`로 Launch Services에 앱을 등록한다. 이 단계에서는 알림 권한을 요청하지 않으며 등록 실패로 설치를 중단하지 않는다. 설치 시 등록이 실패하거나 macOS 업데이트 후 등록이 사라져도 복구할 수 있도록 알림을 보낼 때도 권한 요청 전에 `LSRegisterURL`을 호출한다. 변경이 없는 기존 등록은 건너뛰며 사용자가 거부한 알림 권한은 그대로 유지한다.
  - `wmux-notifier.app`(`notifier/main.swift`, 번들 ID `com.superlucky84.wmux-notifier`, 이름 `wmux`, `LSUIElement`)은 `UNUserNotificationCenter`로 알림 한 건을 올리고 끝난다. 그래서 알림에 wmux 이름·아이콘이 붙고 시스템 설정 → 알림에 wmux 항목이 생긴다. `osascript` 알림은 macOS가 스크립트 편집기 이름으로 보여 주고, 스크립트 편집기가 한 번도 알림 허용을 받지 않았으면 조용히 버려진다(2026-12-22 실사용 확인).
  - 서명은 ad hoc이다(개발자 인증서 없음). 2026-12-22 macOS 15.6.1 실측: ad hoc 앱도 첫 실행에 허용을 받으면 알림이 뜨고 launchd(데몬과 같은 환경)에서도 동작했다. 단 앱이 임시 폴더(`/private/tmp`)에 있으면 macOS가 `Notifications are not allowed for this application`으로 거절한다. 같은 이유로 AppleScript 애플릿(`osacompile`)은 번들 ID를 바꿔도 스크립트 편집기 이름으로 보내져 쓰지 않는다.
  - 데몬은 알림 앱을 기다리지 않는다(첫 실행은 허용 응답을 최대 2분 기다린다). 앱을 실행하지 못하면 `osascript`로 보낸다. 사용자가 wmux 알림을 거절했으면(종료 코드 2) `osascript`로 우회하지 않는다.
  - 알림 그룹은 관제탑별(`threadIdentifier` = `controller_id`), 소리는 기본 소리이며 시스템 설정 → 알림 → wmux에서 끌 수 있다.
- RPC 메서드 2종 추가(`Daemon.notifyMu`로 동시 쓰기 직렬화):
  - `notify.get` → `NotifySettings`
  - `notify.set` (`NotifySettings`) → 검증 실패 시 `controller.ErrInvalid`(`invalid`), 성공 시 정규화 후 저장된 `NotifySettings` 반환.

### 3. CLI (`cmd/wmux/notify.go`, `main.go`)

- `wmux notify [status] [--json]`: 텍스트 모드에서 현재 설정(전체·채널·사건별 켬/끔·설정 파일 경로·기본값/저장 여부)을 출력하고, 전체 알림이 꺼져 있거나 켜진 채널이 없으면 안내 문구를 표시한다. `--json` 모드는 `on|off|reset --json` 및 `notify.get`/`notify.set` RPC와 동일한 평탄한 `NotifySettings` JSON을 출력한다.
- `wmux notify on|off [대상...] [--json]`: `ApplyNotifyToggle` 적용 후 저장. `--json` 위치는 인자 앞/뒤 모두 허용.
- `wmux notify reset [--json]`: `DefaultNotifySettings()`로 복원.
- `wmux notify test`: 설정과 무관하게 데스크톱 알림 한 건을 보내고 결과를 기다린다. 첫 실행에서 macOS의 wmux 알림 허용 요청에 답하게 하는 용도이며, 거절되면 시스템 설정 → 알림 → wmux를 안내한다. `notify status`는 macOS 알림 채널이 켜져 있으면 쓰이는 방식(wmux 앱 경로 또는 `osascript`)을 함께 보여 준다.

### 4. TUI (`internal/tui/notify.go`, `palette.go`, `tower.go`, `render.go`)

- 진입 경로:
  - `/notify` (`/notifications`, `/알림`): 인터랙티브 알림 설정 오버레이 열기.
  - `/notify on|off [대상...]`, `/notify reset`: RPC(`notify.get` → `ApplyNotifyToggle` → `notify.set`)로 즉시 변경 후 상단 알림줄에 요약 표시.
  - `Ctrl+K` 명령 팔레트 항목 `"알림 설정 (tmux · macOS · 사건 필터)"` (`/notify`), 슬래시 힌트 및 `/help` 반영.
- 인터랙티브 오버레이:
  - 8개 토글 항목: 전체 알림 / 채널(`tmux 메시지`, `macOS 알림`) / 사건 5종(`질문·권한·조건 확인 대기`, `응답 종료`, `최종 보고 도착`, `오류`, `전달 결과 불명`).
  - 로드 실패 시 기본값으로 덮어쓰지 않도록 토글을 막고 `r`로 재조회할 수 있으며, 저장 진행 중 모달을 닫아도 결과/오류를 상단 알림줄에 표시한다.
  - 조작: `↑↓`/`j·k`/`Tab` 이동, `Space`/`Enter` 즉시 토글 및 `notify.set` 저장, `r` 기본값 복원(로드 실패 시 재조회), `Esc`/`q` 닫기(한글 자판 `commandKey` 호환).
  - `/notify on|off|reset` 단축 입력은 저장 성공 시에만 입력창을 비워 오타 수정이 용이하다.
  - 좁은/낮은 터미널(26행·22행 미만)에서는 여백을 줄이고 경고·상태·푸터에 말줄임 처리를 적용한다.
  - `Ctrl+K`를 통한 열기/닫기에서 입력창 초안을 보존.

## 검증 연결

| 결정/요구 | 자동 테스트 | 수동 검증 |
| --- | --- | --- |
| RQ-52 · DC-59 저장·정규화·키 보존 | `internal/store/settings_test.go` | M-44 |
| RQ-52 · DC-59 `handoff.reported` 비노출 알림 및 RPC | `internal/daemon/notify_test.go` | M-44 |
| RQ-52 · DC-59 CLI `wmux notify` | `cmd/wmux/notify_test.go` | M-44 |
| RQ-52 · DC-59 TUI `/notify`·팔레트·초안 보존 | `internal/tui/notify_test.go` | M-44 |
