# 알림 설정 및 최종 보고 알림 수동 검증 (이슈 #4)

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md), [DESIGN.md](DESIGN.md), [IMPLEMENT.md](IMPLEMENT.md)

### M-44. 알림 설정 CLI/TUI 및 최종 보고 알림

Refs: RQ-52, DC-59

- [ ] **CLI 기본 조회·변경·복원**: `wmux notify status`, `wmux notify on macos`, `wmux notify off report`, `wmux notify status --json`, `wmux notify reset`을 실행한다.
  - 합격 기준: `settings.json`이 권한 `0600`으로 저장되고, JSON·텍스트 출력이 설정과 일치한다. 데몬이 꺼져 있어도 동작하며, 켜져 있을 때는 재시작 없이 다음 알림부터 즉시 반영된다.
- [ ] **TUI 오버레이 및 팔레트**: 관제탑 화면 입력창에 초안을 적은 뒤 `Ctrl+K` → `알림` 검색 → Enter로 알림 설정 창을 연다. `macOS 알림`과 `최종 보고 도착`을 `Space`/`Enter`로 토글하고 `Esc`로 닫는다. 이어 `/notify off macos`, `/notify`로 상태를 재확인한다.
  - 합격 기준: `Ctrl+K` 경유 열기/닫기 후 입력창 초안이 그대로 유지되고, 토글 결과가 재열기 및 `wmux notify status`에 동일하게 반영된다. 한글 자판 상태에서도 `j`/`k`/`r`/`q` 이동·복원·닫기가 동작한다.
- [ ] **최종 보고(`handoff.reported`) 알림 및 비노출 정책**: 공유를 켠 관제탑에서 `macos` 또는 `tmux` 알림을 켜고 `report`를 켠 상태로 최종 보고(`wmux report --for <ID> '민감한 보고 원문'`)를 실행한다. 이어 `wmux notify off report` 뒤 한 번 더 보고한다.
  - 합격 기준: `report` 켬 상태에서는 tmux `display-message` 및(켜진 경우) macOS 데스크톱 알림에 `<별칭> 최종 보고 도착 · 관제탑 대기열에서 확인해 주세요`가 표시되며 보고 원문은 노출되지 않는다. `report` 끔 상태에서는 알림이 울리지 않는다.
