#!/usr/bin/env python3
"""Phase 0 synthetic bridge faults: owned HTTP/helper/worker, no provider/model."""
import argparse
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import sys
import tempfile
import time
import uuid

from local_bridge import BridgeCallError, call, start_bridge


def private_json(path, value):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as stream:
        json.dump(value, stream)


def wait(check, reason, seconds=5):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        result = check()
        if result:
            return result
        time.sleep(.03)
    raise ValueError(reason)


def server(directory):
    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            state = json.loads((directory / "server-state.json").read_text())
            if (self.path != "/exa.language_server_pb.LanguageServerService/GetCascadeTrajectory"
                    or request != {"cascadeId": state["conversation_id"]}
                    or self.headers.get("x-codeium-csrf-token") != "synthetic-only"):
                self.send_error(400)
                return
            body = json.dumps({"status": state["status"],
                               "trajectory": {"cascadeId": state["conversation_id"], "steps": []}}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *unused):
            pass

    with HTTPServer(("127.0.0.1", 0), Handler) as service:
        private_json(directory / "ready.json", {"port": service.server_port, "pid": os.getpid()})
        service.serve_forever()


def helper(directory, arguments):
    if arguments == ["agentapi", "send-message", "--help"]:
        print("Usage: agentapi send-message")
        return 0
    config = json.loads((directory / "helper-config.json").read_text())
    if arguments != ["agentapi", "send-message", config["conversation_id"], config["prompt"]]:
        return 2
    fd = os.open(directory / "attempts.jsonl", os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o600)
    with os.fdopen(fd, "w") as stream:
        stream.write(json.dumps({"pid": os.getpid(), "started_ns": time.time_ns()}) + "\n")
    time.sleep(config.get("delay", 0))
    return config.get("exit_code", 0)


def process_start(pid):
    return subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=3).strip()


