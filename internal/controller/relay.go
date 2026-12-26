package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Defaults and bounds for opt-in auto-relay and auto-promote policies (docs/auto-relay/DESIGN.md, DC-68~DC-74).
const (
	DefaultRelayThresholdPct    = 5
	MinRelayThresholdPct        = 1
	MaxRelayThresholdPct        = 30
	DefaultRelayDrainTimeoutSec = 45
	MinRelayDrainTimeoutSec     = 10
	MaxRelayDrainTimeoutSec     = 300
	DefaultRelayMaxHops         = 5
	MinRelayMaxHops             = 1
	MaxRelayMaxHops             = 20
	DefaultRelayMaxDurationMin  = 180
	MinRelayMaxDurationMin      = 10
	MaxRelayMaxDurationMin      = 1440
	DefaultRelayMaxFailures     = 3
	MinRelayMaxFailures         = 1
	MaxRelayMaxFailures         = 10
	DefaultAutoPromoteAfterSec  = 30
	MinAutoPromoteAfterSec      = 5
	MaxAutoPromoteAfterSec      = 3600
	MinRelayCandidateFloorPct   = 10
	RelayCandidateMarginPct     = 5
)

// RelayTriggerKind classifies why an automatic relay run started.
type RelayTriggerKind string

const (
	RelayTriggerProactiveThreshold RelayTriggerKind = "proactive_threshold"
	RelayTriggerReactiveZero       RelayTriggerKind = "reactive_zero"
	RelayTriggerReactiveLimitError RelayTriggerKind = "reactive_limit_error"
	RelayTriggerDrainTimeout       RelayTriggerKind = "drain_timeout"
)

// RelayState tracks the lifecycle of one relay attempt.
type RelayState string

const (
	RelayStateDraining          RelayState = "draining"
	RelayStateLaunching         RelayState = "launching"
	RelayStateRelayed           RelayState = "relayed"
	RelayStateCompletedGraceful RelayState = "completed_graceful"
	RelayStateHalted            RelayState = "halted"
	RelayStateFailed            RelayState = "failed"
)

// RelayConfig holds a tower's opt-in auto-relay and auto-promote settings.
type RelayConfig struct {
	AutoRelay            bool     `json:"auto_relay"`
	AutoRelayEnabledAt   string   `json:"auto_relay_enabled_at,omitempty"`
	ThresholdPct         int      `json:"threshold_pct"`
	DrainTimeoutSec      int      `json:"drain_timeout_sec"`
	Order                []string `json:"order"`
	MaxHops              int      `json:"max_hops"`
	MaxDurationMin       int      `json:"max_duration_min"`
	MaxFailures          int      `json:"max_failures"`
	HaltedReason         string   `json:"halted_reason"`
	ResetAt              string   `json:"reset_at,omitempty"`
	AutoLaunch           bool     `json:"auto_launch"`
	LaunchProviders      []string `json:"launch_providers"`
	AutoPromote          bool     `json:"auto_promote"`
	AutoPromoteAfterSec  int      `json:"auto_promote_after_sec"`
	AutoPromoteEnabledAt string   `json:"auto_promote_enabled_at,omitempty"`
}

// RelayConfigPatch applies partial updates to a tower's RelayConfig.
type RelayConfigPatch struct {
	AutoRelay           *bool     `json:"auto_relay,omitempty"`
	ThresholdPct        *int      `json:"threshold_pct,omitempty"`
	DrainTimeoutSec     *int      `json:"drain_timeout_sec,omitempty"`
	Order               *[]string `json:"order,omitempty"`
	MaxHops             *int      `json:"max_hops,omitempty"`
	MaxDurationMin      *int      `json:"max_duration_min,omitempty"`
	MaxFailures         *int      `json:"max_failures,omitempty"`
	AutoLaunch          *bool     `json:"auto_launch,omitempty"`
	LaunchProviders     *[]string `json:"launch_providers,omitempty"`
	AutoPromote         *bool     `json:"auto_promote,omitempty"`
	AutoPromoteAfterSec *int      `json:"auto_promote_after_sec,omitempty"`
}

// RelayRun is one persisted relay attempt in relay_runs.
type RelayRun struct {
	RelayID             string           `json:"relay_id"`
	ControllerID        string           `json:"controller_id"`
	RootInstructionID   string           `json:"root_instruction_id"`
	SourceInstructionID string           `json:"source_instruction_id"`
	SourceSessionID     string           `json:"source_session_id"`
	TargetSessionID     string           `json:"target_session_id,omitempty"`
	TargetInstructionID string           `json:"target_instruction_id,omitempty"`
	PromptInstructionID string           `json:"prompt_instruction_id,omitempty"`
	TriggerKind         RelayTriggerKind `json:"trigger_kind"`
	TriggerKey          string           `json:"trigger_key"`
	TriggerDetail       string           `json:"trigger_detail,omitempty"`
	State               RelayState       `json:"state"`
	HopNumber           int              `json:"hop_number"`
	HaltReason          string           `json:"halt_reason,omitempty"`
	CreatedAt           string           `json:"created_at"`
	UpdatedAt           string           `json:"updated_at"`
}

// RelayStatus summarizes a tower's relay policy and recent relay history.
type RelayStatus struct {
	ControllerID    string      `json:"controller_id"`
	Config          RelayConfig `json:"config"`
	RecentRuns      []RelayRun  `json:"recent_runs"`
	ActiveDraining  int         `json:"active_draining,omitempty"`
	ActiveLaunching int         `json:"active_launching,omitempty"`
}

// SessionUsageHint carries daemon-observed quota state for one session into pure candidate selection.
type SessionUsageHint struct {
	SessionID    string
	AccountKey   string  // non-empty when the session's account is identified; matching keys mean same account
	Known        bool    // true only when an up-to-date, unambiguous reading exists
	MinRemaining float64 // lowest remaining percent across active windows (0..100)
	Exhausted    bool    // true when observed at 0% or rate-limited
	ResetsAt     string  // earliest known reset timestamp (optional, informational)
}

// RelayCandidateResult reports the chosen candidate session (if any) and why others were skipped.
type RelayCandidateResult struct {
	Candidate   SessionSummary
	Found       bool
	SkipReasons map[string]string
}

// CircuitBreakerStatus reports whether a relay chain has tripped any safety limit (DC-73).
type CircuitBreakerStatus struct {
	Tripped             bool
	Reason              string // "max_hops", "max_duration", or "max_failures"
	Hops                int
	ConsecutiveFailures int
	Elapsed             time.Duration
	AlreadyCounted      bool
}

// RecordRelayRunRequest inserts one idempotent relay_runs record keyed by (source_instruction_id, trigger_key).
type RecordRelayRunRequest struct {
	ControllerID        string
	RootInstructionID   string
	SourceInstructionID string
	SourceSessionID     string
	TargetSessionID     string
	TriggerKind         RelayTriggerKind
	TriggerKey          string
	TriggerDetail       string
	State               RelayState
	HopNumber           int
}

