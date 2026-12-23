# 메인 에이전트 나중에 고르기 설계

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md) (RQ-56, DC-63)

## 1. 저장

- `tower.set_main {controller_id, main_provider, main_model}`: 데몬이 `tower.create`와 같은 `checkMain`을 거친 뒤 `Service.SetMain`을 부른다.
- `SetMain`은 한 트랜잭션에서 지금 메인을 읽는다. 없으면 저장, 같은 서비스면 모델만 바꾸고, 같은 값이면 아무것도 하지 않으며, 다른 서비스면 `ErrInvalid`로 거절한다. 바뀌면 `controller.main_set` 이벤트를 남긴다.
- 메인 설정은 `main.ask`마다 읽으므로 데몬을 다시 시작할 필요가 없다. 이미 보낸 요청은 보낼 때의 메인으로 끝난다.

## 2. 화면

- 서비스·모델 선택은 새 관제탑 화면과 `/main` 화면이 `mainChooser`(`internal/tui/mainchoice.go`)를 함께 쓴다. `/main`에는 `없음`이 없다.
- 머리줄: 메인이 없으면 금색 `⚠ 메인 없음 · /main`. 좁아지면 `⚠ 메인 없음`만 남기고, 가장 좁은 줄에서는 공유·자동화 다음, 관제탑 이름 앞에 둔다. 관제탑 정보를 아직 읽지 않았으면 경고하지 않는다.
- 명령 팔레트: 메인이 없을 때만 `⚠ 메인 에이전트 고르기`를 두 번째에 둔다. 첫 항목(원래 pane으로 이동)은 `Ctrl+K` `Enter` 습관을 위해 그대로 둔다.
- 메인을 정하면 `!별칭` 없는 글이 고른 세션 대신 메인에게 가므로, 고르는 화면과 완료 알림에서 알린다.
