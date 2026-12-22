# 기본 관제탑과 새 에이전트 가입 제안 설계

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md) (RQ-53, DC-60)

## 1. 기본 관제탑 (데몬)

- `daemon.Daemon.DefaultTower`(이름)가 비어 있지 않으면 `Run`이 복구 뒤·소켓을 열기 전에 `svc.Towers`를 보고, 0개일 때 `CreateController{Name: DefaultTower}`를 한 번 실행한다. 이벤트는 기존 `controller.created`다.
- `wmux daemon run`만 `i18n.T("기본", "Default")`로 켠다. 테스트가 직접 만드는 `Daemon`은 비어 있어 관제탑 수를 가정하는 기존 테스트에 영향이 없다.
- 기존 관제탑이 있으면 아무것도 하지 않는다. 사용자가 관제탑을 모두 지운 뒤 데몬이 다시 시작하면 다시 만든다.

## 2. 가입 제안 (TUI)

- 감지: 관제 화면의 2초 tick 중 5초에 한 번, 초대 화면과 같은 `session.candidates`(관제탑 tmux 서버, 없으면 화면의 tmux 서버)를 부른다. 130개 pane에서 약 0.17초(2026-12-22 실측). 호출 중에는 겹쳐 부르지 않는다.
- 새 에이전트: `Provider`와 `Binding`이 있고 `JoinedSessionID`가 비었으며(어느 관제탑에도 없음) 본 것 기록에 없는 후보.
- 열쇠: `Binding.TmuxServer|PaneID|AgentPID|AgentStarted`. 같은 pane에서 CLI를 다시 띄우면 다른 열쇠다.
- 본 것 기록: 상태 폴더 `join-seen.json`(0600, `store.WritePrivateJSON`), `{열쇠: 기록 시각}`. 쓸 때 파일을 다시 읽어 합치고(다른 관제 화면의 기록 보존) 30일 지난 항목을 지운다.
- 표시: 상단 셋째 줄(알림줄)에 `◆ 새 에이전트 N개: 위치(서비스), … · Ctrl+N 추가`를 하늘색으로 보인다. 좁은 화면 탭줄·일시정지 안내·빈 관제탑 안내보다 앞선다. 일반 알림은 다음 알림이 올 때까지 남아 있으므로, 제안이 알림보다 새롭거나 알림이 10초 넘게 보였으면 제안이 그 자리를 차지한다(2026-12-22 실측: 초대 완료 알림이 다음 제안을 가리던 결함 수정).
- 초대 화면: 후보를 받으면 제안 목록에 있던 후보를 미리 선택(`selected`)하고 `[새로 감지]` 표시를 붙이며 커서를 첫 새 후보로 옮긴다. 이때 목록의 미참여 후보 전체를 본 것으로 기록하고 제안을 비운다. 이후는 기존 일괄 초대(`Enter`, 자동 별칭 `suggestAlias`)·Codex 짝 맞추기 목록을 그대로 쓴다.
- `Enter` 하나로 바로 추가하지 않는 이유: 관제 화면의 `Enter`는 입력창 제출이라 충돌한다. 그래서 `Ctrl+N` → `Enter`다.
