"""Bind only the owned one-time true approval; no provider calls or raw text output."""
import re

from reconcile import ProbeFailure, bound_terminal_stop, peer_queued_attachment, peer_receipt, record_text


def owned_true_call(entries, sid, original_id, tool_id):
    rows = [row for row in entries if row.get("sessionId") == sid]
    originals = [row for row in rows if row.get("uuid") == original_id and row.get("type") == "user"]
    calls = [(row, block) for row in rows if row.get("type") == "assistant"
             and isinstance(row.get("message", {}).get("content"), list)
             for block in row["message"]["content"]
             if isinstance(block, dict) and block.get("type") == "tool_use" and block.get("id") == tool_id]
    if len(originals) != 1 or len(calls) != 1:
        raise ProbeFailure("approval_owned_call_ambiguous")
    call, block = calls[0]
    value = block.get("input", {})
    if (block.get("name") != "Bash" or not isinstance(value, dict) or value.get("command") != "/usr/bin/true"
            or value.get("run_in_background", False) is not False):
        raise ProbeFailure("approval_command_not_exact_foreground_true")
    by_uuid = {row["uuid"]: row for row in rows if row.get("uuid")}
    if len(by_uuid) != sum(bool(row.get("uuid")) for row in rows):
        raise ProbeFailure("approval_duplicate_record_identity")
    parent, seen = call.get("parentUuid"), set()
    while parent != original_id:
        if parent in seen or parent not in by_uuid or by_uuid[parent].get("type") == "user":
            raise ProbeFailure("approval_call_not_bound_to_original")
        seen.add(parent)
        parent = by_uuid[parent].get("parentUuid")
    return originals[0], call


def approved_result(entries, events, sid, original_id, tool_id):
    original, call = owned_true_call(entries, sid, original_id, tool_id)
    results = []
    for row in entries:
        blocks = row.get("message", {}).get("content")
        if row.get("sessionId") != sid or row.get("type") != "user" or not isinstance(blocks, list):
            continue
        for block in blocks:
            if isinstance(block, dict) and block.get("type") == "tool_result" and block.get("tool_use_id") == tool_id:
                if (len(blocks) != 1 or row.get("parentUuid") != call.get("uuid")
                        or block.get("is_error") not in (None, False)):
                    raise ProbeFailure("approval_result_not_successful_or_bound")
                results.append(row)
    post = [event for event in events if event.get("session_id") == sid
            and event.get("event") == "PostToolUse" and event.get("tool_use_id") == tool_id]
    if len(results) > 1 or len(post) > 1:
        raise ProbeFailure("approval_success_ambiguous")
    if any(event.get("session_id") == sid and event.get("event") == "PostToolUseFailure"
           and event.get("tool_use_id") == tool_id for event in events):
        raise ProbeFailure("approval_tool_failed")
    return (original, call, results[0], post[0]) if results and post else None


