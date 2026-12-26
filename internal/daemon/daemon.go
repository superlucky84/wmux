// Package daemon runs the control plane: recovery on start, the local socket, and the dispatcher loop. It does not
// depend on the main agent executor or on any client staying connected.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/gitinfo"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/antigravity"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
	"github.com/superlucky84/wmux/internal/transport"
)

// MainStatus reports the main agent executor. It is informational: a missing or failed executor never stops the
// daemon, direct instructions or registered rules (RQ-36).
type MainStatus func() string

// Daemon is one user's control-plane process.
type Daemon struct {
	Home     string
	Adapters map[string]controller.Adapter
	// Interval is how often the dispatcher runs without a wake-up.
	Interval time.Duration
	Main     MainStatus
	Version  string
	// ClaudeRoot overrides the Claude config directory read for session identity (tests).
	ClaudeRoot string
	// SkipTmuxCheck skips the start-up tmux version check (tests that never touch tmux).
	SkipTmuxCheck bool
	// Planner asks the main agent (tests); nil runs the tower's main CLI.
	Planner    PlanFunc
	main       mainState
	mainWG     sync.WaitGroup
	mainCtx    context.Context
	mainCancel context.CancelFunc
	// Notices delivers notices (tests); nil uses the tower's tmux clients and settings.json.
	Notices  Notifier
	notified int64
	notifyMu sync.Mutex
	// Launch overrides the command line of new sessions (tests); LaunchWait bounds waiting for the CLI to start.
	Launch     LaunchCommand
	LaunchWait time.Duration
	// AutoPairBin overrides the wmux binary path invoked when auto-pairing an idle Codex pane (tests).
	AutoPairBin string
	// AutoBindBin is the wmux binary path used to auto-restore tmux popup keys after reboot/tmux restart
	// (set by `wmux daemon run`; empty disables automatic binding in tests).
	AutoBindBin string
	// AutoBindSockets overrides target tmux sockets for auto-binding (tests).
	AutoBindSockets []string
	// Now overrides the daemon clock for time-based checks such as opt-in auto-completion (tests).
	Now func() time.Time
	// DefaultTower names the tower made at start when there is none (set by `wmux daemon run`; empty makes none,
	// docs/join-suggestions/DESIGN.md).
	DefaultTower string

	ready     chan struct{}
	once      sync.Once
	server    *transport.Server
	svc       *controller.Service
	recovery  controller.RecoveryReport
	startedAt string

	waitMu  sync.Mutex
	waiting map[string]string // instruction ID -> why the last pass did not send it (memory only)

	agyMu          sync.Mutex
	agyEndpoints   map[controller.SessionRef]antigravity.LiveEndpoint // memory-only ConversationService endpoints
	agyReceiveWait map[controller.SessionRef]time.Time                // last empty receive poll per membership
	agyScreenAct   map[controller.SessionRef]controller.Activity      // debounce repeated screen-based busy ticks
	lastTmuxSync   time.Time                                          // last pass that synced live tmux session names
	lastKeySync    time.Time                                          // last pass that checked/restored tmux popup keys

	gitMu    sync.Mutex
	gitCache map[string]gitCacheEntry

	usages usageCache

	// RelayUsageOverride injects deterministic usage snapshots into evaluateRelays in tests.
	RelayUsageOverride func(context.Context) []UsageStatus
	// RelayLauncher overrides auto-launch session spawning in tests; nil uses handler.launch.
	RelayLauncher func(context.Context, launchParams) (AttachResult, error)
	limitMu       sync.Mutex
	limitSignals  map[controller.SessionRef]limitSignal
}

type gitCacheEntry struct {
	info gitinfo.Info
	at   time.Time
}

const gitCacheTTL = 5 * time.Second
const keySyncInterval = 10 * time.Second

func (d *Daemon) ensurePopupKeys(ctx context.Context) {
	if strings.TrimSpace(d.AutoBindBin) == "" {
		return
	}
	now := d.now()
	if !d.lastKeySync.IsZero() && now.Sub(d.lastKeySync) < keySyncInterval {
		return
	}
	d.lastKeySync = now

	ks, _, err := store.LoadKeySettings(d.Home)
	if err != nil || !ks.AutoBindEnabled() {
		return
	}
	key := ks.EffectiveKey(tmux.DefaultPopupKey)
	homeEnv := os.Getenv(store.HomeEnv)

	var sockets []string
	seen := map[string]bool{}
	addSock := func(s string) {
		if !seen[s] {
			seen[s] = true
			sockets = append(sockets, s)
		}
	}
	if len(d.AutoBindSockets) > 0 {
		for _, s := range d.AutoBindSockets {
			addSock(s)
		}
	} else {
		if homeEnv == "" {
			// Default tmux server for normal user launches (e.g. brew services start wmux).
			addSock("")
		}
		if d.svc != nil {
			if towers, err := d.svc.Towers(ctx); err == nil {
				for _, tw := range towers {
					if sock := socketPathOf(tw.TmuxServer); sock != "" {
						addSock(sock)
					}
				}
			}
		}
	}
	for _, sock := range sockets {
		kctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, _ = tmux.EnsureAutoPopupKey(kctx, tmux.KeyConfig{
			Socket:            sock,
			Home:              d.Home,
			Key:               key,
			Binary:            d.AutoBindBin,
			HomeEnv:           homeEnv,
			AllowStaleRefresh: homeEnv == "",
		})
		cancel()
	}
}

