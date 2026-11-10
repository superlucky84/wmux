#!/usr/bin/env python3
"""Phase 0: actual command-child collector against owned synthetic HTTP/IPC."""
import argparse
from contextlib import redirect_stdout
import hashlib
from http.server import BaseHTTPRequestHandler, HTTPServer
import io
import json
import os
from pathlib import Path
import platform
import signal
import subprocess
import sys
import tempfile
import threading
import uuid

from bridge_fault_probe import private_json, process_start, wait
from hook_probe import collect
from local_bridge import call, matches_owned_socket


def collector(directory):
    """Keep the collector alive to reap only the worker it forked itself."""
    owner = json.loads((directory / "owner.json").read_text())
    output = directory / "events.jsonl"
    result = {"collector_rejected": False, "worker_started": False, "worker_reaped": False,
              "registration_count": 0, "socket_removed": False, "forced_cleanup": False}
    worker = None
    reaped = False
    try:
        with redirect_stdout(io.StringIO()):
            collect(argparse.Namespace(state=str(directory / "owner.json"), event="CommandChild",
                                       project=str(directory), output=str(output), command_child=True))
        rows = [json.loads(line) for line in output.read_text().splitlines()] if output.exists() else []
        result["registration_count"] = len(rows)
        if len(rows) != 1:
            raise ValueError("fixture_registration_not_unique")
        row = rows[0]
        worker = row.get("bridge_pid")
        result["worker_started"] = type(worker) is int and worker > 1
        identity = row.get("bridge_socket_identity")
        result["ready_pid_cid_socket_bound"] = (
            result["worker_started"] and row.get("bridge_ready_verified") is True
            and row.get("conversation_id") == owner["conversation_id"]
            and matches_owned_socket(owner["bridge_socket"], identity))
        result["environment_conversation_matches"] = row.get("environment_conversation_matches")
        result["rpc_trajectory_bound"] = row.get("rpc_trajectory_bound") is True
        snapshot = call(owner["bridge_socket"], owner["conversation_id"], "snapshot")
        result["snapshot_bound"] = snapshot["trajectory"]["trajectory"]["cascadeId"] == owner["conversation_id"]
    except ValueError as error:
        result.update(collector_rejected=True, reason=str(error))
    except (OSError, subprocess.SubprocessError, KeyError, TypeError) as error:
        result.update(collector_rejected=True, reason=type(error).__name__)
    finally:
        if type(worker) is int and worker > 1:
            try:
                result["quit_acknowledged"] = call(owner["bridge_socket"], owner["conversation_id"], "quit") == {"stopped": True}

                def exited():
                    nonlocal reaped
                    reaped = os.waitpid(worker, os.WNOHANG)[0] == worker
                    return reaped

                wait(exited, "fixture_worker_not_reaped", 3)
            except (OSError, ValueError):
                result["forced_cleanup"] = True
                if not reaped:
                    # This worker is our direct child; never signal a PID from another process.
                    waited, unused = os.waitpid(worker, os.WNOHANG)
                    if waited == 0:
                        os.kill(worker, signal.SIGTERM)
                        os.waitpid(worker, 0)
                    reaped = True
            result["worker_reaped"] = reaped
        result["socket_removed"] = not os.path.lexists(owner["bridge_socket"])
        result["no_helper_send"] = not (directory / "helper-send-attempted").exists()
    print(json.dumps(result))
    return 0


