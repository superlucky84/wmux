#!/usr/bin/env python3
"""Owned Codex shared-daemon ! participation and actual /new, without model prompts."""
import argparse
from dataclasses import asdict, replace
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
import uuid

from binding import BindingError, Membership, capture_pane, make_binding, recheck
from codex_identity import composer, current_worktree_choice, read_codex_identity
from codex_session_command import endpoint_owner
from probe import file_digest, private_json, process_stopped, tmux_for
from session_command import read_private, write_result


def daemon_version(binary):
    result = subprocess.run([str(binary), "app-server", "daemon", "version"], capture_output=True, text=True, timeout=10)
    data = json.loads(result.stdout)
    public = {key: data.get(key) for key in ("status", "socketPath", "cliVersion", "appServerVersion")}
    if (result.returncode or public["status"] != "running" or public["cliVersion"] != public["appServerVersion"]
            or not isinstance(public["socketPath"], str) or not Path(public["socketPath"]).is_absolute()):
        raise BindingError("codex_shared_daemon_unavailable")
    return public


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    project = Path(args.project).resolve(strict=True)
    report = {"schema_version": 1, "provider": "codex", "status": "unverified", "fixture_only": True,
              "scope": "own TUI shell intents, kernel daemon peer PID and command thread ID, actual /new, fixture membership",
              "provider_submissions": 0, "native_peer_messages_sent": 0, "local_shell_commands_submitted": 0,
              "http_model_request_count": "not_measured", "product_membership_registry_verified": False,
              "global_settings_changed": False, "daemon_started_or_stopped": False, "cases": {}, "commands": []}
    root, pane_pid, server_pid, binary = None, None, None, None
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE", "CODEX_THREAD_ID", "CODEX_TURN_ID")}

    def wait(check, reason, seconds=20):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            value = check()
            if value:
                return value
            time.sleep(.1)
        raise BindingError(reason)

    def passed(name, **facts):
        report["cases"][name] = dict(passed=True, **facts)
        print("[codex-session-flow] " + name, file=sys.stderr, flush=True)

    try:
        path = shutil.which("codex")
        if not path:
            raise BindingError("codex_not_installed")
        binary = Path(path).resolve(strict=True)
        report["binary_sha256_before"] = file_digest(binary)
        version = daemon_version(binary)
        report["shared_daemon_version_before"] = version
        executor = endpoint_owner(version["socketPath"])
        report["executor_before"] = executor
        with tempfile.TemporaryDirectory(prefix="wmux-codex-flow-", dir="/tmp") as directory:
            root = Path(directory).resolve()
            tmux = tmux_for(root, env)
            member_file = root / "membership.json"
            pane_id = "%0"
            def pane():
                return capture_pane(tmux, root / "tmux.sock", pane_id)
            def screen():
                return tmux("capture-pane", "-p", "-t", pane_id)
            def ready():
                return composer(screen()) and "Trust this folder?" not in screen()
            def status():
                time.sleep(.5)
                return read_codex_identity(pane(), tmux)
            def request(binding):
                path = root / ("request-" + uuid.uuid4().hex + ".json")
                write_result(path, {"fixture_only": True, "request_id": str(uuid.uuid4()), "binding": asdict(binding),
                                    "membership_file": str(member_file), "executor": executor})
                return path
            def command(action, request_path, reason=None):
                index = report["local_shell_commands_submitted"] + 1
                result_path = root / ("result-" + str(index) + ".json")
                command = shlex.join([sys.executable, "-B", str(Path(__file__).with_name("codex_session_command.py").resolve()),
                                      action, "--fixture-request", str(request_path), "--result", str(result_path)])
                if pane().pid != pane_pid:
                    raise BindingError("owned_keyboard_target_changed")
                tmux("send-keys", "-t", pane_id, "-l", "--", "! " + command)
                # Shell mode uses a different prompt marker than the normal › composer.
                # The fresh per-command result token cannot come from earlier history.
                try:
                    wait(lambda: result_path.name in "\n".join(screen().rstrip().splitlines()[-20:]), "shell_command_not_visible", 5)
                except BindingError:
                    visible = screen()
                    report["shell_input_observation"] = {
                        "labels": {label: label.lower() in visible.lower() for label in
                                   ("result-1.json", "codex_session_command.py", "python", "shell", "status", "trust", "approval", "shortcuts")},
                        "bottom_shapes": [re.sub(r"[^\s!›:│┃╭╮╰╯─\[\]()./<>?_-]", "x", line)[:220]
                                          for line in visible.rstrip().splitlines()[-22:]]}
                    raise
                tmux("send-keys", "-t", pane_id, "Enter")
                report["local_shell_commands_submitted"] += 1
                result = wait(lambda: read_private(result_path) if result_path.exists() else None, "shell_result_not_observed")
                report["commands"].append(result)
                if result.get("reason") != reason or result["status"] != ("rejected" if reason else "intent_verified"):
                    raise BindingError("codex_shell_unexpected_result_" + str(result.get("reason")))
                wait(ready, "composer_not_ready_after_shell")
                time.sleep(.4)
                return result

            try:
                tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "170", "-y", "52",
                     str(binary), "--remote", "unix://" + version["socketPath"], "-C", str(project))
                initial_pane = pane()
                pane_pid, server_pid = initial_pane.pid, initial_pane.server_pid
                report["fixture_pane"] = asdict(initial_pane)
                wait(ready, "codex_fixture_composer_not_ready")
                time.sleep(1)
                native = status()
                report["native_ids"] = [native.native_id]
                member = Membership(str(uuid.uuid4()), str(uuid.uuid4()), 1, True)
                private_json(member_file, asdict(member))
                binding = make_binding(member, pane(), native)
                req = request(binding)
                command("join", req)
                passed("session_join_corroborates_status_and_daemon_chain", native_id=native.native_id)
                command("leave", req)
                member = replace(member, epoch=2, active=False)
                private_json(member_file, asdict(member))
                command("join", req, "membership_inactive")
                passed("leave_then_fixture_exclusion_preserves_native_process", pane_unchanged=pane() == initial_pane)
                member = replace(member, epoch=3, active=True)
                private_json(member_file, asdict(member))
                command("join", req, "membership_epoch_changed")
                binding = make_binding(member, pane(), native)
                rejoined = request(binding)
                command("join", rejoined)
                passed("explicit_rejoin_new_epoch_same_native", epoch=3)
                tmux("send-keys", "-t", pane_id, "-l", "--", "/new")
                wait(lambda: "/new" in composer(screen()), "new_command_not_visible", 5)
                tmux("send-keys", "-t", pane_id, "Enter")
                wait(lambda: current_worktree_choice(screen()) or (native.native_id not in screen() and ready()),
                     "new_location_or_fresh_composer_not_observed")
                if current_worktree_choice(screen()):
                    if pane() != initial_pane:
                        raise BindingError("owned_keyboard_target_changed")
                    tmux("send-keys", "-t", pane_id, "Enter")
                    report["new_location_selection"] = "current_git_worktree"
                wait(lambda: native.native_id not in screen() and ready(), "new_composer_not_ready")
                changed = status()
                if changed.native_id == native.native_id or pane() != initial_pane:
                    raise BindingError("new_conversation_not_distinct_in_same_process")
                report["native_ids"].append(changed.native_id)
                try:
                    recheck(binding, lambda: member, pane, lambda unused: changed)
                except BindingError as error:
                    if str(error) != "native_binding_changed":
                        raise
                else:
                    raise BindingError("controller_accepted_old_native_binding")
                command("join", rejoined, "native_binding_changed")
                passed("real_new_rejects_controller_and_session_old_binding", old_id=native.native_id, new_id=changed.native_id)
                member = replace(member, epoch=4, active=False)
                private_json(member_file, asdict(member))
                command("join", rejoined, "membership_inactive")
                passed("native_change_pauses_fixture_membership")
                member = replace(member, epoch=5, active=True)
                private_json(member_file, asdict(member))
                command("join", request(make_binding(member, pane(), changed)))
                passed("new_conversation_requires_explicit_new_membership", epoch=5)
                report["executor_after_commands"] = endpoint_owner(version["socketPath"])
                if report["executor_after_commands"] != executor:
                    raise BindingError("shared_daemon_changed")
                passed("shared_daemon_identity_unchanged")
            finally:
                if (root / "tmux.sock").exists():
                    tmux("kill-server")
                wait(lambda: all(process_stopped(pid) for pid in (pane_pid, server_pid) if pid is not None), "owned_cleanup_not_verified", 5)
                report["owned_pane_stopped"] = pane_pid is not None and process_stopped(pane_pid)
                report["owned_tmux_server_stopped"] = server_pid is not None and process_stopped(server_pid)
        report["temporary_directory_removed"] = not root.exists()
        if all(report.get(key) for key in ("owned_pane_stopped", "owned_tmux_server_stopped", "temporary_directory_removed")) and len(report["cases"]) == 7:
            report["status"] = "codex_shared_session_commands_and_native_switch_verified"
    except (BindingError, OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, BindingError) else type(error).__name__
        if getattr(error, "observation", None) is not None:
            report["observation"] = error.observation
    if root is not None:
        report["temporary_directory_removed"] = not root.exists()
    if binary is not None:
        report["binary_sha256_after"] = file_digest(binary)
        report["binary_unchanged"] = report["binary_sha256_before"] == report["binary_sha256_after"]
        try:
            report["shared_daemon_version_after"] = daemon_version(binary)
            report["executor_postflight"] = endpoint_owner(report["shared_daemon_version_before"]["socketPath"])
            report["shared_daemon_preserved"] = (report["shared_daemon_version_before"] == report["shared_daemon_version_after"]
                                                 and report["executor_postflight"] == report["executor_before"])
        except (BindingError, OSError, ValueError, KeyError, subprocess.SubprocessError):
            report["shared_daemon_preserved"] = False
        if not report["binary_unchanged"] or not report["shared_daemon_preserved"]:
            report["status"] = "unverified"
    report["source_sha256"] = {name: hashlib.sha256(Path(__file__).with_name(name).read_bytes()).hexdigest()
                                for name in ("binding.py", "codex_identity.py", "codex_session_command.py", "codex_session_flow_probe.py", "session_command.py", "probe.py")}
    report["case_count"] = len(report["cases"])
    private_json(Path(args.output), report)
    print(json.dumps({key: report.get(key) for key in ("status", "reason", "case_count", "local_shell_commands_submitted")}))
    return 0 if report["status"] == "codex_shared_session_commands_and_native_switch_verified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
