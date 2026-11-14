import json
import contextlib
import io
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch
import uuid

from binding import BindingError
from codex_fixture_hook import append_event, collect, main as hook_main
from codex_hooks_probe import OwnedRPC, observe_shared_daemon, trust_config
from codex_hooks_runtime import owned_metadata, runtime_probe


class CodexHookTests(unittest.TestCase):
    def test_private_server_only_monitors_a_different_shared_daemon_version(self):
        version = {"status":"running", "socketPath":"/owned/socket", "cliVersion":"0.167.2", "appServerVersion":"0.169.0"}
        with patch("codex_hooks_probe.subprocess.run", return_value=Mock(returncode=0, stdout=json.dumps(version))) as run, \
                patch("codex_hooks_probe.endpoint_owner", return_value={"pid":42}) as owner:
            self.assertEqual((version, {"pid":42}), observe_shared_daemon(Path("/codex")))
            self.assertEqual(["/codex", "app-server", "daemon", "version"], run.call_args.args[0])
            self.assertEqual(1, run.call_count)
            owner.assert_called_once_with("/owned/socket")

    def test_prompt_guard_blocks_even_when_metadata_cannot_be_collected(self):
        output = io.StringIO()
        arguments = ["hook", "--project", str(Path.cwd()), "--owner", "42", "--started", "started",
                     "--output", "/unused", "--role", "guard"]
        with patch("sys.argv", arguments), patch("sys.stdin", Mock(buffer=Mock(read=Mock(return_value=b"{}")))), \
                patch("codex_fixture_hook.append_event"), contextlib.redirect_stdout(output), contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(0, hook_main())
        self.assertEqual("block", json.loads(output.getvalue())["decision"])

    def test_rpc_cannot_submit_models_login_shells_or_access_foreign_threads(self):
        client = OwnedRPC.__new__(OwnedRPC)
        client.threads, client.process = {"owned"}, Mock()
        for method in ("turn/start", "turn/steer", "thread/shellCommand", "account/login/start", "thread/queue/add", "thread/read"):
            with self.subTest(method=method), self.assertRaises(BindingError):
                client.call(method, {})
        for method in ("thread/resume", "hooks/list"):
            with self.assertRaisesRegex(BindingError, "hook_probe_thread_out_of_scope"):
                client.call(method, {"threadId":"foreign"})
        for params in ({"threadId":"foreign", "command":"/usr/bin/true", "timeoutMs":1000},
                       {"threadId":"owned", "command":"echo unsafe", "timeoutMs":1000},
                       {"threadId":"owned", "command":"/usr/bin/true"}):
            with self.assertRaises(BindingError):
                client.call("thread/shellCommand", params)
        client.process.stdin.write.assert_not_called()

    def test_hash_trust_config_preserves_one_exact_json_key_and_does_not_add_bypass(self):
        key = '/owned/hook.with.dots:session_start:0:0'
        config = trust_config([{"key":key}], {key:"sha256:reviewed", "foreign":"other"}, enabled=False)
        self.assertEqual({"hooks":{"state":{key:{"trusted_hash":"sha256:reviewed", "enabled":False}}}}, config)

    def test_owned_metadata_requires_exact_commands_source_and_hash(self):
        row = {"key":"owned", "sourcePath":"/owned/hooks.json", "command":"safe", "source":"project",
               "handlerType":"command", "isManaged":False, "currentHash":"sha256:"+"a"*64}
        response = lambda rows:{"data":[{"errors":[], "hooks":rows}]}
        self.assertEqual([row], owned_metadata(response([row]), Path("/owned/hooks.json"), ["safe"]))
        for change in ({"command":"different"}, {"source":"user"}, {"isManaged":True},
                       {"currentHash":"sha256:invalid"}, {"handlerType":"prompt"}):
            with self.subTest(change=change), self.assertRaises(BindingError):
                owned_metadata(response([dict(row, **change)]), Path("/owned/hooks.json"), ["safe"])
        with self.assertRaises(BindingError):
            owned_metadata(response([row,row]), Path("/owned/hooks.json"), ["safe","safe"])

    def test_hook_payload_requires_native_id_project_source_and_actual_server_chain(self):
        payload = {"session_id":str(uuid.uuid4()), "hook_event_name":"SessionStart", "cwd":str(Path.cwd()), "source":"startup"}
        with patch("codex_fixture_hook.subprocess.check_output", return_value="started\n"), patch("codex_fixture_hook.assert_descendant") as proof:
            self.assertTrue(collect(payload, str(Path.cwd()), 42, "started", "wmux", "v1")["caller_descendant_verified"])
            self.assertEqual(2, proof.call_count)
            for change in ({"session_id":None}, {"agent_id":"child"}, {"cwd":"/other"}, {"source":"unknown"}):
                with self.subTest(change=change), self.assertRaises(BindingError):
                    collect(dict(payload, **change), str(Path.cwd()), 42, "started", "wmux", "v1")
        with patch("codex_fixture_hook.subprocess.check_output", return_value="changed\n"), self.assertRaises(BindingError):
            collect(payload, str(Path.cwd()), 42, "started", "wmux", "v1")
        with patch("codex_fixture_hook.subprocess.check_output", return_value="started\n"), patch("codex_fixture_hook.assert_descendant", side_effect=BindingError("wrong_chain")), self.assertRaises(BindingError):
            collect(payload, str(Path.cwd()), 42, "started", "wmux", "v1")

    def test_hook_log_preserves_symlink_and_rejects_short_write(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            original = root/"original"
            original.write_text("preserve")
            link = root/"events"
            link.symlink_to(original)
            with self.assertRaises(OSError):
                append_event(link, {"event":"SessionStart"})
            self.assertEqual("preserve", original.read_text())
            with patch("codex_fixture_hook.os.write", return_value=1), self.assertRaisesRegex(BindingError, "owned_hook_short_write"):
                append_event(root/"partial", {"event":"SessionStart"})

    def test_existing_project_configuration_is_never_replaced(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root/".codex").mkdir()
            existing = root/".codex/hooks.json"
            existing.write_text("existing")
            rpc = Mock()
            with self.assertRaisesRegex(BindingError, "hook_fixture_project_config_already_exists"):
                runtime_probe(rpc, root, root, [], {}, trust_config)
            rpc.call.assert_not_called()
            self.assertEqual("existing", existing.read_text())


if __name__ == "__main__":
    unittest.main()
