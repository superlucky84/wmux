#!/usr/bin/env python3
"""Phase 0: explicit own-Claude resume, process binding and membership epochs."""
import argparse
from dataclasses import asdict, replace
import json
import os
from pathlib import Path
import shlex
import shutil
import stat
import subprocess
import sys
import tempfile
import time
import uuid

from binding import BindingError, Membership, canonical_uuid, capture_pane, make_binding, read_claude_identity, recheck
from probe import file_digest, private_json, process_stopped, tmux_for
from session_command import read_private, write_result


def owned_resume_arguments(sid, observed_ids, interactive=False):
    if not canonical_uuid(sid) or sid not in observed_ids:
        raise BindingError("resume_id_not_created_in_owned_fixture")
    return "/resume " + sid if interactive else ["--resume", sid]


def lifecycle_observed(rows, pane, sid, source, roles):
    selected = [row for row in rows if row.get("event") == "SessionStart" and row.get("source") == source
                and row.get("pane_pid") == pane.pid and row.get("process_started") == pane.process_started
                and row.get("session_id") == sid and row.get("caller_descendant_verified") is True]
    return all(sum(row.get("role") == role for row in selected) == 1 for role in roles)


def is_no_response_placeholder(row):
    message = row.get("message")
    if (row.get("type") != "assistant" or row.get("isApiErrorMessage") is not False
            or not isinstance(message, dict) or message.get("model") != "<synthetic>"
            or message.get("role") != "assistant" or message.get("type") != "message"
            or message.get("stop_reason") != "stop_sequence"
            or message.get("content") != [{"type": "text", "text": "No response requested."}]):
        return False
    usage = message.get("usage")
    if not isinstance(usage, dict):
        return False
    keys = ("input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens")
    return (all(type(usage.get(key)) is int and usage[key] == 0 for key in keys)
            and usage.get("server_tool_use") == {"web_search_requests": 0, "web_fetch_requests": 0})


