"""Observe acceptance and terminal replies in one explicitly bound fixture."""
import hashlib
import uuid


class ProbeFailure(Exception):
    pass


def record_text(entry):
    content = entry.get("message", {}).get("content", [])
    if isinstance(content, str):
        return content
    if not isinstance(content, list):
        return ""
    return "\n".join(part.get("text", "") for part in content
                     if isinstance(part, dict) and part.get("type") == "text")


def peer_receipt(entries, session_id, dispatch_id, sender_pid):
    matches = []
    for entry in entries:
        origin = entry.get("origin", {})
        if (entry.get("sessionId") == session_id and entry.get("type") == "user"
                and isinstance(origin, dict) and origin.get("kind") == "peer"
                and origin.get("from") == "wmux-phase0"
                and origin.get("msg_id") == dispatch_id
                and origin.get("verifiedPeerPid") == sender_pid):
            matches.append(entry)
    if len(matches) > 1:
        raise ProbeFailure("peer_receipt_ambiguous")
    if not matches:
        return None
    try:
        uuid.UUID(matches[0]["uuid"])
    except (KeyError, ValueError, TypeError, AttributeError):
        raise ProbeFailure("peer_receipt_uuid_invalid")
    return matches[0]


def peer_queued_attachment(entries, session_id, dispatch_id, sender_pid):
    """Observe a peer message absorbed into a turn; this is not a separate receipt."""
    matches = []
    for entry in entries:
        attachment = entry.get("attachment", {})
        origin = attachment.get("origin", {}) if isinstance(attachment, dict) else {}
        if (entry.get("sessionId") == session_id and entry.get("type") == "attachment" and isinstance(attachment, dict)
                and attachment.get("type") == "queued_command" and isinstance(origin, dict)
                and origin.get("kind") == "peer" and origin.get("from") == "wmux-phase0"
                and origin.get("msg_id") == dispatch_id and origin.get("verifiedPeerPid") == sender_pid):
            matches.append(entry)
    if len(matches) > 1:
        raise ProbeFailure("peer_attachment_ambiguous")
    if not matches:
        return None
    try:
        for value in (matches[0]["uuid"], matches[0]["attachment"]["source_uuid"], matches[0]["attachment"]["delivery_id"]):
            uuid.UUID(value)
    except (KeyError, ValueError, TypeError, AttributeError):
        raise ProbeFailure("peer_attachment_identity_invalid")
    return matches[0]


def terminal_reply(entries, session_id, input_uuid, token, suffix=False):
    scoped = [e for e in entries if e.get("sessionId") == session_id]
    by_uuid = {}
    for entry in scoped:
        key = entry.get("uuid")
        if key:
            if key in by_uuid:
                raise ProbeFailure("transcript_uuid_ambiguous")
            by_uuid[key] = entry

    def linked_tool_result(entry):
        blocks = entry.get("message", {}).get("content")
        if not isinstance(blocks, list) or not blocks or any(
                not isinstance(block, dict) or block.get("type") != "tool_result" for block in blocks):
            return False
        result_ids = [block.get("tool_use_id") for block in blocks]
        if any(not isinstance(key, str) or not key for key in result_ids) or len(set(result_ids)) != len(result_ids):
            return False
        parent = entry.get("parentUuid")
        seen = set()
        while parent and parent not in seen and parent in by_uuid:
            seen.add(parent)
            ancestor = by_uuid[parent]
            if ancestor.get("type") == "user":
                return False
            if ancestor.get("type") == "assistant":
                content = ancestor.get("message", {}).get("content", [])
                if not isinstance(content, list):
                    return False
                call_ids = {block.get("id") for block in content
                            if isinstance(block, dict) and block.get("type") == "tool_use"
                            and isinstance(block.get("id"), str)}
                return set(result_ids).issubset(call_ids)
            parent = ancestor.get("parentUuid")
        return False

    def belongs_to_input(entry):
        cursor = entry.get("parentUuid")
        seen = set()
        while cursor and cursor not in seen and cursor in by_uuid:
            seen.add(cursor)
            ancestor = by_uuid[cursor]
            if ancestor.get("type") == "user":
                if cursor == input_uuid:
                    return True
                if not linked_tool_result(ancestor):
                    return False
            cursor = ancestor.get("parentUuid")
        return False

    matches = []
    for entry in scoped:
        message = entry.get("message", {})
        if entry.get("type") != "assistant" or message.get("stop_reason") != "end_turn":
            continue
        text = record_text(entry).strip()
        text_matches = text.endswith(token) if suffix else text == token
        if text_matches and message.get("id") and belongs_to_input(entry):
            matches.append(entry)
    if len(matches) > 1:
        raise ProbeFailure("terminal_reply_ambiguous")
    return matches[0] if matches else None


def bound_terminal_stop(entries, events, session_id, input_uuid, token):
    """A session's Stop cannot finish a different or cancelled input."""
    reply = terminal_reply(entries, session_id, input_uuid, token)
    if reply is None:
        return None
    digest = hashlib.sha256(token.encode()).hexdigest()
    stops = [event for event in events if event.get("session_id") == session_id and event.get("event") == "Stop"
             and event.get("last_assistant_message_sha256") == digest]
    if len(stops) > 1:
        raise ProbeFailure("terminal_stop_ambiguous")
    return (reply, stops[0]) if stops else None