func socketPathOf(tmuxServer string) string {
	sock, _, _ := strings.Cut(strings.TrimSpace(tmuxServer), "|")
	return sock
}

func (d *Daemon) gitInfo(root string) gitinfo.Info {
	root = strings.TrimSpace(root)
	if root == "" {
		return gitinfo.Info{}
	}
	now := d.now()
	d.gitMu.Lock()
	if entry, ok := d.gitCache[root]; ok && now.Sub(entry.at) < gitCacheTTL {
		d.gitMu.Unlock()
		return entry.info
	}
	d.gitMu.Unlock()

	info := gitinfo.Read(root)
	d.gitMu.Lock()
	if d.gitCache == nil || len(d.gitCache) >= 256 {
		d.gitCache = map[string]gitCacheEntry{}
	}
	d.gitCache[root] = gitCacheEntry{info: info, at: now}
	d.gitMu.Unlock()
	return info
}

func (d *Daemon) enrichTowersGit(towers []controller.TowerSummary) {
	for i := range towers {
		for j := range towers[i].Sessions {
			root := towers[i].Sessions[j].ProjectRoot
			if root == "" {
				continue
			}
			info := d.gitInfo(root)
			towers[i].Sessions[j].GitBranch = info.Branch
			towers[i].Sessions[j].GitWorktree = info.Worktree
		}
	}
}

func (d *Daemon) agyScreenChanged(ref controller.SessionRef, act controller.Activity) bool {
	d.agyMu.Lock()
	defer d.agyMu.Unlock()
	if d.agyScreenAct == nil {
		d.agyScreenAct = map[controller.SessionRef]controller.Activity{}
	}
	prev, ok := d.agyScreenAct[ref]
	d.agyScreenAct[ref] = act
	return !ok || prev != act
}

func (d *Daemon) setAgyEndpoint(ref controller.SessionRef, ep antigravity.LiveEndpoint) {
	if !ep.Valid() {
		return
	}
	d.agyMu.Lock()
	defer d.agyMu.Unlock()
	if d.agyEndpoints == nil {
		d.agyEndpoints = map[controller.SessionRef]antigravity.LiveEndpoint{}
	}
	d.agyEndpoints[ref] = ep
}

func (d *Daemon) agyEndpoint(ref controller.SessionRef) (antigravity.LiveEndpoint, bool) {
	d.agyMu.Lock()
	defer d.agyMu.Unlock()
	ep, ok := d.agyEndpoints[ref]
	return ep, ok
}

func (d *Daemon) markAgyReceiveWaiting(ref controller.SessionRef, waiting bool) {
	d.agyMu.Lock()
	defer d.agyMu.Unlock()
	if d.agyReceiveWait == nil {
		d.agyReceiveWait = map[controller.SessionRef]time.Time{}
	}
	if waiting {
		d.agyReceiveWait[ref] = time.Now()
	} else {
		delete(d.agyReceiveWait, ref)
	}
}

func (d *Daemon) isAgyReceiveWaiting(ref controller.SessionRef) bool {
	d.agyMu.Lock()
	defer d.agyMu.Unlock()
	at, ok := d.agyReceiveWait[ref]
	return ok && time.Since(at) < 35*time.Second
}

func (d *Daemon) launchWait() time.Duration {
	if d.LaunchWait > 0 {
		return d.LaunchWait
	}
	return 30 * time.Second
}

func (d *Daemon) claudeRoot() string {
	if d.ClaudeRoot != "" {
		return d.ClaudeRoot
	}
	return claude.Root()
}

func (d *Daemon) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Ready is closed once recovery finished and the socket accepts connections.
func (d *Daemon) Ready() <-chan struct{} {
	d.once.Do(func() { d.ready = make(chan struct{}) })
	return d.ready
}