// EmergencyRelayRequest atomically supersedes a source instruction and registers a relayed instruction on target.
type EmergencyRelayRequest struct {
	ControllerID        string
	SourceInstructionID string
	Source              SessionRef
	TargetAlias         string
	TriggerKind         RelayTriggerKind
	TriggerKey          string
	TriggerDetail       string
	Body                string
}

// EmergencyRelayResult describes the outcome of ExecuteEmergencyRelay.
type EmergencyRelayResult struct {
	RelayRun          RelayRun
	Created           bool
	NewInstructionID  string
	TargetSessionID   string
	TargetAlias       string
	AlreadySuperseded bool
}

// HaltRelayRequest records a halt on the tower and optionally appends a halted relay_runs entry (DC-73 #3).
type HaltRelayRequest struct {
	ControllerID        string
	RelayID             string
	RootInstructionID   string
	SourceInstructionID string
	SourceSessionID     string
	TriggerKind         RelayTriggerKind
	HaltReason          string
	Detail              string
}

func validLaunchProvider(name string) bool {
	switch name {
	case "codex", "claude", "antigravity":
		return true
	}
	return false
}

func normalizeStringList(items []string, lower bool) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, raw := range items {
		item := strings.TrimSpace(raw)
		if lower {
			item = strings.ToLower(item)
		}
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

func relayConfigTx(tx *sql.Tx, controllerID string) (RelayConfig, error) {
	var cfg RelayConfig
	var autoRelay, autoLaunch, autoPromote int
	var enabledAt, resetAt, promoteEnabledAt sql.NullString
	var orderJSON, launchJSON string
	err := tx.QueryRow(`SELECT auto_relay, auto_relay_enabled_at, relay_threshold_pct, relay_drain_timeout_sec,
relay_order, relay_max_hops, relay_max_duration_min, relay_max_failures, coalesce(relay_halted_reason, ''),
relay_reset_at, relay_auto_launch, relay_launch_providers, auto_promote, auto_promote_after_sec, auto_promote_enabled_at
FROM controllers WHERE controller_id = ? AND deleted_at IS NULL`, controllerID).Scan(
		&autoRelay, &enabledAt, &cfg.ThresholdPct, &cfg.DrainTimeoutSec,
		&orderJSON, &cfg.MaxHops, &cfg.MaxDurationMin, &cfg.MaxFailures, &cfg.HaltedReason,
		&resetAt, &autoLaunch, &launchJSON, &autoPromote, &cfg.AutoPromoteAfterSec, &promoteEnabledAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return RelayConfig{}, fmt.Errorf("%w: controller %q", ErrNotFound, controllerID)
	}
	if err != nil {
		return RelayConfig{}, err
	}
	cfg.AutoRelay = autoRelay == 1
	cfg.AutoLaunch = autoLaunch == 1
	cfg.AutoPromote = autoPromote == 1
	if enabledAt.Valid {
		cfg.AutoRelayEnabledAt = enabledAt.String
	}
	if resetAt.Valid {
		cfg.ResetAt = resetAt.String
	}
	if promoteEnabledAt.Valid {
		cfg.AutoPromoteEnabledAt = promoteEnabledAt.String
	}
	cfg.Order = []string{}
	if orderJSON != "" {
		if err := json.Unmarshal([]byte(orderJSON), &cfg.Order); err != nil {
			return RelayConfig{}, fmt.Errorf("decode relay_order: %w", err)
		}
	}
	cfg.LaunchProviders = []string{}
	if launchJSON != "" {
		if err := json.Unmarshal([]byte(launchJSON), &cfg.LaunchProviders); err != nil {
			return RelayConfig{}, fmt.Errorf("decode relay_launch_providers: %w", err)
		}
	}
	return cfg, nil
}

// RelayConfig returns the current auto-relay and auto-promote settings for a tower.
func (s *Service) RelayConfig(ctx context.Context, controllerID string) (RelayConfig, error) {
	var cfg RelayConfig
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		cfg, err = relayConfigTx(tx, controllerID)
		return err
	})
	return cfg, err
}

