#!/usr/bin/env python3
"""Phase 0: owned Claude shell participation, live hook setup, and real /clear."""
import argparse
from dataclasses import asdict, replace
import hashlib
import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
import uuid

from binding import BindingError, Membership, capture_pane, make_binding, read_claude_identity, recheck
from hook_settings import edit_hooks
from probe import file_digest, private_json, process_stopped, tmux_for
from session_command import read_private, write_result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True, help="already trusted, owned Phase 0 project")
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    project_root = Path(args.project).resolve(strict=True)
    if not project_root.is_dir():
        parser.error("project must be a directory")
    report = {"schema_version": 1, "status": "unverified", "fixture_only": True, "provider": "claude",
              "provider_submissions": 0, "native_peer_messages_sent": 0, "local_shell_commands_submitted": 0,
              "http_model_request_count": "not_measured", "product_membership_registry_verified": False,
              "native_session_ids_supplied_at_launch": False, "global_settings_changed": False,
              "credential_files_read_directly": False, "peer_key_files_read": 0,
              "scope": "owned shell-mode join/leave intents, fixture epochs, project hook edits and /clear only",
              "cases": {}, "native_sessions": [], "local_commands": []}
    cli, root, project = None, None, None
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    config = Path(env.get("CLAUDE_CONFIG_DIR", str(Path.home() / ".claude")))
    pane_pid, server_pid, command_number = None, None, 0

    def wait(check, reason, seconds=20):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            result = check()
            if result:
                return result
            time.sleep(.1)
        raise BindingError(reason)

    def passed(name, **facts):
        report["cases"][name] = dict(passed=True, **facts)
        print("[session-flow] " + name, file=sys.stderr, flush=True)

    try:
        binary = shutil.which("claude")
        if not binary:
            raise BindingError("claude_not_installed")
        cli = Path(binary).resolve(strict=True)
        report["binary_sha256_before"] = file_digest(cli)
        report["provider_version"] = subprocess.check_output([str(cli), "--version"], text=True, timeout=10).strip()
        auth = subprocess.run([str(cli), "auth", "status", "--json"], capture_output=True, text=True, timeout=15)
        if auth.returncode != 0 or json.loads(auth.stdout).get("loggedIn") is not True:
            raise BindingError("cli_auth_not_ready")
        with tempfile.TemporaryDirectory(prefix="wmux-flow-", dir="/tmp") as directory, tempfile.TemporaryDirectory(
                prefix="wmux-flow-", dir=str(project_root)) as project_directory:
            root, project = Path(directory).resolve(), Path(project_directory).resolve()
            socket_path, events = root / "tmux.sock", root / "events.jsonl"
            settings = project / ".claude" / "settings.json"
            settings.parent.mkdir(mode=0o700)
            guard_file, membership_file = root / "guard.json", root / "membership.json"
            tmux = tmux_for(root, env)
            selected_id = "%0"
            hook_path = Path(__file__).with_name("fixture_hook.py").resolve()

            def handler(role):
                return {"hooks": [{"type": "command", "command": sys.executable,
                                    "args": [str(hook_path), "--project", str(project), "--output", str(events),
                                             "--role", role], "timeout": 10}]}

            baseline = {"env": {"WMUX_FIXTURE_PRESERVE": "before"},
                        "hooks": {name: [handler("existing")] for name in ("SessionStart", "ConfigChange")}}
            owned = {name: handler("wmux") for name in ("SessionStart", "ConfigChange")}
            private_json(settings, baseline)
            private_json(guard_file, {"respondToBashCommands": False,
                                     "hooks": {name: [handler("guard")] for name in ("SessionStart", "UserPromptSubmit")}})

            def current_pane():
                return capture_pane(tmux, socket_path, selected_id)

            def native(pane):
                return read_claude_identity(pane, config)

            def read_events():
                if not events.exists():
                    return []
                raw = events.read_text()
                if raw and not raw.endswith("\n"):
                    return []
                return [json.loads(line) for line in raw.splitlines()]

            def hook_seen(role, event, sid=None, source=None, after=0):
                return [row for row in read_events()[after:] if row["role"] == role and row["event"] == event
                        and (sid is None or row["session_id"] == sid) and (source is None or row.get("source") == source)]

            def observe_native():
                try:
                    return native(current_pane())
                except BindingError:
                    return None

            def submit(text):
                # Only the newly created fixture is ever a keyboard target.
                pane = current_pane()
                if pane.pid != pane_pid:
                    raise BindingError("owned_keyboard_target_changed")
                tmux("send-keys", "-t", selected_id, "-l", "--", text)
                time.sleep(.2)
                screen = tmux("capture-pane", "-p", "-t", selected_id)
                # Long shell commands wrap; check their distinctive first token.
                if text.split()[0] not in screen:
                    raise BindingError("owned_command_not_visible")
                tmux("send-keys", "-t", selected_id, "Enter")

            def clear_session(previous, expected_roles):
                offset = len(read_events())
                submit("/clear")
                def switched():
                    current = observe_native()
                    return current if current and current.native_id != previous.native_id else None
                try:
                    current = wait(switched, "native_clear_not_observed")
                except BindingError:
                    last = observe_native()
                    screen = tmux("capture-pane", "-p", "-t", selected_id)
                    report["clear_diagnostic"] = {
                        "registry_native_id": last.native_id if last else None,
                        "hook_events_after_submission": read_events()[offset:],
                        "screen_markers": {marker: marker.lower() in screen.lower() for marker in
                                           ("Unknown command", "Clear conversation", "Nothing to clear", "/clear", "WMUX_FIXTURE_NO_MODEL")}}
                    raise
                for role in expected_roles:
                    wait(lambda: hook_seen(role, "SessionStart", current.native_id, "clear", offset),
                         role + "_clear_hook_not_observed")
                check = current_pane()
                if (check.pid, check.process_started) != (pane_pid, previous.process_started):
                    raise BindingError("clear_replaced_native_process")
                report["native_sessions"].append(current.native_id)
                report["last_hook_offset"] = offset
                time.sleep(.4)
                return current

            def set_member(value):
                private_json(membership_file, asdict(value))

            def request_for(binding):
                path = root / ("request-" + uuid.uuid4().hex + ".json")
                write_result(path, {"fixture_only": True, "request_id": str(uuid.uuid4()),
                                    "binding": asdict(binding), "membership_file": str(membership_file)})
                return path

            def command(action, request, expected=None):
                nonlocal command_number
                command_number += 1
                result_path = root / ("result-" + str(command_number) + ".json")
                arguments = [sys.executable, "-B", str(Path(__file__).with_name("session_command.py").resolve()),
                             action, "--fixture-request", str(request), "--result", str(result_path)]
                report["local_shell_commands_submitted"] += 1
                submit("! " + shlex.join(arguments))
                result = wait(lambda: read_private(result_path) if result_path.exists() else None,
                              "session_command_result_absent")
                if result.get("reason") != expected or result.get("status") != ("rejected" if expected else "intent_verified"):
                    raise BindingError("session_command_unexpected_result_" + str(result.get("reason")))
                report["local_commands"].append({"action": action, "status": result["status"],
                                                  "reason": result.get("reason"), "expected_reason": expected,
                                                  "caller_descendant_verified": result.get("caller_descendant_verified", False)})
                time.sleep(.5)
                return result

            def reject_old(binding, reason):
                reads = 0
                def count_native(pane):
                    nonlocal reads
                    reads += 1
                    return native(pane)
                try:
                    recheck(binding, lambda: Membership(**read_private(membership_file)), current_pane, count_native)
                except BindingError as error:
                    if str(error) == reason:
                        return reads
                    raise
                raise BindingError("old_binding_was_accepted")

            try:
                tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "160", "-y", "48",
                     str(cli), "--setting-sources", "project", "--settings", str(guard_file),
                     "--tools", "Bash", "--strict-mcp-config", "--effort", "low")
                pane = current_pane()
                pane_pid, server_pid = pane.pid, pane.server_pid
                report["fixture_pane"] = asdict(pane)
                first = wait(observe_native, "native_registry_not_ready")
                report["native_sessions"].append(first.native_id)
                for role in ("existing", "guard"):
                    wait(lambda: hook_seen(role, "SessionStart", first.native_id), role + "_startup_hook_not_observed")
                passed("existing_hook_and_explicit_guard_started", respond_to_bash_commands=False)
                time.sleep(.5)

                installed = edit_hooks(baseline, owned)
                if installed != edit_hooks(installed, owned, expect_installed=True):
                    raise BindingError("setup_not_idempotent")
                offset = len(read_events())
                private_json(settings, installed)
                report["setup_state_after_file_write"] = "pending_runtime_observation"
                wait(lambda: hook_seen("existing", "ConfigChange", after=offset), "existing_config_change_not_observed")
                current = clear_session(first, ("existing", "guard", "wmux"))
                report["setup_state_after_current_session_hook"] = "observed"
                passed("live_setup_preserves_existing_hook_and_has_runtime_ack", native_id=current.native_id)
                passed("setup_repeated_without_duplicate", owned_entries_per_event=1)

                member = Membership(str(uuid.uuid4()), str(uuid.uuid4()), 1, True)
                set_member(member)
                binding = make_binding(member, current_pane(), current)
                recheck(binding, lambda: Membership(**read_private(membership_file)), current_pane, native)
                request = request_for(binding)
                joined = command("join", request)
                if joined["binding"] != asdict(binding):
                    # JSON encodes endpoint tuples as arrays.
                    if joined["binding"] != json.loads(json.dumps(asdict(binding))):
                        raise BindingError("session_and_controller_binding_differ")
                passed("session_join_matches_controller_invitation", native_id=current.native_id)

                command("leave", request)
                member = replace(member, epoch=2, active=False)
                set_member(member)
                reads = reject_old(binding, "membership_inactive")
                passed("leave_intent_then_fixture_exclusion", native_reads_after_exclusion=reads,
                       cli_process_unchanged=current_pane() == binding.pane)

                member = replace(member, epoch=3, active=True)
                set_member(member)
                command("join", request, "membership_epoch_changed")
                binding = make_binding(member, current_pane(), native(current_pane()))
                rejoined_request = request_for(binding)
                command("join", rejoined_request)
                passed("rejoin_requires_new_epoch_and_explicit_intent", native_id_unchanged=binding.native == current)

                changed = clear_session(current, ("existing", "guard", "wmux"))
                reads = reject_old(binding, "native_binding_changed")
                command("join", rejoined_request, "native_binding_changed")
                passed("real_clear_rejects_old_binding_in_same_process", native_reads=reads,
                       old_native_id=current.native_id, new_native_id=changed.native_id)
                member = replace(member, epoch=4, active=False)
                set_member(member)
                passed("native_change_pauses_fixture_membership", old_native_reads=reject_old(binding, "membership_inactive"))
                member = replace(member, epoch=5, active=True)
                set_member(member)
                new_binding = make_binding(member, current_pane(), changed)
                command("join", request_for(new_binding))
                passed("new_native_conversation_requires_explicit_rejoin", epoch=5)

                edited = json.loads(settings.read_text())
                edited["env"]["WMUX_FIXTURE_PRESERVE"] = "during"
                edited["hooks"]["SessionStart"].append(handler("existing-late"))
                removed = edit_hooks(edited, owned, remove=True)
                expected = json.loads(json.dumps(baseline))
                expected["env"]["WMUX_FIXTURE_PRESERVE"] = "during"
                expected["hooks"]["SessionStart"].append(handler("existing-late"))
                if removed != expected:
                    raise BindingError("setup_removal_changed_user_settings")
                offset = len(read_events())
                private_json(settings, removed)
                wait(lambda: hook_seen("existing", "ConfigChange", after=offset), "remove_config_change_not_observed")
                current = clear_session(changed, ("existing", "existing-late", "guard"))
                if hook_seen("wmux", "SessionStart", current.native_id, after=report["last_hook_offset"]):
                    raise BindingError("removed_hook_still_running")
                passed("live_remove_preserves_settings_and_new_user_hook", owned_session_start_events=0)

                reapplied = edit_hooks(removed, owned)
                offset = len(read_events())
                private_json(settings, reapplied)
                wait(lambda: hook_seen("existing", "ConfigChange", after=offset), "reapply_config_change_not_observed")
                current = clear_session(current, ("existing", "existing-late", "guard", "wmux"))
                passed("live_reapply_observed_with_existing_hooks", native_id=current.native_id)

                # Only explicitly observed fixture UUIDs are used for transcript paths.
                transcript_counts = []
                for sid in report["native_sessions"]:
                    paths = list((config / "projects").glob("*/" + sid + ".jsonl"))
                    if len(paths) > 1:
                        raise BindingError("fixture_transcript_ambiguous")
                    rows = [json.loads(line) for path in paths for line in path.read_text().splitlines()]
                    count = sum(row.get("type") == "assistant" for row in rows)
                    transcript_counts.append({"native_id": sid, "assistant_records": count,
                                              "transcript_files": len(paths)})
                    if count:
                        raise BindingError("unexpected_assistant_record")
                report["fixture_transcript_counts"] = transcript_counts
                report["hook_events"] = read_events()
                report["event_log_intact"] = bool(report["hook_events"])
                if any(row["event"] == "UserPromptSubmit" for row in report["hook_events"]):
                    raise BindingError("unexpected_prompt_submission")
                passed("local_commands_only_no_prompt_or_assistant_records", local_commands=command_number)
            finally:
                report["hook_events"] = read_events()
                try:
                    if socket_path.exists():
                        tmux("kill-server")
                finally:
                    wait(lambda: all(process_stopped(pid) for pid in (pane_pid, server_pid) if pid is not None),
                         "owned_process_cleanup_unverified", seconds=5)
                    report["owned_pane_process_stopped"] = pane_pid is not None and process_stopped(pane_pid)
                    report["owned_tmux_server_stopped"] = server_pid is not None and process_stopped(server_pid)
        report["temporary_directory_removed"] = not root.exists()
        report["temporary_project_removed"] = not project.exists()
        if (all(report.get(name) for name in ("owned_pane_process_stopped", "owned_tmux_server_stopped",
                                             "temporary_directory_removed", "temporary_project_removed"))
                and len(report["cases"]) == 12):
            report["status"] = "claude_session_commands_and_live_setup_verified"
    except (BindingError, OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, BindingError) else type(error).__name__
    if root is not None:
        report["temporary_directory_removed"] = not root.exists()
    if project is not None:
        report["temporary_project_removed"] = not project.exists()
    if cli is not None and cli.exists():
        report["binary_sha256_after"] = file_digest(cli)
        report["binary_unchanged"] = report["binary_sha256_before"] == report["binary_sha256_after"]
        if not report["binary_unchanged"]:
            report["status"] = "unverified"
    sources = ("session_flow_probe.py", "session_command.py", "fixture_hook.py", "hook_settings.py", "binding.py", "probe.py")
    report["source_sha256"] = {name: hashlib.sha256(Path(__file__).with_name(name).read_bytes()).hexdigest() for name in sources}
    report["case_count"] = len(report["cases"])
    private_json(Path(args.output), report)
    print(json.dumps({key: report.get(key) for key in ("status", "reason", "case_count", "local_shell_commands_submitted")}))
    return 0 if report["status"] == "claude_session_commands_and_live_setup_verified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
