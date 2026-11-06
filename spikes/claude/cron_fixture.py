"""Exact owned cron fixture policy and transcript binding, never a scheduler."""
import hashlib
import json
import re

from reconcile import ProbeFailure


def cron_gate(payload, policy, first_request):
    value, name = payload.get("tool_input", {}), payload.get("tool_name")
    allowed = False
    if first_request is True and isinstance(value, dict):
        if name == "CronCreate" and policy.get("phase") == "create":
            prompt = value.get("prompt")
            allowed = (set(value) <= {"cron", "prompt", "recurring", "durable"}
                       and value.get("cron") == policy.get("cron") and isinstance(prompt, str)
                       and hashlib.sha256(prompt.encode()).hexdigest() == policy.get("prompt_sha256")
                       and value.get("recurring") is False and value.get("durable", False) is False)
        elif name == "CronDelete" and policy.get("phase") == "delete":
            target = policy.get("job_id")
            allowed = (isinstance(target, str) and re.fullmatch(r"[A-Za-z0-9_-]{8}", target) is not None
                       and value == {"id": target})
    return {"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "allow" if allowed else "deny",
                                  "permissionDecisionReason": "WMUX exact owned future cron fixture only"}}


def tool_exchange(entries, events, sid, original_id, name):
    rows = [row for row in entries if row.get("sessionId") == sid]
    originals = [row for row in rows if row.get("type") == "user" and row.get("uuid") == original_id]
    calls = [(row, block) for row in rows if row.get("type") == "assistant"
             and isinstance(row.get("message", {}).get("content"), list)
             for block in row["message"]["content"]
             if isinstance(block, dict) and block.get("type") == "tool_use" and block.get("name") == name]
    if len(originals) != 1:
        raise ProbeFailure("cron_original_input_ambiguous")
    if not calls:
        return None
    if len(calls) != 1:
        raise ProbeFailure("cron_tool_call_ambiguous")
    call, block = calls[0]
    if not isinstance(block.get("id"), str) or not re.fullmatch(r"[A-Za-z0-9_-]{1,150}", block["id"]):
        raise ProbeFailure("cron_tool_identity_missing")
    by_uuid = {row["uuid"]: row for row in rows if row.get("uuid")}
    if len(by_uuid) != sum(bool(row.get("uuid")) for row in rows):
        raise ProbeFailure("cron_duplicate_record_identity")
    parent, seen = call.get("parentUuid"), set()
    while parent != original_id:
        if parent in seen or parent not in by_uuid or by_uuid[parent].get("type") == "user":
            raise ProbeFailure("cron_call_not_bound_to_original")
        seen.add(parent)
        parent = by_uuid[parent].get("parentUuid")
    results = []
    for row in rows:
        blocks = row.get("message", {}).get("content")
        if row.get("type") != "user" or not isinstance(blocks, list):
            continue
        for result in blocks:
            if isinstance(result, dict) and result.get("type") == "tool_result" and result.get("tool_use_id") == block.get("id"):
                if (len(blocks) != 1 or row.get("parentUuid") != call["uuid"]
                        or result.get("is_error") is not None and result.get("is_error") is not False):
                    raise ProbeFailure("cron_result_failed_or_unbound")
                results.append(row)
    post = [event for event in events if event.get("session_id") == sid and event.get("event") == "PostToolUse"
            and event.get("tool_name") == name and event.get("tool_use_id") == block.get("id")]
    if any(event.get("session_id") == sid and event.get("event") == "PostToolUseFailure"
           and event.get("tool_use_id") == block["id"] for event in events):
        raise ProbeFailure("cron_tool_failure_observed")
    if len(results) > 1 or len(post) > 1:
        raise ProbeFailure("cron_tool_success_ambiguous")
    return (call, block, results[0], post[0]) if results and post else None


def native_job_id(result):
    candidates = set()
    value = result.get("toolUseResult")
    objects = [value] if isinstance(value, dict) else []
    texts = [block.get("content") for block in result.get("message", {}).get("content", [])
             if isinstance(block, dict) and block.get("type") == "tool_result" and isinstance(block.get("content"), str)]
    for text in texts:
        try:
            data = json.loads(text)
            if isinstance(data, dict):
                objects.append(data)
        except ValueError:
            pass
    for obj in objects:
        for key in ("id", "job_id", "jobId"):
            value = obj.get(key)
            if isinstance(value, str) and re.fullmatch(r"[A-Za-z0-9_-]{8}", value):
                candidates.add(value)
    source = "structured_owned_tool_result"
    if not candidates:
        source = "single_hex_id_in_owned_tool_result"
        for text in texts:
            candidates.update(re.findall(r"(?<![A-Za-z0-9_-])[a-f0-9]{8}(?![A-Za-z0-9_-])", text))
    if len(candidates) != 1:
        raise ProbeFailure("cron_native_job_id_ambiguous")
    return candidates.pop(), source


def pending_cron_state(stop):
    count = stop.get("session_crons_count")
    if type(count) is not int or count < 0:
        return "unknown"
    return "pending" if count else "empty"