// RelayStatus returns a tower's relay settings and up to limit recent relay runs.
func (s *Service) RelayStatus(ctx context.Context, controllerID string, limit int) (RelayStatus, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var st RelayStatus
	err := s.tx(ctx, func(tx *sql.Tx) error {
		cfg, err := relayConfigTx(tx, controllerID)
		if err != nil {
			return err
		}
		st = RelayStatus{ControllerID: controllerID, Config: cfg, RecentRuns: []RelayRun{}}
		rows, err := tx.Query(`SELECT relay_id, controller_id, root_instruction_id, source_instruction_id, source_session_id,
target_session_id, target_instruction_id, prompt_instruction_id, trigger_kind, trigger_key, trigger_detail, state, hop_number, halt_reason,
created_at, updated_at FROM relay_runs WHERE controller_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?`, controllerID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RelayRun
			if err := rows.Scan(&r.RelayID, &r.ControllerID, &r.RootInstructionID, &r.SourceInstructionID, &r.SourceSessionID,
				&r.TargetSessionID, &r.TargetInstructionID, &r.PromptInstructionID, &r.TriggerKind, &r.TriggerKey, &r.TriggerDetail, &r.State,
				&r.HopNumber, &r.HaltReason, &r.CreatedAt, &r.UpdatedAt); err != nil {
				return err
			}
			st.RecentRuns = append(st.RecentRuns, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := tx.QueryRow(`SELECT count(*) FROM relay_runs WHERE controller_id = ? AND state = 'draining'`, controllerID).Scan(&st.ActiveDraining); err != nil {
			return err
		}
		if err := tx.QueryRow(`SELECT count(*) FROM relay_runs WHERE controller_id = ? AND state = 'launching'`, controllerID).Scan(&st.ActiveLaunching); err != nil {
			return err
		}
		return nil
	})
	return st, err
}

// ConfigureRelay validates and updates a tower's opt-in auto-relay and auto-promote settings (DC-68).
func (s *Service) ConfigureRelay(ctx context.Context, controllerID string, patch RelayConfigPatch) (RelayConfig, error) {
	if patch.ThresholdPct != nil && (*patch.ThresholdPct < MinRelayThresholdPct || *patch.ThresholdPct > MaxRelayThresholdPct) {
		return RelayConfig{}, fmt.Errorf("%w: 선제 인계 임계값은 %d~%d%% 범위여야 합니다", ErrInvalid, MinRelayThresholdPct, MaxRelayThresholdPct)
	}
	if patch.DrainTimeoutSec != nil && (*patch.DrainTimeoutSec < MinRelayDrainTimeoutSec || *patch.DrainTimeoutSec > MaxRelayDrainTimeoutSec) {
		return RelayConfig{}, fmt.Errorf("%w: 정리 유예 시간은 %d~%d초 범위여야 합니다", ErrInvalid, MinRelayDrainTimeoutSec, MaxRelayDrainTimeoutSec)
	}
	if patch.MaxHops != nil && (*patch.MaxHops < MinRelayMaxHops || *patch.MaxHops > MaxRelayMaxHops) {
		return RelayConfig{}, fmt.Errorf("%w: 최대 릴레이 횟수는 %d~%d회 범위여야 합니다", ErrInvalid, MinRelayMaxHops, MaxRelayMaxHops)
	}
	if patch.MaxDurationMin != nil && (*patch.MaxDurationMin < MinRelayMaxDurationMin || *patch.MaxDurationMin > MaxRelayMaxDurationMin) {
		return RelayConfig{}, fmt.Errorf("%w: 최대 릴레이 시간은 %d~%d분 범위여야 합니다", ErrInvalid, MinRelayMaxDurationMin, MaxRelayMaxDurationMin)
	}
	if patch.MaxFailures != nil && (*patch.MaxFailures < MinRelayMaxFailures || *patch.MaxFailures > MaxRelayMaxFailures) {
		return RelayConfig{}, fmt.Errorf("%w: 최대 연속 실패 횟수는 %d~%d회 범위여야 합니다", ErrInvalid, MinRelayMaxFailures, MaxRelayMaxFailures)
	}
	if patch.AutoPromoteAfterSec != nil && (*patch.AutoPromoteAfterSec < MinAutoPromoteAfterSec || *patch.AutoPromoteAfterSec > MaxAutoPromoteAfterSec) {
		return RelayConfig{}, fmt.Errorf("%w: 자동 승격 대기 시간은 %d~%d초 범위여야 합니다", ErrInvalid, MinAutoPromoteAfterSec, MaxAutoPromoteAfterSec)
	}
	var launchProviders []string
	if patch.LaunchProviders != nil {
		launchProviders = normalizeStringList(*patch.LaunchProviders, true)
		for _, p := range launchProviders {
			if !validLaunchProvider(p) {
				return RelayConfig{}, fmt.Errorf("%w: 자동 기동 대상 서비스 %q은(는) 지원하지 않습니다 (codex, claude, antigravity)", ErrInvalid, p)
			}
		}
	}

	var updated RelayConfig
	err := s.tx(ctx, func(tx *sql.Tx) error {
		cur, err := relayConfigTx(tx, controllerID)
		if err != nil {
			return err
		}
		now := s.stamp()
		next := cur

		if patch.AutoRelay != nil {
			next.AutoRelay = *patch.AutoRelay
			if next.AutoRelay {
				if !cur.AutoRelay || cur.AutoRelayEnabledAt == "" {
					next.AutoRelayEnabledAt = now
				}
			} else {
				next.AutoRelayEnabledAt = ""
			}
		}
		if patch.ThresholdPct != nil {
			next.ThresholdPct = *patch.ThresholdPct
		}
		if patch.DrainTimeoutSec != nil {
			next.DrainTimeoutSec = *patch.DrainTimeoutSec
		}
		if patch.Order != nil {
			next.Order = normalizeStringList(*patch.Order, false)
		}
		if patch.MaxHops != nil {
			next.MaxHops = *patch.MaxHops
		}
		if patch.MaxDurationMin != nil {
			next.MaxDurationMin = *patch.MaxDurationMin
		}
		if patch.MaxFailures != nil {
			next.MaxFailures = *patch.MaxFailures
		}
		if patch.AutoLaunch != nil {
			next.AutoLaunch = *patch.AutoLaunch
		}
		if patch.LaunchProviders != nil {
			next.LaunchProviders = launchProviders
		}
		if patch.AutoPromote != nil {
			next.AutoPromote = *patch.AutoPromote
			if next.AutoPromote {
				if !cur.AutoPromote || cur.AutoPromoteEnabledAt == "" {
					next.AutoPromoteEnabledAt = now
				}
			} else {
				next.AutoPromoteEnabledAt = ""
			}
		}
		if patch.AutoPromoteAfterSec != nil {
			next.AutoPromoteAfterSec = *patch.AutoPromoteAfterSec
		}

		orderBytes, err := json.Marshal(next.Order)
		if err != nil {
			return err
		}
		launchBytes, err := json.Marshal(next.LaunchProviders)
		if err != nil {
			return err
		}
		var enabledAt, promoteAt any
		if next.AutoRelayEnabledAt != "" {
			enabledAt = next.AutoRelayEnabledAt
		}
		if next.AutoPromoteEnabledAt != "" {
			promoteAt = next.AutoPromoteEnabledAt
		}
		autoRelayFlag, autoLaunchFlag, autoPromoteFlag := 0, 0, 0
		if next.AutoRelay {
			autoRelayFlag = 1
		}
		if next.AutoLaunch {
			autoLaunchFlag = 1
		}
		if next.AutoPromote {
			autoPromoteFlag = 1
		}
		if _, err := tx.Exec(`UPDATE controllers SET
auto_relay = ?, auto_relay_enabled_at = ?, relay_threshold_pct = ?, relay_drain_timeout_sec = ?,
relay_order = ?, relay_max_hops = ?, relay_max_duration_min = ?, relay_max_failures = ?,
relay_auto_launch = ?, relay_launch_providers = ?,
auto_promote = ?, auto_promote_after_sec = ?, auto_promote_enabled_at = ?,
policy_generation = policy_generation + 1
WHERE controller_id = ?`,
			autoRelayFlag, enabledAt, next.ThresholdPct, next.DrainTimeoutSec,
			string(orderBytes), next.MaxHops, next.MaxDurationMin, next.MaxFailures,
			autoLaunchFlag, string(launchBytes),
			autoPromoteFlag, next.AutoPromoteAfterSec, promoteAt,
			controllerID); err != nil {
			return err
		}
		updated = next
		return s.event(tx, controllerID, "controller.relay_config", controllerID, map[string]any{
			"auto_relay":       next.AutoRelay,
			"threshold_pct":    next.ThresholdPct,
			"order":            next.Order,
			"auto_promote":     next.AutoPromote,
			"auto_launch":      next.AutoLaunch,
			"max_hops":         next.MaxHops,
			"max_duration_min": next.MaxDurationMin,
			"max_failures":     next.MaxFailures,
		})
	})
	return updated, err
}

// ResetRelay clears the tower's circuit-breaker halt state and records relay_reset_at so previously tripped
// hop/duration/failure counts do not immediately re-trip on the next tick (DC-73, H1).
func (s *Service) ResetRelay(ctx context.Context, controllerID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := relayConfigTx(tx, controllerID); err != nil {
			return err
		}
		now := s.stamp()
		if _, err := tx.Exec(`UPDATE controllers SET relay_halted_reason = '', relay_reset_at = ?,
policy_generation = policy_generation + 1 WHERE controller_id = ?`, now, controllerID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "controller.relay_reset", controllerID, map[string]any{
			"controller_id": controllerID,
			"reset_at":      now,
		})
	})
}

