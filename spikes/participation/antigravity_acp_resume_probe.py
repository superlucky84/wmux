#!/usr/bin/env python3
"""Compare public ACP resume with one live, owned Antigravity TUI."""
import argparse
from dataclasses import asdict
import json
import os
from pathlib import Path
import re
import select
import shlex
import subprocess
import sys
import tempfile
import time

from antigravity_restart_probe import wait
from binding import BindingError, canonical_uuid, capture_pane, check_pane
from probe import file_digest, private_json, process_stopped, tmux_for
from session_command import write_result

from metadata import metadata_environment, run_metadata_command, verify_archive_binary


def acp_request(process, buffer, request_id, method, params, notifications, expected_cid=None):
    request = {"jsonrpc": "2.0", "id": request_id, "method": method, "params": params}
    process.stdin.write((json.dumps(request) + "\n").encode())
    process.stdin.flush()
    deadline = time.monotonic() + 20
    while len(notifications) <= 64:
        if b"\n" not in buffer:
            remaining = deadline - time.monotonic()
            if remaining <= 0 or not select.select([process.stdout], [], [], remaining)[0]:
                raise BindingError("acp_response_timeout")
            chunk = os.read(process.stdout.fileno(), 65536)
            if not chunk:
                raise BindingError("acp_response_eof")
            buffer.extend(chunk)
            if len(buffer) > 2 << 20:
                raise BindingError("acp_response_too_large")
            continue
        line, _, remainder = buffer.partition(b"\n")
        buffer[:] = remainder
        response = json.loads(line)
        if not isinstance(response, dict) or response.get("jsonrpc") != "2.0":
            raise BindingError("acp_response_invalid")
        if "method" in response:
            data = response.get("params")
            if ("id" in response or response["method"] != "session/update" or expected_cid is None
                    or not isinstance(data, dict) or data.get("sessionId") != expected_cid):
                raise BindingError("acp_unsolicited_or_unbound_message")
            update = data.get("update", {})
            kind = update.get("sessionUpdate") if isinstance(update, dict) else None
            if kind not in ("available_commands_update", "current_mode_update", "config_option_update", "session_info_update"):
                raise BindingError("acp_resume_non_metadata_update")
            notifications.append(kind)
            continue
        if type(response.get("id")) is not int or response["id"] != request_id:
            raise BindingError("acp_response_id_mismatch")
        if ("result" in response) == ("error" in response):
            raise BindingError("acp_result_envelope_invalid")
        return response
    raise BindingError("acp_notification_limit")


def session_resume_params(active, project):
    cid = active.get("conversation_id")
    if (not canonical_uuid(cid) or active.get("session_id_matches") is not True
            or active.get("agent_state") != "idle" or active.get("owned_process_chain") is not True
            or active.get("project") != str(project)):
        raise BindingError("owned_idle_cid_unverified")
    return {"sessionId": cid, "cwd": str(project), "mcpServers": []}