def reconcile_approved_peer(report, entries):
    sid = report["fixture_session_id"]
    approval, peer = report["checks"]["permission_approval"], report["checks"]["peer_permission"]
    events = report["events"]
    rows = [row for row in entries if row.get("sessionId") == sid]
    success = approved_result(rows, events, sid, approval["input_uuid"], approval["native_tool_use_id"])
    if (success is None or not approval.get("one_time_yes_verified") or not report.get("fixture_stopped")
            or report.get("model_calls") != 2 or not peer.get("permission_preserved_after_send")
            or peer.get("native_status_at_send") != "waiting"):
        raise ProbeFailure("approval_fixture_not_bound")
    original, call, result, post = success
    if len([event for event in events if event.get("session_id") == sid and event.get("event") == "PostToolUse"]) != 1:
        raise ProbeFailure("approval_unexpected_tool_execution")
    tokens = re.findall(r"\bWMUX_APPROVED_[A-F0-9]{10}\b", record_text(original))
    if len(tokens) != 1:
        raise ProbeFailure("approval_original_token_ambiguous")
    original_end = bound_terminal_stop(rows, events, sid, original["uuid"], tokens[0])
    if original_end and (rows.index(original_end[0]) <= rows.index(result)
                         or post["observed_ns"] >= original_end[1]["observed_ns"]):
        raise ProbeFailure("approval_original_completion_order_invalid")
    receipt = peer_receipt(rows, sid, peer["dispatch_id"], peer["sender_pid"])
    attachment = peer_queued_attachment(rows, sid, peer["dispatch_id"], peer["sender_pid"])
    if bool(receipt) == bool(attachment):
        raise ProbeFailure("approval_peer_delivery_ambiguous")
    original_order = [rows.index(row) for row in (original, call, result)]
    if original_order != sorted(set(original_order)):
        raise ProbeFailure("approval_original_order_invalid")
    outcome = {"schema_version": 1, "status": "permission_approval_replay_verified", "model_calls": 0,
               "fixture_session_id": sid, "original_input_uuid": original["uuid"],
               "native_tool_use_id": approval["native_tool_use_id"], "successful_result_uuid": result["uuid"],
               "command_executed_once": True, "one_time_yes_verified": True,
               "original_reply_and_stop_bound": bool(original_end), "peer_reply_and_stop_bound": False,
               "automatic_delivery_for_waiting": "ineligible", "automatic_retry": False,
               "confirmed_provider_fixture_inputs": 2, "ended_replies": int(bool(original_end))}
    if attachment:
        if rows.index(attachment) <= rows.index(result):
            raise ProbeFailure("approval_absorption_order_invalid")
        tokens = re.findall(r"\bWMUX_AFTER_PERMISSION_[A-F0-9]{10}\b", attachment["attachment"].get("prompt", ""))
        if len(tokens) != 1:
            raise ProbeFailure("approval_attachment_token_ambiguous")
        absorbed_end = bound_terminal_stop(rows, events, sid, original["uuid"], tokens[0])
        if absorbed_end and (rows.index(absorbed_end[0]) <= rows.index(attachment)
                             or post["observed_ns"] >= absorbed_end[1]["observed_ns"]):
            raise ProbeFailure("approval_absorbed_reply_order_invalid")
        outcome.update(delivery="absorbed_mid_turn", attachment_uuid=attachment["uuid"],
                       native_delivery_id=attachment["attachment"]["delivery_id"],
                       independent_peer_turn=False, absorbed_reply_bound_to_original_turn=bool(absorbed_end),
                       ended_replies=int(bool(original_end)) + int(bool(absorbed_end)))
        if absorbed_end:
            outcome.update(absorbed_reply_id=absorbed_end[0]["message"]["id"],
                           absorbed_reply_sha256=absorbed_end[1]["last_assistant_message_sha256"],
                           native_order="original_input < tool_call < success_result < peer_attachment < absorbed_reply")
        return outcome
    tokens = re.findall(r"\bWMUX_AFTER_PERMISSION_[A-F0-9]{10}\b", record_text(receipt))
    if len(tokens) != 1:
        raise ProbeFailure("approval_peer_token_ambiguous")
    peer_end = bound_terminal_stop(rows, events, sid, receipt["uuid"], tokens[0])
    if not original_end or not peer_end:
        raise ProbeFailure("approval_both_replies_not_bound")
    order = [rows.index(row) for row in (original, call, result, original_end[0], receipt, peer_end[0])]
    first, second = original.get("turnPosition", {}).get("turnIndex"), receipt.get("turnPosition", {}).get("turnIndex")
    if (order != sorted(set(order)) or type(first) is not int or type(second) is not int or second <= first
            or post["observed_ns"] >= original_end[1]["observed_ns"]
            or original_end[1]["observed_ns"] >= peer_end[1]["observed_ns"]):
        raise ProbeFailure("approval_turn_order_invalid")
    outcome.update(delivery="accepted", peer_input_uuid=receipt["uuid"], original_turn=first, peer_turn=second,
                   original_reply_id=original_end[0]["message"]["id"], peer_reply_id=peer_end[0]["message"]["id"],
                   peer_reply_and_stop_bound=True, independent_peer_turn=True, ended_replies=2,
                   native_order="original_input < tool_call < success_result < original_reply < peer_input < peer_reply")
    return outcome
