from dataclasses import asdict
import json
import io
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import uuid

from binding import BindingError, Membership, NativeIdentity, PaneIdentity, make_binding
import fixture_hook
from session_command import assert_descendant, read_private, request_intent, write_result


class SessionCommandTests(unittest.TestCase):
    def setUp(self):
        self.member = Membership(str(uuid.uuid4()), str(uuid.uuid4()), 1, True)
        self.pane = PaneIdentity("/owned/socket", 1, 2, 40, "start", "%0", 42, "start", "/project")
        self.native = NativeIdentity("claude", str(uuid.uuid4()), 42, "start", "/project", "claude_pid_registry", (1, 3))
        self.binding = make_binding(self.member, self.pane, self.native)

    def test_real_ancestry_is_required_even_with_matching_tmux_environment(self):
        with patch("session_command.os.getpid", return_value=100), patch("session_command.parent_pid", side_effect={100: 90, 90: 1}.__getitem__):
            with self.assertRaisesRegex(BindingError, "^caller_not_in_native_process_tree$"):
                assert_descendant(42)
        with patch("session_command.os.getpid", return_value=100), patch("session_command.parent_pid", side_effect={100: 90, 90: 42}.__getitem__):
            assert_descendant(42)

    def test_join_leave_recheck_current_membership_and_native_before_ack(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            membership, request = root / "member.json", root / "request.json"
            write_result(membership, asdict(self.member))
            write_result(request, {"fixture_only": True, "request_id": str(uuid.uuid4()),
                                   "membership_file": str(membership), "binding": asdict(self.binding)})
            with patch("session_command.caller_pane", return_value=self.pane), patch("session_command.read_claude_identity", return_value=self.native) as native:
                for action in ("join", "leave"):
                    self.assertEqual("intent_verified", request_intent(request, action)["status"])
                membership.write_text(json.dumps(dict(asdict(self.member), active=False, epoch=2)))
                native.reset_mock()
                with self.assertRaisesRegex(BindingError, "^membership_inactive$"):
                    request_intent(request, "join")
                native.assert_not_called()

    def test_request_symlink_and_nonprivate_file_are_rejected_without_modification(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            target, link = root / "target", root / "link"
            target.write_text("{}")
            target.chmod(0o644)
            link.symlink_to(target)
            with self.assertRaises(OSError):
                read_private(link)
            with self.assertRaisesRegex(BindingError, "^fixture_file_not_private$"):
                read_private(target)
            self.assertEqual("{}", target.read_text())

    def test_existing_result_is_never_overwritten(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "result"
            write_result(path, {"preserve": True})
            with self.assertRaises(FileExistsError):
                write_result(path, {"preserve": False})
            self.assertEqual({"preserve": True}, read_private(path))

    def test_prompt_gate_blocks_even_when_caller_metadata_cannot_be_recorded(self):
        payload = {"hook_event_name": "UserPromptSubmit", "session_id": self.native.native_id, "cwd": "/project"}
        with tempfile.TemporaryDirectory() as temporary:
            result = io.StringIO()
            arguments = ["fixture_hook.py", "--role", "guard", "--project", "/project", "--output", temporary + "/events"]
            with patch("sys.argv", arguments), patch("sys.stdin") as stdin, patch("sys.stdout", result), patch(
                    "fixture_hook.caller_pane", side_effect=BindingError("caller_tmux_unavailable")):
                stdin.buffer = io.BytesIO(json.dumps(payload).encode())
                fixture_hook.main()
            self.assertEqual("block", json.loads(result.getvalue())["decision"])
            self.assertFalse((Path(temporary) / "events").exists())

    def test_passive_hook_records_no_other_project_or_subagent_metadata(self):
        for extra in ({"cwd": "/other"}, {"agent_id": "fixture-child"}):
            payload = dict({"hook_event_name": "SessionStart", "session_id": self.native.native_id, "cwd": "/project"}, **extra)
            arguments = ["fixture_hook.py", "--role", "wmux", "--project", "/project", "--output", "/unused"]
            with patch("sys.argv", arguments), patch("sys.stdin") as stdin, patch("fixture_hook.caller_pane") as caller:
                stdin.buffer = io.BytesIO(json.dumps(payload).encode())
                fixture_hook.main()
            caller.assert_not_called()


if __name__ == "__main__":
    unittest.main()
