package codex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
}

// ParseLine normalizes one rollout line. Unknown lines are Other and never change the session state.
func ParseLine(offset int64, line []byte) Event {
	e := Event{Offset: offset, Kind: Other}
	var l rolloutLine
	if json.Unmarshal(line, &l) != nil || l.Type != "event_msg" {
		return e
	}
	var p rolloutPayload
	if json.Unmarshal(l.Payload, &p) != nil {
		return e
	}
	e.Native, e.TurnID = p.Type, p.TurnID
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
// A partial last line is left for the next read.
func ReadFrom(path string, offset int64) ([]Event, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, offset, err
	}
	defer file.Close()
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}
	data, err := io.ReadAll(io.LimitReader(file, 16*1024*1024))
	if err != nil {
		return nil, offset, err
	}
	var events []Event
	position := offset
	for {
		end := bytes.IndexByte(data, '\n')
		if end < 0 {
			break
		}
		if line := bytes.TrimSpace(data[:end]); len(line) > 0 {
			events = append(events, ParseLine(position, line))
		}
		position += int64(end + 1)
		data = data[end+1:]
	}
	return events, position, nil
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
}

// Apply advances the state with one event.
func (s *State) Apply(e Event) {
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
