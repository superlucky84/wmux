#!/usr/bin/env python3
"""Phase 0: own pending queue IDs/listing across private app-server process exit."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import uuid

from binding import BindingError
from codex_hooks_probe import DenyProvider, OwnedRPC, observe_shared_daemon
from codex_queue_receipt import QueueAttempt, add_receipt, canonical_id, digest, identifier, pending_receipts
from probe import file_digest, process_stopped


PINNED_BINARY_SHA256 = "739cda86e15d30a6e2b40cf8dcbbfb988aaf48b305b27065573bb8e9fd41d002"


class QueueRPC(OwnedRPC):
    def __init__(self, binary, env, errors, barrier, project, allowed_threads=()):
        self.project = Path(project).resolve(strict=True)
        self.barrier, self.guarded_threads = barrier, set()
        self.threads = set(allowed_threads)
        self.attempts, self.attempted_adds, self.deletions = {}, set(), set()
        self.start_attempted = False
        command = [str(binary), "-c", 'features.hooks=false',
            "-c", 'model_provider="wmux_phase0_no_model"', "-c", 'model="wmux-fixture-no-model"',
            "-c", 'model_providers.wmux_phase0_no_model={name="wmux denied queue fixture", base_url='+json.dumps(barrier.url)+
            ', wire_api="responses", requires_openai_auth=false, request_max_retries=0, stream_max_retries=0, supports_websockets=false}',
            "app-server", "--stdio"]
        self.process = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=errors,
                                        cwd=self.project, env=env)
        self.buffer, self.sequence, self.methods = b"", 0, []
        self.notification_counts, self.hook_completions = {}, []

    @property
    def start_params(self):
        return {"cwd": str(self.project), "ephemeral": False,
                "modelProvider": "wmux_phase0_no_model", "model": "wmux-fixture-no-model",
                "config": {"features": {"hooks": False}}}

    def call(self, method, params):
        if method == "initialize":
            if self.sequence or params != {"clientInfo": {"name": "wmux_phase0_queue_receipt", "version": "0.0.0"},
                                           "capabilities": {"experimentalApi": True}}:
                raise BindingError("queue_initialize_scope_invalid")
        elif method == "thread/start":
            if self.start_attempted or self.threads or params != self.start_params:
                raise BindingError("queue_new_thread_scope_invalid")
            self.start_attempted = True
        elif method in ("thread/queue/add", "thread/queue/list", "thread/queue/delete", "thread/resume", "thread/archive"):
            if (not isinstance(params, dict) or not canonical_id(params.get("threadId"))
                    or params["threadId"] not in self.threads):
                raise BindingError("queue_thread_out_of_scope")
            if method == "thread/queue/add":
                attempt = self.attempts.get(params.get("clientUserMessageId")) if canonical_id(params.get("clientUserMessageId")) else None
                if attempt is None or params != attempt.params or attempt.dispatch_id in self.attempted_adds:
                    raise BindingError("queue_add_not_owned_or_already_attempted")
                self.attempted_adds.add(attempt.dispatch_id)  # Before writing; no retry after a lost reply.
            elif method == "thread/queue/list":
                if (set(params) - {"threadId", "limit", "cursor"} or type(params.get("limit")) is not int or params["limit"] != 1
                        or ("cursor" in params and not identifier(params["cursor"]))):
                    raise BindingError("queue_list_params_invalid")
            elif method == "thread/queue/delete":
                if (set(params) != {"threadId", "queuedSubmissionId"} or not identifier(params["queuedSubmissionId"])
                        or params["queuedSubmissionId"] not in self.deletions):
                    raise BindingError("queue_delete_not_observed_owned_id")
            elif method == "thread/resume":
                expected = dict(self.start_params, threadId=params["threadId"], excludeTurns=True)
                expected.pop("ephemeral")
                if params != expected:
                    raise BindingError("queue_resume_params_invalid")
            elif params != {"threadId": params["threadId"]}:
                raise BindingError("queue_archive_params_invalid")
        else:
            raise BindingError("queue_probe_rpc_forbidden")
        return self._request(method, params)


def initialize(rpc):
    rpc.call("initialize", {"clientInfo": {"name": "wmux_phase0_queue_receipt", "version": "0.0.0"},
                            "capabilities": {"experimentalApi": True}})
    rpc.process.stdin.write(b'{"method":"initialized"}\n')
    rpc.process.stdin.flush()


def verify_thread(result, project, expected_id=None):
    thread = result.get("thread", {})
    sid = thread.get("id")
    if (not canonical_id(sid) or (expected_id is not None and sid != expected_id)
            or result.get("modelProvider") != "wmux_phase0_no_model" or result.get("model") != "wmux-fixture-no-model"
            or result.get("cwd") != str(project)):
        raise BindingError("queue_private_thread_binding_unverified")
    return sid


def error_fact(error):
    native = getattr(error, "rpc_error", {})
    return {"type": type(error).__name__, "reason": str(error) if isinstance(error, BindingError) else "probe_operation_failed",
            "rpc_code": native.get("code"), "native_error_sha256": digest(native) if native else None}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--schema", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--allow-owned-queue", action="store_true")
    args = parser.parse_args()
    output, parent = Path(args.output), Path(args.project).resolve(strict=True)
    if not args.allow_owned_queue or output.exists() or output.is_symlink():
        parser.error("explicit --allow-owned-queue and a new output file are required")
    binary = Path(shutil.which("codex")).resolve(strict=True)
    if file_digest(binary) != PINNED_BINARY_SHA256:
        parser.error("binary differs from the retained 0.169.0 schema baseline")
    schema = Path(args.schema).resolve(strict=True)
    names = ("ThreadQueueAddParams.json", "ThreadQueueAddResponse.json", "ThreadQueueListParams.json", "ThreadQueueListResponse.json",
             "ThreadQueueDeleteParams.json", "ThreadQueueDeleteResponse.json", "ConfigReadParams.json", "ConfigBatchWriteParams.json", "ConfigWriteResponse.json")
    schema_files = {name: schema / "v2" / name for name in names}
    schema_hashes = {name: file_digest(path) for name, path in schema_files.items()}
    diagnostic = json.loads((Path(__file__).resolve().parents[2]/"docs/evidence/phase0/codex-persisted-hooks-preflight-diagnostic-current.json").read_text())
    if any(schema_hashes[name] != value for name, value in diagnostic["schema_sha256"].items()):
        parser.error("cached config schema anchors differ from the recorded baseline")
    schema_projection = {}
    for name in names[:6]:
        value = json.loads(schema_files[name].read_text())
        schema_projection[name] = {"required": value.get("required", []), "properties": value.get("properties", {}),
                                   "queued_submission": value.get("definitions", {}).get("QueuedSubmission")}
    paths = [Path.home()/".codex/config.toml", Path.home()/".codex/hooks.json"]
    def global_hashes():
        return {str(path): file_digest(path) if path.exists() else None for path in paths}
    shared_before = observe_shared_daemon(binary)
    report = {"schema_version": 1, "provider": "codex", "status": "unverified", "fixture_only": True,
        "scope": "private headless unstarted queue; no queue/start, turn, model or live user TUI",
        "private_cli_version_baseline": "codex-cli 0.169.0", "binary_sha256_before": file_digest(binary),
        "schema_sha256": schema_hashes, "retained_schema_projection": schema_projection,
        "schema_provenance": "retained cache; config anchors match prior diagnostic; binary hash matches prior 0.169.0",
        "shared_daemon_before": shared_before, "global_settings_sha256_before": global_hashes(),
        "source_sha256": {name: file_digest(Path(__file__).with_name(name)) for name in
            ("codex_queue_receipt.py", "codex_queue_receipt_probe.py", "codex_hooks_probe.py", "binding.py", "probe.py")},
        "provider_submissions": 0, "assistant_responses": 0, "native_queue_add_attempts": 0,
        "native_queue_add_responses_validated": 0, "turn_start_rpc_calls": 0, "queue_start_rpc_calls": 0,
        "native_idempotency_verified": False, "logical_task_completion_verified": False,
        "executed_input_receipt_recovery_verified": False, "live_user_tui_integration_verified": False,
        "consistent_snapshot_cursor_verified": False, "process_crash_or_power_loss_verified": False,
        "home_or_codex_home_changed": False, "credentials_read_directly": False,
        "global_settings_changed_intentionally": False, "cases": {}, "servers": [], "cleanup_errors": []}
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE", "CODEX_THREAD_ID", "CODEX_TURN_ID")}
    rpcs, attempts, receipts, sid, barrier = [], [], [], None, None
    root = None
    def passed(name, **values):
        report["cases"][name] = dict(passed=True, **values)
        print("[codex-queue] "+name, file=sys.stderr, flush=True)
    def stop(rpc):
        rpc.close()
        report["servers"].append({"pid": rpc.process.pid, "returncode": rpc.process.returncode,
            "stopped": process_stopped(rpc.process.pid), "methods": list(rpc.methods),
            "notification_counts": dict(rpc.notification_counts)})
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-queue-receipt-", dir=parent) as temporary:
            root = Path(temporary)
            project = root/"project"
            project.mkdir(mode=0o700)
            report["temporary_root"] = str(root)
            with DenyProvider() as barrier, tempfile.TemporaryFile() as errors:
                try:
                    rpc = QueueRPC(binary, env, errors, barrier, project)
                    rpcs.append(rpc)
                    initialize(rpc)
                    started = rpc.call("thread/start", rpc.start_params)
                    sid = verify_thread(started, project)
                    report["native_thread_id"] = sid
                    passed("owned_thread_provider_and_cwd_bound")
                    empty = rpc.call("thread/queue/list", {"threadId": sid, "limit": 1})
                    if empty != {"data": [], "nextCursor": None}:
                        raise BindingError("queue_initial_list_not_explicitly_empty")
                    passed("new_owned_queue_empty")
                    for index in range(2):
                        attempt = QueueAttempt(sid, str(uuid.uuid4()), str(uuid.uuid4()), 1,
                                               "WMUX_PENDING_QUEUE_ONLY_"+str(index)+"\n한글 원문·탭\t유지")
                        attempts.append(attempt)
                        rpc.attempts[attempt.dispatch_id] = attempt
                        report["native_queue_add_attempts"] += 1
                        receipt = add_receipt(rpc.call("thread/queue/add", attempt.params), attempt)
                        receipts.append(receipt)
                        rpc.deletions.add(receipt["queued_id"])
                        report["native_queue_add_responses_validated"] += 1
                    report["validated_add_receipts"] = receipts
                    known_ids = {receipt["dispatch_id"]: receipt["queued_id"] for receipt in receipts}
                    if len(set(known_ids.values())) != 2:
                        raise BindingError("queue_native_ids_not_distinct")
                    passed("two_native_queued_ids_and_exact_inputs_metadata_bound")
                    live = pending_receipts(rpc.call, sid, attempts, known_ids)
                    report["live_lookup"] = live
                    if live["outcome"] != "matched_pending":
                        raise BindingError("queue_live_receipts_unconfirmed")
                    passed("live_all_pages_match_known_receipts", pages=live["pages"])
                    stop(rpc)
                    passed("first_private_server_exited")
                    rpc = QueueRPC(binary, env, errors, barrier, project, [sid])
                    rpc.deletions.update(known_ids.values())
                    rpcs.append(rpc)
                    initialize(rpc)
                    try:
                        restored = pending_receipts(rpc.call, sid, attempts, known_ids)
                    except BindingError as error:
                        if not getattr(error, "rpc_error", None):
                            raise
                        report["reopen_lookup_before_resume_error"] = error_fact(error)
                        params = dict(rpc.start_params, threadId=sid, excludeTurns=True)
                        params.pop("ephemeral")
                        verify_thread(rpc.call("thread/resume", params), project, sid)
                        passed("same_owned_thread_resumed_without_input")
                        restored = pending_receipts(rpc.call, sid, attempts, known_ids)
                    report["restart_lookup"] = restored
                    if restored["outcome"] == "matched_pending":
                        passed("new_server_pending_receipts_match_without_add_replay", pages=restored["pages"])
                        report["status"] = "native_pending_queue_and_restart_lookup_verified"
                    else:
                        report["status"] = "native_pending_queue_verified_restart_unconfirmed"
                except (BindingError, OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
                    report["error"] = error_fact(error)
                    if report.get("live_lookup", {}).get("outcome") == "matched_pending":
                        report["status"] = "native_pending_queue_verified_restart_unconfirmed"
                finally:
                    live_rpcs = [client for client in rpcs if client.process.poll() is None]
                    if live_rpcs and sid:
                        client = live_rpcs[-1]
                        for receipt in receipts:
                            client.deletions.add(receipt["queued_id"])
                            try:
                                result = client.call("thread/queue/delete", {"threadId": sid, "queuedSubmissionId": receipt["queued_id"]})
                                if result != {"deleted": True}:
                                    raise BindingError("owned_queue_delete_not_confirmed")
                                passed("owned_queue_deleted_"+str(len(report.get("deleted_ids", []))))
                                report.setdefault("deleted_ids", []).append(receipt["queued_id"])
                            except (BindingError, OSError, ValueError) as error:
                                report["cleanup_errors"].append(error_fact(error))
                        try:
                            client.call("thread/archive", {"threadId": sid})
                            report["owned_thread_archived"] = True
                        except (BindingError, OSError, ValueError) as error:
                            report["owned_thread_archived"] = False
                            report["cleanup_errors"].append(error_fact(error))
                    for client in rpcs:
                        if client.process.poll() is None or not client.process.stdout.closed:
                            try:
                                stop(client)
                            except (OSError, subprocess.SubprocessError) as error:
                                report["cleanup_errors"].append(error_fact(error))
                    report["local_provider_routes"] = list(barrier.request_routes)
                    report["local_inference_or_unknown_requests"] = sum(row["method"] != "GET" or row["route"] not in
                        ("/models", "/v1/models") for row in barrier.request_routes)
                    if report["local_inference_or_unknown_requests"]:
                        report["status"] = "unverified"
                        report["error"] = {"reason": "unexpected_local_inference_or_unknown_request"}
            report["local_provider_stopped"] = not barrier.thread.is_alive()
    except (BindingError, OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
        report["status"] = "unverified"
        report["error"] = error_fact(error)
    finally:
        report["temporary_directory_removed"] = root is not None and not root.exists()
        report["global_settings_sha256_after"] = global_hashes()
        report["global_settings_preserved"] = report["global_settings_sha256_before"] == report["global_settings_sha256_after"]
        report["binary_sha256_after"] = file_digest(binary)
        report["binary_preserved"] = report["binary_sha256_before"] == report["binary_sha256_after"]
        report["schema_preserved"] = schema_hashes == {name: file_digest(path) for name, path in schema_files.items()}
        try:
            report["shared_daemon_after"] = observe_shared_daemon(binary)
            report["shared_daemon_preserved"] = shared_before == report["shared_daemon_after"]
        except (BindingError, OSError, ValueError, subprocess.SubprocessError) as error:
            report["shared_daemon_preserved"] = False
            report["cleanup_errors"].append(error_fact(error))
        report["cleanup_complete"] = (all(server["stopped"] for server in report["servers"])
            and bool(report["servers"]) and report["temporary_directory_removed"]
            and report["global_settings_preserved"] and report["binary_preserved"] and report["schema_preserved"]
            and report["shared_daemon_preserved"] and report.get("local_provider_stopped", False)
            and not report["cleanup_errors"])
        if not report["cleanup_complete"]:
            report["execution_status_before_cleanup"] = report["status"]
            report["status"] = "unverified"
        report["audit_completed"] = True
        with output.open("x") as stream:
            json.dump(report, stream, ensure_ascii=False, indent=2)
            stream.write("\n")
    print(json.dumps({"status": report["status"], "cases": len(report["cases"]),
                      "native_queue_add_attempts": report["native_queue_add_attempts"], "output": str(output)}, ensure_ascii=False))
    return 0 if report["status"] != "unverified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
