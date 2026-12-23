package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const (
	threadA       = "019a0000-0000-7000-8000-00000000000a"
	threadB       = "019a0000-0000-7000-8000-00000000000b"
	threadOutside = "019a0000-0000-7000-8000-00000000000c"
)

// mcpCall is one tools/call line as Codex sends it: the calling conversation is in _meta.threadId.
func mcpCall(id int, thread, tool, args string) string {
	meta := ""
	if thread != "" {
		meta = fmt.Sprintf(`"_meta":{"callId":"exec-1","threadId":%q,"progressToken":%d},`, thread, id)
	}
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{%s"name":%q,"arguments":%s}}`+"\n", id, meta, tool, args)
}

// mcpText reads the tool result text of each response by request ID.
func mcpText(t *testing.T, out string) map[int]string {
	t.Helper()
	texts := map[int]string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var r struct {
			ID     int `json:"id"`
			Result struct {
				Content []struct{ Text string } `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &r); err != nil || len(r.Result.Content) != 1 {
			t.Fatalf("MCP response %q: %v", line, err)
		}
		texts[r.ID] = r.Result.Content[0].Text
	}
	return texts
}

// Codex runs MCP servers in its shared daemon: not below the caller's pane and without CODEX_THREAD_ID (issue #13).
func TestMCPFindsTheCodexSessionByTheThreadOfEachCall(t *testing.T) {
	t.Setenv("CODEX_THREAD_ID", "")
	w := newJoinWorld(t)
	w.pairedServedAgent("A", threadA)
	w.pairedServedAgent("B", threadB)
	if out, err := w.cli("sharing", "on", "--tower", w.tower); err != nil {
		t.Fatalf("sharing on: %v %s", err, out)
	}
	outside := func(lines ...string) map[int]string {
		t.Helper()
		var out bytes.Buffer
		if err := runWithIO([]string{"mcp"}, strings.NewReader(strings.Join(lines, "")), &out); err != nil {
			t.Fatalf("mcp: %v", err)
		}
		return mcpText(t, out.String())
	}
	got := outside(
		mcpCall(1, threadA, "wmux_peers", `{}`),
		mcpCall(2, threadB, "wmux_peers", `{}`),
		mcpCall(3, threadOutside, "wmux_peers", `{}`),
		mcpCall(4, "", "wmux_peers", `{}`),
		mcpCall(5, threadA, "wmux_tell", `{"to":"B","body":"MCP로 보냄"}`),
	)
	if !strings.Contains(got[1], `"alias":"B"`) || strings.Contains(got[1], `"alias":"A"`) {
		t.Errorf("A's peers: %s", got[1])
	}
	if !strings.Contains(got[2], `"alias":"A"`) || strings.Contains(got[2], `"alias":"B"`) {
		t.Errorf("B's peers: %s", got[2])
	}
	for _, id := range []int{3, 4} {
		if !strings.Contains(got[id], "not_member") {
			t.Errorf("call %d from outside the tower: %s", id, got[id])
		}
	}
	if !strings.Contains(got[5], `"ok":true`) {
		t.Errorf("tell: %s", got[5])
	}
	if inbox := outside(mcpCall(1, threadB, "wmux_inbox", `{}`))[1]; !strings.Contains(inbox, `"from":"A"`) || !strings.Contains(inbox, "MCP로 보냄") {
		t.Errorf("B's inbox: %s", inbox)
	}
}

// The shared Codex daemon runs below the Codex screen that started it. Commands of every other Codex session then
// run below that member too, and must not count as its own.
func TestSharedCodexDaemonDoesNotSpeakForTheMemberThatStartedIt(t *testing.T) {
	w := newJoinWorld(t)
	host := w.pairedServedAgent("A", threadA)
	w.pairedServedAgent("B", threadB)
	if out, err := w.cli("sharing", "on", "--tower", w.tower); err != nil {
		t.Fatalf("sharing on: %v %s", err, out)
	}
	out, code := host.runWithStdin(
		mcpCall(1, threadA, "wmux_peers", `{}`)+
			mcpCall(2, threadB, "wmux_peers", `{}`)+
			mcpCall(3, threadOutside, "wmux_peers", `{}`), "mcp")
	if code != 0 {
		t.Fatalf("mcp exit %d: %s", code, out)
	}
	got := mcpText(t, out)
	if !strings.Contains(got[1], `"alias":"B"`) {
		t.Errorf("the host's own call: %s", got[1])
	}
	if !strings.Contains(got[2], `"alias":"A"`) || strings.Contains(got[2], `"alias":"B"`) {
		t.Errorf("B's call was taken for the host's: %s", got[2])
	}
	if !strings.Contains(got[3], "not_member") {
		t.Errorf("a session outside the tower was taken for the host: %s", got[3])
	}
}
