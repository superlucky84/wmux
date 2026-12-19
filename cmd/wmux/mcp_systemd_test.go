package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/superlucky84/wmux/internal/i18n"
	"github.com/superlucky84/wmux/internal/store"
)

func TestSystemdUnitRenderInstallRemoveAndSafety(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv(store.HomeEnv, "/tmp/wmux-custom-home")

	// 1. print renders valid hardened unit with WMUX_HOME and UMask=0077.
	var out bytes.Buffer
	if err := run([]string{"daemon", "service", "print"}, &out); err != nil {
		t.Fatalf("daemon service print: %v", err)
	}
	unit := out.String()
	for _, want := range []string{systemdMarker, "ExecStart=", "daemon run", `Environment="WMUX_HOME=/tmp/wmux-custom-home"`, "UMask=0077", "WantedBy=default.target"} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}

	// Reject newline in paths and relative WMUX_HOME; escape $ in ExecStart= but not in Environment=.
	if _, err := renderSystemdUnit("/tmp/bad\nbin", ""); err == nil {
		t.Fatal("expected error for newline in binary path")
	}
	if _, err := renderSystemdUnit("/usr/bin/wmux", "/tmp/bad\nhome"); err == nil {
		t.Fatal("expected error for newline in WMUX_HOME")
	}
	if _, err := renderSystemdUnit("/usr/bin/wmux", "relative/home"); err == nil {
		t.Fatal("expected error for relative WMUX_HOME")
	}
	unitEsc, err := renderSystemdUnit(`/opt/my $bin/%dir/"wmux"`, `/tmp/home$1/%x`)
	if err != nil {
		t.Fatalf("renderSystemdUnit special chars: %v", err)
	}
	if !strings.Contains(unitEsc, `ExecStart="/opt/my $$bin/%%dir/\"wmux\"" daemon run`) {
		t.Fatalf("ExecStart escaping wrong:\n%s", unitEsc)
	}
	if !strings.Contains(unitEsc, `Environment="WMUX_HOME=/tmp/home$1/%%x"`) {
		t.Fatalf("Environment escaping wrong:\n%s", unitEsc)
	}

	// Reject --enable on print/remove.
	if err := run([]string{"daemon", "service", "print", "--enable"}, &out); err == nil {
		t.Fatal("expected error for --enable on print")
	}

	// 2. install writes 0600 file and remove deletes it cleanly.
	out.Reset()
	if err := run([]string{"daemon", "service", "install"}, &out); err != nil {
		t.Fatalf("daemon service install: %v %s", err, out.String())
	}
	unitPath := filepath.Join(xdg, "systemd", "user", "wmux.service")
	fi, err := os.Stat(unitPath)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("unit stat err=%v mode=%o, want 0600", err, fi.Mode().Perm())
	}

	out.Reset()
	if err := run([]string{"daemon", "service", "remove"}, &out); err != nil {
		t.Fatalf("daemon service remove: %v %s", err, out.String())
	}
	if _, err := os.Stat(unitPath); !os.IsNotExist(err) {
		t.Fatalf("expected unit file removed, stat err=%v", err)
	}

	// 3. Hand-written user unit (including 0-byte or unreadable) without marker is refused on both install and remove.
	os.WriteFile(unitPath, []byte("[Unit]\nDescription=custom\n"), 0o600)
	if err := run([]string{"daemon", "service", "install"}, &out); err == nil || !strings.Contains(err.Error(), "덮어쓰지") {
		t.Fatalf("expected refusal to overwrite user unit, got %v", err)
	}
	if err := run([]string{"daemon", "service", "remove"}, &out); err == nil || !strings.Contains(err.Error(), "생성한 유닛") {
		t.Fatalf("expected refusal to delete user unit, got %v", err)
	}
	// Empty 0-byte existing file also lacks marker -> must NOT be overwritten.
	os.WriteFile(unitPath, nil, 0o600)
	if err := run([]string{"daemon", "service", "install"}, &out); err == nil {
		t.Fatalf("expected refusal to overwrite 0-byte unmarked file")
	}
	// Unreadable existing file (0000) -> must fail instead of silently overwriting.
	if os.Geteuid() != 0 {
		os.Chmod(unitPath, 0o000)
		if err := run([]string{"daemon", "service", "install"}, &out); err == nil {
			os.Chmod(unitPath, 0o600)
			t.Fatalf("expected refusal when existing unit file is unreadable")
		}
		os.Chmod(unitPath, 0o600)
	}

	// 4. Symlink unit target is refused.
	realFile := filepath.Join(xdg, "real.service")
	os.WriteFile(realFile, []byte(systemdMarker+"\n"), 0o600)
	os.Remove(unitPath)
	os.Symlink(realFile, unitPath)
	if err := run([]string{"daemon", "service", "install"}, &out); err == nil || !strings.Contains(err.Error(), "심볼릭 링크") {
		t.Fatalf("expected symlink refusal on install, got %v", err)
	}
	if err := run([]string{"daemon", "service", "remove"}, &out); err == nil || !strings.Contains(err.Error(), "심볼릭 링크") {
		t.Fatalf("expected symlink refusal on remove, got %v", err)
	}
}

