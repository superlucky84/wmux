package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/superlucky84/wmux/internal/providers/lines"
)

// AppDataDir returns the Antigravity CLI app data directory ($ANTIGRAVITY_APP_DATA_DIR or ~/.gemini/antigravity-cli).
func AppDataDir() string {
	if dir := strings.TrimSpace(os.Getenv("ANTIGRAVITY_APP_DATA_DIR")); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "antigravity-cli")
}

// TranscriptPath returns the transcript.jsonl path of a conversation when it exists on disk.
func TranscriptPath(appDataDir, cid string) (string, error) {
	if !idPattern.MatchString(cid) {
		return "", fmt.Errorf("%w: %q", ErrIdentity, cid)
	}
	if appDataDir == "" {
		appDataDir = AppDataDir()
	}
	path := filepath.Join(appDataDir, "brain", cid, ".system_generated", "logs", "transcript.jsonl")
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("transcript path is a directory: %s", path)
	}
	return path, nil
}

// FullTranscriptPath returns the companion transcript_full.jsonl path next to transcript.jsonl.
func FullTranscriptPath(transcriptPath string) string {
	return filepath.Join(filepath.Dir(transcriptPath), "transcript_full.jsonl")
}

// Record is one parsed step from Antigravity's transcript.jsonl.
type Record struct {
	Offset           int64
	StepIndex        int
	Source           string
	Type             string
	Status           string
	Content          string
	HasToolCalls     bool
	ToolNames        []string
	ReceiveTool      bool
	AskQuestion      bool
	TruncatedContent bool
}

// IsFinalReply reports whether this record is a completed assistant response with user-visible text.
func (r Record) IsFinalReply() bool {
	return r.Type == "PLANNER_RESPONSE" && !r.HasToolCalls && strings.TrimSpace(r.Content) != "" && (r.Status == "" || r.Status == "DONE")
}

type rawStep struct {
	StepIndex       int             `json:"step_index"`
	Source          string          `json:"source"`
	Type            string          `json:"type"`
	Status          string          `json:"status"`
	Content         string          `json:"content"`
	TruncatedFields []string        `json:"truncated_fields"`
	ToolCalls       []rawToolCall   `json:"tool_calls"`
}

type rawToolCall struct {
	Name string                     `json:"name"`
	Args map[string]json.RawMessage `json:"args"`
}

// ParseRecord parses one line of Antigravity's transcript.jsonl.
func ParseRecord(offset int64, data []byte) Record {
	rec := Record{Offset: offset}
	var s rawStep
	if json.Unmarshal(data, &s) != nil {
		return rec
	}
	rec.StepIndex = s.StepIndex
	rec.Source = s.Source
	rec.Type = s.Type
	rec.Status = s.Status
	rec.Content = s.Content
	for _, f := range s.TruncatedFields {
		if f == "content" {
			rec.TruncatedContent = true
			break
		}
	}
	if len(s.ToolCalls) > 0 {
		rec.HasToolCalls = true
		rec.ToolNames = make([]string, 0, len(s.ToolCalls))
		for _, tc := range s.ToolCalls {
			rec.ToolNames = append(rec.ToolNames, tc.Name)
			if tc.Name == "ask_question" {
				rec.AskQuestion = true
			}
			if tc.Name == "run_command" && isReceiveCommand(tc.Args["CommandLine"]) {
				rec.ReceiveTool = true
			}
		}
	}
	return rec
}

func isReceiveCommand(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		s = string(raw)
	}
	// Antigravity transcript args sometimes double-quote string values (e.g. "\"wmux receive\"").
	s = strings.TrimSpace(strings.Trim(s, `"`))
	fields := strings.Fields(s)
	for i := 0; i+1 < len(fields); i++ {
		bin := filepath.Base(strings.Trim(fields[i], `"'`))
		if bin == "wmux" && strings.Trim(fields[i+1], `"'`) == "receive" {
			return true
		}
	}
	return false
}

// ReadFrom streams complete lines from offset and returns parsed records and the new byte offset.
func ReadFrom(path string, offset int64) ([]Record, int64, error) {
	read, end, err := lines.Read(path, offset)
	if err != nil {
		return nil, offset, err
	}
	recs := make([]Record, 0, len(read))
	for _, l := range read {
		if l.Skipped {
			continue
		}
		rec := ParseRecord(l.Offset, l.Data)
		if rec.Type != "" {
			recs = append(recs, rec)
		}
	}
	return recs, end, nil
}

// End returns the byte offset after the last complete line in path.
func End(path string) (int64, error) {
	return lines.End(path)
}

