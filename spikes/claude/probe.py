#!/usr/bin/env python3
"""Phase 0: a fresh Claude TUI fixture, never an existing user's session."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
import time
import uuid

from reconcile import ProbeFailure, peer_receipt, record_text, terminal_reply
from peer_transport import PeerSendFailure, send_peer_bytes


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--allow-model-calls", action="store_true")
    parser.add_argument("--extended", action="store_true",
                        help="also check draft submission and peer delivery while working (about five calls total)")
    parser.add_argument("--timeout", type=float, default=90)
    args = parser.parse_args()
    if not args.allow_model_calls:
        parser.error("--allow-model-calls is required; this probe makes about two calls, or five with --extended")
    if not 0 < args.timeout <= 180:
        parser.error("--timeout must be between 0 and 180 seconds")
    project = Path(args.project).resolve(strict=True)
    if not project.is_dir():
        parser.error("--project must be a directory")
    report = {
        "schema_version": 1, "provider": "claude", "status": "blocked",
        "isolated_tmux": True, "model_calls": 0, "delivery": "not_sent",
        "automatic_delivery": "unverified", "steps": [],
    }
    env = {k: v for k, v in os.environ.items() if k not in ("TMUX", "TMUX_PANE")}
    root = Path(env.get("CLAUDE_CONFIG_DIR", str(Path.home() / ".claude")))
    sid = str(uuid.uuid4())
    report["fixture_session_id"] = sid

    def step(name):
        report["steps"].append({"name": name, "result": "pass"})
        print("[claude-peer] " + name + ": pass", file=sys.stderr, flush=True)

    def wait(check, error, timeout=None):
        deadline = time.monotonic() + (args.timeout if timeout is None else timeout)
        while time.monotonic() < deadline:
            result = check()
            if result:
                return result
            time.sleep(.15)
        raise ProbeFailure(error)

    try:
        version = subprocess.check_output(["claude", "--version"], text=True, timeout=10).strip()
        report["claude_version"] = version
        auth = subprocess.run(["claude", "auth", "status", "--json"], capture_output=True, text=True, timeout=15)
        try:
            logged_in = json.loads(auth.stdout).get("loggedIn")
        except (ValueError, AttributeError):
            logged_in = None
        if auth.returncode != 0 or logged_in is not True:
            raise ProbeFailure("cli_auth_not_ready")
        step("cli_login")
        with tempfile.TemporaryDirectory(prefix="wmux-claude-live-", dir="/tmp") as directory:
            tmux_socket = str(Path(directory) / "tmux.sock")

            def tmux(*argv):
                return subprocess.check_output(
                    ["tmux", "-S", tmux_socket, "-f", "/dev/null", *argv],
                    env=env, text=True, stderr=subprocess.DEVNULL, timeout=10)

            def capture():
                return tmux("capture-pane", "-p", "-t", "fixture:0.0")

            def composer(screen):
                lines = screen.rstrip().splitlines()
                for i in range(len(lines) - 1, max(-1, len(lines) - 20), -1):
                    if lines[i].lstrip().startswith(("❯", ">")):
                        return "\n".join(lines[i:])
                return ""

            def paste(text, token, submit=False):
                tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + text + "\x1b[201~")
                wait(lambda: token in composer(capture()), "fixture_input_not_visible", 10)
                if submit:
                    tmux("send-keys", "-t", "fixture:0.0", "Enter")
                    report["model_calls"] += 1

            def read_registry():
                try:
                    data = json.loads(registry.read_text())
                except (OSError, ValueError):
                    return None
                if (data.get("pid") != pid or data.get("sessionId") != sid
                        or Path(data.get("cwd", "/")).resolve() != project):
                    raise ProbeFailure("fixture_registry_identity_mismatch")
                return data

            try:
                tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "140", "-y", "50",
                     "claude", "--session-id", sid, "--name", "wmux-phase0-" + sid[:8],
                     "--safe-mode", "--tools", "", "--effort", "low", "--strict-mcp-config")
                pid = int(tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip())
                process_start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=5).strip()
                registry = root / "sessions" / (str(pid) + ".json")
                data = wait(read_registry, "fixture_registry_not_ready", 25)
                if data.get("peerProtocol") != 1:
                    raise ProbeFailure("peer_protocol_unsupported")
                endpoint = data.get("messagingSocketPath")
                if not isinstance(endpoint, str) or not Path(endpoint).is_absolute():
                    raise ProbeFailure("peer_socket_missing")
                report.update(fixture_pid=pid, peer_protocol=1, binding_source="explicit --session-id + exact pane PID registry + cwd")
                step("fixture_bound")

                def records():
                    paths = list((root / "projects").glob("*/" + sid + ".jsonl"))
                    if not paths:
                        return []
                    if len(paths) != 1:
                        raise ProbeFailure("fixture_transcript_ambiguous")
                    entries = []
                    with paths[0].open() as stream:
                        for line in stream:
                            try:
                                entry = json.loads(line)
                            except ValueError:
                                continue  # incomplete tail while the CLI is writing
                            if entry.get("sessionId") == sid:
                                entries.append(entry)
                    return entries

                def direct_input(expected):
                    matches = [e for e in records() if e.get("type") == "user" and record_text(e) == expected]
                    if len(matches) > 1:
                        raise ProbeFailure("direct_input_ambiguous")
                    return matches[0] if matches else None

                def reply_and_idle(input_uuid, token, suffix=False):
                    entries = records()
                    reply = terminal_reply(entries, sid, input_uuid, token, suffix=suffix)
                    data = read_registry()
                    return reply if reply and data and data.get("status") == "idle" else None

                def send_peer(token, require_working=False):
                    report["delivery"] = "not_sent"
                    message_id = str(uuid.uuid4())
                    content = '<cross-session-message from="wmux-phase0" from-name="wmux">\nReply with exactly ' + token + ' and nothing else.\n</cross-session-message>'
                    frame = {
                        "type": "user", "message": {"role": "user", "content": content},
                        "priority": "next", "from": "wmux-phase0", "msgV": 1,
                        "msg_id": message_id, "session_id": sid,
                    }
                    data = read_registry()
                    if not data or data.get("messagingSocketPath") != endpoint or data.get("peerProtocol") != 1:
                        raise ProbeFailure("fixture_binding_changed")
                    endpoint_stat = Path(endpoint).lstat()
                    if not stat.S_ISSOCK(endpoint_stat.st_mode) or endpoint_stat.st_uid != os.getuid():
                        raise ProbeFailure("peer_socket_invalid")
                    digest = hashlib.sha256(os.path.abspath(endpoint).encode()).hexdigest()
                    key_path = registry.with_name(str(pid) + "." + digest + ".key")
                    key_stat = key_path.lstat()
                    if not stat.S_ISREG(key_stat.st_mode) or key_stat.st_uid != os.getuid() or key_stat.st_size > 4096:
                        raise ProbeFailure("peer_key_invalid")
                    local_key = json.loads(key_path.read_text()).get("peerToken")
                    if not isinstance(local_key, str) or not re.fullmatch("[0-9a-f]{32}", local_key):
                        raise ProbeFailure("peer_key_invalid")
                    payload = (json.dumps({"type": "auth", "token": local_key}) + "\n" + json.dumps(frame, ensure_ascii=False) + "\n").encode()
                    def recheck():
                        current = read_registry()
                        if not current or current.get("messagingSocketPath") != endpoint or current.get("peerProtocol") != 1:
                            raise ProbeFailure("fixture_binding_changed")
                        start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=5).strip()
                        if start != process_start or tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip() != str(pid):
                            raise ProbeFailure("fixture_process_changed_before_send")
                        allowed = ("working", "busy", "running") if require_working else ("idle",)
                        if current.get("status") not in allowed:
                            raise ProbeFailure("fixture_state_ineligible_before_send")
                        report["last_native_status_before_write"] = current["status"]

                    try:
                        outcome = send_peer_bytes(endpoint, payload, recheck)
                    except PeerSendFailure as error:
                        report["delivery"] = error.delivery
                        report.setdefault("transport_attempts", []).append(error.observation())
                        if error.write_started:
                            report["model_calls"] += 1
                        raise
                    else:
                        report["delivery"] = outcome["delivery"]
                        report.setdefault("transport_attempts", []).append(outcome)
                        report["model_calls"] += 1
                    finally:
                        payload, local_key = None, None
                    step("peer_socket_eof")
                    receipt = wait(lambda: peer_receipt(records(), sid, message_id, os.getpid()),
                                   "peer_native_receipt_not_observed")
                    report["delivery"] = "accepted"
                    report.setdefault("receipts", []).append({
                        "dispatch_id": message_id, "native_user_uuid": receipt["uuid"],
                        "sender_pid_verified": True,
                        "native_turn_position": receipt.get("turnPosition"),
                    })
                    return receipt

                direct = "WMUX_DIRECT_" + uuid.uuid4().hex[:8].upper()
                instruction = "Reply with exactly " + direct + " and nothing else."
                paste(instruction, direct, submit=True)
                first_input = wait(lambda: direct_input(instruction), "direct_input_not_observed")
                wait(lambda: reply_and_idle(first_input["uuid"], direct), "direct_reply_or_native_idle_not_observed")
                step("direct_turn_reply_and_idle")
                draft_token = "WMUX_DRAFT_" + uuid.uuid4().hex[:8].upper()
                draft = "사용자 작성 중 " + draft_token
                draft_reply = "WMUX_DRAFT_REPLY_" + uuid.uuid4().hex[:8].upper()
                if args.extended:
                    draft += "; reply exactly " + draft_reply
                paste(draft, draft_token)
                before = records()
                queued = "WMUX_PEER_" + uuid.uuid4().hex[:8].upper()
                idle_receipt = send_peer(queued)
                idle_reply = wait(lambda: reply_and_idle(idle_receipt["uuid"], queued), "peer_reply_or_native_idle_not_observed")
                report["receipts"][-1]["reply_native_uuid"] = idle_reply["uuid"]
                report["receipts"][-1]["reply_message_id"] = idle_reply["message"]["id"]
                after = records()
                new_entries = after[len(before):]
                peer_inputs = [e for e in new_entries if e.get("type") == "user" and queued in record_text(e)]
                report["peer_input_observed"] = len(peer_inputs) == 1
                report["draft_preserved"] = draft in composer(capture())
                report["draft_not_merged"] = all(draft_token not in record_text(e) for e in new_entries if e.get("type") == "user")
                report["message_id_retained"] = True
                report["message_id_source"] = "origin.msg_id + origin.verifiedPeerPid + sessionId"
                report["reply_bound"] = True
                report["native_idle_observed"] = True
                if not report["peer_input_observed"] or not report["draft_preserved"] or not report["draft_not_merged"]:
                    raise ProbeFailure("peer_delivery_invariant_failed")
                report["delivery"] = "reply_observed"
                report["status"] = "peer_delivery_verified"
                report["automatic_delivery"] = "candidate"
                step("peer_reply_draft_and_native_idle")
                if args.extended:
                    tmux("send-keys", "-t", "fixture:0.0", "Enter")
                    report["model_calls"] += 1
                    submitted = wait(lambda: direct_input(draft), "draft_submission_changed_or_missing")
                    wait(lambda: reply_and_idle(submitted["uuid"], draft_reply), "draft_submission_reply_not_observed")
                    report["draft_submitted_intact"] = record_text(submitted) == draft
                    step("draft_submitted_intact")

                    active_token = "WMUX_ACTIVE_" + uuid.uuid4().hex[:8].upper()
                    next_token = "WMUX_AFTER_" + uuid.uuid4().hex[:8].upper()
                    active_instruction = "Write the numbers from 1 to 180 separated by spaces, then on a new line write " + active_token + "."
                    paste(active_instruction, active_token, submit=True)
                    sampled = set()

                    def working():
                        current = read_registry()
                        if current:
                            sampled.add(str(current.get("status")))
                            report["active_state_samples"] = sorted(sampled)
                            return current if current.get("status") in ("working", "busy", "running") else None
                        return None

                    wait(working, "native_working_not_observed", 15)
                    active_receipt = send_peer(next_token, require_working=True)
                    active_input = wait(lambda: direct_input(active_instruction), "active_direct_input_not_observed")
                    next_reply = wait(lambda: reply_and_idle(active_receipt["uuid"], next_token),
                                      "active_peer_reply_not_observed")
                    entries = records()
                    active_reply = terminal_reply(entries, sid, active_input["uuid"], active_token, suffix=True)
                    positions = {e.get("uuid"): i for i, e in enumerate(entries)}
                    current_turn = active_input.get("turnPosition", {}).get("turnIndex")
                    next_turn = active_receipt.get("turnPosition", {}).get("turnIndex")
                    ordered = (active_reply is not None
                               and positions[active_reply["uuid"]] < positions[next_reply["uuid"]]
                               and active_reply["message"]["id"] != next_reply["message"]["id"]
                               and type(current_turn) is int and type(next_turn) is int and current_turn < next_turn
                               and next_token not in record_text(active_input))
                    report["active_response_uninterrupted"] = active_reply is not None
                    report["peer_while_active_ordered"] = ordered
                    report["receipts"][-1]["reply_native_uuid"] = next_reply["uuid"]
                    report["receipts"][-1]["reply_message_id"] = next_reply["message"]["id"]
                    if not ordered:
                        raise ProbeFailure("active_peer_turn_order_not_verified")
                    report["active_turn_index"] = current_turn
                    report["next_turn_index"] = next_turn
                    report["status"] = "peer_extended_verified"
                    step("active_peer_turn_order")
            finally:
                subprocess.run(["tmux", "-S", tmux_socket, "kill-server"], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5)
                report["fixture_stopped"] = True
                report["fixture_transcript_retained"] = any((root / "projects").glob("*/" + sid + ".jsonl"))
    except ProbeFailure as error:
        report["error_class"] = str(error)
        if report["model_calls"]:
            report["status"] = "partial"
        report["automatic_delivery"] = "unverified"
    except (OSError, ValueError, subprocess.SubprocessError):
        report["error_class"] = "fixture_io_or_cli_error"
        if report["model_calls"]:
            report["status"] = "partial"
        report["automatic_delivery"] = "unverified"
    print(json.dumps(report, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
