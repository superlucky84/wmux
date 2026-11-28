package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type daemonVersion struct {
	Status, SocketPath, CLIVersion, AppServerVersion string
}

func runningDaemon(ctx context.Context) (daemonVersion, error) {
	var version daemonVersion
	raw, err := exec.CommandContext(ctx, "codex", "app-server", "daemon", "version").Output()
	if err != nil || json.Unmarshal(raw, &version) != nil {
		return version, errors.New("daemon_version_unavailable")
	}
	if version.Status != "running" || !filepath.IsAbs(version.SocketPath) {
		return version, errors.New("shared_daemon_not_running")
	}
	if version.CLIVersion == "" || version.CLIVersion != version.AppServerVersion {
		return version, errors.New("daemon_cli_version_mismatch")
	}
	return version, nil
}

type FixtureBinding struct {
	PaneID         string `json:"pane_id"`
	PID            int    `json:"pid"`
	ProcessStarted string `json:"process_started"`
	ThreadID       string `json:"thread_id"`
	Source         string `json:"source"`
	CwdMatched     bool   `json:"cwd_matched"`
}

type CodexSharedReport struct {
	SchemaVersion          int              `json:"schema_version"`
	Status                 string           `json:"status"`
	CodexVersion           string           `json:"codex_version,omitempty"`
	IsolatedTmux           bool             `json:"isolated_tmux"`
	Steps                  []LiveStep       `json:"steps"`
	Bindings               []FixtureBinding `json:"bindings,omitempty"`
	UsagePreflight         string           `json:"usage_preflight,omitempty"`
	DraftPreserved         bool             `json:"draft_preserved"`
	QueueClientIDBound     bool             `json:"queue_client_id_bound"`
	ReplyBound             bool             `json:"reply_bound"`
	OtherFixtureUnchanged  bool             `json:"other_fixture_unchanged"`
	PaneIdentitiesRetained bool             `json:"pane_identities_retained"`
	ArchivedFixtures       int              `json:"archived_fixtures"`
	SharedDaemonMaintained bool             `json:"shared_daemon_maintained"`
	AutomaticDelivery      string           `json:"automatic_delivery"`
	ModelCalls             int              `json:"model_calls"`
	ErrorClass             string           `json:"error_class,omitempty"`
}

var statusSession = regexp.MustCompile(`(?m)^\s*Session:\s*([0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})\s*$`)

func statusThreadID(screen string) (string, error) {
	matches := statusSession.FindAllStringSubmatch(screen, -1)
	if len(matches) != 1 {
		return "", errors.New("status_thread_id_ambiguous")
	}
	return matches[0][1], nil
}

func (t *isolatedTmux) identity(ctx context.Context) (FixtureBinding, error) {
	var identity FixtureBinding
	raw, err := t.run(ctx, "display-message", "-p", "-t", t.target, "#{pane_id}\t#{pane_pid}\t#{pane_dead}")
	fields := strings.Fields(raw)
	if err != nil || len(fields) != 3 || !strings.HasPrefix(fields[0], "%") || fields[2] != "0" {
		return identity, errors.New("fixture_pane_unavailable")
	}
	pid, err := strconv.Atoi(fields[1])
	if err != nil || pid <= 0 {
		return identity, errors.New("fixture_pid_invalid")
	}
	started, err := exec.CommandContext(ctx, "ps", "-p", fields[1], "-o", "lstart=").Output()
	if err != nil || strings.TrimSpace(string(started)) == "" {
		return identity, errors.New("fixture_process_unavailable")
	}
	identity.PaneID, identity.PID, identity.ProcessStarted = fields[0], pid, strings.TrimSpace(string(started))
	return identity, nil
}

func samePane(a, b FixtureBinding) bool {
	return a.PaneID == b.PaneID && a.PID == b.PID && a.ProcessStarted == b.ProcessStarted
}

func (t *isolatedTmux) statusThread(ctx context.Context) (string, error) {
	if err := t.typeText(ctx, "/status"); err != nil {
		return "", errors.New("status_input_failed")
	}
	statusCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := t.waitScreen(statusCtx, func(s string) bool { return composerContains(s, "/status") }); err != nil {
		return "", errors.New("status_input_not_visible")
	}
	if err := t.key(ctx, "Enter"); err != nil {
		return "", errors.New("status_submit_failed")
	}
	screen, err := t.waitScreen(statusCtx, func(s string) bool {
		_, err := statusThreadID(s)
		return err == nil
	})
	if err != nil {
		return "", errors.New("status_thread_id_not_observed")
	}
	id, err := statusThreadID(screen)
	_ = t.key(ctx, "Escape") // Only our idle fixture; dismiss a status overlay if present.
	return id, err
}