// SelectRelayCandidate chooses the next eligible idle session in a tower for auto-relay (DC-69).
// It skips the source session, any session sharing the source's exhausted account, non-idle or busy sessions,
// and sessions without sufficient quota headroom.
func SelectRelayCandidate(tower TowerSummary, source SessionSummary, cfg RelayConfig, hints map[string]SessionUsageHint, busySessions map[string]bool) RelayCandidateResult {
	res := RelayCandidateResult{SkipReasons: map[string]string{}}
	sourceHint := hints[source.SessionID]
	minHeadroom := float64(max(cfg.ThresholdPct+RelayCandidateMarginPct, MinRelayCandidateFloorPct))

	// Build prioritized candidate ordering.
	ordered := make([]SessionSummary, 0, len(tower.Sessions))
	inExplicitOrder := map[string]bool{}
	seen := map[string]bool{}
	byAlias := map[string]SessionSummary{}
	for _, s := range tower.Sessions {
		byAlias[s.Alias] = s
	}
	if len(cfg.Order) > 0 {
		for _, alias := range cfg.Order {
			if s, ok := byAlias[alias]; ok && !seen[s.SessionID] {
				ordered = append(ordered, s)
				seen[s.SessionID] = true
				inExplicitOrder[s.SessionID] = true
			}
		}
	} else {
		if source.Role != "" {
			for _, s := range tower.Sessions {
				if s.Role == source.Role && !seen[s.SessionID] {
					ordered = append(ordered, s)
					seen[s.SessionID] = true
				}
			}
		}
		if source.ProjectRoot != "" {
			for _, s := range tower.Sessions {
				if s.ProjectRoot == source.ProjectRoot && !seen[s.SessionID] {
					ordered = append(ordered, s)
					seen[s.SessionID] = true
				}
			}
		}
		for _, s := range tower.Sessions {
			if !seen[s.SessionID] {
				ordered = append(ordered, s)
				seen[s.SessionID] = true
			}
		}
	}

	for _, cand := range ordered {
		if cand.SessionID == source.SessionID {
			continue
		}
		if cand.Epoch == 0 {
			res.SkipReasons[cand.Alias] = "inactive"
			continue
		}
		if cand.PairingPending {
			res.SkipReasons[cand.Alias] = "pairing_pending"
			continue
		}
		if cand.Activity != ActivityIdle {
			res.SkipReasons[cand.Alias] = "not_idle:" + string(cand.Activity)
			continue
		}
		if busySessions[cand.SessionID] || (cand.TaskState != "" && cand.TaskState != TaskCompleted && cand.TaskState != TaskCancelled) {
			res.SkipReasons[cand.Alias] = "busy"
			continue
		}
		candHint := hints[cand.SessionID]
		if candHint.Exhausted {
			res.SkipReasons[cand.Alias] = "exhausted"
			continue
		}
		if sourceHint.AccountKey != "" && candHint.AccountKey != "" && sourceHint.AccountKey == candHint.AccountKey {
			res.SkipReasons[cand.Alias] = "same_exhausted_account"
			continue
		}
		if candHint.Known {
			if candHint.MinRemaining <= minHeadroom {
				res.SkipReasons[cand.Alias] = fmt.Sprintf("low_quota:%.0f%%", candHint.MinRemaining)
				continue
			}
			res.Candidate = cand
			res.Found = true
			return res
		}
		// Unknown quota on candidate: only allow when explicitly listed in relay_order and on a different provider (DC-69 #4).
		if inExplicitOrder[cand.SessionID] && cand.Provider != source.Provider {
			res.Candidate = cand
			res.Found = true
			return res
		}
		res.SkipReasons[cand.Alias] = "usage_unknown"
	}
	return res
}

// ResolveRootInstructionID finds the root instruction of a relay chain (or returns instructionID itself).
func (s *Service) ResolveRootInstructionID(ctx context.Context, controllerID, instructionID string) (string, error) {
	var root string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		root, err = resolveRootInstructionTx(tx, controllerID, instructionID)
		return err
	})
	return root, err
}

func resolveRootInstructionTx(tx *sql.Tx, controllerID, instructionID string) (string, error) {
	var root string
	err := tx.QueryRow(`SELECT root_instruction_id FROM relay_runs
WHERE controller_id = ? AND target_instruction_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`,
		controllerID, instructionID).Scan(&root)
	if errors.Is(err, sql.ErrNoRows) {
		return instructionID, nil
	}
	if err != nil {
		return "", err
	}
	return root, nil
}

// CheckCircuitBreaker checks hop count, elapsed chain duration, and consecutive failure count for a relay chain (DC-73).
func (s *Service) CheckCircuitBreaker(ctx context.Context, controllerID, rootInstructionID string, cfg RelayConfig, now time.Time) (CircuitBreakerStatus, error) {
	return s.CheckCircuitBreakerForSource(ctx, controllerID, rootInstructionID, "", cfg, now)
}

// CheckCircuitBreakerForSource is like CheckCircuitBreaker, without double-counting when escalating an already-started
// drain or launch run for escalatingSourceID.
func (s *Service) CheckCircuitBreakerForSource(ctx context.Context, controllerID, rootInstructionID, escalatingSourceID string, cfg RelayConfig, now time.Time) (CircuitBreakerStatus, error) {
	var st CircuitBreakerStatus
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		st, err = checkCircuitBreakerTx(tx, controllerID, rootInstructionID, escalatingSourceID, cfg, now)
		return err
	})
	return st, err
}

