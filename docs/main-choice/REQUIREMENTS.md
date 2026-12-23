# 메인 에이전트 나중에 고르기 요구사항

- 문서 위치 및 코드 범위: `docs/main-choice/` (컨트롤러 `internal/controller/controller.go` `SetMain`, 데몬 `internal/daemon/handler.go` `tower.set_main`, TUI `internal/tui/mainchoice.go`·`render.go`·`palette.go`·`picker.go`, CLI `cmd/wmux/control.go` `tower main`)
- 상위 기준 문서: [전체 요구사항](../REQUIREMENTS.md) RQ-42, [기본 관제탑과 가입 제안](../join-suggestions/REQUIREMENTS.md) RQ-53
- 결정일: 2026-12-23 (사용자 결정, DC-63)

## 배경

데몬이 만드는 `기본` 관제탑은 어떤 서비스를 쓰는지 모르므로 메인 없이 만들어진다. 그런데 메인은 관제탑을 만들 때만 고를 수 있어서, 기본 관제탑에서 메인을 쓰려면 관제탑을 새로 만들고 세션을 모두 옮겨야 했다.

## 요구사항

### RQ-56. 메인 에이전트 나중에 고르기와 메인 없음 경고

1. **나중에 고르기**: 메인이 없는 관제탑에서 관제 화면(`/main`, `Ctrl+K`)이나 `wmux tower main 서비스 [--model M] --tower ID`로 서비스와 모델을 고른다. 세션·대기열·공유·자동화 설정은 그대로다.
2. **확인**: 만들 때와 같은 검사(미설치·미로그인, 목록이 있는 서비스의 없는 모델)를 통과해야 저장한다. 거절되면 이유를 보이고 관제탑은 바꾸지 않는다.
3. **모델 고치기**: 같은 서비스 안에서 모델만 바꾸는 것은 명령으로 허용한다. Claude는 모델 목록을 미리 확인할 수 없어 잘못 쓴 모델을 고칠 방법이 필요하다.
4. **메인 없음 경고**: 메인이 없는 관제탑은 관제 화면 머리줄(좁은 화면·사이드바 포함), 관제탑 목록(`prefix+v`, `Ctrl+L`), `wmux tower list`·`daemon status`에 `⚠ 메인 없음`을 보인다. 넓은 머리줄에는 고르는 방법(`/main`)도 함께 보인다.

## 범위 밖

- 쓰던 메인을 다른 서비스로 바꾸기. 대화 맥락과 진행 중 요청의 처리 정책이 정해지지 않았다(RQ-42, DC-42).
- 메인 제거하기.
- 메인 자동 선택.