// Service is the control-plane service of a running daemon (for in-process adapters and tests).
func (d *Daemon) Service() *controller.Service { return d.svc }

// Notify wakes clients and the dispatcher after a change made outside a client request.
func (d *Daemon) Notify() {
	if d.server != nil {
		d.server.Notify()
	}
}

// Run opens the store, recovers, serves the socket and dispatches until ctx ends.
func (d *Daemon) Run(ctx context.Context) error {
	d.Ready()
	ready := d.ready
	if d.Interval <= 0 {
		d.Interval = 500 * time.Millisecond
	}
	if d.Main == nil {
		d.Main = func() string { return "관제탑별 (wmux tower main 또는 관제 화면 /main으로 고름)" }
	}
	if !d.SkipTmuxCheck {
		if _, err := tmux.CheckInstalled(ctx); err != nil {
			return fmt.Errorf("wmux needs tmux 3.4 or newer: %w", err)
		}
	}
	db, err := store.Open(ctx, d.Home)
	if err != nil {
		return err
	}
	defer db.Close()
	d.svc = controller.New(db.DB())
	if d.Now != nil {
		d.svc.SetNow(d.Now)
	}
	d.svc.Undeliverable = d.undeliverable
	if a, ok := d.Adapters["codex"].(*codex.Adapter); ok && a.Screen == nil {
		a.Screen = d.memberScreen         // DC-47
		defer func() { a.Screen = nil }() // a later Run with the same adapter must not read through this one
	}
	if a, ok := d.Adapters["antigravity"].(*antigravity.Adapter); ok {
		if a.ReadyCheck == nil {
			a.ReadyCheck = d.antigravityReady
			defer func() { a.ReadyCheck = nil }()
		}
		if a.Deliver == nil {
			a.Deliver = d.antigravityDeliver
			defer func() { a.Deliver = nil }()
		}
		if a.ReadyBusyCheck == nil {
			a.ReadyBusyCheck = d.antigravityReadyWhileBusy
			defer func() { a.ReadyBusyCheck = nil }()
		}
		if a.DeliverWhileBusy == nil {
			a.DeliverWhileBusy = d.antigravityDeliverWhileBusy
			defer func() { a.DeliverWhileBusy = nil }()
		}
	}
	// Recovery runs before the socket opens, so no client can trigger a dispatch first.
	if d.recovery, err = d.svc.Recover(ctx, d.Adapters); err != nil {
		return fmt.Errorf("recover: %w", err)
	}
	d.startedAt = d.now().UTC().Format(controller.StampFormat)
	d.mainCtx, d.mainCancel = context.WithCancel(context.Background())
	d.usages.open()
	defer d.usages.close() // after the cancel below, so a running read ends at once
	defer d.mainCancel()
	if err := d.ensureDefaultTower(ctx); err != nil {
		return fmt.Errorf("default tower: %w", err)
	}
	h := &handler{d: d}
	if err := h.recoverLaunches(ctx); err != nil {
		return fmt.Errorf("recover launches: %w", err)
	}
	server, err := transport.Listen(d.Home, h)
	if err != nil {
		return err
	}
	d.server = server
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(ctx) }()
	close(ready)
	dispatcher := d.svc.NewDispatcher(d.Adapters)
	dispatcher.ReceiveWaiting = d.isAgyReceiveWaiting
	if snap, err := d.svc.Snapshot(ctx); err == nil {
		d.notified = snap.Seq // only what happens from now on is notified
	}
	ticker := time.NewTicker(d.Interval)
	defer ticker.Stop()
	// stop ends main agent runs and closes the socket before the database closes, so no request is served and no
	// answer is written by a stopped daemon.
	stop := func(err error) error {
		d.mainCancel()
		d.mainWG.Wait()
		server.Close()
		<-serveErr
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return stop(nil)
		case err := <-serveErr:
			d.mainCancel()
			d.mainWG.Wait()
			server.Close()
			return err
		case <-ticker.C:
			// A pass is never cut off half way: shutdown is checked between passes, and Submit is bounded by the
			// dispatcher timeout. Observation comes first so a delivery sees the latest state.
			pass := context.WithoutCancel(ctx)
			observed, err := d.observe(pass)
			if err != nil {
				return stop(fmt.Errorf("observe: %w", err))
			}
			if expired, err := d.svc.ExpireHeld(pass, d.now()); err != nil {
				return stop(fmt.Errorf("expire held handoffs: %w", err))
			} else if expired > 0 {
				observed = true
			}
			if completed, err := d.svc.AutoCompleteReady(pass, d.now(), d.startedAt); err != nil {
				return stop(fmt.Errorf("auto complete: %w", err))
			} else if completed > 0 {
				observed = true
			}
			if promoted, err := d.svc.AutoPromoteReady(pass, d.now(), d.startedAt); err != nil {
				return stop(fmt.Errorf("auto promote: %w", err))
			} else if promoted > 0 {
				observed = true
			}
			if relayed, err := d.evaluateRelays(pass, d.now()); err != nil {
				return stop(fmt.Errorf("auto relay: %w", err))
			} else if relayed {
				observed = true
			}
			report, err := dispatcher.RunOnce(pass)
			if err != nil {
				// A failed pass leaves attempts as they are; the next start's recovery settles them.
				return stop(fmt.Errorf("dispatch: %w", err))
			}
			d.setWaiting(report.Waiting)
			if observed || len(report.Attempts) > 0 {
				server.Notify()
			}
			d.notifyNew(pass)
			d.ensurePopupKeys(ctx)
		}
	}
}

