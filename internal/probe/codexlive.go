package probe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// CodexLiveOptions configures real-Codex fixtures. CodexLive uses a private
// app-server; CodexShared uses an existing daemon. Both isolate their tmux panes.
type CodexLiveOptions struct {
	Project     string        // existing directory Codex already trusts
	StepTimeout time.Duration // per model turn
	Archive     bool          // archive the probe thread afterwards
	Log         io.Writer     // optional progress log (metadata only)
}

type LiveStep struct {
	Name   string `json:"name"`
	Result string `json:"result"` // pass, fail, blocked, skipped
	Detail string `json:"detail,omitempty"`
}

type CodexLiveReport struct {
	SchemaVersion        int        `json:"schema_version"`
	Provider             string     `json:"provider"`
	Transport            string     `json:"transport"`
	Status               string     `json:"status"`
	IsolatedServer       bool       `json:"isolated_server"`
	IsolatedTmux         bool       `json:"isolated_tmux"`
	CodexVersion         string     `json:"codex_version,omitempty"`
	Steps                []LiveStep `json:"steps"`
	UsagePreflight       string     `json:"usage_preflight,omitempty"` // allowed, blocked, unknown, unavailable
	ThreadBound          bool       `json:"thread_bound"`
	QueueIdleStarted     string     `json:"queue_idle_started,omitempty"` // auto, after_queue_start, no
	DraftPreserved       bool       `json:"draft_preserved"`
	DraftSubmittedIntact bool       `json:"draft_submitted_intact"`
	QueueClientIDBound   bool       `json:"queue_client_id_bound"`
	QueueWhileActive     string     `json:"queue_while_active,omitempty"` // ordered, interleaved, not_run
	ReplyBound           bool       `json:"reply_bound"`
	ServerRequests       int        `json:"server_requests_declined"`
	ThreadArchived       bool       `json:"thread_archived"`
	ErrorClass           string     `json:"error_class,omitempty"`
	EnvironmentIssue     string     `json:"environment_issue,omitempty"`
	AutomaticDelivery    string     `json:"automatic_delivery"`
	ModelCalls           int        `json:"model_calls"`
}

var liveMethods = []string{
	"initialize", "account/rateLimits/read", "thread/loaded/list", "thread/resume", "thread/read",
	"thread/turns/list", "thread/queue/add", "thread/queue/list", "thread/queue/start", "thread/archive",
}

// eventLog records notifications so steps can wait on them by position.
type eventLog struct {
	mu     sync.Mutex
	events []Notification
}

func (l *eventLog) pump(source <-chan Notification) {
	for event := range source {
		l.mu.Lock()
		l.events = append(l.events, event)
		l.mu.Unlock()
	}
}

func (l *eventLog) mark() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.events)
}

func (l *eventLog) since(index int) []Notification {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Notification(nil), l.events[index:]...)
}

