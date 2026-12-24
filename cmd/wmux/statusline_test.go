package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tui"
)

const testLineCommand = "'/opt/homebrew/bin/wmux' claude-statusline"

func TestStatusLineSettingComesAndGoesWithoutTouchingTheRest(t *testing.T) {
	home := filepath.Join(t.TempDir(), "wmux")
	for name, text := range map[string]string{
		"two spaces": "{\n  \"model\": \"opus\",\n  \"permissions\": {\n    \"allow\": [\"Bash(a:*)\", \"<b> & c\"]\n  },\n  \"big\": 12345678901234567890\n}\n",
		"tabs":       "{\n\t\"model\": \"opus\",\n\n\t\"z\": 1,\n\t\"a\": 2\n}",
		"one line":   `{"model":"opus", "a":{"statusLine":"not this one"}}`,
	} {
		root := t.TempDir()
		path := filepath.Join(root, "settings.json")
		os.WriteFile(path, []byte(text), 0o644)
		message, err := claudeStatusLine.apply(root, home, testLineCommand)
		if err != nil || !strings.Contains(message, path) {
			t.Fatalf("%s: %q %v", name, message, err)
		}
		got, _ := os.ReadFile(path)
		line, err := providers.ParseStatusLine(got, claude.StatusLineCommand)
		if err != nil || !line.Reports || line.Command != testLineCommand {
			t.Fatalf("%s: %+v %v\n%s", name, line, err, got)
		}
		if !strings.HasPrefix(string(got), strings.TrimRight(text, "}\n")) {
			t.Fatalf("%s: the rest changed\n%s", name, got)
		}
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o644 {
			t.Fatalf("%s: mode %v", name, fi.Mode())
		}
		if message, err := claudeStatusLine.apply(root, home, testLineCommand); err != nil || message != "" {
			t.Fatalf("%s: again: %q %v", name, message, err)
		}
		if _, err := claudeStatusLine.apply(root, home, "'/new/place/wmux' claude-statusline"); err != nil {
			t.Fatalf("%s: moved binary: %v", name, err)
		}
		if got, _ := os.ReadFile(path); strings.Count(string(got), "claude-statusline") != 1 || !strings.Contains(string(got), "/new/place") {
			t.Fatalf("%s: moved binary\n%s", name, got)
		}
		if _, err := claudeStatusLine.remove(root, home); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != text {
			t.Fatalf("%s: not back to the start\n%q\n%q", name, text, got)
		}
		if left, _ := filepath.Glob(filepath.Join(root, "*")); len(left) != 1 {
			t.Fatalf("%s: files left: %v", name, left)
		}
	}
	// No settings file, and an empty object.
	for _, text := range []string{"", "{}\n"} {
		root := t.TempDir()
		path := filepath.Join(root, "settings.json")
		if text != "" {
			os.WriteFile(path, []byte(text), 0o600)
		}
		if _, err := claudeStatusLine.apply(root, home, testLineCommand); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); !json.Valid(got) || !strings.Contains(string(got), testLineCommand) {
			t.Fatalf("%q: %s", text, got)
		}
	}
}

