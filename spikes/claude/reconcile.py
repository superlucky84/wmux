"""Observe acceptance and terminal replies in one explicitly bound fixture."""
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


def terminal_reply(entries, session_id, input_uuid, token, suffix=False):
    scoped = [e for e in entries if e.get("sessionId") == session_id]
    by_uuid = {}
    for entry in scoped:
        key = entry.get("uuid")
        if key:
            if key in by_uuid:
                raise ProbeFailure("transcript_uuid_ambiguous")
            by_uuid[key] = entry

    def belongs_to_input(entry):
        cursor = entry.get("parentUuid")
        seen = set()
        while cursor and cursor not in seen and cursor in by_uuid:
            seen.add(cursor)
            ancestor = by_uuid[cursor]
            if ancestor.get("type") == "user":
                return cursor == input_uuid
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