// waitFor returns the first notification after from that matches.
func (l *eventLog) waitFor(ctx context.Context, from int, match func(Notification) bool) (Notification, error) {
	for {
		for _, event := range l.since(from) {
			if match(event) {
				return event, nil
			}
		}
		select {
		case <-ctx.Done():
			return Notification{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

type liveTurn struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	StartedAt *int64 `json:"startedAt"`
	Items     []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ClientID string `json:"clientId"`
		Content  []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"items"`
}

func (t liveTurn) userText() string {
	var parts []string
	for _, item := range t.Items {
		if item.Type == "userMessage" {
			for _, content := range item.Content {
				if content.Type == "text" {
					parts = append(parts, content.Text)
				}
			}
		}
	}
	return strings.Join(parts, "\n")
}

func (t liveTurn) userClientIDs() []string {
	var ids []string
	for _, item := range t.Items {
		if item.Type == "userMessage" && item.ClientID != "" {
			ids = append(ids, item.ClientID)
		}
	}
	return ids
}

func (t liveTurn) lastAgentText() string {
	text := ""
	for _, item := range t.Items {
		if item.Type == "agentMessage" {
			text = item.Text
		}
	}
	return text
}

func turnEvent(method, threadID string) func(Notification) bool {
	return func(event Notification) bool {
		if event.Method != method {
			return false
		}
		var params struct {
			ThreadID string `json:"threadId"`
		}
		return json.Unmarshal(event.Params, &params) == nil && params.ThreadID == threadID
	}
}

func eventTurnID(event Notification) string {
	var params struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	_ = json.Unmarshal(event.Params, &params)
	return params.Turn.ID
}

func probeToken(prefix string) string {
	buffer := make([]byte, 3)
	_, _ = rand.Read(buffer)
	return strings.ToUpper(prefix + "_" + hex.EncodeToString(buffer))
}

func randomID() string {
	buffer := make([]byte, 16)
	_, _ = rand.Read(buffer)
	buffer[6] = buffer[6]&0x0f | 0x40
	buffer[8] = buffer[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", buffer[0:4], buffer[4:6], buffer[6:8], buffer[8:10], buffer[10:])
}

// composerContains reports whether text appears in the bottom part of the
// screen, where the Codex TUI keeps its input composer.
func composerContains(screen, text string) bool {
	lines := strings.Split(strings.TrimRight(screen, "\n "), "\n")
	// The composer sits above the one-line status footer; drafts can wrap.
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-10; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "›") {
			return strings.Contains(strings.Join(lines[i:], "\n"), text)
		}
	}
	return false
}

// CodexLive drives a real Codex TUI on a private app-server and checks whether a
// second client can bind to its thread and deliver work through the native queue
// while the user has an unsent draft. It makes real model calls.
func CodexLive(ctx context.Context, options CodexLiveOptions) (report CodexLiveReport) {
	report = CodexLiveReport{SchemaVersion: 1, Provider: "codex", Transport: "unix_websocket", Status: "blocked",
		IsolatedServer: true, IsolatedTmux: true, AutomaticDelivery: "unverified"}
	logf := func(format string, args ...any) {
		if options.Log != nil {
			fmt.Fprintf(options.Log, "[codex-live] "+format+"\n", args...)
		}
	}
	step := func(name, result, detail string) {
		report.Steps = append(report.Steps, LiveStep{Name: name, Result: result, Detail: detail})
		logf("%s: %s %s", name, result, detail)
	}
	if options.StepTimeout <= 0 {
		options.StepTimeout = 90 * time.Second
	}
	info, err := os.Stat(options.Project)
	if err != nil || !info.IsDir() {
		report.ErrorClass = "project_directory_missing"
		return report
	}
	if version, err := exec.CommandContext(ctx, "codex", "--version").Output(); err == nil {
		report.CodexVersion = strings.TrimSpace(string(version))
	}

	// Unix socket paths are short-limited, so keep the base directory under /tmp.
	dir, err := os.MkdirTemp("/tmp", "wmux-cx-")
	if err != nil {
		report.ErrorClass = "temporary_directory_unavailable"
		return report
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "cx.sock")

	serverCtx, stopServer := context.WithCancel(context.Background())
	defer stopServer()
	server := exec.CommandContext(serverCtx, "codex", "app-server", "--listen", "unix://"+socket,
		"-c", `model_reasoning_effort="low"`) // keep probe turns short; user config untouched
	serverErr := &limitedBuffer{limit: 16 << 10}
	server.Stderr = serverErr
	if err := server.Start(); err != nil {
		report.ErrorClass = "app_server_start_failed"
		return report
	}
	defer func() {
		stopServer()
		_ = server.Wait()
	}()
	if !waitPath(ctx, socket, 10*time.Second) {
		report.ErrorClass = "app_server_socket_missing"
		report.EnvironmentIssue = environmentIssue(serverErr.String())
		return report
	}
	step("private_app_server", "pass", "")

	dialCtx, cancelDial := context.WithTimeout(ctx, 5*time.Second)
	conn, err := dialUnixWebSocket(dialCtx, socket)
	cancelDial()
	if err != nil {
		report.ErrorClass = err.Error()
		return report
	}
	client := NewLiveRPC(conn, liveMethods...)
	defer client.Close()
	events := &eventLog{}
	go events.pump(client.Notifications)
	call := func(method string, params any) (json.RawMessage, error) {
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		result, err := client.Call(callCtx, method, params)
		var rpcErr *RPCError
		if errors.As(err, &rpcErr) {
			logf("%s rejected: %d %.200s", method, rpcErr.Code, rpcErr.Message)
		}
		return result, err
	}
	if _, err := call("initialize", map[string]any{
		"clientInfo":   map[string]string{"name": "wmux_phase0_observer", "version": "0.0.0"},
		"capabilities": map[string]any{"experimentalApi": true},
	}); err != nil {
		report.ErrorClass = "observer_" + protocolError(err)
		return report
	}
	if err := client.Notify("initialized"); err != nil {
		report.ErrorClass = "initialized_write_failed"
		return report
	}
	step("observer_connected", "pass", "experimentalApi=true")

	// Preflight without a model call: stop before any turn if ordinary usage is
	// blocked, so an exhausted quota is not misread as a binding failure.
	if raw, err := call("account/rateLimits/read", map[string]any{"excludeResetCreditDetails": true}); err == nil {
		var limits struct {
			OrdinaryUsageAllowed *bool `json:"ordinaryUsageAllowed"`
			RateLimits           struct {
				RateLimitReachedType *string `json:"rateLimitReachedType"`
			} `json:"rateLimits"`
		}
		_ = json.Unmarshal(raw, &limits)
		switch {
		case limits.OrdinaryUsageAllowed != nil && !*limits.OrdinaryUsageAllowed, limits.RateLimits.RateLimitReachedType != nil:
			report.UsagePreflight = "blocked"
			step("usage_preflight", "blocked", "ordinary usage is not allowed now; no model call was made")
			report.ErrorClass = "usage_limit_reached"
			return report
		case limits.OrdinaryUsageAllowed == nil:
			report.UsagePreflight = "unknown"
		default:
			report.UsagePreflight = "allowed"
		}
	} else {
		report.UsagePreflight = "unavailable"
	}
	step("usage_preflight", "pass", report.UsagePreflight)

	tmux := newIsolatedTmux(dir, "wmux-codex")
	defer tmux.kill()
	if report.ErrorClass, report.EnvironmentIssue = tmux.start(ctx, "120", "40",
		"codex", "--remote", "unix://"+socket, "-C", options.Project); report.ErrorClass != "" {
		return report
	}
	// Decide only on a screen that stayed unchanged, so a half-drawn trust
	// dialog is never mistaken for the input composer.
	readyCtx, cancelReady := context.WithTimeout(ctx, 30*time.Second)
	screen, err := tmux.waitStable(readyCtx, 1500*time.Millisecond)
	cancelReady()
	if strings.Contains(screen, "Trust this folder?") {
		step("tui_ready", "blocked", "folder trust prompt; the probe never answers it")
		report.ErrorClass = "folder_trust_required"
		return report
	}
	if err != nil || strings.TrimSpace(screen) == "" {
		step("tui_ready", "fail", "TUI screen did not settle")
		report.ErrorClass = "tui_not_ready"
		return report
	}
	step("tui_ready", "pass", "")

	// Literal tmux key bursts can be buffered by the TUI's paste detector.
	// Use an explicit paste and observe it in the composer before Enter.
	pasteAndSubmit := func(text, token string) error {
		if err := tmux.pasteText(ctx, text); err != nil {
			return errors.New("tui_input_failed")
		}
		inputCtx, cancelInput := context.WithTimeout(ctx, 5*time.Second)
		defer cancelInput()
		if _, err := tmux.waitScreen(inputCtx, func(screen string) bool { return composerContains(screen, token) }); err != nil {
			return errors.New("tui_input_not_visible")
		}
		if err := tmux.key(ctx, "Enter"); err != nil {
			return errors.New("tui_submit_failed")
		}
		return nil
	}

	turnsList := func(threadID string) ([]liveTurn, error) {
		raw, err := call("thread/turns/list", map[string]any{"threadId": threadID, "limit": 20, "itemsView": "full", "sortDirection": "asc"})
		if err != nil {
			return nil, err
		}
		var page struct {
			Data []liveTurn `json:"data"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, errors.New("invalid_turn_list")
		}
		return page.Data, nil
	}
	findTurn := func(threadID, turnID string) (liveTurn, bool) {
		turns, err := turnsList(threadID)
		if err != nil {
			return liveTurn{}, false
		}
		for _, turn := range turns {
			if turn.ID == turnID {
				return turn, true
			}
		}
		return liveTurn{}, false
	}
	// waitTurn waits for the next turn on the thread to start and complete.
	waitTurn := func(threadID string, from int) (started, completed Notification, err error) {
		turnCtx, cancel := context.WithTimeout(ctx, options.StepTimeout)
		defer cancel()
		started, err = events.waitFor(turnCtx, from, turnEvent("turn/started", threadID))
		if err != nil {
			return
		}
		id := eventTurnID(started)
		completed, err = events.waitFor(turnCtx, from, func(event Notification) bool {
			return turnEvent("turn/completed", threadID)(event) && eventTurnID(event) == id
		})
		return
	}

	// Step A: the user types a message in the TUI; the observer must find and
	// subscribe to that same thread and see the turn it produced.
	tokenA := probeToken("WMUX_A")
	before := events.mark()
	if err := pasteAndSubmit("Reply with exactly "+tokenA+" and nothing else.", tokenA); err != nil {
		step("tui_input", "fail", err.Error())
		report.ErrorClass = err.Error()
		return report
	}
	report.ModelCalls++
	threadID := ""
	findCtx, cancelFind := context.WithTimeout(ctx, 30*time.Second)
	for threadID == "" && findCtx.Err() == nil {
		if raw, err := call("thread/loaded/list", map[string]any{}); err == nil {
			var loaded struct {
				Data []string `json:"data"`
			}
			if json.Unmarshal(raw, &loaded) == nil && len(loaded.Data) == 1 {
				threadID = loaded.Data[0]
				break
			} else if len(loaded.Data) > 1 {
				break // more than one thread: binding would be a guess
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	cancelFind()
	if threadID == "" {
		step("bind_thread", "fail", "exactly one loaded thread was not observed")
		report.ErrorClass = "thread_not_identified"
		return report
	}
	// A freshly created TUI thread has no rollout until its first turn is
	// persisted, so the subscription is retried for a bounded time.
	var resumeErr error
	for attempt := 0; attempt < 60; attempt++ {
		if _, resumeErr = call("thread/resume", map[string]any{"threadId": threadID, "excludeTurns": true}); resumeErr == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if resumeErr != nil {
		screen, _ := tmux.capture(ctx)
		step("bind_thread", "fail", fmt.Sprintf("resume: %s; first turn not persisted; input_still_in_composer=%t", protocolError(resumeErr), composerContains(screen, tokenA)))
		report.ErrorClass = "thread_subscribe_failed"
		return report
	}
	// The TUI turn may have started before the subscription; poll history.
	var turnA liveTurn
	deadline := time.Now().Add(options.StepTimeout)
	for time.Now().Before(deadline) {
		if turns, err := turnsList(threadID); err == nil {
			for _, turn := range turns {
				if strings.Contains(turn.userText(), tokenA) && turn.Status != "inProgress" {
					turnA = turn
				}
			}
		}
		if turnA.ID != "" {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if turnA.ID == "" || !strings.Contains(turnA.lastAgentText(), tokenA) {
		step("bind_thread", "fail", "TUI turn and reply not found on the loaded thread")
		report.ErrorClass = "tui_turn_not_observed"
		return report
	}
	report.ThreadBound = true
	step("bind_thread", "pass", "observer saw the TUI's own turn and reply on thread "+threadID)
	waitIdle := func() {
		idleCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, _ = tmux.waitScreen(idleCtx, func(screen string) bool { return !strings.Contains(screen, "esc to interrupt") })
	}
	waitIdle()

	// Step B: the user leaves an unsent draft; the observer queues a message on
	// the idle thread. The draft must survive and must not be merged.
	draftToken := probeToken("WMUX_DRAFT")
	draft := "사용자 작성 중 " + draftToken + " 이 문장을 그대로 따라 쓰지 말고 OK만 답해"
	if err := tmux.pasteText(ctx, draft); err != nil {
		report.ErrorClass = "tui_input_failed"
		return report
	}
	draftCtx, cancelDraft := context.WithTimeout(ctx, 5*time.Second)
	_, err = tmux.waitScreen(draftCtx, func(screen string) bool { return composerContains(screen, draftToken) })
	cancelDraft()
	if err != nil {
		step("draft_typed", "fail", "draft not visible in composer")
		report.ErrorClass = "draft_not_visible"
		return report
	}
	step("draft_typed", "pass", "")
	tokenB := probeToken("WMUX_QUEUE_B")
	clientIDB := randomID()
	before = events.mark()
	raw, err := call("thread/queue/add", map[string]any{"threadId": threadID, "clientUserMessageId": clientIDB,
		"input": []map[string]any{{"type": "text", "text": "Reply with exactly " + tokenB + " and nothing else."}}})
	if err != nil {
		step("queue_add_idle", "fail", protocolError(err))
		report.ErrorClass = "queue_add_failed"
		return report
	}
	var added struct {
		QueuedSubmission struct {
			ID string `json:"id"`
		} `json:"queuedSubmission"`
	}
	_ = json.Unmarshal(raw, &added)
	step("queue_add_idle", "pass", "queued submission accepted")
	report.ModelCalls++
	autoCtx, cancelAuto := context.WithTimeout(ctx, 15*time.Second)
	_, err = events.waitFor(autoCtx, before, turnEvent("turn/started", threadID))
	cancelAuto()
	if err == nil {
		report.QueueIdleStarted = "auto"
	} else {
		if _, err := call("thread/queue/start", map[string]any{"threadId": threadID, "queuedSubmissionId": added.QueuedSubmission.ID}); err != nil {
			report.QueueIdleStarted = "no"
			step("queue_start_idle", "fail", protocolError(err))
			report.ErrorClass = "queue_start_failed"
			return report
		}
		report.QueueIdleStarted = "after_queue_start"
	}
	_, completedB, err := waitTurn(threadID, before)
	if err != nil {
		step("queue_turn_idle", "fail", "queued turn did not start and complete")
		report.ErrorClass = "queued_turn_not_completed"
		return report
	}
	turnB, ok := findTurn(threadID, eventTurnID(completedB))
	switch {
	case !ok:
		step("queue_turn_idle", "fail", "completed turn not readable")
	case strings.Contains(turnB.userText(), draftToken):
		step("queue_turn_idle", "fail", "user draft was merged into the queued message")
	case !strings.Contains(turnB.lastAgentText(), tokenB):
		step("queue_turn_idle", "fail", "turn status "+turnB.Status+"; reply token missing")
	default:
		report.ReplyBound = true
		for _, id := range turnB.userClientIDs() {
			report.QueueClientIDBound = report.QueueClientIDBound || id == clientIDB
		}
		step("queue_turn_idle", "pass", fmt.Sprintf("status=%s started=%s clientId_bound=%t", turnB.Status, report.QueueIdleStarted, report.QueueClientIDBound))
	}
	waitIdle()
	screen, _ = tmux.capture(ctx)
	report.DraftPreserved = composerContains(screen, draftToken)
	if report.DraftPreserved {
		step("draft_preserved", "pass", "draft still in composer after queued turn")
	} else {
		step("draft_preserved", "fail", "draft no longer visible in composer")
	}

	// Step C: the user submits the preserved draft; it must arrive as its own turn.
	before = events.mark()
	_ = tmux.key(ctx, "Enter")
	report.ModelCalls++
	_, completedC, err := waitTurn(threadID, before)
	if err == nil {
		if turnC, ok := findTurn(threadID, eventTurnID(completedC)); ok {
			report.DraftSubmittedIntact = strings.TrimSpace(turnC.userText()) == draft
		}
	}
	if report.DraftSubmittedIntact {
		step("draft_submitted", "pass", "draft arrived unchanged as a separate turn")
	} else {
		step("draft_submitted", "fail", "draft turn missing or changed")
	}
	waitIdle()

	// Step D: queue while the TUI's own turn is still running.
	tokenD1, tokenD2 := probeToken("WMUX_D1"), probeToken("WMUX_D2")
	before = events.mark()
	if err := pasteAndSubmit("Write the numbers from 1 to 150 separated by spaces, then on a new line write "+tokenD1+".", tokenD1); err != nil {
		step("tui_input_active", "fail", err.Error())
		report.ErrorClass = err.Error()
		return report
	}
	report.ModelCalls++
	activeCtx, cancelActive := context.WithTimeout(ctx, options.StepTimeout)
	startedD1, err := events.waitFor(activeCtx, before, turnEvent("turn/started", threadID))
	cancelActive()
	report.QueueWhileActive = "not_run"
	if err == nil {
		clientIDD := randomID()
		if _, err := call("thread/queue/add", map[string]any{"threadId": threadID, "clientUserMessageId": clientIDD,
			"input": []map[string]any{{"type": "text", "text": "Reply with exactly " + tokenD2 + " and nothing else."}}}); err == nil {
			report.ModelCalls++
			// Expect: D1 completes, then a new turn for D2 starts and completes.
			orderCtx, cancelOrder := context.WithTimeout(ctx, 2*options.StepTimeout)
			d1ID := eventTurnID(startedD1)
			_, errD1 := events.waitFor(orderCtx, before, func(event Notification) bool {
				return turnEvent("turn/completed", threadID)(event) && eventTurnID(event) == d1ID
			})
			var startedD2 Notification
			if errD1 == nil {
				afterD1 := before
				for index, event := range events.since(before) {
					if turnEvent("turn/completed", threadID)(event) && eventTurnID(event) == d1ID {
						afterD1 = before + index + 1
					}
				}
				startedD2, errD1 = events.waitFor(orderCtx, afterD1, turnEvent("turn/started", threadID))
				if errD1 != nil {
					if _, err := call("thread/queue/start", map[string]any{"threadId": threadID}); err == nil {
						startedD2, errD1 = events.waitFor(orderCtx, afterD1, turnEvent("turn/started", threadID))
					}
				}
			}
			cancelOrder()
			if errD1 == nil {
				d2ID := eventTurnID(startedD2)
				completeCtx, cancelComplete := context.WithTimeout(ctx, options.StepTimeout)
				_, errD2 := events.waitFor(completeCtx, before, func(event Notification) bool {
					return turnEvent("turn/completed", threadID)(event) && eventTurnID(event) == d2ID
				})
				cancelComplete()
				turnD1, ok1 := findTurn(threadID, d1ID)
				turnD2, ok2 := findTurn(threadID, d2ID)
				if errD2 == nil && ok1 && ok2 && turnD1.Status == "completed" &&
					strings.Contains(turnD1.lastAgentText(), tokenD1) && strings.Contains(turnD2.lastAgentText(), tokenD2) &&
					!strings.Contains(turnD1.userText(), tokenD2) {
					report.QueueWhileActive = "ordered"
					step("queue_while_active", "pass", "TUI turn finished uninterrupted, queued turn ran next")
				} else {
					report.QueueWhileActive = "interleaved"
					step("queue_while_active", "fail", fmt.Sprintf("d1=%s ok=%t/%t", turnD1.Status, ok1, ok2))
				}
			} else {
				step("queue_while_active", "fail", "queued turn did not follow the active turn")
			}
		} else {
			step("queue_while_active", "fail", "queue add: "+protocolError(err))
		}
	} else {
		step("queue_while_active", "fail", "TUI turn did not start")
	}

	for _, event := range events.since(0) {
		if strings.HasPrefix(event.Method, "wmux/serverRequestDeclined:") {
			report.ServerRequests++
		}
	}
	if options.Archive {
		waitIdle()
		if _, err := call("thread/archive", map[string]any{"threadId": threadID}); err == nil {
			report.ThreadArchived = true
		}
	}
	allPass := true
	for _, s := range report.Steps {
		allPass = allPass && s.Result == "pass"
	}
	if allPass {
		report.Status = "queue_delivery_verified"
		report.AutomaticDelivery = "candidate"
	} else {
		report.Status = "partial"
	}
	return report
}

func waitPath(ctx context.Context, path string, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}
