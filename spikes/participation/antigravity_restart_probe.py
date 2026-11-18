#!/usr/bin/env python3
"""Phase 0: owned Antigravity cold hook loads and explicit own-CID resume."""
import argparse
from dataclasses import asdict
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tempfile
import time

from antigravity_session_flow_probe import preinvocation_navigation
from binding import BindingError, canonical_uuid, capture_pane, check_pane
from probe import file_digest, private_json, process_stopped, tmux_for
from session_command import read_private

sys.path.append(str(Path(__file__).resolve().parents[1] / "antigravity"))
from hook_probe import restore_fixture_hooks
from metadata import metadata_environment, run_metadata_command, verify_archive_binary


def resume_arguments(cid, observed_owned_ids):
    if not canonical_uuid(cid) or cid not in observed_owned_ids:
        raise BindingError("resume_id_not_created_in_owned_fixture")
    return ["--conversation", cid]


def owned_hook_rows(visible, prefix="wmux-restart"):
    result = {}
    for line in visible.splitlines():
        match = re.match(r"^\s*(?:>\s*)?\[(" + re.escape(prefix) + r"-[a-z]+)\]\s+", line)
        if match:
            if match[1] in result or "(workspace)" not in line:
                raise BindingError("owned_hook_menu_source_unverified")
            result[match[1]] = line.strip()
    return result


