package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/store"
)

// TestCredentialsNeverReachTheStateFolder delivers to a fake Claude session whose peer key holds a unique token, then
// searches every file of the state folder for it (DESIGN 14.1).
func TestCredentialsNeverReachTheStateFolder(t *testing.T) {
	scratch := t.TempDir()
	claudeRoot := filepath.Join(scratch, "claude")
	login := filepath.Join(scratch, "claude-login")
	os.WriteFile(login, []byte("#!/bin/sh\necho '{\"loggedIn\": true, \"email\": \"someone@example.com\"}'\n"), 0o755)
	w := newJoinWorldWith(t, func(d *daemon.Daemon) {
		d.ClaudeRoot = claudeRoot
		d.Adapters = map[string]controller.Adapter{"claude": &claude.Adapter{Root: claudeRoot, ReceiptWait: time.Second, Binary: login}}
	})
	sock := filepath.Join(w.dir, "c.sock")
	pane := w.agent("claude", "WMUX_FAKE_AGENT=claude", "WMUX_CLAUDE_SOCK="+sock, "WMUX_CLAUDE_SESSION=claude-secret-1", "WMUX_CLAUDE_ROOT="+claudeRoot)
	var pid string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && pid == ""; time.Sleep(20 * time.Millisecond) {
		entries, _ := os.ReadDir(filepath.Join(claudeRoot, "sessions"))
		for _, e := range entries {
			pid = strings.TrimSuffix(e.Name(), ".json")
		}
	}
	var raw [16]byte
	rand.Read(raw[:])
	token := hex.EncodeToString(raw[:]) // the real format: 32 hex characters
	digest := sha256.Sum256([]byte(sock))
	key, _ := json.Marshal(map[string]string{"peerToken": token})
	os.WriteFile(filepath.Join(claudeRoot, "sessions", pid+"."+hex.EncodeToString(digest[:])+".key"), key, 0o600)
	os.MkdirAll(filepath.Join(claudeRoot, "projects", "p"), 0o700)
	os.WriteFile(filepath.Join(claudeRoot, "projects", "p", "claude-secret-1.jsonl"), nil, 0o600)
	time.Sleep(200 * time.Millisecond)
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", "B"); err != nil {
		t.Fatalf("invite: %v %s", err, out)
	}
	if out, err := w.cli("send", "--tower", w.tower, "--to", "B", "인증값 점검"); err != nil {
		t.Fatalf("send: %v %s", err, out)
	}
	db, _ := sql.Open("sqlite", "file:"+filepath.Join(w.home, store.DatabaseName)+"?mode=ro")
	defer db.Close()
	var state string
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline) && state != "delivery_unknown"; time.Sleep(100 * time.Millisecond) {
		db.QueryRow("SELECT state FROM instructions ORDER BY created_at DESC LIMIT 1").Scan(&state)
	}
	if state != "delivery_unknown" {
		var reason string
		db.QueryRow("SELECT coalesce(reason, '') FROM dispatch_attempts ORDER BY started_at DESC LIMIT 1").Scan(&reason)
		t.Fatalf("the frame was not written (state %q: %s), so the key was never used", state, reason)
	}
	found := []string{}
	filepath.WalkDir(w.home, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if data, err := os.ReadFile(path); err == nil && (bytes.Contains(data, []byte(token)) || bytes.Contains(data, []byte("someone@example.com"))) {
				found = append(found, path)
			}
		}
		return nil
	})
	if len(found) > 0 {
		t.Fatalf("credentials in the state folder: %v", found)
	}
}