func TestStatusLineSettingLeavesAUsersOwnAlone(t *testing.T) {
	home := filepath.Join(t.TempDir(), "wmux")
	outside := filepath.Join(t.TempDir(), "dotfiles.json")
	os.WriteFile(outside, []byte("{}"), 0o600)
	for name, text := range map[string]string{
		"own script": `{"statusLine": {"type": "command", "command": "~/.claude/mine.sh"}}`,
		"null":       `{"statusLine": null}`,
		"broken":     `{"model": "opus",}`,
		"comments":   "{\n  // mine\n  \"model\": \"opus\"\n}",
		"not object": `[1]`,
		"link":       "",
	} {
		root := t.TempDir()
		path := filepath.Join(root, "settings.json")
		if name == "link" {
			os.Symlink(outside, path)
			text = "{}"
		} else {
			os.WriteFile(path, []byte(text), 0o600)
		}
		if message, err := claudeStatusLine.apply(root, home, testLineCommand); err == nil || message != "" {
			t.Errorf("%s: %q %v", name, message, err)
		}
		if got, _ := os.ReadFile(path); string(got) != text {
			t.Errorf("%s: changed to %s", name, got)
		}
	}
	// A script that passes its input on is on already, and wmux does not take it out.
	root := t.TempDir()
	path := filepath.Join(root, "settings.json")
	own := `{"statusLine": {"type": "command", "command": "tee >(wmux claude-statusline --quiet) | ~/mine.sh"}}`
	os.WriteFile(path, []byte(own), 0o600)
	if message, err := claudeStatusLine.apply(root, home, testLineCommand); err != nil || message != "" {
		t.Fatalf("%q %v", message, err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	if check, hint := claudeStatusLine.status(); check.State != "ok" || hint != "" {
		t.Fatalf("%+v %q", check, hint)
	}
	if _, err := claudeStatusLine.remove(root, home); err == nil {
		t.Fatal("took out a line the user wrote")
	}
	if got, _ := os.ReadFile(path); string(got) != own {
		t.Fatalf("changed to %s", got)
	}
}

func TestStatusLineSettingStopsWhenSomebodyElseWrites(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "settings.json")
	os.WriteFile(path, []byte(`{"a": 1}`), 0o600)
	_, err := editSettings(root, func(text []byte) ([]byte, error) {
		os.WriteFile(path, []byte(`{"a": 2}`), 0o600)
		return addMember(text, "statusLine", "x")
	})
	if got, _ := os.ReadFile(path); err == nil || string(got) != `{"a": 2}` {
		t.Fatalf("%v %s", err, got)
	}
	if _, err := editSettings(root, func([]byte) ([]byte, error) { return []byte(`{"statusLine": 1}`), nil }); err == nil {
		t.Fatal("dropped another setting")
	}
}

func TestStatusLineCommandKeepsTheReportAndNeverFails(t *testing.T) {
	home := filepath.Join(t.TempDir(), "wmux")
	t.Setenv(store.HomeEnv, home)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	soon, week := time.Now().Add(2*time.Hour).Unix(), time.Now().Add(90*time.Hour).Unix()
	input := func(five int, session ...int) string {
		return fmt.Sprintf(`{"session_id":"s%v","cost":{"total_api_duration_ms":%d},"rate_limits":{"five_hour":{"used_percentage":%d,"resets_at":%d},"seven_day":{"used_percentage":85.5,"resets_at":%d}}}`, session, five, five, soon, week)
	}
	run := func(in string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := runStatusLine(claudeStatusLine, args, strings.NewReader(in), &out); err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		return out.String()
	}
	if out := run(input(40)); out != "남은 한도  5h 60% · 주 ⚠14%\n" {
		t.Fatalf("printed %q", out)
	}
	if out := run(input(41), "--quiet") + run(`{"model":{}}`) + run("garbage") + run(""); out != "" {
		t.Fatalf("printed %q", out)
	}
	// Sessions that report at the same moment: none is lost.
	var wg sync.WaitGroup
	for i := 42; i < 62; i++ {
		wg.Go(func() {
			runStatusLine(claudeStatusLine, []string{"--quiet"}, strings.NewReader(input(i, i)), &bytes.Buffer{})
		})
	}
	wg.Wait()
	var report providers.UsageReport
	if ok, err := store.ReadPrivateJSON(claude.UsageFile(home), &report); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if len(report.Sessions) != 21 {
		t.Fatalf("%+v", report)
	}
	os.WriteFile(claude.UsageFile(home), []byte("{broken"), 0o600)
	run(input(30))
	if ok, err := store.ReadPrivateJSON(claude.UsageFile(home), &report); !ok || err != nil {
		t.Fatalf("a broken file stayed: %v", err)
	}
	root := t.TempDir()
	if _, err := claudeStatusLine.remove(root, home); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(claude.UsageFile(home) + "*"); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
	if err := runStatusLine(claudeStatusLine, []string{"--what"}, strings.NewReader(""), &bytes.Buffer{}); err == nil {
		t.Fatal("accepted an unknown option")
	}
}

func TestStatusLineCommandNamesAnotherStateFolder(t *testing.T) {
	got := claudeStatusLine.registered("/other/place")
	if !strings.HasPrefix(got, "WMUX_HOME='/other/place' '") || !strings.HasSuffix(got, " claude-statusline") {
		t.Fatal(got)
	}
}

// Antigravity keeps its own status line, and an object without a command does not count as the user's.
func TestAntigravityStatusLineIsRegisteredBesideTheBuiltInOne(t *testing.T) {
	root, home := t.TempDir(), filepath.Join(t.TempDir(), "wmux")
	t.Setenv("ANTIGRAVITY_APP_DATA_DIR", root)
	t.Setenv(store.HomeEnv, home)
	path := filepath.Join(root, "settings.json")
	os.WriteFile(path, []byte("{\n  \"model\": \"x\",\n  \"statusLine\": {\"type\": \"\", \"command\": \"\", \"enabled\": true},\n  \"z\": 1\n}\n"), 0o600)
	command := "'/opt/homebrew/bin/wmux' antigravity-statusline"
	if message, err := agyStatusLine.apply(root, home, command); err != nil || message == "" {
		t.Fatalf("%q %v", message, err)
	}
	var settings struct {
		StatusLine map[string]any `json:"statusLine"`
	}
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &settings); err != nil || settings.StatusLine["command"] != command || settings.StatusLine["stack_with_default"] != true ||
		strings.Count(string(data), `"statusLine"`) != 1 {
		t.Fatalf("%v\n%s", err, data)
	}
	if check, _ := agyStatusLine.status(); check.State != "ok" {
		t.Fatalf("%+v", check)
	}
	var out bytes.Buffer
	in := `{"conversation_id":"c1","model":{"display_name":"Gemini"},"quota":{"gemini-weekly":{"remaining_fraction":0.1,"reset_time":"2026-12-28T04:01:17Z"}}}`
	if err := runStatusLine(agyStatusLine, nil, strings.NewReader(in), &out); err != nil || out.Len() != 0 {
		t.Fatalf("printed %q %v", out.String(), err)
	}
	runStatusLine(agyStatusLine, nil, strings.NewReader(strings.Replace(in, "c1", "", 1)), &out) // no conversation yet
	if list, err := providers.ReadUsageReport(agyStatusLine.usageFile(home)); err != nil || len(list) != 1 || list[0].Conversation != "c1" {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := agyStatusLine.remove(root, home); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "{\n  \"model\": \"x\",\n  \"z\": 1\n}\n" {
		t.Fatalf("after removing: %s", data)
	}
}

func TestStatusLineProtectsCustomSettings(t *testing.T) {
	for _, host := range []statusLineHost{claudeStatusLine, agyStatusLine} {
		for _, change := range []string{"extra field", "wrapper", "path", "no registration", "different profile"} {
			t.Run(host.command+"/"+change, func(t *testing.T) {
				root, home := t.TempDir(), filepath.Join(t.TempDir(), "home")
				cmd := "'/bin/wmux' " + host.command
				if _, err := host.apply(root, home, cmd); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(root, "settings.json")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				text := string(data)
				switch change {
				case "extra field":
					text = strings.Replace(text, `"type":`, `"padding": 3, "type":`, 1)
				case "wrapper":
					text = strings.Replace(text, "/bin/wmux", "/bin/wmux-wrapper", 1)
				case "path":
					text = strings.Replace(text, "/bin/wmux", "/custom/wmux", 1)
				case "no registration":
					home = filepath.Join(t.TempDir(), "other-home")
				case "different profile":
					root = t.TempDir()
					path = filepath.Join(root, "settings.json")
				}
				if err := os.WriteFile(path, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
				if msg, err := host.apply(root, home, "'/new/wmux' "+host.command); err != nil || msg != "" {
					t.Fatalf("%s %v", msg, err)
				}
				if _, err := host.remove(root, home); err == nil {
					t.Fatal("should refuse removal")
				}
				if got, err := os.ReadFile(path); err != nil || string(got) != text {
					t.Fatalf("changed: %s %v", got, err)
				}
			})
		}
	}
}

// The tower's /usage goes through the same registration as `wmux setup`.
func TestTowerTurnsStatusLinesOnAndOff(t *testing.T) {
	bin := t.TempDir()
	for _, tool := range []string{"claude", "agy"} {
		os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\nexit 1\n"), 0o755)
	}
	t.Setenv("PATH", bin)
	for provider, env := range map[string]string{"claude": "CLAUDE_CONFIG_DIR", "antigravity": "ANTIGRAVITY_APP_DATA_DIR"} {
		root, home := t.TempDir(), filepath.Join(t.TempDir(), "wmux")
		t.Setenv(env, root)
		path := filepath.Join(root, "settings.json")
		s := towerStatusLines(home)[provider].(lineSetting)
		look := func(want tui.StatusLineState) tui.StatusLine {
			t.Helper()
			got := s.Look()
			if got.State != want || got.Path != path {
				t.Fatalf("%s: %+v, want %s", provider, got, want)
			}
			return got
		}
		look(tui.StatusLineOff) // no file yet
		text := "{\n  \"model\": \"x\"\n}\n"
		os.WriteFile(path, []byte(text), 0o600)
		look(tui.StatusLineOff)
		if err := s.TurnOn(); err != nil {
			t.Fatal(err)
		}
		look(tui.StatusLineOn)
		if got, _ := os.ReadFile(path); !strings.Contains(string(got), s.host.command) {
			t.Fatalf("%s: %s", provider, got)
		}
		if err := s.TurnOff(); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != text {
			t.Fatalf("%s: not back to the start: %s", provider, got)
		}
		// The user's own line, also one added after the tower looked.
		own := `{"statusLine": {"type": "command", "command": "~/mine.sh"}}`
		os.WriteFile(path, []byte(own), 0o600)
		if err := s.TurnOn(); err == nil {
			t.Fatalf("%s: replaced the user's status line", provider)
		}
		if got := look(tui.StatusLineTaken); !strings.Contains(got.Detail, "--quiet") {
			t.Fatalf("%s: %+v", provider, got)
		}
		linked := `{"statusLine": {"type": "command", "command": "~/mine.sh | wmux ` + s.host.command + ` --quiet"}}`
		os.WriteFile(path, []byte(linked), 0o600)
		look(tui.StatusLineLinked)
		if err := s.TurnOff(); err == nil {
			t.Fatalf("%s: took out the user's status line", provider)
		}
		if got, _ := os.ReadFile(path); string(got) != linked {
			t.Fatalf("%s: changed to %s", provider, got)
		}
		os.WriteFile(path, []byte("{broken"), 0o600)
		look(tui.StatusLineBlocked)
		os.Remove(path)
		os.Symlink(filepath.Join(home, "elsewhere.json"), path)
		look(tui.StatusLineBlocked)
		os.Remove(path)
		os.Remove(filepath.Join(bin, s.host.tool))
		if got := look(tui.StatusLineBlocked); !strings.Contains(got.Detail, "설치") {
			t.Fatalf("%s: %+v", provider, got)
		}
	}
}
