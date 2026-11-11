"""Phase 0 admission checks for one explicitly selected pane and membership."""
from dataclasses import dataclass
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import time
import uuid


class BindingError(ValueError):
    pass


@dataclass(frozen=True)
class PaneIdentity:
    socket_path: str
    socket_device: int
    socket_inode: int
    server_pid: int
    server_started: str
    pane_id: str
    pid: int
    process_started: str
    project: str


@dataclass(frozen=True)
class NativeIdentity:
    provider: str
    native_id: str
    pid: int
    process_started: str
    project: str
    source: str
    endpoint_identity: tuple


@dataclass(frozen=True)
class Membership:
    controller_id: str
    session_id: str
    epoch: int
    active: bool


@dataclass(frozen=True)
class SessionBinding:
    membership: Membership
    pane: PaneIdentity
    native: NativeIdentity


def canonical_uuid(value):
    try:
        return isinstance(value, str) and str(uuid.UUID(value)) == value
    except (ValueError, AttributeError):
        return False


def check_membership(expected, current):
    if (not isinstance(current, Membership) or not canonical_uuid(current.controller_id)
            or not canonical_uuid(current.session_id) or type(current.epoch) is not int or current.epoch < 1
            or type(current.active) is not bool):
        raise BindingError("membership_invalid")
    if not current.active:
        raise BindingError("membership_inactive")
    if expected.controller_id != current.controller_id or expected.session_id != current.session_id:
        raise BindingError("membership_target_changed")
    if expected.epoch != current.epoch:
        raise BindingError("membership_epoch_changed")


def check_pane(expected, current):
    server_fields = ("socket_path", "socket_device", "socket_inode", "server_pid", "server_started")
    if any(getattr(expected, field) != getattr(current, field) for field in server_fields):
        raise BindingError("tmux_server_changed")
    if expected != current:
        raise BindingError("pane_binding_changed")


def check_native(pane, native):
    sources = {"claude": "claude_pid_registry", "codex": "codex_explicit_status",
               "antigravity": "antigravity_command_child"}
    if (not isinstance(native, NativeIdentity) or not canonical_uuid(native.native_id)
            or native.source != sources.get(native.provider)
            or native.pid != pane.pid or native.process_started != pane.process_started
            or native.project != pane.project):
        raise BindingError("native_identity_invalid")


def make_binding(membership, pane, native):
    check_membership(membership, membership)
    check_native(pane, native)
    return SessionBinding(membership, pane, native)


def recheck(binding, read_membership, read_pane, read_native):
    """Rechecks are observations, not an atomic native transmission operation."""
    check_membership(binding.membership, read_membership())
    pane = read_pane()
    check_pane(binding.pane, pane)
    native = read_native(pane)
    check_native(pane, native)
    if native != binding.native:
        raise BindingError("native_binding_changed")
    check_pane(binding.pane, read_pane())
    check_membership(binding.membership, read_membership())
    return binding


def capture_pane(tmux, socket_path, pane_id):
    if not re.fullmatch(r"%\d+", pane_id):
        raise BindingError("pane_id_invalid")
    path = Path(socket_path)
    before = path.lstat()
    if not stat.S_ISSOCK(before.st_mode) or before.st_uid != os.getuid():
        raise BindingError("tmux_socket_not_owned")
    values = tmux("display-message", "-p", "-t", pane_id,
                  "#{pid}\t#{pane_id}\t#{pane_pid}\t#{pane_dead}\t#{pane_current_path}").rstrip("\n").split("\t", 4)
    if len(values) != 5 or values[1] != pane_id or values[3] != "0":
        raise BindingError("pane_unavailable")
    try:
        server_pid, pid = int(values[0]), int(values[2])
        if server_pid <= 1 or pid <= 1:
            raise ValueError()
    except ValueError:
        raise BindingError("pane_process_invalid") from None
    def started(process_pid):
        value = subprocess.check_output(["ps", "-p", str(process_pid), "-o", "lstart="], text=True, timeout=3).strip()
        if not value:
            raise BindingError("pane_process_unavailable")
        return value
    server_started, process_started = started(server_pid), started(pid)
    after = path.lstat()
    if (before.st_dev, before.st_ino) != (after.st_dev, after.st_ino):
        raise BindingError("tmux_server_changed")
    project = Path(values[4]).resolve(strict=True)
    return PaneIdentity(str(path.resolve()), before.st_dev, before.st_ino, server_pid, server_started,
                        pane_id, pid, process_started, str(project))


def read_claude_identity(pane, config_root):
    """Only this pane PID's registry and socket ownership, never keys or transcripts."""
    path = Path(config_root) / "sessions" / (str(pane.pid) + ".json")
    try:
        descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
        with os.fdopen(descriptor, "rb") as stream:
            info = os.fstat(stream.fileno())
            if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_size > 65536:
                raise BindingError("native_registry_invalid")
            data = json.loads(stream.read(65537))
        if not isinstance(data, dict) or type(data.get("pid")) is not int or data["pid"] != pane.pid:
            raise BindingError("native_registry_identity_mismatch")
        process_epoch = time.mktime(time.strptime(pane.process_started, "%a %b %d %H:%M:%S %Y"))
        if info.st_mtime + 1 < process_epoch:
            raise BindingError("native_registry_predates_process")
        cwd = data.get("cwd")
        if not isinstance(cwd, str) or not Path(cwd).is_absolute() or str(Path(cwd).resolve()) != pane.project:
            raise BindingError("native_registry_project_mismatch")
        endpoint = data.get("messagingSocketPath")
        if type(data.get("peerProtocol")) is not int or data["peerProtocol"] != 1 or not isinstance(endpoint, str) or not Path(endpoint).is_absolute():
            raise BindingError("native_registry_protocol_unverified")
        endpoint_info = Path(endpoint).lstat()
        if not stat.S_ISSOCK(endpoint_info.st_mode) or endpoint_info.st_uid != os.getuid():
            raise BindingError("native_endpoint_invalid")
        owned = subprocess.run(["lsof", "-a", "-p", str(pane.pid), "-U", "-Fn"],
                               capture_output=True, text=True, timeout=3)
        names = [line[1:] for line in owned.stdout.splitlines() if line.startswith("n")]
        if owned.returncode != 0 or not any(str(Path(name).resolve()) == str(Path(endpoint).resolve()) for name in names):
            raise BindingError("native_endpoint_owner_unverified")
        native = NativeIdentity("claude", data.get("sessionId"), pane.pid, pane.process_started, pane.project,
                                "claude_pid_registry", (endpoint_info.st_dev, endpoint_info.st_ino))
        check_native(pane, native)
        return native
    except BindingError:
        raise
    except (OSError, ValueError, TypeError, subprocess.SubprocessError):
        raise BindingError("native_identity_unavailable") from None
