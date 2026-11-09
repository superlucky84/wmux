"""One owned Phase 0 conversation; local credentials stay in this process only."""
import hashlib
import json
import os
from pathlib import Path
import re
import select
import signal
import socket
import stat
import subprocess
import time
import urllib.request
import urllib.parse
import uuid


class BridgeCallError(ValueError):
    """Keep dispatch uncertainty when the caller cannot obtain a normal reply."""
    def __init__(self, response):
        self.response = response
        self.delivery = response.get("delivery")
        self.attempted = response.get("attempted")
        super().__init__(response.get("error", "bridge_call_failed"))


class BridgeBootstrapError(ValueError):
    def __init__(self, reason, worker_pid, worker_reaped):
        super().__init__(reason)
        self.worker_pid = worker_pid
        self.worker_reaped = worker_reaped


def socket_identity(path):
    info = Path(path).lstat()
    if not stat.S_ISSOCK(info.st_mode) or info.st_uid != os.getuid():
        raise ValueError("bridge_path_not_owned_socket")
    return info.st_dev, info.st_ino


def unlink_owned_socket(path, identity):
    if not matches_owned_socket(path, identity):
        return False
    try:
        Path(path).unlink()
        return True
    except FileNotFoundError:
        return False


def matches_owned_socket(path, identity):
    if (not isinstance(identity, (list, tuple)) or len(identity) != 2
            or any(type(value) is not int for value in identity)):
        return False
    try:
        return socket_identity(path) == tuple(identity)
    except (OSError, ValueError):
        return False


def validate_bootstrap(owner, endpoint, port):
    path = Path(owner["bridge_socket"])
    if not path.is_absolute():
        raise ValueError("bridge_socket_path_not_absolute")
    parent = path.parent.lstat()
    if (not stat.S_ISDIR(parent.st_mode) or parent.st_uid != os.getuid()
            or stat.S_IMODE(parent.st_mode) != 0o700):
        raise ValueError("bridge_directory_not_private")
    try:
        path.lstat()
    except FileNotFoundError:
        pass
    else:
        raise ValueError("bridge_socket_path_occupied")
    parsed = urllib.parse.urlsplit(endpoint)
    if (type(port) is not int or not 0 < port <= 65535 or parsed.scheme != "http"
            or parsed.hostname not in ("127.0.0.1", "localhost", "::1") or parsed.port != port
            or parsed.username or parsed.password or parsed.query or parsed.fragment or parsed.path not in ("", "/")):
        raise ValueError("bridge_endpoint_not_owned_loopback")
    try:
        cid_valid = str(uuid.UUID(owner["conversation_id"])) == owner["conversation_id"]
    except (ValueError, TypeError, AttributeError):
        cid_valid = False
    if (type(owner.get("pid")) is not int or owner["pid"] <= 1 or not isinstance(owner.get("start"), str)
            or not owner["start"] or not cid_valid):
        raise ValueError("bridge_bootstrap_identity_invalid")
    return path


def reap_failed_worker(pid):
    if os.waitpid(pid, os.WNOHANG)[0] == pid:
        return True
    try:
        os.kill(pid, signal.SIGTERM)
    except ProcessLookupError:
        pass
    deadline = time.monotonic() + 2
    while time.monotonic() < deadline:
        if os.waitpid(pid, os.WNOHANG)[0] == pid:
            return True
        time.sleep(.02)
    os.kill(pid, signal.SIGKILL)
    return os.waitpid(pid, 0)[0] == pid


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


def checked_readiness(packet, pid, owner, path):
    if (isinstance(packet, dict) and packet.get("ready") is False
            and packet.get("stage") in ("bind", "listen")
            and isinstance(packet.get("error"), str) and packet["error"].isidentifier()):
        raise ValueError("bridge_ready_worker_failed_" + packet["stage"] + "_" + packet["error"])
    if (not isinstance(packet, dict) or packet.get("ready") is not True or packet.get("pid") != pid
            or packet.get("conversation_id") != owner["conversation_id"]
            or packet.get("socket_identity") != list(socket_identity(path))
            or stat.S_IMODE(path.lstat().st_mode) != 0o600):
        raise ValueError("bridge_ready_identity_mismatch")
    return packet