def main():
    if len(sys.argv) == 3 and sys.argv[1] == "--collector":
        return collector(Path(sys.argv[2]))
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    report = {"schema_version": 1, "status": "unverified", "model_calls": 0, "provider_submissions": 0,
              "scope": "actual collector subprocess with synthetic owner/HTTP/helper/IPC only",
              "actual_provider_launched": False, "native_hook_or_product_join_verified": False,
              "environment": {"python": platform.python_version(), "system": platform.system(), "machine": platform.machine()},
              "cases": {}}
    active = {"kind": "normal", "cid": str(uuid.uuid4()), "requests": 0, "valid_requests": True}

    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            active["requests"] += 1
            request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            valid = (self.path == "/exa.language_server_pb.LanguageServerService/GetCascadeTrajectory"
                     and request == {"cascadeId": active["cid"]}
                     and self.headers.get("x-codeium-csrf-token") == "synthetic-only")
            active["valid_requests"] = active["valid_requests"] and valid
            kind = active["kind"]
            status = 401 if kind == "rpc_unauthorized" else 200 if valid else 400
            response = {"status": "CASCADE_RUN_STATUS_IDLE", "trajectory": {"cascadeId": active["cid"], "steps": []}}
            if kind == "rpc_cid_mismatch":
                response["trajectory"]["cascadeId"] = str(uuid.uuid4())
            elif kind == "rpc_missing_trajectory":
                response.pop("trajectory")
            elif kind == "rpc_steps_not_list":
                response["trajectory"]["steps"] = {}
            body = (b"{" if kind == "rpc_invalid_json" else b" " * ((2 << 20) + 1)
                    if kind == "rpc_oversized" else json.dumps(response).encode())
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *unused):
            pass

    service = None
    thread = None
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-bind-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            service = HTTPServer(("127.0.0.1", 0), Handler)
            thread = threading.Thread(target=service.serve_forever, daemon=True)
            thread.start()
            cases = ("normal", "environment_cid_mismatch", "environment_cid_missing", "rpc_cid_mismatch",
                     "rpc_missing_trajectory", "rpc_steps_not_list", "rpc_invalid_json", "rpc_oversized", "rpc_unauthorized")
            for kind in cases:
                directory = root / kind
                directory.mkdir(mode=0o700)
                active.update(kind=kind, requests=0, valid_requests=True)
                helper = directory / "agentapi"
                helper.write_text("#!" + sys.executable + "\nimport pathlib,sys\n"
                                  "if sys.argv[1:] == ['agentapi', 'send-message', '--help']:\n"
                                  "    print('Usage: agentapi send-message')\n"
                                  "else:\n    pathlib.Path(" + repr(str(directory / "helper-send-attempted")) + ").touch()\n"
                                  "    sys.exit(2)\n")
                helper.chmod(0o700)
                owner = {"pid": os.getpid(), "start": process_start(os.getpid()), "conversation_id": active["cid"],
                         "bridge_socket": str(directory / "b.sock"),
                         "allowed_delivery": {"dispatch_id": str(uuid.uuid4()), "prompt": "SYNTHETIC_BINDING_ONLY"}}
                private_json(directory / "owner.json", owner)
                env = {key: value for key, value in os.environ.items() if not key.startswith("ANTIGRAVITY_")}
                env.update(ANTIGRAVITY_LS_ADDRESS="127.0.0.1:" + str(service.server_port),
                           ANTIGRAVITY_CSRF_TOKEN="synthetic-only", ANTIGRAVITY_AGENTAPI_EXE=str(helper))
                if kind != "environment_cid_missing":
                    env["ANTIGRAVITY_CONVERSATION_ID"] = str(uuid.uuid4()) if kind == "environment_cid_mismatch" else active["cid"]
                process = subprocess.run([sys.executable, "-B", str(Path(__file__).resolve()), "--collector", str(directory)],
                                         cwd=directory, env=env, capture_output=True, text=True, timeout=15)
                if process.returncode != 0:
                    raise ValueError("fixture_collector_process_failed")
                details = json.loads(process.stdout)
                details.update(rpc_requests=active["requests"], requests_scoped=active["valid_requests"])
                if kind == "normal":
                    passed = (not details["collector_rejected"] and details["ready_pid_cid_socket_bound"]
                              and details["rpc_trajectory_bound"] and details["environment_conversation_matches"]
                              and details["snapshot_bound"] and details["quit_acknowledged"] and details["worker_reaped"]
                              and details["registration_count"] == 1 and active["requests"] == 2)
                else:
                    expected = ("bridge_environment_conversation_mismatch" if kind.startswith("environment_")
                                else "bridge_requires_owned_authenticated_local_rpc")
                    details["expected_reason"] = expected
                    passed = (details["collector_rejected"] and details.get("reason") == expected
                              and not details["worker_started"] and details["registration_count"] == 0
                              and active["requests"] == (0 if kind.startswith("environment_") else 1))
                details["passed"] = (passed and details["socket_removed"] and details["no_helper_send"]
                                     and not details["forced_cleanup"] and active["valid_requests"])
                report["cases"][kind] = details
        report["temporary_directory_removed"] = not root.exists()
    except (OSError, ValueError, subprocess.SubprocessError, KeyError, TypeError) as error:
        report["error"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    finally:
        if service is not None:
            service.shutdown()
            service.server_close()
        if thread is not None:
            thread.join(timeout=3)
        report["owned_http_server_stopped"] = thread is None or not thread.is_alive()
    report["case_count"] = len(report["cases"])
    if (report["case_count"] == 9 and "error" not in report and report.get("temporary_directory_removed")
            and report["owned_http_server_stopped"] and all(case["passed"] for case in report["cases"].values())):
        report["status"] = "hook_command_child_binding_verified"
    report["source_sha256"] = {name: hashlib.sha256(Path(__file__).with_name(name).read_bytes()).hexdigest()
                               for name in ("hook_probe.py", "hook_binding_probe.py", "local_bridge.py")}
    Path(args.output).write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps({key: value for key, value in report.items() if key not in ("cases", "source_sha256")}, indent=2))
    return 0 if report["status"].endswith("_verified") else 1


if __name__ == "__main__":
    sys.exit(main())
