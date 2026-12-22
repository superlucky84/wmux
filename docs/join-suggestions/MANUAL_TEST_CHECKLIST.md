# 기본 관제탑과 새 에이전트 가입 제안 수동 검증

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md), [DESIGN.md](DESIGN.md), [IMPLEMENT.md](IMPLEMENT.md)

### M-45. 기본 관제탑과 가입 제안

Refs: RQ-53, DC-60

- [ ] **기본 관제탑**: 빈 상태 폴더(`WMUX_HOME`)로 데몬을 시작하면 `wmux tower list`에 `기본` 하나가 있고 공유 끔이다. 관제탑이 있는 상태 폴더에서는 새로 생기지 않는다.
- [ ] **제안과 일괄 초대**: 관제 화면을 연 채 다른 tmux 창에서 Claude 둘을 띄우면 5초 안에 알림줄에 `새 에이전트 2개`가 보이고, `Ctrl+N` → `Enter`로 둘 다 가입한다.
- [ ] **다시 묻지 않음**: 새 에이전트를 띄운 뒤 `Ctrl+N` → `Esc`로 닫으면 알림줄이 사라지고 다시 나오지 않는다. 그 pane에서 CLI를 다시 실행하면 다시 제안한다.
- [ ] **다른 관제탑 보호**: 다른 관제탑에 소속된 pane은 제안하지 않는다.
