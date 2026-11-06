#!/usr/bin/env python3
"""Reconcile only one owned permission/peer fixture; never invoke a model."""
import argparse
import json
from pathlib import Path
import re

from reconcile import ProbeFailure, bound_terminal_stop, peer_receipt, record_text
from permission_approval import reconcile_approved_peer


def reconcile_permission_peer(report, entries):
    sid = report["fixture_session_id"]
    checks = report["checks"]
    original_id = checks["permission_cancel"]["input_uuid"]
    pending_id = checks["permission_cancel"]["native_tool_use_id"]
    peer = checks["peer_permission"]
    events = report["events"]
    rows = [row for row in entries if row.get("sessionId") == sid]
    original = [row for row in rows if row.get("uuid") == original_id and row.get("type") == "user"]
    if len(original) != 1 or report.get("model_calls") != 2 or not report.get("fixture_stopped"):
        raise ProbeFailure("permission_fixture_not_bound")
    denied_tokens = re.findall(r"\bWMUX_DENIED_[A-F0-9]{10}\b", record_text(original[0]))
    if len(denied_tokens) != 1:
        raise ProbeFailure("permission_prompt_token_ambiguous")
    calls = [(row, block) for row in rows if row.get("type") == "assistant"
             for block in row.get("message", {}).get("content", [])
             if isinstance(block, dict) and block.get("type") == "tool_use" and block.get("id") == pending_id]
    if (len(calls) != 1 or calls[0][1].get("name") != "Bash"
            or calls[0][1].get("input", {}).get("command") != "/usr/bin/true"):
        raise ProbeFailure("permission_owned_command_not_bound")
    by_uuid = {row["uuid"]: row for row in rows if row.get("uuid")}
    parent, visited = calls[0][0].get("parentUuid"), set()
    while parent != original_id:
        if parent in visited or parent not in by_uuid or by_uuid[parent].get("type") == "user":
            raise ProbeFailure("permission_call_not_bound_to_original")
        visited.add(parent)
        parent = by_uuid[parent].get("parentUuid")
    results = [row for row in rows if row.get("type") == "user" and row.get("parentUuid") == calls[0][0].get("uuid")
               and any(isinstance(block, dict) and block.get("type") == "tool_result"
                       and block.get("tool_use_id") == pending_id and block.get("is_error") is True
                       for block in row.get("message", {}).get("content", []) if isinstance(block, dict))]
    if len(results) != 1 or any(event.get("event") == "PostToolUse" and event.get("tool_use_id") == pending_id for event in events):
        raise ProbeFailure("permission_cancel_not_bound")
    receipt = peer_receipt(rows, sid, peer["dispatch_id"], peer["sender_pid"])
    if receipt is None:
        raise ProbeFailure("permission_peer_receipt_absent")
    tokens = re.findall(r"\bWMUX_AFTER_PERMISSION_[A-F0-9]{10}\b", record_text(receipt))
    if len(tokens) != 1:
        raise ProbeFailure("permission_peer_token_ambiguous")
    ended = bound_terminal_stop(rows, events, sid, receipt["uuid"], tokens[0])
    if ended is None:
        raise ProbeFailure("permission_peer_reply_and_stop_absent")
    reply, stop = ended
    indices = [rows.index(row) for row in (original[0], calls[0][0], results[0], receipt, reply)]
    first_turn = original[0].get("turnPosition", {}).get("turnIndex")
    next_turn = receipt.get("turnPosition", {}).get("turnIndex")
    if (indices != sorted(set(indices)) or type(first_turn) is not int or type(next_turn) is not int
            or next_turn <= first_turn):
        raise ProbeFailure("permission_peer_order_invalid")
    original_ended = bound_terminal_stop(rows, events, sid, original_id, denied_tokens[0])
    if original_ended or not peer.get("permission_preserved_after_send") or peer.get("native_status_at_send") != "waiting":
        raise ProbeFailure("permission_scope_or_waiting_observation_invalid")
    return {"schema_version": 1, "status": "permission_peer_replay_verified", "model_calls": 0,
            "fixture_session_id": sid, "native_tool_use_id": pending_id,
            "original_input_uuid": original_id, "cancelled_tool_result_uuid": results[0]["uuid"],
            "peer_input_uuid": receipt["uuid"], "peer_reply_id": reply["message"]["id"],
            "original_turn": first_turn, "peer_turn": next_turn,
            "permission_preserved_after_send": True, "command_not_executed": True,
            "original_reply_and_stop_bound": False, "peer_reply_and_stop_bound": True,
            "native_order": "original_input < tool_call < cancelled_result < peer_input < peer_reply",
            "background_tasks_count": stop.get("background_tasks_count"),
            "session_crons_count": stop.get("session_crons_count"),
            "automatic_delivery_for_waiting": "ineligible", "automatic_retry": False,
            "confirmed_provider_fixture_inputs": 2, "ended_replies": 1,
            "raw_report_stop_event_observed_scope": "any session Stop, including peer; not original completion"}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--report", required=True)
    parser.add_argument("--transcript", required=True)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    report = json.loads(Path(args.report).read_text())
    transcript = Path(args.transcript)
    if transcript.is_symlink() or transcript.name != report["fixture_session_id"] + ".jsonl":
        parser.error("--transcript must be the explicit owned fixture session file")
    reconcile = reconcile_approved_peer if "permission_approval" in report.get("checks", {}) else reconcile_permission_peer
    result = reconcile(report, [json.loads(line) for line in transcript.read_text().splitlines()])
    Path(args.output).write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
