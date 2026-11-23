#!/usr/bin/env python3
"""Reconcile one owned Claude peer receipt after an explicit native resume."""
import argparse
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys
import tempfile
import threading
import uuid

from binding import BindingError, canonical_uuid, capture_pane, check_pane, read_claude_identity
from claude_resume_probe import event_rows, lifecycle_observed, owned_resume_arguments, wait
from probe import file_digest, private_json, process_stopped, tmux_for
from session_command import write_result

sys.path.append(str(Path(__file__).resolve().parents[1] / "claude"))
from peer_transport import PeerSendFailure, send_peer_bytes
from reconcile import ProbeFailure, peer_receipt, record_text, terminal_reply
from tui_failure_probe import DUMMY_KEY, fixture_environment


def text_hash(text):
    return hashlib.sha256(text.encode()).hexdigest()


def observe_receipt(rows, sid, dispatch, sender, sent_text, marker, reply_text, reply_id, diagnostic):
    receipt = peer_receipt(rows, sid, dispatch, sender)
    if receipt is None:
        return None
    native_text = record_text(receipt)
    diagnostic.update(native_user_uuid=receipt["uuid"], native_input_sha256=text_hash(native_text),
                      native_input_length=len(native_text), sent_text_exact=native_text == sent_text,
                      sent_text_embedded=sent_text in native_text, marker_count=native_text.count(marker))
    if not canonical_uuid(receipt["uuid"]) or native_text.count(marker) != 1 or sent_text not in native_text:
        raise ProbeFailure("peer_receipt_content_or_id_changed")
    reply = terminal_reply(rows, sid, receipt["uuid"], reply_text)
    if reply is None:
        return None
    diagnostic.update(reply_uuid=reply.get("uuid"), reply_parent_uuid=reply.get("parentUuid"),
                      expected_reply_message_id=reply["message"]["id"] == reply_id,
                      reply_direct_parent=reply.get("parentUuid") == receipt["uuid"])
    if (reply["message"]["id"] != reply_id or not canonical_uuid(reply.get("parentUuid"))
            or not canonical_uuid(reply.get("uuid")) or reply.get("isApiErrorMessage") is True):
        raise ProbeFailure("peer_reply_binding_changed")
    return {"session_id": sid, "dispatch_id": dispatch, "sender_pid": sender,
            "native_user_uuid": receipt["uuid"], "input_sha256": text_hash(native_text),
            "reply_uuid": reply["uuid"], "reply_message_id": reply_id,
            "reply_parent_uuid": reply["parentUuid"], "reply_stop_reason": reply["message"]["stop_reason"],
            "reply_sha256": text_hash(record_text(reply))}


def verify_restored_receipt(original, restored):
    if restored is None:
        raise ProbeFailure("restored_peer_receipt_or_reply_absent")
    if restored != original:
        raise ProbeFailure("restored_peer_receipt_or_reply_changed")


def owned_bytes(path, limit, private=False):
    descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(descriptor, "rb") as stream:
        info = os.fstat(stream.fileno())
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_size > limit
                or (private and info.st_mode & 0o077)):
            raise ProbeFailure("owned_file_invalid")
        data = stream.read(limit + 1)
    if len(data) > limit:
        raise ProbeFailure("owned_file_too_large")
    return data


def transcript(config, sid, observed_ids):
    owned_resume_arguments(sid, observed_ids)
    paths = list((config / "projects").glob("*/" + sid + ".jsonl"))
    if not paths:
        return None
    if len(paths) != 1 or paths[0].parent.is_symlink():
        raise ProbeFailure("owned_transcript_ambiguous")
    data = owned_bytes(paths[0], 2 << 20)
    if not data or not data.endswith(b"\n"):
        return None
    rows = [json.loads(line) for line in data.splitlines()]
    if any(not isinstance(row, dict) or row.get("sessionId", sid) != sid for row in rows):
        raise ProbeFailure("owned_transcript_session_mismatch")
    return rows, hashlib.sha256(data).hexdigest()