func pasteFixture(ctx context.Context, t *isolatedTmux, text, token string, submit bool) error {
	if err := t.pasteText(ctx, text); err != nil {
		return errors.New("fixture_input_failed")
	}
	inputCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := t.waitScreen(inputCtx, func(s string) bool { return composerContains(s, token) }); err != nil {
		return errors.New("fixture_input_not_visible")
	}
	if submit {
		if err := t.key(ctx, "Enter"); err != nil {
			return errors.New("fixture_submit_failed")
		}
	}
	return nil
}

// CodexShared only joins fixture threads identified inside a private tmux.
// It never lists user threads, restarts the daemon, or sends keys to user panes.
func CodexShared(ctx context.Context, options CodexLiveOptions) (report CodexSharedReport) {
	report = CodexSharedReport{SchemaVersion: 1, Status: "blocked", IsolatedTmux: true, AutomaticDelivery: "unverified"}
	step := func(name, result, detail string) {
		report.Steps = append(report.Steps, LiveStep{name, result, detail})
		if options.Log != nil {
			fmt.Fprintf(options.Log, "[codex-shared] %s: %s %s\n", name, result, detail)
		}
	}
	fail := func(stage, class string) {
		step(stage, "fail", class)
		report.ErrorClass = class
	}
	project, err := filepath.EvalSymlinks(options.Project)
	if err == nil {
		project, err = filepath.Abs(project)
	}
	if info, statErr := os.Stat(project); err != nil || statErr != nil || !info.IsDir() {
		fail("project", "project_directory_missing")
		return report
	}
	version, err := runningDaemon(ctx)
	if err != nil {
		fail("shared_daemon", err.Error())
		return report
	}
	report.CodexVersion = version.CLIVersion
	step("shared_daemon", "pass", "running daemon discovered without start or restart")
	conn, err := dialUnixWebSocket(ctx, version.SocketPath)
	if err != nil {
		fail("observer", "shared_socket_unavailable")
		return report
	}
	client := NewScopedLiveRPC(conn, "initialize", "account/rateLimits/read",
		"thread/resume", "thread/read", "thread/turns/list", "thread/queue/add", "thread/queue/start", "thread/archive")
	defer client.Close()
	call := func(method string, params any) (json.RawMessage, error) {
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return client.Call(callCtx, method, params)
	}
	if _, err = call("initialize", map[string]any{
		"clientInfo":   map[string]string{"name": "wmux_phase0_scoped_observer", "version": "0.0.0"},
		"capabilities": map[string]any{"experimentalApi": true},
	}); err != nil {
		fail("observer", "initialize_failed")
		return report
	}
	if err = client.Notify("initialized"); err != nil {
		fail("observer", "initialized_failed")
		return report
	}
	events := &eventLog{}
	go events.pump(client.Notifications)
	raw, err := call("account/rateLimits/read", map[string]any{"excludeResetCreditDetails": true})
	var limits struct {
		Allowed *bool `json:"ordinaryUsageAllowed"`
	}
	if err != nil || json.Unmarshal(raw, &limits) != nil || limits.Allowed == nil {
		fail("usage_preflight", "usage_unknown")
		return report
	}
	if !*limits.Allowed {
		report.UsagePreflight = "blocked"
		fail("usage_preflight", "usage_limit_reached")
		return report
	}
	report.UsagePreflight = "allowed"
	step("usage_preflight", "pass", "no model call for preflight")
	dir, err := os.MkdirTemp("/tmp", "wmux-shared-")
	if err != nil {
		fail("fixture", "temporary_directory_unavailable")
		return report
	}
	defer os.RemoveAll(dir)
	first, second := newIsolatedTmux(dir, "fixture-a"), newIsolatedTmux(dir, "fixture-b")
	// Cleanup only the fixture server and threads whose challenge was verified.
	defer func() {
		first.kill()
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if options.Archive {
			for _, binding := range report.Bindings {
				if _, err := client.Call(cleanupCtx, "thread/archive", map[string]any{"threadId": binding.ThreadID}); err == nil {
					report.ArchivedFixtures++
				}
			}
		}
		after, err := runningDaemon(cleanupCtx)
		report.SharedDaemonMaintained = err == nil && after.SocketPath == version.SocketPath && after.AppServerVersion == version.AppServerVersion
		if report.Status == "shared_binding_verified" && (!report.SharedDaemonMaintained || (options.Archive && report.ArchivedFixtures != len(report.Bindings))) {
			report.Status, report.AutomaticDelivery = "partial", "unverified"
			fail("cleanup", "fixture_cleanup_not_confirmed")
		}
	}()
	if options.StepTimeout <= 0 {
		options.StepTimeout = 90 * time.Second
	}
	turns := func(id string) ([]liveTurn, error) {
		raw, err := call("thread/turns/list", map[string]any{"threadId": id, "limit": 20, "itemsView": "full", "sortDirection": "asc"})
		if err != nil {
			return nil, err
		}
		var page struct {
			Data []liveTurn `json:"data"`
		}
		if json.Unmarshal(raw, &page) != nil {
			return nil, errors.New("invalid_turn_page")
		}
		return page.Data, nil
	}
	bind := func(t *isolatedTmux, label string) (FixtureBinding, error) {
		var binding FixtureBinding
		if class, _ := t.start(ctx, "140", "50", "codex", "--remote", "unix://"+version.SocketPath, "-C", project); class != "" {
			return binding, errors.New(class)
		}
		readyCtx, cancelReady := context.WithTimeout(ctx, 25*time.Second)
		screen, err := t.waitStable(readyCtx, 1500*time.Millisecond)
		cancelReady()
		if strings.Contains(screen, "Trust this folder?") {
			return binding, errors.New("folder_trust_required")
		}
		if err != nil || !strings.Contains(screen, "›") {
			return binding, errors.New("fixture_tui_not_ready")
		}
		binding, err = t.identity(ctx)
		if err != nil {
			return binding, err
		}
		binding.ThreadID, err = t.statusThread(ctx)
		if err != nil {
			return binding, err
		}
		binding.Source = "fixture /status Session + pane ID/PID/process start"
		client.AllowThread(binding.ThreadID)
		token := probeToken("WMUX_SHARED_" + label)
		if err := pasteFixture(ctx, t, "Reply with exactly "+token+" and nothing else.", token, true); err != nil {
			return binding, err
		}
		report.ModelCalls++
		deadline := time.Now().Add(options.StepTimeout)
		for ctx.Err() == nil && time.Now().Before(deadline) {
			if _, err := call("thread/resume", map[string]any{"threadId": binding.ThreadID, "excludeTurns": true}); err == nil {
				page, err := turns(binding.ThreadID)
				if err == nil {
					for _, turn := range page {
						if strings.Contains(turn.userText(), token) && turn.Status == "completed" && strings.TrimSpace(turn.lastAgentText()) == token {
							raw, err := call("thread/read", map[string]any{"threadId": binding.ThreadID, "includeTurns": false})
							var info struct {
								Thread struct{ ID, Cwd string } `json:"thread"`
							}
							if err != nil || json.Unmarshal(raw, &info) != nil || info.Thread.ID != binding.ThreadID {
								return binding, errors.New("fixture_thread_metadata_mismatch")
							}
							cwd, err := filepath.EvalSymlinks(info.Thread.Cwd)
							binding.CwdMatched = err == nil && cwd == project
							if !binding.CwdMatched {
								return binding, errors.New("fixture_thread_cwd_mismatch")
							}
							return binding, nil
						}
					}
				}
			}
			select {
			case <-ctx.Done():
				return binding, ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
		return binding, errors.New("fixture_turn_not_verified")
	}
	for i, t := range []*isolatedTmux{first, second} {
		binding, err := bind(t, strconv.Itoa(i+1))
		if err != nil {
			fail("bind_fixture", err.Error())
			return report
		}
		report.Bindings = append(report.Bindings, binding)
		step("bind_fixture", "pass", fmt.Sprintf("fixture %d bound by explicit ID, cwd, and direct-turn challenge", i+1))
	}
	a, b := report.Bindings[0], report.Bindings[1]
	if a.ThreadID == b.ThreadID || a.PaneID == b.PaneID {
		fail("distinct_fixtures", "fixture_identity_collision")
		return report
	}
	step("distinct_fixtures", "pass", "same cwd, distinct native threads and panes")
	draftA, draftB := probeToken("WMUX_DRAFT_A"), probeToken("WMUX_DRAFT_B")
	for i, t := range []*isolatedTmux{first, second} {
		token := []string{draftA, draftB}[i]
		if err := pasteFixture(ctx, t, "사용자 작성 중 "+token, token, false); err != nil {
			fail("draft", err.Error())
			return report
		}
	}
	for i, t := range []*isolatedTmux{first, second} {
		identity, err := t.identity(ctx)
		if err != nil || !samePane(identity, report.Bindings[i]) {
			fail("pane_recheck", "fixture_pane_changed")
			return report
		}
	}
	report.PaneIdentitiesRetained = true
	clientID, replyToken := randomID(), probeToken("WMUX_SHARED_QUEUE")
	before := events.mark()
	raw, err = call("thread/queue/add", map[string]any{"threadId": a.ThreadID, "clientUserMessageId": clientID,
		"input": []map[string]any{{"type": "text", "text": "Reply with exactly " + replyToken + " and nothing else."}}})
	if err != nil {
		fail("queue", "queue_add_failed")
		return report
	}
	report.ModelCalls++
	var queued struct {
		QueuedSubmission struct {
			ID string `json:"id"`
		} `json:"queuedSubmission"`
	}
	_ = json.Unmarshal(raw, &queued)
	startCtx, cancelStart := context.WithTimeout(ctx, 15*time.Second)
	_, err = events.waitFor(startCtx, before, turnEvent("turn/started", a.ThreadID))
	cancelStart()
	if err != nil {
		if queued.QueuedSubmission.ID == "" {
			fail("queue", "queue_submission_id_missing")
			return report
		}
		if _, err := call("thread/queue/start", map[string]any{"threadId": a.ThreadID, "queuedSubmissionId": queued.QueuedSubmission.ID}); err != nil {
			fail("queue", "queue_start_failed")
			return report
		}
	}
	deadline := time.Now().Add(options.StepTimeout)
	for ctx.Err() == nil && time.Now().Before(deadline) {
		page, _ := turns(a.ThreadID)
		for _, turn := range page {
			for _, id := range turn.userClientIDs() {
				if id == clientID && turn.Status == "completed" {
					report.QueueClientIDBound = true
					report.ReplyBound = strings.TrimSpace(turn.lastAgentText()) == replyToken
				}
			}
		}
		if report.ReplyBound {
			break
		}
		select {
		case <-ctx.Done():
			break
		case <-time.After(200 * time.Millisecond):
		}
	}
	screenA, errA := first.capture(ctx)
	screenB, errB := second.capture(ctx)
	report.DraftPreserved = errA == nil && composerContains(screenA, draftA)
	pageB, readErr := turns(b.ThreadID)
	// B has only the one verified direct turn. Neither unsent draft was submitted.
	report.OtherFixtureUnchanged = errB == nil && composerContains(screenB, draftB) && readErr == nil && len(pageB) == 1
	for _, event := range events.since(before) {
		if turnEvent("turn/started", b.ThreadID)(event) {
			report.OtherFixtureUnchanged = false
		}
	}
	if !report.QueueClientIDBound || !report.ReplyBound || !report.DraftPreserved || !report.OtherFixtureUnchanged {
		fail("queue_binding", "queue_or_draft_invariant_failed")
		report.Status = "partial"
		return report
	}
	step("queue_binding", "pass", "queue clientId/reply and A draft match; B draft and sole turn unchanged")
	report.Status, report.AutomaticDelivery = "shared_binding_verified", "candidate"
	return report
}

// SharedLoadedThreads asks the running shared Codex daemon which thread IDs are loaded in memory (thread/loaded/list).
// It returns IDs only, never starts or restarts the daemon, and sends nothing else (Phase 7 conversation-switch check).
func SharedLoadedThreads(ctx context.Context) ([]string, error) {
	version, err := runningDaemon(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := dialUnixWebSocket(ctx, version.SocketPath)
	if err != nil {
		return nil, err
	}
	client := NewLiveRPC(conn, "initialize", "thread/loaded/list")
	defer client.Close()
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := client.Call(callCtx, "initialize", map[string]any{"clientInfo": map[string]string{"name": "wmux_loaded_check", "version": "0"},
		"capabilities": map[string]any{"experimentalApi": true}}); err != nil {
		return nil, err
	}
	if err := client.Notify("initialized"); err != nil {
		return nil, err
	}
	raw, err := client.Call(callCtx, "thread/loaded/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var list struct {
		Data []string `json:"data"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list.Data, nil
}
