#!/usr/bin/env python3
"""Phase 0: real owned bridge startup/cleanup faults; no native CLI or model."""
import argparse
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import sys
import tempfile
import time
from unittest.mock import patch
import uuid

from bridge_fault_probe import private_json, process_start, wait
from local_bridge import (BridgeBootstrapError, call, matches_owned_socket, socket_identity,
                          start_bridge, unlink_owned_socket)


def wrong_ready(owner, endpoint, port, csrf, agentapi, prefix, ready_fd):
    path = Path(owner["bridge_socket"])
    identity = None
    try:
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as server:
            server.bind(str(path))
            path.chmod(0o600)
            server.listen(1)
            identity = socket_identity(path)
            packet = {"ready": True, "pid": os.getpid(), "conversation_id": str(uuid.uuid4()), "socket_identity": list(identity)}
            os.write(ready_fd, (json.dumps(packet) + "\n").encode())
            time.sleep(5)
    finally:
        os.close(ready_fd)
        unlink_owned_socket(path, identity)


def never_ready(*unused):
    time.sleep(5)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    report = {"schema_version": 1, "status": "unverified", "model_calls": 0, "provider_submissions": 0,
              "scope": "owned synthetic HTTP/helper/bridge startup only", "actual_provider_launched": False,
              "product_join_or_durable_recovery_verified": False, "cases": {}}
    workers, reaped, failed_reaped = {}, set(), set()
    service = None
    temporary_path = None
    with tempfile.TemporaryDirectory(prefix="wmux-boot-", dir="/tmp") as temporary:
        root = Path(temporary)
        temporary_path = root
        script = str(Path(__file__).with_name("bridge_fault_probe.py").resolve())
        cid, dispatch = str(uuid.uuid4()), str(uuid.uuid4())
        private_json(root / "server-state.json", {"conversation_id": cid, "status": "CASCADE_RUN_STATUS_IDLE"})

        def setup(name):
            directory = root / name
            directory.mkdir(mode=0o700)
            private_json(directory / "helper-config.json", {"conversation_id": cid, "prompt": "OWNED_BOOTSTRAP_ONLY"})
            helper = directory / "agentapi"
            helper.write_text("#!" + sys.executable + "\nimport os,sys\nos.execv(" + repr(sys.executable) + ", [" +
                              repr(sys.executable) + ", " + repr(script) + ", '--helper', " + repr(str(directory)) + ", *sys.argv[1:]])\n")
            helper.chmod(0o700)
            owner = {"pid": service.pid, "start": process_start(service.pid), "conversation_id": cid,
                     "bridge_socket": str(directory / "b.sock"),
                     "allowed_delivery": {"dispatch_id": dispatch, "prompt": "OWNED_BOOTSTRAP_ONLY"}}
            return owner, str(helper)

        def start(owner, helper, **kwargs):
            registration = {}
            pid = start_bridge(owner, endpoint, port, "synthetic-only", helper, ready_record=registration, **kwargs)
            workers[pid] = (owner, registration)
            if (registration.get("ready") is not True or registration.get("pid") != pid
                    or registration.get("conversation_id") != cid
                    or not matches_owned_socket(owner["bridge_socket"], registration.get("socket_identity"))):
                raise ValueError("fixture_readiness_not_bound")
            return pid, registration

        def stop(pid, terminate=False):
            owner, registration = workers[pid]
            if terminate:
                os.kill(pid, signal.SIGTERM)
            elif call(owner["bridge_socket"], cid, "quit") != {"stopped": True}:
                raise ValueError("fixture_quit_not_acknowledged")
            def exited():
                if os.waitpid(pid, os.WNOHANG)[0] == pid:
                    reaped.add(pid)
                    return True
                return False
            wait(exited, "fixture_bridge_not_reaped", 3)

        def reject(owner, helper, expected, **kwargs):
            try:
                start(owner, helper, **kwargs)
            except ValueError as error:
                if str(error) != expected:
                    raise ValueError("fixture_unexpected_rejection_" + str(error))
                return {"passed": True, "reason": str(error), "worker_started": False}
            raise ValueError("fixture_invalid_bootstrap_was_accepted")

        try:
            service = subprocess.Popen([sys.executable, "-B", script, "--server", str(root)],
                                       stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            ready = wait(lambda: json.loads((root / "ready.json").read_text()) if (root / "ready.json").exists() else None,
                         "fixture_http_not_ready")
            port, endpoint = ready["port"], "http://127.0.0.1:" + str(ready["port"])
            owner, helper = setup("normal")
            pid, registration = start(owner, helper)
            snapshot = call(owner["bridge_socket"], cid, "snapshot")
            if snapshot["trajectory"]["trajectory"]["cascadeId"] != cid:
                raise ValueError("fixture_snapshot_not_owned")
            stop(pid)
            if Path(owner["bridge_socket"]).exists():
                raise ValueError("fixture_owned_socket_not_removed")
            report["cases"]["ready_snapshot_quit"] = {"passed": True, "ready_pid_cid_socket_bound": True,
                "snapshot_owned": True, "quit_acknowledged": True, "owned_socket_removed": True}

            for kind in ("file", "socket", "symlink"):
                owner, helper = setup("occupied-" + kind)
                path, foreign = Path(owner["bridge_socket"]), None
                if kind == "file":
                    path.write_text("RETAIN_SENTINEL")
                elif kind == "socket":
                    foreign = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
                    foreign.bind(str(path))
                    path.chmod(0o600)
                    foreign.listen(1)
                else:
                    path.symlink_to(path.parent / "missing-target")
                before = path.lstat()
                try:
                    details = reject(owner, helper, "bridge_socket_path_occupied")
                    after = path.lstat()
                    if (before.st_dev, before.st_ino, before.st_mode) != (after.st_dev, after.st_ino, after.st_mode):
                        raise ValueError("fixture_occupied_resource_changed")
                    if kind == "file" and path.read_text() != "RETAIN_SENTINEL":
                        raise ValueError("fixture_occupied_file_changed")
                    if foreign is not None:
                        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as client:
                            client.connect(str(path))
                            connection, unused = foreign.accept()
                            connection.close()
                    details["existing_resource_preserved"] = True
                    report["cases"]["occupied_" + kind] = details
                finally:
                    if foreign is not None:
                        foreign.close()

            owner, helper = setup("public-directory")
            Path(owner["bridge_socket"]).parent.chmod(0o755)
            try:
                report["cases"]["nonprivate_directory"] = reject(owner, helper, "bridge_directory_not_private")
            finally:
                Path(owner["bridge_socket"]).parent.chmod(0o700)
            owner, helper = setup("remote-endpoint")
            try:
                start_bridge(owner, "http://203.0.113.1:" + str(port), port, "synthetic-only", helper)
            except ValueError as error:
                if str(error) != "bridge_endpoint_not_owned_loopback":
                    raise
                report["cases"]["nonloopback_endpoint"] = {"passed": True, "worker_started": False, "remote_request_sent": False}
            else:
                raise ValueError("fixture_remote_endpoint_accepted")
            owner, helper = setup("stale-owner")
            owner["start"] = "STALE_START"
            report["cases"]["stale_owner_start"] = reject(owner, helper, "bridge_owner_changed")

            expected_failures = {"bind_failure": "bridge_ready_worker_failed_bind_OSError",
                                 "ready_timeout": "bridge_ready_timeout",
                                 "wrong_ready_cid": "bridge_ready_identity_mismatch"}
            for kind, expected_reason in expected_failures.items():
                owner, helper = setup(kind)
                if kind == "bind_failure":
                    owner["bridge_socket"] = str(Path(owner["bridge_socket"]).parent / ("b" * 120))
                target = never_ready if kind == "ready_timeout" else wrong_ready if kind == "wrong_ready_cid" else None
                try:
                    if target:
                        with patch("local_bridge._serve_bridge", side_effect=target):
                            start(owner, helper, ready_timeout=.2 if kind == "ready_timeout" else 5)
                    else:
                        start(owner, helper)
                except BridgeBootstrapError as error:
                    if str(error) != expected_reason:
                        raise ValueError("fixture_unexpected_bootstrap_rejection_" + kind + "_" + str(error))
                    if not error.worker_reaped or Path(owner["bridge_socket"]).exists():
                        raise ValueError("fixture_failed_child_not_contained")
                    failed_reaped.add(error.worker_pid)
                    try:
                        os.waitpid(error.worker_pid, os.WNOHANG)
                    except ChildProcessError:
                        pass
                    else:
                        raise ValueError("fixture_failed_child_not_already_reaped")
                    report["cases"][kind] = {"passed": True, "constructor_returned_ready": False,
                        "expected_reason": expected_reason, "reason": str(error),
                        "failed_child_reaped": True, "unowned_socket_removed": False}
                else:
                    raise ValueError("fixture_invalid_ready_was_accepted")

            for kind in ("file", "socket", "symlink"):
                owner, helper = setup("replacement-" + kind)
                path = Path(owner["bridge_socket"])
                pid, registration = start(owner, helper)
                path.unlink()
                foreign = None
                if kind == "file":
                    path.write_text("REPLACEMENT_SENTINEL")
                elif kind == "socket":
                    foreign = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
                    foreign.bind(str(path))
                    path.chmod(0o600)
                    foreign.listen(1)
                else:
                    target = path.parent / "target"
                    target.write_text("LINK_TARGET_SENTINEL")
                    path.symlink_to(target)
                before = path.lstat()
                try:
                    if matches_owned_socket(path, registration["socket_identity"]):
                        raise ValueError("fixture_replacement_looked_owned")
                    stop(pid, terminate=True)
                    after = path.lstat()
                    if (before.st_dev, before.st_ino, before.st_mode) != (after.st_dev, after.st_ino, after.st_mode):
                        raise ValueError("fixture_replacement_removed_on_exit")
                    if kind == "file" and path.read_text() != "REPLACEMENT_SENTINEL":
                        raise ValueError("fixture_replacement_file_changed")
                    if kind == "symlink" and target.read_text() != "LINK_TARGET_SENTINEL":
                        raise ValueError("fixture_link_target_changed")
                    report["cases"]["replacement_" + kind] = {"passed": True, "client_identity_check_rejected": True,
                        "owned_worker_stopped": True, "replacement_resource_preserved": True}
                finally:
                    if foreign is not None:
                        foreign.close()
            if list(root.glob("*/attempts.jsonl")):
                raise ValueError("fixture_unexpected_send_helper")
            report.update(status="bridge_bootstrap_boundary_verified", synthetic_send_helper_attempts=0)
        except (OSError, ValueError, subprocess.SubprocessError) as error:
            report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
        finally:
            for pid, (owner, registration) in workers.items():
                if pid not in reaped:
                    stop(pid, terminate=not matches_owned_socket(owner["bridge_socket"], registration["socket_identity"]))
            report.update(ready_workers=len(workers), ready_workers_reaped=len(reaped), failed_start_workers_reaped=len(failed_reaped),
                          owned_workers_stopped=len(workers) == len(reaped))
            if service is not None:
                if service.poll() is None:
                    service.terminate()
                service.wait(timeout=3)
            report["owned_http_server_stopped"] = service is not None and service.poll() is not None
    report["fixture_directory_removed"] = temporary_path is not None and not temporary_path.exists()
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if report["status"] == "bridge_bootstrap_boundary_verified" and report["owned_workers_stopped"] and report["owned_http_server_stopped"] and report["fixture_directory_removed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
