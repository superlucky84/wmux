package daemon

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
)

const (
	relayUsageStaleAfter   = 30 * time.Minute
	limitBannerMaxBytes    = 320
)

type limitSignal struct {
	signature string
	at        time.Time
}

var limitErrorPatterns = []struct {
	needle string
	label  string
}{
	{"usage_limit_reached", "usage_limit_reached"},
	{"usage limit reached", "usage_limit_reached"},
	{"you've hit your limit", "hit_your_limit"},
	{"you have hit your limit", "hit_your_limit"},
	{"hit your usage limit", "hit_your_limit"},
	{"rate_limit_exceeded", "rate_limit_exceeded"},
	{"rate limit exceeded", "rate_limit_exceeded"},
	{"quota exhausted", "quota_exhausted"},
	{"quota limit reached", "quota_limit_reached"},
	{"out of quota", "out_of_quota"},
	{"usage_limited", "usage_limited"},
}

// limitBannerPrefixes match short, anchored CLI limit notices in reply text so ordinary code/review replies
// discussing rate limits never cause false-positive relays (C3).
var limitBannerPrefixes = []struct {
	prefix string
	label  string
}{
	{"you've hit your limit", "hit_your_limit"},
	{"you have hit your limit", "hit_your_limit"},
	{"error: you've hit your limit", "hit_your_limit"},
	{"claude usage limit reached", "usage_limit_reached"},
	{"usage limit reached", "usage_limit_reached"},
	{"quota exhausted", "quota_exhausted"},
	{"quota limit reached", "quota_limit_reached"},
	{"rate limit exceeded", "rate_limit_exceeded"},
	{"error: rate limit exceeded", "rate_limit_exceeded"},
	{"error: usage limit reached", "usage_limit_reached"},
	{"error: quota exhausted", "quota_exhausted"},
}

// DetectLimitSignature matches explicit provider error strings (Codex turn failure, API error) (DC-70, C3).
func DetectLimitSignature(text string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return "", false
	}
	for _, p := range limitErrorPatterns {
		if strings.Contains(lower, p.needle) {
			return p.label, true
		}
	}
	return "", false
}

// DetectLimitBanner matches only short, line-anchored provider quota banners in assistant replies (C3).
func DetectLimitBanner(reply string) (string, bool) {
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" || len(trimmed) > limitBannerMaxBytes {
		return "", false
	}
	for _, rawLine := range strings.Split(trimmed, "\n") {
		line := strings.ToLower(strings.TrimSpace(rawLine))
		if line == "" {
			continue
		}
		for _, p := range limitBannerPrefixes {
			if strings.HasPrefix(line, p.prefix) {
				return p.label, true
			}
		}
	}
	return "", false
}

func (d *Daemon) recordLimitSignal(ref controller.SessionRef, sig string, at time.Time) {
	d.limitMu.Lock()
	defer d.limitMu.Unlock()
	if d.limitSignals == nil {
		d.limitSignals = map[controller.SessionRef]limitSignal{}
	}
	d.limitSignals[ref] = limitSignal{signature: sig, at: at.UTC()}
}

func (d *Daemon) clearLimitSignal(ref controller.SessionRef) {
	d.limitMu.Lock()
	defer d.limitMu.Unlock()
	delete(d.limitSignals, ref)
}

func (d *Daemon) getLimitSignal(ref controller.SessionRef) (limitSignal, bool) {
	d.limitMu.Lock()
	defer d.limitMu.Unlock()
	sig, ok := d.limitSignals[ref]
	return sig, ok
}

// observeLimitError records a quota/rate-limit signal from an explicit provider error message (C3).
func (d *Daemon) observeLimitError(ref controller.SessionRef, errText string) {
	if sig, ok := DetectLimitSignature(errText); ok {
		d.recordLimitSignal(ref, sig, d.now())
	}
}

// observeLimitBanner records a quota/rate-limit signal only for short anchored CLI banners in reply text (C3).
func (d *Daemon) observeLimitBanner(ref controller.SessionRef, replyText string) {
	if sig, ok := DetectLimitBanner(replyText); ok {
		d.recordLimitSignal(ref, sig, d.now())
	}
}

