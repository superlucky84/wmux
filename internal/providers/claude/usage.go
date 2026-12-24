package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

// StatusLineCommand is the wmux command a Claude Code status line runs: the only place Claude Code gives the account's
// limits to (docs/usage-limits/DESIGN.md).
const StatusLineCommand = "claude-statusline"

// UsageFile is the file of the state folder with the reports of the sessions.
func UsageFile(home string) string { return filepath.Join(home, "claude-usage.json") }

// ParseStatusLine reads the limits out of a status line input. There are no windows before the first answer of a
// session and for an account without these limits.
func ParseStatusLine(input []byte, configDir string) (providers.ReportedSession, error) {
	type window struct {
		Used     *float64 `json:"used_percentage"`
		ResetsAt float64  `json:"resets_at"`
	}
	var in struct {
		SessionID string `json:"session_id"`
		Cost      struct {
			API float64 `json:"total_api_duration_ms"`
		} `json:"cost"`
		RateLimits struct {
			FiveHour *window `json:"five_hour"`
			SevenDay *window `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return providers.ReportedSession{}, errors.New("the status line input is not the expected JSON")
	}
	// The time spent waiting for the API grows with every answer.
	out := providers.ReportedSession{Conversation: in.SessionID, Place: filepath.Clean(configDir), Mark: fmt.Sprint(in.Cost.API)}
	for _, w := range []struct {
		name string
		*window
	}{{providers.WindowFiveHours, in.RateLimits.FiveHour}, {providers.WindowWeekly, in.RateLimits.SevenDay}} {
		if w.window == nil || w.Used == nil {
			continue
		}
		remaining, ok := providers.Percent(100 - *w.Used)
		if !ok {
			continue
		}
		l := providers.LimitWindow{Window: w.name, Remaining: remaining}
		if w.ResetsAt > 0 && w.ResetsAt < 1e11 {
			at := time.Unix(int64(w.ResetsAt), 0).UTC()
			l.ResetsAt = &at
		}
		out.Windows = append(out.Windows, l)
	}
	return out, nil
}

// SessionUsage implements providers.SessionUsageReader.
func (a *Adapter) SessionUsage([]string, time.Time) ([]providers.UsageReading, error) {
	list, err := providers.StatusLineUsage(a.UsageFile, a.Root, StatusLineCommand)
	var known *providers.UsageError
	if errors.As(err, &known) {
		binary := a.Binary
		if binary == "" {
			binary = "claude"
		}
		if _, missing := exec.LookPath(binary); missing != nil {
			return nil, &providers.UsageError{State: providers.UsageNotInstalled, Detail: "claude is not installed"}
		}
	}
	return list, err
}
