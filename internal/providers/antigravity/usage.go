package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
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
			remaining, ok := providers.Percent(*b.Remaining * 100)
			if !ok {
				continue
			}
			l := providers.LimitWindow{Group: clean(g.Name), Window: clean(b.Window), Remaining: remaining}
			if at, err := time.Parse(time.RFC3339, b.ResetTime); err == nil {
				at = at.UTC()
				l.ResetsAt = &at
			}
			list = append(list, l)
		}
	}
	if len(list) == 0 {
		return nil, &providers.UsageError{State: providers.UsageUnsupported, Detail: "이 계정에는 Antigravity가 알려 주는 5시간·주간 한도가 없습니다"}
	}
	return list, nil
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
