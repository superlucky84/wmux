# 서비스별 남은 한도 표시 요구사항

- 문서 위치 및 코드 범위: `docs/usage-limits/` (서비스 `internal/providers/usage.go`·`usagereport.go`·`codex/usage.go`·`antigravity/usage.go`·`claude/usage.go`, 데몬 `internal/daemon/usage.go`·`usage_accounts.go`, TUI `internal/tui/usage.go`, 화면에서 켜고 끄기 `internal/tui/statusline.go`, CLI `cmd/wmux/usage.go`·`cmd/wmux/statusline.go`)
- 이슈: [#16](https://github.com/superlucky84/wmux/issues/16)
- 결정일: 2026-12-24 (사용자 결정, DC-66)

## 배경

여러 서비스를 함께 쓰면 남은 한도를 보고 작업을 나눈다. wmux는 Codex 한도가 소진됐을 때만 알려 주었고, 남은 양은 각 CLI에 들어가 확인해야 했다.

## 요구사항

### RQ-57. 서비스별 5시간·주간 남은 한도

1. **머리줄**: 서비스별 5시간·주간 남은 비율을 보인다. 20% 미만은 강조한다. 좁은 화면에서도 기존 머리줄 정보를 밀어내지 않는다.
2. **자세히**: `/usage`와 `wmux usage [--json]`은 한도별 남은 비율, 초기화 시각, 값을 읽은 때를 보인다.
3. **모르는 값은 숫자로 보이지 않는다**: 미설치·미로그인·지원하지 않음·읽지 못함을 구분해 이유를 보인다. 읽지 못하면 이전 값을 읽은 때와 함께 남긴다.
4. **비용과 간섭이 없다**: 모델을 호출하지 않고, 로그인 토큰을 읽지 않으며, 관측과 전달을 기다리게 하지 않는다. 계정 정보는 보관하지 않는다.
5. **사용자 설정 보존**: 설정 파일은 기본적으로 고치지 않는다. Claude와 Antigravity의 상태줄은 사용자가 `/usage`에서 확인하거나 `wmux setup --apply-claude-statusline`·`--apply-antigravity-statusline`을 실행할 때만 등록하고, 이미 있는 상태줄은 덮어쓰지 않으며, 끄면 원래대로 되돌린다.
6. **세션별 계정 한도**(2026-12-24 사용자 결정): 같은 서비스라도 세션마다 계정이 다를 수 있다. 세션이 실제로 쓰는 계정의 한도를 계정별로 묶어 세션 별칭과 함께 보이고, 세션 카드에는 20% 미만일 때 표시한다. 다른 계정의 값을 합치지 않으며, 어느 계정인지 확실하지 않으면 숫자 대신 확인 전으로 보인다.
7. **화면에서 켜고 끄기**(2026-12-24 사용자 요청, DC-67): 터미널 명령 없이 `/usage`에서 Claude와 Antigravity의 세션별 한도를 켜고 끈다. 바꿀 파일과 달라지는 점을 먼저 보이고 확인을 받는다.

## 범위 밖

- 한도가 낮을 때 지시를 막거나 다른 서비스로 자동 전환하기.
- 비용 추정과 토큰 통계.
- 계정의 이름·이메일 표시. 읽거나 저장하지 않는다.