def probe_acp(binary, env, root, project, active, pane_live, report):
    command = [str(binary), "acp", "--stdio", "--disable-telemetry", "--include-default-customizations=false",
               "--log-file", str(root / "acp.log")]
    with subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                          cwd=project, env=env) as child:
        try:
            report["acp_pid"] = child.pid
            if child.pid == active["pid"]:
                raise BindingError("acp_child_not_distinct")
            buffer, notifications = bytearray(), []
            report["acp_notifications"] = notifications
            report["acp_methods"].append("initialize")
            response = acp_request(child, buffer, 1, "initialize", {"protocolVersion": 1, "clientCapabilities": {},
                                   "clientInfo": {"name": "wmux-phase0", "version": "0.1.0"}}, notifications)
            result = response.get("result")
            if not isinstance(result, dict) or type(result.get("protocolVersion")) is not int or result["protocolVersion"] != 1:
                raise BindingError("acp_version_negotiation_failed")
            caps = result.get("agentCapabilities", {})
            sessions = caps.get("sessionCapabilities", {}) if isinstance(caps, dict) else {}
            can_resume = isinstance(sessions, dict) and isinstance(sessions.get("resume"), dict)
            report["initialize"] = {"protocol_version": 1, "resume_advertised": can_resume,
                                     "load_advertised": isinstance(caps, dict) and caps.get("loadSession") is True}
            if not can_resume:
                report["resume"] = {"outcome": "not_advertised"}
                return
            pane_live()
            params = session_resume_params(active, project)
            report["acp_methods"].append("session/resume")
            response = acp_request(child, buffer, 2, "session/resume", params, notifications, params["sessionId"])
            if "error" in response:
                error = response["error"]
                if not isinstance(error, dict) or type(error.get("code")) is not int:
                    raise BindingError("acp_error_envelope_invalid")
                message = str(error.get("message", "")).lower()
                category = "unclassified"
                if error["code"] == -32000:
                    category = "authentication_required"
                elif error["code"] == -32002 or any(word in message for word in ("not found", "unknown session", "no conversation")):
                    category = "session_not_found"
                report["resume"] = {"outcome": "error", "code": error["code"], "category": category}
            elif isinstance(response["result"], dict):
                result = response["result"]
                reported_cid = result.get("sessionId")
                if reported_cid is not None and reported_cid != params["sessionId"]:
                    raise BindingError("acp_resumed_different_cid")
                report["resume"] = {"outcome": "success", "returned_cid_matches": reported_cid == params["sessionId"],
                                    "model_state_present": "models" in result or "configOptions" in result}
            else:
                raise BindingError("acp_resume_result_invalid")
            pane_live()
            report["tui_pane_unchanged_during_resume"] = True
        finally:
            child.stdin.close()
            try:
                report["acp_exit_code"] = child.wait(timeout=6)
            except subprocess.TimeoutExpired:
                child.terminate()
                try:
                    report["acp_exit_code"] = child.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    child.kill()
                    report["acp_exit_code"] = child.wait(timeout=5)
            report["acp_waited"] = True


