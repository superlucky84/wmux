import unittest
from pathlib import Path
from hook_probe import exact_command_allowed, field_at, loopback_endpoint, response_path, scoped_payload


class HookScopeTests(unittest.TestCase):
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
