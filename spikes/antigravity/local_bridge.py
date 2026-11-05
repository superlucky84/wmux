"""One owned Phase 0 conversation; local credentials stay in this process only."""
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import subprocess
import time
import urllib.request


def validate_request(value, owner):
    if not isinstance(value, dict) or value.get("conversation_id") != owner["conversation_id"]:
        raise ValueError("bridge_target_not_fixture")
    operation = value.get("op")
    if operation in ("snapshot", "quit"):
        if set(value) != {"op", "conversation_id"}:
            raise ValueError("bridge_request_fields_unknown")
    elif operation == "send":
        if (set(value) != {"op", "conversation_id", "dispatch_id", "prompt"}
                or value.get("dispatch_id") != owner["allowed_delivery"]["dispatch_id"]
                or value.get("prompt") != owner["allowed_delivery"]["prompt"]):
            raise ValueError("bridge_delivery_not_fixture")
    else:
        raise ValueError("bridge_operation_not_allowed")
    return operation


def verify_owner(owner, port):
    start = subprocess.check_output(["ps", "-p", str(owner["pid"]), "-o", "lstart="], text=True, timeout=3).strip()
    if start != owner["start"]:
        raise ValueError("bridge_owner_changed")
    result = subprocess.run(["lsof", "-a", "-p", str(owner["pid"]), "-iTCP", "-sTCP:LISTEN", "-n", "-P", "-Fn"],
                            capture_output=True, text=True, timeout=3)
    if not any(re.search(r":%d$" % port, line) for line in result.stdout.splitlines() if line.startswith("n")):
        raise ValueError("bridge_port_owner_changed")


def checked_trajectory(value, conversation_id):
    trajectory = value.get("trajectory") if isinstance(value, dict) else None
    if (not isinstance(trajectory, dict) or trajectory.get("cascadeId") != conversation_id
            or not isinstance(trajectory.get("steps"), list)):
        raise ValueError("bridge_response_not_owned_trajectory")
    return value


def read_trajectory(endpoint, csrf, conversation_id):
    request = urllib.request.Request(endpoint + "/exa.language_server_pb.LanguageServerService/GetCascadeTrajectory",
        data=json.dumps({"cascadeId": conversation_id}).encode(),
        headers={"Content-Type": "application/json", "x-codeium-csrf-token": csrf})
    with urllib.request.urlopen(request, timeout=5) as response:
        body = response.read((4 << 20) + 1)
    if len(body) > 4 << 20:
        raise ValueError("bridge_response_too_large")
    return checked_trajectory(json.loads(body), conversation_id)


def start_bridge(owner, endpoint, port, csrf, agentapi):
    """Fork an owned, bounded-lifetime fixture worker without writing credentials."""
    if not Path(agentapi).is_absolute() or not os.access(agentapi, os.X_OK):
        raise ValueError("native_agentapi_executable_missing")
    prefix = None
    for candidate in (("agentapi",), ()):
        help_result = subprocess.run([agentapi, *candidate, "send-message", "--help"],
                                     capture_output=True, timeout=5)
        if help_result.returncode == 0 and b"Usage: agentapi send-message" in help_result.stdout + help_result.stderr:
            prefix = candidate
            break
    if prefix is None:
        raise ValueError("native_agentapi_send_interface_unknown")
    pid = os.fork()
    if pid:
        return pid
    try:
        os.setsid()
        descriptor = os.open(os.devnull, os.O_RDWR)
        for target in (0, 1, 2):
            os.dup2(descriptor, target)
        if descriptor > 2:
            os.close(descriptor)
        os.umask(0o077)
        path = Path(owner["bridge_socket"])
        sent = False
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as server:
            server.bind(str(path))
            os.chmod(path, 0o600)
            server.listen(1)
            server.settimeout(1)
            deadline = time.monotonic() + 180
            while time.monotonic() < deadline:
                try:
                    connection, unused = server.accept()
                except socket.timeout:
                    continue
                with connection:
                    connection.settimeout(5)
                    try:
                        request = b""
                        while b"\n" not in request and len(request) <= 32768:
                            chunk = connection.recv(4096)
                            if not chunk:
                                break
                            request += chunk
                        if len(request) > 32768:
                            raise ValueError("bridge_request_too_large")
                        value = json.loads(request)
                        operation = validate_request(value, owner)
                        verify_owner(owner, port)
                        if operation == "quit":
                            connection.sendall(b'{"stopped":true}\n')
                            break
                        if operation == "snapshot":
                            result = {"trajectory": read_trajectory(endpoint, csrf, owner["conversation_id"])}
                        else:
                            if sent:
                                raise ValueError("bridge_dispatch_already_attempted_no_retry")
                            sent = True  # Set before any external effect; never retry uncertain delivery.
                            before = read_trajectory(endpoint, csrf, owner["conversation_id"])
                            required = owner["allowed_delivery"].get("required_native_state")
                            if required and before.get("status") != required:
                                raise ValueError("native_state_changed_before_send")
                            sent_ns = time.time_ns()
                            process = subprocess.run([agentapi, *prefix, "send-message", owner["conversation_id"], value["prompt"]],
                                capture_output=True, timeout=20)
                            result = {"attempted": True, "exit_code": process.returncode,
                                      "native_help_verified": True, "agentapi_subcommand_prefix": list(prefix),
                                      "native_state_before_send": before.get("status"),
                                      "native_steps_before_send": len(before["trajectory"]["steps"]),
                                      "send_started_ns": sent_ns,
                                      "stdout_sha256": hashlib.sha256(process.stdout).hexdigest(),
                                      "stderr_sha256": hashlib.sha256(process.stderr).hexdigest()}
                        connection.sendall((json.dumps(result) + "\n").encode())
                    except (OSError, ValueError, subprocess.SubprocessError) as error:
                        try:
                            reason = str(error) if isinstance(error, ValueError) else type(error).__name__
                            connection.sendall((json.dumps({"error": reason, "retry": False}) + "\n").encode())
                        except OSError:
                            pass
        try:
            path.unlink()
        except FileNotFoundError:
            pass
    finally:
        os._exit(0)


def call(path, conversation_id, operation, **fields):
    payload = {"op": operation, "conversation_id": conversation_id, **fields}
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as client:
        client.settimeout(25 if operation == "send" else 10)
        client.connect(str(path))
        client.sendall((json.dumps(payload) + "\n").encode())
        result = b""
        while b"\n" not in result and len(result) <= (5 << 20):
            part = client.recv(65536)
            if not part:
                break
            result += part
        if len(result) > 5 << 20:
            raise ValueError("bridge_response_too_large")
        value = json.loads(result)
        if "error" in value:
            raise ValueError(value["error"])
        return value