def wait(check, reason, seconds=20):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        result = check()
        if result:
            return result
        time.sleep(.1)
    raise BindingError(reason)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("project", "binary", "manifest", "archive", "output"):
        parser.add_argument("--" + name, required=True)
    args = parser.parse_args()
    project, binary = Path(args.project).resolve(strict=True), Path(args.binary).resolve(strict=True)
    manifest = json.loads(Path(args.manifest).read_text())
    digest = verify_archive_binary(binary, Path(args.archive), manifest)
    hook_path = project / ".agents" / "hooks.json"
    if hook_path.is_symlink() or hook_path.parent.is_symlink():
        parser.error("fixture hook path must not be a symlink")
    original = hook_path.read_bytes() if hook_path.exists() else None
    baseline = json.loads(original) if original is not None else {}
    names = {role: "wmux-restart-" + role for role in ("guard", "existing", "owned", "later")}
    if not isinstance(baseline, dict) or any(name in baseline for name in names.values()):
        parser.error("fixture hook configuration collision")
    made_directory = not hook_path.parent.exists()
    global_paths = [Path.home() / ".gemini" / "antigravity-cli" / "settings.json",
                    Path.home() / ".gemini" / "config" / "hooks.json"]
    def global_hashes():
        return {str(path): file_digest(path) if path.exists() else None for path in global_paths}
    report = {"schema_version": 1, "provider": "antigravity", "fixture_only": True, "status": "unverified",
              "provider_submissions": 0, "assistant_responses": 0, "native_peer_messages_sent": 0,
              "http_model_request_count": "not_measured", "credential_files_read_directly": False,
              "conversation_picker_opened": False, "global_settings_changed_intentionally": False,
              "scope": "cold project hook configuration and resume of this run's own shell-only conversation",
              "product_membership_registry_verified": False, "native_rpc_binding_verified": False,
              "binary_sha256_before": digest, "archive_sha512": manifest["sha512"], "archive_verified": True,
              "source_url": manifest["url"], "global_settings_sha256_before": global_hashes(),
              "source_sha256": {name: file_digest(Path(__file__).with_name(name)) for name in
                  ("antigravity_restart_probe.py", "antigravity_session_command.py", "antigravity_session_flow_probe.py",
                   "binding.py", "session_command.py")},
              "local_shell_commands_submitted": 0, "panes": [], "stages": [], "cases": {}, "commands": []}
    installed, root, tmux, server_pid = None, None, None, None
    current = None
    owned_ids = set()

    def passed(name, **facts):
        report["cases"][name] = {"passed": True, **facts}
        print("[antigravity-restart] " + name, file=sys.stderr, flush=True)

    try:
        version = run_metadata_command(binary, digest, ["--version"])
        help_result = run_metadata_command(binary, digest, ["--help"])
        if (version.returncode or version.stdout.strip() != manifest["version"] or help_result.returncode
                or "--conversation" not in help_result.stdout + help_result.stderr):
            raise BindingError("native_resume_interface_unverified")
        report["provider_version"] = version.stdout.strip()
        with tempfile.TemporaryDirectory(prefix="wmux-agy-restart-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            owner, events, statuses = root / "owner.json", root / "hooks.jsonl", root / "status.jsonl"
            env = metadata_environment({key: value for key, value in os.environ.items()
                                        if key not in ("TMUX", "TMUX_PANE")})
            tmux = tmux_for(root, env)
            helper = Path(__file__).with_name("antigravity_session_command.py").resolve()
            status_command = shlex.join([sys.executable, "-B", str(helper), "statusline", "--owner", str(owner),
                                         "--result", str(statuses)])
            settings = {"toolPermission": "strict", "notifications": False,
                        "statusLine": {"command": status_command, "stack_with_default": True}}
            def group(role):
                return {"PreInvocation": [{"type": "command", "timeout": 10, "command": shlex.join(
                    [sys.executable, "-B", str(helper), "hook", "--owner", str(owner), "--result", str(events),
                     "--event", "PreInvocation", "--role", role])}]}
            config = dict(baseline)
            for role in ("guard", "existing", "owned"):
                config[names[role]] = group(role)
            hook_path.parent.mkdir(mode=0o700, exist_ok=True)
            def save():
                nonlocal installed
                if current is not None and not process_stopped(current.pid):
                    raise BindingError("hook_edit_requires_stopped_owned_tui")
                actual = hook_path.read_bytes() if hook_path.exists() else None
                if hook_path.is_symlink() or actual != (original if installed is None else installed):
                    raise BindingError("fixture_hooks_changed_before_cold_edit")
                installed = (json.dumps(config) + "\n").encode()
                hook_path.write_bytes(installed)
            save()
            def pane():
                return capture_pane(tmux, root / "tmux.sock", "%0")
            def screen():
                return tmux("capture-pane", "-p", "-t", "%0")
            def rows():
                if not statuses.exists():
                    return []
                return [json.loads(row) for row in statuses.read_text().splitlines()]
            def latest():
                matches = [row for row in rows() if current is not None and row["pid"] == current.pid
                           and row["process_started"] == current.process_started]
                return matches[-1] if matches else None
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
                wait(lambda: latest(), "owned_statusline_not_observed")
                wait(lambda: latest() and latest()["agent_state"] == "idle", "owned_tui_not_idle_after_launch")
                if "Do you trust the contents of this project?" in screen():
                    raise BindingError("fixture_trust_required")
                if cid is not None:
                    wait(lambda: latest() and latest()["conversation_id"] == cid, "explicit_resume_id_not_observed")
                report["stages"].append({"stage": stage, "pane_pid": current.pid, "pane_started": current.process_started,
                    "resume_id": cid, "project_hook_sha256": file_digest(hook_path), "statusline": latest()})
            def submit(text):
                if pane() != current:
                    raise BindingError("owned_keyboard_target_changed")
                tmux("send-keys", "-t", "%0", "-l", "--", text)
                time.sleep(.2)
                if text.split()[0] not in screen():
                    raise BindingError("owned_local_command_not_visible")
                tmux("send-keys", "-t", "%0", "Enter")
            def inspect_shell():
                result_path = root / ("inspect-" + str(len(report["commands"]) + 1) + ".json")
                tmux("send-keys", "-t", "%0", "-l", "--", "!")
                wait(lambda: re.search(r"(?i)(shell|bash) (mode|command)", screen()), "owned_bash_mode_unverified")
                report["local_shell_commands_submitted"] += 1
                submit(shlex.join([sys.executable, "-B", str(helper), "inspect", "--owner", str(owner),
                                   "--result", str(result_path)]))
                result = wait(lambda: read_private(result_path) if result_path.exists() else None,
                              "owned_shell_result_not_observed")
                report["commands"].append(result)
                wait(lambda: latest() and canonical_uuid(latest()["conversation_id"]), "owned_shell_cid_not_observed")
                time.sleep(.5)
                return latest()["conversation_id"]
            def list_hooks(required, absent=()):
                submit("/hooks")
                wait(lambda: "PreToolUse" in screen() and "PreInvocation" in screen(), "owned_hook_types_not_visible")
                keys = preinvocation_navigation(screen())
                if keys:
                    tmux("send-keys", "-t", "%0", *keys)
                    time.sleep(.15)
                if not re.search(r"(?m)^\s*> PreInvocation\s", screen()):
                    raise BindingError("native_preinvocation_not_selected")
                tmux("send-keys", "-t", "%0", "Enter")
                try:
                    observed = wait(lambda: owned_hook_rows(screen()), "owned_hook_groups_not_visible")
                    report["stages"][-1]["native_hook_rows"] = observed
                    if any(name not in observed for name in required) or any(name in observed for name in absent):
                        raise BindingError("cold_hook_list_does_not_match_config")
                    return observed
                finally:
                    tmux("send-keys", "-t", "%0", "Escape")
                    time.sleep(.15)
                    tmux("send-keys", "-t", "%0", "Escape")
                    time.sleep(.15)
            def stop():
                submit("/exit")
                wait(lambda: process_stopped(current.pid), "owned_exit_not_confirmed")
                report["stages"][-1]["native_exit_confirmed"] = True
            try:
                launch("initial")
                list_hooks((names["guard"], names["existing"], names["owned"]))
                passed("cold_initial_hooks_loaded", runtime_observed=False)
                cid = inspect_shell()
                owned_ids.add(cid)
                original_pane = current
                report["created_owned_conversation_id"] = cid
                passed("owned_shell_created_cid", cid=cid)
                stop()
                config[names["later"]] = group("later")
                config[names["owned"]] = {**group("owned"), "enabled": False}
                save()
                launch("disabled_and_resumed", cid)
                try:
                    check_pane(original_pane, current)
                except BindingError as error:
                    if str(error) != "pane_binding_changed":
                        raise
                    passed("old_pane_rejected_after_resume", reason=str(error), same_native_id=True)
                else:
                    raise BindingError("old_pane_binding_accepted_after_restart")
                passed("explicit_owned_cid_resumed", cid=latest()["conversation_id"], new_pid=current.pid)
                observed = list_hooks((names["guard"], names["existing"], names["later"]))
                report["disabled_hook_native_observation"] = {
                    "group_visible": names["owned"] in observed,
                    "explicit_disabled_text": bool(re.search(r"\bdisabled\b|\[off\]", observed.get(names["owned"], ""), re.I)),
                    "file_enabled": config[names["owned"]]["enabled"], "runtime_verified": False}
                if inspect_shell() != cid:
                    raise BindingError("resumed_shell_changed_conversation")
                passed("resumed_shell_preserves_cid", shell_connection_status=report["commands"][-1]["status"])
                stop()
                del config[names["owned"]]
                save()
                launch("removed_and_resumed", cid)
                list_hooks((names["guard"], names["existing"], names["later"]), (names["owned"],))
                passed("cold_remove_loaded_and_user_hooks_preserved", runtime_observed=False)
                stop()
                config[names["owned"]] = group("owned")
                save()
                launch("reapplied_and_resumed", cid)
                list_hooks(tuple(names.values()))
                passed("cold_reapply_loaded_and_user_hooks_preserved", runtime_observed=False)
                stop()
                report.update(status="cold_hook_and_explicit_resume_verified_with_runtime_limits",
                              audit_completed=True, runtime_hook_status="unverified_no_invocation",
                              participation_status="unverified_shell_connection_metadata_absent")
            finally:
                report["statusline_observations"] = rows()
                report["hook_events"] = [json.loads(row) for row in events.read_text().splitlines()] if events.exists() else []
                cleanup_errors = []
                try:
                    tmux("kill-server")
                except (OSError, subprocess.SubprocessError) as error:
                    cleanup_errors.append({"stage": "server", "error": type(error).__name__})
                try:
                    report["project_hooks_restored"] = restore_fixture_hooks(hook_path, original, installed)
                    if made_directory:
                        hook_path.parent.rmdir()
                except (OSError, RuntimeError) as error:
                    cleanup_errors.append({"stage": "hooks", "error": type(error).__name__})
                report["cleanup_errors"] = cleanup_errors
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
        if not report["cleanup_complete"] or not report["binary_preserved"] or not report["global_settings_preserved"]:
            report.update(status="unverified", reason=report.get("reason", "preservation_or_cleanup_unverified"))
        Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({key: report.get(key) for key in ("status", "reason", "cases", "disabled_hook_native_observation",
          "cleanup_complete", "binary_preserved", "global_settings_preserved")}, ensure_ascii=False))
    return 0 if report.get("audit_completed") and report["status"] != "unverified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
