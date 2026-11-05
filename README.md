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
go run ./cmd/wmux probe codex-shared --project DIR --allow-model-calls --verbose
go test ./...
```

`doctor`는 실행 파일의 버전·도움말만 조회합니다. `probe codex`는 stdio 초기화·모델 목록만 조회하며 대화·작업을 만들지 않습니다. 별도의 `codex-live`·`codex-shared`가 격리·공유 daemon의 테스트 대화 전달을 확인합니다. `probe tmux`는 임시 소켓과 합성 입력만 사용합니다.

`probe codex-live`는 **실제 Codex 모델을 호출**하므로 `--allow-model-calls`가 있어야 실행됩니다. 사용자의 공유 daemon이나 기존 세션에는 연결하지 않고, 매번 임시 app-server와 격리 tmux 안에서 실제 Codex TUI를 띄워 thread 결합·입력 초안 보존·네이티브 대기열 전달·답변 결합을 확인합니다. `DIR`은 Codex가 이미 신뢰하는 테스트 전용 폴더여야 하며, 신뢰 확인 화면에는 응답하지 않고 멈춥니다. 모델 호출 전에 사용 한도를 확인해 한도가 소진됐으면 `usage_limit_reached`로 멈춥니다. 승인 요청은 모두 거절하고, 끝나면 실증 thread를 보관 처리합니다(`--keep-thread`로 유지).

진단 실행 자체가 끝난 것과 연동 성공은 다릅니다. JSON의 `status`와 `automatic_delivery`를 확인합니다. `blocked` 또는 `unverified`는 기능 합격을 뜻하지 않습니다.

`probe codex-shared`는 이미 실행 중인 공유 daemon에서 **테스트용 새 TUI 두 개**를 격리 tmux에 만들고 모델을 약 3회 호출합니다. 같은 폴더의 두 pane을 /status의 명시적 대화 ID와 pane PID·시작 시각으로 대조하고, A의 대기열 전달·초안 보존과 B의 무변경을 확인합니다. 전용 관측 클라이언트는 이 테스트 대화만 처리하며 사용 중인 대화의 목록·내용을 수집하지 않습니다. 종료 시 테스트 대화만 보관하고 daemon은 유지합니다. 이것은 테스트용 참여 절차의 실증이며 임의의 기존 사용자 pane을 자동으로 결합하는 제품 명령은 아닙니다.

Claude 터미널의 내부 peerProtocol 소켓은 Python 표준 라이브러리 실증으로 확인합니다. Python 3.9+, 로그인된 Claude, 신뢰된 테스트 경로가 필요하며 모델을 약 2회 호출합니다.

```sh
python3 spikes/claude/probe.py --project DIR --allow-model-calls
python3 spikes/claude/probe.py --project DIR --allow-model-calls --extended
python3 -B -m unittest discover -s spikes/claude -p 'test_*.py'
```

새 테스트 세션의 직접 입력·native idle·peer 소켓 답변·한글 초안 보존을 확인합니다. 로컬 메시징 key는 해당 fixture의 것만 메모리에서 쓰며 로그인 토큰을 읽지 않습니다. 소켓 EOF는 접수 확인이 아니며, 전송 ID를 추적할 근거가 부족하면 limited로 표시합니다. 테스트 프로세스는 종료하고 작은 테스트 대화 기록은 CLI 자체 기록에 남깁니다. 일반 사용자 세션의 제품 연동은 아직 구현하지 않았습니다.

확장 실증은 총 약 5회 호출합니다. origin.msg_id·송신 PID → native 수신 UUID → parentUuid/end_turn 답변 연결, 보존된 한글 초안 원문 제출과 작업 중 peer 전달 후 응답 순서를 확인합니다. 실증의 candidate 판정은 제품 전체 자동화 지원의 완료를 뜻하지 않습니다.

Claude hooks와 대기 상태는 별도 fixture로 확인합니다. 다음 명령은 기본 2개 입력, `--interactions`는 권한 취소·없는 파일 읽기·질문의 3개 입력을 제출합니다. `--reload-only`는 자체 prompt hook을 차단해 프로젝트 설정 갱신을 모델 호출 없이 확인합니다. 권한/질문 대기 중인 테스트 fixture는 확인 후 종료합니다.

```sh
python3 -B spikes/claude/hooks_probe.py --project DIR --allow-model-calls --output /tmp/wmux-hooks.json
python3 -B spikes/claude/hooks_probe.py --project DIR --allow-model-calls --reload-only --output /tmp/wmux-reload.json
python3 -B spikes/claude/hooks_probe.py --project DIR --allow-model-calls --interactions --output /tmp/wmux-interactions.json
python3 -B spikes/claude/edge_probe.py --case background --project DIR --allow-model-calls --output /tmp/wmux-background.json
python3 -B spikes/claude/edge_probe.py --case api-failure --project DIR --output /tmp/wmux-api-failure.json
```

background는 입력 1개로 Stop 뒤에도 남은 자체 shell 작업을 확인합니다. api-failure는 격리된 설정·더미 key·자체 loopback 실패 서버만 사용하며 실제 모델 추론은 없습니다. print 모드는 API 실패에도 StopFailure가 없을 수 있으므로 native result의 `is_error`와 종료 코드를 확인합니다.

`spikes/planner/probe.py`는 `--provider claude|codex|antigravity`, `--binary PATH`, `--project DIR`, `--output FILE`, `--allow-model-calls`로 고정한 가상 계획만 반환하는 fixture입니다. provider당 입력 1개이며 실제 등록·전송은 없습니다. native 오류·알 수 없는 이벤트가 있으면 계획 JSON이 유효해도 전체 경로 합격으로 기록하지 않습니다.

Codex의 의도적인 code_mode_host 비활성 알림은 정확한 고정 문장과 실제 비활성 구성이 일치할 때만 예상된 제한으로 분류합니다. 다른 native 오류는 계속 실패/미검증입니다. `--inspect-errors`는 정제한 진단을 일시 출력하고 증거에는 오류 해시만 남깁니다.

`python3 -B spikes/auth/probe.py --output /tmp/wmux-auth.json`은 Codex·Claude의 현재 로그인과 격리된 미로그인 상태를 모델 호출 없이 비교합니다. 로그아웃·인증 파일 복사·CODEX_HOME 변경은 하지 않습니다. Keychain에 접근할 수 있는 호스트에서 실행해야 하며, sandbox 안의 인증 접근 실패를 실제 계정 로그아웃으로 일반화하지 않습니다.

Antigravity 1.5.0은 공식 manifest·archive SHA512를 검증해 프로젝트 캐시에 준비했습니다. `spikes/antigravity/metadata.py`는 `--binary`, `--manifest`, `--archive`, `--output`을 받아 버전·도움말·모델 목록만 검사합니다. `spikes/antigravity/probe.py`는 격리 TUI·자체 PID/포트·RPC의 실험 코드이며 **기존 TUI 전달은 미검증**입니다. 폴더 신뢰는 사용자가 허용한 정확한 테스트 경로에만 `--allow-fixture-trust`로 적용합니다. `--allow-model-calls` 없는 기본 실행은 프롬프트를 제출하지 않습니다. PATH 설치·shell 환경 변경은 하지 않았습니다.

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
| Ctrl+S | 작성 내용을 대화 기록에 추가하고 입력창 비우기. 실제 전송 없음 |
| Tab, ↑↓ | 입력·세션 목록 포커스 전환과 대상 선택 |
| PgUp / PgDn | 읽던 대화 위치 이동 |
| F1 / F2 | 도움말 / 데모 메인 서비스 선택 |
| F3 | 관제탑별 소속 세션 목록 레이어 열기·닫기 |
| F4 / F6 | 데모 자동화 정지 / 공유 표시 전환 |
| Ctrl+C | 종료 |

관제탑별 목록 레이어만 먼저 확인하려면 다음 명령을 실행합니다.

```sh
./bin/wmux-tui --picker
./bin/wmux-tui --picker --snapshot --width 100 --height 24
```

목록은 ↑↓로 선택, ←→로 접기·펼치기, /로 검색합니다. 검색 중 Esc는 검색 편집을 끝내고, 다시 Esc를 누르면 목록을 닫습니다. Enter는 선택한 관제탑·세션으로 이동할 의도를 관제 대화에 미리보기로 남깁니다. 실제 pane이나 메시지 대상은 바뀌지 않습니다. F3로 열기 전의 초안·커서·포커스는 유지됩니다. 이 F3는 데모 내부 키이며 tmux 전역 호출 키는 아직 정하지 않았습니다.

[Phase 0 실증 기록](docs/evidence/phase0/RESULTS.md)에 통과·미실증·환경 제한을 구분해 기록합니다.

## 문서

- [요구사항](docs/REQUIREMENTS.md)
- [설계](docs/DESIGN.md)
- [구현 계획](docs/IMPLEMENT.md)
- [수동 검증](docs/MANUAL_TEST_CHECKLIST.md)