def scripted_stream(model, reply_text, reply_id):
    message = {"id": reply_id, "type": "message", "role": "assistant", "content": [], "model": model,
               "stop_reason": None, "stop_sequence": None, "usage": {"input_tokens": 1, "output_tokens": 0}}
    events = [
        ("message_start", {"message": message}),
        ("content_block_start", {"index": 0, "content_block": {"type": "text", "text": ""}}),
        ("content_block_delta", {"index": 0, "delta": {"type": "text_delta", "text": reply_text}}),
        ("content_block_stop", {"index": 0}),
        ("message_delta", {"delta": {"stop_reason": "end_turn", "stop_sequence": None}, "usage": {"output_tokens": 1}}),
        ("message_stop", {}),
    ]
    return "".join(f"event: {name}\ndata: {json.dumps(dict(fields, type=name))}\n\n" for name, fields in events).encode()


def loopback_handler(marker, reply_text, reply_id, journal):
    class Handler(BaseHTTPRequestHandler):
        def send_body(self, status, content_type, data):
            self.send_response(status)
            self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_POST(self):
            self.connection.settimeout(5)
            is_messages = self.path.split("?", 1)[0] == "/v1/messages"
            dummy_only = (self.headers.get("x-api-key") == DUMMY_KEY
                          and self.headers.get("Authorization") in (None, "Bearer " + DUMMY_KEY))
            body, length = {}, 0
            try:
                length = int(self.headers.get("Content-Length", "0"))
                if dummy_only and is_messages and 0 < length <= 2 << 20:
                    body = json.loads(self.rfile.read(length))
            except (ValueError, OSError):
                pass
            messages = body.get("messages") if isinstance(body, dict) else None
            user_rows = [row for row in messages if isinstance(row, dict) and row.get("role") == "user"] if isinstance(messages, list) else []
            matches = sum(json.dumps(row.get("content")).count(marker) for row in user_rows) == 1
            stage = journal["stage"]
            accepted = (stage == "sending" and not any(row["scripted_response"] for row in journal["requests"])
                        and dummy_only and is_messages
                        and matches and body.get("stream") is True and isinstance(body.get("model"), str))
            journal["requests"].append({"stage": stage, "messages_route": is_messages, "dummy_key_only": dummy_only,
                                        "fixture_user_marker_matched": matches, "scripted_response": accepted,
                                        "content_length": length,
                                        "user_messages": len(user_rows), "request_marker_present": marker in json.dumps(body)})
            if accepted:
                self.send_body(200, "text/event-stream", scripted_stream(body["model"], reply_text, reply_id))
                return
            self.send_body(400, "application/json", b'{"type":"error","error":{"type":"invalid_request_error","message":"fixture request rejected"}}')

        def do_GET(self):
            journal["other_requests"] += 1
            self.send_error(404)

        def log_message(self, *unused):
            pass

    return Handler


def send_once(registry, endpoint, native, recheck, frame):
    recheck()
    suffix = text_hash(str(endpoint))
    key_path = registry.with_name(f"{native.pid}.{suffix}.key")
    key = json.loads(owned_bytes(key_path, 4096, private=True)).get("peerToken")
    if not isinstance(key, str) or not re.fullmatch("[0-9a-f]{32}", key):
        raise ProbeFailure("owned_peer_key_invalid")
    payload = (json.dumps({"type": "auth", "token": key}) + "\n" + json.dumps(frame) + "\n").encode()
    return send_peer_bytes(str(endpoint), payload, recheck)