// RecordLimitSignalForTest lets tests inject an observed provider limit error signal on a session.
func (d *Daemon) RecordLimitSignalForTest(ref controller.SessionRef, text string) {
	d.observeLimitError(ref, text)
}

type emergencyOutcome int

const (
	outcomeNone emergencyOutcome = iota
	outcomeRelayed
	outcomeLaunching
	outcomeHalted
	outcomeFailed
)

type emergencyResult struct {
	outcome             emergencyOutcome
	targetSessionID     string
	targetInstructionID string
}

// evaluateRelays runs once per daemon tick after observe/auto-complete/auto-promote (DESIGN §3).
// It is a fast no-op when no tower has auto_relay enabled.
func (d *Daemon) evaluateRelays(ctx context.Context, now time.Time) (bool, error) {
	towers, err := d.svc.Towers(ctx)
	if err != nil {
		return false, err
	}
	var activeTowers []controller.TowerSummary
	for _, tw := range towers {
		if tw.AutoRelay && !tw.AutomationPaused && tw.RelayHaltedReason == "" {
			activeTowers = append(activeTowers, tw)
		}
	}
	if len(activeTowers) == 0 {
		return false, nil
	}

	var statuses []UsageStatus
	if d.RelayUsageOverride != nil {
		statuses = d.RelayUsageOverride(ctx)
	} else {
		statuses, err = d.usage(ctx, usageParams{Fresh: false, Wait: false})
		if err != nil {
			return false, nil // usage read errors must never stop the daemon loop
		}
	}
	hints := d.buildUsageHints(statuses, now)

	changed := false
	for _, tw := range activeTowers {
		cfg, err := d.svc.RelayConfig(ctx, tw.ID)
		if err != nil || !cfg.AutoRelay || cfg.HaltedReason != "" {
			continue
		}
		earliestReset := earliestResetForTower(statuses, tw, now)
		did, err := d.evaluateTowerRelays(ctx, tw, cfg, hints, earliestReset, now)
		if err != nil {
			return changed, err
		}
		changed = changed || did
	}
	return changed, nil
}

// buildUsageHints converts daemon UsageStatus snapshots into per-session quota hints (DC-69 #5, H5).
// Only UsageOK statuses with non-zero, fresh (<= 30m) ReadAt timestamps produce Known=true hints.
func (d *Daemon) buildUsageHints(statuses []UsageStatus, now time.Time) map[string]controller.SessionUsageHint {
	hints := map[string]controller.SessionUsageHint{}
	for _, st := range statuses {
		if st.State != providers.UsageOK {
			for _, acct := range st.Accounts {
				for _, sess := range acct.Sessions {
					hints[sess.SessionID] = controller.SessionUsageHint{SessionID: sess.SessionID, Known: false}
				}
			}
			for _, u := range st.Unclear {
				hints[u.SessionID] = controller.SessionUsageHint{SessionID: u.SessionID, Known: false}
			}
			continue
		}
		for idx, acct := range st.Accounts {
			acctKey := fmt.Sprintf("%s:acct-%d", st.Provider, idx)
			minRem := 101.0
			hasFresh := false
			for _, w := range acct.Windows {
				if w.ResetsAt != nil && !w.ResetsAt.After(now) {
					continue
				}
				readAt := w.ReadAt
				if readAt.IsZero() {
					readAt = acct.ReadAt
				}
				// Zero ReadAt or readings older than 30m are treated as unknown (H5).
				if readAt.IsZero() || now.Sub(readAt) > relayUsageStaleAfter {
					continue
				}
				hasFresh = true
				if w.Remaining < minRem {
					minRem = w.Remaining
				}
			}
			for _, sess := range acct.Sessions {
				if !hasFresh {
					hints[sess.SessionID] = controller.SessionUsageHint{
						SessionID:  sess.SessionID,
						AccountKey: acctKey,
						Known:      false,
					}
					continue
				}
				var resetStr string
				for _, w := range acct.Windows {
					if w.ResetsAt != nil && w.ResetsAt.After(now) && w.Remaining <= minRem+0.01 {
						resetStr = w.ResetsAt.Format(time.RFC3339)
						break
					}
				}
				hints[sess.SessionID] = controller.SessionUsageHint{
					SessionID:    sess.SessionID,
					AccountKey:   acctKey,
					Known:        true,
					MinRemaining: minRem,
					Exhausted:    minRem <= 0,
					ResetsAt:     resetStr,
				}
			}
		}
		for _, u := range st.Unclear {
			if _, exists := hints[u.SessionID]; !exists {
				hints[u.SessionID] = controller.SessionUsageHint{
					SessionID: u.SessionID,
					Known:     false,
				}
			}
		}
	}
	return hints
}

