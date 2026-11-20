#!/usr/bin/env python3
"""Read one previously owned archived input by native turn/item IDs; never submit."""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

from binding import BindingError
from codex_hooks_probe import DenyProvider, observe_shared_daemon
from codex_item_receipt import SavedInputScope, item_entry, reobserve_saved_input
from codex_queue_receipt import canonical_id, identifier
from codex_queue_receipt_probe import PINNED_BINARY_SHA256, QueueRPC, error_fact, initialize
from probe import file_digest, process_stopped


class ItemReadRPC(QueueRPC):
    def __init__(self, binary, env, errors, barrier, project, scope, expected_cwd):
        self.scope, self.expected_cwd = scope, expected_cwd
        self.metadata_bound, self.observed_item_ids = False, set()
        super().__init__(binary, env, errors, barrier, project, [scope.thread_id])

    def call(self, method, params):
        if method == "initialize":
            return super().call(method, params)
        if not isinstance(params, dict) or params.get("threadId") != self.scope.thread_id:
            raise BindingError("saved_input_rpc_thread_out_of_scope")
        if method == "thread/read":
            if params != {"threadId": self.scope.thread_id, "includeTurns": False} or params.get("includeTurns") is not False:
                raise BindingError("saved_input_rpc_metadata_params_invalid")
            result = self._request(method, params)
            thread = result.get("thread", {})
            self.metadata_bound = thread.get("id") == self.scope.thread_id and thread.get("cwd") == self.expected_cwd
            if not self.metadata_bound:
                raise BindingError("saved_input_rpc_metadata_binding_changed")
            return result
        if not self.metadata_bound:
            raise BindingError("saved_input_rpc_metadata_not_bound")
        if method == "thread/turns/list":
            if (set(params)-{"threadId", "limit", "sortDirection", "itemsView", "cursor"}
                    or type(params.get("limit")) is not int or params["limit"] != 10
                    or params.get("sortDirection") != "asc" or params.get("itemsView") != "summary"
                    or ("cursor" in params and not identifier(params["cursor"]))):
                raise BindingError("saved_input_rpc_turn_params_invalid")
        elif method == "thread/items/list":
            expected = {"threadId": self.scope.thread_id, "turnId": self.scope.turn_id, "limit": 1, "sortDirection": "asc",
                        "deferOutput": {"commandExecution": True, "mcpToolCall": True}}
            if "cursor" in params and identifier(params["cursor"]):
                expected["cursor"] = params["cursor"]
            if (params != expected or type(params.get("limit")) is not int or not isinstance(params.get("deferOutput"),dict)
                    or any(type(value) is not bool for value in params["deferOutput"].values())):
                raise BindingError("saved_input_rpc_item_page_invalid")
        elif method == "thread/items/read":
            if (set(params) != {"threadId", "turnId", "itemIds"} or params["turnId"] != self.scope.turn_id
                    or not isinstance(params["itemIds"], list) or len(params["itemIds"]) != 1
                    or not identifier(params["itemIds"][0]) or params["itemIds"][0] not in self.observed_item_ids):
                raise BindingError("saved_input_rpc_item_id_not_observed")
        else:
            raise BindingError("saved_input_rpc_write_or_queue_forbidden")
        result = self._request(method, params)
        if method == "thread/items/list" and isinstance(result.get("data"), list):
            for entry in result["data"]:
                item = item_entry(entry, self.scope)
                if item.get("type") == "userMessage" and item.get("clientId") == self.scope.client_id:
                    self.observed_item_ids.add(item["id"])
        return result


def turn_status(rpc, scope):
    cursor, cursors, found, turns = None, set(), [], set()
    for page in range(4):
        params = {"threadId": scope.thread_id, "limit": 10, "sortDirection": "asc", "itemsView": "summary"}
        if cursor is not None:
            params["cursor"] = cursor
        result = rpc.call("thread/turns/list", params)
        if not isinstance(result.get("data"), list) or "nextCursor" not in result:
            raise BindingError("saved_input_turn_page_unconfirmed")
        for turn in result["data"]:
            if not isinstance(turn, dict) or not canonical_id(turn.get("id")) or turn["id"] in turns:
                raise BindingError("saved_input_turn_identity_invalid")
            turns.add(turn["id"])
            if len(turns) > 4:
                raise BindingError("saved_input_turn_limit")
            if turn["id"] == scope.turn_id:
                found.append(turn.get("status"))
        cursor = result["nextCursor"]
        if cursor is None:
            if len(found) != 1 or found[0] not in ("interrupted", "failed", "completed"):
                raise BindingError("saved_input_terminal_turn_not_bound")
            return {"native_turn_id": scope.turn_id, "status": found[0], "pages": page+1}
        if not identifier(cursor) or cursor in cursors:
            raise BindingError("saved_input_turn_cursor_invalid")
        cursors.add(cursor)
    raise BindingError("saved_input_turn_page_limit")


