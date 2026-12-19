package codex

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/superlucky84/wmux/internal/providers/lines"
)

// Home is $CODEX_HOME or ~/.codex.
func Home() string {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex")
}

// FindRollout returns the rollout file of a thread. It must be exactly one file named after the thread ID.
func FindRollout(home, threadID string) (string, error) {
	if !uuidPattern.MatchString(threadID) {
		return "", fmt.Errorf("%w: thread %q", ErrIdentity, threadID)
	}
	matches, err := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*-"+threadID+".jsonl"))
	if err != nil {
		return "", err
	}
	if len(matches) != 1 {
		return "", fmt.Errorf("rollout of thread %s: %d files", threadID, len(matches))
	}
	return matches[0], nil
}

// EventKind is the part of a rollout event wmux uses.
type EventKind string

const (
	TurnStarted   EventKind = "turn_started"
	TurnCompleted EventKind = "turn_completed"
	UserInput     EventKind = "user_input"
	Waiting       EventKind = "waiting"
	Other         EventKind = "other"
)

// Event is one normalized rollout line. Only IDs and the final answer are kept.
type Event struct {
	Offset    int64     `json:"offset"` // byte offset of the line: the source event ID
	Kind      EventKind `json:"kind"`
	TurnID    string    `json:"turn_id,omitempty"`
	Trigger   string    `json:"trigger,omitempty"`   // for turn_started: "user", "queue", ...
	ClientID  string    `json:"client_id,omitempty"` // for user_input
	Reply     string    `json:"reply,omitempty"`     // for turn_completed: last agent message
	Native    string    `json:"native,omitempty"`    // the rollout payload type
	WaitInput bool      `json:"wait_input,omitempty"`
	HasReply  bool      `json:"has_reply,omitempty"` // turn_completed with an agent message (not a shell command turn)
	Failed    string    `json:"failed,omitempty"`    // turn_completed with an error (usage limit, provider error, ...)
	// Shown is text the TUI showed for this line: a user message or shell command (ShownBy "user") or an agent
	// message (ShownBy "reply"). It is kept only in memory, to recognise the conversation on screen (DC-47).
	Shown   string `json:"-"`
	ShownBy string `json:"-"`
}