// earliestResetForTower returns the earliest reset time among exhausted accounts belonging to tw's sessions (H5).
func earliestResetForTower(statuses []UsageStatus, tw controller.TowerSummary, now time.Time) string {
	memberIDs := map[string]bool{}
	for _, s := range tw.Sessions {
		if s.Epoch > 0 {
			memberIDs[s.SessionID] = true
		}
	}
	var earliest time.Time
	for _, st := range statuses {
		if st.State != providers.UsageOK {
			continue
		}
		for _, acct := range st.Accounts {
			belongs := false
			for _, s := range acct.Sessions {
				if memberIDs[s.SessionID] {
					belongs = true
					break
				}
			}
			if !belongs {
				continue
			}
			for _, w := range acct.Windows {
				if w.ResetsAt != nil && w.ResetsAt.After(now) && w.Remaining <= 0 {
					if earliest.IsZero() || w.ResetsAt.Before(earliest) {
						earliest = *w.ResetsAt
					}
				}
			}
		}
	}
	if earliest.IsZero() {
		return ""
	}
	return earliest.Local().Format("15:04")
}

func (d *Daemon) evaluateTowerRelays(
	ctx context.Context,
	tw controller.TowerSummary,
	cfg controller.RelayConfig,
	hints map[string]controller.SessionUsageHint,
	earliestReset string,
	now time.Time,
) (bool, error) {
	sessionsByID := map[string]controller.SessionSummary{}
	for _, s := range tw.Sessions {
		sessionsByID[s.SessionID] = s
	}
	busy, err := d.svc.BusySessions(ctx, tw.ID)
	if err != nil {
		return false, err
	}
	changed := false

	// Step A: advance any in-progress draining runs.
	draining, err := d.svc.ActiveRelayRunsByState(ctx, tw.ID, controller.RelayStateDraining)
	if err != nil {
		return false, err
	}
	drainingBySource := map[string]controller.RelayRun{}
	activeRelaySessions := map[string]bool{}
	for _, run := range draining {
		drainingBySource[run.SourceInstructionID] = run
		activeRelaySessions[run.SourceSessionID] = true
		srcIn, err := d.svc.InstructionByID(ctx, tw.ID, run.SourceInstructionID)
		if err != nil {
			// Orphaned draining row: close it so ActiveDraining never leaks (H2 #3).
			_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateFailed, "", "", "source_instruction_missing")
			changed = true
			continue
		}
		// Clean graceful completion via explicit handoff/report (DC-70 #2).
		if srcIn.Handoff != nil && (srcIn.Handoff.Next != "" || srcIn.Handoff.Report != "") && srcIn.Handoff.SupersededBy == "" {
			if err := d.svc.CompleteGracefulRelay(ctx, tw.ID, run.RelayID, srcIn.Handoff.Next); err == nil {
				changed = true
			}
			continue
		}
		// Clean graceful completion via autonomous `wmux handoff <alias>` for non-handoff instructions (C1 #3).
		if srcIn.Handoff == nil {
			if nextID, ok, herr := d.svc.HasAutonomousHandoffSince(ctx, tw.ID, run.SourceSessionID, run.CreatedAt); herr == nil && ok {
				if err := d.svc.CompleteGracefulRelay(ctx, tw.ID, run.RelayID, nextID); err == nil {
					changed = true
				}
				continue
			}
		}
		if srcIn.Handoff != nil && srcIn.Handoff.SupersededBy != "" {
			_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateRelayed, "", srcIn.Handoff.SupersededBy, "")
			changed = true
			continue
		}
		srcSess, ok := sessionsByID[run.SourceSessionID]
		if !ok || srcSess.Epoch == 0 {
			// Source session excluded/retired while draining: close orphaned run (H2 #3).
			_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateFailed, "", "", "source_session_inactive")
			changed = true
			continue
		}
		createdAt, err := time.Parse(time.RFC3339Nano, run.CreatedAt)
		if err != nil {
			continue
		}
		timedOut := now.UTC().Sub(createdAt) >= time.Duration(cfg.DrainTimeoutSec)*time.Second
		hint := hints[srcSess.SessionID]
		sig, hasSig := d.getLimitSignal(controller.SessionRef{SessionID: srcSess.SessionID, Epoch: srcSess.Epoch})
		hardStopped := (hint.Known && hint.Exhausted) || hasSig || srcSess.Activity == controller.ActivityError
		if !timedOut && !hardStopped {
			continue
		}
		detail := run.TriggerDetail
		kind := controller.RelayTriggerDrainTimeout
		if hasSig {
			detail = sig.signature
			kind = controller.RelayTriggerReactiveLimitError
		} else if hint.Known && hint.Exhausted {
			detail = "한도 0%"
			kind = controller.RelayTriggerReactiveZero
		} else {
			detail = fmt.Sprintf("정리 유예 시간(%d초) 초과", cfg.DrainTimeoutSec)
		}
		res, err := d.triggerEmergencyRelay(ctx, tw, cfg, srcSess, srcIn, kind, detail, hints, busy, earliestReset, now, run.RelayID)
		if err != nil {
			return changed, err
		}
		switch res.outcome {
		case outcomeRelayed:
			_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateRelayed, res.targetSessionID, res.targetInstructionID, "")
			if res.targetSessionID != "" {
				busy[res.targetSessionID] = true
			}
			changed = true
		case outcomeHalted:
			// HaltRelayFor already marked run.RelayID as halted (H2 #1).
			changed = true
		case outcomeLaunching:
			// Keep draining run closed as failed/superseded by launch run only when emergency relay completes;
			// mark this drain attempt superseded so ActiveDraining reflects launching instead.
			_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateFailed, "", "", "escalated_to_auto_launch")
			changed = true
		case outcomeFailed:
			changed = true
		}
	}

	// Step B: advance any in-progress launching runs (DC-74).
	launching, err := d.svc.ActiveRelayRunsByState(ctx, tw.ID, controller.RelayStateLaunching)
	if err != nil {
		return changed, err
	}
	for _, lr := range launching {
		activeRelaySessions[lr.SourceSessionID] = true
	}
	if did, err := d.advanceLaunchingRelays(ctx, tw, cfg, sessionsByID, now); err != nil {
		return changed, err
	} else if did {
		changed = true
	}

	// Re-check halt reason in case Step A/B halted the tower.
	if freshCfg, err := d.svc.RelayConfig(ctx, tw.ID); err == nil && freshCfg.HaltedReason != "" {
		return changed, nil
	}

	// Step C: scan at most one active instruction per session for proactive threshold or reactive exhaustion.
	instructions, err := d.svc.ActiveRelayInstructions(ctx, tw.ID)
	if err != nil {
		return changed, err
	}
	for _, in := range instructions {
		if _, isDraining := drainingBySource[in.ID]; isDraining {
			continue
		}
		// Never stack multiple proactive/reactive relays on a session already draining or launching (C1 #1).
		if activeRelaySessions[in.Target.SessionID] {
			continue
		}
		// Never retroactively trigger on instructions older than auto_relay_enabled_at (DC-68).
		if cfg.AutoRelayEnabledAt != "" {
			stamp := in.UpdatedAt
			if stamp == "" {
				stamp = in.CreatedAt
			}
			if stamp != "" && stamp < cfg.AutoRelayEnabledAt {
				continue
			}
		}
		srcSess, ok := sessionsByID[in.Target.SessionID]
		if !ok || srcSess.Epoch != in.Target.Epoch {
			continue
		}
		hint := hints[srcSess.SessionID]
		sig, hasSig := d.getLimitSignal(in.Target)
		if hasSig && cfg.AutoRelayEnabledAt != "" {
			if enabledAt, err := time.Parse(time.RFC3339Nano, cfg.AutoRelayEnabledAt); err == nil && sig.at.Before(enabledAt) {
				hasSig = false
			}
		}
		// Also inspect latest captured reply strictly with short anchored CLI banner matching (C3).
		if !hasSig {
			_, replyText, replyAt, _ := d.svc.LatestReplyContent(ctx, srcSess.SessionID, srcSess.Epoch)
			if replyText != "" && (in.CreatedAt == "" || replyAt >= in.CreatedAt) &&
				(cfg.AutoRelayEnabledAt == "" || replyAt >= cfg.AutoRelayEnabledAt) {
				if matched, ok := DetectLimitBanner(replyText); ok {
					sig = limitSignal{signature: matched, at: now.UTC()}
					hasSig = true
				}
			}
		}

		// 1. Reactive: limit error signature or 0% stopped session.
		if hasSig {
			res, err := d.triggerEmergencyRelay(ctx, tw, cfg, srcSess, in, controller.RelayTriggerReactiveLimitError, sig.signature, hints, busy, earliestReset, now, "")
			if err != nil {
				return changed, err
			}
			if res.outcome != outcomeNone {
				if res.outcome == outcomeRelayed {
					d.clearLimitSignal(in.Target)
					if res.targetSessionID != "" {
						busy[res.targetSessionID] = true
					}
				}
				activeRelaySessions[srcSess.SessionID] = true
				changed = true
			}
			continue
		}
		if hint.Known && hint.Exhausted && (srcSess.Activity == controller.ActivityError || srcSess.Activity == controller.ActivityIdle) {
			res, err := d.triggerEmergencyRelay(ctx, tw, cfg, srcSess, in, controller.RelayTriggerReactiveZero, "남은 한도 0%", hints, busy, earliestReset, now, "")
			if err != nil {
				return changed, err
			}
			if res.outcome != outcomeNone {
				if res.outcome == outcomeRelayed && res.targetSessionID != "" {
					busy[res.targetSessionID] = true
				}
				activeRelaySessions[srcSess.SessionID] = true
				changed = true
			}
			continue
		}

		// 2. Proactive: known fresh quota <= threshold (never guess when unclear/unknown, DC-69 #5).
		if hint.Known && !hint.Exhausted && hint.MinRemaining <= float64(cfg.ThresholdPct) {
			did, targetID, err := d.triggerProactiveDrain(ctx, tw, cfg, srcSess, in, hint, hints, busy, earliestReset, now)
			if err != nil {
				return changed, err
			}
			if did {
				if targetID != "" {
					busy[targetID] = true
				}
				activeRelaySessions[srcSess.SessionID] = true
				changed = true
			}
		}
	}
	return changed, nil
}

