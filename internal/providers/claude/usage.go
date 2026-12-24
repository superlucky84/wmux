package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/superlucky84/wmux/internal/providers"
)

// Claude Code gives the account's limits to its status line command only (docs/usage-limits/DESIGN.md). wmux registers
// `wmux claude-statusline` there when the user asks for it; the command leaves the last values in one file of the state
// folder, and the daemon reads that file.

// StatusLineCommand is the wmux command a status line runs.
const StatusLineCommand = "claude-statusline"

const (
	usageFile = "claude-usage.json"
	// Two reset times of one window are the same up to this much; the next 5-hour window is hours away.
	sameWindow = 10 * time.Minute
	// After this long the last report no longer outweighs a lower number: the limit may have been raised or the
	// account changed.
	reportHolds = 30 * time.Minute
	accountKept = 24 * time.Hour // a quiet account leaves the file when another one reports
)

// UsageFile is the file of the state folder with the last report.
func UsageFile(home string) string { return filepath.Join(home, usageFile) }

// UsageReport is what the status line inputs said about the limits, and nothing else of those inputs.
type UsageReport struct {
	Accounts []ReportedAccount `json:"accounts"`
}

// ReportedAccount is one account as far as the reports tell them apart: the input does not name the account, but two
// accounts have their own config directory or their own reset times.
type ReportedAccount struct {
	ConfigDir string           `json:"config_dir"`
	Folder    string           `json:"folder,omitempty"` // project folder name of the session that reported last
	Windows   []ReportedWindow `json:"windows"`
}

// ReportedWindow is one limit with the time it was reported.
type ReportedWindow struct {
	Window   string    `json:"window"`
	Used     float64   `json:"used_percent"`
	ResetsAt time.Time `json:"resets_at,omitzero"`
	At       time.Time `json:"at"`
}

func (a ReportedAccount) at() (last time.Time) {
	for _, w := range a.Windows {
		if w.At.After(last) {
			last = w.At
		}
	}
	return last
}

