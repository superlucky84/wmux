#!/usr/bin/env python3
"""Phase 0: deterministic peer write races on owned Unix sockets, no Claude/model."""
import argparse
import json
from pathlib import Path
import socket
import tempfile
import threading
import uuid

from peer_transport import PeerSendFailure, send_peer_bytes
from reconcile import ProbeFailure


CASES = ("waiting_before_connect", "waiting_after_connect", "identity_after_connect",
         "waiting_after_final_read", "eof_without_receipt", "response_timeout_after_write",
         "unexpected_response_after_write")


def run_case(directory, name):
    endpoint = directory / "p.sock"
    state = {"status": "waiting" if name == "waiting_before_connect" else "idle", "generation": 1}
    lock = threading.Lock()
    connected, observed, stop = threading.Event(), threading.Event(), threading.Event()
    received, failures, reads = [], [], []
    sid, dispatch, key = str(uuid.uuid4()), str(uuid.uuid4()), uuid.uuid4().hex
    frame = {"type": "user", "message": {"role": "user", "content": "WMUX_SYNTHETIC_RACE_ONLY"},
             "priority": "next", "from": "wmux-phase0", "msgV": 1, "msg_id": dispatch, "session_id": sid}
    payload = (json.dumps({"type": "auth", "token": key}) + "\n" + json.dumps(frame) + "\n").encode()
    listener = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    listener.bind(str(endpoint))
    endpoint.chmod(0o600)
    listener.listen(1)
    listener.settimeout(.05)

    def serve():
        try:
            while not stop.is_set():
                try:
                    peer, unused = listener.accept()
                    break
                except socket.timeout:
                    continue
            else:
                return
            with peer:
                peer.settimeout(1)
                with lock:
                    if name == "waiting_after_connect":
                        state["status"] = "waiting"
                    if name == "identity_after_connect":
                        state["generation"] = 2
                connected.set()
                data = b""
                while True:
                    part = peer.recv(4096)
                    if not part:
                        break
                    data += part
                    if len(data) > 8192:
                        raise ValueError("synthetic_frame_too_large")
                if data:
                    lines = [json.loads(line) for line in data.splitlines()]
                    if lines != [{"type": "auth", "token": key}, frame]:
                        raise ValueError("synthetic_frame_not_pinned")
                    with lock:
                        received.append({"user_frames": 1, "state_at_receive": state["status"],
                                         "generation_at_receive": state["generation"]})
                observed.set()
                if name == "response_timeout_after_write":
                    stop.wait(2)
                elif name == "unexpected_response_after_write":
                    peer.sendall(b"NOT_A_NATIVE_RECEIPT\n")
        except (OSError, ValueError) as error:
            if not stop.is_set():
                failures.append(type(error).__name__)
        finally:
            observed.set()

    def recheck():
        if reads and not connected.wait(1):
            raise ProbeFailure("synthetic_connect_barrier_missing")
        with lock:
            current = dict(state)
            reads.append(current)
            if current["generation"] != 1:
                raise ProbeFailure("fixture_binding_changed")
            if current["status"] != "idle":
                raise ProbeFailure("fixture_state_ineligible_before_send")
            # The final snapshot is valid, then the independent target changes.
            if len(reads) == 2 and name == "waiting_after_final_read":
                state["status"] = "waiting"

    worker = threading.Thread(target=serve, name="wmux-peer-race-owned")
    worker.start()
    try:
        try:
            result = send_peer_bytes(str(endpoint), payload, recheck, timeout=.3)
        except PeerSendFailure as error:
            result = error.observation()
        if connected.is_set() and not observed.wait(2):
            raise ValueError("synthetic_receiver_not_observed")
    finally:
        stop.set()
        worker.join(timeout=2)
        listener.close()
        if worker.is_alive():
            worker.join(timeout=1)
        endpoint.unlink(missing_ok=True)
    if worker.is_alive() or failures:
        raise ValueError("synthetic_worker_or_receive_failed")
    blocked = name in CASES[:3]
    count = sum(row["user_frames"] for row in received)
    if (result["write_started"] != (not blocked) or count != (0 if blocked else 1)
            or result["delivery"] != ("not_sent" if blocked else "delivery_unknown")
            or result["native_acceptance_confirmed"] or result["automatic_retry"]):
        raise ValueError("synthetic_delivery_boundary_mismatch")
    if name == "waiting_after_final_read" and (reads[-1]["status"] != "idle" or received[0]["state_at_receive"] != "waiting"):
        raise ValueError("synthetic_late_transition_not_reproduced")
    return dict(result, passed=True, state_reads=[row["status"] for row in reads], user_frames_received=count,
                state_at_receive=received[0]["state_at_receive"] if received else None,
                fixture_thread_stopped=True, fixture_socket_removed=not endpoint.exists())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    report = {"schema_version": 1, "status": "unverified", "model_calls": 0, "provider_submissions": 0,
              "scope": "shared Claude Phase 0 transport; synthetic Unix socket endpoints only",
              "actual_claude_started": False, "native_atomic_send_verified": False,
              "product_dispatch_or_recovery_implemented": False, "cases": {}}
    temporary_path = None
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-peer-race-", dir="/tmp") as temporary:
            temporary_path = Path(temporary)
            for index, name in enumerate(CASES):
                directory = temporary_path / str(index)
                directory.mkdir(mode=0o700)
                report["cases"][name] = run_case(directory, name)
        report["status"] = "peer_write_race_boundary_verified"
    except (OSError, ValueError) as error:
        report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    report["fixture_directory_removed"] = temporary_path is not None and not temporary_path.exists()
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if report["status"] == "peer_write_race_boundary_verified" and report["fixture_directory_removed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