func (d *Daemon) triggerProactiveDrain(
	ctx context.Context,
	tw controller.TowerSummary,
	cfg controller.RelayConfig,
	srcSess controller.SessionSummary,
	srcIn controller.Instruction,
	srcHint controller.SessionUsageHint,
	hints map[string]controller.SessionUsageHint,
	busy map[string]bool,
	earliestReset string,
	now time.Time,
) (bool, string, error) {
	rootID, err := d.svc.ResolveRootInstructionID(ctx, tw.ID, srcIn.ID)
	if err != nil {
		return false, "", err
	}
	cb, err := d.svc.CheckCircuitBreaker(ctx, tw.ID, rootID, cfg, now)
	if err != nil {
		return false, "", err
	}
	if cb.Tripped {
		detail := formatCircuitBreakerReason(cb, cfg)
		_ = d.svc.HaltRelayFor(ctx, controller.HaltRelayRequest{
			ControllerID:        tw.ID,
			RootInstructionID:   rootID,
			SourceInstructionID: srcIn.ID,
			SourceSessionID:     srcSess.SessionID,
			TriggerKind:         controller.RelayTriggerProactiveThreshold,
			HaltReason:          cb.Reason,
			Detail:              detail,
		})
		return true, "", nil
	}
	pick := controller.SelectRelayCandidate(tw, srcSess, cfg, hints, busy)
	if !pick.Found {
		// If peers are merely busy/working or auto_launch can handle reactive exhaustion later, wait without halting (H5 #4).
		if cfg.AutoLaunch && len(cfg.LaunchProviders) > 0 {
			return false, "", nil
		}
		for _, reason := range pick.SkipReasons {
			if reason == "busy" || strings.HasPrefix(reason, "not_idle:") {
				return false, "", nil
			}
		}
		detail := "넘길 수 있는 여유 유휴 후보 세션이 없습니다"
		if earliestReset != "" {
			detail += fmt.Sprintf(" (가장 빠른 초기화: %s)", earliestReset)
		}
		_ = d.svc.HaltRelayFor(ctx, controller.HaltRelayRequest{
			ControllerID:        tw.ID,
			RootInstructionID:   rootID,
			SourceInstructionID: srcIn.ID,
			SourceSessionID:     srcSess.SessionID,
			TriggerKind:         controller.RelayTriggerProactiveThreshold,
			HaltReason:          "no_candidate",
			Detail:              detail,
		})
		return true, "", nil
	}
	detail := fmt.Sprintf("남은 한도 %.0f%% (임계값 %d%%)", srcHint.MinRemaining, cfg.ThresholdPct)
	run, created, err := d.svc.RecordRelayRun(ctx, controller.RecordRelayRunRequest{
		ControllerID:        tw.ID,
		RootInstructionID:   rootID,
		SourceInstructionID: srcIn.ID,
		SourceSessionID:     srcSess.SessionID,
		TargetSessionID:     pick.Candidate.SessionID,
		TriggerKind:         controller.RelayTriggerProactiveThreshold,
		TriggerKey:          "drain:" + srcIn.ID,
		TriggerDetail:       detail,
		State:               controller.RelayStateDraining,
	})
	if err != nil || !created {
		return false, "", err
	}
	if _, err := d.svc.RegisterDrainPrompt(ctx, tw.ID, srcIn.Target, run.RelayID, srcIn.ID, pick.Candidate.Alias, detail); err != nil {
		_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateFailed, "", "", err.Error())
		return false, "", nil
	}
	return true, pick.Candidate.SessionID, nil
}