def run_fixture(cli, parent, report, endpoints):
    observed_ids = set()
    journal = report["loopback"]
    marker, dispatch = "WMUX_PEER_RESUME_" + uuid.uuid4().hex, str(uuid.uuid4())
    reply_text, reply_id = "WMUX_LOCAL_PEER_REPLY", "msg_" + uuid.uuid4().hex
    with tempfile.TemporaryDirectory(prefix="wmux-clp-", dir="/tmp") as temporary, \
            tempfile.TemporaryDirectory(prefix="wmux-clp-", dir=parent) as working:
        root = Path(temporary).resolve()
        config, project = root / "config", Path(working).resolve()
        config.mkdir(mode=0o700)
        report["temporary_root"] = str(root)
        report["temporary_project"] = str(project)
        private_json(config / ".claude.json", {"hasCompletedOnboarding": True, "theme": "dark",
            "customApiKeyResponses": {"approved": [DUMMY_KEY[-20:]], "rejected": []},
            "projects": {str(project): {"hasTrustDialogAccepted": True}}})
        helper = Path(__file__).with_name("fixture_hook.py").resolve()
        events, settings = root / "events.jsonl", root / "settings.json"
        hook = {"type": "command", "command": sys.executable, "args": [str(helper), "--project", str(project),
                "--output", str(events), "--role", "wmux"], "timeout": 10}
        private_json(settings, {"hooks": {"SessionStart": [{"hooks": [hook]}]}})

        with ThreadingHTTPServer(("127.0.0.1", 0), loopback_handler(marker, reply_text, reply_id, journal)) as server:
            http = threading.Thread(target=server.serve_forever, daemon=True)
            http.start()
            try:
                run_native(cli, config, project, root, events, settings, observed_ids, endpoints,
                           server.server_port, report, marker, dispatch, reply_text, reply_id)
            finally:
                server.shutdown()
                http.join(timeout=5)
                report["loopback_stopped"] = not http.is_alive()


