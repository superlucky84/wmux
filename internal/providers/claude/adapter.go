package claude

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/lines"
)

// Adapter delivers to an idle Claude Code session as a peer message on its messaging socket and confirms the
// receipt from the session's own transcript (verified with 2.1.326, see docs/evidence/phase2/claude-live-peer-current.json).
type Adapter struct {
	Root string // Claude config directory
	// ReceiptWait bounds how long Submit looks for the transcript record after writing.
	ReceiptWait time.Duration
	Binary      string // claude executable for the login check (default "claude")
	UsageFile   string // the last limits reported by `wmux claude-statusline`

	loginM sync.Mutex
	login  *providers.LoginCache
}

// New returns an adapter for the default Claude config directory.
func New() *Adapter { return &Adapter{Root: Root(), ReceiptWait: 15 * time.Second} }

// MessageID derives the peer msg_id of an attempt, so a restart can look for the same receipt.
func MessageID(attemptID string) string {
	sum := sha1.Sum([]byte("wmux-claude-attempt:" + attemptID))
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

// Capabilities implements providers.Described.
func (a *Adapter) Capabilities() map[providers.Capability]providers.Support {
	evidence := "docs/evidence/phase2/claude-live-peer-current.json"
	return map[providers.Capability]providers.Support{
		providers.CapBind:    {Level: providers.Verified, Version: "2.1.326", VerifiedOn: "2026-11-28", Reason: "PID registry; `!` commands run below the CLI with TMUX_PANE"},
		providers.CapObserve: {Level: providers.Limited, Version: "2.1.326", VerifiedOn: "2026-11-28", Reason: "registry status idle/shell/busy/waiting and transcript records; other statuses not checked"},
		providers.CapSubmit: {Level: providers.Limited, Version: "2.1.326", VerifiedOn: "2026-11-28",
			Reason: "peer message at idle becomes its own turn with origin.msg_id, draft preserved (" + evidence + "); never sent during a question or permission prompt"},
		providers.CapReceiptLookup: {Level: providers.Verified, Version: "2.1.326", VerifiedOn: "2026-11-28", Reason: "transcript origin.msg_id"},
		providers.CapMainPlan: {Level: providers.Verified, Version: "2.1.326", VerifiedOn: "2026-11-28",
			Reason: "--print --restricted --tools \"\" --json-schema; plan returned, 0 tool uses (also for a hostile request)"},
		providers.CapInterrupt: {Level: providers.Unsupported, Version: "2.1.326", VerifiedOn: "2026-11-28",
			Reason: "the peer protocol has no interrupt and keys are not sent to a live TUI; interrupt it in the CLI (Esc)"},
		providers.CapResume: {Level: providers.Limited, Version: "2.1.326", VerifiedOn: "2026-11-28",
			Reason: "`claude --resume <session>` in a new pane; bound when the registry shows the same session ID"},
		providers.CapRestart: {Level: providers.Limited, Version: "2.1.326", VerifiedOn: "2026-11-28",
			Reason: "at idle, with confirmation: SIGTERM to the verified CLI, then resume"},
	}
}

type entry struct {
	PID                 int    `json:"pid"`
	SessionID           string `json:"sessionId"`
	Status              string `json:"status"`
	StatusUpdatedAt     int64  `json:"statusUpdatedAt"`
	PeerProtocol        int    `json:"peerProtocol"`
	MessagingSocketPath string `json:"messagingSocketPath"`
}

// registryFor finds the registry entry of a session ID among running sessions.
func (a *Adapter) registryFor(sessionID string) (entry, error) {
	files, err := filepath.Glob(filepath.Join(a.Root, "sessions", "*.json"))
	if err != nil {
		return entry{}, err
	}
	for _, path := range files {
		data, err := readPrivate(path, 64*1024)
		if err != nil {
			continue
		}
		var e entry
		if json.Unmarshal(data, &e) == nil && e.SessionID == sessionID && filepath.Base(path) == strconv.Itoa(e.PID)+".json" {
			return e, nil
		}
	}
	return entry{}, fmt.Errorf("%w: no running registry entry for session %s", ErrIdentity, sessionID)
}

func readPrivate(path string, limit int64) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || !ok || int(stat.Uid) != os.Getuid() || info.Size() > limit {
		return nil, errors.New("not a small private file")
	}
	return io.ReadAll(io.LimitReader(file, limit+1))
}

// promptOpen reports whether the registry status means the turn is over and the prompt is open: "idle", or "shell"
// when the turn ended while a background shell it started still runs (2.1.345+; live check
// docs/evidence/phase2/claude-shell-status-current.json).
func promptOpen(status string) bool { return status == "idle" || status == "shell" }

