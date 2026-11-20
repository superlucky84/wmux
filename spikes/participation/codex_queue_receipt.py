"""Strict Phase 0 reconciliation of owned, still-pending Codex queue records."""
from dataclasses import dataclass
import hashlib
import json
import uuid

from binding import BindingError


def canonical_json(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def digest(value):
    return hashlib.sha256(canonical_json(value).encode()).hexdigest()


def identifier(value):
    return (isinstance(value, str) and 0 < len(value) <= 512
            and not any(ord(character) <= 32 or ord(character) == 127 for character in value))


def canonical_id(value):
    try:
        return isinstance(value, str) and str(uuid.UUID(value)) == value
    except (ValueError, AttributeError, TypeError):
        return False


@dataclass(frozen=True)
class QueueAttempt:
    thread_id: str
    dispatch_id: str
    attempt_id: str
    epoch: int
    text: str

    def __post_init__(self):
        if (not all(canonical_id(value) for value in (self.thread_id, self.dispatch_id, self.attempt_id))
                or type(self.epoch) is not int or self.epoch < 1
                or not isinstance(self.text, str) or not self.text or len(self.text.encode()) > 4096):
            raise BindingError("queue_attempt_invalid")

    @property
    def input(self):
        # Send the schema's default explicitly so roundtrips need no lossy normalization.
        return [{"type": "text", "text": self.text, "text_elements": []}]

    @property
    def metadata(self):
        return {"wmux_dispatch_id": self.dispatch_id, "wmux_attempt_id": self.attempt_id,
                "wmux_native_id": self.thread_id, "wmux_membership_epoch": str(self.epoch),
                "wmux_payload_sha256": digest(self.input)}

    @property
    def params(self):
        return {"threadId": self.thread_id, "clientUserMessageId": self.dispatch_id,
                "input": self.input, "responsesapiClientMetadata": self.metadata}


def queued_receipt(record, attempt, expected_id=None):
    if (not isinstance(record, dict)
            or set(record) != {"id", "clientUserMessageId", "input", "responsesapiClientMetadata"}
            or not identifier(record["id"]) or record["clientUserMessageId"] != attempt.dispatch_id
            or record["input"] != attempt.input or record["responsesapiClientMetadata"] != attempt.metadata
            or (expected_id is not None and record["id"] != expected_id)):
        raise BindingError("queue_receipt_unbound")
    return {"queued_id": record["id"], "dispatch_id": attempt.dispatch_id,
            "attempt_id": attempt.attempt_id, "native_id": attempt.thread_id,
            "membership_epoch": attempt.epoch, "input_sha256": digest(attempt.input),
            "record_sha256": digest(record), "state": "pending_only"}


def add_receipt(result, attempt):
    if not isinstance(result, dict) or set(result) != {"queuedSubmission"}:
        raise BindingError("queue_add_response_invalid")
    return queued_receipt(result["queuedSubmission"], attempt)


def pending_receipts(call, thread_id, attempts, expected_ids=None, max_pages=8, max_items=16):
    """Only list, never add/start. Empty/incomplete listings do not prove non-acceptance.

    Pagination is bounded traversal, not a consistent native event/snapshot cursor.
    A concurrent mutation can make a missing record unconfirmed. Exact binding and
    duplicate checks are required even when the queued ID was already observed.
    """
    if (not canonical_id(thread_id) or not isinstance(attempts, (list, tuple)) or not attempts
            or type(max_pages) is not int or not 1 <= max_pages <= 32
            or type(max_items) is not int or not 1 <= max_items <= 64
            or len(attempts) > max_items
            or any(not isinstance(item, QueueAttempt) or item.thread_id != thread_id for item in attempts)):
        raise BindingError("queue_lookup_scope_invalid")
    by_client = {item.dispatch_id: item for item in attempts}
    if len(by_client) != len(attempts):
        raise BindingError("queue_lookup_attempt_ambiguous")
    if expected_ids is not None and (not isinstance(expected_ids, dict) or set(expected_ids) != set(by_client)
            or any(not identifier(value) for value in expected_ids.values())
            or len(set(expected_ids.values())) != len(expected_ids)):
        raise BindingError("queue_lookup_known_ids_invalid")
    records, queued_ids, cursors = {}, set(), set()
    cursor = None
    for page in range(max_pages):
        params = {"threadId": thread_id, "limit": 1}
        if cursor is not None:
            params["cursor"] = cursor
        result = call("thread/queue/list", params)
        if (not isinstance(result, dict) or set(result) != {"data", "nextCursor"}
                or not isinstance(result["data"], list) or len(result["data"]) > max_items):
            raise BindingError("queue_page_invalid_or_end_unconfirmed")
        for item in result["data"]:
            if (not isinstance(item, dict) or not canonical_id(item.get("clientUserMessageId"))
                    or item["clientUserMessageId"] not in by_client):
                raise BindingError("queue_page_unowned_record")
            client_id = item["clientUserMessageId"]
            receipt = queued_receipt(item, by_client[client_id], None if expected_ids is None else expected_ids[client_id])
            if client_id in records or receipt["queued_id"] in queued_ids:
                raise BindingError("queue_page_duplicate_identity")
            records[client_id] = receipt
            queued_ids.add(receipt["queued_id"])
            if len(records) > max_items:
                raise BindingError("queue_item_limit")
        cursor = result["nextCursor"]
        if cursor is None:
            return {"outcome": "matched_pending" if records.keys() == by_client.keys() else "unconfirmed",
                    "pages": page+1, "receipts": list(records.values()),
                    "automatic_retry": False, "native_execution_or_completion_inferred": False,
                    "consistent_snapshot_cursor_verified": False}
        if not identifier(cursor) or cursor in cursors:
            raise BindingError("queue_cursor_invalid_or_repeated")
        cursors.add(cursor)
    raise BindingError("queue_page_limit")
