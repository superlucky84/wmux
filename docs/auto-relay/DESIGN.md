# 토큰 한도 소진 자동 인계(Auto-Relay) 및 자동 승격 설계

- 기준 문서: [REQUIREMENTS.md](REQUIREMENTS.md) (`RQ-58`, `RQ-59`, `RQ-60`, `RQ-61`)
- 상위·연관 설계: [전체 설계](../DESIGN.md), [남은 한도 표시 설계](../usage-limits/DESIGN.md) (`DC-66`, `DC-67`), [인계·보고 대기 설계](../handoff-wait/DESIGN.md) (`DC-61`, `DC-62`)
- 상태: **설계 확정 · 구현 완료 (자동 검증 완료 · 실 CLI 수동 확인 대기)**

## 1. 결정 체크리스트 (DC-68 ~ DC-74)

- [x] **DC-68 — 관제탑 단위 opt-in 정책과 재시작 안전성**
  - **결정**: `auto_relay`와 `auto_promote`는 관제탑별 독립 opt-in 컬럼(기본 `0`)으로 둔다. 데몬 재시작 시 기존 안전 원칙(`automation_paused = 1`)이 그대로 적용되며, 사용자가 자동화를 재개하면 설정된 릴레이·승격 정책이 다시 동작한다. `auto_relay`를 켜는 시점(`auto_relay_enabled_at`) 이전의 오래된 한도 소진·유휴 상태에는 소급 적용하지 않는다.
  - **근거**: 기존 수동 관제탑의 예측 가능성과 재시작 일시정지 안전 계약을 깨지 않으면서 opt-in 사용자에게만 무인 동작을 제공한다.
  - **검증**: Phase 1 단위 테스트 (`TestRelayDefaultsOffAndNonRetroactive`), M-53.

- [x] **DC-69 — 릴레이 후보 선택과 한도 판정 기준**
  - **결정**:
    1. 후보 목록은 관제탑의 `relay_order`(별칭 JSON 배열)가 있으면 그 순서대로, 비어 있으면 ① 같은 `role`(비어 있지 않을 때) → ② 같은 `project_root` → ③ 관제탑 내 나머지 활성 멤버 순(화면 순번 우선)으로 구성한다.
    2. 후보 자격: 활성 멤버(`epoch > 0`), 현재 세션 제외, `Activity == ActivityIdle`, 진행 중인 미완료 `task_runs` 없음, 미확인 전달(`delivery_unknown`) 없음.
    3. 계정 충돌 방지: `usage_accounts.go`의 계정 묶음 기준으로 **소진된 원본 세션과 같은 계정으로 확인된 후보 세션은 제외**한다.
    4. 후보 여유 기준: 후보 세션의 알려진 계정 한도(`5h`·`weekly` 중 활성 윈도우의 최솟값)가 `max(relay_threshold_pct + 5, 10)%` 초과일 때 적격으로 본다. 단, 후보가 **다른 서비스**이고 아직 사용 이력이 없어 한도가 미관측(초기 유휴 상태)인 경우, 사용자가 `relay_order`에 명시한 후보라면 선택을 허용한다(단, 조회 결과 `0%` 또는 소진 오류로 알려진 후보는 제외).
    5. 원본 세션 선제 트리거 안전 규칙: 원본 세션의 계정 한도가 `unclear`, 조회 실패, 또는 30분 이상 오래된 값이면 **사전 선제 인계를 절대 발동하지 않는다**.
  - **근거**: 같은 계정의 다른 세션으로 넘기는 헛바퀴와 한도 조회 오류로 인한 오탐 전환을 막는다.
  - **검증**: Phase 1·2 단위 테스트 (`TestRelayCandidateSkipsSameExhaustedAccount`, `TestRelayIgnoresUnclearUsage`), M-53, M-54.

