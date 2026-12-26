package daemon

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
)

// tryAutoLaunchRelay asynchronously starts one new session for the next unattempted eligible provider
// when no idle peer exists and auto_launch is on (DC-74, H3).
func (d *Daemon) tryAutoLaunchRelay(
	ctx context.Context,
	tw controller.TowerSummary,
	cfg controller.RelayConfig,
	rootID string,
	srcSess controller.SessionSummary,
	srcIn controller.Instruction,
	kind controller.RelayTriggerKind,
	detail string,
	hints map[string]controller.SessionUsageHint,
) (bool, error) {
	// Refuse auto-launch if the source session has no known project directory (never spawn in daemon cwd/root, H3 #3).
	projectRoot := strings.TrimSpace(srcSess.ProjectRoot)
	if projectRoot == "" {
		return false, nil
	}
	// Skip if an auto-launch for this source instruction is already in flight.
	existing, err := d.svc.ActiveRelayRunsByState(ctx, tw.ID, controller.RelayStateLaunching)
	if err != nil {
		return false, err
	}
	for _, r := range existing {
		if r.SourceInstructionID == srcIn.ID {
			return true, nil
		}
	}

	attempted, err := d.svc.AttemptedLaunchProviders(ctx, tw.ID, srcIn.ID)
	if err != nil {
		return false, err
	}
	provider := pickLaunchProvider(cfg.LaunchProviders, srcSess.Provider, tw.Sessions, hints, attempted)
	if provider == "" {
		return false, nil
	}
	alias := nextRelayAlias(provider, tw.Sessions)

	run, created, err := d.svc.RecordRelayRun(ctx, controller.RecordRelayRunRequest{
		ControllerID:        tw.ID,
		RootInstructionID:   rootID,
		SourceInstructionID: srcIn.ID,
		SourceSessionID:     srcSess.SessionID,
		TriggerKind:         kind,
		TriggerKey:          "launch:" + srcIn.ID + ":" + provider,
		TriggerDetail:       detail,
		State:               controller.RelayStateLaunching,
	})
	if err != nil {
		return false, err
	}
	if !created {
		return run.State == controller.RelayStateLaunching, nil
	}

	launcher := d.RelayLauncher
	if launcher == nil {
		h := &handler{d: d}
		launcher = h.launch
	}
	params := launchParams{
		ControllerID: tw.ID,
		Provider:     provider,
		ProjectRoot:  projectRoot,
		Alias:        alias,
	}
	baseCtx := d.mainCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	// Run launcher off the daemon tick loop so LaunchWait (up to 30s) never blocks observation, dispatch, or shutdown (H3 #1).
	d.mainWG.Add(1)
	go func() {
		defer d.mainWG.Done()
		lctx, cancel := context.WithTimeout(baseCtx, d.launchWait())
		defer cancel()
		attached, lerr := launcher(lctx, params)
		if lerr != nil {
			_ = d.svc.UpdateRelayRunState(context.WithoutCancel(baseCtx), run.RelayID, controller.RelayStateFailed, "", "", "auto_launch_failed("+provider+"): "+lerr.Error())
			d.Notify()
			return
		}
		_ = d.svc.UpdateRelayRunState(context.WithoutCancel(baseCtx), run.RelayID, controller.RelayStateLaunching, attached.SessionID, "", "")
		d.Notify()
	}()
	return true, nil
}

