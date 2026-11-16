import contextlib
import io
import json
from pathlib import Path
import unittest
from unittest.mock import patch

from binding import BindingError, PaneIdentity
import antigravity_session_command as command


class AntigravityShellIdentityTests(unittest.TestCase):
    def setUp(self):
        self.pane = PaneIdentity("/tmp/owned.sock", 1, 2, 301, "server-start", "%0", 302, "pane-start", "/owned")
        self.cid = "11111111-2222-4333-8444-555555555555"

    def test_no_cid_does_not_use_owner_or_rpc(self):
        facts = {}
        with patch.object(command.subprocess, "run") as processes:
            with self.assertRaisesRegex(BindingError, "shell_current_conversation_unavailable"):
                command.shell_identity(self.pane, {}, facts)
        processes.assert_not_called()
        self.assertFalse(any(facts["environment_fields_present"].values()))

    def test_missing_connection_stops_before_rpc(self):
        with patch.object(command.urllib.request, "build_opener") as opener:
            with self.assertRaisesRegex(BindingError, "shell_local_connection_unavailable"):
                command.shell_identity(self.pane, {"ANTIGRAVITY_CONVERSATION_ID": self.cid})
        opener.assert_not_called()

    def test_partial_port_does_not_establish_ownership(self):
        env = {"ANTIGRAVITY_CONVERSATION_ID": self.cid, "ANTIGRAVITY_LS_ADDRESS": "127.0.0.1:2345",
               "ANTIGRAVITY_CSRF_TOKEN": "fixture-memory-only"}
        with patch.object(command.subprocess, "run") as process, patch.object(command.urllib.request, "build_opener") as opener:
            process.return_value.returncode = 0
            process.return_value.stdout = "p302\nn127.0.0.1:12345\n"
            with self.assertRaisesRegex(BindingError, "shell_local_endpoint_not_owned"):
                command.shell_identity(self.pane, env)
        opener.assert_not_called()

    def test_rpc_must_return_this_conversation_and_bounded_steps(self):
        env = {"ANTIGRAVITY_CONVERSATION_ID": self.cid, "ANTIGRAVITY_LS_ADDRESS": "127.0.0.1:2345",
               "ANTIGRAVITY_CSRF_TOKEN": "fixture-memory-only"}
        with patch.object(command.subprocess, "run") as process, patch.object(command.urllib.request, "build_opener") as opener:
            process.return_value.returncode = 0
            process.return_value.stdout = "p302\nn127.0.0.1:2345\n"
            response = opener.return_value.open.return_value.__enter__.return_value
            response.status = 200
            response.read.return_value = json.dumps({"trajectory": {"cascadeId": "wrong", "steps": []}}).encode()
            with self.assertRaisesRegex(ValueError, "bridge_response_not_owned_trajectory"):
                command.shell_identity(self.pane, env)
            response.read.return_value = json.dumps({"trajectory": {"cascadeId": self.cid, "steps": []}}).encode()
            facts = {}
            native = command.shell_identity(self.pane, env, facts)
            self.assertEqual(native.native_id, self.cid)
            self.assertEqual(facts["rpc_step_count"], 0)
            self.assertNotIn("fixture-memory-only", json.dumps(facts))
            response.read.return_value = b" " * ((2 << 20) + 1)
            with self.assertRaisesRegex(BindingError, "shell_rpc_response_too_large"):
                command.shell_identity(self.pane, env)

    def test_current_pane_must_match_owner_after_ancestry_check(self):
        owner = {"pane": self.pane.__dict__}
        with patch.object(command, "caller_pane", return_value=self.pane):
            self.assertEqual(command.owned_pane(owner), self.pane)
        with patch.object(command, "caller_pane", side_effect=BindingError("caller_not_in_native_process_tree")):
            with self.assertRaisesRegex(BindingError, "caller_not_in_native_process_tree"):
                command.owned_pane(owner)

    def test_gate_still_terminates_when_metadata_read_fails(self):
        output = io.StringIO()
        with patch.object(command, "read_private", side_effect=OSError("fixture unavailable")):
            with contextlib.redirect_stdout(output), self.assertRaises(OSError):
                command.hook(Path("/unused/owner"), Path("/unused/events"), "PreInvocation", "guard")
        self.assertEqual(json.loads(output.getvalue())["terminationBehavior"], "terminate")

    def test_fixture_group_edits_preserve_later_user_groups_and_conflicts(self):
        owned = {"SessionStart": [{"type": "command", "command": "fixture-owned"}]}
        baseline = {"user": {"enabled": False}, "other-key": {"preserve": True}}
        configured = command.edit_group(baseline, "owned", owned, True)
        self.assertEqual(command.edit_group(configured, "owned", owned, True), configured)
        configured["later-user"] = {"SessionStart": []}
        removed = command.edit_group(configured, "owned", owned, False)
        self.assertEqual(set(removed), {"user", "other-key", "later-user"})
        configured["owned"] = {"enabled": False, **owned}
        for install in (True, False):
            with self.assertRaisesRegex(BindingError, "fixture_owned_hook_changed"):
                command.edit_group(configured, "owned", owned, install)
        self.assertFalse(configured["owned"]["enabled"])

    def test_statusline_records_empty_cid_without_account_or_conversation_data(self):
        payload = {"cwd": "/owned", "conversation_id": "", "session_id": "", "agent_state": "idle",
                   "email": "fixture-private", "conversation_title": "fixture-private", "quota": {"fixture-private": 1}}
        with patch.object(command, "read_private", return_value={}), patch.object(command, "owned_pane", return_value=self.pane), \
                patch.object(command, "append_event") as record, patch.object(command.sys, "stdin", io.StringIO(json.dumps(payload))), \
                contextlib.redirect_stdout(io.StringIO()):
            command.statusline(Path("/unused/owner"), Path("/unused/status"))
        saved = record.call_args.args[1]
        self.assertIsNone(saved["conversation_id"])
        self.assertTrue(saved["session_id_matches"])
        self.assertNotIn("fixture-private", json.dumps(saved))

    def test_hook_menu_navigation_uses_remembered_selection(self):
        from antigravity_session_flow_probe import preinvocation_navigation
        self.assertEqual(preinvocation_navigation(" Hooks\n > PreToolUse  Before tool execution\n"), ["Down", "Down"])
        self.assertEqual(preinvocation_navigation(" Hooks\n > PreInvocation  Before model\n"), [])
        self.assertEqual(preinvocation_navigation(" Hooks\n > Stop  After execution\n"), ["Up", "Up"])
        with self.assertRaisesRegex(BindingError, "native_hook_menu_selection_unverified"):
            preinvocation_navigation(" > PreInvocation  first\n > Stop  second\n")


if __name__ == "__main__":
    unittest.main()
