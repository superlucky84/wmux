#!/usr/bin/env python3
"""Phase 0: owned Antigravity ! command; no model prompts or account extraction."""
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

from binding import BindingError, canonical_uuid, capture_pane
from probe import file_digest, private_json, process_stopped, tmux_for
from session_command import read_private
from antigravity_session_command import edit_group

sys.path.append(str(Path(__file__).resolve().parents[1] / "antigravity"))
from hook_probe import restore_fixture_hooks
from metadata import metadata_environment, run_metadata_command, verify_archive_binary


def diagnostic_lines(visible):
    # Keep native menu/composer markers only, never the account banner or full screen.
    return [line for line in visible.splitlines() if re.search(
        r"Hooks|hook types|PreToolUse|PostToolUse|PreInvocation|PostInvocation|SessionStart|Stop|wmux-fixture|Navigate|WMUX_LOCAL", line)]


def preinvocation_navigation(visible):
    events = ("PreToolUse", "PostToolUse", "PreInvocation", "PostInvocation", "Stop")
    rows = re.findall(r"(?m)^\s*> (PreToolUse|PostToolUse|PreInvocation|PostInvocation|Stop)\s", visible)
    if len(rows) != 1:
        raise BindingError("native_hook_menu_selection_unverified")
    delta = events.index("PreInvocation") - events.index(rows[0])
    return (["Down"] if delta > 0 else ["Up"]) * abs(delta)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--binary", required=True)
    parser.add_argument("--manifest", required=True)
    parser.add_argument("--archive", required=True)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    project = Path(args.project).resolve(strict=True)
    binary = Path(args.binary).resolve(strict=True)
    manifest = json.loads(Path(args.manifest).read_text())
    digest = verify_archive_binary(binary, Path(args.archive), manifest)
    report = {"schema_version": 1, "provider": "antigravity", "fixture_only": True,
              "status": "unverified", "provider_submissions": 0, "assistant_responses": 0,
              "local_shell_commands_submitted": 0, "http_model_request_count": "not_measured",
              "credential_files_read_directly": False, "native_peer_messages_sent": 0,
              "product_membership_registry_verified": False, "binary_sha256_before": digest,
              "archive_verified": True, "archive_sha512": manifest["sha512"], "source_url": manifest["url"],
              "source_sha256": {name: file_digest(Path(__file__).with_name(name)) for name in
                                ("antigravity_session_command.py", "antigravity_session_flow_probe.py")},
              "commands": [], "cases": {}}
    settings = [Path.home() / ".gemini" / "antigravity-cli" / "settings.json",
                Path.home() / ".gemini" / "config" / "hooks.json"]
    def settings_hashes():
        return {str(path): file_digest(path) if path.exists() else None for path in settings}
    report["global_settings_sha256_before"] = settings_hashes()
    hook_path = project / ".agents" / "hooks.json"
    if hook_path.is_symlink() or hook_path.parent.is_symlink():
        parser.error("fixture hook path must not be a symlink")
    original = hook_path.read_bytes() if hook_path.exists() else None
    baseline = json.loads(original) if original is not None else {}
    if not isinstance(baseline, dict):
        parser.error("fixture hooks must be an object")
    made_directory = not hook_path.parent.exists()
    pane_pid, server_pid, root, installed, tmux = None, None, None, None, None
    try:
        version = run_metadata_command(binary, digest, ["--version"])
        if version.returncode or version.stdout.strip() != manifest["version"]:
            raise BindingError("binary_version_mismatch")
        report["provider_version"] = version.stdout.strip()
        with tempfile.TemporaryDirectory(prefix="wmux-agy-flow-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            owner, events, statuses = root / "owner.json", root / "events.jsonl", root / "status.jsonl"
            env = metadata_environment({key: value for key, value in os.environ.items()
                                        if key not in ("TMUX", "TMUX_PANE")})
            tmux = tmux_for(root, env)
            def pane():
                return capture_pane(tmux, root / "tmux.sock", "%0")
            def screen():
                return tmux("capture-pane", "-p", "-t", "%0")
            def wait(check, reason, seconds=15):
                deadline = time.monotonic() + seconds
                while time.monotonic() < deadline:
                    result = check()
                    if result:
                        return result
                    time.sleep(.1)
                raise BindingError(reason)
            command_script = Path(__file__).with_name("antigravity_session_command.py").resolve()
            status_command = shlex.join([sys.executable, "-B", str(command_script), "statusline", "--owner", str(owner),
                                         "--result", str(statuses)])
            session_settings = {"toolPermission": "strict", "notifications": False,
                                "statusLine": {"type": "command", "command": status_command,
                                               "stack_with_default": True}}
            config = dict(baseline)
            config["wmux-local-only-gate"] = {name: [{"type": "command", "timeout": 10,
                "command": shlex.join([sys.executable, "-B", str(command_script), "hook", "--owner", str(owner),
                                        "--result", str(events), "--event", name, "--role", "guard"])}]
                for name in ("SessionStart", "PreInvocation", "PostInvocation", "Stop")}
            if "wmux-local-only-gate" in baseline:
                raise BindingError("fixture_hook_name_collision")
            def session_hook(role):
                return {event: [{"type": "command", "timeout": 10, "command": shlex.join(
                    [sys.executable, "-B", str(command_script), "hook", "--owner", str(owner),
                     "--result", str(events), "--event", event, "--role", role])}]
                    for event in ("SessionStart", "PreInvocation")}
            existing_name, added_name, owned_name = "wmux-fixture-existing", "wmux-fixture-added", "wmux-fixture-owned"
            if any(name in config for name in (existing_name, added_name, owned_name)):
                raise BindingError("fixture_hook_name_collision")
            existing_group, added_group, owned_group = (session_hook(role) for role in ("existing", "added", "owned"))
            config[existing_name] = existing_group
            hook_path.parent.mkdir(mode=0o700, exist_ok=True)
            installed = (json.dumps(config) + "\n").encode()
            hook_path.write_bytes(installed)
            try:
                tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "180", "-y", "60",
                     str(binary), "--settings", json.dumps(session_settings),
                     "--model", "gemini-3.8-flash-low")
                current = pane()
                pane_pid, server_pid = current.pid, current.server_pid
                private_json(owner, {"fixture_only": True, "pane": asdict(current)})
                report["pane"] = asdict(current)
                wait(lambda: "Antigravity CLI" in screen(), "native_tui_startup_unverified")
                time.sleep(4)
                visible = screen()
                if "Do you trust the contents of this project?" in visible:
                    raise BindingError("fixture_trust_required")
                match = re.search(r"Antigravity CLI ([0-9.]+)", visible)
                if not match or match[1] != manifest["version"]:
                    report["startup_diagnostic"] = diagnostic_lines(visible)
                    raise BindingError("native_tui_version_unverified")
                report["native_tui_version"] = match[1]
                def status_rows():
                    if not statuses.exists():
                        return []
                    return [json.loads(row) for row in statuses.read_text().splitlines()]
                wait(lambda: status_rows(), "owned_statusline_not_observed")
                report["statusline_before_shell"] = status_rows()[-1]
                def submit(text):
                    if pane() != current:
                        raise BindingError("owned_keyboard_target_changed")
                    tmux("send-keys", "-t", "%0", "-l", "--", text)
                    time.sleep(.2)
                    if text.split()[0] not in screen():
                        raise BindingError("local_command_not_visible")
                    tmux("send-keys", "-t", "%0", "Enter")
                def inspect_shell():
                    result_path = root / ("inspect-" + str(len(report["commands"]) + 1) + ".json")
                    text = shlex.join([sys.executable, "-B", str(command_script), "inspect", "--owner", str(owner),
                                       "--result", str(result_path)])
                    tmux("send-keys", "-t", "%0", "-l", "--", "!")
                    time.sleep(.3)
                    visible = screen()
                    report["shell_mode_observed"] = bool(re.search(r"(?i)(shell|bash) (mode|command)", visible))
                    if not report["shell_mode_observed"]:
                        raise BindingError("native_shell_mode_unverified_before_submission")
                    report["local_shell_commands_submitted"] += 1
                    submit(text)
                    result = wait(lambda: read_private(result_path) if result_path.exists() else None,
                                  "local_shell_result_not_observed")
                    report["commands"].append(result)
                    wait(lambda: canonical_uuid(status_rows()[-1]["conversation_id"]), "shell_statusline_id_not_observed")
                    time.sleep(.5)
                    return result
                result = inspect_shell()
                report["local_shell_identity_status"] = result["status"]
                report["local_shell_identity_reason"] = result.get("reason")
                report["cases"]["owned_shell_command_observed"] = {"passed": result.get("caller_descendant_verified") is True,
                    "native_identity_verified": result["status"] == "identity_verified"}
                time.sleep(.5)
                report["statusline_after_shell"] = status_rows()[-1]

                def save_config(value):
                    nonlocal installed
                    if hook_path.is_symlink() or hook_path.read_bytes() != installed:
                        raise BindingError("fixture_hooks_changed_before_edit")
                    installed = (json.dumps(value) + "\n").encode()
                    hook_path.write_bytes(installed)

                def listed(names, absent=()):
                    submit("/hooks")
                    try:
                        wait(lambda: "PreToolUse" in screen() and "PreInvocation" in screen(),
                             "native_hook_events_not_visible")
                    except BindingError:
                        report["hook_menu_diagnostic"] = diagnostic_lines(screen())
                        raise
                    report["native_hook_events_listed"] = {event: event in screen() for event in
                        ("SessionStart", "PreToolUse", "PostToolUse", "PreInvocation", "PostInvocation", "Stop")}
                    keys = preinvocation_navigation(screen())
                    if keys:
                        tmux("send-keys", "-t", "%0", *keys)
                    time.sleep(.15)
                    if not re.search(r"(?m)^\s*> PreInvocation\s", screen()):
                        raise BindingError("native_preinvocation_not_selected")
                    tmux("send-keys", "-t", "%0", "Enter")
                    wait(lambda: existing_name in screen(), "native_existing_hook_not_visible")
                    try:
                        wait(lambda: all(name in screen() for name in names) and not any(name in screen() for name in absent),
                             "native_hook_list_does_not_match_saved_config")
                    except BindingError:
                        report["last_hook_screen"] = diagnostic_lines(screen())
                        matched = False
                    else:
                        matched = True
                    visible = screen()
                    report["last_hook_screen"] = diagnostic_lines(visible)
                    tmux("send-keys", "-t", "%0", "Escape")
                    time.sleep(.15)
                    tmux("send-keys", "-t", "%0", "Escape")
                    time.sleep(.15)
                    if matched:
                        report.pop("last_hook_screen", None)
                    return matched

                if not listed((existing_name,), (owned_name, added_name)):
                    raise BindingError("initial_native_hook_list_unverified")
                report["cases"]["existing_hook_listed"] = {"passed": True, "runtime_observed": False}
                config = edit_group(config, owned_name, owned_group, True)
                save_config(config)
                observed = listed((existing_name, owned_name))
                report["cases"]["setup_listed_while_running"] = {"passed": observed, "file_saved": True,
                    "native_list_matches": observed, "runtime_observed": False}
                print("[antigravity-local] setup native list: " + str(observed), file=sys.stderr, flush=True)
                duplicate = edit_group(config, owned_name, owned_group, True)
                if duplicate != config:
                    raise BindingError("fixture_setup_not_idempotent")
                report["cases"]["setup_idempotent"] = {"passed": True, "owned_group_count": 1}
                config[added_name] = added_group
                save_config(config)
                observed = listed((existing_name, owned_name, added_name))
                report["cases"]["later_user_hook_listed"] = {"passed": observed, "file_saved": True,
                    "native_list_matches": observed, "runtime_observed": False}
                print("[antigravity-local] later user native list: " + str(observed), file=sys.stderr, flush=True)
                config = edit_group(config, owned_name, owned_group, False)
                save_config(config)
                observed = listed((existing_name, added_name), (owned_name,))
                report["cases"]["remove_preserves_user_hooks"] = {"passed": config[existing_name] == existing_group
                    and config[added_name] == added_group and owned_name not in config, "native_list_matches": observed,
                    "runtime_observed": False, "scope": "file preservation; runtime removal unverified"}
                print("[antigravity-local] remove native list: " + str(observed), file=sys.stderr, flush=True)
                config = edit_group(config, owned_name, owned_group, True)
                save_config(config)
                observed = listed((existing_name, added_name, owned_name))
                report["cases"]["reapply_listed"] = {"passed": observed, "file_saved": True,
                    "native_list_matches": observed, "runtime_observed": False}
                print("[antigravity-local] reapply native list: " + str(observed), file=sys.stderr, flush=True)
                offset = len(status_rows())
                submit("/clear")
                wait(lambda: len(status_rows()) > offset, "statusline_not_observed_after_clear")
                wait(lambda: "WMUX_LOCAL_UNVERIFIED" not in screen(), "native_clear_not_consumed")
                report["statusline_after_clear"] = status_rows()[-1]
                old_id = report["statusline_after_shell"]["conversation_id"]
                wait(lambda: status_rows()[-1]["conversation_id"] != old_id, "clear_statusline_id_not_changed")
                report["statusline_after_clear"] = status_rows()[-1]
                report["cases"]["clear_command_consumed"] = {"passed": pane() == current,
                    "statusline_id_changed_or_reset": True}
                inspect_shell()
                report["statusline_after_new_shell"] = status_rows()[-1]
                changed = report["statusline_after_new_shell"]["conversation_id"] != report["statusline_after_shell"]["conversation_id"]
                if not changed or pane() != current:
                    raise BindingError("native_new_statusline_id_unverified")
                report["cases"]["new_native_statusline_id"] = {"passed": True, "same_pane_process": True,
                    "source": "owned statusLine callback; local RPC not established"}
                report["native_statusline_id_changed"] = True
                report["native_rpc_conversation_binding_verified"] = False
                observed = listed((existing_name, added_name, owned_name))
                report["cases"]["hook_list_after_clear"] = {"passed": observed, "native_list_matches": observed,
                    "runtime_observed": False}
                report["participation_status"] = "unverified_missing_shell_connection_metadata"
                report["live_hook_apply_status"] = "unverified_runtime_not_observed"
                report["audit_completed"] = True
                report["status"] = "local_interface_audited_with_limits"
            finally:
                try:
                    report["diagnostic_screen_markers"] = {key: key.lower() in screen().lower() for key in
                        ("shell", "bash", "WMUX_LOCAL_", "WMUX_LOCAL_ONLY_GATE", "Requesting permission", "not found")}
                except subprocess.SubprocessError:
                    pass
                if events.exists():
                    report["hook_events"] = [json.loads(row) for row in events.read_text().splitlines()]
                report["statusline_observations"] = status_rows() if "status_rows" in locals() else []
                report["hook_runtime_status"] = "observed" if report.get("hook_events") else "not_observed"
                cleanup_errors = []
                try:
                    tmux("kill-server")
                    report["fixture_server_stop_requested"] = True
                except subprocess.SubprocessError as error:
                    cleanup_errors.append({"stage": "server", "error": type(error).__name__})
                try:
                    report["project_hooks_restored"] = restore_fixture_hooks(hook_path, original, installed)
                    if made_directory:
                        hook_path.parent.rmdir()
                except (OSError, RuntimeError) as error:
                    cleanup_errors.append({"stage": "hooks", "error": type(error).__name__})
                if cleanup_errors:
                    report["cleanup_errors"] = cleanup_errors
    except (BindingError, OSError, ValueError, TypeError, subprocess.SubprocessError) as error:
        report.update(status="unverified", reason=str(error) if isinstance(error, BindingError) else type(error).__name__)
    finally:
        report["binary_sha256_after"] = file_digest(binary)
        report["binary_preserved"] = report["binary_sha256_after"] == digest
        report["global_settings_sha256_after"] = settings_hashes()
        report["global_settings_preserved"] = report["global_settings_sha256_before"] == report["global_settings_sha256_after"]
        for label, pid in (("owned_pane_stopped", pane_pid), ("owned_server_stopped", server_pid)):
            deadline = time.monotonic() + 5
            while pid is not None and not process_stopped(pid) and time.monotonic() < deadline:
                time.sleep(.1)
            report[label] = pid is None or process_stopped(pid)
        report["temporary_directory_removed"] = root is None or not root.exists()
        report["cleanup_complete"] = (not report.get("cleanup_errors") and report.get("project_hooks_restored") is True
                                      and report["owned_pane_stopped"] and report["owned_server_stopped"]
                                      and report["temporary_directory_removed"])
        if not all(report[key] for key in ("binary_preserved", "global_settings_preserved", "cleanup_complete")):
            report.update(status="unverified", reason=report.get("reason", "preservation_or_cleanup_unverified"))
        Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({key: report.get(key) for key in ("status", "reason", "commands", "cases", "project_hooks_restored",
          "binary_preserved", "global_settings_preserved", "owned_pane_stopped", "owned_server_stopped")}, ensure_ascii=False))
    return 0 if report["status"] != "unverified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
