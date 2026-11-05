#!/usr/bin/env python3
"""Phase 0: API failure in an owned TUI, using only a dummy key and local HTTP."""
import argparse
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
import re
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import time
import uuid

from hooks import EVENTS
from reconcile import ProbeFailure, record_text

DUMMY_KEY = "sk-ant-wmux-phase0-not-a-real-key"


def fixture_environment(source, config, port):
    excluded = {"TMUX", "TMUX_PANE", "CLAUDECODE", "CLAUDE_CODE_OAUTH_TOKEN",
                "CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR", "CLAUDE_CODE_API_KEY_HELPER"}
    result = {key: value for key, value in source.items()
              if key not in excluded and not key.startswith(("ANTHROPIC_", "CLAUDE_CODE_USE_"))}
    result.update(CLAUDE_CONFIG_DIR=str(config), ANTHROPIC_API_KEY=DUMMY_KEY,
                  ANTHROPIC_BASE_URL="http://127.0.0.1:" + str(port),
                  CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC="1", DISABLE_TELEMETRY="1")
    return result


def api_error_rows(rows):
    return [row for row in rows if row.get("type") == "assistant" and row.get("isApiErrorMessage") is True]


def bound_api_errors(rows, session_id, input_uuid):
    scoped = [row for row in rows if row.get("sessionId") == session_id]
    by_uuid = {}
    for row in scoped:
        key = row.get("uuid")
        if isinstance(key, str):
            if key in by_uuid:
                return []
            by_uuid[key] = row
    if by_uuid.get(input_uuid, {}).get("type") != "user":
        return []
    result = []
    for row in api_error_rows(scoped):
        parent = row.get("parentUuid")
        seen = set()
        while parent in by_uuid and parent not in seen:
            if parent == input_uuid:
                result.append(row)
                break
            seen.add(parent)
            ancestor = by_uuid[parent]
            if ancestor.get("type") == "user":
                break
            parent = ancestor.get("parentUuid")
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--allow-fixture-trust", action="store_true")
    parser.add_argument("--inspect-startup", action="store_true")
    args = parser.parse_args()
    project = Path(args.project).resolve(strict=True)
    if not project.is_dir():
        parser.error("--project must be a directory")
    sid = str(uuid.uuid4())
    report = {"schema_version": 1, "provider": "claude", "case": "tui-api-failure",
              "fixture_session_id": sid, "fixture_only": True, "model_submissions": 0,
              "real_model_inference": False, "real_account_credentials_used": False,
              "fixture_prompt_submissions": 0, "status": "unverified",
              "automatic_delivery": "unverified"}

    def wait(check, reason, seconds=30):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            value = check()
            if value:
                return value
            time.sleep(.15)
        raise ProbeFailure(reason)

    with tempfile.TemporaryDirectory(prefix="wmux-claude-tui-failure-", dir="/tmp") as temporary:
        directory = Path(temporary)
        root = directory / "config"
        root.mkdir()
        # Fresh test preferences only; no real account settings or credentials are copied.
        preferences = {"hasCompletedOnboarding": True, "theme": "dark",
                       "customApiKeyResponses": {"approved": [DUMMY_KEY[-20:]], "rejected": []}}
        if args.allow_fixture_trust:
            preferences["projects"] = {str(project): {"hasTrustDialogAccepted": True}}
            report["fixture_trust_scope"] = "explicit project in isolated settings only"
        (root / ".claude.json").write_text(json.dumps(preferences))
        hook_output, settings = directory / "hooks.jsonl", directory / "settings.json"
        entries = {}
        for event in sorted(EVENTS):
            entries[event] = [{"hooks": [{"type": "command", "command": sys.executable,
                "args": [str(Path(__file__).with_name("hooks.py").resolve()), "--session", sid,
                         "--project", str(project), "--output", str(hook_output), "--revision", "tui-api-failure"],
                "timeout": 5}]}]
        settings.write_text(json.dumps({"hooks": entries}))
        counters = {"requests": 0, "dummy_key_only": True}

        class FailureAPI(BaseHTTPRequestHandler):
            def do_POST(self):
                counters["requests"] += 1
                counters["dummy_key_only"] &= (self.headers.get("x-api-key") == DUMMY_KEY
                                               and self.headers.get("Authorization") in (None, "Bearer " + DUMMY_KEY))
                payload = b'{"type":"error","error":{"type":"invalid_request_error","message":"WMUX_LOCAL_TUI_FAILURE"}}'
                self.send_response(400)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def log_message(self, *unused):
                pass

        server = ThreadingHTTPServer(("127.0.0.1", 0), FailureAPI)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        env = fixture_environment(os.environ, root, server.server_port)
        sock = str(directory / "tmux.sock")
        pid = None

        def tmux(*argv):
            return subprocess.check_output(["tmux", "-S", sock, "-f", "/dev/null", *argv],
                                           env=env, text=True, stderr=subprocess.DEVNULL, timeout=10)

        def events():
            return read_lines(hook_output)

        def records():
            paths = list((root / "projects").glob("*/" + sid + ".jsonl"))
            if len(paths) > 1:
                raise ProbeFailure("fixture_transcript_ambiguous")
            return [row for path in paths for row in read_lines(path) if row.get("sessionId") == sid]

        def registry():
            path = root / "sessions" / (str(pid) + ".json")
            try:
                value = json.loads(path.read_text())
            except (OSError, ValueError):
                return None
            if value.get("pid") != pid or value.get("sessionId") != sid or Path(value.get("cwd", "/")).resolve() != project:
                raise ProbeFailure("fixture_registry_identity_mismatch")
            return value

        try:
            report["claude_version"] = subprocess.check_output(["claude", "--version"], text=True, timeout=10).strip()
            auth = subprocess.run(["claude", "auth", "status", "--json"], env=env,
                                  capture_output=True, text=True, timeout=10)
            if auth.returncode or json.loads(auth.stdout).get("authMethod") != "api_key":
                raise ProbeFailure("fixture_dummy_auth_not_selected")
            report["dummy_api_auth_selected"] = True
            tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "180", "-y", "55",
                 "claude", "--restricted", "--setting-sources", "", "--strict-mcp-config",
                 "--disable-slash-commands", "--permission-mode", "manual", "--session-id", sid,
                 "--settings", str(settings), "--tools", "")
            pid = int(tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip())
            report["fixture_pid"] = pid
            handled = set()

            def ready():
                screen = tmux("capture-pane", "-p", "-t", "fixture:0.0")
                if "Do you want to use this API key" in screen and "api" not in handled:
                    if "Yes" in screen and "No" in screen:
                        tmux("send-keys", "-t", "fixture:0.0", "1", "Enter")
                        handled.add("api")
                if "Yes, I trust this folder" in screen and "trust" not in handled:
                    if not args.allow_fixture_trust or str(project) not in screen:
                        raise ProbeFailure("fixture_trust_not_authorized_or_path_not_visible")
                    if "❯ No, exit" in screen:
                        tmux("send-keys", "-t", "fixture:0.0", "Down")
                        wait(lambda: "❯ Yes, I trust this folder" in tmux("capture-pane", "-p", "-t", "fixture:0.0"),
                             "fixture_trust_selection_not_updated", 5)
                    elif "❯ Yes, I trust this folder" not in screen:
                        raise ProbeFailure("fixture_trust_selection_unknown")
                    tmux("send-keys", "-t", "fixture:0.0", "Enter")
                    handled.add("trust")
                    report["fixture_trust_scope"] = "explicit project in isolated settings only"
                return any(e["event"] == "SessionStart" for e in events()) and registry()

            wait(ready, "fixture_startup_not_observed")
            prompt = "Reply with exactly WMUX_LOCAL_TUI_FAILURE."
            tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + prompt + "\x1b[201~")
            wait(lambda: prompt in tmux("capture-pane", "-p", "-t", "fixture:0.0"), "fixture_prompt_not_visible", 10)
            tmux("send-keys", "-t", "fixture:0.0", "Enter")
            report["fixture_prompt_submissions"] = 1
            wait(lambda: counters["requests"] and api_error_rows(records()) and registry().get("status") == "idle",
                 "native_api_failure_not_observed", 35)
            rows = records()
            inputs = [row for row in rows if row.get("type") == "user" and record_text(row) == prompt]
            errors = bound_api_errors(rows, sid, inputs[0]["uuid"]) if len(inputs) == 1 else []
            if not errors or len(errors) != len(api_error_rows(rows)):
                raise ProbeFailure("api_error_not_bound_to_fixture_input")
            report.update(input_uuid=inputs[0]["uuid"], native_error_uuids=[row["uuid"] for row in errors],
                          native_api_error=True, native_status=registry()["status"],
                          native_api_statuses=[row.get("apiErrorStatus") for row in errors],
                          native_error_text_sha256=[hashlib.sha256(record_text(row).encode()).hexdigest() for row in errors])
            if not counters["dummy_key_only"] or any(e["event"] == "Stop" for e in events()):
                raise ProbeFailure("failure_boundary_not_preserved")
            report["status"] = "tui_api_failure_observation_verified"
        except (ProbeFailure, OSError, ValueError, subprocess.SubprocessError) as error:
            report["reason"] = str(error) if isinstance(error, ProbeFailure) else type(error).__name__
            if args.inspect_startup and pid is not None:
                screen = tmux("capture-pane", "-p", "-t", "fixture:0.0")
                screen = re.sub(r"https?://[^\s]+|[\w.+-]+@[\w.-]+\.[A-Za-z]+|/(?:Users|private|tmp|home)/[^\s]+", "[private]", screen)
                print("[fixture startup diagnostic]\n" + screen[:4500], file=sys.stderr)
        finally:
            report.update(local_api_requests=counters["requests"], dummy_key_only=counters["dummy_key_only"],
                          events=events(), native_record_shapes=[{"type": row.get("type"),
                          "keys": sorted(row), "is_api_error": row.get("isApiErrorMessage"),
                          "uuid": row.get("uuid"), "parent_uuid": row.get("parentUuid"),
                          "text_sha256": hashlib.sha256(record_text(row).encode()).hexdigest() if row.get("type") in ("user", "assistant") else None}
                          for row in records()])
            try:
                tmux("kill-server")
                report["fixture_stopped"] = True
            except (OSError, subprocess.SubprocessError):
                report["fixture_stopped"] = pid is None
            server.shutdown()
            server.server_close()
            thread.join(timeout=3)
            report["local_server_stopped"] = not thread.is_alive()
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({key: value for key, value in report.items() if key not in ("events", "native_record_shapes")}, indent=2))
    return 0 if report["status"].endswith("_verified") else 1


def read_lines(path):
    result = []
    if path.exists():
        for line in path.read_text().splitlines():
            try:
                result.append(json.loads(line))
            except ValueError:
                pass
    return result


if __name__ == "__main__":
    sys.exit(main())