def start_bridge(owner, endpoint, port, csrf, agentapi, *, ready_timeout=5, ready_record=None):
    """Return an owned worker PID only after its private readiness handshake."""
    path = validate_bootstrap(owner, endpoint, port)
    if ready_record is not None and not isinstance(ready_record, dict):
        raise ValueError("bridge_ready_record_invalid")
    if not 0 < ready_timeout <= 5:
        raise ValueError("bridge_ready_timeout_invalid")
    verify_owner(owner, port)
    if not Path(agentapi).is_absolute() or not os.access(agentapi, os.X_OK):
        raise ValueError("native_agentapi_executable_missing")
    prefix = None
    for candidate in (("agentapi",), ()):
        help_result = subprocess.run([agentapi, *candidate, "send-message", "--help"], capture_output=True, timeout=5)
        if help_result.returncode == 0 and b"Usage: agentapi send-message" in help_result.stdout + help_result.stderr:
            prefix = candidate
            break
    if prefix is None:
        raise ValueError("native_agentapi_send_interface_unknown")
    read_fd, ready_fd = os.pipe()
    try:
        pid = os.fork()
    except OSError:
        os.close(read_fd)
        os.close(ready_fd)
        raise
    if pid:
        os.close(ready_fd)
        try:
            data = b""
            deadline = time.monotonic() + ready_timeout
            while b"\n" not in data and len(data) < 4096:
                remaining = deadline - time.monotonic()
                if remaining <= 0 or not select.select([read_fd], [], [], remaining)[0]:
                    raise ValueError("bridge_ready_timeout")
                part = os.read(read_fd, 4096 - len(data))
                if not part:
                    raise ValueError("bridge_ready_pipe_closed")
                data += part
            packet = checked_readiness(json.loads(data), pid, owner, path)
            if ready_record is not None:
                ready_record.update(packet)
            return pid
        except (OSError, ValueError) as error:
            reaped = reap_failed_worker(pid)
            reason = str(error) if isinstance(error, ValueError) else type(error).__name__
            raise BridgeBootstrapError(reason, pid, reaped) from None
        finally:
            os.close(read_fd)
    os.close(read_fd)
    try:
        os.setsid()
        def terminate(unused_signal, unused_frame):
            raise SystemExit()
        signal.signal(signal.SIGTERM, terminate)
        descriptor = os.open(os.devnull, os.O_RDWR)
        for target in (0, 1, 2):
            os.dup2(descriptor, target)
        if descriptor > 2:
            os.close(descriptor)
        os.umask(0o077)
        _serve_bridge(owner, endpoint, port, csrf, agentapi, prefix, ready_fd)
    finally:
        os._exit(0)


def _serve_bridge(owner, endpoint, port, csrf, agentapi, prefix, ready_fd):
    path = Path(owner["bridge_socket"])
    identity = None
    reserved, delivery = False, "not_sent"
    stage = "bind"
    try:
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as server:
            server.bind(str(path))
            stage = "listen"
            identity = socket_identity(path)
            os.chmod(path, 0o600)
            server.listen(1)
            server.settimeout(1)
            packet = {"ready": True, "pid": os.getpid(), "conversation_id": owner["conversation_id"],
                      "socket_identity": list(identity)}
            os.write(ready_fd, (json.dumps(packet) + "\n").encode())
            os.close(ready_fd)
            ready_fd = -1
            deadline = time.monotonic() + 180
            while time.monotonic() < deadline:
                try:
                    connection, unused = server.accept()
                except socket.timeout:
                    continue
                with connection:
                    connection.settimeout(5)
                    operation, attempted = None, False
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
                        if operation == "quit":
                            connection.sendall(b'{"stopped":true}\n')
                            break
                        verify_owner(owner, port)
                        if operation == "snapshot":
                            result = {"trajectory": read_trajectory(endpoint, csrf, owner["conversation_id"])}
                        else:
                            if reserved:
                                raise ValueError("bridge_dispatch_already_attempted_no_retry")
                            reserved = True
                            before = read_trajectory(endpoint, csrf, owner["conversation_id"])
                            required = owner["allowed_delivery"].get("required_native_state")
                            if required and before.get("status") != required:
                                raise ValueError("native_state_changed_before_send")
                            verify_owner(owner, port)
                            sent_ns = time.time_ns()
                            process = subprocess.Popen([agentapi, *prefix, "send-message", owner["conversation_id"], value["prompt"]],
                                                       stdout=subprocess.PIPE, stderr=subprocess.PIPE)
                            attempted, delivery = True, "unknown"
                            try:
                                stdout, stderr = process.communicate(timeout=20)
                            except subprocess.TimeoutExpired:
                                process.kill()
                                process.communicate(timeout=3)
                                raise
                            result = {"attempted": True, "exit_code": process.returncode,
                                      "delivery": delivery, "native_dispatch_id": None, "automatic_retry": False,
                                      "native_help_verified": True, "agentapi_subcommand_prefix": list(prefix),
                                      "native_state_before_send": before.get("status"),
                                      "native_steps_before_send": len(before["trajectory"]["steps"]),
                                      "send_started_ns": sent_ns,
                                      "stdout_sha256": hashlib.sha256(stdout).hexdigest(),
                                      "stderr_sha256": hashlib.sha256(stderr).hexdigest()}
                        connection.sendall((json.dumps(result) + "\n").encode())
                    except (OSError, ValueError, subprocess.SubprocessError) as error:
                        try:
                            reason = str(error) if isinstance(error, ValueError) else type(error).__name__
                            result = {"error": reason, "retry": False}
                            if operation == "send":
                                result.update(delivery=delivery, attempted=attempted)
                            connection.sendall((json.dumps(result) + "\n").encode())
                        except OSError:
                            pass
    except BaseException as error:
        if ready_fd >= 0:
            try:
                os.write(ready_fd, (json.dumps({"ready": False, "stage": stage,
                                              "error": type(error).__name__}) + "\n").encode())
            except OSError:
                pass
        raise
    finally:
        if ready_fd >= 0:
            os.close(ready_fd)
        unlink_owned_socket(path, identity)


def call(path, conversation_id, operation, **fields):
    payload = {"op": operation, "conversation_id": conversation_id, **fields}
    try:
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
            if not isinstance(value, dict):
                raise ValueError("bridge_response_not_object")
            if "error" in value:
                raise BridgeCallError(value)
            return value
    except BridgeCallError:
        raise
    except (OSError, ValueError):
        if operation == "send":
            raise BridgeCallError({"error": "bridge_reply_unavailable", "delivery": "unknown",
                                   "attempted": None, "retry": False}) from None
        raise