def run_native(cli, config, project, root, events, settings, observed_ids, endpoints, port, report,
               marker, dispatch, reply_text, reply_id):
    env = fixture_environment({key: value for key, value in os.environ.items()
                               if key in {"HOME", "PATH", "LANG", "LC_ALL", "TERM", "TMPDIR", "USER", "LOGNAME"}}, config, port)
    env["DISABLE_AUTOUPDATER"] = "1"
    tmux = tmux_for(root, env)
    tmux_socket = root / "tmux.sock"
    journal = report["loopback"]

    def pane():
        return capture_pane(tmux, tmux_socket, "%0")

    def registry_path(current):
        return config / "sessions" / (str(current.pid) + ".json")

    def registry(current):
        return json.loads(owned_bytes(registry_path(current), 65536))

    def screen():
        return tmux("capture-pane", "-p", "-t", "%0")

    def launch(sid=None):
        offset = len(event_rows(events))
        command = [str(cli), "--setting-sources", "", "--settings", str(settings), "--tools", "",
                   "--strict-mcp-config", "--effort", "low"]
        if sid is None:
            tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "160", "-y", "45", *command)
            report["tmux_server_pid"] = int(tmux("display-message", "-p", "#{pid}").strip())
            tmux("set-window-option", "-t", "fixture:0", "remain-on-exit", "on")
        else:
            tmux("respawn-pane", "-t", "%0", "-c", str(project), *command, *owned_resume_arguments(sid, observed_ids))
        current = pane()
        report["processes"].append({"pid": current.pid, "started": current.process_started, "phase": "resume" if sid else "initial"})

        def native_ready():
            try:
                native = read_claude_identity(current, config)
            except BindingError as error:
                report["last_registry_wait_reason"] = str(error)
                return None
            return native

        native = wait(native_ready, "owned_native_registry_not_ready", 25)
        check_pane(current, pane())
        endpoints.add(Path(registry(current)["messagingSocketPath"]))
        if sid is not None and native.native_id != sid:
            raise ProbeFailure("resumed_native_cid_changed")
        source = "resume" if sid else "startup"
        wait(lambda: lifecycle_observed(event_rows(events)[offset:], current, native.native_id, source, ("wmux",)),
             "owned_session_lifecycle_not_observed")
        wait(lambda: registry(current).get("status") == "idle" and "❯" in screen(), "owned_composer_not_ready")
        observed_ids.add(native.native_id)
        report["processes"][-1].update(session_id=native.native_id, lifecycle_source=source)
        report.pop("last_registry_wait_reason", None)
        print(f"[claude-peer-resume] {source} observed", file=sys.stderr, flush=True)
        return current, native

    def stop(current):
        check_pane(current, pane())
        tmux("send-keys", "-t", "%0", "-l", "--", "/exit")
        wait(lambda: "/exit" in screen(), "owned_exit_command_not_visible", 5)
        check_pane(current, pane())
        tmux("send-keys", "-t", "%0", "Enter")
        wait(lambda: process_stopped(current.pid), "owned_tui_did_not_exit", 15)
        report["processes"][-1]["graceful_exit"] = True

    try:
        auth = subprocess.run([str(cli), "auth", "status", "--json"], env=env, capture_output=True, text=True, timeout=15)
        report["dummy_api_auth_selected"] = auth.returncode == 0 and json.loads(auth.stdout).get("authMethod") == "api_key"
        if not report["dummy_api_auth_selected"]:
            raise ProbeFailure("dummy_api_auth_not_selected")
        first, native = launch()
        sid = native.native_id
        endpoint = Path(registry(first)["messagingSocketPath"])
        content = (f'<cross-session-message from="wmux-phase0" from-name="wmux">\n{marker}\n'
                   '</cross-session-message>')
        frame = {"type": "user", "message": {"role": "user", "content": content}, "priority": "next",
                 "from": "wmux-phase0", "msgV": 1, "msg_id": dispatch, "session_id": sid}

        def recheck():
            check_pane(first, pane())
            if read_claude_identity(first, config) != native:
                raise ProbeFailure("peer_target_native_identity_changed")
            data = registry(first)
            info = endpoint.lstat()
            if (data.get("messagingSocketPath") != str(endpoint) or data.get("sessionId") != sid
                    or (info.st_dev, info.st_ino) != native.endpoint_identity or data.get("status") != "idle"):
                raise ProbeFailure("peer_target_endpoint_or_idle_changed")
            check_pane(first, pane())

        journal["stage"] = "sending"
        try:
            report["transport"] = send_once(registry_path(first), endpoint, native, recheck, frame)
        except PeerSendFailure as error:
            report["transport"] = error.observation()
            raise

        report["sent_text_sha256"] = text_hash(content)
        report["sent_text_length"] = len(content)

        def observation(phase):
            snapshot = transcript(config, sid, observed_ids)
            if snapshot:
                rows, digest = snapshot
                diagnostic = report.setdefault("receipt_diagnostics", {}).setdefault(phase, {})
                receipt = observe_receipt(rows, sid, dispatch, os.getpid(), content, marker, reply_text, reply_id, diagnostic)
                if receipt:
                    return {"receipt": receipt, "transcript_sha256": digest}
            return None

        report["before_exit"] = original = wait(lambda: observation("before_exit"), "original_peer_receipt_or_reply_not_observed", 35)
        wait(lambda: registry(first).get("status") == "idle", "peer_turn_did_not_return_idle")
        if sum(row["scripted_response"] for row in journal["requests"]) != 1:
            raise ProbeFailure("single_scripted_loopback_response_not_observed")
        print("[claude-peer-resume] original peer receipt and scripted reply observed", file=sys.stderr, flush=True)
        stop(first)
        journal["stage"] = "resume"
        resumed, _ = launch(sid)
        if resumed.pid == first.pid:
            raise ProbeFailure("resume_did_not_create_new_pid")
        restored = observation("after_resume")
        report["after_resume"] = restored
        verify_restored_receipt(original["receipt"], restored["receipt"] if restored else None)
        stop(resumed)
        if any(row["stage"] == "resume" for row in journal["requests"]):
            raise ProbeFailure("loopback_post_observed_after_initial_turn")
        report["scope_verified"] = True
        print("[claude-peer-resume] same receipt and reply observed after resume", file=sys.stderr, flush=True)
    finally:
        if tmux_socket.exists():
            try:
                tmux("kill-server")
            except subprocess.SubprocessError:
                report["tmux_stop_error"] = True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True, type=Path)
    args = parser.parse_args()
    parent = Path(args.project).resolve(strict=True)
    if not parent.is_dir() or args.output.exists() or args.output.is_symlink():
        parser.error("expected an existing project and a new report path")
    report = {"schema_version": 1, "provider": "claude", "fixture_only": True, "status": "unverified",
              "external_provider_inputs": 0, "real_model_responses": 0, "post_resume_peer_writes": 0,
              "loopback": {"stage": "startup", "requests": [], "other_requests": 0}, "processes": []}
    settings_root = Path(os.environ.get("CLAUDE_CONFIG_DIR", Path.home() / ".claude"))
    settings_paths = [settings_root / name for name in ("settings.json", "settings.local.json")]
    settings_paths.extend(parent / ".claude" / name for name in ("settings.json", "settings.local.json"))

    def settings_hashes():
        return {str(path): file_digest(path) if path.exists() else None for path in settings_paths}

    cli, endpoints = None, set()
    try:
        report["existing_settings_before"] = settings_hashes()
        report["source_sha256"] = {path.name: file_digest(path) for path in (Path(__file__),
            Path(__file__).with_name("claude_resume_probe.py"), Path(__file__).with_name("fixture_hook.py"),
            Path(__file__).with_name("binding.py"), Path(__file__).resolve().parents[1] / "claude" / "reconcile.py",
            Path(__file__).resolve().parents[1] / "claude" / "peer_transport.py",
            Path(__file__).resolve().parents[1] / "claude" / "tui_failure_probe.py")}
        found = shutil.which("claude")
        if not found:
            raise ProbeFailure("claude_cli_unavailable")
        cli = Path(found).resolve(strict=True)
        report["binary_sha256_before"] = file_digest(cli)
        report["provider_version"] = subprocess.check_output([str(cli), "--version"], text=True, timeout=10).strip()
        run_fixture(cli, parent, report, endpoints)
    except (ProbeFailure, BindingError, OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, (ProbeFailure, BindingError)) else type(error).__name__
        if isinstance(error, OSError):
            report["os_errno"] = error.errno
    finally:
        pids = [process["pid"] for process in report["processes"]]
        if "tmux_server_pid" in report:
            pids.append(report["tmux_server_pid"])
        report["stopped_pids"] = [pid for pid in pids if process_stopped(pid)]
        report["temporary_paths_removed"] = all(key in report and not Path(report[key]).exists()
                                                for key in ("temporary_root", "temporary_project"))
        report["peer_endpoints_observed"] = len(endpoints)
        report["peer_endpoints_removed"] = all(not path.exists() for path in endpoints)
        report["cleanup_complete"] = (pids == report["stopped_pids"] and report["temporary_paths_removed"]
                                      and report["peer_endpoints_removed"] and report.get("loopback_stopped") is True)
        if "existing_settings_before" in report:
            report["existing_settings_unchanged"] = settings_hashes() == report["existing_settings_before"]
        if cli:
            report["binary_sha256_after"] = file_digest(cli)
        if (report.get("scope_verified") is True and report["cleanup_complete"] and report["existing_settings_unchanged"]
                and not report.get("reason")
                and report["binary_sha256_before"] == report["binary_sha256_after"]):
            report["status"] = "owned_peer_receipt_reconciled_after_explicit_resume"
        write_result(args.output, report)
    return 0 if report["status"] != "unverified" else 1


if __name__ == "__main__":
    sys.exit(main())
