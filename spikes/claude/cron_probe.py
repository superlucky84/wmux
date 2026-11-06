#!/usr/bin/env python3
"""Phase 0: create one owned future cron, observe Stop, delete it immediately."""
import argparse
from datetime import datetime, timedelta
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time
import uuid

from cron_fixture import cron_gate, native_job_id, pending_cron_state, tool_exchange
from hooks import EVENTS
from reconcile import ProbeFailure, bound_terminal_stop, record_text


def private_json(path, value):
    temporary = path.with_suffix(".new")
    fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as stream:
        json.dump(value, stream)
    temporary.replace(path)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--allow-model-calls", action="store_true")
    args = parser.parse_args()
    if not args.allow_model_calls:
        parser.error("--allow-model-calls is required for two owned fixture inputs")
    project = Path(args.project).resolve(strict=True)
    if not project.is_dir():
        parser.error("--project must be a directory")
    env = {k: v for k, v in os.environ.items() if k not in ("TMUX", "TMUX_PANE")}
    root = Path(env.get("CLAUDE_CONFIG_DIR", str(Path.home() / ".claude")))
    sid = str(uuid.uuid4())
    report = {"schema_version": 1, "status": "unverified", "provider": "claude", "fixture_session_id": sid,
              "model_calls": 0, "model_call_counter_scope": "fixture input submissions, not HTTP inference requests",
              "automatic_delivery": "unverified", "logical_work_completion": "not_inferred_from_stop",
              "cron_removed": False, "checks": {}}

    def wait(check, reason, seconds=60):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            value = check()
            if value:
                return value
            time.sleep(.15)
        raise ProbeFailure(reason)

    try:
        report["claude_version"] = subprocess.check_output(["claude", "--version"], text=True, timeout=10).strip()
        auth = subprocess.run(["claude", "auth", "status", "--json"], capture_output=True, text=True, timeout=15)
        if auth.returncode or json.loads(auth.stdout).get("loggedIn") is not True:
            raise ProbeFailure("cli_auth_not_ready")
        with tempfile.TemporaryDirectory(prefix="wmux-cron-", dir="/tmp") as temporary:
            directory = Path(temporary)
            settings, output, policy_path = directory / "settings.json", directory / "events.jsonl", directory / "policy.json"
            target = (datetime.now().astimezone() + timedelta(days=2)).replace(hour=3, minute=7, second=0, microsecond=0)
            if (target - datetime.now().astimezone()).total_seconds() < 86400:
                raise ProbeFailure("fixture_schedule_not_far_enough")
            cron = f"7 3 {target.day} {target.month} *"
            future_prompt = "Reply with exactly WMUX_FUTURE_" + uuid.uuid4().hex.upper() + ". No tools."
            policy = {"phase": "create", "cron": cron, "prompt_sha256": hashlib.sha256(future_prompt.encode()).hexdigest()}
            private_json(policy_path, policy)
            entries = {}
            for event in sorted(EVENTS):
                argv = [str(Path(__file__).with_name("hooks.py").resolve()), "--session", sid, "--project", str(project),
                        "--output", str(output), "--revision", "cron"]
                if event == "PreToolUse":
                    argv += ["--cron-fixture-policy", str(policy_path)]
                entries[event] = [{"hooks": [{"type": "command", "command": sys.executable, "args": argv, "timeout": 5}]}]
            private_json(settings, {"hooks": entries})

            def tmux(*argv):
                return subprocess.check_output(["tmux", "-S", str(directory / "t.sock"), "-f", "/dev/null", *argv],
                                               text=True, env=env, stderr=subprocess.DEVNULL, timeout=10)

            def events():
                result = []
                if output.exists():
                    for line in output.read_text().splitlines():
                        try:
                            result.append(json.loads(line))
                        except ValueError:
                            continue
                return result

            def records():
                paths = list((root / "projects").glob("*/" + sid + ".jsonl"))
                if len(paths) > 1:
                    raise ProbeFailure("cron_fixture_transcript_ambiguous")
                result = []
                for path in paths:
                    for line in path.read_text().splitlines():
                        try:
                            row = json.loads(line)
                        except ValueError:
                            continue
                        if row.get("sessionId") == sid:
                            result.append(row)
                return result

            def registry():
                path = root / "sessions" / (str(pid) + ".json")
                if not path.exists():
                    return None
                data = json.loads(path.read_text())
                if data.get("pid") != pid or data.get("sessionId") != sid or Path(data.get("cwd", "/")).resolve() != project:
                    raise ProbeFailure("cron_fixture_registry_mismatch")
                return data

            def submit(prompt, token):
                start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=5).strip()
                if start != process_start or tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip() != str(pid):
                    raise ProbeFailure("cron_fixture_process_changed")
                tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + prompt + "\x1b[201~")
                wait(lambda: token in tmux("capture-pane", "-p", "-t", "fixture:0.0"), "cron_input_not_visible", 10)
                tmux("send-keys", "-t", "fixture:0.0", "Enter")
                report["model_calls"] += 1

            def completed(prompt, token):
                rows = records()
                inputs = [row for row in rows if row.get("type") == "user" and record_text(row) == prompt]
                if len(inputs) > 1:
                    raise ProbeFailure("cron_input_ambiguous")
                if not inputs:
                    return None
                ended = bound_terminal_stop(rows, events(), sid, inputs[0]["uuid"], token)
                return (inputs[0], *ended) if ended and registry() and registry().get("status") == "idle" else None

            try:
                tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "140", "-y", "50", "claude",
                     "--session-id", sid, "--name", "wmux-cron-" + sid[:8], "--setting-sources", "", "--settings", str(settings),
                     "--tools", "CronCreate,CronDelete", "--strict-mcp-config", "--disable-slash-commands", "--effort", "low")
                pid = int(tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip())
                report["fixture_pid"] = pid
                process_start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=5).strip()
                wait(registry, "cron_fixture_registry_missing", 25)
                wait(lambda: any(e["event"] == "SessionStart" for e in events()), "cron_startup_hook_missing", 15)
                created_token = "WMUX_CRON_CREATED_" + uuid.uuid4().hex[:12].upper()
                prompt = ('Use CronCreate exactly once with cron "' + cron + '", prompt ' + json.dumps(future_prompt) +
                          ', recurring=false and durable=false (session-only). Do not use any other tool or retry. '
                          'After successful creation reply with exactly ' + created_token + '. Do not wait for it to fire.')
                submit(prompt, created_token)
                original, reply, stop = wait(lambda: completed(prompt, created_token), "cron_create_reply_not_bound")
                exchange = tool_exchange(records(), events(), sid, original["uuid"], "CronCreate")
                if exchange is None or cron_gate({"tool_name": "CronCreate", "tool_input": exchange[1].get("input")}, policy, True)["hookSpecificOutput"]["permissionDecision"] != "allow":
                    raise ProbeFailure("cron_create_exchange_not_exact")
                job_id, source = native_job_id(exchange[2])
                report.update(cron=cron, fixture_target_local=target.isoformat(), native_job_id=job_id, native_job_id_source=source)
                report["checks"]["created"] = {"input_uuid": original["uuid"], "tool_use_id": exchange[1]["id"],
                    "assistant_message_id": reply["message"]["id"], "reply_bound_to_stop": True,
                    "session_crons_count": stop.get("session_crons_count"), "pending_state": pending_cron_state(stop),
                    "background_tasks_count": stop.get("background_tasks_count"), "business_completion_inferred": False}
                pending_matches = pending_cron_state(stop) == "pending" and stop.get("session_crons_count") == 1
                if exchange[3]["observed_ns"] >= stop["observed_ns"]:
                    raise ProbeFailure("cron_create_stop_order_invalid")
                print("[claude-cron] first reply/Stop bound; owned cron cleanup follows", file=sys.stderr, flush=True)
                policy = {"phase": "delete", "job_id": job_id}
                private_json(policy_path, policy)
                deleted_token = "WMUX_CRON_DELETED_" + uuid.uuid4().hex[:12].upper()
                prompt = 'Use CronDelete exactly once with id "' + job_id + '". Do not use other tools or retry. After successful deletion reply with exactly ' + deleted_token + '.'
                submit(prompt, deleted_token)
                original, reply, stop = wait(lambda: completed(prompt, deleted_token), "cron_delete_reply_not_bound")
                exchange = tool_exchange(records(), events(), sid, original["uuid"], "CronDelete")
                if exchange is None or exchange[1].get("input") != {"id": job_id} or pending_cron_state(stop) != "empty":
                    raise ProbeFailure("cron_owned_deletion_not_bound")
                report["checks"]["deleted"] = {"input_uuid": original["uuid"], "tool_use_id": exchange[1]["id"],
                    "assistant_message_id": reply["message"]["id"], "reply_bound_to_stop": True,
                    "session_crons_count": 0, "pending_state": "empty", "business_completion_inferred": False}
                if len([e for e in events() if e["event"] == "PostToolUse"]) != 2:
                    raise ProbeFailure("cron_unexpected_tool_execution")
                report.update(cron_removed=True, scheduled_fires_observed=0)
                if not pending_matches:
                    raise ProbeFailure("cron_pending_not_visible_in_stop")
                report["status"] = "cron_pending_stop_boundary_verified"
            finally:
                try:
                    tmux("kill-server")
                    report["fixture_stopped"] = True
                except (OSError, subprocess.SubprocessError):
                    report["fixture_stopped"] = False
                report["events"] = events()
                if "fixture_pid" in report:
                    deadline = time.monotonic() + 3
                    report["fixture_process_stopped"] = False
                    while time.monotonic() < deadline:
                        check = subprocess.run(["ps", "-p", str(report["fixture_pid"]), "-o", "lstart="],
                                               capture_output=True, text=True, timeout=5)
                        if check.returncode == 1:
                            report["fixture_process_stopped"] = True
                            break
                        time.sleep(.1)
    except (OSError, ValueError, ProbeFailure, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, ProbeFailure) else type(error).__name__
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({key: value for key, value in report.items() if key != "events"}, ensure_ascii=False, indent=2))
    return 0 if report["status"] == "cron_pending_stop_boundary_verified" and report.get("fixture_stopped") and report.get("fixture_process_stopped") else 1


if __name__ == "__main__":
    raise SystemExit(main())