func checkCircuitBreakerTx(tx *sql.Tx, controllerID, rootInstructionID, escalatingSourceID string, cfg RelayConfig, now time.Time) (CircuitBreakerStatus, error) {
	var st CircuitBreakerStatus
	resetAt := cfg.ResetAt
	var dbReset sql.NullString
	if err := tx.QueryRow(`SELECT relay_reset_at FROM controllers WHERE controller_id = ?`, controllerID).Scan(&dbReset); err == nil && dbReset.Valid && dbReset.String > resetAt {
		resetAt = dbReset.String
	}
	var rows *sql.Rows
	var err error
	if resetAt != "" {
		rows, err = tx.Query(`SELECT source_instruction_id, state, created_at FROM relay_runs
WHERE controller_id = ? AND root_instruction_id = ? AND created_at >= ? ORDER BY created_at ASC, rowid ASC`,
			controllerID, rootInstructionID, resetAt)
	} else {
		rows, err = tx.Query(`SELECT source_instruction_id, state, created_at FROM relay_runs
WHERE controller_id = ? AND root_instruction_id = ? ORDER BY created_at ASC, rowid ASC`,
			controllerID, rootInstructionID)
	}
	if err != nil {
		return st, err
	}
	defer rows.Close()
	var firstAt time.Time
	var states []RelayState
	hopSources := map[string]bool{}
	for rows.Next() {
		var srcID string
		var state RelayState
		var created string
		if err := rows.Scan(&srcID, &state, &created); err != nil {
			return st, err
		}
		states = append(states, state)
		if firstAt.IsZero() {
			if parsed, err := time.Parse(time.RFC3339Nano, created); err == nil {
				firstAt = parsed
			}
		}
		if state == RelayStateDraining || state == RelayStateLaunching || state == RelayStateRelayed || state == RelayStateCompletedGraceful {
			hopSources[srcID] = true
		}
	}
	if err := rows.Err(); err != nil {
		return st, err
	}
	st.Hops = len(hopSources)
	for i := len(states) - 1; i >= 0; i-- {
		if states[i] == RelayStateFailed {
			st.ConsecutiveFailures++
			continue
		}
		break
	}
	if !firstAt.IsZero() {
		st.Elapsed = now.UTC().Sub(firstAt)
		if st.Elapsed < 0 {
			st.Elapsed = 0
		}
	}
	maxHops := cfg.MaxHops
	if maxHops <= 0 {
		maxHops = DefaultRelayMaxHops
	}
	maxDur := time.Duration(cfg.MaxDurationMin) * time.Minute
	if maxDur <= 0 {
		maxDur = time.Duration(DefaultRelayMaxDurationMin) * time.Minute
	}
	maxFailures := cfg.MaxFailures
	if maxFailures <= 0 {
		maxFailures = DefaultRelayMaxFailures
	}
	nextHops := st.Hops + 1
	if escalatingSourceID != "" && hopSources[escalatingSourceID] {
		st.AlreadyCounted = true
		nextHops = st.Hops
	}
	switch {
	case nextHops > maxHops:
		st.Tripped = true
		st.Reason = "max_hops"
	case !firstAt.IsZero() && st.Elapsed >= maxDur:
		st.Tripped = true
		st.Reason = "max_duration"
	case st.ConsecutiveFailures >= maxFailures:
		st.Tripped = true
		st.Reason = "max_failures"
	}
	return st, nil
}

// RecordRelayRun inserts a relay_runs record idempotently using UNIQUE(source_instruction_id, trigger_key) (DC-73).
func (s *Service) RecordRelayRun(ctx context.Context, req RecordRelayRunRequest) (RelayRun, bool, error) {
	var run RelayRun
	var created bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		run, created, err = recordRelayRunTx(tx, s, req)
		return err
	})
	return run, created, err
}

func recordRelayRunTx(tx *sql.Tx, s *Service, req RecordRelayRunRequest) (RelayRun, bool, error) {
	if req.ControllerID == "" || req.SourceInstructionID == "" || req.SourceSessionID == "" || req.TriggerKey == "" {
		return RelayRun{}, false, fmt.Errorf("%w: relay run fields required", ErrInvalid)
	}
	root := req.RootInstructionID
	if root == "" {
		var err error
		root, err = resolveRootInstructionTx(tx, req.ControllerID, req.SourceInstructionID)
		if err != nil {
			return RelayRun{}, false, err
		}
	}
	hop := req.HopNumber
	if hop <= 0 {
		var dbReset sql.NullString
		_ = tx.QueryRow(`SELECT relay_reset_at FROM controllers WHERE controller_id = ?`, req.ControllerID).Scan(&dbReset)
		var existingHops int
		if dbReset.Valid && dbReset.String != "" {
			_ = tx.QueryRow(`SELECT count(DISTINCT source_instruction_id) FROM relay_runs WHERE controller_id = ? AND root_instruction_id = ?
AND source_instruction_id != ? AND created_at >= ? AND state IN ('draining', 'launching', 'relayed', 'completed_graceful')`,
				req.ControllerID, root, req.SourceInstructionID, dbReset.String).Scan(&existingHops)
		} else {
			_ = tx.QueryRow(`SELECT count(DISTINCT source_instruction_id) FROM relay_runs WHERE controller_id = ? AND root_instruction_id = ?
AND source_instruction_id != ? AND state IN ('draining', 'launching', 'relayed', 'completed_graceful')`,
				req.ControllerID, root, req.SourceInstructionID).Scan(&existingHops)
		}
		hop = existingHops + 1
	}
	now := s.stamp()
	id := s.newID("rly")
	res, err := tx.Exec(`INSERT OR IGNORE INTO relay_runs (
relay_id, controller_id, root_instruction_id, source_instruction_id, source_session_id,
target_session_id, target_instruction_id, prompt_instruction_id, trigger_kind, trigger_key, trigger_detail,
state, hop_number, halt_reason, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, '', '', ?, ?, ?, ?, ?, '', ?, ?)`,
		id, req.ControllerID, root, req.SourceInstructionID, req.SourceSessionID,
		req.TargetSessionID, string(req.TriggerKind), req.TriggerKey, req.TriggerDetail,
		string(req.State), hop, now, now)
	if err != nil {
		return RelayRun{}, false, err
	}
	n, _ := res.RowsAffected()
	var run RelayRun
	err = tx.QueryRow(`SELECT relay_id, controller_id, root_instruction_id, source_instruction_id, source_session_id,
target_session_id, target_instruction_id, prompt_instruction_id, trigger_kind, trigger_key, trigger_detail, state, hop_number, halt_reason,
created_at, updated_at FROM relay_runs WHERE source_instruction_id = ? AND trigger_key = ?`,
		req.SourceInstructionID, req.TriggerKey).Scan(
		&run.RelayID, &run.ControllerID, &run.RootInstructionID, &run.SourceInstructionID, &run.SourceSessionID,
		&run.TargetSessionID, &run.TargetInstructionID, &run.PromptInstructionID, &run.TriggerKind, &run.TriggerKey, &run.TriggerDetail,
		&run.State, &run.HopNumber, &run.HaltReason, &run.CreatedAt, &run.UpdatedAt,
	)
	if err != nil {
		return RelayRun{}, false, err
	}
	return run, n > 0, nil
}