// advanceLaunchingRelays checks any launching relay runs and hands off the emergency relay pack
// once the newly launched session is idle and not awaiting pairing (DC-74, H3).
func (d *Daemon) advanceLaunchingRelays(
	ctx context.Context,
	tw controller.TowerSummary,
	cfg controller.RelayConfig,
	sessionsByID map[string]controller.SessionSummary,
	now time.Time,
) (bool, error) {
	runs, err := d.svc.ActiveRelayRunsByState(ctx, tw.ID, controller.RelayStateLaunching)
	if err != nil || len(runs) == 0 {
		return false, err
	}
	changed := false
	for _, run := range runs {
		srcIn, err := d.svc.InstructionByID(ctx, tw.ID, run.SourceInstructionID)
		if err != nil {
			_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateFailed, "", "", "source_instruction_missing")
			changed = true
			continue
		}
		if srcIn.Handoff != nil && srcIn.Handoff.SupersededBy != "" {
			_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateRelayed, "", srcIn.Handoff.SupersededBy, "")
			changed = true
			continue
		}
		if run.TargetSessionID != "" {
			if targetSess, ok := sessionsByID[run.TargetSessionID]; ok && targetSess.Epoch > 0 && !targetSess.PairingPending && targetSess.Activity == controller.ActivityIdle {
				srcSess := sessionsByID[run.SourceSessionID]
				_, latestReply, _, _ := d.svc.LatestReplyContent(ctx, srcSess.SessionID, srcSess.Epoch)
				nextTarget, nextBody := "", ""
				if srcIn.Handoff != nil && len(srcIn.Handoff.Steps) > 0 {
					nextTarget = srcIn.Handoff.Steps[0].Target
					nextBody = srcIn.Handoff.Steps[0].Body
				}
				pack := BuildRelayPack(ctx, RelayPackInput{
					SourceAlias:         srcSess.Alias,
					SourceProvider:      srcSess.Provider,
					TriggerDetail:       run.TriggerDetail,
					SourceInstructionID: srcIn.ID,
					OriginalBody:        srcIn.Body,
					ProjectRoot:         srcSess.ProjectRoot,
					LatestReply:         latestReply,
					HopNumber:           run.HopNumber,
					MaxHops:             cfg.MaxHops,
					NextHandoffTarget:   nextTarget,
					NextHandoffBody:     nextBody,
				})
				res, rerr := d.svc.ExecuteEmergencyRelay(ctx, controller.EmergencyRelayRequest{
					ControllerID:        tw.ID,
					SourceInstructionID: srcIn.ID,
					Source:              srcIn.Target,
					TargetAlias:         targetSess.Alias,
					TriggerKind:         run.TriggerKind,
					TriggerKey:          "emergency:" + srcIn.ID,
					TriggerDetail:       run.TriggerDetail,
					Body:                pack,
				})
				if rerr != nil {
					_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateFailed, targetSess.SessionID, "", rerr.Error())
				} else {
					_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateRelayed, targetSess.SessionID, res.NewInstructionID, "")
				}
				changed = true
				continue
			}
		}
		if createdAt, err := time.Parse(time.RFC3339Nano, run.CreatedAt); err == nil {
			if now.UTC().Sub(createdAt) >= d.launchWait() {
				_ = d.svc.UpdateRelayRunState(ctx, run.RelayID, controller.RelayStateFailed, "", "", "launch_timeout")
				changed = true
			}
		}
	}
	return changed, nil
}

// pickLaunchProvider selects the next unattempted configured provider, preferring providers different from sourceProvider (H3 #2).
func pickLaunchProvider(
	providersList []string,
	sourceProvider string,
	sessions []controller.SessionSummary,
	hints map[string]controller.SessionUsageHint,
	attempted map[string]bool,
) string {
	exhaustedProviders := map[string]bool{}
	for _, s := range sessions {
		if h, ok := hints[s.SessionID]; ok && h.Known && h.Exhausted {
			exhaustedProviders[s.Provider] = true
		}
	}
	for _, p := range providersList {
		if !attempted[p] && p != sourceProvider && !exhaustedProviders[p] {
			return p
		}
	}
	for _, p := range providersList {
		if !attempted[p] && !exhaustedProviders[p] {
			return p
		}
	}
	return ""
}

func nextRelayAlias(provider string, sessions []controller.SessionSummary) string {
	used := map[string]bool{}
	for _, s := range sessions {
		used[s.Alias] = true
	}
	for i := 1; i <= 99; i++ {
		cand := fmt.Sprintf("relay-%s-%d", provider, i)
		if !used[cand] {
			return cand
		}
	}
	return fmt.Sprintf("relay-%s-%d", provider, time.Now().Unix()%10000)
}
