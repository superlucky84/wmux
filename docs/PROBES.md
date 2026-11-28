# 실증 도구와 spike

Phase 0에서 쓴 진단·실증 명령과 spike의 설명이다(원래 README). 제품 사용법은 [README](../README.md)에 있다. 아래의 "아직 제품 기능이 아니다" 같은 문장은 Phase 0 당시의 상태다.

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
python3 -B spikes/claude/tui_failure_probe.py --project DIR --allow-fixture-trust --output /tmp/wmux-tui-api-failure.json
python3 -B spikes/claude/edge_probe.py --case background --observe-completion --project DIR --allow-model-calls --output /tmp/wmux-background-resume.json
python3 -B spikes/claude/hooks_probe.py --project DIR --peer-metadata-only --output /tmp/wmux-peer-metadata.json
python3 -B spikes/claude/hooks_probe.py --project DIR --allow-model-calls --interactions --question-only --peer-during-question --output /tmp/wmux-question-peer.json
python3 -B spikes/claude/hooks_probe.py --project DIR --allow-model-calls --interactions --permission-only --peer-during-permission --output /tmp/wmux-permission-peer.json
python3 -B spikes/claude/hooks_probe.py --project DIR --allow-model-calls --interactions --permission-only --peer-during-permission --approve-permission-once --output /tmp/wmux-permission-approval.json
python3 -B spikes/claude/cron_probe.py --project DIR --allow-model-calls --output /tmp/wmux-cron.json
```

background는 입력 1개로 Stop 뒤에도 남은 자체 shell 작업을 확인합니다. api-failure는 격리된 설정·더미 key·자체 loopback 실패 서버만 사용하며 실제 모델 추론은 없습니다. print 모드는 API 실패에도 StopFailure가 없을 수 있으므로 native result의 `is_error`와 종료 코드를 확인합니다.

`tui_failure_probe.py`는 동일한 실패를 실제 TUI에서 확인합니다. 새 임시 설정에 더미 키만 허용하며 `--allow-fixture-trust`는 사용자가 허용한 정확한 테스트 폴더에만 사용합니다. 실계정·실제 추론은 없습니다. TUI는 native API 오류·StopFailure 뒤에도 idle이 될 수 있습니다. `--observe-completion`은 수동 입력 1개 뒤 자체 배경 작업의 종료와 자동 후속 turn 1개를 확인합니다. 입력 수는 실제 HTTP 추론 요청 수와 다릅니다.

질문 대기 중 peer 실증은 입력 전 메타데이터를 확인하고 AskUserQuestion만 허용합니다. 확인한 2.1.311 구성에서는 next 메시지가 현재 turn의 첨부로 흡수돼 별도 입력/답변이 없었습니다. 이 제한을 확인한 fixture는 종료 코드 1이며 자동 재전송하지 않습니다. 해당 상태의 제품 자동 전달은 보류 대상입니다.

권한 대기 전용 fixture는 Bash 도구만 허용하고 `/usr/bin/true` 요청 1개와 next peer 1개를 사용합니다. 권한은 승인하지 않고 Esc로 취소합니다. 같은 2.1.311에서 권한 화면 유지·취소된 tool_result·별도 native peer turn/답변/Stop을 확인했습니다. 원래 작업이 취소된 결과이므로 waiting 자동 전달은 계속 보류 대상입니다. `permission_replay.py --report FILE --transcript OWNED_SESSION.jsonl --output FILE`는 명시한 자체 transcript만 모델 호출 없이 재생하고 취소된 원본과 peer의 Stop을 구별합니다.

`--approve-permission-once`는 별도 실증으로 정확한 foreground `/usr/bin/true` 첫 요청의 일회 Yes만 승인합니다. 다른 명령/반복 요청은 hook에서 거절하며 영구 권한을 추가하지 않습니다. 실제 2.1.311에서 명령은 성공했지만 peer가 `queued_command`로 현재 turn에 흡수됐고 마지막 답변도 원래 입력의 부모 관계에 연결된 peer 응답이었습니다. 원본의 예상 답변과 독립 peer turn은 없었습니다. [재생 근거](docs/evidence/phase0/claude-permission-approval-bound-current.json)를 남겼으며 waiting 자동 전달은 계속 보류합니다. `permission_replay.py`는 승인/취소 보고서를 각각 구분해 재생합니다.

전송 직전 상태 경합은 실제 Claude 없이 자체 Unix socket으로 확인합니다.

```sh
python3 -B spikes/claude/peer_race_probe.py --output /tmp/wmux-peer-races.json
```

idle/working 실증의 공통 쓰기 helper에서 처음/연결 뒤 재검사·상태/대상 변경의 쓰기 전 차단·최종 관측 뒤 waiting 전환·EOF/응답 유실을 검증했습니다. [7개 결과](docs/evidence/phase0/claude-peer-write-races-current.json)에서 마지막 관측은 idle이어도 수신 시 waiting일 수 있었습니다. 재검사와 전송은 별도 작업이므로 이를 원자적 상태 보장으로 표시하지 않습니다. 쓰기 시작 뒤에는 native 접수 근거 없이 결과 불명으로 남기고 자동 재전송하지 않습니다. 합성 endpoint의 수신은 native CLI 접수가 아니며 제품의 영속 전송/복구 구현은 후속 단계입니다.

`cron_probe.py`는 자체 TUI의 이틀 뒤 예약 하나만 생성하고 그 native ID만 즉시 삭제하는 입력 두 개를 사용합니다. 실제 2.1.311에서 첫 답변/Stop에는 예약 1개, 삭제 뒤 답변/Stop에는 0개가 있었습니다. [재생 근거](docs/evidence/phase0/claude-cron-stop-bound-current.json)는 Stop이 전체 업무 완료를 뜻하지 않는다는 경계를 확인합니다. 실제 예약 발화·재시작 복구는 검증하지 않았습니다. `cron_replay.py --report FILE --transcript OWNED_SESSION.jsonl --output FILE`는 모델 호출 없이 같은 기록을 대조합니다.

`spikes/planner/probe.py`는 `--provider claude|codex|antigravity`, `--binary PATH`, `--project DIR`, `--output FILE`, `--allow-model-calls`로 고정한 가상 계획만 반환하는 fixture입니다. provider당 입력 1개이며 실제 등록·전송은 없습니다. native 오류·알 수 없는 이벤트가 있으면 계획 JSON이 유효해도 전체 경로 합격으로 기록하지 않습니다.

Codex의 의도적인 code_mode_host 비활성 알림은 정확한 고정 문장과 실제 비활성 구성이 일치할 때만 예상된 제한으로 분류합니다. 다른 native 오류는 계속 실패/미검증입니다. `--inspect-errors`는 정제한 진단을 일시 출력하고 증거에는 오류 해시만 남깁니다.

`python3 -B spikes/auth/probe.py --output /tmp/wmux-auth.json`은 Codex·Claude의 현재 로그인과 격리된 미로그인 상태를 모델 호출 없이 비교합니다. 로그아웃·인증 파일 복사·CODEX_HOME 변경은 하지 않습니다. Keychain에 접근할 수 있는 호스트에서 실행해야 하며, sandbox 안의 인증 접근 실패를 실제 계정 로그아웃으로 일반화하지 않습니다.

Antigravity 1.5.0은 공식 manifest·archive SHA512를 검증해 프로젝트 캐시에 준비했습니다. `spikes/antigravity/metadata.py`는 `--binary`, `--manifest`, `--archive`, `--output`을 받아 버전·도움말·모델 목록만 검사합니다. 초기 `probe.py`는 기존 TUI의 인증된 전달을 확인하지 못했으며, 후속 hook/명령 자식 실증에서 같은 TUI 전달·초안 보존 경로를 확인했습니다. 폴더 신뢰는 사용자가 허용한 정확한 테스트 경로에만 `--allow-fixture-trust`로 적용합니다. PATH 설치·shell 환경 변경은 하지 않았습니다.

후속 `hook_probe.py`는 같은 TUI의 프로젝트 hook과 명령 자식이 제공하는 로컬 연결을 검증합니다. 테스트 경로의 기존 hooks 파일은 복원합니다. 아래 첫 명령은 호출 전 차단이 확인되면 실제 추론 0이며, 두 번째는 자체 진단 명령을 위한 입력 1개입니다. strict 권한 화면에서는 gate·명령·PID를 대조해 그 명령만 허용합니다. `--bridge-delivery`를 추가하면 메모리 전용 Unix socket bridge로 메시지 1회와 한글 초안 원문 제출까지 총 입력 3개를 시도합니다. 실제 bootstrap 단계에서 막히면 그 이후 입력은 제출하지 않습니다.

사용자가 허용한 테스트 경로의 신뢰 화면은 `--allow-fixture-trust`로 처리합니다. 화면 경로·선택 항목·PID/시작 시각을 확인하며 첫 신뢰 이후 hook이 확인되지 않으면 모델 입력 전에 중단합니다. 새 자체 프로세스에서 다시 시작해 hook을 확인할 수 있습니다. 다음 idle 통합 예는 테스트 입력 3개를 사용합니다.

```sh
env AGY_CLI_DISABLE_AUTO_UPDATE=true python3 -B spikes/antigravity/hook_probe.py --binary .cache/antigravity/agy --project DIR --allow-fixture-trust --allow-model-calls --command-child --bridge-delivery --output /tmp/wmux-agy-integration.json
```

```sh
python3 -B spikes/antigravity/hook_probe.py --binary .cache/antigravity/agy --project DIR --allow-model-calls --output /tmp/wmux-agy-hooks.json
python3 -B spikes/antigravity/hook_probe.py --binary .cache/antigravity/agy --project DIR --allow-model-calls --command-child --output /tmp/wmux-agy-child.json
python3 -B spikes/antigravity/hook_probe.py --binary .cache/antigravity/agy --project DIR --allow-model-calls --command-child --bridge-delivery --during-work --output /tmp/wmux-agy-working.json
python3 -B -m unittest discover -s spikes/antigravity -p 'test_*.py'
```

2026-11-11 실제 1.5.1 통합 실행에서 입력/답변 3개씩과 초안 보존·원문 제출을 확인했습니다. 실행 당시 종료 판독은 미검증으로 남았고 quit 응답 뒤의 후속 검사에서 실제 worker/TUI 종료와 hook 복원을 확인했습니다. 종료 관측 사이에 프로세스가 사라지는 경계는 모델 입력 없이 재현·수정했습니다. [실제 실행](docs/evidence/phase0/antigravity-native-integration-current.json), [후속 정리 확인](docs/evidence/phase0/antigravity-native-integration-postflight-current.json).

`spikes/participation/`은 자체 실행 pane의 초대 확인 실증입니다. Claude는 정확한 PID registry, Codex는 자체 빈 입력창의 `/status`를 사용해 CLI가 생성한 대화 ID를 확인합니다. 같은 cwd의 두 pane, 관제탑/세션/가입 세대, 실제 pane respawn과 같은 socket 경로의 서버 교체를 검사하며 모델 입력은 없습니다. Codex는 이미 실행 중인 공유 daemon을 유지합니다. 로그인·테스트 폴더 신뢰를 준비한 호스트에서 실행합니다.

```sh
python3 -B spikes/participation/probe.py --provider claude --project DIR --output /tmp/wmux-claude-participation.json
python3 -B spikes/participation/probe.py --provider codex --project DIR --output /tmp/wmux-codex-participation.json
python3 -B -m unittest discover -s spikes/participation -p 'test_*.py'
env AGY_CLI_DISABLE_AUTO_UPDATE=true python3 -B spikes/antigravity/hook_probe.py --binary .cache/antigravity/agy --project DIR --allow-fixture-trust --allow-model-calls --command-child --probe-participation --output /tmp/wmux-agy-participation.json
```

Antigravity는 진단 입력/답변 1개씩으로 명령 자식의 환경/RPC CID를 확인한 뒤 같은 pane에서 공통 검사를 수행합니다. `--probe-participation`은 `--command-child`가 필요하며 `--bridge-delivery`와 함께 실행하지 않습니다. 세 경로의 38개 실행·51개 단위/회귀와 정리를 확인했습니다. 가입 상태는 메모리 fixture이고 native ID 변경은 근거 변조 검사입니다. 사용자 pane 참여 명령·설정 UX·제품 registry와 실제 native 대화 전환은 후속 검증입니다. [통합 근거](docs/evidence/phase0/pane-participation-summary-current.json).

모델 없는 bridge 장애 실증은 실제 CLI 대신 자체 loopback trajectory 서버·합성 helper·Unix socket worker를 사용합니다. helper 시간 초과 사례는 약 20초가 걸립니다.

```sh
python3 -B spikes/antigravity/bridge_fault_probe.py --output /tmp/wmux-agy-bridge-faults.json
```

8개 사례에서 helper 시작 전 `not_sent`, 시작 뒤 종료 코드 0/2·시간 초과·응답 유실의 `unknown`, 같은 worker의 재요청 차단을 확인했습니다. worker를 재시작하면 메모리 장벽이 사라져 같은 합성 dispatch가 다시 실행됐습니다. 제품의 영속 전송 기록/복구 합격은 아니며 Phase 1의 `dispatching` 기록과 일시정지 복구가 필요합니다. 소유 CLI가 사라져도 자체 worker의 `quit`은 가능합니다.

모델 없이 command-child의 대화 결합과 readiness 등록을 확인하려면 다음 합성 검증을 실행합니다. 자체 loopback HTTP 서버의 실제 collector 자식에서 환경/응답 대화 ID·응답 구조를 대조하며, 정상 snapshot/quit·worker 회수와 거절 시 worker/등록 부재를 확인합니다. native CLI나 실제 pane 가입의 검증은 별도입니다.

```sh
python3 -B spikes/antigravity/hook_binding_probe.py --output /tmp/wmux-agy-hook-binding.json
```

등록 파일 오류와 짧은 쓰기에서 worker 회수까지 확인하려면 `--registration-faults`를 사용합니다. 준비된 worker를 collector가 직접 회수하고, 교체된 socket·기존 출력·부분 기록 보존을 대조하는 6개 검사를 실행합니다.

```sh
python3 -B spikes/antigravity/hook_binding_probe.py --registration-faults --output /tmp/wmux-agy-hook-registration.json
```

`metadata.py`는 명령 전후 실행 파일 해시도 대조합니다. 실제 조회 과정에서 1.5.0 캐시가 공식 1.5.1 archive와 같은 바이너리로 바뀐 것을 관측했습니다. 바뀐 파일을 같은 버전의 성공 근거로 사용하지 않으며 `metadata_artifact_changed`로 분류합니다. 현재 캐시 1.5.1은 별도 공식 archive 검증과 조회 전후 해시 대조를 통과했습니다. PATH의 설치 CLI는 1.4.5 그대로이며, 모델 목록 성공으로 로그인 준비를 확정하지 않습니다.

메타데이터 자식에는 `AGY_CLI_DISABLE_AUTO_UPDATE=true`를 적용하고 명령 allowlist·archive/전후 바이너리 해시 검사도 유지합니다. shell 설정을 바꾸는 작업은 아닙니다. 인증 경로 감사는 공개 도움말에 실제 광고된 명령만 확인합니다.

```sh
python3 -B spikes/antigravity/auth_interface_probe.py --binary PATH --manifest MANIFEST.json --archive ARCHIVE.tar.gz --output /tmp/wmux-agy-auth-interface.json
```

[캐시 1.5.1 감사](docs/evidence/phase0/antigravity-auth-interface-current.json)의 공개 명령 13개에는 인증 상태 전용 경로가 없었습니다. 임의의 `auth status`나 로그인/로그아웃 명령은 실행하지 않고 인증은 `unknown`으로 남깁니다. 숨은 인터페이스의 존재/부재를 판정한 것은 아닙니다. [호스트 메타데이터 조회](docs/evidence/phase0/antigravity-metadata-optout-current.json)는 모델 목록 6개와 해시 유지를 확인했으며 실제 추론은 0회입니다. sandbox의 목록 조회 실패는 별도 진단으로 남겼고 계정 로그아웃으로 해석하지 않습니다.

명령 자식의 로컬 RPC·agentapi와 hook 자식의 환경은 다릅니다. CSRF·환경 전체는 저장하지 않으며, bridge는 자체 대화 조회와 고정 메시지 1회만 허용합니다. CLI 버전·실증 결과·제한은 [실증 기록](docs/evidence/phase0/RESULTS.md)에 있습니다.

`--during-work`는 총 fixture 입력 4개로 전송 직전 native RUNNING·원래 전체 응답/후속 답변의 순서·한글 초안 보존/원문 제출을 확인합니다. 상태가 먼저 바뀌면 전송 전에 멈추며 재시도하지 않습니다. 통과 범위는 도구 없는 응답 생성 중 전달이며, 권한·질문·배경 작업과 임의 사용자 pane 참여는 별도입니다.

저장 후보는 별도 `spikes/store/` 모듈의 modernc.org/sqlite v1.61.1입니다. 합성 임시 DB의 트랜잭션/제약·WAL snapshot·동시 claim·프로세스 종료 복구를 검사합니다. `make test vet`에 이 모듈도 포함되며, `make store-cgo-free`는 CGo를 끄고 검증합니다. 제품 스키마와 저장 계층은 아직 구현하지 않았습니다.

## TUI 실증 화면

```sh
go -C spikes/tui mod tidy
go -C spikes/tui run .
```

이 화면은 데모 자료를 사용하며 실제 에이전트에 연결하지 않습니다. 한글 입력·여러 줄 편집·붙여넣기·화면 갱신·크기 변경·스크롤·포커스를 확인하기 위한 프로토타입입니다.

메시지 미리보기는 F5로 실행할 수 있습니다. Ctrl+S·Ctrl+Enter도 유지하며 한글 두벌식 Ctrl+S 이벤트와 확장 키 프로토콜의 물리 S 키를 처리합니다. 2026-11-06 사용자 재확인에서 한글 상태의 F5·Ctrl+S 모두 정상입니다. Enter는 줄바꿈이고 붙여넣기는 제출되지 않습니다. Mac이 F5를 시스템 기능에 사용하면 Fn+F5를 사용합니다.

의존성을 받은 뒤에는 `make build`로 두 실행 파일을 만들고 `./bin/wmux-tui`로 실행할 수 있습니다. `make test`와 `make vet`는 루트·TUI·저장 실증의 세 모듈을 검사합니다.

| 조작 | 기능 |
| --- | --- |
| Enter | 줄바꿈 |
| F5 / Ctrl+S / Ctrl+Enter | 작성 내용을 대화 기록에 추가하고 입력창 비우기. 실제 전송 없음 |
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

2026-11-06 사용자가 Ghostty에서 한글 조합 중 F3 왕복·여러 줄 붙여넣기·창 크기 변경 후 초안/커서/포커스에 이상 없음을 확인했습니다. F5·Ctrl+S 제출도 재확인됐습니다. 실제 IME 이벤트를 계측한 결과나 복사/스크롤·다른 환경 전체의 통과는 아닙니다.

실제 tmux 팝업·이동 실증은 사용자 서버와 분리된 임시 서버에 합성 입력 pane과 두 PTY 클라이언트를 만듭니다. 모델 호출은 없습니다.

```sh
python3 -B spikes/tmux/popup_probe.py --binary bin/wmux-tui --output /tmp/wmux-popup.json
python3 -B spikes/tmux/popup_probe.py --binary bin/wmux-tui --layout cross-session --output /tmp/wmux-popup-cross-session.json
python3 -B -m unittest discover -s spikes/tmux -p 'test_*.py'
```

tmux 3.5a에서 같은 window는 두 client, 다른 session의 이미 선택된 window는 세 client로 호출 client 한정 이동·왕복·초안/커서 보존을 확인했습니다. 다른 window를 선택하면 같은 session의 다른 client도 이동해 해당 경로는 차단합니다. callback 직전의 window 변경·link·PID 교체도 native 검사에서 거절합니다. `active-pane`과 원래 키 바인딩 문맥이 필요하며 session 전환은 session ID로만 한 뒤 `select-pane`을 실행합니다. `list-clients`나 기존 명령 대기열의 pane 표시만으로 이동을 확정하지 않고 새 물리 키 문맥·실제 입력으로 대조합니다. `--picker-result PATH`는 새 0600 파일에 선택 의도만 남기는 실증용 옵션입니다. 제품 탑 조회·전역 키 설치·다른 tmux 버전과 임의 window 이동은 별도입니다.

2026-11-06 확정한 기본안은 필요한 경우에만 grouped session을 만드는 방식입니다. 별도 실증으로 조건 분기를 확인합니다.

```sh
python3 -B spikes/tmux/grouped_window_probe.py --binary bin/wmux-tui --output /tmp/wmux-grouped-window.json
```

같은 window의 pane 이동과 단독 client의 window 이동은 보조 session을 만들지 않습니다. 다른 client가 붙어 있는 원본에서 window를 바꿔야 할 때 caller 전용 view를 만들고, 기존 window/pane/PID를 공유합니다. 직접 이동 직전 다른 client가 붙으면 native 조건이 이동을 막습니다. view는 caller가 사용하는 동안 재사용하며, caller가 떠나면 원본 존재·빈 view·소유 확인을 조건으로 정리합니다. 원본이 사라지거나 다른 client가 남으면 pane을 보존합니다. 원본으로 수동 복귀한 뒤의 빈 view 정리는 다음 관제 동작에서 확인했습니다. 한글 초안·편집 위치와 다른 client의 입력 대상도 보존됐습니다. [검증 결과](docs/evidence/phase0/tmux-conditional-navigation-current.json)의 16개 관측을 통과했고 모델 호출은 0회입니다. 원본에 다른 group 구성원이 없는 tmux 3.5a 실증이며, 제품 자동 설치/정리 daemon·사용자 hooks/설정·다른 버전 검증은 후속 단계입니다. 그룹의 window 목록은 공유됩니다.

[Phase 0 실증 기록](docs/evidence/phase0/RESULTS.md)에 통과·미실증·환경 제한을 구분해 기록합니다.

## 문서

- [요구사항](docs/REQUIREMENTS.md)
- [설계](docs/DESIGN.md)
- [구현 계획](docs/IMPLEMENT.md)
- [수동 검증](docs/MANUAL_TEST_CHECKLIST.md)