// Ready implements providers.ReadyChecker: only an idle session takes a peer message. During a question or a
// permission prompt Claude folds a peer message into the current turn (Phase 0), so those states always wait.
func (a *Adapter) Ready(ctx context.Context, t providers.Target) (bool, string, error) {
	if t.NativeID == "" {
		return false, "session unknown", nil
	}
	if login, detail := a.Login(ctx); login != providers.LoggedIn {
		return false, detail, nil
	}
	e, err := a.registryFor(t.NativeID)
	if err != nil {
		return false, err.Error(), nil
	}
	if !promptOpen(e.Status) {
		return false, "session is " + e.Status, nil
	}
	return true, "", nil
}

// ReadyWhileBusy implements providers.BusyReadyChecker: a peer message with priority "next" written while the session
// is busy waits for the running turn to end and becomes its own next turn with origin.msg_id (Phase 0 evidence
// claude-peer-extended-home.json; 2026-12-14 live check on 2.1.332). Questions and permission prompts still wait.
func (a *Adapter) ReadyWhileBusy(ctx context.Context, t providers.Target) (bool, string, error) {
	if t.NativeID == "" {
		return false, "session unknown", nil
	}
	if login, detail := a.Login(ctx); login != providers.LoggedIn {
		return false, detail, nil
	}
	e, err := a.registryFor(t.NativeID)
	if err != nil {
		return false, err.Error(), nil
	}
	if !promptOpen(e.Status) && e.Status != "busy" {
		return false, "session is " + e.Status, nil
	}
	return true, "", nil
}

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// FormatPeerMessage wraps a wmux instruction for Claude Code's peer messaging socket so the receiving Claude
// session does not mistake a wmux tower instruction for an anonymous Claude-to-Claude peer message and attempt
// to reply via Claude's built-in peer messaging tools (DESIGN 11.4, DC-50).
func FormatPeerMessage(r providers.SubmitRequest) string {
	m := r.Meta
	tower := "wmux 관제탑"
	if m.TowerName != "" {
		tower = fmt.Sprintf("wmux 관제탑 %q", m.TowerName)
	}
	to := ""
	if m.TargetAlias != "" {
		to = " → " + m.TargetAlias
	}
	if m.Origin == "autonomous" {
		if strings.HasPrefix(r.Payload, "[wmux") {
			return "※ 다른 Claude의 내장 피어 도구(SendMessage 등)가 아니라 wmux 관제탑 메시지입니다. 아래 안내대로 셸에서 `wmux tell`로 회신하세요.\n\n" + r.Payload
		}
		sender := m.SenderAlias
		if sender == "" {
			sender = "다른 세션"
		}
		return fmt.Sprintf("[%s · 세션 %s%s]\n※ 다른 Claude의 내장 피어 도구(SendMessage 등)가 아니라 wmux 관제탑을 통해 %s 세션이 보낸 메시지입니다.\n※ %s에게 답장하려면 셸에서 `wmux tell %s \"내용\"`을 실행하세요 (동료: `wmux peers`, 수신함: `wmux inbox`).\n\n%s",
			tower, sender, to, sender, sender, sender, r.Payload)
	}
	var header string
	switch {
	case m.Origin == "user_relay":
		src := m.SourceAlias
		if src == "" {
			src = "다른 세션"
		}
		header = fmt.Sprintf("[%s · 사용자가 %s의 답변을 중계%s]", tower, src, to)
	case m.Origin == "user_rule" || (m.Origin == "main_plan" && m.Condition != "" && m.Condition != "immediate"):
		cond := "예약"
		switch m.Condition {
		case "after_response":
			cond = "응답 후"
		case "after_task_completion":
			cond = "완료 후"
		}
		if m.SourceAlias != "" {
			header = fmt.Sprintf("[%s · 사용자 예약 지시(%s %s)%s]", tower, m.SourceAlias, cond, to)
		} else {
			header = fmt.Sprintf("[%s · 사용자 예약 지시(%s)%s]", tower, cond, to)
		}
	default:
		header = fmt.Sprintf("[%s · 사용자 직접 지시%s]", tower, to)
	}
	note := "※ 다른 Claude 세션이 보낸 피어 메시지가 아닙니다. 사용자가 wmux 관제탑에서 직접 보낸 지시입니다.\n" +
		"※ Claude 내장 피어 도구(SendMessage 등)로 답장하거나 다른 세션을 찾지 말고, 이 대화에서 평소처럼 바로 답변하세요. 답변은 wmux 관제탑에 자동 표시됩니다."
	if m.SharingEnabled {
		note += "\n※ 이 관제탑은 공유 ON 상태입니다. 다른 세션 확인은 셸에서 `wmux peers`, 메시지 전송은 `wmux tell 별칭 \"내용\"`을 사용하세요."
	}
	return header + "\n" + note + "\n\n" + r.Payload
}

