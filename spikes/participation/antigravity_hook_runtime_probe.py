#!/usr/bin/env python3
"""Phase 0: cold Antigravity hook runtime with a permanent pre-model gate."""
import argparse
from dataclasses import asdict
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tempfile
import time

from antigravity_restart_probe import owned_hook_rows, resume_arguments, wait
from antigravity_session_flow_probe import preinvocation_navigation
from binding import BindingError, canonical_uuid, capture_pane
from probe import file_digest, private_json, process_stopped, tmux_for

sys.path.append(str(Path(__file__).resolve().parents[1] / "antigravity"))
from hook_probe import restore_fixture_hooks
from metadata import metadata_environment, run_metadata_command, verify_archive_binary


def invocation_evidence(rows, pane, prompt, expected_roles):
    """Negative observations count only after the bound guard's terminal Stop."""
    digest = hashlib.sha256(prompt.encode()).hexdigest()
    selected = [row for row in rows if row.get("pid") == pane.pid
                and row.get("process_started") == pane.process_started
                and row.get("project") == pane.project and row.get("last_user_input_sha256") == digest]
    if any(row.get("event") == "PostInvocation" for row in selected):
        raise BindingError("unexpected_model_invocation")
    gates = [row for row in selected if row.get("event") == "PreInvocation" and row.get("role") == "guard"]
    stops = [row for row in selected if row.get("event") == "Stop" and row.get("role") == "guard"]
    if not gates or not stops:
        return None
    if len(gates) != 1 or len(stops) != 1:
        raise BindingError("guarded_invocation_not_unique")
    cid = gates[0].get("conversation_id")
    if (not canonical_uuid(cid) or any(row.get("conversation_id") != cid
            or row.get("owned_process_chain") is not True for row in selected)
            or gates[0].get("invocationNum") != 0 or stops[0].get("fullyIdle") is not True
            or stops[0].get("terminationReason") != "TERMINAL_CUSTOM_HOOK"):
        raise BindingError("guarded_invocation_terminal_binding_unverified")
    observed = [row.get("role") for row in selected if row.get("event") == "Stop"]
    if set(observed) != set(expected_roles) or len(observed) != len(expected_roles):
        # A concurrent Stop collector may finish after the guard collector.
        return None
    return {"conversation_id": cid, "prompt_sha256": digest, "stop_roles": sorted(observed),
            "events": selected, "gate_before_model": True, "terminal_custom_hook": True}


def runtime_rows(path):
    if not path.exists():
        return []
    body = path.read_bytes()
    if body and not body.endswith(b"\n"):
        raise BindingError("runtime_event_log_incomplete")
    rows = [json.loads(line) for line in body.splitlines()]
    if any(not isinstance(row, dict) for row in rows):
        raise BindingError("runtime_event_log_invalid")
    return rows