// UpdateRelayRunState updates a relay run's state and optional target/halt metadata.
func (s *Service) UpdateRelayRunState(ctx context.Context, relayID string, state RelayState, targetSessionID, targetInstructionID, haltReason string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE relay_runs SET state = ?,
target_session_id = CASE WHEN ? != '' THEN ? ELSE target_session_id END,
target_instruction_id = CASE WHEN ? != '' THEN ? ELSE target_instruction_id END,
halt_reason = CASE WHEN ? != '' THEN ? ELSE halt_reason END,
updated_at = ? WHERE relay_id = ?`,
			string(state), targetSessionID, targetSessionID, targetInstructionID, targetInstructionID, haltReason, haltReason, s.stamp(), relayID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("%w: relay %q", ErrNotFound, relayID)
		}
		return nil
	})
}

// HaltRelay records a circuit-breaker or no-candidate halt on the tower and emits a relay.halted event (DC-73).
func (s *Service) HaltRelay(ctx context.Context, controllerID, relayID, haltReason, detail string) error {
	return s.HaltRelayFor(ctx, HaltRelayRequest{
		ControllerID: controllerID,
		RelayID:      relayID,
		HaltReason:   haltReason,
		Detail:       detail,
	})
}

// HaltRelayFor records a halted relay_runs entry (updating relayID or creating one when source metadata is given)
// and sets controllers.relay_halted_reason (DC-73 #3, H1).
func (s *Service) HaltRelayFor(ctx context.Context, req HaltRelayRequest) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := relayConfigTx(tx, req.ControllerID); err != nil {
			return err
		}
		now := s.stamp()
		relayID := req.RelayID
		if relayID != "" {
			if _, err := tx.Exec(`UPDATE relay_runs SET state = 'halted', halt_reason = ?, updated_at = ? WHERE relay_id = ?`,
				req.HaltReason, now, relayID); err != nil {
				return err
			}
		} else if req.SourceInstructionID != "" && req.SourceSessionID != "" {
			kind := req.TriggerKind
			if kind == "" {
				kind = RelayTriggerReactiveZero
			}
			run, _, err := recordRelayRunTx(tx, s, RecordRelayRunRequest{
				ControllerID:        req.ControllerID,
				RootInstructionID:   req.RootInstructionID,
				SourceInstructionID: req.SourceInstructionID,
				SourceSessionID:     req.SourceSessionID,
				TriggerKind:         kind,
				TriggerKey:          fmt.Sprintf("halt:%s:%s:%s", req.SourceInstructionID, req.HaltReason, now),
				TriggerDetail:       req.Detail,
				State:               RelayStateHalted,
			})
			if err != nil {
				return err
			}
			relayID = run.RelayID
			if _, err := tx.Exec(`UPDATE relay_runs SET halt_reason = ?, updated_at = ? WHERE relay_id = ?`,
				req.HaltReason, now, relayID); err != nil {
				return err
			}
		}
		reasonText := strings.TrimSpace(req.Detail)
		if reasonText == "" {
			reasonText = req.HaltReason
		}
		if _, err := tx.Exec(`UPDATE controllers SET relay_halted_reason = ? WHERE controller_id = ?`, reasonText, req.ControllerID); err != nil {
			return err
		}
		payload := map[string]any{
			"relay_id":    relayID,
			"halt_reason": req.HaltReason,
			"detail":      reasonText,
		}
		if req.SourceSessionID != "" {
			payload["source_session_id"] = req.SourceSessionID
		}
		return s.event(tx, req.ControllerID, "relay.halted", relayID, payload)
	})
}

// ExecuteEmergencyRelay atomically creates the relayed instruction on target, supersedes the source instruction
// so late handoff/report calls cannot duplicate work, and records the relay run (DC-70, DC-73, C2, H4).
func (s *Service) ExecuteEmergencyRelay(ctx context.Context, req EmergencyRelayRequest) (EmergencyRelayResult, error) {
	var out EmergencyRelayResult
	body := strings.TrimSpace(req.Body)
	if body == "" || len(body) > MaxPlanBody {
		return out, fmt.Errorf("%w: 릴레이 본문 크기가 올바르지 않습니다", ErrInvalid)
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		cfg, err := relayConfigTx(tx, req.ControllerID)
		if err != nil {
			return err
		}
		// Re-check policy inside the transaction so concurrent `relay off` / halt / pause wins cleanly (H4).
		if !cfg.AutoRelay {
			return fmt.Errorf("%w: 자동 릴레이가 꺼져 있습니다", ErrPolicy)
		}
		if cfg.HaltedReason != "" {
			return fmt.Errorf("%w: 자동 릴레이가 정지 상태입니다 (%s)", ErrPolicy, cfg.HaltedReason)
		}
		var paused, sharing int
		if err := tx.QueryRow(`SELECT automation_paused, sharing_enabled FROM controllers WHERE controller_id = ? AND deleted_at IS NULL`,
			req.ControllerID).Scan(&paused, &sharing); err != nil {
			return err
		}
		if paused != 0 {
			return fmt.Errorf("%w: 자동화가 일시정지되어 있어 자동 릴레이를 실행할 수 없습니다", ErrPolicy)
		}

		in, err := loadInstruction(tx, req.ControllerID, req.SourceInstructionID)
		if err != nil {
			return err
		}
		if in.Target != req.Source {
			return fmt.Errorf("%w: 지시 담당 세션이 일치하지 않습니다", ErrOutOfScope)
		}
		if in.State != "accepted" && in.State != "started" {
			return fmt.Errorf("%w: 진행 중인 지시가 아닙니다 (%s)", ErrTransition, in.State)
		}
		if in.Handoff != nil && in.Handoff.SupersededBy != "" {
			out.AlreadySuperseded = true
			out.NewInstructionID = in.Handoff.SupersededBy
			return nil
		}
		if in.Handoff != nil && (in.Handoff.Next != "" || in.Handoff.Report != "") {
			return fmt.Errorf("%w: 이미 인계 또는 보고가 완료된 지시입니다", ErrTransition)
		}

		root, err := resolveRootInstructionTx(tx, req.ControllerID, req.SourceInstructionID)
		if err != nil {
			return err
		}
		cb, err := checkCircuitBreakerTx(tx, req.ControllerID, root, req.SourceInstructionID, cfg, s.now())
		if err != nil {
			return err
		}
		if cb.Tripped {
			return fmt.Errorf("%w: circuit breaker tripped (%s)", ErrPolicy, cb.Reason)
		}
		targetRef, err := memberByAliasTx(tx, req.ControllerID, req.TargetAlias)
		if err != nil {
			return err
		}
		if targetRef == req.Source {
			return fmt.Errorf("%w: 같은 세션으로 릴레이할 수 없습니다", ErrInvalid)
		}

		run, created, err := recordRelayRunTx(tx, s, RecordRelayRunRequest{
			ControllerID:        req.ControllerID,
			RootInstructionID:   root,
			SourceInstructionID: req.SourceInstructionID,
			SourceSessionID:     req.Source.SessionID,
			TargetSessionID:     targetRef.SessionID,
			TriggerKind:         req.TriggerKind,
			TriggerKey:          req.TriggerKey,
			TriggerDetail:       req.TriggerDetail,
			State:               RelayStateRelayed,
		})
		if err != nil {
			return err
		}
		out.RelayRun = run
		out.Created = created
		if !created {
			out.NewInstructionID = run.TargetInstructionID
			out.TargetSessionID = run.TargetSessionID
			out.TargetAlias = req.TargetAlias
			return nil
		}

		// Preserve handoff metadata ONLY for real handoff chains on sharing-enabled towers (C2 #2).
		// When the relay target IS Steps[0], consume Steps[0] to prevent self-handoff deadlock (C2 #1).
		var nextHandoff *Handoff
		if in.Handoff != nil && sharing == 1 {
			var inheritedSteps []ResolvedStep
			if len(in.Handoff.Steps) > 0 {
				inheritedSteps = slices.Clone(in.Handoff.Steps)
				if inheritedSteps[0].Member.SessionID == targetRef.SessionID {
					inheritedSteps = inheritedSteps[1:]
				}
			}
			nextHandoff = &Handoff{
				Steps:    inheritedSteps,
				Approved: in.Handoff.Approved,
				Relayed:  true,
				RelayID:  run.RelayID,
			}
		}

		newID, err := s.registerTx(tx, req.ControllerID, InstructionRequest{
			Origin:    OriginUserRelay,
			Target:    targetRef,
			Condition: Immediate,
			Body:      body,
			handoff:   nextHandoff,
		})
		if err != nil {
			return err
		}

		// Supersede the source instruction so late handoff/report from the exhausted session is rejected (DC-73 #5).
		srcHandoff := in.Handoff
		if srcHandoff == nil {
			srcHandoff = &Handoff{}
		}
		srcHandoff.SupersededBy = newID
		srcHandoff.Next = newID
		hBytes, err := json.Marshal(srcHandoff)
		if err != nil {
			return err
		}
		now := s.stamp()
		if _, err := tx.Exec(`UPDATE instructions SET handoff = ?, updated_at = ? WHERE instruction_id = ?`,
			string(hBytes), now, in.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE relay_runs SET target_session_id = ?, target_instruction_id = ?, state = 'relayed', updated_at = ? WHERE relay_id = ?`,
			targetRef.SessionID, newID, now, run.RelayID); err != nil {
			return err
		}
		run.TargetSessionID = targetRef.SessionID
		run.TargetInstructionID = newID
		run.State = RelayStateRelayed
		run.UpdatedAt = now
		out.RelayRun = run
		out.NewInstructionID = newID
		out.TargetSessionID = targetRef.SessionID
		out.TargetAlias = req.TargetAlias

		return s.event(tx, req.ControllerID, "relay.completed", run.RelayID, map[string]any{
			"relay_id":              run.RelayID,
			"source_instruction_id": req.SourceInstructionID,
			"target_instruction_id": newID,
			"source_session_id":     req.Source.SessionID,
			"source_alias":          aliasOfTx(tx, req.Source.SessionID),
			"target_alias":          req.TargetAlias,
			"trigger_kind":          string(req.TriggerKind),
			"trigger_detail":        req.TriggerDetail,
			"hop_number":            run.HopNumber,
		})
	})
	return out, err
}