- [x] **DC-70 — 2중 한도 소진 감지 (사전 선제 + 사후 긴급)**
  - **결정**:
    1. **사전 선제(Proactive)**: 활성 작업(`accepted`/`started` 지시 보유) 중인 세션의 확인된 계정 한도 최솟값이 `relay_threshold_pct`(기본 `5%`, 허용 `1~30%`) 이하로 떨어지면 `relay_runs`에 `state = 'draining'` 레코드를 생성하고, 현재 세션에 **1회** 정리 요청을 보낸다(*"토큰 한도가 임계값 이하입니다. 현재 진행 상태를 요약해 다음 담당자 `<alias>`에게 `wmux handoff`로 인계해 주세요."*).
    2. 정리 유예 시간(`drain_timeout_sec`, 기본 `45초`) 안에 현재 세션이 `wmux handoff`를 실행하면 릴레이를 `completed_graceful`로 닫는다.
    3. 유예 시간이 지나도록 인계가 안 되거나, 그사이 세션이 `0%`·오류·유휴로 멈추면 **사후 긴급 인계**로 자동 승격한다.
    4. **사후 긴급(Reactive)**: 사전 단계를 거치지 않았더라도 ① 확인된 계정 한도가 `0%`이고 세션이 작업 중 `ActivityError` 또는 미완료 `ActivityIdle`로 멈춘 경우, 또는 ② `observe`가 transcript·오류·화면에서 서비스별 한도 초과 시그니처(`usage_limit_reached`, `hit your limit`, `usage limit reached`, `rate limit`, `quota exhausted` 등 정규화 패턴)를 감지한 경우 즉시 데몬이 긴급 인계 패키지를 조립해 후보 세션으로 새 지시를 등록한다.
    5. **전달 경로 호환**: 자동 릴레이로 생성되는 지시는 기존 `instructions.origin` CHECK 제약과 `sharing_enabled = 0` 관제탑 호환성을 유지하기 위해 `origin = 'user_relay'`, `condition_kind = 'immediate'`로 등록하고 `Handoff.Approved = true`, `Handoff.Relayed = true`, `Handoff.RelayID = <relay_id>`를 기록한다. 실행 직전 `automation_paused = 0`과 전달 가능 여부를 확인하며, `dispatch.go`의 `limitedSQL` 경로와 기존 안전 가드(pane 일치·유휴 확인·결과 불명 재전송 금지)를 그대로 따른다.
  - **근거**: 5% 시점 선제 인계는 에이전트 스스로 가장 깔끔한 인계서를 쓰게 해 주고, 사후 긴급 인계는 갑작스러운 0% 차단에서도 작업이 끊기지 않게 보장한다.
  - **검증**: Phase 2·6 단위 테스트 (`TestRelayProactiveDrainThenGracefulHandoff`, `TestRelayProactiveTimeoutEscalatesToEmergency`, `TestRelayReactiveOnLimitSignature`), M-53, M-54.

- [x] **DC-71 — 긴급 인계 패키지(Relay Pack) 조립 계약**
  - **결정**: 패키지 전체는 기존 `MaxPlanBody` 한도 이내로 자르며(`TruncateUTF8Bytes`), 고정 섹션 예산을 사용한다.
    1. **릴레이 헤더** (최대 512B): 원본 세션 별칭·서비스, 중단 사유(`5h 0%` / `weekly 3%` / `rate_limit`), 원본 지시 ID, 릴레이 회차(`#2/5`).
    2. **원래 지시** (최대 35%): 원본 지시의 `body` (앞부분 우선).
    3. **작업 공간 스냅샷** (최대 20%): 원본 세션의 `project_root`에서 읽기 전용 git 조회(2초 타임아웃) — 현재 브랜치, `git status --short`(최대 30줄), `git diff --stat`(최대 20줄). git 저장소가 아니거나 실패해도 경고 한 줄만 남기고 인계를 중단하지 않는다.
    4. **직전 진행 요약** (최대 35%): 원본 세션의 최신 `reply_snapshots` 내용(끝부분 우선 — 최근 결론과 오류 보존).
    5. **이어받기 및 다음 단계 지시** (최대 10%): 원본 지시에 남은 `Handoff.Steps`가 있으면 그대로 새 지시의 `Handoff.Steps`로 이관하고, 새 지시 ID 기준으로 `wmux handoff --for <new_id>` 또는 `wmux report --for <new_id>` 안내를 자동 첨부한다.
    - **시크릿 보호**: 파일 본문이나 전체 `git diff` 패치는 넣지 않으며, `.env*`·`*.pem`·`*.key` 등 민감 파일은 파일명 목록 외 어떠한 내용도 읽지 않는다.
  - **근거**: 다음 에이전트가 최소 토큰으로 정확한 작업 맥락을 이어받으면서 시크릿 유출과 프롬프트 폭증을 방지한다.
  - **검증**: Phase 2 단위 테스트 (`TestBuildRelayPackBudgetAndSections`, `TestBuildRelayPackWithoutGitRepo`), M-54.

