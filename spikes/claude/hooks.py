"""Passive hooks collector for one explicit Phase 0 fixture. No raw text is saved."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import sys
import time

from cron_fixture import cron_gate

EVENTS = {"SessionStart", "SessionEnd", "UserPromptSubmit", "Stop", "StopFailure",
          "PreToolUse", "PermissionRequest", "PostToolUse", "PostToolUseFailure",
          "Notification", "ConfigChange"}
ERROR_TYPES = {"rate_limit", "overloaded", "authentication_failed", "oauth_org_not_allowed",
               "account_on_hold", "billing_error", "invalid_request", "model_not_found", "server_error",
               "max_output_tokens", "cloud_credential_error", "unknown"}


def summarize(payload, session_id, project, revision):
    if not isinstance(payload, dict) or payload.get("session_id") != session_id:
        return None
    cwd = payload.get("cwd")
    if not isinstance(cwd, str) or not Path(cwd).is_absolute() or Path(cwd).resolve() != Path(project).resolve():
        return None
    if payload.get("agent_id") or payload.get("hook_event_name") not in EVENTS:
        return None
    event = payload["hook_event_name"]
    result = {"event": event, "session_id": session_id, "revision": revision,
              "observed_ns": time.time_ns()}
    for field in ("tool_name", "tool_use_id", "notification_type", "source"):
        value = payload.get(field)
        if isinstance(value, str) and re.fullmatch(r"[A-Za-z0-9_-]{1,150}", value):
            result[field] = value
    for field in ("prompt", "last_assistant_message"):
        value = payload.get(field)
        if isinstance(value, str):
            result[field + "_sha256"] = hashlib.sha256(value.encode()).hexdigest()
    if event == "Stop":
        for field in ("background_tasks", "session_crons"):
            value = payload.get(field)
            # Missing registries cannot be interpreted as empty/idle.
            result[field + "_count"] = len(value) if isinstance(value, list) else None
        result["background_tasks"] = [
            {key: task[key] for key in ("id", "type", "status")
             if isinstance(task.get(key), str) and re.fullmatch(r"[A-Za-z0-9 _-]{1,100}", task[key])}
            for task in payload.get("background_tasks", []) if isinstance(task, dict)
        ] if isinstance(payload.get("background_tasks"), list) else None
        result["stop_hook_active"] = payload.get("stop_hook_active") if type(payload.get("stop_hook_active")) is bool else None
    if event in ("StopFailure", "PostToolUseFailure"):
        result["error_present"] = bool(payload.get("error"))
    if event == "StopFailure":
        result["error_type"] = payload.get("error") if payload.get("error") in ERROR_TYPES else "unknown"
    return result


def background_gate(payload, command):
    if payload.get("hook_event_name") != "PreToolUse" or payload.get("tool_name") != "Bash":
        return None
    value = payload.get("tool_input", {})
    allowed = (isinstance(value, dict) and value.get("command") == command
               and value.get("run_in_background") is True)
    return {"hookSpecificOutput": {"hookEventName": "PreToolUse",
                                  "permissionDecision": "allow" if allowed else "deny",
                                  "permissionDecisionReason": "wmux owned background fixture only"}}


def true_once_gate(payload, first_request):
    value = payload.get("tool_input", {})
    owned = (first_request is True and payload.get("tool_name") == "Bash" and isinstance(value, dict)
             and value.get("command") == "/usr/bin/true" and value.get("run_in_background", False) is False)
    return {"hookSpecificOutput": {"hookEventName": "PreToolUse",
                                  "permissionDecision": "ask" if owned else "deny",
                                  "permissionDecisionReason": "WMUX one-time exact foreground true fixture"}}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--session", required=True)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--revision", required=True)
    parser.add_argument("--block-prompt", action="store_true",
                        help="fixture-only UserPromptSubmit gate for a model-free reload check")
    parser.add_argument("--ask-bash", action="store_true",
                        help="fixture-only permission observation: always ask before Bash")
    parser.add_argument("--ask-true-once", action="store_true",
                        help="fixture-only: ask for the first exact foreground /usr/bin/true; deny other tools/requests")
    parser.add_argument("--allow-background-command",
                        help="fixture-only exact Bash command and run_in_background=true gate")
    parser.add_argument("--cron-fixture-policy", help="fixture-only exact future cron creation/deletion policy")
    args = parser.parse_args()
    try:
        raw = sys.stdin.buffer.read((1 << 20) + 1)
        if len(raw) > 1 << 20:
            return
        entry = summarize(json.loads(raw), args.session, args.project, args.revision)
        if entry is None:
            return
        flags = os.O_WRONLY | os.O_APPEND | os.O_CREAT | getattr(os, "O_NOFOLLOW", 0)
        descriptor = os.open(args.output, flags, 0o600)
        try:
            os.write(descriptor, (json.dumps(entry) + "\n").encode())
        finally:
            os.close(descriptor)
        if args.block_prompt and entry["event"] == "UserPromptSubmit":
            print(json.dumps({"decision": "block", "reason": "WMUX_HOOK_BLOCKED",
                              "hookSpecificOutput": {"hookEventName": "UserPromptSubmit",
                                                     "suppressOriginalPrompt": True}}))
        if args.ask_bash and entry["event"] == "PreToolUse" and entry.get("tool_name") == "Bash":
            print(json.dumps({"hookSpecificOutput": {"hookEventName": "PreToolUse",
                              "permissionDecision": "ask", "permissionDecisionReason": "WMUX fixture permission observation"}}))
        if args.ask_true_once and entry["event"] == "PreToolUse":
            previous = [json.loads(line) for line in Path(args.output).read_text().splitlines()]
            first = sum(row.get("event") == "PreToolUse" for row in previous) == 1
            print(json.dumps(true_once_gate(json.loads(raw), first)))
        if args.allow_background_command:
            decision = background_gate(json.loads(raw), args.allow_background_command)
            if decision:
                print(json.dumps(decision))
        if args.cron_fixture_policy and entry["event"] == "PreToolUse":
            policy = json.loads(Path(args.cron_fixture_policy).read_text())
            previous = [json.loads(line) for line in Path(args.output).read_text().splitlines()]
            first = sum(row.get("event") == "PreToolUse" and row.get("tool_name") == entry.get("tool_name") for row in previous) == 1
            print(json.dumps(cron_gate(json.loads(raw), policy, first)))
    except (OSError, ValueError, TypeError):
        return  # A passive observation failure must not change the fixture turn.


if __name__ == "__main__":
    main()
