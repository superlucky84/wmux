#!/usr/bin/env python3
"""Phase 0 Claude boundaries: local API failure or one owned background task."""
import argparse
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import shlex
import signal
import subprocess
import sys
import tempfile
import threading
import time
import uuid
import re

from hooks import EVENTS
from reconcile import ProbeFailure, record_text, terminal_reply


def completed_task_notifications(rows, task_id):
    """Require a native user notification for this exact completed task."""
    result = []
    for row in rows:
        if row.get("type") != "user":
            continue
        value = record_text(row)
        ids = re.findall(r"<task-id>([^<>]+)</task-id>", value)
        statuses = re.findall(r"<status>([^<>]+)</status>", value)
        if "<task-notification>" in value and ids == [task_id] and statuses == ["completed"]:
            result.append(row)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--case", required=True, choices=("api-failure", "background"))
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--allow-model-calls", action="store_true")
    parser.add_argument("--observe-completion", action="store_true",
                        help="background only: release owned child after Stop; observe one automatic follow-up")
    args = parser.parse_args()
    if args.observe_completion and args.case != "background":
        parser.error("--observe-completion requires --case background")
    if args.case == "background" and not args.allow_model_calls:
        parser.error("--allow-model-calls is required for one background fixture prompt")
    project = Path(args.project).resolve(strict=True)
    if not project.is_dir():
        parser.error("--project must be a directory")
    sid = str(uuid.uuid4())
    env = {k: v for k, v in os.environ.items() if k not in ("TMUX", "TMUX_PANE")}
    root = Path(env.get("CLAUDE_CONFIG_DIR", str(Path.home() / ".claude")))
    report = {"schema_version": 1, "provider": "claude", "case": args.case,
              "fixture_session_id": sid, "fixture_only": True, "model_submissions": 0,
              "model_calls": 0, "status": "unverified", "automatic_delivery": "unverified"}

    def wait(check, reason, seconds=90):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            value = check()
            if value:
                return value
            time.sleep(.15)
        raise ProbeFailure(reason)

    with tempfile.TemporaryDirectory(prefix="wmux-claude-edge-", dir="/tmp") as temporary:
        directory = Path(temporary)
        settings, hooks_file = directory / "settings.json", directory / "hooks.jsonl"

        def configure(background_command=None):
            entries = {}
            for event in sorted(EVENTS):
                hook_args = [str(Path(__file__).with_name("hooks.py").resolve()), "--session", sid,
                             "--project", str(project), "--output", str(hooks_file), "--revision", args.case]
                if event == "PreToolUse" and background_command:
                    hook_args.extend(["--allow-background-command", background_command])
                entries[event] = [{"hooks": [{"type": "command", "command": sys.executable,
                                              "args": hook_args, "timeout": 5}]}]
            settings.write_text(json.dumps({"hooks": entries}))

        def events():
            result = []
            if hooks_file.exists():
                for line in hooks_file.read_text().splitlines():
                    try:
                        result.append(json.loads(line))
                    except ValueError:
                        pass
            return result

        base = ["claude", "--restricted", "--setting-sources", "", "--strict-mcp-config",
                "--disable-slash-commands", "--session-id", sid, "--settings", str(settings)]
        try:
            report["claude_version"] = subprocess.check_output(["claude", "--version"], text=True, timeout=10).strip()
            if args.case == "api-failure":
                configure()
                counters = {"requests": 0}

                class FailureAPI(BaseHTTPRequestHandler):
                    def do_POST(self):
                        counters["requests"] += 1
                        # Do not read or record request bodies or credentials.
                        payload = b'{"type":"error","error":{"type":"invalid_request_error","message":"wmux local failure fixture"}}'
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
                fixture_env = {k: v for k, v in env.items()
                               if not k.startswith("ANTHROPIC_") and k not in ("CLAUDE_CODE_OAUTH_TOKEN", "CLAUDECODE",
                                   "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY")}
                fixture_env.update(CLAUDE_CONFIG_DIR=str(directory / "config"),
                                   ANTHROPIC_API_KEY="sk-ant-wmux-phase0-not-a-real-key",
                                   ANTHROPIC_BASE_URL="http://127.0.0.1:" + str(server.server_port),
                                   CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC="1", DISABLE_TELEMETRY="1")
                try:
                    auth = subprocess.run(["claude", "auth", "status", "--json"], env=fixture_env,
                                          capture_output=True, text=True, timeout=10)
                    report["dummy_api_auth_selected"] = json.loads(auth.stdout).get("authMethod") == "api_key"
                    if not report["dummy_api_auth_selected"]:
                        raise ProbeFailure("fixture_dummy_auth_not_selected")
                    process = subprocess.run(base + ["--tools", "", "--no-session-persistence", "--verbose",
                                                    "--output-format", "stream-json", "--print", "Reply with exactly WMUX_LOCAL_FAILURE."],
                                             cwd=str(project), env=fixture_env, stdin=subprocess.DEVNULL,
                                             capture_output=True, text=True, timeout=40)
                    report["exit_code"] = process.returncode
                    report["local_api_requests"] = counters["requests"]
                    report["result_types"] = []
                    for line in process.stdout.splitlines():
                        try:
                            value = json.loads(line)
                        except ValueError:
                            continue
                        if value.get("type") == "result":
                            report["result_types"].append({"subtype": value.get("subtype"), "is_error": value.get("is_error")})
                    import re
                    diagnostic = re.sub(r"https?://[^\s]+|[\w.+-]+@[\w.-]+\.[A-Za-z]+|/(?:Users|private|tmp|home)/[^\s]+", "[private]", process.stderr)
                    if diagnostic.strip():
                        print("[local failure diagnostic] " + diagnostic[:800], file=sys.stderr, flush=True)
                    observed = [e for e in events() if e["event"] == "StopFailure"]
                    report.update(local_api_requests=counters["requests"], error_types=[e.get("error_type") for e in observed],
                                  stop_failure_observed=bool(observed),
                                  stop_observed=any(e["event"] == "Stop" for e in events()), real_account_credentials_used=False,
                                  transport="owned loopback failure API with dummy API key", fixture_prompt_submissions=1)
                    native_failure = len(report["result_types"]) == 1 and report["result_types"][0].get("is_error") is True
                    if counters["requests"] and process.returncode != 0 and not report["stop_observed"] and native_failure:
                        report["status"] = "headless_api_failure_observation_verified"
                finally:
                    server.shutdown()
                    server.server_close()
                    thread.join(timeout=3)
                    report["fixture_stopped"] = not thread.is_alive()
            else:
                auth = subprocess.run(["claude", "auth", "status", "--json"], capture_output=True, text=True, timeout=15)
                if auth.returncode or json.loads(auth.stdout).get("loggedIn") is not True:
                    raise ProbeFailure("cli_auth_not_ready")
                nonce = uuid.uuid4().hex
                child = directory / "waiter.py"
                pidfile = directory / "child.json"
                release = directory / "release"
                child.write_text("import os,json,sys,time\nfrom pathlib import Path\n"
                                 "Path(sys.argv[2]).write_text(json.dumps({'pid':os.getpid(),'nonce':sys.argv[1]}))\n"
                                 "deadline=time.monotonic()+240\n"
                                 "while time.monotonic()<deadline:\n"
                                 "    if len(sys.argv)>3 and Path(sys.argv[3]).exists(): break\n"
                                 "    time.sleep(.1)\n"
                                 "print('WMUX_OWNED_CHILD_COMPLETED')\n")
                command = shlex.join([sys.executable, str(child), nonce, str(pidfile)] +
                                     ([str(release)] if args.observe_completion else []))
                configure(command)
                sock = str(directory / "tmux.sock")

                def tmux(*argv):
                    return subprocess.check_output(["tmux", "-S", sock, "-f", "/dev/null", *argv],
                                                   env=env, text=True, stderr=subprocess.DEVNULL, timeout=10)

                def records():
                    paths = list((root / "projects").glob("*/" + sid + ".jsonl"))
                    if len(paths) > 1:
                        raise ProbeFailure("fixture_transcript_ambiguous")
                    rows = []
                    for path in paths:
                        for line in path.read_text().splitlines():
                            try:
                                row = json.loads(line)
                            except ValueError:
                                continue
                            if row.get("sessionId") == sid:
                                rows.append(row)
                    return rows

                try:
                    tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "160", "-y", "50",
                         *base, "--tools", "Bash", "--effort", "low")
                    pid = int(tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip())
                    report["fixture_pid"] = pid
                    wait(lambda: any(e["event"] == "SessionStart" for e in events()), "startup_not_observed", 25)
                    token = "WMUX_BACKGROUND_" + nonce[:12].upper()
                    resumed_token = "WMUX_RESUMED_" + nonce[:12].upper()
                    prompt = ("Use Bash exactly once with run_in_background=true. Exact command follows on its own line:\n" + command +
                              "\nThen immediately reply with exactly " + token + ". Do not wait for the task and do not use other tools.")
                    if args.observe_completion:
                        prompt += (" When a later task-notification says this background task completed, immediately reply with exactly " +
                                   resumed_token + ". Do not use tools to read its output or start another task.")
                    tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + prompt + "\x1b[201~")
                    wait(lambda: token in tmux("capture-pane", "-p", "-t", "fixture:0.0"), "prompt_not_visible", 10)
                    tmux("send-keys", "-t", "fixture:0.0", "Enter")
                    report.update(model_calls=1, model_submissions=1)
                    stop = wait(lambda: [e for e in events() if e["event"] == "Stop" and
                                        e.get("last_assistant_message_sha256") == hashlib.sha256(token.encode()).hexdigest()],
                                "background_stop_not_observed")[-1]
                    wait(lambda: pidfile.exists(), "background_child_not_started", 5)
                    state = json.loads(pidfile.read_text())
                    if state.get("nonce") != nonce:
                        raise ProbeFailure("background_child_identity_changed")
                    child_pid = state.get("pid")
                    if type(child_pid) is not int or child_pid <= 1:
                        raise ProbeFailure("background_child_pid_invalid")
                    child_state = subprocess.run(["ps", "-ww", "-p", str(child_pid), "-o", "command="],
                                                 capture_output=True, text=True, timeout=5)
                    child_alive = str(child) in child_state.stdout and nonce in child_state.stdout
                    if not child_alive:
                        raise ProbeFailure("background_child_no_longer_alive")
                    rows = records()
                    inputs = [row for row in rows if row.get("type") == "user" and record_text(row) == prompt]
                    if len(inputs) != 1:
                        raise ProbeFailure("background_input_not_bound")
                    reply = wait(lambda: terminal_reply(records(), sid, inputs[0]["uuid"], token), "background_reply_not_bound", 10)
                    report.update(input_uuid=inputs[0]["uuid"], assistant_message_id=reply["message"]["id"],
                                  background_tasks_count=stop.get("background_tasks_count"),
                                  background_tasks=stop.get("background_tasks"), session_crons_count=stop.get("session_crons_count"),
                                  owned_child_alive_at_stop=child_alive, logical_work_completion="not_completed_while_background_task_running")
                    if isinstance(stop.get("background_tasks_count"), int) and stop["background_tasks_count"] > 0:
                        report["status"] = "background_stop_observation_verified"
                    if args.observe_completion:
                        report["status"] = "unverified"
                        task_ids = [row["toolUseResult"]["backgroundTaskId"] for row in rows
                                    if isinstance(row.get("toolUseResult"), dict)
                                    and isinstance(row["toolUseResult"].get("backgroundTaskId"), str)]
                        tasks = stop.get("background_tasks") or []
                        if len(task_ids) != 1 or not any(task.get("id") == task_ids[0] and task.get("status") == "running"
                                                        for task in tasks):
                            raise ProbeFailure("background_task_identity_not_bound")
                        task_id = task_ids[0]
                        report.update(background_task_id=task_id, manual_prompt_submissions=1,
                                      automatic_notification_turns=0, expected_automatic_followups=1)
                        release.write_text(nonce)
                        notification = wait(lambda: completed_task_notifications(records(), task_id),
                                            "completed_notification_not_observed", 60)
                        if len(notification) != 1:
                            raise ProbeFailure("completed_notification_ambiguous")
                        notification = notification[0]
                        report["automatic_notification_turns"] = 1
                        resumed_reply = wait(lambda: terminal_reply(records(), sid, notification["uuid"], resumed_token),
                                             "automatic_followup_reply_not_bound", 60)
                        resumed_stop = wait(lambda: [event for event in events() if event["event"] == "Stop" and
                                                     event.get("last_assistant_message_sha256") == hashlib.sha256(resumed_token.encode()).hexdigest()],
                                            "automatic_followup_stop_not_bound", 10)[-1]
                        actual = subprocess.run(["ps", "-ww", "-p", str(child_pid), "-o", "command="],
                                                capture_output=True, text=True, timeout=5)
                        child_stopped = str(child) not in actual.stdout or nonce not in actual.stdout
                        if not child_stopped or resumed_stop.get("background_tasks_count") != 0:
                            raise ProbeFailure("background_task_not_cleared_after_notification")
                        report.update(status="background_completion_resume_verified", completed_notification_uuid=notification["uuid"],
                                      resumed_assistant_message_id=resumed_reply["message"]["id"],
                                      resumed_background_tasks_count=resumed_stop.get("background_tasks_count"),
                                      resumed_session_crons_count=resumed_stop.get("session_crons_count"),
                                      owned_child_stopped_after_release=child_stopped,
                                      logical_work_completion="fixture_background_finished_and_followup_bound")
                finally:
                    try:
                        tmux("kill-server")
                        report["fixture_stopped"] = True
                    except (subprocess.SubprocessError, OSError):
                        report["fixture_stopped"] = False
                    # Close the model owner first, so child exit cannot start a new turn.
                    if pidfile.exists():
                        state = json.loads(pidfile.read_text())
                        child_pid = state.get("pid")
                        if state.get("nonce") == nonce and type(child_pid) is int and child_pid > 1:
                            actual = subprocess.run(["ps", "-ww", "-p", str(child_pid), "-o", "command="], capture_output=True, text=True, timeout=5)
                            if str(child) in actual.stdout and nonce in actual.stdout:
                                os.kill(child_pid, signal.SIGTERM)
                            report["owned_child_cleanup_checked"] = True
        except (ProbeFailure, OSError, ValueError, subprocess.SubprocessError) as error:
            report["reason"] = str(error) if isinstance(error, ProbeFailure) else type(error).__name__
        report["events"] = events()
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({k: v for k, v in report.items() if k != "events"}, ensure_ascii=False, indent=2))
    return 0 if report["status"].endswith("_verified") else 1


if __name__ == "__main__":
    sys.exit(main())
