# 서비스별 남은 한도 표시 수동 확인

### M-50. 남은 한도 표시

Refs: RQ-57, DC-66

- [ ] 관제 화면을 열고 몇 초 뒤 머리줄 오른쪽에 `남은 한도`가 보인다. 창을 좁히면 짧아지다가 사라지고, 관제탑 이름·공유·자동화 표시는 그대로다.
- [ ] `/usage`의 Codex 값이 Codex의 `/status`와, Antigravity 값이 `agy`의 `/usage`와 맞는다(Codex가 사용한 비율로 보이면 100에서 뺀 값).
- [ ] `/usage`에서 `r`을 누르면 읽은 때가 갱신되고 `Esc`로 닫힌다. 입력하던 초안은 그대로다.
- [ ] `wmux usage`와 `wmux usage --json`이 같은 값을 보인다.
- [ ] 네트워크를 끊고 5분 이상 지나면 `/usage`에 `읽지 못함(아래는 이전 값)`이 보이고, 세션 관제와 지시 전달은 평소대로 동작한다.

### M-51. Claude 상태줄과 계정 구분

Refs: RQ-57, DC-66

- [ ] `wmux setup --apply-claude-statusline` 뒤 Claude 세션이 답을 받으면 Claude 화면 아래에 `남은 한도` 한 줄이, `/usage`에 Claude 값이 보이고 Claude의 `/usage`와 맞는다.
- [ ] `wmux setup --remove-claude-statusline` 뒤 그 줄이 사라지고 `settings.json`이 등록 전과 같다.
- [ ] `codex login`이나 `agy`의 `/logout`으로 계정을 바꾼 뒤 `/usage`를 열면(30초 이상 지난 뒤) 새 계정의 값이 보인다.
- [ ] Claude 계정 두 개를 `CLAUDE_CONFIG_DIR`로 나눠 함께 쓰면(폴더마다 등록) `/usage`에 `계정 1`·`계정 2`가 따로 보인다.