type rolloutLine struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type rolloutPayload struct {
	Type             string  `json:"type"`
	TurnID           string  `json:"turn_id"`
	LastAgentMessage *string `json:"last_agent_message"`
	Error            *struct {
		Message string `json:"message"`
	} `json:"error"`
	TurnAttribution *struct {
		TurnTrigger string `json:"turn_trigger"`
	} `json:"turn_attribution"`
	Item *struct {
		Type     string `json:"type"`
		ClientID string `json:"client_id"`
	} `json:"item"`
	Message string `json:"message"` // user_message, agent_message
	// response_item messages
	Role    string `json:"role"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
}

// ParseLine normalizes one rollout line. Unknown lines are Other and never change the session state.
func ParseLine(offset int64, line []byte) Event {
	e := Event{Offset: offset, Kind: Other}
	var l rolloutLine
	if json.Unmarshal(line, &l) != nil || (l.Type != "event_msg" && l.Type != "response_item") {
		return e
	}
	var p rolloutPayload
	if json.Unmarshal(l.Payload, &p) != nil {
		return e
	}
	if l.Type == "response_item" {
		// A `!` command is recorded as a user message wrapping the command; the TUI shows the command.
		if p.Type == "message" && p.Role == "user" {
			for _, c := range p.Content {
				if strings.HasPrefix(strings.TrimSpace(c.Text), "<user_shell_command>") {
					e.Shown, e.ShownBy = commandOf(c.Text), "user"
				}
			}
		}
		return e
	}
	e.Native, e.TurnID = p.Type, p.TurnID
	switch p.Type {
	case "user_message":
		e.Shown, e.ShownBy = p.Message, "user"
	case "agent_message":
		e.Shown, e.ShownBy = p.Message, "reply"
	}
	switch {
	case p.Type == "task_started":
		e.Kind = TurnStarted
		if p.TurnAttribution != nil {
			e.Trigger = p.TurnAttribution.TurnTrigger
		}
	case p.Type == "task_complete":
		e.Kind = TurnCompleted
		if p.Error != nil {
			e.Failed = p.Error.Message
			if e.Failed == "" {
				e.Failed = "turn failed"
			}
		} else if p.LastAgentMessage != nil {
			e.Reply, e.HasReply = *p.LastAgentMessage, true
			e.Shown, e.ShownBy = e.Reply, "reply"
		}
	case p.Type == "item_completed" && p.Item != nil && p.Item.Type == "UserMessage":
		e.Kind, e.ClientID = UserInput, p.Item.ClientID
	case strings.Contains(p.Type, "approval") || strings.Contains(p.Type, "permission"):
		e.Kind = Waiting
	case strings.Contains(p.Type, "request_user_input") || strings.Contains(p.Type, "elicitation"):
		e.Kind, e.WaitInput = Waiting, true
	}
	return e
}

// ReadFrom reads complete lines from offset and returns their events and the offset after the last complete line.
// A partial last line is left for the next read; a line too large to parse is an Other event. A file shorter than
// offset is lines.ErrRewound.
func ReadFrom(path string, offset int64) ([]Event, int64, error) {
	read, end, err := lines.Read(path, offset)
	if err != nil {
		return nil, offset, err
	}
	events := make([]Event, 0, len(read))
	for _, l := range read {
		if l.Skipped {
			events = append(events, Event{Offset: l.Offset, Kind: Other, Native: "skipped_large_line"})
			continue
		}
		events = append(events, ParseLine(l.Offset, l.Data))
	}
	return events, end, nil
}

// Cursor is the stored position of an observer: "<path>|<offset>".
func Cursor(path string, offset int64) string { return path + "|" + strconv.FormatInt(offset, 10) }

// ParseCursor reads a stored cursor.
func ParseCursor(cursor string) (string, int64, bool) {
	i := strings.LastIndex(cursor, "|")
	if i < 0 {
		return "", 0, false
	}
	offset, err := strconv.ParseInt(cursor[i+1:], 10, 64)
	return cursor[:i], offset, err == nil && offset >= 0
}

// State replays events into the session's current activity: working between a turn start and its completion,
// waiting after an approval or input request, idle after a completion.
type State struct {
	TurnID  string
	Working bool
	Waiting bool
	Input   bool
	Seen    bool
	// The latest text the TUI showed for the thread (memory only): user input or shell command, and agent message.
	LastUser, LastReply string
}

// Apply advances the state with one event.
func (s *State) Apply(e Event) {
	switch {
	case e.Shown == "":
	case e.ShownBy == "reply":
		s.LastReply = e.Shown
	default:
		s.LastUser = e.Shown
	}
	switch e.Kind {
	case TurnStarted:
		s.Seen, s.Working, s.Waiting, s.TurnID = true, true, false, e.TurnID
	case TurnCompleted:
		s.Seen, s.Working, s.Waiting = true, false, false
	case Waiting:
		s.Seen, s.Waiting, s.Input = true, true, e.WaitInput
	case UserInput:
		if s.Waiting && s.Working {
			s.Waiting = false
		}
	}
}

// Marks are short fingerprints of what the TUI last showed for the thread: for the latest agent message and the latest
// user input (or shell command), the end of each of their last four lines, letters and digits only. Rendering removes
// markdown symbols and wraps lines, which this ignores. Lines with fewer than 6 letters or digits are not used.
func (s State) Marks() []string {
	var marks []string
	for _, text := range []string{s.LastReply, s.LastUser} {
		lines := strings.Split(text, "\n")
		used := 0
		for i := len(lines) - 1; i >= 0 && used < 4; i-- {
			mark := []rune(alnum(lines[i]))
			if len(mark) < 6 {
				continue
			}
			if len(mark) > 24 {
				mark = mark[len(mark)-24:]
			}
			marks = append(marks, string(mark))
			used++
		}
	}
	return marks
}

// Shows reports whether the current Codex session portion of a screen shows any of the marks (compared as letters and
// digits only). When Codex runs with `alternate_screen = "never"`, output from previously exited Codex sessions stays
// visible above the current session's startup banner; currentSessionScreen trims those stale lines so neither pairing
// nor DC-47 delivery checks mistake a previous session's scrollback for the live conversation.
func Shows(screen string, marks []string) bool {
	return showsAlnum(alnum(currentSessionScreen(screen)), marks)
}

func showsAlnum(text string, marks []string) bool {
	for _, m := range marks {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

// currentSessionScreen returns the ANSI-stripped lines belonging to the latest Codex session visible in screen.
// If a Codex startup banner (`>_ OpenAI Codex (v...)`) or a previous session's exit footer (`To reconnect, run:` /
// `To continue this session, run` with `codex resume <uuid>`) appears, everything at or above the last such
// boundary is discarded so stale output from an exited session in `alternate_screen = "never"` mode cannot match.
func currentSessionScreen(screen string) string {
	plain := stripANSI(screen)
	lines := strings.Split(plain, "\n")
	cut := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if isCodexBannerLine(trimmed) || isCodexExitResumeLine(lines, i) {
			cut = i
		}
	}
	if cut < 0 {
		return plain
	}
	return strings.Join(lines[cut+1:], "\n")
}

func isCodexBannerLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, ">_ OpenAI Codex (v") {
		return true
	}
	if strings.HasPrefix(trimmed, "│") && strings.HasSuffix(trimmed, "│") && strings.Contains(trimmed, ">_ OpenAI Codex (v") {
		return true
	}
	return false
}

func isCodexExitResumeLine(lines []string, idx int) bool {
	trimmed := strings.TrimSpace(lines[idx])
	// Single-line form: "To continue this session, run codex resume <uuid>" or "To reconnect, run: codex resume <uuid>".
	for _, prefix := range []string{"To continue this session, run", "To reconnect, run:"} {
		if after, ok := strings.CutPrefix(trimmed, prefix); ok {
			after = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(after), ":"))
			if hasResumeUUID(after) {
				return true
			}
		}
	}
	// Two-line form: exit header on a preceding non-empty line, followed by "codex resume <uuid>".
	if !hasResumeUUID(trimmed) {
		return false
	}
	seen := 0
	for j := idx - 1; j >= 0 && seen < 2; j-- {
		prev := strings.TrimSpace(lines[j])
		if prev == "" {
			continue
		}
		seen++
		if prev == "To reconnect, run:" || strings.HasPrefix(prev, "To continue this session, run") {
			return true
		}
	}
	return false
}

func hasResumeUUID(s string) bool {
	rest, ok := strings.CutPrefix(s, "codex resume ")
	if !ok {
		return false
	}
	fields := strings.Fields(rest)
	return len(fields) > 0 && uuidPattern.MatchString(fields[0])
}

func alnum(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s)
}