- [x] **DC-72 — 자동 인계 승격 (Auto-Promote)**
  - **결정**:
    1. `auto_promote = 1`이고 `sharing_enabled = 1`, `automation_paused = 0`인 관제탑에서, 승인된 인계 체인(`Handoff.Approved == true`, `AwaitingHandoff() == true`)을 가진 지시가 다음 조건을 모두 만족할 때 데몬 주기가 자동 승격한다:
       - 지시 생성 이후 도착한 최신 `reply_snapshots`가 존재하고 비어 있지 않음.
       - 해당 세션이 `ActivityIdle`이고, 마지막 답변 캡처 후 `auto_promote_after_sec`(기본 `30초`, `5~3600초`) 이상 경과.
       - 세션에 권한 대기·질문 대기·오류가 없고, `ReplyAsksUser(content) == false` (`? 응답 대기` 아님).
       - `auto_promote_enabled_at` 이후 도착한 답변만 대상(소급 적용 금지).
    2. 승격 실행은 기존 [`PromoteReply`](file:///home/antigravity/superlucky84/wmux/internal/controller/handoff.go#L483) 트랜잭션을 재사용하되, 이벤트 종류를 `handoff.auto_promoted`로 기록해 수동 `p` 승격과 구분한다.
    3. `DC-61`의 "승격된 최종 보고 1회 대체" 계약을 그대로 유지한다.
  - **근거**: 기존 `PromoteReply`와 `ReplyAsksUser` 판정을 그대로 재사용해 중복 로직과 오승격 위험을 최소화한다.
  - **검증**: Phase 3 단위 테스트 (`TestAutoPromoteAdvancesChainWhenIdle`, `TestAutoPromoteSkipsWhenAskingUser`, `TestAutoPromoteRespectsEnabledAt`), M-55.

- [x] **DC-73 — 회로 차단기(Circuit Breaker)와 멱등성**
  - **결정**:
    1. 관제탑 컬럼: `relay_max_hops` (기본 `5`, `1~20`), `relay_max_duration_min` (기본 `180`, `10~1440`), `relay_max_failures` (기본 `3`, `1~10`).
    2. 하나의 원본 작업 뿌리(`root_instruction_id`)를 기준으로 연쇄 릴레이 횟수, 최초 시작 시각 기준 경과 시간, 연속 실패 횟수를 DB(`relay_runs`)에서 집계한다.
    3. 상한 도달 시 또는 후보 부재 시:
       - `relay_runs`에 `state = 'halted'`와 `halt_reason` (`max_hops` / `max_duration` / `max_failures` / `no_candidate`) 기록.
       - 관제탑의 `relay_halted_reason`을 설정하고, 가장 빠른 후보 계정의 `ResetsAt`이 있으면 함께 안내.
       - `relay.halted` 이벤트를 발생시켜 기존 `notify` 파이프라인으로 즉시 알림.
       - 사용자가 `wmux relay reset` 또는 `/relay`에서 재개하기 전까지 같은 뿌리 체인의 추가 자동 릴레이를 차단한다.
    4. **멱등성**: `relay_runs`에 `UNIQUE(source_instruction_id, trigger_key)` 제약을 두고 단일 DB 트랜잭션 안에서 확인·생성하므로, 데몬 재시작·다중 tick에서도 동일 지시가 중복 인계되지 않는다.
    5. **원본 지시 마감**: 긴급 인계로 새 지시가 생성되면 원본 지시의 `Handoff.Next`에 새 지시 ID를 연결하고 `relay_superseded = 1` 상태로 닫아, 원본 세션이 나중에 뒤늦게 깨어나도 중복 인계/보고가 일어나지 않게 한다.
  - **근거**: 무인 자동화에서 가장 위험한 무한 루프·중복 전송을 DB 제약으로 원천 봉쇄한다.
  - **검증**: Phase 1·6 단위 테스트 (`TestRelayCircuitBreakerMaxHops`, `TestRelayCircuitBreakerMaxFailures`, `TestRelayIdempotentAcrossRestarts`), M-56.

- [x] **DC-74 — 선택적 자동 `launch` 폴백 (`auto_launch`, Phase 5)**
  - **결정**:
    1. 기본(`auto_launch = 0`)은 관제탑에 이미 참여 중인 유휴 후보 세션으로만 인계한다.
    2. `auto_launch = 1`이고 `relay_launch_providers`(예: `["codex", "claude"]`)가 설정된 관제탑에서 기존 유휴 후보가 없을 때, `daemon/launch.go`를 통해 소진되지 않은 다음 서비스의 세션을 원본 세션의 `project_root`에 1개 자동 기동한다.
    3. 새 세션이 초대·준비되면(`ActivityIdle`) 보류 중이던 긴급 인계 패키지를 전달한다. 기동이 `LaunchWait` 내에 실패하면 실패 카운트를 올리고 다음 서비스로 폴백하거나 회로 차단기 규칙에 따라 정지한다.
  - **근거**: 1단계 MVP의 핵심(참여 중인 세션 간 릴레이)을 먼저 안정화하고, 자동 기동은 opt-in 확장 Phase로 분리해 리스크를 격리한다.
  - **검증**: Phase 5 단위 테스트 (`TestRelayAutoLaunchFallbackWhenNoIdlePeer`), M-57.

## 2. 데이터 모델 (`0018_auto_relay.sql`)

### `controllers` 테이블 추가 컬럼
```sql
ALTER TABLE controllers ADD COLUMN auto_relay INTEGER NOT NULL DEFAULT 0 CHECK (auto_relay IN (0, 1));
ALTER TABLE controllers ADD COLUMN auto_relay_enabled_at TEXT;
ALTER TABLE controllers ADD COLUMN relay_threshold_pct INTEGER NOT NULL DEFAULT 5 CHECK (relay_threshold_pct BETWEEN 1 AND 30);
ALTER TABLE controllers ADD COLUMN relay_drain_timeout_sec INTEGER NOT NULL DEFAULT 45 CHECK (relay_drain_timeout_sec BETWEEN 10 AND 300);
ALTER TABLE controllers ADD COLUMN relay_order TEXT NOT NULL DEFAULT '[]'; -- JSON array of session aliases
ALTER TABLE controllers ADD COLUMN relay_max_hops INTEGER NOT NULL DEFAULT 5 CHECK (relay_max_hops BETWEEN 1 AND 20);
ALTER TABLE controllers ADD COLUMN relay_max_duration_min INTEGER NOT NULL DEFAULT 180 CHECK (relay_max_duration_min BETWEEN 10 AND 1440);
ALTER TABLE controllers ADD COLUMN relay_max_failures INTEGER NOT NULL DEFAULT 3 CHECK (relay_max_failures BETWEEN 1 AND 10);
ALTER TABLE controllers ADD COLUMN relay_halted_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE controllers ADD COLUMN relay_auto_launch INTEGER NOT NULL DEFAULT 0 CHECK (relay_auto_launch IN (0, 1));
ALTER TABLE controllers ADD COLUMN relay_launch_providers TEXT NOT NULL DEFAULT '[]'; -- JSON array of provider names

ALTER TABLE controllers ADD COLUMN auto_promote INTEGER NOT NULL DEFAULT 0 CHECK (auto_promote IN (0, 1));
ALTER TABLE controllers ADD COLUMN auto_promote_after_sec INTEGER NOT NULL DEFAULT 30 CHECK (auto_promote_after_sec BETWEEN 5 AND 3600);
ALTER TABLE controllers ADD COLUMN auto_promote_enabled_at TEXT;
```

### `relay_runs` 테이블
```sql
CREATE TABLE relay_runs (
    relay_id              TEXT PRIMARY KEY,
    controller_id         TEXT NOT NULL REFERENCES controllers(controller_id),
    root_instruction_id   TEXT NOT NULL,
    source_instruction_id TEXT NOT NULL,
    source_session_id     TEXT NOT NULL,
    target_session_id     TEXT NOT NULL DEFAULT '',
    target_instruction_id TEXT NOT NULL DEFAULT '',
    trigger_kind          TEXT NOT NULL CHECK (trigger_kind IN ('proactive_threshold', 'reactive_zero', 'reactive_limit_error', 'drain_timeout')),
    trigger_key           TEXT NOT NULL,
    trigger_detail        TEXT NOT NULL DEFAULT '',
    state                 TEXT NOT NULL CHECK (state IN ('draining', 'launching', 'relayed', 'completed_graceful', 'halted', 'failed')),
    hop_number            INTEGER NOT NULL DEFAULT 1,
    halt_reason           TEXT NOT NULL DEFAULT '',
    created_at            TEXT NOT NULL,
    updated_at            TEXT NOT NULL,
    UNIQUE(source_instruction_id, trigger_key)
);
CREATE INDEX idx_relay_runs_controller_root ON relay_runs(controller_id, root_instruction_id, created_at);
```

## 3. 데몬 실행 루프 통합

[`internal/daemon/daemon.go`](file:///home/antigravity/superlucky84/wmux/internal/daemon/daemon.go#L382-L411)의 기존 주기 순서를 유지하면서 릴레이·자동 승격 단계를 끼워 넣는다.

1. `d.observe(pass)` — 각 세션 상태·답변·한도 초과 시그니처 관측
2. `d.svc.ExpireHeld(pass, now)` — 만료된 보류 인계 정리
3. `d.svc.AutoCompleteReady(pass, now, d.startedAt)` — opt-in 유휴 자동 완료
4. **[신규] `d.svc.AutoPromoteReady(pass, now, d.startedAt)`** — opt-in 자동 인계 승격 (`DC-72`)
5. **[신규] `d.evaluateRelays(pass, now)`** — opt-in 2중 한도 소진 감지 · 드레인 만료 승격 · 긴급 인계 패키지 생성 · 회로 차단기 검사 (`DC-69`, `DC-70`, `DC-71`, `DC-73`, `DC-74`)
   - 한도 정보는 `d.usage(pass, usageParams{Fresh: false})` 캐시에서 **비차단**으로 읽는다(`auto_relay`가 켜진 활성 관제탑이 있을 때만 주기적으로 백그라운드 갱신 트리거, 기존 45초 타임아웃과 동시 1회 제한 유지).
6. `dispatcher.RunOnce(pass)` — 생성된 `auto_relay` / `auto_promoted` 지시를 실제 대상으로 안전하게 전달
7. `d.notifyNew(pass)` — `relay.draining`, `relay.completed`, `relay.halted`, `handoff.auto_promoted` 이벤트 알림 발송

## 4. RPC · CLI · TUI 계약

### 데몬 RPC 메서드 (`internal/daemon/handler.go`)
- `relay.status {controller_id}` → 현재 관제탑의 `RelayConfig`, 최근 `relay_runs` 목록, 현재 활성/차단 상태 반환
- `relay.config {controller_id, auto_relay?, threshold_pct?, drain_timeout_sec?, order?, max_hops?, max_duration_min?, max_failures?, auto_launch?, launch_providers?, auto_promote?, auto_promote_after_sec?}` → 검증 후 설정 갱신
- `relay.reset {controller_id}` → `relay_halted_reason` 해제 및 차단 상태 초기화

### CLI (`cmd/wmux/relay.go`)
- `wmux relay status [--tower ID] [--json]`
- `wmux relay on [--tower ID] [--threshold 5] [--order A,B,C] [--auto-promote] [--auto-launch codex,claude]`
- `wmux relay off [--tower ID]`
- `wmux relay config [--tower ID] [--threshold N] [--order A,B,C] [--max-hops N] [--max-duration M] [--max-failures N] [--auto-promote on|off] [--auto-promote-after S]`
- `wmux relay reset [--tower ID]`

### TUI (`internal/tui/relay.go`)
- 명령 팔레트(`Ctrl+K`)와 슬래시 명령 `/relay`로 릴레이 설정·상태 패널을 연다.
- 패널에서 1키로 `Auto-Relay` 켜기/끄기, `Auto-Promote` 켜기/끄기, 임계값 조절, 릴레이 순서 편집, 차단 해제(`reset`)를 수행한다.
- 관제탑 머리줄: `auto_relay` 활성 시 `릴레이 ON`, 정리 중이면 `릴레이 정리 중`, 회로 차단기 정지 시 `⚠ 릴레이 정지`를 기존 폭 우선순위 규칙(좁은 창에서 밀려나지 않게)에 맞춰 표시한다.

## 5. 운영 정책과 보안

- **비밀 정보 보호**: 긴급 인계 패키지는 `git status --short`와 `git diff --stat`만 읽고 파일 내용·환경변수·토큰은 절대 읽지 않는다.
- **기존 알림 보안 유지**: 데스크톱/tmux 알림에는 세션 별칭과 사건(`Claude → Codex 자동 인계`, `릴레이 정지: 남은 후보 없음`)만 표시하고 답변 원문은 포함하지 않는다.
- **기존 계약 비파괴**: `auto_relay == 0 && auto_promote == 0`이면 `evaluateRelays`와 `AutoPromoteReady`는 DB 조회 1회 후 즉시 반환해 기존 경로에 부하와 부작용이 없다.
