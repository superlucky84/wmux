"""Reobserve one owned input through Codex's saved item APIs, without sending."""
from dataclasses import dataclass
import re

from binding import BindingError
from codex_queue_receipt import canonical_id, digest, identifier


@dataclass(frozen=True)
class SavedInputScope:
    thread_id: str
    turn_id: str
    client_id: str
    input_sha256: str
    original_queued_id: str
    original_attempt_id: str
    original_epoch: int

    def __post_init__(self):
        if (not all(canonical_id(value) for value in (self.thread_id, self.turn_id, self.client_id, self.original_attempt_id))
                or not isinstance(self.input_sha256, str) or not re.fullmatch(r"[0-9a-f]{64}", self.input_sha256)
                or not identifier(self.original_queued_id) or type(self.original_epoch) is not int or self.original_epoch < 1):
            raise BindingError("saved_input_scope_invalid")


def item_entry(entry, scope):
    if (not isinstance(entry, dict) or set(entry)-{"turnId", "item", "outputDeferred", "startedAtMs", "completedAtMs"}
            or entry.get("turnId") != scope.turn_id or not isinstance(entry.get("item"), dict)
            or ("outputDeferred" in entry and type(entry["outputDeferred"]) is not bool)):
        raise BindingError("saved_item_entry_invalid")
    item = entry["item"]
    if not identifier(item.get("id")) or not identifier(item.get("type")):
        raise BindingError("saved_item_identity_missing")
    return item


def selected_input(entry, scope, complete=False):
    item = item_entry(entry, scope)
    if (item.get("type") != "userMessage" or item.get("clientId") != scope.client_id
            or set(item)-{"id", "type", "clientId", "content", "startedAtMs", "completedAtMs"}):
        raise BindingError("saved_input_identity_unbound")
    deferred = entry.get("outputDeferred") is True
    if complete and deferred:
        raise BindingError("saved_input_read_still_deferred")
    if complete or not deferred:
        if not isinstance(item.get("content"), list) or digest(item["content"]) != scope.input_sha256:
            raise BindingError("saved_input_content_unbound")
    return item


def reobserve_saved_input(call, scope, max_pages=8, max_items=16):
    if (not isinstance(scope, SavedInputScope) or type(max_pages) is not int or not 1 <= max_pages <= 32
            or type(max_items) is not int or not 1 <= max_items <= 64):
        raise BindingError("saved_input_bounds_invalid")
    cursor, cursors, item_ids, selected = None, set(), set(), []
    skipped = {}
    for page in range(max_pages):
        params = {"threadId": scope.thread_id, "turnId": scope.turn_id, "limit": 1, "sortDirection": "asc",
                  "deferOutput": {"commandExecution": True, "mcpToolCall": True}}
        if cursor is not None:
            params["cursor"] = cursor
        result = call("thread/items/list", params)
        if (not isinstance(result, dict) or set(result)-{"data", "nextCursor", "backwardsCursor"}
                or not isinstance(result.get("data"), list) or "nextCursor" not in result):
            raise BindingError("saved_item_page_unconfirmed")
        for entry in result["data"]:
            item = item_entry(entry, scope)
            if item["id"] in item_ids:
                raise BindingError("saved_item_duplicate_id")
            item_ids.add(item["id"])
            if len(item_ids) > max_items:
                raise BindingError("saved_item_limit")
            if item["type"] != "userMessage":
                skipped[item["type"]] = skipped.get(item["type"], 0)+1
                continue  # Never hydrate command/MCP outputs to recover a user's input.
            selected_input(entry, scope)
            selected.append(entry)
            if len(selected) != 1:
                raise BindingError("saved_input_duplicate_client")
        cursor = result["nextCursor"]
        if cursor is None:
            break
        if not identifier(cursor) or cursor in cursors:
            raise BindingError("saved_item_cursor_invalid_or_repeated")
        cursors.add(cursor)
    else:
        raise BindingError("saved_item_page_limit")
    common = {"pages": page+1, "listed_items": len(item_ids), "skipped_item_types": skipped,
              "automatic_retry": False, "native_queued_id_reobserved": False,
              "native_attempt_or_epoch_reobserved": False, "logical_completion_inferred": False,
              "consistent_snapshot_cursor_verified": False}
    if not selected:
        return dict(common, outcome="unconfirmed", native_item_id=None)
    listed = selected[0]
    native_item_id = listed["item"]["id"]
    result = call("thread/items/read", {"threadId": scope.thread_id, "turnId": scope.turn_id, "itemIds": [native_item_id]})
    if not isinstance(result, dict) or set(result) != {"data"} or not isinstance(result["data"], list) or len(result["data"]) != 1:
        raise BindingError("saved_input_read_incomplete_or_ambiguous")
    saved = result["data"][0]
    read_item = selected_input(saved, scope, complete=True)
    if read_item["id"] != native_item_id:
        raise BindingError("saved_input_read_id_changed")
    return dict(common, outcome="archived_input_observed", native_item_id=native_item_id,
                native_thread_id=scope.thread_id, native_turn_id=scope.turn_id, native_client_id=scope.client_id,
                input_sha256=scope.input_sha256, listed_output_deferred=listed.get("outputDeferred"),
                listed_entry_sha256=digest(listed), read_entry_sha256=digest(saved),
                queued_id_from_original_add=scope.original_queued_id,
                attempt_id_from_local_record=scope.original_attempt_id, epoch_from_local_record=scope.original_epoch)
