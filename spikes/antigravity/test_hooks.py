from contextlib import contextmanager, ExitStack
import json
import os
import unittest
from pathlib import Path
import tempfile
from types import SimpleNamespace
from unittest.mock import patch

from hook_probe import collect, exact_command_allowed, field_at, loopback_endpoint, response_path, scoped_payload


class HookScopeTests(unittest.TestCase):
    @contextmanager
    def bridge_collector(self):
        with tempfile.TemporaryDirectory() as temporary, ExitStack() as stack:
            root = Path(temporary).resolve()
            cid = "11111111-1111-4111-8111-111111111111"
            state = root / "owner.json"
            state.write_text(json.dumps({"pid": os.getppid(), "start": "owned-start", "conversation_id": cid,
                                         "bridge_socket": str(root / "b.sock")}))
            env = {"ANTIGRAVITY_CONVERSATION_ID": cid, "ANTIGRAVITY_LS_ADDRESS": "127.0.0.1:43110",
                   "ANTIGRAVITY_CSRF_TOKEN": "synthetic-only", "ANTIGRAVITY_AGENTAPI_EXE": "/owned/helper"}
            stack.enter_context(patch.dict(os.environ, env, clear=True))
            stack.enter_context(patch("hook_probe.Path.cwd", return_value=root))
            stack.enter_context(patch("hook_probe.subprocess.check_output", return_value="owned-start"))
            stack.enter_context(patch("hook_probe.subprocess.run", return_value=SimpleNamespace(stdout="n127.0.0.1:43110\n")))
            request = stack.enter_context(patch("hook_probe.urllib.request.urlopen"))
            response = request.return_value.__enter__.return_value
            response.status = 200
            response.read.return_value = json.dumps({"trajectory": {"cascadeId": cid, "steps": []}}).encode()
            starter = stack.enter_context(patch("hook_probe.start_bridge"))
            args = SimpleNamespace(state=str(state), event="CommandChild", project=str(root),
                                   output=str(root / "events.jsonl"), command_child=True)
            yield args, request, response, starter

    def test_bridge_environment_mismatch_is_rejected_before_rpc_or_worker(self):
        for value in (None, "22222222-2222-4222-8222-222222222222"):
            with self.subTest(value=value), self.bridge_collector() as (args, request, unused, starter):
                if value is None:
                    os.environ.pop("ANTIGRAVITY_CONVERSATION_ID")
                else:
                    os.environ["ANTIGRAVITY_CONVERSATION_ID"] = value
                with self.assertRaisesRegex(ValueError, "^bridge_environment_conversation_mismatch$"):
                    collect(args)
                request.assert_not_called()
                starter.assert_not_called()
                self.assertFalse(Path(args.output).exists())

    def test_bridge_http_success_with_unbound_or_unreadable_trajectory_never_starts_worker(self):
        wrong = {"trajectory": {"cascadeId": "22222222-2222-4222-8222-222222222222", "steps": []}}
        for body in (json.dumps(wrong).encode(), b"{}", b"[]", b"null", b"{", b" " * ((2 << 20) + 1),
                     b'{"trajectory":{"cascadeId":"11111111-1111-4111-8111-111111111111","steps":{}}}'):
            with self.subTest(body_length=len(body)), self.bridge_collector() as (args, request, response, starter):
                response.read.return_value = body
                with self.assertRaisesRegex(ValueError, "^bridge_requires_owned_authenticated_local_rpc$"):
                    collect(args)
                request.assert_called_once()
                starter.assert_not_called()
                self.assertFalse(Path(args.output).exists())

    def test_response_field_uses_primary_reply_and_rejects_conflicting_rendering(self):
        step = {"type": "CORTEX_STEP_TYPE_PLANNER_RESPONSE", "plannerResponse": {"response": "DONE", "thinking": "other"}}
        path = response_path([step], "DONE")
        self.assertEqual(("plannerResponse", "response"), path)
        self.assertEqual("DONE", field_at(step, path))
        self.assertEqual("", field_at({}, path))
        changed = {"type": step["type"], "plannerResponse": {"response": "DONE", "thinking": "DONE", "modifiedResponse": "DONE"}}
        self.assertEqual(path, response_path([changed], "DONE"))
        changed["plannerResponse"]["modifiedResponse"] = "different"
        with self.assertRaises(RuntimeError):
            response_path([changed], "DONE")
        with self.assertRaises(RuntimeError):
            response_path([step, step], "DONE")
        with self.assertRaises(RuntimeError):
            response_path([{"type": step["type"], "plannerResponse": {"thinking": "DONE"}}], "DONE")
    def test_rejects_remote_or_credentialed_addresses(self):
        self.assertEqual(("http://127.0.0.1:1234", 1234), loopback_endpoint("127.0.0.1:1234"))
        for address in ("https://127.0.0.1:1234", "http://remote:1234", "http://user:secret@127.0.0.1:1234",
                        "http://127.0.0.1:1234/path", "http://127.0.0.1:1234?token=secret", "127.0.0.1:bad"):
            self.assertIsNone(loopback_endpoint(address))

    def test_requires_exact_workspace_and_conversation_id(self):
        payload = {"conversationId": "11111111-1111-4111-8111-111111111111", "workspacePaths": ["/owned"]}
        self.assertTrue(scoped_payload(payload, Path("/owned")))
        self.assertFalse(scoped_payload(payload, Path("/other")))
        self.assertFalse(scoped_payload(dict(payload, workspacePaths=["/owned", "/other"]), Path("/owned")))
        self.assertFalse(scoped_payload(dict(payload, conversationId="bad"), Path("/owned")))

    def test_command_gate_rejects_other_tools_paths_or_extra_shell_commands(self):
        def payload(command="owned-command", cwd="/owned", name="run_command"):
            return {"toolCall": {"name": name, "args": {"CommandLine": command, "Cwd": cwd}}}
        self.assertTrue(exact_command_allowed(payload(), "owned-command", Path("/owned")))
        for value in (payload("owned-command; other"), payload(cwd="/other"), payload(name="read_file"), {"toolCall": None}):
            self.assertFalse(exact_command_allowed(value, "owned-command", Path("/owned")))
        for field, value in (("RequestedTerminalID", "other-terminal"), ("RunPersistent", True)):
            changed = payload()
            changed["toolCall"]["args"][field] = value
            self.assertFalse(exact_command_allowed(changed, "owned-command", Path("/owned")))
        defaulted = {"workspacePaths": ["/owned"], "toolCall": {"name": "run_command", "args": {"CommandLine": "'owned-command'"}}}
        self.assertTrue(exact_command_allowed(defaulted, "owned-command", Path("/owned")))
        self.assertFalse(exact_command_allowed(dict(defaulted, workspacePaths=["/other"]), "owned-command", Path("/owned")))
        for command in ("owned-command && other", "$(owned-command)", "owned-command > output", "`owned-command`", "owned-command extra"):
            changed = {"workspacePaths": ["/owned"], "toolCall": {"name": "run_command", "args": {"CommandLine": command}}}
            self.assertFalse(exact_command_allowed(changed, "owned-command", Path("/owned")))


if __name__ == "__main__":
    unittest.main()