def cleanup_runtime_fixture(report, tmux, events, statuses, hook_path, original, installed, made_directory):
    errors = []
    for key, path in (("hook_events", events), ("statusline_observations", statuses)):
        try:
            report[key] = runtime_rows(path)
        except (BindingError, OSError, ValueError) as error:
            report[key] = []
            errors.append({"stage": key, "error": type(error).__name__})
    try:
        tmux("kill-server")
    except (OSError, subprocess.SubprocessError) as error:
        errors.append({"stage": "server", "error": type(error).__name__})
    try:
        report["project_hooks_restored"] = restore_fixture_hooks(hook_path, original, installed)
        if made_directory:
            hook_path.parent.rmdir()
    except (OSError, RuntimeError) as error:
        errors.append({"stage": "hooks", "error": type(error).__name__})
    report["cleanup_errors"] = errors
    if errors:
        report.update(status="unverified", reason="runtime_cleanup_or_log_integrity_unverified")
    if any(row.get("event") == "PostInvocation" for row in report.get("hook_events", [])):
        report.update(status="unverified", reason="unexpected_model_invocation")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("project", "binary", "manifest", "archive", "output"):
        parser.add_argument("--" + name, required=True)
    parser.add_argument("--allow-guarded-invocations", action="store_true")
    args = parser.parse_args()
    if not args.allow_guarded_invocations:
        parser.error("--allow-guarded-invocations is required; model calls remain forbidden")
    output = Path(args.output)
    if output.exists() or output.is_symlink():
        parser.error("output must be a new evidence file")
    project, binary = Path(args.project).resolve(strict=True), Path(args.binary).resolve(strict=True)
    manifest = json.loads(Path(args.manifest).read_text())
    digest = verify_archive_binary(binary, Path(args.archive), manifest)
    hook_path = project / ".agents" / "hooks.json"
    if hook_path.is_symlink() or hook_path.parent.is_symlink():
        parser.error("fixture hook path must not be a symlink")
    original = hook_path.read_bytes() if hook_path.exists() else None
    baseline = json.loads(original) if original is not None else {}
    names = {role: "wmux-runtime-" + role for role in ("guard", "existing", "owned", "later")}
    # Existing executable hooks are outside this probe's reviewed prompt gate.
    if baseline:
        parser.error("runtime fixture requires an empty project hook baseline")
    if not isinstance(baseline, dict):
        parser.error("fixture hooks must be an object")
    made_directory = not hook_path.parent.exists()
    global_paths = [Path.home() / ".gemini" / "antigravity-cli" / "settings.json",
                    Path.home() / ".gemini" / "config" / "hooks.json"]
    def global_hashes():
        return {str(path): file_digest(path) if path.exists() else None for path in global_paths}
    report = {"schema_version": 1, "provider": "antigravity", "fixture_only": True, "status": "unverified",
              "scope": "cold SessionStart/Stop observers with an always-active PreInvocation terminate gate",
              "guarded_inputs_submitted": 0, "confirmed_guarded_inputs": 0,
              "provider_submissions": 0, "assistant_responses": 0, "http_model_request_count": "not_measured",
              "credential_files_read_directly": False, "raw_hook_payloads_saved": False,
              "conversation_picker_opened": False, "native_rpc_binding_verified": False,
              "product_membership_registry_verified": False, "live_reload_verified": False,
              "binary_sha256_before": digest, "archive_verified": True, "archive_sha512": manifest["sha512"],
              "source_url": manifest["url"], "global_settings_sha256_before": global_hashes(),
              "source_sha256": {name: file_digest(Path(__file__).with_name(name)) for name in
                  ("antigravity_hook_runtime_probe.py", "antigravity_restart_probe.py",
                   "antigravity_session_command.py", "antigravity_session_flow_probe.py", "binding.py", "session_command.py")},
              "panes": [], "stages": [], "cases": {}, "invocations": []}
    installed, root, current, server_pid = None, None, None, None
    owned_ids = set()
    config = {}
    def passed(name, **facts):
        report["cases"][name] = {"passed": True, **facts}
        print("[antigravity-runtime] " + name, file=sys.stderr, flush=True)
    try:
        version = run_metadata_command(binary, digest, ["--version"])
        help_result = run_metadata_command(binary, digest, ["--help"])
        if (version.returncode or version.stdout.strip() != manifest["version"] or help_result.returncode
                or "--conversation" not in help_result.stdout + help_result.stderr):
            raise BindingError("native_runtime_interface_unverified")
        report["provider_version"] = version.stdout.strip()
        with tempfile.TemporaryDirectory(prefix="wmux-agy-runtime-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            owner, events, statuses = root / "owner.json", root / "events.jsonl", root / "status.jsonl"
            env = metadata_environment({key: value for key, value in os.environ.items()
                                        if key not in ("TMUX", "TMUX_PANE")})
            tmux = tmux_for(root, env)
            helper = Path(__file__).with_name("antigravity_session_command.py").resolve()
            status_command = shlex.join([sys.executable, "-B", str(helper), "statusline", "--owner", str(owner),
                                         "--result", str(statuses)])
            settings = {"toolPermission": "strict", "notifications": False,
                        "statusLine": {"command": status_command, "stack_with_default": True}}
            def group(role):
                kinds = ("SessionStart", "PreInvocation", "PostInvocation", "Stop") if role == "guard" else ("SessionStart", "Stop")
                return {event: [{"type": "command", "timeout": 10, "command": shlex.join(
                    [sys.executable, "-B", str(helper), "hook", "--owner", str(owner), "--result", str(events),
                     "--event", event, "--role", role])}] for event in kinds}
            for role in ("guard", "existing", "owned"):
                config[names[role]] = group(role)
            reviewed_guard = group("guard")
            hook_path.parent.mkdir(mode=0o700, exist_ok=True)
            def save():
                nonlocal installed
                if current is not None and not process_stopped(current.pid):
                    raise BindingError("hook_edit_requires_stopped_owned_tui")
                actual = hook_path.read_bytes() if hook_path.exists() else None
                if hook_path.is_symlink() or actual != (original if installed is None else installed):
                    raise BindingError("fixture_hooks_changed_before_cold_edit")
                if config.get(names["guard"]) != reviewed_guard:
                    raise BindingError("permanent_guard_changed")
                installed = (json.dumps(config) + "\n").encode()
                hook_path.write_bytes(installed)
            def pane():
                return capture_pane(tmux, root / "tmux.sock", "%0")
            def screen():
                return tmux("capture-pane", "-p", "-t", "%0")
            def latest():
                rows = [row for row in runtime_rows(statuses) if current is not None and row["pid"] == current.pid
                        and row["process_started"] == current.process_started]
                return rows[-1] if rows else None
            def submit(text, guarded=False):
                if pane() != current:
                    raise BindingError("owned_keyboard_target_changed")
                tmux("send-keys", "-t", "%0", "-l", "--", text)
                time.sleep(.2)
                if text not in screen():
                    raise BindingError("owned_command_not_visible")
                if guarded:
                    report["guarded_inputs_submitted"] += 1
                tmux("send-keys", "-t", "%0", "Enter")
            def launch(stage, cid=None):
                nonlocal current, server_pid
                command = [str(binary), "--settings", json.dumps(settings), "--model", "gemini-3.8-flash-low"]
                if cid is not None:
                    command += resume_arguments(cid, owned_ids)
                if current is None:
                    tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "180", "-y", "60", *command)
                    tmux("set-window-option", "-t", "fixture:0", "remain-on-exit", "on")
                else:
                    if not process_stopped(current.pid):
                        raise BindingError("owned_tui_not_stopped_before_resume")
                    tmux("respawn-pane", "-t", "%0", "-c", str(project), *command)
                current = pane()
                server_pid = current.server_pid
                private_json(owner, {"fixture_only": True, "pane": asdict(current)})
                report["panes"].append(asdict(current))
                wait(lambda: re.search(r"Antigravity CLI " + re.escape(manifest["version"]) + r"\b", screen()),
                     "native_tui_startup_unverified")
                wait(lambda: latest() and latest()["agent_state"] == "idle", "owned_tui_not_idle")
                if "Do you trust the contents of this project?" in screen():
                    raise BindingError("fixture_trust_required")
                if cid is not None:
                    wait(lambda: latest() and latest()["conversation_id"] == cid, "explicit_resume_id_not_observed")
                report["stages"].append({"stage": stage, "pid": current.pid, "process_started": current.process_started,
                                         "resume_id": cid, "project_hook_sha256": file_digest(hook_path)})
                submit("/hooks")
                wait(lambda: "PreToolUse" in screen() and "PreInvocation" in screen(), "native_hook_menu_missing")
                keys = preinvocation_navigation(screen())
                if keys:
                    tmux("send-keys", "-t", "%0", *keys)
                    time.sleep(.15)
                if not re.search(r"(?m)^\s*> PreInvocation\s", screen()):
                    raise BindingError("native_preinvocation_not_selected")
                tmux("send-keys", "-t", "%0", "Enter")
                rows = wait(lambda: owned_hook_rows(screen(), "wmux-runtime"), "native_guard_not_listed")
                if set(rows) != {names["guard"]}:
                    raise BindingError("native_guard_group_unverified")
                report["stages"][-1]["native_guard_rows"] = rows
                tmux("send-keys", "-t", "%0", "Escape")
                time.sleep(.15)
                tmux("send-keys", "-t", "%0", "Escape")
                time.sleep(.15)
            def invoke(stage, expected_roles):
                if (pane() != current or hook_path.is_symlink() or hook_path.read_bytes() != installed
                        or config.get(names["guard"]) != reviewed_guard or file_digest(binary) != digest
                        or global_hashes() != report["global_settings_sha256_before"]):
                    raise BindingError("guarded_input_preconditions_changed")
                prompt = "WMUX_HOOK_RUNTIME_GATE_" + stage.upper()
                # No retries: any failure after this point leaves this input unverified.
                submit(prompt, guarded=True)
                observed = wait(lambda: invocation_evidence(runtime_rows(events), current, prompt, expected_roles),
                                "guarded_runtime_events_unverified", 25)
                wait(lambda: "WMUX_LOCAL_ONLY_GATE" in screen(), "native_gate_message_unverified")
                terminal_ns = max(row["observed_ns"] for row in observed["events"])
                wait(lambda: latest() and latest()["conversation_id"] == observed["conversation_id"]
                     and latest()["agent_state"] == "idle" and latest()["observed_ns"] > terminal_ns,
                     "guarded_statusline_id_unverified")
                observed = invocation_evidence(runtime_rows(events), current, prompt, expected_roles)
                if observed is None:
                    raise BindingError("terminal_observer_set_changed")
                if owned_ids and observed["conversation_id"] not in owned_ids:
                    raise BindingError("guarded_resume_conversation_changed")
                report["confirmed_guarded_inputs"] += 1
                report["invocations"].append({"stage": stage, **observed})
                passed(stage, stop_roles=observed["stop_roles"], conversation_id=observed["conversation_id"])
                return observed["conversation_id"]
            def stop():
                submit("/exit")
                wait(lambda: process_stopped(current.pid), "owned_exit_unverified")
                report["stages"][-1]["native_exit_confirmed"] = True
            try:
                save()
                launch("enabled")
                cid = invoke("enabled", ("guard", "existing", "owned"))
                owned_ids.add(cid)
                report["created_owned_conversation_id"] = cid
                stop()
                config[names["later"]] = group("later")
                config[names["owned"]] = {"enabled": False, **group("owned")}
                save()
                launch("disabled", cid)
                invoke("disabled", ("guard", "existing", "later"))
                stop()
                del config[names["owned"]]
                save()
                launch("removed", cid)
                invoke("removed", ("guard", "existing", "later"))
                stop()
                config[names["owned"]] = group("owned")
                save()
                launch("reapplied", cid)
                invoke("reapplied", ("guard", "existing", "owned", "later"))
                stop()
                report.update(status="cold_hook_runtime_verified", audit_completed=True)
            finally:
                cleanup_runtime_fixture(report, tmux, events, statuses, hook_path, original, installed, made_directory)
    except (BindingError, OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as error:
        report.update(status="unverified", reason=str(error) if isinstance(error, BindingError) else type(error).__name__)
    finally:
        report["binary_sha256_after"] = file_digest(binary)
        report["binary_preserved"] = report["binary_sha256_after"] == digest
        report["global_settings_sha256_after"] = global_hashes()
        report["global_settings_preserved"] = report["global_settings_sha256_before"] == report["global_settings_sha256_after"]
        processes = {row["pid"] for row in report["panes"]}
        if server_pid is not None:
            processes.add(server_pid)
        deadline = time.monotonic() + 5
        while any(not process_stopped(pid) for pid in processes) and time.monotonic() < deadline:
            time.sleep(.1)
        report["owned_processes_stopped"] = {str(pid): process_stopped(pid) for pid in sorted(processes)}
        report["temporary_directory_removed"] = root is None or not root.exists()
        report["cleanup_complete"] = (report.get("project_hooks_restored") is True and not report.get("cleanup_errors")
            and all(report["owned_processes_stopped"].values()) and report["temporary_directory_removed"])
        report["provider_submission_status"] = ("blocked_before_model" if report["guarded_inputs_submitted"]
            == report["confirmed_guarded_inputs"] and report.get("status") != "unverified" else "unverified")
        if report["provider_submission_status"] == "unverified":
            report["provider_submissions"] = "unverified"
        if not report["cleanup_complete"] or not report["binary_preserved"] or not report["global_settings_preserved"]:
            report.update(status="unverified", reason=report.get("reason", "preservation_or_cleanup_unverified"))
        output.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({key: report.get(key) for key in ("status", "reason", "cases", "guarded_inputs_submitted",
        "confirmed_guarded_inputs", "cleanup_complete", "binary_preserved", "global_settings_preserved")}, ensure_ascii=False))
    return 0 if report.get("audit_completed") and report["status"] != "unverified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
