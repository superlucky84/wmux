import contextlib
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from antigravity_hook_runtime_probe import cleanup_runtime_fixture, invocation_evidence, runtime_rows
from antigravity_restart_probe import owned_hook_rows
from binding import BindingError, PaneIdentity
import antigravity_session_command as command


class AntigravityRuntimeTests(unittest.TestCase):
    def setUp(self):
        self.pane = PaneIdentity("/tmp/owned.sock", 1, 2, 301, "server-start", "%0", 302, "pane-start", "/owned")
        self.cid = "11111111-2222-4333-8444-555555555555"
        self.prompt = "WMUX_HOOK_RUNTIME_GATE_TEST"

    def row(self, event, role="guard", **extra):
        return {"event": event, "role": role, "pid": self.pane.pid,
                "process_started": self.pane.process_started, "project": self.pane.project,
                "conversation_id": self.cid, "owned_process_chain": True, "observed_ns": 1,
                "last_user_input_sha256": hashlib.sha256(self.prompt.encode()).hexdigest(), **extra}

    def terminal(self):
        return [self.row("PreInvocation", invocationNum=0),
                self.row("Stop", fullyIdle=True, terminationReason="TERMINAL_CUSTOM_HOOK")]

    def test_absence_requires_matching_gate_and_terminal_stop(self):
        rows = self.terminal()
        self.assertIsNone(invocation_evidence(rows[:1], self.pane, self.prompt, ("guard",)))
        self.assertIsNone(invocation_evidence(rows[1:], self.pane, self.prompt, ("guard",)))
        self.assertTrue(invocation_evidence(rows, self.pane, self.prompt, ("guard",))["gate_before_model"])
        for key, changed in (("pid", 999), ("process_started", "different"), ("project", "/other"),
                             ("last_user_input_sha256", "old-input")):
            self.assertIsNone(invocation_evidence([{**row, key: changed} for row in rows],
                                                  self.pane, self.prompt, ("guard",)))

    def test_mixed_cid_nonidle_or_model_event_is_rejected(self):
        rows = self.terminal()
        for changes in ({"conversation_id": "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"},
                        {"fullyIdle": False}, {"terminationReason": "other"}, {"owned_process_chain": False}):
            with self.assertRaises(BindingError):
                invocation_evidence([rows[0], {**rows[1], **changes}], self.pane, self.prompt, ("guard",))
        with self.assertRaisesRegex(BindingError, "unexpected_model_invocation"):
            invocation_evidence(rows + [self.row("PostInvocation")], self.pane, self.prompt, ("guard",))

    def test_disabled_or_duplicate_observer_does_not_pass(self):
        rows = self.terminal()
        self.assertIsNone(invocation_evidence(rows, self.pane, self.prompt, ("guard", "owned")))
        self.assertIsNone(invocation_evidence(rows + [self.row("Stop", "owned")], self.pane, self.prompt, ("guard",)))
        with self.assertRaisesRegex(BindingError, "guarded_invocation_not_unique"):
            invocation_evidence(rows + rows, self.pane, self.prompt, ("guard",))

    def test_runtime_menu_diagnostics_do_not_capture_other_groups(self):
        visible = "account@example.invalid\n[wmux-runtime-guard] guard (workspace) [on/off]\n[user] private (global)"
        self.assertEqual(set(owned_hook_rows(visible, "wmux-runtime")), {"wmux-runtime-guard"})

    def test_collector_saves_only_bound_metadata_and_hash(self):
        payload = {"workspacePaths": ["/owned"], "conversationId": self.cid, "lastUserInput": self.prompt,
                   "invocationNum": 0, "executionNum": True, "fullyIdle": True,
                   "terminationReason": "TERMINAL_CUSTOM_HOOK", "private": "do-not-save"}
        with patch.object(command, "read_private", return_value={"pane": self.pane.__dict__}), \
                patch.object(command, "assert_descendant"), \
                patch.object(command.subprocess, "check_output", return_value=self.pane.process_started), \
                patch.object(command, "append_event") as record, \
                patch.object(command.sys, "stdin", io.StringIO(json.dumps(payload))), \
                patch.dict(os.environ, {"ANTIGRAVITY_CONVERSATION_ID": self.cid,
                                       "ANTIGRAVITY_CSRF_TOKEN": "do-not-save"}, clear=True), \
                contextlib.redirect_stdout(io.StringIO()) as output:
            command.hook(Path("/unused/owner"), Path("/unused/events"), "PreInvocation", "guard")
        saved = record.call_args.args[1]
        self.assertEqual(saved["last_user_input_sha256"], hashlib.sha256(self.prompt.encode()).hexdigest())
        self.assertTrue(saved["environment_conversation_matches"])
        self.assertNotIn("executionNum", saved)
        self.assertNotIn(self.prompt, json.dumps(saved))
        self.assertNotIn("do-not-save", json.dumps(saved))
        self.assertEqual(json.loads(output.getvalue())["terminationBehavior"], "terminate")

    def test_guard_terminates_when_event_write_fails(self):
        payload = {"workspacePaths": ["/owned"], "conversationId": self.cid}
        with patch.object(command, "read_private", return_value={"pane": self.pane.__dict__}), \
                patch.object(command, "assert_descendant"), \
                patch.object(command.subprocess, "check_output", return_value=self.pane.process_started), \
                patch.object(command, "append_event", side_effect=OSError("unavailable")), \
                patch.object(command.sys, "stdin", io.StringIO(json.dumps(payload))), \
                contextlib.redirect_stdout(io.StringIO()) as output, self.assertRaises(OSError):
            command.hook(Path("/unused/owner"), Path("/unused/events"), "PreInvocation", "guard")
        self.assertEqual(json.loads(output.getvalue())["terminationBehavior"], "terminate")

    def test_partial_or_invalid_log_never_counts_as_complete(self):
        with tempfile.TemporaryDirectory() as root:
            path = Path(root) / "events"
            for body in (b'{"event":"Stop"}', b'[]\n', b'{broken}\n'):
                path.write_bytes(body)
                with self.assertRaises((BindingError, ValueError)):
                    runtime_rows(path)

    def test_log_or_server_failure_does_not_skip_hook_restoration(self):
        with tempfile.TemporaryDirectory() as root:
            events, statuses, hook_path = (Path(root) / name for name in ("events", "statuses", "hooks"))
            events.write_bytes(b'{"event":"Stop"}')
            statuses.write_bytes(b'{}\n')
            hook_path.write_bytes(b"installed")
            def tmux(*args):
                self.assertEqual(args, ("kill-server",))
                raise subprocess.TimeoutExpired("tmux", 1)
            report = {"status": "cold_hook_runtime_verified"}
            cleanup_runtime_fixture(report, tmux, events, statuses, hook_path, b"original", b"installed", False)
            self.assertEqual(hook_path.read_bytes(), b"original")
            self.assertEqual(report["status"], "unverified")
            self.assertTrue(report["project_hooks_restored"])
            self.assertEqual({row["stage"] for row in report["cleanup_errors"]}, {"hook_events", "server"})


if __name__ == "__main__":
    unittest.main()