// ActiveRelayInstructions returns at most one active instruction per session in a tower eligible for auto-relay (C1).
// It excludes drain prompts (prompt_instruction_id), already handed/reported/superseded instructions, and
// non-handoff instructions whose session's latest task_run is already completed or cancelled.
func (s *Service) ActiveRelayInstructions(ctx context.Context, controllerID string) ([]Instruction, error) {
	var list []Instruction
	err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT i.instruction_id, i.controller_id, i.origin, i.target_session_id, i.target_epoch, i.condition_kind,
coalesce(i.source_task_run_id, ''), coalesce(i.material_reply_id, ''), i.body, i.revision, i.queue_position, i.state,
coalesce(i.handoff, ''), i.created_at, coalesce(i.updated_at, ''),
coalesce((SELECT t.state FROM task_runs t WHERE t.session_id = i.target_session_id AND t.membership_epoch = i.target_epoch
 ORDER BY t.created_at DESC, t.rowid DESC LIMIT 1), '')
FROM instructions i
WHERE i.controller_id = ? AND i.state IN ('accepted', 'started')
  AND NOT EXISTS (SELECT 1 FROM relay_runs r WHERE r.prompt_instruction_id = i.instruction_id)
ORDER BY i.created_at DESC, i.rowid DESC`, controllerID)
		if err != nil {
			return err
		}
		defer rows.Close()
		bestBySession := map[string]Instruction{}
		order := []string{}
		for rows.Next() {
			var in Instruction
			var handoffJSON, latestTaskState string
			if err := rows.Scan(&in.ID, &in.ControllerID, &in.Origin, &in.Target.SessionID, &in.Target.Epoch,
				&in.Condition, &in.SourceTaskRunID, &in.MaterialReplyID, &in.Body, &in.Revision, &in.Position,
				&in.State, &handoffJSON, &in.CreatedAt, &in.UpdatedAt, &latestTaskState); err != nil {
				return err
			}
			if handoffJSON != "" {
				var h Handoff
				if err := json.Unmarshal([]byte(handoffJSON), &h); err == nil {
					in.Handoff = &h
				}
			}
			if in.Handoff != nil && (in.Handoff.Next != "" || in.Handoff.Report != "" || in.Handoff.SupersededBy != "") {
				continue
			}
			// Non-handoff instructions whose session already completed its latest task are historical, not active work (C1 #2).
			if in.Handoff == nil && (latestTaskState == string(TaskCompleted) || latestTaskState == string(TaskCancelled)) {
				continue
			}
			sid := in.Target.SessionID
			prev, exists := bestBySession[sid]
			if !exists {
				bestBySession[sid] = in
				order = append(order, sid)
			} else if !prev.AwaitingHandoff() && in.AwaitingHandoff() {
				// Prefer an instruction actively awaiting handoff/report over a plain direct instruction.
				bestBySession[sid] = in
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, sid := range order {
			list = append(list, bestBySession[sid])
		}
		return nil
	})
	return list, err
}

// HasAutonomousHandoffSince reports whether fromSessionID sent an autonomous handoff instruction after since (C1 #3).
func (s *Service) HasAutonomousHandoffSince(ctx context.Context, controllerID, fromSessionID, since string) (string, bool, error) {
	var id string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		qErr := tx.QueryRow(`SELECT instruction_id FROM instructions
WHERE controller_id = ? AND origin = 'autonomous' AND sender_session_id = ? AND created_at >= ?
ORDER BY created_at DESC, rowid DESC LIMIT 1`, controllerID, fromSessionID, since).Scan(&id)
		if errors.Is(qErr, sql.ErrNoRows) {
			return nil
		}
		return qErr
	})
	return id, id != "", err
}

// AttemptedLaunchProviders returns provider names already attempted for sourceInstructionID auto-launch (H3 #2).
func (s *Service) AttemptedLaunchProviders(ctx context.Context, controllerID, sourceInstructionID string) (map[string]bool, error) {
	out := map[string]bool{}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT trigger_key FROM relay_runs
WHERE controller_id = ? AND source_instruction_id = ? AND trigger_key LIKE ?`,
			controllerID, sourceInstructionID, "launch:"+sourceInstructionID+":%")
		if err != nil {
			return err
		}
		defer rows.Close()
		prefix := "launch:" + sourceInstructionID + ":"
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				return err
			}
			if prov := strings.TrimPrefix(k, prefix); prov != "" {
				out[prov] = true
			}
		}
		return rows.Err()
	})
	return out, err
}

