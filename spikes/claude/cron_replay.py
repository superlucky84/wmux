#!/usr/bin/env python3
"""Replay one owned create/delete cron fixture, no provider/model calls."""
import argparse
from datetime import datetime
import hashlib
import json
from pathlib import Path
import re
import subprocess

from cron_fixture import cron_gate, native_job_id, pending_cron_state, tool_exchange
from reconcile import ProbeFailure, bound_terminal_stop, record_text


def reconcile_cron(report, entries):
    sid = report["fixture_session_id"]
    rows = [row for row in entries if row.get("sessionId") == sid]
    events = report["events"]
    if not report.get("cron_removed") or not report.get("fixture_stopped") or report.get("model_calls") != 2:
        raise ProbeFailure("cron_fixture_scope_invalid")
    ends, exchanges, originals = {}, {}, {}
    for phase, name in (("created", "CronCreate"), ("deleted", "CronDelete")):
        check = report["checks"][phase]
        matches = [row for row in rows if row.get("type") == "user" and row.get("uuid") == check["input_uuid"]]
        if len(matches) != 1:
            raise ProbeFailure("cron_replay_input_ambiguous")
        original = matches[0]
        tokens = re.findall(r"\bWMUX_CRON_" + phase.upper() + r"_[A-F0-9]{12}\b", record_text(original))
        if len(tokens) != 1:
            raise ProbeFailure("cron_replay_reply_token_ambiguous")
        ended = bound_terminal_stop(rows, events, sid, original["uuid"], tokens[0])
        exchange = tool_exchange(rows, events, sid, original["uuid"], name)
        if (not ended or not exchange or exchange[1].get("id") != check["tool_use_id"]
                or ended[0]["message"]["id"] != check["assistant_message_id"]
                or exchange[3]["observed_ns"] >= ended[1]["observed_ns"]):
            raise ProbeFailure("cron_replay_reply_or_tool_not_bound")
        ends[phase], exchanges[phase], originals[phase] = ended, exchange, original
    job_id, source = native_job_id(exchanges["created"][2])
    if job_id != report.get("native_job_id"):
        raise ProbeFailure("cron_replay_job_identity_changed")
    text = record_text(originals["created"])
    prefix = 'Use CronCreate exactly once with cron "' + report["cron"] + '", prompt '
    if not text.startswith(prefix):
        raise ProbeFailure("cron_replay_request_not_pinned")
    future_prompt, unused = json.JSONDecoder().raw_decode(text[len(prefix):])
    if not isinstance(future_prompt, str):
        raise ProbeFailure("cron_replay_future_prompt_invalid")
    create_policy = {"phase": "create", "cron": report["cron"],
                     "prompt_sha256": hashlib.sha256(future_prompt.encode()).hexdigest()}
    for phase, name, policy in (("created", "CronCreate", create_policy),
                                ("deleted", "CronDelete", {"phase": "delete", "job_id": job_id})):
        allowed = cron_gate({"tool_name": name, "tool_input": exchanges[phase][1].get("input")}, policy, True)
        if allowed["hookSpecificOutput"]["permissionDecision"] != "allow":
            raise ProbeFailure("cron_replay_unowned_operation")
    if (pending_cron_state(ends["created"][1]) != "pending" or ends["created"][1].get("session_crons_count") != 1
            or pending_cron_state(ends["deleted"][1]) != "empty"):
        raise ProbeFailure("cron_replay_registry_counts_not_bound")
    target = datetime.fromisoformat(report["fixture_target_local"])
    if target.tzinfo is None or target.timestamp() - exchanges["created"][3]["observed_ns"] / 1e9 < 86400:
        raise ProbeFailure("cron_replay_schedule_not_far_enough")
    if report["cron"] != f"7 3 {target.day} {target.month} *" or target.hour != 3 or target.minute != 7:
        raise ProbeFailure("cron_replay_schedule_changed")
    order = [rows.index(row) for row in (originals["created"], exchanges["created"][0], exchanges["created"][2],
             ends["created"][0], originals["deleted"], exchanges["deleted"][0], exchanges["deleted"][2], ends["deleted"][0])]
    if (order != sorted(set(order)) or ends["created"][1]["observed_ns"] >= exchanges["deleted"][3]["observed_ns"]
            or len([event for event in events if event.get("event") == "PostToolUse"]) != 2):
        raise ProbeFailure("cron_replay_order_or_extra_tool_invalid")
    return {"schema_version": 1, "status": "cron_stop_replay_verified", "model_calls": 0,
            "fixture_session_id": sid, "native_job_id": job_id, "native_job_id_source": source,
            "created_input_uuid": originals["created"]["uuid"], "deleted_input_uuid": originals["deleted"]["uuid"],
            "created_reply_id": ends["created"][0]["message"]["id"], "deleted_reply_id": ends["deleted"][0]["message"]["id"],
            "first_stop_crons": 1, "second_stop_crons": 0, "first_response_ended_with_pending_cron": True,
            "owned_cron_removed": True, "logical_business_completion_inferred": False,
            "scheduled_fire_or_resume_verified": False, "confirmed_provider_fixture_inputs": 2, "ended_replies": 2,
            "native_order": "create_input < create_call < create_result < first_reply < delete_input < delete_call < delete_result < second_reply"}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--report", required=True)
    parser.add_argument("--transcript", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--verify-process-exit", action="store_true")
    args = parser.parse_args()
    report = json.loads(Path(args.report).read_text())
    path = Path(args.transcript)
    if path.is_symlink() or path.name != report["fixture_session_id"] + ".jsonl":
        parser.error("--transcript must name the explicit owned fixture session")
    result = reconcile_cron(report, [json.loads(line) for line in path.read_text().splitlines()])
    if args.verify_process_exit:
        pid = report.get("fixture_pid")
        if type(pid) is not int or pid <= 1:
            parser.error("fixture pid is invalid")
        check = subprocess.run(["ps", "-p", str(pid), "-o", "lstart="], capture_output=True, text=True, timeout=5)
        result["fixture_process_stopped_after_wait"] = check.returncode == 1
    Path(args.output).write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 1 if args.verify_process_exit and not result["fixture_process_stopped_after_wait"] else 0


if __name__ == "__main__":
    raise SystemExit(main())
