# wmux

tmux의 여러 AI 에이전트 세션을 사용자가 지휘하는 관제 CLI를 만드는 프로젝트입니다.

현재는 **Phase 0 실증 단계**입니다. 기존 세션에 대한 자동 전달·공유·예약 실행은 아직 제품 기능으로 제공하지 않습니다.

## 개발 환경

Go 1.26 이상이 필요합니다. 기술 후보를 비교하는 TUI 실증 코드는 별도 Go 모듈입니다.

```sh
go run ./cmd/wmux doctor --json
go run ./cmd/wmux probe codex
go run ./cmd/wmux probe tmux
go run ./cmd/wmux probe codex-live --project DIR --allow-model-calls --verbose
go test ./...
```

`doctor`는 실행 파일의 버전·도움말만 조회합니다. Codex 프로토콜 실증은 `codex app-server --stdio`의 초기화와 모델 목록 조회만 수행하고, 대화·작업을 생성하거나 기존 세션에 지시하지 않습니다. 기존 daemon에 붙는 Unix socket/WebSocket 경로는 아직 검증하지 않았습니다. tmux 실증은 임시 소켓과 합성 입력만 사용합니다.

`probe codex-live`는 **실제 Codex 모델을 호출**하므로 `--allow-model-calls`가 있어야 실행됩니다. 사용자의 공유 daemon이나 기존 세션에는 연결하지 않고, 매번 임시 app-server와 격리 tmux 안에서 실제 Codex TUI를 띄워 thread 결합·입력 초안 보존·네이티브 대기열 전달·답변 결합을 확인합니다. `DIR`은 Codex가 이미 신뢰하는 테스트 전용 폴더여야 하며, 신뢰 확인 화면에는 응답하지 않고 멈춥니다. 모델 호출 전에 사용 한도를 확인해 한도가 소진됐으면 `usage_limit_reached`로 멈춥니다. 승인 요청은 모두 거절하고, 끝나면 실증 thread를 보관 처리합니다(`--keep-thread`로 유지).

진단 실행 자체가 끝난 것과 연동 성공은 다릅니다. JSON의 `status`와 `automatic_delivery`를 확인합니다. `blocked` 또는 `unverified`는 기능 합격을 뜻하지 않습니다.

## TUI 실증 화면

```sh
go -C spikes/tui mod tidy
go -C spikes/tui run .
```

이 화면은 데모 자료를 사용하며 실제 에이전트에 연결하지 않습니다. 한글 입력·여러 줄 편집·붙여넣기·화면 갱신·크기 변경·스크롤·포커스를 확인하기 위한 프로토타입입니다.

의존성을 받은 뒤에는 `make build`로 두 실행 파일을 만들고 `./bin/wmux-tui`로 실행할 수 있습니다. `make test`와 `make vet`는 두 모듈을 검사합니다.

| 조작 | 기능 |
| --- | --- |
| Enter | 줄바꿈 |
| Ctrl+S | 입력 미리보기. 실제 전송 없음 |
| Tab, ↑↓ | 입력·세션 목록 포커스 전환과 대상 선택 |
| PgUp / PgDn | 읽던 대화 위치 이동 |
| F1 / F2 | 도움말 / 데모 메인 서비스 선택 |
| F4 / F6 | 데모 자동화 정지 / 공유 표시 전환 |
| Ctrl+C | 종료 |

[Phase 0 실증 기록](docs/evidence/phase0/RESULTS.md)에 통과·미실증·환경 제한을 구분해 기록합니다.

## 문서

- [요구사항](docs/REQUIREMENTS.md)
- [설계](docs/DESIGN.md)
- [구현 계획](docs/IMPLEMENT.md)
- [수동 검증](docs/MANUAL_TEST_CHECKLIST.md)