// FullContent looks up the untruncated content for stepIndex in transcript_full.jsonl, falling back to fallback.
func FullContent(transcriptPath string, stepIndex int, fallback string) string {
	fullPath := FullTranscriptPath(transcriptPath)
	read, _, err := lines.Read(fullPath, 0)
	if err != nil {
		return fallback
	}
	for i := len(read) - 1; i >= 0; i-- {
		if read[i].Skipped {
			continue
		}
		var s struct {
			StepIndex int    `json:"step_index"`
			Content   string `json:"content"`
		}
		if json.Unmarshal(read[i].Data, &s) == nil && s.StepIndex == stepIndex && strings.TrimSpace(s.Content) != "" {
			return s.Content
		}
	}
	return fallback
}

// State summarizes the current activity inferred from replaying a transcript.
type State struct {
	Seen          bool
	Working       bool
	WaitingInput  bool
	ReceiveWait   bool
	LastStep      int
	LastUser      string
	LastReply     string
	LastReplyStep int
	LastReplyTrun bool
}

// ExtractUserRequest returns the visible user text inside `<USER_REQUEST>...</USER_REQUEST>` if wrapped,
// stripping XML wrapper tags and metadata blocks even when the transcript truncated the closing tag.
func ExtractUserRequest(content string) string {
	const openTag, closeTag = "<USER_REQUEST>", "</USER_REQUEST>"
	s := content
	if start := strings.Index(s, openTag); start >= 0 {
		s = s[start+len(openTag):]
		if end := strings.Index(s, closeTag); end >= 0 {
			s = s[:end]
		}
	}
	for _, cutTag := range []string{"<ADDITIONAL_METADATA>", "<SYSTEM_MESSAGE>", "<USER_SETTINGS_CHANGE>", "<truncated "} {
		if idx := strings.Index(s, cutTag); idx >= 0 {
			s = s[:idx]
		}
	}
	var kept []string
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || (strings.HasPrefix(trimmed, "<") && strings.HasSuffix(trimmed, ">")) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// Apply advances State with one parsed Record.
func (s *State) Apply(r Record) {
	if r.Type == "" {
		return
	}
	s.Seen = true
	s.LastStep = r.StepIndex
	switch {
	case r.Type == "USER_INPUT":
		s.Working, s.WaitingInput, s.ReceiveWait = true, false, false
		if text := ExtractUserRequest(r.Content); text != "" {
			s.LastUser = text
		}
	case r.IsFinalReply():
		s.Working, s.WaitingInput, s.ReceiveWait = false, false, false
		s.LastReply = r.Content
		s.LastReplyStep = r.StepIndex
		s.LastReplyTrun = r.TruncatedContent
	case r.Type == "PLANNER_RESPONSE" && r.HasToolCalls:
		s.Working = true
		s.WaitingInput = r.AskQuestion
		s.ReceiveWait = r.ReceiveTool && !r.AskQuestion
	case r.Type == "GENERIC":
		s.Working, s.WaitingInput, s.ReceiveWait = true, false, false
	}
}

// Marks returns short alphanumeric fingerprints of the latest assistant reply and latest user request
// so an Antigravity tmux pane's visible text can be uniquely matched to its transcript.jsonl without
// relying on `wmux receive`.
func (s State) Marks() []string {
	replyMarks := textMarks(s.LastReply)
	userMarks := textMarks(s.LastUser)
	return append(replyMarks, userMarks...)
}

func textMarks(text string) []string {
	var marks []string
	lines := strings.Split(text, "\n")
	used := 0
	for i := len(lines) - 1; i >= 0 && used < 4; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "<") && strings.HasSuffix(trimmed, ">") {
			continue
		}
		mark := []rune(alnum(trimmed))
		minLen := 6
		if hasNonASCII(mark) {
			minLen = 4
		}
		if len(mark) < minLen {
			continue
		}
		if len(mark) > 24 {
			mark = mark[len(mark)-24:]
		}
		marks = append(marks, string(mark))
		used++
	}
	return marks
}

func matchScore(screenAlnum string, st State) int {
	scoreOf := func(marks []string) int {
		seen := map[string]bool{}
		total := 0
		for _, m := range marks {
			if m == "" || seen[m] {
				continue
			}
			if strings.Contains(screenAlnum, m) {
				seen[m] = true
				total += len([]rune(m))
			}
		}
		return total
	}
	rScore := scoreOf(textMarks(st.LastReply))
	uScore := scoreOf(textMarks(st.LastUser))
	score := rScore + uScore
	if rScore > 0 && uScore > 0 {
		score += 20 // strong bonus when both user prompt and assistant reply appear on screen
	}
	return score
}

