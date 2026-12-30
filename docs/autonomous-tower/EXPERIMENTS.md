# 자율 협업 관제탑 실험 기록

[구현 순서](IMPLEMENT.md) · [수동 검증](MANUAL_TEST_CHECKLIST.md)

## E-01 — 2026-12-30 기존 테스트 기준선

- 대상은 `47d38ba`의 제품 코드다. 신규 기능과 실제 에이전트는 실행하지 않았다.
- 샌드박스에서 Go 캐시 접근이 차단돼 첫 실행은 무효로 처리하고 남은 테스트를 종료했다.
- 캐시 접근 허용 후 현재 세션에서 `go test ./...`를 실행하면 `cmd/wmux`의 공유·MCP 테스트에서 `not_member`가 발생했다.
- 아래 명령으로 전체 패키지가 통과했다. 일부 패키지는 Go 캐시를 사용했다. 어느 환경 변수가 원인인지는 개별 검증하지 않았다.

```sh
env -u CODEX_THREAD_ID -u CODEX_SESSION_ID -u TMUX -u TMUX_PANE go test ./...
```

후속 단계에서는 동일하게 세션 변수를 제외한 환경에서 비교한다. 사용자 실험은 단계, 빌드, CLI 버전, 검사 번호, 관찰 결과, 다음 결정 순으로 추가한다. 실제 대화 원문이나 연결 코드는 남기지 않는다.

## E-02 — Phase 1 연결

- `go test -tags duo ./internal/daemon -run '^TestDuo'` 통과. 격리한 tmux에서 가짜 CLI 두 개를 띄우고 대화 식별 대기, 기존 API 거부, 일회용 코드 중복 거부, 재시작 후 pane 유지까지 확인했다.
- 서버 식별 키와 소켓 경로를 구분하고, macOS 임시 경로는 심볼릭 링크를 해석한 뒤 대조한다. 실제 로그인과 대화 식별 성공은 사용자 실험 대상이다.

## E-03 — Phase 2 권한 검사

- `env WMUX_DUO_CHECK_TOOLS=1 go test -tags duo ./cmd/wmux-duo -v` 통과. macOS에서 실제 하위 셸이 임시 작업 공간 밖의 시험 파일을 바꾸지 못했다. 설치된 두 CLI의 격리된 도움말과 옵션을 확인했다. 모델 호출, 로그인 및 실제 응답 성공은 확인하지 않았다.
- 역할·단계 위반, 심볼릭 링크, 변경된 원본, 취소된 쓰기를 거부하는 테스트가 통과했다.

## E-04 — Phase 3 단방향 검토

- 개발 빌드의 TestOneReview와 TestPause 통과. 역할 위조, 중복 제출, 중단 뒤 도착한 응답, 시간 초과를 거부했고 검토 통과 후 추가 지시 없이 사용자 확인을 기다렸다.

## E-05 — Phase 4 왕복

- TestReviewLoop, TestBounds 통과. 수정 요청 3회, 잘못된 승인 코드·만료된 설계·승인 후 설계 변경을 검증했다.
- 직접 빌드한 demo에서 설계 → 검토 → 승인 대기 → hello.txt 구현 → 리뷰 반려 → 수정 → 재검토 → 사용자 확인 대기 → finish를 실행했다. 실제 파일 내용이 ‘안녕하세요!’로 바뀌었다. 데모는 정해진 응답으로 진행한다.

## E-06 — Phase 5 통합 리뷰 후 회귀

- Phase 1~4 일괄 리뷰에서 종료 대상의 소유권, 사전 검사 중 정지를 중대 결함으로 확인했다. 별도 창을 추가한 실험에서 기존 종료 코드가 창까지 종료하는 실패를 재현했다.
- 세션 이름 교체와 외부 창 혼입, 검사 지연 중 중단, 중단 후 작업 정리, 대화 재확인, 일반 빌드와 실험 빌드의 명령 분리를 반영했다. 실제 작업이 별도 비대화형 모델 호출임을 콘솔에서 알린다.
- `go test -race -tags duo ./cmd/wmux-duo ./internal/daemon ./internal/controller` 통과. 지연 명령 취소 사례 추가 후 주요 회귀를 `-race -count=3`으로 반복해 통과했다.

## E-07 — Phase 6 동시 실행 통합 검사

- macOS에서 TestDuoCoexistence 통과. 일반 데몬과 실험 서버를 함께 실행했다. 임시 Codex·Claude 실행 파일이 실제 tmux pane, 대화 기록, PID 레지스트리, Unix 소켓을 만들었다. 두 대화 식별과 격리된 작업 호출, 설계 승인, 파일 반영, 리뷰, 완료와 종료를 확인했다. 일반 데몬의 이벤트 순번과 참여자는 그대로였다.
- 부모에서 확인한 CLI 절대 경로를 tmux에 전달해 PATH가 다른 셸에서도 같은 실행 파일을 쓴다. 리뷰어가 설치되지 않은 부분 실패 뒤 설계자 pane을 재사용하는 테스트도 통과했다.
- E-01 환경에서 `go test -count=1 ./...`, `WMUX_DUO_CHECK_TOOLS=1 go test -count=1 -tags duo ./...`, `go vet -tags duo ./cmd/wmux-duo ./internal/daemon` 통과. 통합 경로는 race 검사로도 통과했다. 마지막 부분 실패 사례는 추가 후 `go test -race -count=1 -tags duo ./internal/daemon -run TestDuoLaunch`로 검증했다.
- 실제 유료 모델·로그인·제공자 응답 형식은 검증하지 않았다. 운영 확대 판단에는 실제 사용자 실험이 필요하다.
