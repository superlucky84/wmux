package codex

import (
	"encoding/json"
	"errors"
	"path/filepath"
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