func TestMCPConfigAndEnglishLocaleCLI(t *testing.T) {
	t.Setenv(i18n.EnvVar, "en")
	var out bytes.Buffer
	if err := run([]string{"help"}, &out); err != nil {
		t.Fatalf("help en: %v", err)
	}
	if !strings.Contains(out.String(), "Human-Approved Multi-Agent Handoff") || !strings.Contains(out.String(), "mcp [config]") {
		t.Fatalf("unexpected en help:\n%s", out.String())
	}

	out.Reset()
	if err := run([]string{"version"}, &out); err != nil {
		t.Fatalf("version en: %v", err)
	}
	if !strings.Contains(out.String(), "Supported: macOS · Linux (systemd)") {
		t.Fatalf("unexpected en version:\n%s", out.String())
	}

	out.Reset()
	if err := writeMCPConfigSnippets(&out, "/opt/o'neil dir/wmux"); err != nil {
		t.Fatalf("writeMCPConfigSnippets: %v", err)
	}
	if !strings.Contains(out.String(), `claude mcp add wmux -- '/opt/o'\''neil dir/wmux' mcp`) {
		t.Fatalf("shell quoting wrong:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "~/.gemini/config/mcp_config.json") {
		t.Fatalf("antigravity config path wrong:\n%s", out.String())
	}
	// Verify JSON section is valid JSON.
	if idx := strings.Index(out.String(), "{\n"); idx >= 0 {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(out.String()[idx:]), &parsed); err != nil {
			t.Fatalf("antigravity JSON invalid: %v\n%s", err, out.String()[idx:])
		}
	} else {
		t.Fatalf("missing JSON snippet:\n%s", out.String())
	}
}