def main():
    if len(sys.argv) >= 3 and sys.argv[1] == "--server":
        server(Path(sys.argv[2]))
        return 0
    if len(sys.argv) >= 3 and sys.argv[1] == "--helper":
        return helper(Path(sys.argv[2]), sys.argv[3:])
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    report = {"schema_version": 1, "status": "unverified", "scope": "synthetic IPC faults only",
              "model_calls": 0, "provider_submissions": 0, "actual_provider_launched": False,
              "native_acceptance_verified": False, "cases": {}, "workers_stopped": False}
    workers, reaped, acknowledged = [], set(), set()
    forced = []
    service = None
    with tempfile.TemporaryDirectory(prefix="wmux-agy-fault-", dir="/tmp") as temporary:
        directory = Path(temporary)
        script = str(Path(__file__).resolve())
        cid, dispatch_id = str(uuid.uuid4()), str(uuid.uuid4())
        prompt = "WMUX_SYNTHETIC_BRIDGE_FAULT_ONLY"
        state = {"conversation_id": cid, "status": "CASCADE_RUN_STATUS_IDLE"}
        private_json(directory / "server-state.json", state)

        def stop(owner, pid):
            try:
                if call(owner["bridge_socket"], cid, "quit") == {"stopped": True}:
                    acknowledged.add(pid)
            except (OSError, ValueError):
                pass
            def exited():
                result = os.waitpid(pid, os.WNOHANG)
                if result[0] == pid:
                    reaped.add(pid)
                    return True
                return False
            try:
                wait(exited, "fixture_worker_not_stopped", 3)
            except ValueError:
                forced.append(pid)
                os.kill(pid, signal.SIGTERM)
                os.waitpid(pid, 0)
                reaped.add(pid)

        def attempts(case):
            path = case / "attempts.jsonl"
            return [json.loads(line) for line in path.read_text().splitlines()] if path.exists() else []

        def make_worker(case, suffix=""):
            wrapper = case / "agentapi"
            if not wrapper.exists():
                wrapper.write_text("#!" + sys.executable + "\nimport os, sys\nos.execv(" + repr(sys.executable) +
                                   ", [" + repr(sys.executable) + ", " + repr(script) + ", '--helper', " +
                                   repr(str(case)) + ", *sys.argv[1:]])\n")
                wrapper.chmod(0o700)
            owner = {"pid": service.pid, "start": process_start(service.pid), "conversation_id": cid,
                     "bridge_socket": str(case / ("b" + suffix + ".sock")),
                     "allowed_delivery": {"dispatch_id": dispatch_id, "prompt": prompt,
                                          "required_native_state": "CASCADE_RUN_STATUS_IDLE"}}
            pid = start_bridge(owner, endpoint, port, "synthetic-only", str(wrapper))
            workers.append((owner, pid))
            wait(lambda: Path(owner["bridge_socket"]).is_socket(), "fixture_bridge_not_ready")
            if Path(owner["bridge_socket"]).stat().st_mode & 0o777 != 0o600:
                raise ValueError("fixture_socket_not_private")
            return owner, pid

        def send(owner):
            try:
                return call(owner["bridge_socket"], cid, "send", dispatch_id=dispatch_id, prompt=prompt)
            except BridgeCallError as error:
                return error.response

        def blocked_repeat(owner, expected):
            result = send(owner)
            if (result.get("error") != "bridge_dispatch_already_attempted_no_retry"
                    or result.get("delivery") != expected or result.get("attempted") is not False):
                raise ValueError("fixture_duplicate_not_blocked")
            return True

        try:
            service = subprocess.Popen([sys.executable, "-B", script, "--server", str(directory)],
                                       stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            ready = wait(lambda: json.loads((directory / "ready.json").read_text()) if (directory / "ready.json").exists() else None,
                         "fixture_http_server_not_ready")
            port = ready["port"]
            endpoint = "http://127.0.0.1:" + str(port)
            for index, name in enumerate(("exit_zero_without_ack", "exit_two_after_start", "timeout_after_start",
                                          "state_changed_before_start", "helper_missing_before_start", "lost_socket_reply",
                                          "worker_restart_resets_memory_barrier", "owner_exited_before_start")):
                case = directory / ("c" + str(index))
                case.mkdir(mode=0o700)
                private_json(case / "helper-config.json", {"conversation_id": cid, "prompt": prompt,
                             "exit_code": 2 if name == "exit_two_after_start" else 0,
                             "delay": 30 if name == "timeout_after_start" else 0})
                state["status"] = "CASCADE_RUN_STATUS_IDLE"
                private_json(directory / "server-state.json", state)
                owner, pid = make_worker(case)
                if name == "state_changed_before_start":
                    state["status"] = "CASCADE_RUN_STATUS_RUNNING"
                    private_json(directory / "server-state.json", state)
                elif name == "helper_missing_before_start":
                    (case / "agentapi").unlink()
                elif name == "owner_exited_before_start":
                    service.terminate()
                    service.wait(timeout=3)
                if name == "lost_socket_reply":
                    payload = {"op": "send", "conversation_id": cid, "dispatch_id": dispatch_id, "prompt": prompt}
                    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as client:
                        client.connect(owner["bridge_socket"])
                        client.sendall((json.dumps(payload) + "\n").encode())
                        client.shutdown(socket.SHUT_RDWR)
                    wait(lambda: attempts(case), "fixture_lost_reply_helper_not_started")
                    result = {"delivery": "unknown", "attempted": True, "reply_observed": False}
                else:
                    result = send(owner)
                not_sent = name in ("state_changed_before_start", "helper_missing_before_start", "owner_exited_before_start")
                expected = "not_sent" if not_sent else "unknown"
                if result.get("delivery") != expected or result.get("attempted") is not (not not_sent):
                    raise ValueError("fixture_delivery_boundary_invalid_" + name)
                if name == "timeout_after_start":
                    if result.get("error") != "TimeoutExpired":
                        raise ValueError("fixture_timeout_not_observed")
                    helper_pid = attempts(case)[0]["pid"]
                    if subprocess.run(["ps", "-p", str(helper_pid), "-o", "pid="], capture_output=True, timeout=3).returncode == 0:
                        raise ValueError("fixture_timed_out_helper_survived")
                details = {"delivery": expected, "attempted": not not_sent, "reply": result}
                if name == "owner_exited_before_start":
                    repeated = send(owner)
                    if repeated.get("delivery") != "not_sent" or repeated.get("attempted") is not False:
                        raise ValueError("fixture_dead_owner_retry_started_helper")
                    details.update(repeat_did_not_start_helper=True, repeat_block_reason="owner_check")
                else:
                    details["same_worker_repeat_blocked"] = blocked_repeat(owner, expected)
                if name != "owner_exited_before_start":
                    snapshot = call(owner["bridge_socket"], cid, "snapshot")
                    details["snapshot_still_available"] = snapshot["trajectory"]["trajectory"]["cascadeId"] == cid
                if name == "worker_restart_resets_memory_barrier":
                    stop(owner, pid)
                    replacement, replacement_pid = make_worker(case, "2")
                    again = send(replacement)
                    if again.get("delivery") != "unknown" or again.get("attempted") is not True or len(attempts(case)) != 2:
                        raise ValueError("fixture_restart_limit_not_observed")
                    details.update(restart_barrier="not_durable", synthetic_same_dispatch_replayed_after_restart=True,
                                   product_requires_persistent_dispatching_and_paused_recovery=True)
                    stop(replacement, replacement_pid)
                else:
                    stop(owner, pid)
                details["synthetic_helper_attempts"] = len(attempts(case))
                if details["synthetic_helper_attempts"] != (0 if not_sent else 2 if name == "worker_restart_resets_memory_barrier" else 1):
                    raise ValueError("fixture_helper_attempt_count_invalid")
                report["cases"][name] = details
                print("[bridge-fault] " + name + " verified", file=sys.stderr, flush=True)
            report["status"] = "synthetic_bridge_faults_verified"
        except (OSError, ValueError, subprocess.SubprocessError) as error:
            report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
        finally:
            for owner, pid in workers:
                if pid not in reaped:
                    stop(owner, pid)
            report["workers_stopped"] = len(reaped) == len(workers)
            report["quit_acknowledged_count"] = len(acknowledged)
            report["worker_count"] = len(workers)
            report["forced_worker_termination_count"] = len(forced)
            if service is not None:
                if service.poll() is None:
                    service.terminate()
                service.wait(timeout=3)
            report["owned_server_stopped"] = service is not None and service.poll() is not None
    report["worker_shutdown_verified"] = (report["workers_stopped"] and report.get("worker_count", 0) > 0
                                          and report["quit_acknowledged_count"] == report["worker_count"]
                                          and report["forced_worker_termination_count"] == 0)
    if report["status"] == "synthetic_bridge_faults_verified" and not report["worker_shutdown_verified"]:
        report.update(status="fixture_cleanup_unverified", reason="worker_quit_or_cleanup_failed")
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if report["status"] == "synthetic_bridge_faults_verified" and report["worker_shutdown_verified"] and report["owned_server_stopped"] else 1


if __name__ == "__main__":
    sys.exit(main())