type codedError struct {
	code string
	err  error
}

func (e codedError) Error() string { return e.err.Error() }
func (e codedError) Unwrap() error { return e.err }
func (e codedError) Code() string  { return e.code }

func coded(err error) error {
	if err == nil {
		return nil
	}
	var alreadyCoded transport.Coded
	var detailed transport.Detailed
	if errors.As(err, &alreadyCoded) && errors.As(err, &detailed) {
		return err
	}
	for _, pair := range []struct {
		target error
		code   string
	}{
		{controller.ErrNotFound, "not_found"}, {controller.ErrOutOfScope, "out_of_scope"},
		{controller.ErrStaleMembership, "stale_membership"}, {controller.ErrPolicy, "policy"},
		{controller.ErrRevisionConflict, "revision_conflict"}, {controller.ErrAlreadyHanded, "already_handed"},
		{controller.ErrInvalid, "invalid"}, {controller.ErrAliasInUse, "alias_in_use"},
		{controller.ErrTransition, "transition"}, {controller.ErrCompletionEvidence, "completion_evidence"},
		{tmux.ErrPaneGone, "pane_gone"}, {tmux.ErrServerChanged, "server_changed"}, {controller.ErrProposalChanged, "proposal_changed"},
		{controller.ErrUndeliverable, "delivery_unavailable"},
	} {
		if errors.Is(err, pair.target) {
			return codedError{code: pair.code, err: err}
		}
	}
	return err
}

var errInvalidParams = fmt.Errorf("%w: params", controller.ErrInvalid)

func decode(params json.RawMessage, out any) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(params, &fields); err != nil {
		return fmt.Errorf("%w: %v", errInvalidParams, err)
	}
	// The origin of an instruction comes from the method, never from the request body.
	if _, ok := fields["origin"]; ok {
		return fmt.Errorf("%w: origin is decided by the daemon", controller.ErrInvalid)
	}
	if err := json.Unmarshal(params, out); err != nil {
		return fmt.Errorf("%w: %v", errInvalidParams, err)
	}
	return nil
}

func (d *Daemon) setWaiting(reasons map[string]string) {
	d.waitMu.Lock()
	defer d.waitMu.Unlock()
	d.waiting = reasons
}

// WaitReason is why the last dispatch pass did not send the instruction ("" when it was not held back).
func (d *Daemon) WaitReason(instructionID string) string {
	d.waitMu.Lock()
	defer d.waitMu.Unlock()
	return d.waiting[instructionID]
}

// undeliverable is why nothing can be delivered to a provider's running CLI: its adapter says its submit capability
// is unknown or unsupported (Antigravity). "" otherwise: verified and limited deliver, and a missing adapter or one
// that does not describe submission keeps the earlier behaviour (registered, held with a reason) (DC-48).
func (d *Daemon) undeliverable(provider string) string {
	described, ok := d.Adapters[provider].(providers.Described)
	if !ok {
		return ""
	}
	support, ok := described.Capabilities()[providers.CapSubmit]
	if !ok || (support.Level != providers.Unknown && support.Level != providers.Unsupported) {
		return ""
	}
	if support.Reason != "" {
		return support.Reason
	}
	return "delivery is " + string(support.Level)
}

// ensureDefaultTower makes an ordinary tower named d.DefaultTower when there is no tower at all, so a first run has
// somewhere to invite agents (sharing off, no main, no tmux server: it uses the server its screen opens in).
func (d *Daemon) ensureDefaultTower(ctx context.Context) error {
	if d.DefaultTower == "" {
		return nil
	}
	towers, err := d.svc.Towers(ctx)
	if err != nil || len(towers) > 0 {
		return err
	}
	_, err = d.svc.CreateController(ctx, controller.Controller{Name: d.DefaultTower})
	return err
}
