# Phase 1 실증 기록

- 일자: 2026-11-28
- 상태: Phase 1 종료. 가짜 provider와 임시 폴더로만 검증했다. 실제 provider·tmux 서버·사용자 설정은 쓰지 않았고 외부 provider 입력·응답은 0/0이다.
- 환경: macOS arm64, Go 1.27.3, 루트 모듈 go 1.26.0, `modernc.org/sqlite v1.61.1`(libc v1.79.0), `golang.org/x/sys v0.49.0`.
- 기준 설계: [DESIGN 7·8·9·12절](../../DESIGN.md#12-데이터와-복구), 계획: [IMPLEMENT Phase 1](../../IMPLEMENT.md#phase-1--관제-실행부저장통신-계약-완료2026-11-28).

## 무엇을 만들었나

| 경로 | 내용 |
| --- | --- |
| `internal/store/` | 상태 폴더·DB 파일 권한 확인, SQLite 열기(WAL·foreign key·synchronous FULL·쓰기 연결 하나), migration 기록, 스키마 v1(`schema/0001_init.sql`), 관제탑별 초안 파일 |
| `internal/controller/` | 관제탑·세션·가입 세대, 관측·작업 실행·답변 스냅샷·완료 판정, 지시·조건·대기열, 전송 담당자와 재시작 복구, 스냅샷·이벤트 조회 |
| `internal/providers/` | DESIGN 5.1절의 공통 계약(책임별 인터페이스, 능력 수준 `verified`·`limited`·`unsupported`·`unknown`), `fake/` 가짜 provider |
| `internal/transport/` | 사용자 전용 Unix socket, 줄 단위 JSON 프레임(버전 1), 같은 사용자 확인, 연결별 이벤트 이어 받기, 클라이언트의 순번 공백 감지와 재동기화 |
| `internal/daemon/` | 시작 시 복구 → socket → 전송 주기. 요청 처리와 출처 결정, 상태 보고 |
| `cmd/wmux/` | `daemon run`, `daemon status`, `tower create`, `tower list` |

## 검증 결과

| 패키지 | 검사(최상위/하위) | 주요 관측 |
| --- | --- | --- |
| `internal/store` | 10 / 0 | 0700·0600 생성, 심볼릭 링크·다른 소유자·열린 권한 거부와 기존 권한 보존, 재열기 멱등, 새 스키마 거부 때 파일 무변경, 상태 CHECK·가입 하나·미정 시도 하나·이벤트 순번 재사용 없음, 초안 0600·원자적 교체·탑별 분리·경로 조작 거부 |
| `internal/controller` | 35 / 9 | 별칭은 탑 안의 살아 있는 세션 하나, 이전 세대·다른 탑 요청 거절, 결합 변화 보고, 제외 시 보류와 재초대 비재개, 동시 재초대 8개 중 1개 성공, 중복 관측 효과 한 번·내용 충돌 거부, idle만으로 완료 없음, 응답 종료와 완료 구분, 답변 뒤 직접 입력 시 완료 거부, 사용자 확인의 불명 기록, 스냅샷 불변, 완료 규칙은 완료를 기다림, 자료 고정, 완료와 규칙 자료의 한 트랜잭션(실패 주입 뒤 부분 저장 0), 공유 OFF의 자율 메시지 무효화, 수정 버전 충돌, 전송 결과 불명 5종의 재전송 0, 재시작 복구 4경우의 재전송 0, 동시 전송 6회에 지시당 제출 1회, DB만으로 대기열·규칙 복원 |
| `internal/transport` | 7 / 0 | socket 0600, 두 번째 데몬 거부, 오래된 socket만 교체(다른 파일은 보존), hello 전 요청 거부, 다른 버전 오류 뒤 연결 종료, 다른 사용자 거부, 빠진 이벤트 뒤 스냅샷 재동기화와 중복 없는 이어 받기, 재연결 뒤 이어 받기 |
| `internal/daemon` | 5 / 0 | 클라이언트·메인 실행부 없이 전송 계속, 본문의 `origin` 거부, 메인 없이 규칙 실행, 이벤트가 commit 순서로 빠짐없이 도착, 재시작 시 모든 탑 일시정지와 진행 중 시도의 `delivery_unknown`·재전송 0, 다른 탑 지시가 초안을 바꾸지 않음 |
| `cmd/wmux` | 1 / 0 (기존 1 별도) | 데몬 없을 때 안내, 데몬을 통한 탑 생성·목록·상태 |

- `go test -race -count=1 ./...`와 `make test`(`spikes/tui`, `spikes/store` 포함), `make vet`, `CGO_ENABLED=0 go test ./internal/...` 모두 통과했다.
- 반복 실행: `internal/transport` race 30회, `internal/daemon` race 10회, `internal/controller`·`internal/store` race 10회 통과.
- 실제 바이너리: 임시 `WMUX_HOME`에서 `daemon run`(백그라운드) → `tower create`·`tower list` → SIGINT 종료 뒤 socket 제거 → 다시 실행 뒤 `daemon status`에 `자동화 일시정지(restart)` → SIGTERM 정상 종료. 폴더 0700, DB·WAL·SHM·socket 0600을 확인했다.

## 도중에 찾아 고친 것

- 클라이언트 위치 경합. 서버는 hello 응답 직후 이벤트를 보내는데 클라이언트가 응답을 받은 뒤에야 위치를 정해서, 읽기 루프가 이벤트를 먼저 처리하면 공백으로 오판했다(전체 실행에서 한 번 재현). hello 응답을 받는 자리에서 이벤트와 같은 잠금 안에 위치를 정하도록 고쳤다.
- 재동기화 중 이벤트 손실 가능성. 새 스냅샷을 받는 동안 도착한 이벤트를 버퍼에 모았다가 스냅샷 이후 연속된 것만 순서대로 넘기도록 고쳤다.
- 종료 때 진행 중 트랜잭션 취소. 종료 신호가 전송 처리 중간에 DB 트랜잭션을 취소해 오류로 끝났다(반복 실행에서 재현). 종료는 처리 사이에서만 확인하고 처리는 끝까지 마친다. 제출 시간은 전송 담당자의 시간 제한으로 묶인다.
- 테스트 자체의 오류 3건(빠진 준비 단계, 설계와 다른 기대 순서, 테스트의 데이터 경합)은 테스트를 고쳤다.

## 범위 밖

- 실제 provider 어댑터, tmux 초대·결합, native 접수 조회는 Phase 2다. 재시작 복구 검사의 "중단"은 DB를 닫고 다시 여는 방식이며, 프로세스 강제 종료 뒤 commit 보존은 Phase 0 spike(`spikes/store`)의 근거를 따른다.
- 메인 에이전트 실행부(Phase 4), TUI 연결(Phase 3), 자동 시작·launchd(Phase 6)는 포함하지 않았다.
- 사용자 직접 확인은 Phase 8에서 한다.

```sh
go test -race -count=1 ./...
make test vet
CGO_ENABLED=0 go test ./internal/...
```
