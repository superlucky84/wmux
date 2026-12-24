package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

// usageMinVersion is the first Antigravity CLI with `agy usage`. An older one would take the word as a prompt and
// call a model, so the version is checked first.
var usageMinVersion = [3]int{1, 5, 22}

var versionPattern = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// CommandFunc runs `agy` with arguments and returns its stdout.
type CommandFunc func(ctx context.Context, args ...string) ([]byte, error)

func runAgy(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "agy", args...)
	cmd.Dir, _ = os.UserHomeDir()
	cmd.WaitDelay = time.Second // a child that keeps the pipe open must not hold the read past its timeout
	return cmd.Output()
}

// Usage implements providers.UsageReader with the official `agy usage --json` (no model call).
func (a *Adapter) Usage(ctx context.Context) ([]providers.LimitWindow, error) {
	run := a.Command
	if run == nil {
		run = runAgy
	}
	out, err := run(ctx, "--version")
	if errors.Is(err, exec.ErrNotFound) {
		return nil, &providers.UsageError{State: providers.UsageNotInstalled, Detail: "agy is not installed"}
	}
	if err != nil {
		return nil, fmt.Errorf("agy --version: %w", err)
	}
	version, ok := parseVersion(string(out))
	if !ok {
		return nil, &providers.UsageError{State: providers.UsageUnsupported, Detail: "Antigravity CLI 버전을 확인하지 못했습니다"}
	}
	if older(version, usageMinVersion) {
		return nil, &providers.UsageError{State: providers.UsageUnsupported,
			Detail: fmt.Sprintf("Antigravity CLI 1.5.22 이상이 필요합니다 (지금 %d.%d.%d)", version[0], version[1], version[2])}
	}
	out, err = run(ctx, "usage", "--json")
	if err != nil {
		// stderr may name the account, so only the exit is reported.
		return nil, fmt.Errorf("agy usage: %w", err)
	}
	return parseUsage(out)
}

func parseUsage(out []byte) ([]providers.LimitWindow, error) {
	var answer struct {
		Status  string `json:"status"`
		Command struct {
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						Window    string   `json:"window"`
						Remaining *float64 `json:"remaining_fraction"`
						ResetTime string   `json:"reset_time"`
						Disabled  bool     `json:"disabled"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &answer); err != nil {
		return nil, errors.New("agy usage: 응답을 읽지 못했습니다")
	}
	if answer.Status != "SUCCESS" {
		return nil, errors.New("agy usage: 사용량을 돌려주지 않았습니다 (CLI에서 로그인과 /usage를 확인해 주세요)")
	}
	var list []providers.LimitWindow
	for _, g := range answer.Command.Data.Groups {
		for _, b := range g.Buckets {
			// A limit counted in units instead of a share has no percentage to show.
			if b.Remaining == nil || b.Disabled || b.Window == "" {
				continue
			}
			if l, ok := limitWindow(clean(g.Name), clean(b.Window), *b.Remaining, b.ResetTime); ok {
				list = append(list, l)
			}
		}
	}
	if len(list) == 0 {
		return nil, &providers.UsageError{State: providers.UsageUnsupported, Detail: "이 계정에는 Antigravity가 알려 주는 5시간·주간 한도가 없습니다"}
	}
	return list, nil
}

func limitWindow(group, window string, fraction float64, reset string) (providers.LimitWindow, bool) {
	remaining, ok := providers.Percent(fraction * 100)
	l := providers.LimitWindow{Group: group, Window: window, Remaining: remaining}
	if at, err := time.Parse(time.RFC3339, reset); err == nil {
		at = at.UTC()
		l.ResetsAt = &at
	}
	return l, ok
}

// StatusLineCommand is the wmux command an Antigravity status line runs. `agy usage` answers for the account that is
// signed in now; a status line input is about the account of its own session.
const StatusLineCommand = "antigravity-statusline"

// UsageFile is the file of the state folder with the reports of the sessions.
func UsageFile(home string) string { return filepath.Join(home, "antigravity-usage.json") }

// Bucket IDs of the status line input, "<group>-<window>", and the names `agy usage` gives those groups (1.6.3).
var (
	bucketGroups  = map[string]string{"gemini": "Gemini Models", "3p": "Claude and GPT models"}
	bucketWindows = []string{providers.WindowWeekly, providers.WindowFiveHours}
)

// ParseStatusLine reads the limits out of a status line input. There is no conversation before the first message.
func ParseStatusLine(input []byte) (providers.ReportedSession, error) {
	var in struct {
		ConversationID string `json:"conversation_id"`
		Model          *struct {
			Name string `json:"display_name"`
		} `json:"model"`
		Context struct {
			In  float64 `json:"total_input_tokens"`
			Out float64 `json:"total_output_tokens"`
		} `json:"context_window"`
		Quota map[string]struct {
			Remaining *float64 `json:"remaining_fraction"`
			ResetTime string   `json:"reset_time"`
			Disabled  bool     `json:"disabled"`
		} `json:"quota"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return providers.ReportedSession{}, errors.New("the status line input is not the expected JSON")
	}
	out := providers.ReportedSession{Conversation: in.ConversationID, Mark: fmt.Sprint(in.Context.In, "/", in.Context.Out)}
	if in.Model != nil {
		out.Group = bucketGroups["gemini"]
		if name := strings.ToLower(in.Model.Name); strings.Contains(name, "claude") || strings.Contains(name, "gpt") {
			out.Group = bucketGroups["3p"]
		}
	}
	ids := slices.Sorted(maps.Keys(in.Quota))
	slices.Reverse(ids) // Gemini first, as `agy usage` lists them
	for _, id := range ids {
		q := in.Quota[id]
		if q.Remaining == nil || q.Disabled {
			continue
		}
		for _, window := range bucketWindows {
			group, ok := strings.CutSuffix(id, "-"+window)
			if !ok {
				continue
			}
			if name := bucketGroups[group]; name != "" {
				group = name
			}
			if l, ok := limitWindow(clean(group), window, *q.Remaining, q.ResetTime); ok {
				out.Windows = append(out.Windows, l)
			}
		}
	}
	return out, nil
}

// SessionUsage implements providers.SessionUsageReader.
func (a *Adapter) SessionUsage([]string, time.Time) ([]providers.UsageReading, error) {
	return providers.StatusLineUsage(a.UsageFile, a.dataDir(), StatusLineCommand)
}

// clean keeps a name from the CLI to one short printable line: it is drawn in the terminal.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7f && r < 0xa0 {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 40 {
		return string(r[:40])
	}
	return s
}

func parseVersion(s string) ([3]int, bool) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return [3]int{}, false
	}
	var v [3]int
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return [3]int{}, false
		}
		v[i] = n
	}
	return v, true
}

func older(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