func (d *Daemon) triggerEmergencyRelay(
	ctx context.Context,
	tw controller.TowerSummary,
	cfg controller.RelayConfig,
	srcSess controller.SessionSummary,
	srcIn controller.Instruction,
	kind controller.RelayTriggerKind,
	detail string,
	hints map[string]controller.SessionUsageHint,
	busy map[string]bool,
	earliestReset string,
	now time.Time,
	existingRelayID string,
) (emergencyResult, error) {
	rootID, err := d.svc.ResolveRootInstructionID(ctx, tw.ID, srcIn.ID)
	if err != nil {
		return emergencyResult{}, err
	}
	cb, err := d.svc.CheckCircuitBreakerForSource(ctx, tw.ID, rootID, srcIn.ID, cfg, now)
	if err != nil {
		return emergencyResult{}, err
	}
	if cb.Tripped {
		_ = d.svc.HaltRelayFor(ctx, controller.HaltRelayRequest{
			ControllerID:        tw.ID,
			RelayID:             existingRelayID,
			RootInstructionID:   rootID,
			SourceInstructionID: srcIn.ID,
			SourceSessionID:     srcSess.SessionID,
			TriggerKind:         kind,
			HaltReason:          cb.Reason,
			Detail:              formatCircuitBreakerReason(cb, cfg),
		})
		return emergencyResult{outcome: outcomeHalted}, nil
	}
	pick := controller.SelectRelayCandidate(tw, srcSess, cfg, hints, busy)
	if !pick.Found {
		if cfg.AutoLaunch && len(cfg.LaunchProviders) > 0 {
			launched, lerr := d.tryAutoLaunchRelay(ctx, tw, cfg, rootID, srcSess, srcIn, kind, detail, hints)
			if lerr != nil {
				return emergencyResult{}, lerr
			}
			if launched {
				return emergencyResult{outcome: outcomeLaunching}, nil
			}
		}
		haltDetail := "넘길 수 있는 여유 유휴 후보 세션이 없습니다"
		if earliestReset != "" {
			haltDetail += fmt.Sprintf(" (가장 빠른 초기화: %s)", earliestReset)
		}
		_ = d.svc.HaltRelayFor(ctx, controller.HaltRelayRequest{
			ControllerID:        tw.ID,
			RelayID:             existingRelayID,
			RootInstructionID:   rootID,
			SourceInstructionID: srcIn.ID,
			SourceSessionID:     srcSess.SessionID,
			TriggerKind:         kind,
			HaltReason:          "no_candidate",
			Detail:              haltDetail,
		})
		return emergencyResult{outcome: outcomeHalted}, nil
	}

	_, latestReply, _, _ := d.svc.LatestReplyContent(ctx, srcSess.SessionID, srcSess.Epoch)
	nextTarget, nextBody := "", ""
	if srcIn.Handoff != nil && len(srcIn.Handoff.Steps) > 0 {
		// If relay target IS Steps[0], fold Steps[0]'s body into the prompt and show Steps[1] (if any) as next (C2).
		if srcIn.Handoff.Steps[0].Member.SessionID == pick.Candidate.SessionID {
			if len(srcIn.Handoff.Steps) > 1 {
				nextTarget = srcIn.Handoff.Steps[1].Target
				nextBody = srcIn.Handoff.Steps[1].Body
			}
		} else {
			nextTarget = srcIn.Handoff.Steps[0].Target
			nextBody = srcIn.Handoff.Steps[0].Body
		}
	}
	hopNum := cb.Hops + 1
	if cb.AlreadyCounted && cb.Hops > 0 {
		hopNum = cb.Hops
	}
	pack := BuildRelayPack(ctx, RelayPackInput{
		SourceAlias:         srcSess.Alias,
		SourceProvider:      srcSess.Provider,
		TriggerDetail:       detail,
		SourceInstructionID: srcIn.ID,
		OriginalBody:        srcIn.Body,
		ProjectRoot:         srcSess.ProjectRoot,
		LatestReply:         latestReply,
		HopNumber:           hopNum,
		MaxHops:             cfg.MaxHops,
		NextHandoffTarget:   nextTarget,
		NextHandoffBody:     nextBody,
	})
	res, err := d.svc.ExecuteEmergencyRelay(ctx, controller.EmergencyRelayRequest{
		ControllerID:        tw.ID,
		SourceInstructionID: srcIn.ID,
		Source:              srcIn.Target,
		TargetAlias:         pick.Candidate.Alias,
		TriggerKind:         kind,
		TriggerKey:          "emergency:" + srcIn.ID,
		TriggerDetail:       detail,
		Body:                pack,
	})
	if err != nil {
		_, _, _ = d.svc.RecordRelayRun(ctx, controller.RecordRelayRunRequest{
			ControllerID:        tw.ID,
			RootInstructionID:   rootID,
			SourceInstructionID: srcIn.ID,
			SourceSessionID:     srcSess.SessionID,
			TargetSessionID:     pick.Candidate.SessionID,
			TriggerKind:         kind,
			TriggerKey:          fmt.Sprintf("failed:%s:%d", srcIn.ID, now.UnixNano()),
			TriggerDetail:       err.Error(),
			State:               controller.RelayStateFailed,
		})
		return emergencyResult{outcome: outcomeFailed}, nil
	}
	if !res.Created {
		return emergencyResult{outcome: outcomeNone}, nil
	}
	return emergencyResult{
		outcome:             outcomeRelayed,
		targetSessionID:     res.TargetSessionID,
		targetInstructionID: res.NewInstructionID,
	}, nil
}

func formatCircuitBreakerReason(cb controller.CircuitBreakerStatus, cfg controller.RelayConfig) string {
	switch cb.Reason {
	case "max_hops":
		return fmt.Sprintf("최대 릴레이 횟수(%d회)에 도달해 자동 릴레이를 정지했습니다", cfg.MaxHops)
	case "max_duration":
		return fmt.Sprintf("최대 릴레이 시간(%d분)을 초과해 자동 릴레이를 정지했습니다", cfg.MaxDurationMin)
	case "max_failures":
		return fmt.Sprintf("연속 실패 한도(%d회)에 도달해 자동 릴레이를 정지했습니다", cfg.MaxFailures)
	default:
		return "회로 차단기가 작동해 자동 릴레이를 정지했습니다"
	}
}