def retained_schema(schema):
    queue = {"add": "ThreadQueueAddParams.json", "list": "ThreadQueueListParams.json", "update": "ThreadQueueUpdateParams.json",
             "delete": "ThreadQueueDeleteParams.json", "reorder": "ThreadQueueReorderParams.json", "start": "ThreadQueueStartParams.json"}
    other = ["ThreadItemsListParams.json", "ThreadItemsListResponse.json", "ThreadItemsReadParams.json", "ThreadItemsReadResponse.json",
             "ThreadReadStateUpdateParams.json", "ThreadReadResponse.json", "ConfigReadParams.json", "ConfigBatchWriteParams.json", "ConfigWriteResponse.json"]
    paths = {"ClientRequest.json": schema/"ClientRequest.json"}
    paths.update({name: schema/"v2"/name for name in list(queue.values())+other})
    documents = {name: json.loads(path.read_text()) for name,path in paths.items()}
    routes = []
    for variant in documents["ClientRequest.json"].get("oneOf", []):
        routes.extend(method for method in variant.get("properties", {}).get("method", {}).get("enum", []) if method.startswith("thread/queue/"))
    if set(routes) != {"thread/queue/"+name for name in queue}:
        raise BindingError("saved_schema_queue_routes_changed")
    fields = {name: sorted(documents[path].get("properties", {})) for name,path in queue.items()}
    hold_fields = {name: [field for field in values if re.search(r"auto|pause|defer|condition|notBefore",field,re.I)] for name,values in fields.items()}
    return {"sha256": {name:file_digest(path) for name,path in paths.items()}, "queue_routes": routes,
        "queue_parameter_fields": fields, "possible_hold_field_names": hold_fields,
        "no_hold_control_found_in_retained_queue_schemas": not any(hold_fields.values()),
        "all_native_or_freeform_config_hold_support_absent_claimed": False,
        "read_state_description": documents["ThreadReadResponse.json"]["definitions"]["ThreadReadState"]["description"],
        "read_state_update_fields": sorted(documents["ThreadReadStateUpdateParams.json"]["properties"]),
        "read_state_revision_is_dispatch_guard": False,
        "item_entry_schema": documents["ThreadItemsListResponse.json"]["definitions"]["ThreadItemEntry"],
        "item_list_fields": sorted(documents["ThreadItemsListParams.json"]["properties"]),
        "item_read_fields": sorted(documents["ThreadItemsReadParams.json"]["properties"])}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--observed-report", required=True)
    parser.add_argument("--diagnostic-report", required=True)
    parser.add_argument("--project", required=True)
    parser.add_argument("--schema", required=True)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    source_path, diagnostic_path, output = Path(args.observed_report), Path(args.diagnostic_report), Path(args.output)
    if output.exists() or output.is_symlink():
        parser.error("output must be new")
    source, diagnostic = json.loads(source_path.read_text()), json.loads(diagnostic_path.read_text())
    binary = Path(shutil.which("codex")).resolve(strict=True)
    if (file_digest(binary) != PINNED_BINARY_SHA256 or source.get("binary_sha256_after") != PINNED_BINARY_SHA256
            or diagnostic.get("observed_report_sha256") != file_digest(source_path)
            or not source.get("fixture_only") or not source.get("owned_thread_archived")
            or diagnostic.get("native_thread_id") != source.get("native_thread_id")):
        parser.error("requires unchanged binary and linked archived owned fixture reports")
    candidates = [(turn,user) for turn in diagnostic.get("turn_history", []) for user in turn.get("users", []) if user.get("client_id_and_input_bound")]
    if len(candidates) != 1:
        parser.error("requires one previously bound native input")
    known_turn, known_user = candidates[0]
    receipts = [item for item in source.get("validated_add_receipts", []) if item["dispatch_id"] == known_user["client_id"]]
    if len(receipts) != 1 or receipts[0]["input_sha256"] != known_user["input_sha256"]:
        parser.error("original receipt does not match the recorded input")
    receipt = receipts[0]
    scope = SavedInputScope(receipt["native_id"], known_turn["turn_id"], receipt["dispatch_id"], receipt["input_sha256"],
                            receipt["queued_id"], receipt["attempt_id"], receipt["membership_epoch"])
    schema = retained_schema(Path(args.schema).resolve(strict=True))
    if any(schema["sha256"].get(name) != expected for name,expected in source["schema_sha256"].items() if name.startswith("Config")):
        parser.error("schema anchors changed")
    global_paths = [Path.home()/".codex/config.toml", Path.home()/".codex/hooks.json"]
    def hashes():
        return {str(path): file_digest(path) if path.exists() else None for path in global_paths}
    shared = observe_shared_daemon(binary)
    report = {"schema_version":1,"status":"unverified","fixture_only":True,
        "scope":"same archived interrupted input through saved-item APIs; no queue or execution RPC",
        "source_reports_sha256":{str(source_path):file_digest(source_path),str(diagnostic_path):file_digest(diagnostic_path)},
        "source_statuses_preserved":[source["status"],diagnostic["status"]],"retained_schema":schema,
        "source_sha256":{name:file_digest(Path(__file__).with_name(name)) for name in
            ("codex_item_receipt.py","codex_item_receipt_probe.py","codex_queue_receipt.py","codex_queue_receipt_probe.py","codex_hooks_probe.py")},
        "binary_sha256_before":file_digest(binary),"global_settings_sha256_before":hashes(),"shared_daemon_before":shared,
        "provider_submissions":0,"assistant_responses":0,"queue_registrations":0,"execution_or_state_write_rpc_calls":0,
        "native_queued_id_reobserved":False,"native_attempt_or_epoch_reobserved":False,
        "native_idempotency_verified":False,"consistent_snapshot_cursor_verified":False,"logical_completion_verified":False}
    env = {key:value for key,value in os.environ.items() if key not in ("TMUX","TMUX_PANE","CODEX_THREAD_ID","CODEX_TURN_ID")}
    rpc = None
    try:
        with DenyProvider() as barrier, tempfile.TemporaryFile() as errors:
            try:
                rpc = ItemReadRPC(binary,env,errors,barrier,Path(args.project).resolve(strict=True),scope,
                                  str(Path(source["temporary_root"])/"project"))
                initialize(rpc)
                metadata = rpc.call("thread/read",{"threadId":scope.thread_id,"includeTurns":False})
                read_state = metadata.get("readState")
                report["read_state_revision_present"] = isinstance(read_state,dict) and isinstance(read_state.get("revision"),str)
                report["turn_before"] = turn_status(rpc,scope)
                if report["turn_before"]["status"] != known_turn["status"]:
                    raise BindingError("saved_input_prior_turn_state_changed")
                report["item_reconciliation"] = reobserve_saved_input(rpc.call,scope)
                report["turn_after"] = turn_status(rpc,scope)
                rpc.call("thread/read",{"threadId":scope.thread_id,"includeTurns":False})
                report["turn_status_samples_match"] = report["turn_before"] == report["turn_after"]
                if report["item_reconciliation"]["outcome"] == "archived_input_observed" and report["turn_status_samples_match"]:
                    report["status"] = "owned_saved_input_item_list_and_read_verified"
            except (BindingError,OSError,ValueError,KeyError,subprocess.SubprocessError) as error:
                report["error"] = error_fact(error)
            finally:
                if rpc is not None:
                    rpc.close()
                    report["server"]={"pid":rpc.process.pid,"returncode":rpc.process.returncode,"stopped":process_stopped(rpc.process.pid),
                                      "methods":rpc.methods,"notification_counts":rpc.notification_counts}
                report["local_provider_routes"] = list(barrier.request_routes)
                report["local_inference_or_unknown_requests"] = sum(row["method"]!="GET" or row["route"] not in
                    ("/models","/v1/models") for row in barrier.request_routes)
                if report["local_inference_or_unknown_requests"]:
                    report["status"]="unverified"
        report["local_provider_stopped"] = not barrier.thread.is_alive()
    finally:
        report["global_settings_sha256_after"]=hashes()
        report["global_settings_preserved"]=report["global_settings_sha256_before"]==report["global_settings_sha256_after"]
        report["binary_sha256_after"]=file_digest(binary)
        report["binary_preserved"]=report["binary_sha256_before"]==report["binary_sha256_after"]
        report["shared_daemon_after"]=observe_shared_daemon(binary)
        report["shared_daemon_preserved"]=shared==report["shared_daemon_after"]
        report["source_reports_preserved"]=all(file_digest(Path(name))==expected for name,expected in report["source_reports_sha256"].items())
        report["schema_preserved"]=schema==retained_schema(Path(args.schema))
        report["cleanup_complete"]=(report.get("server",{}).get("stopped",False) and report.get("local_provider_stopped",False)
            and report["global_settings_preserved"] and report["binary_preserved"] and report["shared_daemon_preserved"]
            and report["source_reports_preserved"] and report["schema_preserved"])
        if not report["cleanup_complete"]: report["status"]="unverified"
        with output.open("x") as stream:json.dump(report,stream,ensure_ascii=False,indent=2);stream.write("\n")
    print(json.dumps({key:report.get(key) for key in ("status","turn_status_samples_match","cleanup_complete")},ensure_ascii=False))
    return 0 if report["status"]!="unverified" else 1


if __name__=="__main__":
    raise SystemExit(main())
