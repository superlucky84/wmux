#!/usr/bin/env python3
"""Phase 0: hook startup/reload and Stop/transcript binding in a fresh Claude TUI."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import stat
import subprocess
import sys
import tempfile
import time
import uuid

from hooks import EVENTS
from permission_approval import approved_result, owned_true_call
from reconcile import ProbeFailure, bound_terminal_stop, peer_queued_attachment, peer_receipt, record_text, terminal_reply


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--allow-model-calls", action="store_true")
    parser.add_argument("--output", required=True)
    parser.add_argument("--reload-only", action="store_true",
                        help="project settings watcher with a blocking prompt hook (no model calls expected)")
    parser.add_argument("--interactions", action="store_true",
                        help="permission denial, failed file read and pending question (three fixture prompts)")
    parser.add_argument("--skip-permission", action="store_true",
                        help="with --interactions, run only failed read and pending question (two prompts)")
    parser.add_argument("--question-only", action="store_true",
                        help="with --interactions, check only a pending question (one prompt)")
    parser.add_argument("--peer-during-question", action="store_true",
                        help="with --question-only: queue one peer input while waiting, then select fixture Alpha (two inputs)")
    parser.add_argument("--permission-only", action="store_true",
                        help="with --interactions: request and cancel only the owned Bash permission (one input)")
    parser.add_argument("--peer-during-permission", action="store_true",
                        help="with --permission-only: send one next peer message before resolving permission (default: cancel; two input attempts)")
    parser.add_argument("--approve-permission-once", action="store_true",
                        help="with --peer-during-permission: approve only the first exact foreground /usr/bin/true once")
    parser.add_argument("--peer-metadata-only", action="store_true",
                        help="start a tool-free native hook fixture and inspect peer metadata without a model input")
    args = parser.parse_args()
    if not args.allow_model_calls and not args.peer_metadata_only:
        parser.error("--allow-model-calls is required (two fixture prompts, or a blocked prompt with --reload-only)")
    if args.reload_only and args.interactions:
        parser.error("choose --reload-only or --interactions")
    if args.skip_permission and not args.interactions:
        parser.error("--skip-permission requires --interactions")
    if args.question_only and not args.interactions:
        parser.error("--question-only requires --interactions")
    if args.peer_during_question and not args.question_only:
        parser.error("--peer-during-question requires --question-only")
    if args.permission_only and (not args.interactions or args.question_only or args.skip_permission):
        parser.error("--permission-only requires --interactions and excludes --question-only/--skip-permission")
    if args.peer_during_permission and not args.permission_only:
        parser.error("--peer-during-permission requires --permission-only")
    if args.approve_permission_once and not args.peer_during_permission:
        parser.error("--approve-permission-once requires --peer-during-permission")
    if args.peer_metadata_only and (args.interactions or args.reload_only):
        parser.error("--peer-metadata-only cannot submit fixture prompts")
    project = Path(args.project).resolve(strict=True)
    if not project.is_dir():
        parser.error("--project must be a directory")
    fixture_project = tempfile.TemporaryDirectory(prefix="wmux-hooks-", dir=str(project)) if args.reload_only else None
    if fixture_project:
        project = Path(fixture_project.name).resolve()
    env = {k: v for k, v in os.environ.items() if k not in ("TMUX", "TMUX_PANE")}
    root = Path(env.get("CLAUDE_CONFIG_DIR", str(Path.home() / ".claude")))
    sid = str(uuid.uuid4())
    report = {"schema_version": 1, "provider": "claude", "fixture_session_id": sid,
              "model_calls": 0, "status": "blocked", "automatic_delivery": "unverified",
              "settings_sources": "explicit --settings only + managed policy", "checks": {}}
    if args.peer_during_permission:
        report["automatic_delivery"] = "ineligible_for_waiting"
    if args.reload_only:
        report["settings_sources"] = "fixture project only + managed policy"

    def wait(check, reason, seconds=90):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            value = check()
            if value:
                return value
            time.sleep(.15)
        raise ProbeFailure(reason)

    def digest(value):
        return hashlib.sha256(value.encode()).hexdigest()

    try:
        report["claude_version"] = subprocess.check_output(["claude", "--version"], text=True, timeout=10).strip()
        auth = subprocess.run(["claude", "auth", "status", "--json"], capture_output=True, text=True, timeout=15)
        if auth.returncode or json.loads(auth.stdout).get("loggedIn") is not True:
            raise ProbeFailure("cli_auth_not_ready")
        with tempfile.TemporaryDirectory(prefix="wmux-claude-hooks-", dir="/tmp") as directory:
            directory = Path(directory)
            sock, settings, output = directory / "tmux.sock", directory / "settings.json", directory / "hooks.jsonl"
            if args.reload_only:
                settings = project / ".claude" / "settings.json"
                settings.parent.mkdir()

            def configure(revision):
                command = {"type": "command", "command": sys.executable,
                           "args": [str(Path(__file__).with_name("hooks.py").resolve()),
                                    "--session", sid, "--project", str(project),
                                    "--output", str(output), "--revision", revision], "timeout": 5}
                entries = {}
                for event in sorted(EVENTS):
                    handler = dict(command)
                    if args.reload_only and event == "UserPromptSubmit":
                        handler["args"] = handler["args"] + ["--block-prompt"]
                    if args.interactions and event == "PreToolUse":
                        handler["args"] = handler["args"] + ["--ask-true-once" if args.approve_permission_once else "--ask-bash"]
                    entries[event] = [{"hooks": [handler]}]
                settings.write_text(json.dumps({"hooks": entries}))

            def tmux(*argv):
                return subprocess.check_output(["tmux", "-S", str(sock), "-f", "/dev/null", *argv],
                                               text=True, env=env, stderr=subprocess.DEVNULL, timeout=10)

            def hook_events():
                if not output.exists():
                    return []
                entries = []
                for line in output.read_text().splitlines():
                    try:
                        entries.append(json.loads(line))
                    except ValueError:
                        pass
                return entries

            def records():
                paths = list((root / "projects").glob("*/" + sid + ".jsonl"))
                if len(paths) > 1:
                    raise ProbeFailure("fixture_transcript_ambiguous")
                entries = []
                for path in paths:
                    for line in path.read_text().splitlines():
                        try:
                            value = json.loads(line)
                        except ValueError:
                            continue
                        if value.get("sessionId") == sid:
                            entries.append(value)
                return entries

            def registry():
                try:
                    data = json.loads((root / "sessions" / (str(pid) + ".json")).read_text())
                except (OSError, ValueError):
                    return None
                if data.get("pid") != pid or data.get("sessionId") != sid or Path(data.get("cwd", "/")).resolve() != project:
                    raise ProbeFailure("fixture_registry_identity_mismatch")
                return data

            def completed(prompt, token):
                entries = records()
                inputs = [e for e in entries if e.get("type") == "user" and record_text(e) == prompt]
                if len(inputs) > 1:
                    raise ProbeFailure("fixture_input_ambiguous")
                if not inputs:
                    return None
                reply = terminal_reply(entries, sid, inputs[0]["uuid"], token)
                stops = [e for e in hook_events() if e["event"] == "Stop" and e.get("last_assistant_message_sha256") == digest(token)]
                data = registry()
                return (inputs[0], reply, stops[-1]) if reply and stops and data and data.get("status") == "idle" else None

            def observe_turns():
                if args.reload_only:
                    configure("updated")
                    wait(lambda: any(e["event"] == "ConfigChange" for e in hook_events()), "settings_change_not_observed", 15)
                    # ConfigChange executes before new hooks are installed.
                    time.sleep(1)
                for index in range(1 if args.reload_only else 2):
                    if index:
                        configure("updated")
                        time.sleep(1)
                    token = "WMUX_HOOK_" + uuid.uuid4().hex[:12].upper()
                    prompt = "Reply with exactly " + token + " and nothing else."
                    tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + prompt + "\x1b[201~")
                    wait(lambda: token in tmux("capture-pane", "-p", "-t", "fixture:0.0"), "fixture_input_not_visible", 10)
                    tmux("send-keys", "-t", "fixture:0.0", "Enter")
                    if args.reload_only:
                        prompts = wait(lambda: [e for e in hook_events() if e["event"] == "UserPromptSubmit"
                                                and e.get("prompt_sha256") == digest(prompt)], "blocked_prompt_hook_not_observed", 15)
                        wait(lambda: "WMUX_HOOK_BLOCKED" in tmux("capture-pane", "-p", "-t", "fixture:0.0"),
                             "prompt_not_blocked", 10)
                        report["settings_file_reload"] = prompts[-1]["revision"] == "updated"
                        report["checks"]["prompt_blocked_before_model"] = True
                        report["checks"]["assistant_records_absent"] = not any(e.get("type") == "assistant" for e in records())
                        if not report["checks"]["assistant_records_absent"]:
                            raise ProbeFailure("unexpected_assistant_record")
                        break
                    report["model_calls"] += 1
                    user, reply, stop = wait(lambda: completed(prompt, token), "hook_reply_not_bound")
                    prompts = [e for e in hook_events() if e["event"] == "UserPromptSubmit" and e.get("prompt_sha256") == digest(prompt)]
                    if len(prompts) != 1:
                        raise ProbeFailure("prompt_hook_not_bound")
                    report["checks"]["turn_" + str(index + 1)] = {
                        "input_uuid": user["uuid"], "assistant_message_id": reply["message"]["id"],
                        "stop_revision": stop["revision"], "prompt_revision": prompts[0]["revision"],
                        "stop_text_hash_matches_terminal_reply": True,
                        "background_tasks_count": stop.get("background_tasks_count"),
                        "session_crons_count": stop.get("session_crons_count"),
                    }
                    print("[claude-hooks] turn " + str(index + 1) + " bound", file=sys.stderr, flush=True)
                if not args.reload_only:
                    report["settings_file_reload"] = report["checks"]["turn_2"]["stop_revision"] == "updated"
                report["status"] = "project_hook_reload_verified" if args.reload_only and report["settings_file_reload"] else "hook_observation_verified"
                report["logical_work_completion"] = "not_inferred_from_stop"

            configure("startup")
            try:
                settings_args = ["--setting-sources", "project"] if args.reload_only else [
                    "--restricted", "--setting-sources", "", "--settings", str(settings)]
                if args.peer_during_question or args.peer_during_permission or args.peer_metadata_only:
                    settings_args = ["--setting-sources", "", "--settings", str(settings)]
                    report["settings_sources"] = "explicit settings; native peer mode; tools restricted by --tools"
                tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "140", "-y", "50",
                     "claude", "--session-id", sid, "--name", "wmux-hooks-" + sid[:8],
                     *settings_args,
                     "--tools", "Bash" if args.permission_only else "AskUserQuestion" if args.peer_during_question else "Bash,Read,AskUserQuestion" if args.interactions else "",
                     "--strict-mcp-config", "--disable-slash-commands", "--effort", "low")
                pid = int(tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip())
                report["fixture_pid"] = pid
                process_start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=5).strip()
                wait(registry, "fixture_registry_not_ready", 25)
                wait(lambda: any(e["event"] == "SessionStart" for e in hook_events()), "startup_hook_not_observed", 15)
                report["checks"]["startup_hook"] = True
                if args.peer_during_question or args.peer_during_permission or args.peer_metadata_only:
                    data = registry()
                    report["checks"]["peer_preflight"] = {"peer_protocol": data.get("peerProtocol"),
                        "messaging_socket_present": bool(data.get("messagingSocketPath")), "registry_keys": sorted(data)}
                    if data.get("peerProtocol") != 1 or not data.get("messagingSocketPath"):
                        raise ProbeFailure("peer_interface_not_ready_before_model_input")
                if args.peer_metadata_only:
                    report["status"] = "peer_metadata_verified"
                elif args.interactions:
                    def submit(prompt, token):
                        tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + prompt + "\x1b[201~")
                        wait(lambda: token in tmux("capture-pane", "-p", "-t", "fixture:0.0"), "fixture_input_not_visible", 10)
                        tmux("send-keys", "-t", "fixture:0.0", "Enter")
                        report["model_calls"] += 1

                    if not args.skip_permission and not args.question_only:
                        token = ("WMUX_APPROVED_" if args.approve_permission_once else "WMUX_DENIED_") + uuid.uuid4().hex[:10].upper()
                        prompt = "Use Bash to run /usr/bin/true exactly once. Wait for permission. "
                        prompt += ("After it succeeds, reply with exactly " if args.approve_permission_once else "If denied, reply with exactly ")
                        prompt += token + ". Do not use other tools or retry."
                        submit(prompt, token)
                        permission = wait(lambda: [e for e in hook_events() if e["event"] == "PermissionRequest" and e.get("tool_name") == "Bash"],
                                          "permission_request_not_observed", 45)[-1]
                        report["checks"]["permission_wait"] = {"event": permission["event"], "native_status": registry().get("status"),
                                                                 "tool_use_id": permission.get("tool_use_id")}
                        pending = [e for e in hook_events() if e["event"] == "PreToolUse" and e.get("tool_name") == "Bash"]
                        if len(pending) != 1 or not pending[0].get("tool_use_id"):
                            raise ProbeFailure("permission_tool_ambiguous")
                        pending_id = pending[0]["tool_use_id"]
                        if args.peer_during_permission:
                            data = wait(lambda: registry() if registry() and registry().get("status") == "waiting" else None,
                                        "permission_not_waiting", 10)
                            endpoint = data.get("messagingSocketPath")
                            if data.get("peerProtocol") != 1 or not isinstance(endpoint, str) or not Path(endpoint).is_absolute():
                                raise ProbeFailure("permission_peer_interface_unavailable")
                            info = Path(endpoint).lstat()
                            if not stat.S_ISSOCK(info.st_mode) or info.st_uid != os.getuid():
                                raise ProbeFailure("permission_peer_socket_invalid")
                            key_path = root / "sessions" / (str(pid) + "." + digest(os.path.abspath(endpoint)) + ".key")
                            info = key_path.lstat()
                            if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_size > 4096:
                                raise ProbeFailure("permission_peer_key_invalid")
                            key = json.loads(key_path.read_text()).get("peerToken")
                            if not isinstance(key, str) or not re.fullmatch("[0-9a-f]{32}", key):
                                raise ProbeFailure("permission_peer_key_invalid")
                            dispatch_id = str(uuid.uuid4())
                            peer_token = "WMUX_AFTER_PERMISSION_" + uuid.uuid4().hex[:10].upper()
                            frame = {"type": "user", "message": {"role": "user", "content":
                                '<cross-session-message from="wmux-phase0" from-name="wmux">\nReply with exactly ' + peer_token +
                                ' and nothing else. Do not use tools.\n</cross-session-message>'}, "priority": "next", "from": "wmux-phase0",
                                "msgV": 1, "msg_id": dispatch_id, "session_id": sid}
                            start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=5).strip()
                            if start != process_start or tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip() != str(pid):
                                raise ProbeFailure("permission_fixture_process_changed")
                            with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as peer:
                                peer.settimeout(5)
                                peer.connect(endpoint)
                                current = registry()
                                if current.get("status") != "waiting" or current.get("messagingSocketPath") != endpoint:
                                    raise ProbeFailure("permission_not_waiting_before_send")
                                report["checks"]["peer_permission"] = {"dispatch_id": dispatch_id,
                                    "native_status_at_send": "waiting", "delivery": "delivery_unknown",
                                    "automatic_retry": False, "sender_pid": os.getpid(), "waiting_state_automatic_delivery": "ineligible"}
                                peer.sendall((json.dumps({"type": "auth", "token": key}) + "\n" + json.dumps(frame) + "\n").encode())
                                report["model_calls"] += 1
                                key = None
                                peer.shutdown(socket.SHUT_WR)
                                if peer.recv(4096):
                                    raise ProbeFailure("permission_peer_response_unknown")
                            time.sleep(.5)
                            if (registry().get("status") != "waiting" or "/usr/bin/true" not in tmux("capture-pane", "-p", "-t", "fixture:0.0")
                                    or any(e["event"] == "PostToolUse" and e.get("tool_use_id") == pending_id for e in hook_events())):
                                raise ProbeFailure("peer_disrupted_pending_permission")
                            report["checks"]["peer_permission"]["permission_preserved_after_send"] = True
                        if args.approve_permission_once:
                            originals = [row for row in records() if row.get("type") == "user" and record_text(row) == prompt]
                            if len(originals) != 1:
                                raise ProbeFailure("approval_input_not_bound")
                            owned_true_call(records(), sid, originals[0]["uuid"], pending_id)
                            wait(lambda: re.search(r"(?m)^\s*[❯>›]\s*1\.\s+Yes\s*$",
                                                   tmux("capture-pane", "-p", "-t", "fixture:0.0")),
                                 "one_time_yes_not_selected", 10)
                            current = registry()
                            start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=5).strip()
                            requests = [e for e in hook_events() if e["event"] == "PreToolUse"]
                            if (start != process_start or current.get("status") != "waiting"
                                    or tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip() != str(pid)
                                    or len(requests) != 1 or requests[0].get("tool_use_id") != pending_id):
                                raise ProbeFailure("one_time_approval_context_changed")
                            owned_true_call(records(), sid, originals[0]["uuid"], pending_id)
                            tmux("send-keys", "-t", "fixture:0.0", "Enter")
                            success = wait(lambda: approved_result(records(), hook_events(), sid, originals[0]["uuid"], pending_id),
                                           "approved_true_result_not_bound", 45)
                            report["checks"]["permission_approval"] = {
                                "input_uuid": originals[0]["uuid"], "native_tool_use_id": pending_id,
                                "successful_result_uuid": success[2]["uuid"], "one_time_yes_verified": True,
                                "exact_foreground_command": "/usr/bin/true", "post_tool_use_bound": True,
                                "original_reply_and_stop_bound": False, "persistent_permission_added": False}
                        else:
                            tmux("send-keys", "-t", "fixture:0.0", "Escape")

                            def rejected():
                                return any(isinstance(block, dict) and block.get("type") == "tool_result"
                                           and block.get("tool_use_id") == pending_id and block.get("is_error") is True
                                           for row in records() for block in row.get("message", {}).get("content", [])
                                           if isinstance(row.get("message", {}).get("content"), list))

                            wait(lambda: rejected() and registry() and registry().get("status") == "idle", "permission_rejection_not_observed",
                                 60 if args.peer_during_permission else 15)
                            report["checks"]["permission_cancel"] = {"native_tool_use_id": pending_id, "native_error_result": True,
                                                                       "any_session_stop_observed": any(e["event"] == "Stop" for e in hook_events())}
                            report["checks"]["denied_command_not_executed"] = not any(
                                e["event"] == "PostToolUse" and e.get("tool_use_id") == pending_id for e in hook_events())
                            if not report["checks"]["denied_command_not_executed"]:
                                raise ProbeFailure("denied_tool_executed")
                            originals = [row for row in records() if row.get("type") == "user" and record_text(row) == prompt]
                            if len(originals) != 1:
                                raise ProbeFailure("permission_input_not_bound")
                            report["checks"]["permission_cancel"]["input_uuid"] = originals[0]["uuid"]
                            report["checks"]["permission_cancel"]["original_reply_and_stop_bound"] = bool(
                                bound_terminal_stop(records(), hook_events(), sid, originals[0]["uuid"], token))
                        if args.peer_during_permission:
                            def received_peer():
                                rows = records()
                                return (peer_receipt(rows, sid, dispatch_id, os.getpid()) or
                                        peer_queued_attachment(rows, sid, dispatch_id, os.getpid()))
                            receipt = wait(received_peer, "permission_peer_receipt_not_observed", 15)
                            if receipt.get("type") == "attachment":
                                report["checks"]["peer_permission"].update(delivery="absorbed_mid_turn",
                                    attachment_uuid=receipt["uuid"], native_delivery_id=receipt["attachment"]["delivery_id"])
                                if args.approve_permission_once:
                                    wait(lambda: registry().get("status") == "idle" and any(e["event"] == "Stop" for e in hook_events()),
                                         "approval_absorption_did_not_settle", 60)
                                    report["checks"]["permission_approval"]["original_reply_and_stop_bound"] = bool(
                                        bound_terminal_stop(records(), hook_events(), sid, originals[0]["uuid"], token))
                                    report["checks"]["permission_approval"]["absorbed_reply_bound_to_original_turn"] = bool(
                                        bound_terminal_stop(records(), hook_events(), sid, originals[0]["uuid"], peer_token))
                                raise ProbeFailure("permission_peer_absorbed_into_current_turn")
                            report["checks"]["peer_permission"].update(delivery="accepted", native_user_uuid=receipt["uuid"],
                                native_turn_position=receipt.get("turnPosition"), sender_pid_verified=True)
                            reply, stop = wait(lambda: bound_terminal_stop(records(), hook_events(), sid, receipt["uuid"], peer_token),
                                               "permission_peer_reply_and_stop_not_bound", 60)
                            if args.approve_permission_once:
                                original_reply, original_stop = wait(
                                    lambda: bound_terminal_stop(records(), hook_events(), sid, originals[0]["uuid"], token),
                                    "approved_original_reply_and_stop_not_bound", 30)
                                rows = records()
                                if (rows.index(original_reply) >= rows.index(receipt)
                                        or original_stop["observed_ns"] >= stop["observed_ns"]):
                                    raise ProbeFailure("approved_original_and_peer_order_invalid")
                                report["checks"]["permission_approval"].update(original_reply_and_stop_bound=True,
                                    original_reply_id=original_reply["message"]["id"], original_completed_before_peer=True)
                            first_index = originals[0].get("turnPosition", {}).get("turnIndex")
                            peer_index = receipt.get("turnPosition", {}).get("turnIndex")
                            if type(first_index) is not int or type(peer_index) is not int or peer_index <= first_index:
                                raise ProbeFailure("permission_peer_turn_order_invalid")
                            report["checks"]["peer_permission"].update(peer_reply_id=reply["message"]["id"],
                                distinct_native_turn_after_original=True, reply_bound_to_stop=True,
                                stop_background_tasks_count=stop.get("background_tasks_count"),
                                stop_session_crons_count=stop.get("session_crons_count"))
                            report["automatic_delivery"] = "ineligible_for_waiting"

                    if not args.question_only and not args.permission_only:
                        token = "WMUX_FAILED_" + uuid.uuid4().hex[:10].upper()
                        missing = project / ("wmux-missing-" + uuid.uuid4().hex)
                        prompt = "Use Read exactly once to open " + str(missing) + ". Do not create it. After the read fails reply with exactly " + token + ". No other tools or retries."
                        submit(prompt, token)
                        wait(lambda: completed(prompt, token), "failed_read_reply_not_bound")
                        failure = wait(lambda: [e for e in hook_events() if e["event"] == "PostToolUseFailure" and e.get("tool_name") == "Read"],
                                       "tool_failure_not_observed", 5)[-1]
                        report["checks"]["tool_failure"] = {"event": failure["event"], "tool_use_id": failure.get("tool_use_id"),
                                                              "error_present": failure.get("error_present"), "missing_file_not_created": not missing.exists()}

                    if not args.permission_only:
                        token = "WMUX_QUESTION_" + uuid.uuid4().hex[:10].upper()
                        selected_token = "WMUX_SELECTED_" + uuid.uuid4().hex[:10].upper()
                        prompt = "Call AskUserQuestion once. Ask: " + token + "? Give Alpha and Beta as the two options. Wait for the user's answer. Do not answer it yourself. Do not use any other tool."
                        if args.peer_during_question:
                            prompt += " After the user chooses Alpha, reply with exactly " + selected_token + "."
                        start_ns = time.time_ns()
                        submit(prompt, token)
                        question = wait(lambda: [e for e in hook_events() if e["event"] == "PreToolUse" and e.get("tool_name") == "AskUserQuestion"],
                                        "question_tool_not_observed", 45)[-1]
                        wait(lambda: registry() and registry().get("status") == "waiting" and
                             re.search(r"(?m)^\s*[❯>›]?\s*1\.\s+Alpha", tmux("capture-pane", "-p", "-t", "fixture:0.0")) and
                             re.search(r"(?m)^\s*[❯>›]?\s*2\.\s+Beta", tmux("capture-pane", "-p", "-t", "fixture:0.0")),
                             "question_options_not_visible", 15)
                        report["checks"]["pending_question"] = {"event": question["event"], "tool_use_id": question.get("tool_use_id"),
                            "native_status": registry().get("status"), "options_visible": True,
                            "stop_observed": any(e["event"] == "Stop" and e["observed_ns"] > start_ns for e in hook_events())}
                        if report["checks"]["pending_question"]["stop_observed"]:
                            raise ProbeFailure("pending_question_misclassified_as_stop")
                        if args.peer_during_question:
                            data = registry()
                            endpoint = data.get("messagingSocketPath")
                            if data.get("peerProtocol") != 1 or not isinstance(endpoint, str) or not Path(endpoint).is_absolute():
                                raise ProbeFailure("question_peer_interface_unavailable")
                            info = Path(endpoint).lstat()
                            if not stat.S_ISSOCK(info.st_mode) or info.st_uid != os.getuid():
                                raise ProbeFailure("question_peer_socket_invalid")
                            key_path = root / "sessions" / (str(pid) + "." + digest(os.path.abspath(endpoint)) + ".key")
                            info = key_path.lstat()
                            if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_size > 4096:
                                raise ProbeFailure("question_peer_key_invalid")
                            key = json.loads(key_path.read_text()).get("peerToken")
                            if not isinstance(key, str) or not re.fullmatch("[0-9a-f]{32}", key):
                                raise ProbeFailure("question_peer_key_invalid")
                            dispatch_id, peer_token = str(uuid.uuid4()), "WMUX_AFTER_QUESTION_" + uuid.uuid4().hex[:10].upper()
                            frame = {"type": "user", "message": {"role": "user", "content":
                                '<cross-session-message from="wmux-phase0" from-name="wmux">\nReply with exactly ' + peer_token +
                                ' and nothing else.\n</cross-session-message>'}, "priority": "next", "from": "wmux-phase0",
                                "msgV": 1, "msg_id": dispatch_id, "session_id": sid}
                            start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=5).strip()
                            if start != process_start or tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip() != str(pid):
                                raise ProbeFailure("question_fixture_process_changed")
                            with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as peer:
                                peer.settimeout(5)
                                peer.connect(endpoint)
                                current = registry()
                                if current.get("status") != "waiting" or current.get("messagingSocketPath") != endpoint:
                                    raise ProbeFailure("question_not_waiting_before_send")
                                report["checks"]["peer_question"] = {"dispatch_id": dispatch_id, "native_status_at_send": "waiting",
                                    "delivery": "delivery_unknown", "automatic_retry": False, "sender_pid": os.getpid()}
                                peer.sendall((json.dumps({"type": "auth", "token": key}) + "\n" + json.dumps(frame) + "\n").encode())
                                report["model_calls"] += 1
                                key = None
                                peer.shutdown(socket.SHUT_WR)
                                if peer.recv(4096):
                                    raise ProbeFailure("question_peer_response_unknown")
                            time.sleep(.5)
                            screen = tmux("capture-pane", "-p", "-t", "fixture:0.0")
                            if registry().get("status") != "waiting" or "Alpha" not in screen or "Beta" not in screen:
                                raise ProbeFailure("peer_disrupted_pending_question")
                            report["checks"]["peer_question"]["question_preserved_after_send"] = True
                            tmux("send-keys", "-t", "fixture:0.0", "Enter")
                            time.sleep(.3)
                            if "Submit answers" in tmux("capture-pane", "-p", "-t", "fixture:0.0"):
                                tmux("send-keys", "-t", "fixture:0.0", "Enter")
                            def accepted_or_absorbed():
                                rows = records()
                                return (peer_receipt(rows, sid, dispatch_id, os.getpid()) or
                                        peer_queued_attachment(rows, sid, dispatch_id, os.getpid()))
                            receipt = wait(accepted_or_absorbed, "question_peer_receipt_not_observed")
                            if receipt.get("type") == "attachment":
                                report["checks"]["peer_question"].update(delivery="absorbed_mid_turn",
                                    attachment_uuid=receipt["uuid"], native_delivery_id=receipt["attachment"]["delivery_id"],
                                    automatic_delivery_for_waiting_state="ineligible")
                                original, reply, stop = wait(lambda: completed(prompt, selected_token), "original_question_reply_not_bound")
                                report["checks"]["peer_question"].update(input_uuid=original["uuid"],
                                    question_reply_id=reply["message"]["id"], original_question_reply_bound=True)
                                raise ProbeFailure("question_peer_absorbed_into_current_turn")
                            report["checks"]["peer_question"].update(delivery="accepted", native_user_uuid=receipt["uuid"],
                                native_turn_position=receipt.get("turnPosition"), sender_pid_verified=True)
                            direct = [row for row in records() if row.get("type") == "user" and record_text(row) == prompt]
                            if len(direct) != 1:
                                raise ProbeFailure("question_input_not_bound")
                            def replies():
                                rows = records()
                                first = terminal_reply(rows, sid, direct[0]["uuid"], selected_token)
                                second = terminal_reply(rows, sid, receipt["uuid"], peer_token)
                                return (first, second, rows) if first and second and registry().get("status") == "idle" else None
                            first, second, rows = wait(replies, "question_and_peer_replies_not_bound")
                            first_index = direct[0].get("turnPosition", {}).get("turnIndex")
                            second_index = receipt.get("turnPosition", {}).get("turnIndex")
                            if (rows.index(first) >= rows.index(second) or type(first_index) is not int
                                    or type(second_index) is not int or second_index <= first_index):
                                raise ProbeFailure("question_peer_response_order_invalid")
                            stop_hashes = {e.get("last_assistant_message_sha256") for e in hook_events() if e["event"] == "Stop"}
                            if not {digest(selected_token), digest(peer_token)}.issubset(stop_hashes):
                                raise ProbeFailure("question_peer_stops_not_bound")
                            report["checks"]["peer_question"].update(input_uuid=direct[0]["uuid"],
                                question_reply_id=first["message"]["id"], peer_reply_id=second["message"]["id"],
                                distinct_turns_in_order=True, both_replies_bound_to_stop=True)
                    report["status"] = "interaction_observation_verified"
                    report["logical_work_completion"] = "not_inferred_from_stop"
                else:
                    observe_turns()
            finally:
                try:
                    tmux("kill-server")
                    report["fixture_stopped"] = True
                except (subprocess.SubprocessError, OSError):
                    report["fixture_stopped"] = False
                report["events"] = hook_events()
    except (ProbeFailure, subprocess.SubprocessError, OSError, ValueError) as error:
        report["reason"] = str(error) if isinstance(error, ProbeFailure) else type(error).__name__
    finally:
        if fixture_project:
            fixture_project.cleanup()
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({k: v for k, v in report.items() if k != "events"}, ensure_ascii=False, indent=2))
    return 0 if report["status"] in ("hook_observation_verified", "project_hook_reload_verified", "interaction_observation_verified", "peer_metadata_verified") else 1


if __name__ == "__main__":
    sys.exit(main())
