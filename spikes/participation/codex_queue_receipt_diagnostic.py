#!/usr/bin/env python3
"""Read only the exact archived fixture from the preceding owned queue report."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

from binding import BindingError
from codex_hooks_probe import DenyProvider, observe_shared_daemon
from codex_queue_receipt import canonical_id, digest, identifier
from codex_queue_receipt_probe import PINNED_BINARY_SHA256, QueueRPC, error_fact, initialize
from probe import file_digest, process_stopped


class QueueReadOnlyRPC(QueueRPC):
    def call(self, method, params):
        if method == "initialize":
            return super().call(method, params)
        if (not isinstance(params, dict) or not canonical_id(params.get("threadId"))
                or params["threadId"] not in self.threads):
            raise BindingError("queue_diagnostic_thread_out_of_scope")
        if method == "thread/read":
            if params != {"threadId": params["threadId"], "includeTurns": False}:
                raise BindingError("queue_diagnostic_read_params_invalid")
        elif method == "thread/turns/list":
            if (set(params) - {"threadId", "limit", "sortDirection", "itemsView", "cursor"}
                    or type(params.get("limit")) is not int or params["limit"] != 10
                    or params.get("sortDirection") != "asc" or params.get("itemsView") != "full"
                    or ("cursor" in params and not identifier(params["cursor"]))):
                raise BindingError("queue_diagnostic_turn_page_invalid")
        elif method == "thread/queue/list":
            if params != {"threadId": params["threadId"], "limit": 1}:
                raise BindingError("queue_diagnostic_pending_page_invalid")
        else:
            raise BindingError("queue_diagnostic_write_or_unowned_method_forbidden")
        return self._request(method, params)


def turn_facts(turns, receipts):
    known = {row["dispatch_id"]: row for row in receipts}
    if not isinstance(turns, list) or len(turns) > 4 or len(known) != len(receipts):
        raise BindingError("queue_diagnostic_history_shape_invalid")
    result, seen = [], set()
    for turn in turns:
        if not isinstance(turn, dict) or not identifier(turn.get("id")) or turn["id"] in seen or not isinstance(turn.get("items"), list):
            raise BindingError("queue_diagnostic_turn_shape_invalid")
        seen.add(turn["id"])
        users = []
        for item in turn["items"]:
            if not isinstance(item, dict):
                raise BindingError("queue_diagnostic_item_shape_invalid")
            if item.get("type") != "userMessage":
                continue
            client = item.get("clientId")
            content_hash = digest(item.get("content"))
            if client is not None and (not isinstance(client, str) or client not in known):
                raise BindingError("queue_diagnostic_unowned_client")
            bound = client in known if isinstance(client, str) else False
            if bound and content_hash != known[client]["input_sha256"]:
                raise BindingError("queue_diagnostic_input_hash_changed")
            users.append({"client_id": client, "input_sha256": content_hash, "client_id_and_input_bound": bound,
                          "queued_id_from_prior_add": known[client]["queued_id"] if bound else None,
                          "native_item_fields": sorted(item)})
        result.append({"turn_id": turn["id"], "status": turn.get("status"), "users": users,
                       "item_types": [item.get("type") for item in turn["items"]],
                       "native_error_present": turn.get("error") is not None,
                       "native_error_sha256": digest(turn["error"]) if turn.get("error") is not None else None})
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--observed-report", required=True)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    source, output, project = Path(args.observed_report), Path(args.output), Path(args.project).resolve(strict=True)
    if output.exists() or output.is_symlink():
        parser.error("output must be new")
    observed = json.loads(source.read_text())
    sid, receipts = observed.get("native_thread_id"), observed.get("validated_add_receipts", [])
    binary = Path(shutil.which("codex")).resolve(strict=True)
    if (observed.get("fixture_only") is not True or not canonical_id(sid) or len(receipts) != 2
            or not observed.get("owned_thread_archived") or observed.get("binary_sha256_after") != PINNED_BINARY_SHA256
            or file_digest(binary) != PINNED_BINARY_SHA256 or any(row["native_id"] != sid for row in receipts)):
        parser.error("requires the archived owned 0.169.0 fixture and unchanged binary")
    paths = [Path.home()/".codex/config.toml", Path.home()/".codex/hooks.json"]
    def hashes():
        return {str(path): file_digest(path) if path.exists() else None for path in paths}
    shared = observe_shared_daemon(binary)
    report = {"schema_version": 1, "status": "unverified", "scope": "same archived fixture, read-only API after original server exit",
        "fixture_only": True, "observed_report": str(source), "observed_report_sha256": file_digest(source),
        "observed_report_status": observed["status"], "observed_report_cleanup_complete": observed["cleanup_complete"],
        "native_thread_id": sid, "global_settings_sha256_before": hashes(), "shared_daemon_before": shared,
        "binary_sha256_before": file_digest(binary), "provider_submissions": 0, "assistant_responses": 0,
        "new_queue_add_attempts": 0, "thread_start_resume_delete_archive_calls": 0,
        "native_queued_id_reobserved_in_history": False, "native_idempotency_verified": False,
        "generic_executed_input_recovery_verified": False, "consistent_snapshot_cursor_verified": False,
        "logical_task_completion_verified": False,
        "source_sha256": {name: file_digest(Path(__file__).with_name(name)) for name in
            ("codex_queue_receipt_diagnostic.py", "codex_queue_receipt_probe.py", "codex_queue_receipt.py", "codex_hooks_probe.py")}}
    env = {key:value for key,value in os.environ.items() if key not in ("TMUX", "TMUX_PANE", "CODEX_THREAD_ID", "CODEX_TURN_ID")}
    rpc = barrier = None
    try:
        with DenyProvider() as barrier, tempfile.TemporaryFile() as errors:
            try:
                rpc = QueueReadOnlyRPC(binary, env, errors, barrier, project, [sid])
                initialize(rpc)
                metadata = rpc.call("thread/read", {"threadId": sid, "includeTurns": False})["thread"]
                if metadata.get("id") != sid or metadata.get("cwd") != str(Path(observed["temporary_root"])/"project"):
                    raise BindingError("queue_diagnostic_original_thread_binding_changed")
                report["same_original_thread_metadata_bound"] = True
                turns, cursors, cursor = [], set(), None
                for page in range(4):
                    params = {"threadId": sid, "limit": 10, "sortDirection": "asc", "itemsView": "full"}
                    if cursor is not None:
                        params["cursor"] = cursor
                    result = rpc.call("thread/turns/list", params)
                    if not isinstance(result.get("data"), list) or "nextCursor" not in result:
                        raise BindingError("queue_diagnostic_history_page_invalid")
                    turns.extend(result["data"])
                    cursor = result["nextCursor"]
                    if cursor is None:
                        break
                    if not identifier(cursor) or cursor in cursors:
                        raise BindingError("queue_diagnostic_cursor_invalid")
                    cursors.add(cursor)
                else:
                    raise BindingError("queue_diagnostic_page_limit")
                report["turn_history"] = turn_facts(turns, receipts)
                report["history_pages"] = page+1
                pending = rpc.call("thread/queue/list", {"threadId": sid, "limit": 1})
                report["pending_page"] = {"data_count": len(pending["data"]), "explicit_end": pending.get("nextCursor", "missing") is None}
                report["pending_empty_observed"] = pending == {"data": [], "nextCursor": None}
                matches = [item for turn in report["turn_history"] for item in turn["users"] if item["client_id_and_input_bound"]]
                report["client_id_and_original_input_reobserved"] = len(matches)
                if len(matches) == 1 and report["pending_empty_observed"]:
                    report["status"] = "owned_archived_turn_client_id_reobserved_pending_queue_empty"
            except (BindingError, OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
                report["error"] = error_fact(error)
            finally:
                if rpc is not None:
                    rpc.close()
                    report["server"] = {"pid": rpc.process.pid, "returncode": rpc.process.returncode,
                        "stopped": process_stopped(rpc.process.pid), "methods": rpc.methods,
                        "notification_counts": rpc.notification_counts}
                report["local_provider_routes"] = list(barrier.request_routes)
                report["local_inference_or_unknown_requests"] = sum(row["method"] != "GET" or row["route"] not in
                    ("/models", "/v1/models") for row in barrier.request_routes)
                if report["local_inference_or_unknown_requests"]:
                    report["status"] = "unverified"
        report["local_provider_stopped"] = not barrier.thread.is_alive()
    finally:
        report["global_settings_sha256_after"] = hashes()
        report["global_settings_preserved"] = report["global_settings_sha256_before"] == report["global_settings_sha256_after"]
        report["binary_sha256_after"] = file_digest(binary)
        report["binary_preserved"] = report["binary_sha256_before"] == report["binary_sha256_after"]
        report["shared_daemon_after"] = observe_shared_daemon(binary)
        report["shared_daemon_preserved"] = shared == report["shared_daemon_after"]
        report["observed_report_unchanged"] = report["observed_report_sha256"] == file_digest(source)
        report["cleanup_complete"] = (report.get("server", {}).get("stopped", False) and report.get("local_provider_stopped", False)
            and report["global_settings_preserved"] and report["binary_preserved"] and report["shared_daemon_preserved"]
            and report["observed_report_unchanged"])
        if not report["cleanup_complete"]:
            report["status"] = "unverified"
        with output.open("x") as stream:
            json.dump(report, stream, ensure_ascii=False, indent=2)
            stream.write("\n")
    print(json.dumps({key:report.get(key) for key in ("status", "client_id_and_original_input_reobserved", "pending_empty_observed", "cleanup_complete")}))
    return 0 if report["status"] != "unverified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
