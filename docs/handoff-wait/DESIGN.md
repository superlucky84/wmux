# 인계·보고 대기 표시와 Antigravity 권한 대기 설계

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md) (RQ-54·RQ-55, DC-61·DC-62)

## 1. 묻고 멈춤 판정 (DC-61)

- `controller.ReplyAsksUser`는 답변의 마지막 비어 있지 않은 두 줄만 본다(마크다운 강조·인용 기호를 벗긴 뒤). 마지막 줄이 `?`/`？`로 끝나거나, 두 줄 중 하나에 확인·선택 요청 문구(`할까요`, `드릴까요`, `하시겠어요`, `골라 주세요`, `확인 후 진행`, `should I`, `would you like` 등)가 있으면 참이다. "문제가 생기면 알려 주세요"나 "let me know if…" 같은 맺음말은 완료 보고에도 흔해 넣지 않았다.
- 스냅샷과 대기열은 기존 누락 판정(`isMissedHandoff`)이 참이고, 그 세션의 최신 답변이 지시 갱신 뒤에 왔을 때만 답변 본문을 읽는다(`classifyHandoff`). 결과는 `MissedHandoff` 또는 `HandoffAsking` 중 하나다. 본문은 스냅샷에 싣지 않는다.
- 세션 요약: `MissedHandoffTo`(첫 누락 인계의 다음 담당, 보고면 빈 값), `HandoffAsking`·`HandoffAskingIDs`. 둘 다 주의 수에 1씩 더한다. 주의 순위는 누락과 같은 4이고 이유 문구는 `인계 누락? → B`, `보고 누락?`, `응답 대기?`다. `Ctrl+G`는 응답 대기 세션에서 답변 탭을 연다.
- 대기열 줄(`AttributeWait`): 응답 대기는 주체가 사람이며 "원래 pane에서 답하면 이어서 진행, 끝나면 wmux handoff/report …"를 안내한다. 메인 스냅샷에는 `handoff_asking`과 경고 "사용자에게 묻고 멈춤, 인계·보고는 그 뒤"를 넣고, 메인 지시문에 그 뜻을 한 줄 더했다.

## 2. 승격 확인 화면 (DC-61)

- 새 RPC `instruction.promote_preview` → `PromotePreview{reply_id, captured_at, from_alias, to_alias, report, asking, body(8 KiB 절단), bytes, truncated}`. 승격에 쓰는 답변 찾기는 `promoteSourceTx`로 공유한다(현재 가입 세대의 최신 답변, 지시 등록 이후).
- `instruction.promote_handoff`는 선택 인자 `reply_id`를 받는다(`PromoteReply`). 값이 있고 최신 답변과 다르면 `ErrRevisionConflict`로 아무것도 바꾸지 않는다.
- TUI `overlayPromote`(`internal/tui/promote.go`): 보낼 곳, 시각·크기, 묻는 말 경고, 본문(화면보다 길면 앞 절반·`⋯`·끝부분), `Enter/y 승격 · Esc/n 취소`.

## 3. 승격된 보고의 대체 (DC-61)

- `Handoff.Promoted`: `p`로 만든 인계·보고에 표시한다. 담당자의 `wmux report --for`는 지시가 아직 `accepted`/`started`이고 `Promoted` 최종 보고일 때 한 번 받아 보고를 바꾸고 `Promoted`를 지운다. 사건 `handoff.reported`에 `replaced_promoted`를 남겨 활동 로그가 "(담당자 보고가 승격본을 대체)"로 보인다.
- 승격된 인계 뒤의 `wmux handoff --for`는 `already_completed`로 거절하고 `suggested_action`에 `wmux tell 다음담당 '추가 내용'`을 넣는다.

## 4. Antigravity 권한 대기 (DC-62)

- 실측(Antigravity 1.6.1, 기본 모드, [근거](../evidence/phase8/antigravity-approval-current.json)): 권한 창이 떠 있는 동안 기록은 도구 호출만 남기고 언어 서버 상태도 실행 중이라 wmux는 "작업 중"으로 보였다. 기존 화면 문구 목록은 파일 생성 창("Allow creation of this file?")을 하나도 맞히지 못했다. 자동(auto) 모드는 `rm`도 묻지 않고 실행했다.
- `antigravity.ApprovalShown`: 마지막 16개 비어 있지 않은 줄에 번호 붙은 `Yes…`, 번호 붙은 `No…`, `esc to cancel`이 모두 있거나 `Yes, I trust this folder`가 있으면 참. 답변이 선택지를 나열해도 `esc to cancel`이 없으면 아니다. `ScreenPromptReason`(전달 전 확인, 연결 전 화면 상태)도 먼저 이 판정을 쓴다.
- `Daemon.agyApproval`: 연결된 세션의 관측 한 번이 끝난 뒤, 마지막 관측이 작업 중(또는 화면에서 읽은 권한 대기)일 때만 pane을 확인하고 화면을 읽는다. 창이 보이면 `antigravity:approval:<커서>:<seq>`로 권한 대기, 화면에서 읽은 대기 중 창이 사라지면 `antigravity:approval-done:…`로 작업 중을 기록한다.
