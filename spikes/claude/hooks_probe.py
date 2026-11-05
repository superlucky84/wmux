#!/usr/bin/env python3
"""Phase 0: hook startup/reload and Stop/transcript binding in a fresh Claude TUI."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time
import uuid

from hooks import EVENTS
from reconcile import ProbeFailure, record_text, terminal_reply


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
    args = parser.parse_args()
    if not args.allow_model_calls:
        parser.error("--allow-model-calls is required (two fixture prompts, or a blocked prompt with --reload-only)")
    if args.reload_only and args.interactions:
        parser.error("choose --reload-only or --interactions")
    if args.skip_permission and not args.interactions:
        parser.error("--skip-permission requires --interactions")
    if args.question_only and not args.interactions:
        parser.error("--question-only requires --interactions")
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
                        handler["args"] = handler["args"] + ["--ask-bash"]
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
                tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "140", "-y", "50",
                     "claude", "--session-id", sid, "--name", "wmux-hooks-" + sid[:8],
                     *settings_args,
                     "--tools", "Bash,Read,AskUserQuestion" if args.interactions else "",
                     "--strict-mcp-config", "--disable-slash-commands", "--effort", "low")
                pid = int(tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip())
                report["fixture_pid"] = pid
                wait(registry, "fixture_registry_not_ready", 25)
                wait(lambda: any(e["event"] == "SessionStart" for e in hook_events()), "startup_hook_not_observed", 15)
                report["checks"]["startup_hook"] = True
                if args.interactions:
                    def submit(prompt, token):
                        tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + prompt + "\x1b[201~")
                        wait(lambda: token in tmux("capture-pane", "-p", "-t", "fixture:0.0"), "fixture_input_not_visible", 10)
                        tmux("send-keys", "-t", "fixture:0.0", "Enter")
                        report["model_calls"] += 1

                    if not args.skip_permission and not args.question_only:
                        token = "WMUX_DENIED_" + uuid.uuid4().hex[:10].upper()
                        prompt = "Use Bash to run /usr/bin/true exactly once. Wait for permission. If denied, reply with exactly " + token + ". Do not use other tools or retry."
                        submit(prompt, token)
                        permission = wait(lambda: [e for e in hook_events() if e["event"] == "PermissionRequest" and e.get("tool_name") == "Bash"],
                                          "permission_request_not_observed", 45)[-1]
                        report["checks"]["permission_wait"] = {"event": permission["event"], "native_status": registry().get("status"),
                                                                 "tool_use_id": permission.get("tool_use_id")}
                        pending = [e for e in hook_events() if e["event"] == "PreToolUse" and e.get("tool_name") == "Bash"]
                        if len(pending) != 1 or not pending[0].get("tool_use_id"):
                            raise ProbeFailure("permission_tool_ambiguous")
                        pending_id = pending[0]["tool_use_id"]
                        tmux("send-keys", "-t", "fixture:0.0", "Escape")

                        def rejected():
                            return any(isinstance(block, dict) and block.get("type") == "tool_result"
                                       and block.get("tool_use_id") == pending_id and block.get("is_error") is True
                                       for row in records() for block in row.get("message", {}).get("content", [])
                                       if isinstance(row.get("message", {}).get("content"), list))

                        wait(lambda: rejected() and registry() and registry().get("status") == "idle", "permission_rejection_not_observed", 15)
                        report["checks"]["permission_cancel"] = {"native_tool_use_id": pending_id, "native_error_result": True,
                                                                   "stop_event_observed": any(e["event"] == "Stop" for e in hook_events())}
                        report["checks"]["denied_command_not_executed"] = not any(
                            e["event"] == "PostToolUse" and e.get("tool_use_id") == pending_id for e in hook_events())
                        if not report["checks"]["denied_command_not_executed"]:
                            raise ProbeFailure("denied_tool_executed")

                    if not args.question_only:
                        token = "WMUX_FAILED_" + uuid.uuid4().hex[:10].upper()
                        missing = project / ("wmux-missing-" + uuid.uuid4().hex)
                        prompt = "Use Read exactly once to open " + str(missing) + ". Do not create it. After the read fails reply with exactly " + token + ". No other tools or retries."
                        submit(prompt, token)
                        wait(lambda: completed(prompt, token), "failed_read_reply_not_bound")
                        failure = wait(lambda: [e for e in hook_events() if e["event"] == "PostToolUseFailure" and e.get("tool_name") == "Read"],
                                       "tool_failure_not_observed", 5)[-1]
                        report["checks"]["tool_failure"] = {"event": failure["event"], "tool_use_id": failure.get("tool_use_id"),
                                                              "error_present": failure.get("error_present"), "missing_file_not_created": not missing.exists()}

                    token = "WMUX_QUESTION_" + uuid.uuid4().hex[:10].upper()
                    prompt = "Call AskUserQuestion once. Ask: " + token + "? Give Alpha and Beta as the two options. Wait for the user's answer. Do not answer it yourself. Do not use any other tool."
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
    return 0 if report["status"] in ("hook_observation_verified", "project_hook_reload_verified", "interaction_observation_verified") else 1


if __name__ == "__main__":
    sys.exit(main())