// LatestReplyContent returns the most recent reply snapshot captured for a membership, if any.
func (s *Service) LatestReplyContent(ctx context.Context, sessionID string, epoch int) (replyID, content, capturedAt string, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		qErr := tx.QueryRow(`SELECT r.reply_id, r.content, r.captured_at FROM reply_snapshots r
JOIN task_runs t ON t.task_run_id = r.task_run_id
WHERE t.session_id = ? AND t.membership_epoch = ?
ORDER BY r.captured_at DESC, r.reply_id DESC LIMIT 1`, sessionID, epoch).Scan(&replyID, &content, &capturedAt)
		if errors.Is(qErr, sql.ErrNoRows) {
			return nil
		}
		return qErr
	})
	return replyID, content, capturedAt, err
}

// ActiveRelayRunsByState lists relay_runs for a tower matching state, oldest first.
func (s *Service) ActiveRelayRunsByState(ctx context.Context, controllerID string, state RelayState) ([]RelayRun, error) {
	var list []RelayRun
	err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT relay_id, controller_id, root_instruction_id, source_instruction_id, source_session_id,
target_session_id, target_instruction_id, prompt_instruction_id, trigger_kind, trigger_key, trigger_detail, state, hop_number, halt_reason,
created_at, updated_at FROM relay_runs WHERE controller_id = ? AND state = ? ORDER BY created_at ASC, rowid ASC`,
			controllerID, string(state))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RelayRun
			if err := rows.Scan(&r.RelayID, &r.ControllerID, &r.RootInstructionID, &r.SourceInstructionID, &r.SourceSessionID,
				&r.TargetSessionID, &r.TargetInstructionID, &r.PromptInstructionID, &r.TriggerKind, &r.TriggerKey, &r.TriggerDetail, &r.State,
				&r.HopNumber, &r.HaltReason, &r.CreatedAt, &r.UpdatedAt); err != nil {
				return err
			}
			list = append(list, r)
		}
		return rows.Err()
	})
	return list, err
}

// BusySessions reports active sessions in a tower that currently have unfinished instructions in flight.
func (s *Service) BusySessions(ctx context.Context, controllerID string) (map[string]bool, error) {
	busy := map[string]bool{}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT DISTINCT target_session_id FROM instructions
WHERE controller_id = ? AND state IN ('registered', 'dispatching', 'delivery_unknown')`, controllerID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var sid string
			if err := rows.Scan(&sid); err != nil {
				return err
			}
			busy[sid] = true
		}
		return rows.Err()
	})
	return busy, err
}

// InstructionByID loads a single instruction for daemon relay evaluation.
func (s *Service) InstructionByID(ctx context.Context, controllerID, instructionID string) (Instruction, error) {
	var in Instruction
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		in, err = loadInstruction(tx, controllerID, instructionID)
		return err
	})
	return in, err
}

// RegisterDrainPrompt queues a single wrap-up instruction on the low-quota session asking it to summarize
// and hand off cleanly before exhaustion, and records prompt_instruction_id on relay_runs to prevent feedback loops (DC-70, C1, H4).
func (s *Service) RegisterDrainPrompt(ctx context.Context, controllerID string, target SessionRef, relayID, sourceInstructionID, targetAlias, detail string) (string, error) {
	var id string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		cfg, err := relayConfigTx(tx, controllerID)
		if err != nil {
			return err
		}
		if !cfg.AutoRelay || cfg.HaltedReason != "" {
			return fmt.Errorf("%w: 자동 릴레이가 비활성 또는 정지 상태입니다", ErrPolicy)
		}
		var paused int
		if err := tx.QueryRow(`SELECT automation_paused FROM controllers WHERE controller_id = ? AND deleted_at IS NULL`, controllerID).Scan(&paused); err != nil {
			return err
		}
		if paused != 0 {
			return fmt.Errorf("%w: 자동화가 일시정지되어 있습니다", ErrPolicy)
		}
		body := fmt.Sprintf("[wmux 자동 릴레이 안내] 현재 계정의 남은 토큰 한도가 임계값 이하입니다(%s). 작업을 무리하게 계속하지 말고, 지금까지의 진행 내용·변경 파일·남은 할 일을 간결히 정리해 다음 담당자 %s에게 인계해 주세요.\n셸 명령: wmux handoff %s '진행 요약과 남은 작업' (기존 인계 지시 %s가 있다면 --for %s 사용)",
			detail, targetAlias, targetAlias, sourceInstructionID, sourceInstructionID)
		id, err = s.registerTx(tx, controllerID, InstructionRequest{
			Origin:    OriginUserDirect,
			Target:    target,
			Condition: Immediate,
			Body:      body,
		})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE relay_runs SET prompt_instruction_id = ?, updated_at = ? WHERE relay_id = ?`,
			id, s.stamp(), relayID); err != nil {
			return err
		}
		return s.event(tx, controllerID, "relay.draining", relayID, map[string]any{
			"relay_id":              relayID,
			"source_instruction_id": sourceInstructionID,
			"source_session_id":     target.SessionID,
			"source_alias":          aliasOfTx(tx, target.SessionID),
			"target_alias":          targetAlias,
			"detail":                detail,
			"prompt_instruction_id": id,
		})
	})
	return id, err
}

// CompleteGracefulRelay closes a draining relay run when the source session handed off cleanly on its own (L1, M1).
func (s *Service) CompleteGracefulRelay(ctx context.Context, controllerID, relayID, targetInstructionID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var srcSessionID, targetSessionID string
		if err := tx.QueryRow(`SELECT source_session_id, target_session_id FROM relay_runs WHERE relay_id = ? AND state = 'draining'`,
			relayID).Scan(&srcSessionID, &targetSessionID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		now := s.stamp()
		res, err := tx.Exec(`UPDATE relay_runs SET state = 'completed_graceful',
target_instruction_id = CASE WHEN ? != '' THEN ? ELSE target_instruction_id END,
updated_at = ? WHERE relay_id = ? AND state = 'draining'`,
			targetInstructionID, targetInstructionID, now, relayID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		return s.event(tx, controllerID, "relay.completed", relayID, map[string]any{
			"relay_id":              relayID,
			"target_instruction_id": targetInstructionID,
			"source_session_id":     srcSessionID,
			"source_alias":          aliasOfTx(tx, srcSessionID),
			"target_alias":          aliasOfTx(tx, targetSessionID),
			"graceful":              true,
		})
	})
}
