package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/superlucky84/wmux/internal/store"
)

func TestNotifyCLICommands(t *testing.T) {
	home := filepath.Join(t.TempDir(), "wmux-home")
	t.Setenv(store.HomeEnv, home)

	var out bytes.Buffer
	if err := run([]string{"notify", "status"}, &out); err != nil {
		t.Fatalf("notify status: %v", err)
	}
	if !strings.Contains(out.String(), "알림: 켬") || !strings.Contains(out.String(), "tmux 켬 · macOS 끔") || !strings.Contains(out.String(), "report(켬)") {
		t.Fatalf("unexpected default status output:\n%s", out.String())
	}

	out.Reset()
	if err := run([]string{"notify", "on", "macos", "--json"}, &out); err != nil {
		t.Fatalf("notify on macos: %v", err)
	}
	var got store.NotifySettings
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode json: %v (%s)", err, out.String())
	}
	if !got.Enabled || !got.Tmux || !got.MacOS || !slices.Contains(got.Events, "report") {
		t.Fatalf("unexpected settings after enabling macos: %+v", got)
	}

	out.Reset()
	if err := run([]string{"notify", "off", "report", "unknown"}, &out); err != nil {
		t.Fatalf("notify off report unknown: %v", err)
	}
	if !strings.Contains(out.String(), "report(끔)") || !strings.Contains(out.String(), "unknown(끔)") || !strings.Contains(out.String(), "waiting(켬)") {
		t.Fatalf("unexpected status after disabling events:\n%s", out.String())
	}

	out.Reset()
	if err := run([]string{"notify", "off"}, &out); err != nil {
		t.Fatalf("notify off: %v", err)
	}
	if !strings.Contains(out.String(), "알림: 끔") || !strings.Contains(out.String(), "wmux notify on") {
		t.Fatalf("unexpected status after master off:\n%s", out.String())
	}

	out.Reset()
	if err := run([]string{"notify", "reset", "--json"}, &out); err != nil {
		t.Fatalf("notify reset: %v", err)
	}
	got = store.NotifySettings{}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode reset json: %v", err)
	}
	want := store.DefaultNotifySettings()
	if got.Enabled != want.Enabled || got.Tmux != want.Tmux || got.MacOS != want.MacOS || !slices.Equal(got.Events, want.Events) {
		t.Fatalf("reset mismatch: got %+v want %+v", got, want)
	}

	if err := run([]string{"notify", "on", "nonexistent"}, &out); err == nil {
		t.Fatal("expected error for unknown notify target")
	}
	if err := run([]string{"notify", "on", "help"}, &out); err == nil {
		t.Fatal("expected error for 'notify on help' instead of printing help")
	}
	if err := run([]string{"notify", "status", "extra"}, &out); err == nil {
		t.Fatal("expected error for extra arg on status")
	}
	if err := run([]string{"notify", "reset", "extra"}, &out); err == nil {
		t.Fatal("expected error for extra arg on reset")
	}
	if err := run([]string{"notify", "--unknown"}, &out); err == nil {
		t.Fatal("expected error for unknown flag")
	}

	// Bare `wmux notify`, `wmux notify help`, `--json` before subcommand, and no-channels warning.
	out.Reset()
	if err := run([]string{"notify"}, &out); err != nil || !strings.Contains(out.String(), "알림: 켬") {
		t.Fatalf("bare notify failed: %v %q", err, out.String())
	}
	out.Reset()
	if err := run([]string{"notify", "help"}, &out); err != nil || !strings.Contains(out.String(), "notify [status]") {
		t.Fatalf("notify help failed: %v %q", err, out.String())
	}
	out.Reset()
	if err := run([]string{"notify", "--json", "status"}, &out); err != nil {
		t.Fatalf("notify --json status: %v", err)
	}
	var st store.NotifySettings
	if err := json.Unmarshal(out.Bytes(), &st); err != nil || !st.Enabled {
		t.Fatalf("decode status json: %v %+v", err, st)
	}
	out.Reset()
	if err := run([]string{"notify", "off", "tmux"}, &out); err != nil || !strings.Contains(out.String(), "켜진 알림 채널이 없습니다") {
		t.Fatalf("expected no-channel hint when tmux & macos are off:\n%s (err=%v)", out.String(), err)
	}
}
