import unittest
from hooks import summarize, background_gate, true_once_gate


class HookScopeTest(unittest.TestCase):
    def test_rejects_other_session_cwd_subagent_and_unknown_event(self):
        base = {"session_id": "fixture", "cwd": "/tmp/wmux-hook-test", "hook_event_name": "Stop"}
        for changes in ({"session_id": "other"}, {"cwd": "/tmp/other"}, {"cwd": "relative"},
                        {"agent_id": "child"}, {"hook_event_name": "FutureEvent"}):
            with self.subTest(changes=changes):
                self.assertIsNone(summarize(dict(base, **changes), "fixture", base["cwd"], "1"))

    def test_keeps_missing_background_state_unknown_and_drops_raw_text(self):
        payload = {"session_id": "fixture", "cwd": "/tmp/wmux-hook-test", "hook_event_name": "Stop",
                   "last_assistant_message": "private response", "token": "private token",
                   "message": "private notification", "transcript_path": "/secret"}
        result = summarize(payload, "fixture", payload["cwd"], "1")
        self.assertIsNone(result["background_tasks_count"])
        self.assertIsNone(result["session_crons_count"])
        self.assertNotIn("private", str(result))
        self.assertNotIn("transcript_path", result)
        self.assertEqual(64, len(result["last_assistant_message_sha256"]))
        payload.update(background_tasks=[{"command": "private command"}], session_crons=[])
        result = summarize(payload, "fixture", payload["cwd"], "2")
        self.assertEqual(1, result["background_tasks_count"])
        self.assertEqual(0, result["session_crons_count"])
        self.assertNotIn("private", str(result))

    def test_failure_type_and_background_metadata_exclude_free_text(self):
        payload = {"session_id": "fixture", "cwd": "/tmp/wmux-hook-test", "hook_event_name": "StopFailure",
                   "error": "invalid_request", "error_details": "private detail", "last_assistant_message": "private error"}
        result = summarize(payload, "fixture", payload["cwd"], "1")
        self.assertEqual("invalid_request", result["error_type"])
        self.assertNotIn("private", str(result))
        payload.update(error="private unknown error")
        self.assertEqual("unknown", summarize(payload, "fixture", payload["cwd"], "1")["error_type"])
        payload.update(hook_event_name="Stop", background_tasks=[{"id": "task-1", "type": "shell", "status": "running", "command": "private command"}])
        self.assertEqual([{"id": "task-1", "type": "shell", "status": "running"}],
                         summarize(payload, "fixture", payload["cwd"], "1")["background_tasks"])

    def test_background_gate_rejects_other_commands_and_foreground_execution(self):
        expected = "python3 fixture.py owned-nonce"
        payload = {"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": {"command": expected, "run_in_background": True}}
        self.assertEqual("allow", background_gate(payload, expected)["hookSpecificOutput"]["permissionDecision"])
        for command, background in ((expected + "; echo other", True), ("other command", True), (expected, False), (expected, "true")):
            payload["tool_input"] = {"command": command, "run_in_background": background}
            self.assertEqual("deny", background_gate(payload, expected)["hookSpecificOutput"]["permissionDecision"])

    def test_true_permission_gate_never_auto_allows_and_denies_repeats_or_other_commands(self):
        payload = {"tool_name": "Bash", "tool_input": {"command": "/usr/bin/true"}}
        self.assertEqual("ask", true_once_gate(payload, True)["hookSpecificOutput"]["permissionDecision"])
        self.assertEqual("deny", true_once_gate(payload, False)["hookSpecificOutput"]["permissionDecision"])
        for changes in ({"command": "/usr/bin/true; echo other"}, {"command": "true"},
                        {"command": "/usr/bin/true", "run_in_background": True},
                        {"command": "/usr/bin/true", "run_in_background": "false"}):
            self.assertEqual("deny", true_once_gate(dict(payload, tool_input=changes), True)["hookSpecificOutput"]["permissionDecision"])
        self.assertEqual("deny", true_once_gate(dict(payload, tool_name="Read"), True)["hookSpecificOutput"]["permissionDecision"])


if __name__ == "__main__":
    unittest.main()
