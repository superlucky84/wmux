from contextlib import redirect_stdout
import io
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import hook_probe
from local_bridge import socket_identity


class HookCleanupTests(unittest.TestCase):
    def test_process_lookup_failure_is_distinct_from_a_stopped_or_unverified_worker(self):
        for result, expected in ((subprocess.CompletedProcess([], 1, stdout="", stderr="failed"), RuntimeError),
                                 (subprocess.CompletedProcess([], 0, stdout="", stderr=""), RuntimeError),
                                 (subprocess.CompletedProcess([], 0, stdout="S unrelated-command", stderr=""), "unverified"),
                                 (subprocess.CompletedProcess([], 0, stdout="Z defunct", stderr=""), "stopped")):
            with self.subTest(expected=expected), patch("hook_probe.os.kill") as send_signal, \
                    patch("hook_probe.subprocess.run", return_value=result):
                if expected is RuntimeError:
                    with self.assertRaises(RuntimeError):
                        hook_probe.bridge_process_state(43210, Path("/owned/state"))
                else:
                    self.assertEqual(expected, hook_probe.bridge_process_state(43210, Path("/owned/state")))
                self.assertEqual(2 if expected is RuntimeError else 1, send_signal.call_count)
                self.assertTrue(all(call.args == (43210, 0) for call in send_signal.call_args_list))
        with patch("hook_probe.os.kill", side_effect=ProcessLookupError()), patch("hook_probe.subprocess.run") as inspect:
            self.assertEqual("stopped", hook_probe.bridge_process_state(43210, Path("/owned/state")))
            inspect.assert_not_called()

    def test_worker_exiting_between_signal_zero_and_ps_is_confirmed_stopped(self):
        for returncode in (0, 1):
            with self.subTest(returncode=returncode), \
                    patch("hook_probe.os.kill", side_effect=[None, ProcessLookupError()]) as send_signal, \
                    patch("hook_probe.subprocess.run", return_value=subprocess.CompletedProcess([], returncode, stdout="", stderr="")):
                self.assertEqual("stopped", hook_probe.bridge_process_state(43210, Path("/owned/state")))
                self.assertEqual(2, send_signal.call_count)
                self.assertTrue(all(call.args == (43210, 0) for call in send_signal.call_args_list))

    def test_cleanup_failure_downgrades_success_and_still_restores_new_hook_directory(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            hooks = root / ".agents" / "hooks.json"
            hooks.parent.mkdir()
            installed = b'{"fixture":true}'
            hooks.write_bytes(installed)
            report = {"status": "owned_hook_gate_verified"}
            def failed_server(*unused):
                raise subprocess.CalledProcessError(1, ["tmux", "kill-server"])
            hook_probe.cleanup_fixture(report, output=root / "events.jsonl", bridge_socket=root / "b.sock",
                                       state=root / "owner.json", bridge_delivery=False, tmux=failed_server,
                                       hook_path=hooks, original=None, installed=installed, made_directory=True)
            self.assertEqual("unverified", report["status"])
            self.assertFalse(report["cleanup_complete"])
            self.assertTrue(report["fixture_hooks_restored"])
            self.assertTrue(report["fixture_hook_directory_cleaned"])
            self.assertFalse(hooks.parent.exists())
            self.assertEqual(["server"], [error["stage"] for error in report["cleanup_errors"]])

    def test_unverified_or_ambiguous_registration_never_sends_a_termination_signal(self):
        for kind in ("unverified_process", "ps_failure", "ambiguous_registration"):
            with self.subTest(kind=kind), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                event = {"event": "CommandChild", "owned_process_chain": True,
                         "conversation_id": "11111111-1111-4111-8111-111111111111",
                         "bridge_ready_verified": True, "bridge_pid": 43210, "bridge_socket_identity": [7, 9]}
                output = root / "events.jsonl"
                output.write_text((json.dumps(event) + "\n") * (2 if kind == "ambiguous_registration" else 1))
                hooks = root / "hooks.json"
                original, installed = b'{"keep":true}', b'{"fixture":true}'
                hooks.write_bytes(installed)
                report = {"status": "native_agentapi_delivery_verified"}
                result = subprocess.CompletedProcess([], 1 if kind == "ps_failure" else 0,
                                                     stdout="S unrelated-command", stderr="")
                with patch("hook_probe.os.kill") as send_signal, patch("hook_probe.subprocess.run", return_value=result), \
                        patch("hook_probe.matches_owned_socket", return_value=False):
                    hook_probe.cleanup_fixture(report, output=output, bridge_socket=root / "b.sock",
                                               state=root / "owner.json", bridge_delivery=True, tmux=lambda *unused: "",
                                               hook_path=hooks, original=original, installed=installed, made_directory=False)
                    self.assertTrue(all(call.args[1] == 0 for call in send_signal.call_args_list))
                self.assertEqual("unverified", report["status"])
                self.assertFalse(report["bridge_stopped"])
                self.assertTrue(report["fixture_stopped"])
                self.assertEqual(original, hooks.read_bytes())
                self.assertEqual(["bridge"], [error["stage"] for error in report["cleanup_errors"]])

    def test_hook_restore_error_still_attempts_directory_cleanup_and_retains_files(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            hooks = root / ".agents" / "hooks.json"
            hooks.parent.mkdir()
            installed = b'{"fixture":true}'
            hooks.write_bytes(installed)
            report = {"status": "owned_hook_gate_verified"}
            with patch("hook_probe.restore_fixture_hooks", side_effect=PermissionError("synthetic-only")):
                hook_probe.cleanup_fixture(report, output=root / "events.jsonl", bridge_socket=root / "b.sock",
                                           state=root / "owner.json", bridge_delivery=False, tmux=lambda *unused: "",
                                           hook_path=hooks, original=None, installed=installed, made_directory=True)
            self.assertTrue(report["fixture_stopped"])
            self.assertFalse(report["fixture_hooks_restored"])
            self.assertFalse(report["fixture_hook_directory_cleaned"])
            self.assertEqual(installed, hooks.read_bytes())
            self.assertEqual("unverified", report["status"])
            self.assertEqual(["hooks", "hook_directory"], [error["stage"] for error in report["cleanup_errors"]])

    def test_real_owned_server_and_worker_cleanup(self):
        for fault in ("normal", "ps_timeout"):
            with self.subTest(fault=fault), tempfile.TemporaryDirectory(prefix="wmux-clean-", dir="/tmp") as temporary:
                root = Path(temporary).resolve()
                hooks = root / ".agents" / "hooks.json"
                hooks.parent.mkdir()
                original, installed = b'{"keep":true}\n', b'{"fixture":true}\n'
                hooks.write_bytes(installed)
                state = root / "owner.json"
                state.write_text("owned synthetic fixture only")
                tmux_socket, bridge_socket = root / "t.sock", root / "b.sock"
                worker = None
                listener = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
                real_run = subprocess.run
                env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
                def tmux(*arguments):
                    return subprocess.check_output(["tmux", "-S", str(tmux_socket), "-f", "/dev/null", *arguments],
                                                   text=True, stderr=subprocess.DEVNULL, env=env, timeout=5)
                def run(arguments, **kwargs):
                    if arguments[0] == "ps" and fault == "ps_timeout":
                        raise subprocess.TimeoutExpired("ps", 3)
                    return real_run(arguments, **kwargs)
                try:
                    listener.bind(str(bridge_socket))
                    listener.listen(1)
                    identity = list(socket_identity(bridge_socket))
                    worker = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(30)",
                                               str(Path(hook_probe.__file__).resolve()), str(state)],
                                              stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
                    tmux("new-session", "-d", "-s", "fixture", "sleep", "30")
                    tmux("has-session", "-t", "fixture")
                    output = root / "events.jsonl"
                    event = {"event": "CommandChild", "owned_process_chain": True,
                             "conversation_id": "11111111-1111-4111-8111-111111111111",
                             "bridge_ready_verified": True, "bridge_pid": worker.pid,
                             "bridge_socket_identity": identity}
                    output.write_text(json.dumps(event) + "\n")
                    report = {"status": "owned_hook_gate_verified"}
                    with patch("hook_probe.bridge_call", side_effect=OSError("synthetic quit unavailable")), \
                            patch("hook_probe.subprocess.run", side_effect=run):
                        hook_probe.cleanup_fixture(report, output=output, bridge_socket=bridge_socket, state=state,
                                                   bridge_delivery=True, tmux=tmux, hook_path=hooks,
                                                   original=original, installed=installed, made_directory=False)
                    self.assertEqual(original, hooks.read_bytes())
                    self.assertTrue(report["fixture_stopped"])
                    self.assertTrue(report["fixture_hooks_restored"])
                    with self.assertRaises(subprocess.CalledProcessError):
                        tmux("has-session", "-t", "fixture")
                    self.assertEqual(fault == "normal", report["cleanup_complete"])
                    if fault == "normal":
                        self.assertEqual(-signal.SIGTERM, worker.wait(timeout=3))
                        self.assertTrue(report["bridge_stopped"])
                        self.assertFalse(bridge_socket.exists())
                    else:
                        self.assertIsNone(worker.poll())
                        self.assertEqual("unverified", report["status"])
                        self.assertTrue(bridge_socket.exists())
                finally:
                    if worker is not None:
                        if worker.poll() is None:
                            worker.terminate()
                        worker.wait(timeout=3)
                    listener.close()
                    try:
                        tmux("kill-server")
                    except subprocess.CalledProcessError:
                        pass

    def test_main_restores_hooks_and_attempts_server_cleanup_after_bridge_errors(self):
        for fault in ("normal", "ps_timeout", "signal_error", "server_error", "changed_hooks"):
            with self.subTest(fault=fault), tempfile.TemporaryDirectory() as temporary:
                project = Path(temporary).resolve()
                hooks = project / ".agents" / "hooks.json"
                hooks.parent.mkdir()
                original = b'{"existing":{"keep":true}}\n'
                changed = b'{"concurrent":{"keep":true}}\n'
                hooks.write_bytes(original)
                report_path = project / "report.json"
                commands = []
                state = {"stopped": False, "owner_file": None}

                def check_output(arguments, **unused):
                    if arguments[0] == "ps":
                        return "owned-start"
                    operation = arguments[5]
                    commands.append(operation)
                    if operation == "new-session":
                        root = Path(arguments[2]).parent
                        state["owner_file"] = root / "owner.json"
                        event = {"event": "CommandChild", "owned_process_chain": True,
                                 "conversation_id": "11111111-1111-4111-8111-111111111111",
                                 "bridge_ready_verified": True, "bridge_pid": 43210,
                                 "bridge_socket_identity": [7, 9]}
                        (root / "hooks.jsonl").write_text(json.dumps(event) + "\n")
                        return ""
                    if operation == "display-message":
                        return "43209"
                    if operation == "capture-pane":
                        if fault == "changed_hooks":
                            hooks.write_bytes(changed)
                        raise RuntimeError("synthetic_startup_failure")
                    if operation == "kill-server":
                        if fault == "server_error":
                            raise subprocess.CalledProcessError(1, ["tmux", "kill-server"])
                        return ""
                    raise AssertionError("unexpected tmux operation " + operation)

                def inspect(arguments, **unused):
                    if fault == "ps_timeout":
                        raise subprocess.TimeoutExpired("ps", 3)
                    command = "S " + str(Path(hook_probe.__file__).resolve()) + " " + str(state["owner_file"])
                    return subprocess.CompletedProcess(arguments, 0, stdout=command if not state["stopped"] else "", stderr="")

                def send_signal(pid, number):
                    self.assertEqual(43210, pid)
                    if number == 0:
                        if state["stopped"]:
                            raise ProcessLookupError()
                        return
                    self.assertEqual(signal.SIGTERM, number)
                    if fault == "signal_error":
                        raise PermissionError("synthetic-only")
                    state["stopped"] = True

                argv = ["hook_probe.py", "--project", str(project), "--binary", sys.executable,
                        "--output", str(report_path), "--allow-model-calls", "--command-child", "--bridge-delivery"]
                failure = None
                with patch.object(sys, "argv", argv), patch("hook_probe.subprocess.check_output", side_effect=check_output), \
                        patch("hook_probe.subprocess.run", side_effect=inspect), patch("hook_probe.os.kill", side_effect=send_signal), \
                        patch("hook_probe.bridge_call", side_effect=OSError("synthetic-only")), \
                        patch("hook_probe.matches_owned_socket", side_effect=lambda *unused: not state["stopped"]), \
                        patch("hook_probe.unlink_owned_socket"), patch("hook_probe.time.sleep"), redirect_stdout(io.StringIO()):
                    try:
                        exit_code = hook_probe.main()
                    except (OSError, ValueError, subprocess.SubprocessError) as error:
                        failure = error
                self.assertIn("kill-server", commands)
                self.assertEqual(changed if fault == "changed_hooks" else original, hooks.read_bytes())
                self.assertIsNone(failure)
                self.assertEqual(1, exit_code)
                report = json.loads(report_path.read_text())
                self.assertEqual(0, report["fixture_prompt_submissions"])
                self.assertEqual("unverified", report["status"])
                self.assertEqual(fault == "normal", report["cleanup_complete"])


if __name__ == "__main__":
    unittest.main()