// Submit writes the peer frame and waits for the transcript record that carries the attempt's msg_id.
func (a *Adapter) Submit(ctx context.Context, r providers.SubmitRequest) (providers.SubmitResult, error) {
	if r.Target.NativeID == "" {
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: "session unknown"}, nil
	}
	e, err := a.registryFor(r.Target.NativeID)
	if err != nil {
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: err.Error()}, nil
	}
	if (!promptOpen(e.Status) && !(r.WhileBusy && e.Status == "busy")) || e.PeerProtocol != 1 {
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: "session not idle before the write"}, nil
	}
	digest := sha256.Sum256([]byte(e.MessagingSocketPath))
	keyData, err := readPrivate(filepath.Join(a.Root, "sessions", strconv.Itoa(e.PID)+"."+hex.EncodeToString(digest[:])+".key"), 4096)
	if err != nil {
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: "messaging key not readable"}, nil
	}
	var key struct {
		PeerToken string `json:"peerToken"`
	}
	if json.Unmarshal(keyData, &key) != nil || !tokenPattern.MatchString(key.PeerToken) {
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: "messaging key not valid"}, nil
	}
	id := MessageID(r.AttemptID)
	frame := map[string]any{"type": "user", "message": map[string]string{"role": "user", "content": FormatPeerMessage(r)}, "priority": "next",
		"from": "wmux", "msgV": 1, "msg_id": id, "session_id": r.Target.NativeID}
	auth, _ := json.Marshal(map[string]string{"type": "auth", "token": key.PeerToken})
	body, _ := json.Marshal(frame)
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", e.MessagingSocketPath)
	if err != nil {
		return providers.SubmitResult{Outcome: providers.NotSent, Reason: "messaging socket refused the connection"}, nil
	}
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, writeErr := conn.Write(append(append(auth, '\n'), append(body, '\n')...))
	if unix, ok := conn.(*net.UnixConn); ok {
		unix.CloseWrite()
	}
	io.Copy(io.Discard, conn)
	conn.Close()
	if writeErr != nil {
		return providers.SubmitResult{}, writeErr // bytes may have left: unknown
	}
	held := r.WhileBusy && e.Status == "busy"
	wait := a.ReceiptWait
	if held {
		// A busy session records the message only when the current turn ends; the observer settles it then by msg_id.
		wait = min(wait, 3*time.Second)
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if receipt, found, _ := a.findReceipt(r.Target.NativeID, id); found {
			return providers.SubmitResult{Outcome: providers.Accepted, ReceiptID: "claude-transcript:" + receipt}, nil
		}
		select {
		case <-ctx.Done():
			return providers.SubmitResult{Outcome: providers.OutcomeUnknown, Reason: "written; receipt not seen before the deadline"}, nil
		case <-time.After(200 * time.Millisecond):
		}
	}
	if held {
		return providers.SubmitResult{Outcome: providers.OutcomeUnknown, Reason: providers.HeldReason}, nil
	}
	return providers.SubmitResult{Outcome: providers.OutcomeUnknown, Reason: "written; receipt not seen in the transcript"}, nil
}

// LookupReceipt implements providers.ReceiptLookup.
func (a *Adapter) LookupReceipt(ctx context.Context, r providers.SubmitRequest) (string, bool, error) {
	if r.Target.NativeID == "" {
		return "", false, nil
	}
	receipt, found, err := a.findReceipt(r.Target.NativeID, MessageID(r.AttemptID))
	if found {
		receipt = "claude-transcript:" + receipt
	}
	return receipt, found, err
}

func (a *Adapter) findReceipt(sessionID, messageID string) (string, bool, error) {
	records, _, err := a.Records(sessionID, 0)
	if err != nil {
		return "", false, err
	}
	for _, rec := range records {
		if rec.Type == "user" && rec.PeerMessageID == messageID {
			return rec.UUID, true, nil
		}
	}
	return "", false, nil
}

// Record is the part of a transcript line wmux uses.
type Record struct {
	Offset        int64    `json:"offset"`
	Type          string   `json:"type"`
	UUID          string   `json:"uuid"`
	ParentUUID    string   `json:"parent_uuid,omitempty"`
	MessageID     string   `json:"message_id,omitempty"`
	PeerMessageID string   `json:"peer_message_id,omitempty"` // origin.msg_id of a peer message
	StopReason    string   `json:"stop_reason,omitempty"`
	Text          string   `json:"text,omitempty"` // assistant text, for the reply snapshot
	ToolNames     []string `json:"tool_names,omitempty"`
	Prompt        bool     `json:"prompt,omitempty"`
}

// TranscriptPath finds the transcript of a session.
func (a *Adapter) TranscriptPath(sessionID string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(a.Root, "projects", "*", sessionID+".jsonl"))
	if err != nil {
		return "", err
	}
	if len(matches) != 1 {
		return "", fmt.Errorf("transcript of %s: %d files", sessionID, len(matches))
	}
	return matches[0], nil
}