func TestMCPStdioServerEndToEndInsideAgent(t *testing.T) {
	w := newJoinWorld(t)
	a, b := w.servedAgent("A"), w.servedAgent("B")
	if out, err := w.cli("sharing", "on", "--tower", w.tower); err != nil {
		t.Fatalf("sharing on: %v %s", err, out)
	}
	if out, err := w.cli("automation", "resume", "--tower", w.tower); err != nil {
		t.Fatalf("resume: %v %s", err, out)
	}

	// Send MCP JSON-RPC session to agent A running `wmux mcp` on stdin/stdout.
	mcpInput := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"wmux_peers","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"wmux_handoff","arguments":{"to":"B","summary":"Implemented MCP","files":["cmd/wmux/mcp.go"],"verified":"go test -race"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"wmux_tell","arguments":{"to":"B","body":"ping","extra_bad":true}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"wmux_handoff","arguments":{"to":"B","for_instruction_id":"ins_1","body":"both"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"wmux_report","arguments":{"for_instruction_id":"ins_missing","summary":"done"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"wmux_receive","arguments":{"wait_seconds":999}}}`,
	}, "\n") + "\n"

	rawOut, code := a.runWithStdin(mcpInput, "mcp")
	if code != 0 {
		t.Fatalf("mcp exit=%d out=%s", code, rawOut)
	}
	lines := strings.Split(strings.TrimSpace(rawOut), "\n")
	if len(lines) != 7 {
		t.Fatalf("expected 7 JSON-RPC responses, got %d:\n%s", len(lines), rawOut)
	}

	// Collect responses by JSON-RPC id (since tools/call runs concurrently).
	byID := map[int]string{}
	for _, line := range lines {
		var hdr struct {
			ID int `json:"id"`
		}
		if err := json.Unmarshal([]byte(line), &hdr); err != nil {
			t.Fatalf("bad response %q: %v", line, err)
		}
		byID[hdr.ID] = line
	}

	// Helper to extract the JSON text inside MCP tools/call result.
	extractToolText := func(line string) (string, bool) {
		t.Helper()
		var env struct {
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil || len(env.Result.Content) == 0 {
			t.Fatalf("invalid tool response: %s (%v)", line, err)
		}
		return env.Result.Content[0].Text, env.Result.IsError
	}

	// id=2: wmux_peers lists B.
	peersText, isErr := extractToolText(byID[2])
	if isErr || !strings.Contains(peersText, `"alias":"B"`) {
		t.Fatalf("wmux_peers = (%s, err=%v)", peersText, isErr)
	}

	// id=3: structured wmux_handoff succeeds.
	hoText, isErr := extractToolText(byID[3])
	if isErr || !strings.Contains(hoText, `"ok":true`) || !strings.Contains(hoText, `"command":"handoff"`) {
		t.Fatalf("wmux_handoff = (%s, err=%v)", hoText, isErr)
	}

	// id=4: unknown field is strictly rejected with isError=true and invalid_args.
	badText, isErr := extractToolText(byID[4])
	if !isErr || !strings.Contains(badText, `"code":"invalid_args"`) {
		t.Fatalf("expected invalid_args on unknown field, got (%s, err=%v)", badText, isErr)
	}

	// id=5: mutual exclusion of to and for_instruction_id is rejected.
	bothText, isErr := extractToolText(byID[5])
	if !isErr || !strings.Contains(bothText, `"code":"invalid_args"`) {
		t.Fatalf("expected invalid_args on both to and for_instruction_id, got (%s, err=%v)", bothText, isErr)
	}

	// id=6: wmux_report for nonexistent instruction returns structured error.
	repText, isErr := extractToolText(byID[6])
	if !isErr || !strings.Contains(repText, `"ok":false`) {
		t.Fatalf("expected structured error for missing report target, got (%s, err=%v)", repText, isErr)
	}

	// id=7: wmux_receive wait_seconds > 600 rejected cleanly.
	recText, isErr := extractToolText(byID[7])
	if !isErr || !strings.Contains(recText, `"code":"invalid_args"`) {
		t.Fatalf("expected invalid_args for wait_seconds=999, got (%s, err=%v)", recText, isErr)
	}

	// Agent B receives the formatted structured handoff via wmux_inbox over MCP!
	inboxInput := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wmux_inbox","arguments":{}}}` + "\n"
	bOut, bCode := b.runWithStdin(inboxInput, "mcp")
	if bCode != 0 {
		t.Fatalf("b mcp inbox exit=%d out=%s", bCode, bOut)
	}
	inboxText, isErr := extractToolText(strings.TrimSpace(bOut))
	if isErr || !strings.Contains(inboxText, "Summary: Implemented MCP") || !strings.Contains(inboxText, "- cmd/wmux/mcp.go") {
		t.Fatalf("b wmux_inbox = (%s, err=%v)", inboxText, isErr)
	}
}