// ParseStatusLine reads the limits out of a status line input. There are no windows before the first answer of a
// session and for an account without these limits.
func ParseStatusLine(input []byte, configDir string, now time.Time) (ReportedAccount, error) {
	type window struct {
		Used     *float64 `json:"used_percentage"`
		ResetsAt float64  `json:"resets_at"`
	}
	var in struct {
		Workspace struct {
			ProjectDir string `json:"project_dir"`
		} `json:"workspace"`
		RateLimits struct {
			FiveHour *window `json:"five_hour"`
			SevenDay *window `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return ReportedAccount{}, errors.New("the status line input is not the expected JSON")
	}
	out := ReportedAccount{ConfigDir: filepath.Clean(configDir)}
	if in.Workspace.ProjectDir != "" {
		out.Folder = folderName(in.Workspace.ProjectDir)
	}
	for _, w := range []struct {
		name string
		*window
	}{{providers.WindowFiveHours, in.RateLimits.FiveHour}, {providers.WindowWeekly, in.RateLimits.SevenDay}} {
		if w.window == nil || w.Used == nil {
			continue
		}
		used, ok := providers.Percent(*w.Used)
		if !ok {
			continue
		}
		r := ReportedWindow{Window: w.name, Used: used, At: now.UTC()}
		if w.ResetsAt > 0 && w.ResetsAt < 1e11 {
			r.ResetsAt = time.Unix(int64(w.ResetsAt), 0).UTC()
		}
		out.Windows = append(out.Windows, r)
	}
	return out, nil
}

func folderName(dir string) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, filepath.Base(dir))
	if r := []rune(name); len(r) > 30 {
		return string(r[:29]) + "…"
	}
	return name
}

// Merge puts a report over the last one of the same account. Every open session reports what its own last answer said,
// so a session that has been quiet must not put an older number back: within one window only a higher use is newer.
func (r UsageReport) Merge(n ReportedAccount, now time.Time) UsageReport {
	var out UsageReport
	target := -1
	for _, want := range []accountMatch{sameAccount, maybeAccount} {
		for i, a := range r.Accounts {
			if target < 0 && a.match(n, now) == want {
				target = i
			}
		}
	}
	for i, a := range r.Accounts {
		switch {
		case i == target:
			out.Accounts = append(out.Accounts, a.merge(n, now))
		case now.Sub(a.at()) < accountKept:
			out.Accounts = append(out.Accounts, a)
		}
	}
	if target < 0 {
		out.Accounts = append(out.Accounts, n)
	}
	return out
}

type accountMatch int

const (
	otherAccount accountMatch = iota
	maybeAccount              // nothing says they differ: a window ended since, or is not in both
	sameAccount
)

func (a ReportedAccount) match(n ReportedAccount, now time.Time) accountMatch {
	if a.ConfigDir != n.ConfigDir {
		return otherAccount
	}
	// The weekly window is the better mark: its reset time stays for days.
	for _, name := range []string{providers.WindowWeekly, providers.WindowFiveHours} {
		x, y := a.resets(name), n.resets(name)
		if x.IsZero() || y.IsZero() || !x.After(now) {
			continue
		}
		if near(x, y) {
			return sameAccount
		}
		return otherAccount
	}
	return maybeAccount
}

func (a ReportedAccount) resets(window string) time.Time {
	for _, w := range a.Windows {
		if w.Window == window {
			return w.ResetsAt
		}
	}
	return time.Time{}
}

func near(a, b time.Time) bool { d := a.Sub(b); return d <= sameWindow && d >= -sameWindow }

func (a ReportedAccount) merge(n ReportedAccount, now time.Time) ReportedAccount {
	out := ReportedAccount{ConfigDir: a.ConfigDir, Folder: a.Folder, Windows: slices.Clone(a.Windows)}
	for _, w := range n.Windows {
		i := slices.IndexFunc(out.Windows, func(old ReportedWindow) bool { return old.Window == w.Window })
		switch {
		case i < 0:
			out.Windows = append(out.Windows, w)
		case supersedes(w, out.Windows[i], now):
			out.Windows[i] = w
		default:
			continue
		}
		out.Folder = n.Folder
	}
	return out
}

func supersedes(n, old ReportedWindow, now time.Time) bool {
	age := now.Sub(old.At)
	if age < 0 || age >= reportHolds || n.ResetsAt.IsZero() || old.ResetsAt.IsZero() {
		return true
	}
	if !near(n.ResetsAt, old.ResetsAt) {
		return n.ResetsAt.After(old.ResetsAt)
	}
	return n.Used >= old.Used
}

// LastUsage implements providers.LastUsageReader. With several accounts in use lately, each is its own group.
func (a *Adapter) LastUsage(now time.Time) ([]providers.LimitWindow, time.Time, error) {
	var report UsageReport
	if a.UsageFile != "" {
		data, err := readPrivate(a.UsageFile, 64*1024)
		if err == nil {
			err = json.Unmarshal(data, &report)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, time.Time{}, err
		}
	}
	accounts := slices.Clone(report.Accounts)
	slices.SortStableFunc(accounts, func(x, y ReportedAccount) int { return y.at().Compare(x.at()) })
	var list []providers.LimitWindow
	shown := 0
	for i, account := range accounts {
		if i > 0 && now.Sub(account.at()) >= reportHolds {
			break
		}
		shown++
		for _, w := range account.Windows {
			used, ok := providers.Percent(w.Used)
			if !ok {
				continue
			}
			l := providers.LimitWindow{Group: fmt.Sprintf("계정 %d · 최근 답 %s", i+1, account.Folder), Window: w.Window, Remaining: 100 - used}
			if !w.ResetsAt.IsZero() {
				resets := w.ResetsAt
				l.ResetsAt = &resets
			}
			list = append(list, l)
		}
	}
	if len(list) > 0 {
		if shown == 1 {
			for i := range list {
				list[i].Group = ""
			}
		}
		return list, accounts[0].at(), nil
	}
	binary := a.Binary
	if binary == "" {
		binary = "claude"
	}
	if _, err := exec.LookPath(binary); err != nil {
		return nil, time.Time{}, &providers.UsageError{State: providers.UsageNotInstalled, Detail: "claude is not installed"}
	}
	switch line, err := ReadStatusLine(a.Root); {
	case err != nil:
		return nil, time.Time{}, &providers.UsageError{State: providers.UsageOff, Detail: "Claude 설정을 읽지 못했습니다 · wmux setup에서 확인해 주세요"}
	case line.Reports:
		return nil, time.Time{}, &providers.UsageError{State: providers.UsageWaiting, Detail: "Claude Code가 다음 답을 받으면 보입니다 (구독 계정만)"}
	case line.Present:
		return nil, time.Time{}, &providers.UsageError{State: providers.UsageOff, Detail: "쓰고 계신 상태줄에 연결하는 방법은 wmux setup에 있습니다"}
	}
	return nil, time.Time{}, &providers.UsageError{State: providers.UsageOff, Detail: "켜기: wmux setup --apply-claude-statusline"}
}

// StatusLine is the status line of the user's Claude settings.
type StatusLine struct {
	Present bool // some status line is configured
	Command string
	Reports bool // its command runs `wmux claude-statusline`
	Ours    bool // it runs nothing else, so wmux registered it and may take it out
}

var ourCommand = regexp.MustCompile(`^(WMUX_HOME='[^']*' )?'[^']*wmux[^'/]*' ` + StatusLineCommand + `$`)

// ReadStatusLine reads the status line of the settings in a Claude config directory (read only).
func ReadStatusLine(root string) (StatusLine, error) {
	data, err := readPrivate(filepath.Join(root, "settings.json"), 1<<20)
	if errors.Is(err, fs.ErrNotExist) {
		return StatusLine{}, nil
	}
	if err != nil {
		return StatusLine{}, err
	}
	return ParseStatusLineSetting(data)
}

// ParseStatusLineSetting finds the status line in the text of a settings file.
func ParseStatusLineSetting(settings []byte) (StatusLine, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(settings, &top); err != nil {
		return StatusLine{}, err
	}
	raw, ok := top["statusLine"]
	if !ok {
		return StatusLine{}, nil
	}
	line := StatusLine{Present: true}
	var value struct {
		Type    string `json:"type"`
		Command string `json:"command"`
	}
	if json.Unmarshal(raw, &value) == nil {
		line.Command = value.Command
		line.Reports = value.Type == "command" && strings.Contains(value.Command, StatusLineCommand)
		line.Ours = value.Type == "command" && ourCommand.MatchString(value.Command)
	}
	return line, nil
}