// Records reads complete transcript lines from offset. A transcript shorter than offset is lines.ErrRewound.
func (a *Adapter) Records(sessionID string, offset int64) ([]Record, int64, error) {
	path, err := a.TranscriptPath(sessionID)
	if err != nil {
		return nil, offset, err
	}
	read, end, err := lines.Read(path, offset)
	if err != nil {
		return nil, offset, err
	}
	var out []Record
	for _, l := range read {
		if rec, ok := parseRecord(l.Offset, l.Data); ok && !l.Skipped {
			out = append(out, rec)
		}
	}
	return out, end, nil
}

// End is the offset after the transcript's last complete line (where a new observer starts).
func (a *Adapter) End(sessionID string) (int64, error) {
	path, err := a.TranscriptPath(sessionID)
	if err != nil {
		return 0, err
	}
	return lines.End(path)
}

func parseRecord(offset int64, line []byte) (Record, bool) {
	var raw struct {
		Type                      string          `json:"type"`
		UUID                      string          `json:"uuid"`
		ParentUUID                string          `json:"parentUuid"`
		IsMeta                    bool            `json:"isMeta"`
		IsCompactSummary          bool            `json:"isCompactSummary"`
		IsVisibleInTranscriptOnly bool            `json:"isVisibleInTranscriptOnly"`
		PromptSource              json.RawMessage `json:"promptSource"`
		Origin                    *struct {
			MsgID string `json:"msg_id"`
		} `json:"origin"`
		Message *struct {
			ID         string          `json:"id"`
			Role       string          `json:"role"`
			Content    json.RawMessage `json:"content"`
			StopReason string          `json:"stop_reason"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &raw) != nil || (raw.Type != "user" && raw.Type != "assistant") || raw.Message == nil {
		return Record{}, false
	}
	nonPrompt := raw.IsMeta || raw.IsCompactSummary || raw.IsVisibleInTranscriptOnly
	rec := Record{Offset: offset, Type: raw.Type, UUID: raw.UUID, ParentUUID: raw.ParentUUID,
		MessageID: raw.Message.ID, StopReason: raw.Message.StopReason}
	if raw.Origin != nil {
		rec.PeerMessageID = raw.Origin.MsgID
	}
	var text string
	if json.Unmarshal(raw.Message.Content, &text) == nil {
		rec.Prompt = raw.Type == "user" && !nonPrompt
	} else {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Name string `json:"name"`
		}
		json.Unmarshal(raw.Message.Content, &parts)
		for _, p := range parts {
			switch p.Type {
			case "text":
				text += p.Text
				if raw.Type == "user" && !nonPrompt {
					rec.Prompt = true
				}
			case "tool_use":
				if p.Name != "" {
					rec.ToolNames = append(rec.ToolNames, p.Name)
				}
			case "tool_result":
				rec.Prompt = false
			}
		}
	}
	// Claude logs a dismissed tool, cancelled turn, or question as untagged user text in the original turn.
	if rec.Prompt && raw.Origin == nil && len(raw.PromptSource) == 0 &&
		(text == "[Request interrupted by user for tool use]" || text == "[Request interrupted by user]") {
		rec.Prompt = false
	}
	if raw.Type == "assistant" {
		rec.Text = strings.TrimSpace(text)
	}
	return rec, true
}

// WaitingKind distinguishes a user question prompt (AskUserQuestion) from a tool permission prompt by checking the
// tail of the session transcript when the registry reports "waiting" (DESIGN 11.4).
func (a *Adapter) WaitingKind(sessionID string) string {
	path, err := a.TranscriptPath(sessionID)
	if err != nil {
		return "waiting_permission"
	}
	info, err := os.Stat(path)
	if err != nil {
		return "waiting_permission"
	}
	offset := max(int64(0), info.Size()-64*1024)
	read, _, err := lines.Read(path, offset)
	if err != nil {
		return "waiting_permission"
	}
	for i := len(read) - 1; i >= 0; i-- {
		if read[i].Skipped {
			continue
		}
		rec, ok := parseRecord(read[i].Offset, read[i].Data)
		if !ok || rec.Type != "assistant" || len(rec.ToolNames) == 0 {
			continue
		}
		for _, name := range rec.ToolNames {
			if name == "AskUserQuestion" {
				return "waiting_input"
			}
		}
		return "waiting_permission"
	}
	return "waiting_permission"
}

// Status reads the registry status of a running session ("idle", "busy", ...) and when it last changed.
func (a *Adapter) Status(sessionID string) (string, int64, error) {
	e, err := a.registryFor(sessionID)
	if err != nil {
		return "", 0, err
	}
	return e.Status, e.StatusUpdatedAt, nil
}
