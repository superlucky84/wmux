# 알림 설정 노출 및 최종 보고 알림 요구사항 (이슈 #4)

- 추적 이슈: [#4](https://github.com/superlucky84/wmux/issues/4) (`priority:p1`, 로드맵 [#10](https://github.com/superlucky84/wmux/issues/10))
- 문서 위치 및 코드 범위: `docs/notifications/` (공유 저장 `internal/store/settings.go`, 데몬 `internal/daemon/notify.go`·`handler.go`, CLI `cmd/wmux/notify.go`, TUI `internal/tui/notify.go`·`palette.go`·`tower.go`·`render.go`)
- 상위 기준 문서: [전체 요구사항](../REQUIREMENTS.md), [전체 설계](../DESIGN.md) (DC-37 알림 기본 정책)

## 배경

기존 `internal/daemon/notify.go`에는 상태 폴더의 `settings.json`(0600)을 읽는 `tmux`·`macOS`(`osascript`) 알림과 사건 필터(`waiting`, `response`, `error`, `unknown`)가 이미 구현되어 있다. 그러나 기본값에서 `macos` 알림이 꺼져 있고 TUI·CLI에 확인/변경 경로가 없어 `settings.json`을 수동 편집해야 하며, 인계 체인의 최종 보고 도착(`handoff.reported`) 사건이 알림 대상에서 빠져 있다.

## 요구사항

### RQ-52. 알림 설정 TUI/CLI 노출과 `handoff.reported` 알림

1. **최종 보고 알림 (`handoff.reported`)**: 마지막 담당자가 `wmux report --for <ID>`로 최종 보고를 등록하면 데몬이 `report` 사건 알림을 1회 발송한다.
   - 기존 프라이버시 원칙(DC-37)을 유지해 세션 별칭과 사건 사실만 알리고, 보고 원문이나 지시 본문은 알림 텍스트에 포함하지 않는다.
   - 기본 설정(`DefaultNotifySettings`)은 `report` 사건을 포함한다.
2. **안전한 설정 저장 (`settings.json`)**:
   - 알림 설정은 상태 폴더의 `settings.json`(권한 `0600`, 원자적 임시 파일 교체)의 `notifications` 키에 저장한다.
   - `settings.json`에 다른 최상위 키가 있더라도 덮어쓰거나 삭제하지 않고 보존한다.
   - 허용되지 않은 사건 이름(`waiting`, `response`, `report`, `error`, `unknown` 외)은 거절한다.
   - 사용자 외부 설정 파일(`~/.tmux.conf`, CLI 설정 등)은 건드리지 않는다.
3. **TUI 알림 설정 (`/notify`, `Ctrl+K`)**:
   - 관제탑 화면에서 `/notify`(별칭 `/notifications`, `/알림`) 또는 `Ctrl+K` 명령 팔레트로 알림 설정 오버레이를 열어 전체 알림, 채널(`tmux`, `macOS`), 사건 5종(`waiting`, `response`, `report`, `error`, `unknown`)의 현재 상태를 확인하고 즉시 토글할 수 있다.
   - `/notify on|off [대상...]`, `/notify reset` 단축 입력도 지원한다.
   - `Ctrl+K`로 알림 설정을 열고 닫을 때 입력창의 작성 중인 초안은 보존한다.
   - TUI는 데몬 RPC(`notify.get`, `notify.set`)를 통해서만 설정을 읽고 저장한다.
4. **CLI 알림 설정 (`wmux notify`)**:
   - `wmux notify [status] [--json]`으로 현재 설정을 확인한다(텍스트 출력에는 설정 파일 경로와 기본값/저장 여부를 함께 표시하고, `--json` 출력은 `on`/`off`/`reset` 및 `notify.get`/`notify.set` RPC와 동일한 평탄한 `NotifySettings` JSON을 반환한다).
   - `wmux notify on|off [tmux|macos|waiting|response|report|error|unknown|all ...] [--json]` 및 `wmux notify reset [--json]`으로 `settings.json`을 안전하게 갱신한다.
   - 데몬 미실행 상태에서도 동작하며, 실행 중인 데몬은 별도 재시작 없이 다음 사건부터 갱신된 설정을 즉시 반영한다.

## 비목표 (Non-Goals)

- 알림 소리/배너 스타일 커스터마이징이나 외부 알림 백엔드(Slack, Webhook) 추가. (macOS 알림 백엔드는 2026-12-22 사용자 요청으로 `wmux-notifier.app`을 추가했다: [설계](DESIGN.md) 2절.)
- 관제탑별 개별 알림 설정 분리(현재 범위는 상태 폴더 단위 전역 `settings.json`).
- 답변·보고 원문 일부를 알림 미리보기로 노출하는 기능.