def run_tui(binary, project, root, version, report):
    env = metadata_environment({key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")})
    tmux = tmux_for(root, env)
    socket = root / "tmux.sock"
    owner, statuses = root / "owner.json", root / "status.jsonl"
    helper = Path(__file__).with_name("antigravity_session_command.py").resolve()
    status_command = shlex.join([sys.executable, "-B", str(helper), "statusline", "--owner", str(owner), "--result", str(statuses)])
    settings = {"toolPermission": "strict", "notifications": False,
                "statusLine": {"command": status_command, "stack_with_default": True}}

    def pane():
        return capture_pane(tmux, socket, "%0")

    def screen():
        return tmux("capture-pane", "-p", "-t", "%0")

    def owned_status():
        if not statuses.exists():
            return None
        lines = statuses.read_bytes().split(b"\n")[:-1]
        if not lines:
            return None
        row = json.loads(lines[-1])
        return row if row.get("pid") == current.pid and row.get("process_started") == current.process_started else None

    def idle_cid():
        seen = owned_status()
        return seen if seen and canonical_uuid(seen.get("conversation_id")) and seen.get("agent_state") == "idle" else None

    def submit(text, visible):
        check_pane(current, pane())
        tmux("send-keys", "-t", "%0", "-l", "--", text)
        wait(lambda: visible in screen(), "owned_local_command_not_visible", 5)
        check_pane(current, pane())
        tmux("send-keys", "-t", "%0", "Enter")

    try:
        tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "160", "-y", "45", str(binary),
             "--settings", json.dumps(settings), "--model", "gemini-3.8-flash-low")
        current = pane()
        report["tui"] = asdict(current)
        tmux("set-window-option", "-t", "fixture:0", "remain-on-exit", "on")
        private_json(owner, {"fixture_only": True, "pane": asdict(current)})
        wait(lambda: f"Antigravity CLI {version}" in screen(), "owned_tui_not_ready")
        if "Do you trust the contents of this project?" in screen():
            raise BindingError("fixture_trust_required")
        before = wait(lambda: (row := owned_status()) and row.get("agent_state") == "idle" and row,
                      "owned_idle_status_not_observed")
        if before.get("conversation_id") is not None:
            raise BindingError("initial_tui_already_has_conversation")
        tmux("send-keys", "-t", "%0", "-l", "--", "!")
        wait(lambda: re.search(r"(?i)(shell|bash) (mode|command)", screen()), "owned_shell_mode_unverified")
        marker = "WMUX_ACP_FIXTURE_LOCAL_SHELL"
        submit("printf '%s%s\\n' WMUX_ACP_FIXTURE_ LOCAL_SHELL", "printf")
        report["local_shell_commands"] = 1
        wait(lambda: marker in screen(), "owned_shell_output_not_observed")
        active = wait(idle_cid, "owned_shell_cid_not_observed")
        report["tui_status_before_acp"] = active

        def pane_live():
            check_pane(current, pane())
            seen = idle_cid()
            if seen is None or seen["conversation_id"] != active["conversation_id"]:
                raise BindingError("original_tui_cid_changed")
            report["tui_status_after_acp"] = seen

        probe_acp(binary, env, root, project, active, pane_live, report)
        pane_live()
        print("[antigravity-acp] own TUI and ACP response compared", file=sys.stderr, flush=True)
        submit("/exit", "/exit")
        wait(lambda: process_stopped(current.pid), "owned_tui_exit_unverified")
        report["native_tui_exit"] = True
    finally:
        if socket.exists():
            tmux("kill-server")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("project", "binary", "manifest", "archive", "output"):
        parser.add_argument("--" + name, required=True, type=Path)
    args = parser.parse_args()
    binary, project = args.binary.resolve(strict=True), args.project.resolve(strict=True)
    if not project.is_dir() or args.output.exists() or args.output.is_symlink():
        parser.error("expected an existing fixture workspace and a new output path")
    manifest = json.loads(args.manifest.read_text())
    settings_paths = [Path.home() / ".gemini" / "antigravity-cli" / "settings.json",
                      Path.home() / ".gemini" / "config" / "hooks.json", project / ".agents" / "hooks.json"]

    def settings_hashes():
        return {str(path): file_digest(path) if path.exists() else None for path in settings_paths}

    report = {"schema_version": 1, "provider": "antigravity", "fixture_only": True, "status": "unverified",
              "scope": "public ACP resume negotiation against only this run's own live TUI CID",
              "acp_methods": [], "provider_prompt_submissions": 0, "assistant_responses": 0,
              "http_model_request_count": "not_measured", "local_shell_commands": 0,
              "same_running_tui_authenticated_binding_verified": False,
              "source_sha256": file_digest(Path(__file__)), "existing_settings_sha256_before": settings_hashes()}
    original_hash, root = None, None
    try:
        original_hash = verify_archive_binary(binary, args.archive, manifest)
        report.update(archive_sha512=manifest["sha512"], binary_sha256_before=original_hash)
        version = run_metadata_command(binary, original_hash, ["--version"])
        help_result = run_metadata_command(binary, original_hash, ["help", "acp"])
        if (version.returncode or version.stdout.strip() != manifest["version"] or help_result.returncode
                or "--include-default-customizations" not in help_result.stdout + help_result.stderr):
            raise BindingError("public_acp_interface_unverified")
        report["provider_version"] = version.stdout.strip()
        with tempfile.TemporaryDirectory(prefix="wmux-agy-acp-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            report["temporary_root"] = str(root)
            run_tui(binary, project, root, report["provider_version"], report)
        report["audit_completed"] = True
    except (BindingError, OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, BindingError) else type(error).__name__
    finally:
        expected_pids = [report["tui"][key] for key in ("pid", "server_pid")] if "tui" in report else []
        if "acp_pid" in report:
            expected_pids.append(report["acp_pid"])
        report["original_pids_stopped"] = [pid for pid in expected_pids if process_stopped(pid)]
        report["cleanup_complete"] = bool(root and not root.exists() and expected_pids == report["original_pids_stopped"])
        report["existing_settings_preserved"] = settings_hashes() == report["existing_settings_sha256_before"]
        report["binary_sha256_after"] = file_digest(binary)
        if (report.get("audit_completed") and report["cleanup_complete"] and report["existing_settings_preserved"]
                and original_hash == report["binary_sha256_after"]):
            report["status"] = "public_acp_resume_audited"
        write_result(args.output, report)
    return 0 if report["status"] == "public_acp_resume_audited" else 1


if __name__ == "__main__":
    sys.exit(main())
