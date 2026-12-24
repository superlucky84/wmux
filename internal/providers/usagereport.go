package providers

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Claude Code and Antigravity give the limits of a session to its status line command (docs/usage-limits/DESIGN.md).
// wmux registers its own command there when the user asks for it; the command keeps the last report of each session in
// one file of the state folder, and the daemon reads that file.

const (
	reportKept     = 7 * 24 * time.Hour // the longest window: an older report says nothing any more
	reportSessions = 64
)

// UsageReport is the file of one provider: the limits of its sessions, and nothing else of their status line inputs.
type UsageReport struct {
	Sessions []ReportedSession `json:"sessions"`
}

// ReportedSession is the last report of one conversation.
type ReportedSession struct {
	Conversation string        `json:"conversation"`
	Place        string        `json:"place,omitempty"`
	Group        string        `json:"group,omitempty"`
	Windows      []LimitWindow `json:"windows"`
	// Mark changes with every answer. A status line also runs when nothing was answered (a key, a resize), and then
	// the numbers are as old as the answer they came with.
	Mark string    `json:"mark"`
	At   time.Time `json:"at"`
}

// Merge puts the report of a session over its last one. changed is false when it says nothing new.
func (r UsageReport) Merge(n ReportedSession, now time.Time) (out UsageReport, changed bool) {
	n.At = now.UTC()
	for _, s := range r.Sessions {
		if s.Conversation == n.Conversation {
			if s.Mark == n.Mark && s.Place == n.Place && s.Group == n.Group && within(n.Windows, s.Windows) {
				return r, false
			}
			continue
		}
		if now.Sub(s.At) < reportKept {
			out.Sessions = append(out.Sessions, s)
		}
	}
	out.Sessions = append([]ReportedSession{n}, out.Sessions...) // newest first
	if len(out.Sessions) > reportSessions {
		out.Sessions = out.Sessions[:reportSessions]
	}
	return out, true
}

// within reports whether every window of a is in b: a CLI drops a window that ended, which is no new answer.
func within(a, b []LimitWindow) bool {
	for _, x := range a {
		if !slices.ContainsFunc(b, func(y LimitWindow) bool {
			return x.Group == y.Group && x.Window == y.Window && x.Remaining == y.Remaining && sameTime(x.ResetsAt, y.ResetsAt)
		}) {
			return false
		}
	}
	return true
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// ReadUsageReport reads a report file. A missing file is an empty report.
func ReadUsageReport(path string) ([]UsageReading, error) {
	var report UsageReport
	data, err := readOwnFile(path, 1<<20)
	if err == nil {
		err = json.Unmarshal(data, &report)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []UsageReading
	for _, s := range report.Sessions {
		windows := slices.DeleteFunc(s.Windows, func(w LimitWindow) bool { _, ok := Percent(w.Remaining); return !ok })
		if len(windows) > 0 {
			list = append(list, UsageReading{Conversation: s.Conversation, Place: s.Place, Group: s.Group, Windows: windows, At: s.At})
		}
	}
	return list, nil
}

// readOwnFile reads a small regular file of this user, not through a link.
func readOwnFile(path string, limit int64) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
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
		return nil, errors.New("not a small file of this user")
	}
	return io.ReadAll(io.LimitReader(file, limit+1))
}

// StatusLine is the status line in the settings of a CLI. Claude Code and Antigravity use the same form.
type StatusLine struct {
	Present bool // some status line is configured
	Command string
	Reports bool // its command runs the wmux command
	Ours    bool // it runs nothing else, so wmux registered it and may take it out
}

var ourStatusLine = regexp.MustCompile(`^(?:WMUX_HOME='[^']*' )?'[^']*wmux[^'/]*' ([a-z-]+)$`)

// ReadStatusLine reads the status line of settings.json in a CLI's config directory (read only).
func ReadStatusLine(root, command string) (StatusLine, error) {
	data, err := readOwnFile(filepath.Join(root, "settings.json"), 1<<20)
	if errors.Is(err, fs.ErrNotExist) {
		return StatusLine{}, nil
	}
	if err != nil {
		return StatusLine{}, err
	}
	return ParseStatusLine(data, command)
}

// ParseStatusLine finds the status line in the text of a settings file. An object without a command runs nothing, so
// it does not count as one.
func ParseStatusLine(settings []byte, command string) (StatusLine, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(settings, &top); err != nil {
		return StatusLine{}, err
	}
	raw, ok := top["statusLine"]
	if !ok {
		return StatusLine{}, nil
	}
	var value *struct {
		Type    string `json:"type"`
		Command string `json:"command"`
	}
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return StatusLine{Present: true}, nil
	}
	if strings.TrimSpace(value.Command) == "" {
		return StatusLine{}, nil
	}
	m := ourStatusLine.FindStringSubmatch(value.Command)
	return StatusLine{Present: true, Command: value.Command, Reports: strings.Contains(value.Command, command),
		Ours: value.Type == "command" && m != nil && m[1] == command}, nil
}

// StatusLineUsage reads the reports of a CLI's status lines, or says why there are none.
func StatusLineUsage(file, root, command string) ([]UsageReading, error) {
	if file != "" {
		if list, err := ReadUsageReport(file); err != nil || len(list) > 0 {
			return list, err
		}
	}
	switch line, err := ReadStatusLine(root, command); {
	case err != nil:
		return nil, &UsageError{State: UsageOff, Detail: "설정을 읽지 못했습니다 · wmux setup에서 확인해 주세요"}
	case line.Reports:
		return nil, &UsageError{State: UsageWaiting, Detail: "세션이 다음 답을 받으면 보입니다"}
	case line.Present:
		return nil, &UsageError{State: UsageOff, Detail: "쓰고 계신 상태줄에 연결하는 방법은 wmux setup에 있습니다"}
	}
	return nil, &UsageError{State: UsageOff, Detail: "켜기: wmux setup --apply-" + command}
}