// Shows reports whether screen contains any of the conversation marks (compared as letters and digits only).
func Shows(screen string, marks []string) bool {
	if len(marks) == 0 {
		return false
	}
	text := alnum(screen)
	for _, m := range marks {
		if m != "" && strings.Contains(text, m) {
			return true
		}
	}
	return false
}

func alnum(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func hasNonASCII(rs []rune) bool {
	for _, r := range rs {
		if r > 127 {
			return true
		}
	}
	return false
}

// MatchScreenConversation uniquely matches a running Antigravity pane's visible screen text against
// recently modified local transcripts under appDataDir/brain/<cid>/.system_generated/logs/transcript.jsonl.
// Returns ("", false) whenever zero or more than one conversation matches.
func MatchScreenConversation(appDataDir, screen string, exclude map[string]bool) (string, bool) {
	if strings.TrimSpace(screen) == "" {
		return "", false
	}
	if appDataDir == "" {
		appDataDir = AppDataDir()
	}
	paths, err := filepath.Glob(filepath.Join(appDataDir, "brain", "*", ".system_generated", "logs", "transcript.jsonl"))
	if err != nil || len(paths) == 0 {
		return "", false
	}
	type candidate struct {
		path    string
		cid     string
		modTime time.Time
	}
	cutoff := time.Now().Add(-14 * 24 * time.Hour)
	var list []candidate
	for _, p := range paths {
		// .../brain/<cid>/.system_generated/logs/transcript.jsonl
		cid := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(p))))
		if !idPattern.MatchString(cid) || exclude[cid] {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Size() == 0 || info.ModTime().Before(cutoff) {
			continue
		}
		list = append(list, candidate{path: p, cid: cid, modTime: info.ModTime()})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].modTime.After(list[j].modTime) })
	if len(list) > 60 {
		list = list[:60]
	}
	screenAlnum := alnum(screen)
	if screenAlnum == "" {
		return "", false
	}
	bestCID := ""
	bestScore := 0
	tied := false
	for _, c := range list {
		st, _, err := CurrentState(c.path)
		if err != nil {
			continue
		}
		score := matchScore(screenAlnum, st)
		if score == 0 {
			continue
		}
		switch {
		case score > bestScore:
			bestCID, bestScore, tied = c.cid, score, false
		case score == bestScore:
			tied = true
		}
	}
	if bestScore == 0 || tied {
		return "", false
	}
	return bestCID, true
}

// CurrentState replays transcript.jsonl to derive the current activity and final offset.
func CurrentState(path string) (State, int64, error) {
	recs, end, err := ReadFrom(path, 0)
	if err != nil {
		return State{}, 0, err
	}
	var st State
	for _, r := range recs {
		st.Apply(r)
	}
	return st, end, nil
}

// LiveEndpoint holds the in-memory connection details for Antigravity's local ConversationService.
// Tokens are never persisted to disk.
type LiveEndpoint struct {
	Address   string
	CSRFToken string
}

// Valid reports whether the endpoint has a loopback address and a CSRF token.
func (e LiveEndpoint) Valid() bool {
	if strings.TrimSpace(e.Address) == "" || strings.TrimSpace(e.CSRFToken) == "" {
		return false
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(e.Address))
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

var liveHTTPClient = &http.Client{Timeout: 1200 * time.Millisecond}

// QueryRunState calls Antigravity's documented local ConversationService/GetConversation API
// and returns state.runState (e.g. "RUN_STATE_IDLE", "RUN_STATE_RUNNING", "RUN_STATE_CANCELLING").
func QueryRunState(ctx context.Context, ep LiveEndpoint, cid string) (string, error) {
	if !ep.Valid() {
		return "", errors.New("invalid local conversation endpoint")
	}
	if !idPattern.MatchString(cid) {
		return "", fmt.Errorf("%w: %q", ErrIdentity, cid)
	}
	body, _ := json.Marshal(map[string]string{"conversationId": cid})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://"+strings.TrimSpace(ep.Address)+"/product.v1.ConversationService/GetConversation",
		bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("x-antigravity-csrf-token", ep.CSRFToken)
	resp, err := liveHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ConversationService HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return "", err
	}
	var parsed struct {
		State struct {
			RunState string `json:"runState"`
		} `json:"state"`
		Conversation struct {
			State struct {
				RunState string `json:"runState"`
			} `json:"state"`
		} `json:"conversation"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", err
	}
	if parsed.State.RunState != "" {
		return parsed.State.RunState, nil
	}
	return parsed.Conversation.State.RunState, nil
}
