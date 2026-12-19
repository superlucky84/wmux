package codex

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/providers/lines"
)

// ErrNotYet reports that the rollout does not show the pairing command yet (it is written after the command ends).
var ErrNotYet = errors.New("pairing command not in the rollout yet")

// VerifyPairing checks the thread's own record: its working directory is the pane's, and a user shell command that
// contains the code was recorded after the code was issued. Codex runs `!` commands in its shared daemon, so this
// record, not the process tree, ties the command to the thread.
func VerifyPairing(home, thread, code, paneCWD string, issued time.Time) error {
	path, err := FindRollout(home, thread)
	if err != nil {
		return err
	}
	read, _, err := lines.Read(path, 0)
	if err != nil {
		return err
	}
	cwdChecked := false
	for _, l := range read {
		var line struct {
			Timestamp string          `json:"timestamp"`
			Type      string          `json:"type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if l.Skipped || json.Unmarshal(l.Data, &line) != nil {
			continue
		}
		switch line.Type {
		case "session_meta":
			var meta struct {
				ID  string `json:"id"`
				CWD string `json:"cwd"`
			}
			json.Unmarshal(line.Payload, &meta)
			if meta.ID != thread || !sameDir(meta.CWD, paneCWD) {
				return errors.New("the thread's working directory is not the pane's")
			}
			cwdChecked = true
		case "response_item":
			var message struct {
				Type    string `json:"type"`
				Role    string `json:"role"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			}
			if json.Unmarshal(line.Payload, &message) != nil || message.Type != "message" || message.Role != "user" {
				continue
			}
			at, err := time.Parse(time.RFC3339Nano, line.Timestamp)
			if err != nil || at.Before(issued.Add(-time.Second)) {
				continue
			}
			for _, c := range message.Content {
				if strings.HasPrefix(strings.TrimSpace(c.Text), "<user_shell_command>") && strings.Contains(commandOf(c.Text), code) {
					if !cwdChecked {
						return errors.New("rollout has no session metadata")
					}
					return nil
				}
			}
		}
	}
	return ErrNotYet
}

// commandOf returns the <command> part of a user shell command record, so the code must be in what was run.
func commandOf(text string) string {
	start := strings.Index(text, "<command>")
	end := strings.Index(text, "</command>")
	if start < 0 || end < start {
		return ""
	}
	return text[start+len("<command>") : end]
}

func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// MatchScreenThread attempts to uniquely identify a running Codex pane's thread from its CWD and visible
// screen text (using the same DC-47 marks as Ready) so existing conversations can be invited without manual
// pairing. It returns ("", false) whenever zero or more than one rollout matches, forcing a safe fallback to
// the one-time pairing code.
func MatchScreenThread(home, paneCWD, screen string, exclude map[string]bool) (string, bool) {
	return MatchScreenThreadSince(home, paneCWD, screen, exclude, time.Time{})
}

// MatchScreenThreadSince behaves like MatchScreenThread, and when minModTime is non-zero it ignores rollouts
// whose last modification time is strictly before minModTime. Passing the live Codex process start time (with a
// small grace window) prevents a newly launched Codex process from ever silently matching an older exited thread
// in the same directory before its own rollout is created.
func MatchScreenThreadSince(home, paneCWD, screen string, exclude map[string]bool, minModTime time.Time) (string, bool) {
	if home == "" || paneCWD == "" || strings.TrimSpace(screen) == "" {
		return "", false
	}
	screenAlnum := alnum(currentSessionScreen(screen))
	if screenAlnum == "" {
		return "", false
	}
	paths, err := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*.jsonl"))
	if err != nil || len(paths) == 0 {
		return "", false
	}
	type candidate struct {
		path    string
		thread  string
		modTime time.Time
	}
	cutoff := time.Now().Add(-14 * 24 * time.Hour)
	var list []candidate
	for _, p := range paths {
		thread := rolloutThreadID(p)
		if thread == "" || exclude[thread] {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Size() == 0 || info.ModTime().Before(cutoff) {
			continue
		}
		if !minModTime.IsZero() && info.ModTime().Before(minModTime) {
			continue
		}
		list = append(list, candidate{path: p, thread: thread, modTime: info.ModTime()})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].modTime.After(list[j].modTime) })
	if len(list) > 60 {
		list = list[:60]
	}
	matched := ""
	for _, c := range list {
		metaID, metaCWD, ok := readRolloutMeta(c.path)
		if !ok || metaID != c.thread || !sameDir(metaCWD, paneCWD) {
			continue
		}
		events, _, err := ReadFrom(c.path, 0)
		if err != nil {
			continue
		}
		var state State
		for _, e := range events {
			state.Apply(e)
		}
		marks := state.Marks()
		if len(marks) == 0 || !showsAlnum(screenAlnum, marks) {
			continue
		}
		if matched != "" {
			return "", false // ambiguous: more than one rollout matches the visible screen
		}
		matched = c.thread
	}
	return matched, matched != ""
}

func rolloutThreadID(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if len(base) < 36 {
		return ""
	}
	id := base[len(base)-36:]
	if !uuidPattern.MatchString(id) {
		return ""
	}
	return id
}

// readRolloutMeta scans only the opening lines of a rollout to read session_meta without loading large files
// belonging to unrelated working directories.
func readRolloutMeta(path string) (id, cwd string, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 16*1024), 512*1024)
	for i := 0; i < 16 && sc.Scan(); i++ {
		var line struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.Type != "session_meta" {
			continue
		}
		var meta struct {
			ID  string `json:"id"`
			CWD string `json:"cwd"`
		}
		if json.Unmarshal(line.Payload, &meta) == nil && meta.ID != "" {
			return meta.ID, meta.CWD, true
		}
	}
	return "", "", false
}