def owned_transcript_counts(config, sid, observed_ids):
    owned_resume_arguments(sid, observed_ids)
    paths = list((config / "projects").glob("*/" + sid + ".jsonl"))
    if len(paths) != 1:
        raise BindingError("owned_transcript_missing_or_ambiguous")
    path = paths[0]
    descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(descriptor, "rb") as stream:
        info = os.fstat(stream.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_size > 2 << 20:
            raise BindingError("owned_transcript_invalid")
        body = stream.read((2 << 20) + 1)
    if len(body) > 2 << 20 or (body and not body.endswith(b"\n")):
        raise BindingError("owned_transcript_incomplete")
    rows = [json.loads(line) for line in body.splitlines()]
    if any(not isinstance(row, dict) for row in rows):
        raise BindingError("owned_transcript_invalid")
    if any(row.get("sessionId", sid) != sid for row in rows):
        raise BindingError("owned_transcript_session_mismatch")
    return {"session_id": sid, "transcript_files": 1, "records": len(rows),
            "assistant_records": sum(row.get("type") == "assistant" for row in rows),
            "synthetic_no_response_records": sum(is_no_response_placeholder(row) for row in rows),
            "model_or_unclassified_assistant_records": sum(row.get("type") == "assistant"
                                                          and not is_no_response_placeholder(row) for row in rows),
            "user_records": sum(row.get("type") == "user" for row in rows),
            "sha256": file_digest(path)}


def event_rows(path):
    if not path.exists():
        return []
    body = path.read_bytes()
    if body and not body.endswith(b"\n"):
        raise BindingError("owned_hook_log_incomplete")
    rows = [json.loads(line) for line in body.splitlines()]
    if any(not isinstance(row, dict) for row in rows):
        raise BindingError("owned_hook_log_invalid")
    return rows


def wait(check, reason, seconds=20):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        value = check()
        if value:
            return value
        time.sleep(.1)
    raise BindingError(reason)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True, help="owned and already trusted Phase 0 parent project")
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    project_root, output = Path(args.project).resolve(strict=True), Path(args.output)
    if output.exists() or output.is_symlink():
        parser.error("output must be a new evidence file")
    if not project_root.is_dir():
        parser.error("project must be a directory")
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    config = Path(env.get("CLAUDE_CONFIG_DIR", str(Path.home() / ".claude"))).resolve()
    global_paths = [config / "settings.json", config / "settings.local.json",
                    project_root / ".claude" / "settings.json", project_root / ".claude" / "settings.local.json"]
    def global_hashes():
        return {str(path): file_digest(path) if path.exists() else None for path in global_paths}
    report = {"schema_version": 1, "status": "unverified", "provider": "claude", "fixture_only": True,
              "scope": "own shell-only conversation resumed by explicit ID; new PID and same-process return",
              "provider_submissions": 0, "assistant_responses": 0, "http_model_request_count": "not_measured",
              "local_shell_commands_submitted": 0, "native_peer_messages_sent": 0,
              "conversation_picker_opened": False, "credential_files_read_directly": False, "peer_key_files_read": 0,
              "product_membership_registry_verified": False, "global_settings_changed_intentionally": False,
              "global_settings_sha256_before": global_hashes(), "cases": {}, "panes": [], "native_sessions": [],
              "local_commands": [], "stages": [],
              "source_sha256": {name: file_digest(Path(__file__).with_name(name)) for name in
                  ("claude_resume_probe.py", "fixture_hook.py", "session_command.py", "binding.py", "probe.py")}}
    root, project, current, cli, server_pid = None, None, None, None, None
    owned_ids = set()
    def passed(name, **facts):
        report["cases"][name] = {"passed": True, **facts}
        print("[claude-resume] " + name, file=sys.stderr, flush=True)
    try:
        found = shutil.which("claude")
        if not found:
            raise BindingError("claude_not_installed")
        cli = Path(found).resolve(strict=True)
        digest = file_digest(cli)
        report.update(binary_path=str(cli), binary_sha256_before=digest)
        report["provider_version"] = subprocess.check_output([str(cli), "--version"], text=True, timeout=10).strip()
        help_result = subprocess.run([str(cli), "--help"], capture_output=True, text=True, timeout=10)
        if help_result.returncode or "--resume" not in help_result.stdout + help_result.stderr:
            raise BindingError("native_resume_flag_unverified")
        auth = subprocess.run([str(cli), "auth", "status", "--json"], capture_output=True, text=True, timeout=15)
        report["cli_auth_ready"] = auth.returncode == 0 and json.loads(auth.stdout).get("loggedIn") is True
        if not report["cli_auth_ready"]:
            raise BindingError("cli_auth_not_ready")
        with tempfile.TemporaryDirectory(prefix="wmux-claude-resume-", dir="/tmp") as temporary, \
                tempfile.TemporaryDirectory(prefix="wmux-claude-resume-", dir=str(project_root)) as working:
            root, project = Path(temporary).resolve(), Path(working).resolve()
            tmux = tmux_for(root, env)
            events, guard, member_file = root / "events.jsonl", root / "guard.json", root / "membership.json"
            settings = project / ".claude" / "settings.json"
            settings.parent.mkdir(mode=0o700)
            helper = Path(__file__).with_name("fixture_hook.py").resolve()
            def handler(role):
                return {"hooks": [{"type": "command", "command": sys.executable,
                    "args": [str(helper), "--project", str(project), "--output", str(events), "--role", role], "timeout": 10}]}
            private_json(settings, {"env": {"WMUX_RESUME_FIXTURE_PRESERVE": "before"},
                "hooks": {"SessionStart": [handler("existing"), handler("wmux")]}})
            private_json(guard, {"respondToBashCommands": False, "hooks": {
                "SessionStart": [handler("guard")], "UserPromptSubmit": [handler("guard")]}})
            settings_digest, guard_digest = file_digest(settings), file_digest(guard)
            def pane():
                return capture_pane(tmux, root / "tmux.sock", "%0")
            def native():
                return read_claude_identity(pane(), config)
            def observe_native(sid=None):
                try:
                    value = native()
                    return value if sid is None or value.native_id == sid else None
                except BindingError:
                    return None
            def submit(text, marker=None, shell=False):
                if pane() != current or file_digest(guard) != guard_digest or file_digest(settings) != settings_digest:
                    raise BindingError("owned_input_preconditions_changed")
                tmux("send-keys", "-t", "%0", "-l", "--", text)
                time.sleep(.2)
                visible = tmux("capture-pane", "-p", "-t", "%0")
                if (marker or text) not in visible:
                    raise BindingError("owned_command_not_visible")
                if shell:
                    report["local_shell_commands_submitted"] += 1
                tmux("send-keys", "-t", "%0", "Enter")
            def observe_start(sid, source, offset):
                wait(lambda: lifecycle_observed(event_rows(events)[offset:], current, sid, source,
                    ("existing", "wmux", "guard")), "owned_" + source + "_hooks_not_observed")
            def launch(sid=None):
                nonlocal current, server_pid
                offset = len(event_rows(events))
                arguments = [str(cli), "--setting-sources", "project", "--settings", str(guard),
                    "--tools", "Bash", "--strict-mcp-config", "--effort", "low"]
                if sid is not None:
                    transcript = owned_transcript_counts(config, sid, owned_ids)
                    if not transcript["user_records"] or transcript["model_or_unclassified_assistant_records"]:
                        raise BindingError("owned_shell_only_transcript_unverified")
                    report.setdefault("resume_transcript_preflight", []).append(transcript)
                    arguments += owned_resume_arguments(sid, owned_ids)
                if current is None:
                    tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "180", "-y", "55", *arguments)
                    tmux("set-window-option", "-t", "fixture:0", "remain-on-exit", "on")
                else:
                    if not process_stopped(current.pid):
                        raise BindingError("owned_tui_not_stopped_before_resume")
                    tmux("respawn-pane", "-t", "%0", "-c", str(project), *arguments)
                current = pane()
                server_pid = current.server_pid
                report["panes"].append(asdict(current))
                value = wait(lambda: observe_native(sid), "native_registry_not_ready")
                owned_ids.add(value.native_id)
                if value.native_id not in report["native_sessions"]:
                    report["native_sessions"].append(value.native_id)
                observe_start(value.native_id, "resume" if sid else "startup", offset)
                report["stages"].append({"stage": "explicit_resume" if sid else "initial", "pid": current.pid,
                    "process_started": current.process_started, "native_id": value.native_id})
                time.sleep(.4)
                return value
            def member(value):
                private_json(member_file, asdict(value))
            def request(binding):
                path = root / ("request-" + uuid.uuid4().hex + ".json")
                write_result(path, {"fixture_only": True, "request_id": str(uuid.uuid4()),
                    "binding": asdict(binding), "membership_file": str(member_file)})
                return path
            def command(path, reason=None):
                result_path = root / ("result-" + str(len(report["local_commands"]) + 1) + ".json")
                arguments = [sys.executable, "-B", str(Path(__file__).with_name("session_command.py").resolve()),
                             "join", "--fixture-request", str(path), "--result", str(result_path)]
                submit("! " + shlex.join(arguments), result_path.name, shell=True)
                result = wait(lambda: read_private(result_path) if result_path.exists() else None,
                              "owned_shell_result_absent")
                report["local_commands"].append({"status": result.get("status"), "reason": result.get("reason"),
                    "expected_reason": reason, "binding": result.get("binding"), "pane_pid": current.pid})
                if result.get("status") != ("rejected" if reason else "intent_verified") or result.get("reason") != reason:
                    raise BindingError("owned_command_unexpected_result")
                time.sleep(.4)
            def reject(binding, reason):
                reads = 0
                def read_native(value):
                    nonlocal reads
                    reads += 1
                    return read_claude_identity(value, config)
                try:
                    recheck(binding, lambda: Membership(**read_private(member_file)), pane, read_native)
                except BindingError as error:
                    if str(error) == reason:
                        return reads
                    raise
                raise BindingError("old_binding_accepted")
            def stop():
                submit("/exit")
                wait(lambda: process_stopped(current.pid), "owned_exit_unverified")
                report["stages"][-1]["native_exit_confirmed"] = True
            try:
                first = launch()
                passed("initial_native_id_and_startup_hooks_observed", native_id=first.native_id)
                membership = Membership(str(uuid.uuid4()), str(uuid.uuid4()), 1, True)
                member(membership)
                initial_binding = make_binding(membership, current, first)
                initial_request = request(initial_binding)
                command(initial_request)
                def persisted():
                    try:
                        return owned_transcript_counts(config, first.native_id, owned_ids)["user_records"]
                    except BindingError as error:
                        if str(error) in ("owned_transcript_missing_or_ambiguous", "owned_transcript_incomplete"):
                            return None
                        raise
                wait(persisted, "owned_shell_transcript_not_persisted")
                passed("own_shell_only_session_persisted")
                stop()
                resumed = launch(first.native_id)
                passed("explicit_own_id_resumed_in_new_pid", native_id=resumed.native_id, pid=current.pid)
                reads = reject(initial_binding, "pane_binding_changed")
                command(initial_request, "pane_binding_changed")
                passed("old_pid_binding_rejected_by_controller_and_shell", native_reads=reads)
                membership = replace(membership, epoch=2, active=False)
                member(membership)
                reads = reject(initial_binding, "membership_inactive")
                passed("reconnect_does_not_reactivate_old_membership", native_reads=reads)
                membership = replace(membership, epoch=3, active=True)
                member(membership)
                resumed_binding = make_binding(membership, current, resumed)
                resumed_request = request(resumed_binding)
                command(resumed_request)
                passed("explicit_rejoin_after_restart_requires_new_binding", epoch=3)
                offset = len(event_rows(events))
                submit("/clear")
                def changed():
                    value = observe_native()
                    return value if value and value.native_id != first.native_id else None
                cleared = wait(changed, "owned_clear_id_not_observed")
                owned_ids.add(cleared.native_id)
                report["native_sessions"].append(cleared.native_id)
                observe_start(cleared.native_id, "clear", offset)
                reads = reject(resumed_binding, "native_binding_changed")
                command(resumed_request, "native_binding_changed")
                membership = replace(membership, epoch=4, active=False)
                member(membership)
                passed("observed_native_change_pauses_fixture_membership", new_native_id=cleared.native_id, native_reads=reads)
                offset = len(event_rows(events))
                before = current
                submit(owned_resume_arguments(first.native_id, owned_ids, interactive=True))
                returned = wait(lambda: observe_native(first.native_id), "owned_interactive_resume_id_not_observed")
                if pane() != before:
                    raise BindingError("interactive_resume_replaced_process")
                observe_start(returned.native_id, "resume", offset)
                reads = reject(resumed_binding, "membership_inactive")
                command(resumed_request, "membership_inactive")
                report["stages"].append({"stage": "interactive_return", "pid": current.pid,
                    "process_started": current.process_started, "native_id": returned.native_id})
                passed("same_process_return_to_own_id_keeps_old_membership_paused", native_reads=reads)
                membership = replace(membership, epoch=5, active=True)
                member(membership)
                reads = reject(resumed_binding, "membership_epoch_changed")
                command(resumed_request, "membership_epoch_changed")
                command(request(make_binding(membership, current, returned)))
                passed("returned_id_requires_explicit_new_epoch_join", epoch=5, old_request_native_reads=reads)
                report["fixture_transcript_counts"] = [owned_transcript_counts(config, sid, owned_ids)
                                                        for sid in sorted(owned_ids)]
                if any(row["model_or_unclassified_assistant_records"] for row in report["fixture_transcript_counts"]):
                    raise BindingError("unexpected_assistant_records")
                if any(row.get("event") == "UserPromptSubmit" for row in event_rows(events)):
                    raise BindingError("unexpected_prompt_submission")
                passed("no_prompt_or_model_assistant_records", local_shell_commands=report["local_shell_commands_submitted"],
                    synthetic_placeholders=sum(row["synthetic_no_response_records"] for row in report["fixture_transcript_counts"]))
                stop()
                report.update(status="owned_claude_explicit_resume_verified", audit_completed=True)
            finally:
                errors = []
                try:
                    report["hook_events"] = event_rows(events)
                except (BindingError, OSError, ValueError) as error:
                    errors.append({"stage": "events", "error": type(error).__name__})
                try:
                    tmux("kill-server")
                except (OSError, subprocess.SubprocessError) as error:
                    errors.append({"stage": "server", "error": type(error).__name__})
                report["cleanup_errors"] = errors
    except (BindingError, OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as error:
        report.update(status="unverified", reason=str(error) if isinstance(error, BindingError) else type(error).__name__)
    finally:
        processes = {row["pid"] for row in report["panes"]}
        if server_pid is not None:
            processes.add(server_pid)
        deadline = time.monotonic() + 5
        while any(not process_stopped(pid) for pid in processes) and time.monotonic() < deadline:
            time.sleep(.1)
        report["owned_processes_stopped"] = {str(pid): process_stopped(pid) for pid in sorted(processes)}
        if owned_ids:
            try:
                report["post_exit_transcript_counts"] = [owned_transcript_counts(config, sid, owned_ids)
                                                          for sid in sorted(owned_ids)]
                if any(row["model_or_unclassified_assistant_records"] for row in report["post_exit_transcript_counts"]):
                    report.update(status="unverified", reason="unexpected_assistant_records",
                                  provider_submissions="unverified", assistant_responses="unverified")
            except (BindingError, OSError, ValueError) as error:
                report.update(status="unverified", reason="post_exit_transcript_unverified")
        report["temporary_directory_removed"] = root is None or not root.exists()
        report["temporary_project_removed"] = project is None or not project.exists()
        report["cleanup_complete"] = (not report.get("cleanup_errors") and all(report["owned_processes_stopped"].values())
            and report["temporary_directory_removed"] and report["temporary_project_removed"])
        report["global_settings_sha256_after"] = global_hashes()
        report["global_settings_preserved"] = report["global_settings_sha256_before"] == report["global_settings_sha256_after"]
        if cli is not None:
            report["binary_sha256_after"] = file_digest(cli)
            report["binary_preserved"] = report["binary_sha256_after"] == report.get("binary_sha256_before")
        if not report["cleanup_complete"] or not report["global_settings_preserved"] or not report.get("binary_preserved"):
            report.update(status="unverified", reason=report.get("reason", "preservation_or_cleanup_unverified"))
        write_result(output, report)
    print(json.dumps({key: report.get(key) for key in ("status", "reason", "cases", "local_shell_commands_submitted",
        "cleanup_complete", "global_settings_preserved", "binary_preserved")}, ensure_ascii=False))
    return 0 if report.get("audit_completed") and report["status"] != "unverified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
