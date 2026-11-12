#!/usr/bin/env python3
"""Owned Codex ! command intent, with explicit-status and kernel peer PID proof."""
import argparse
import json
import os
from pathlib import Path
import socket
import stat
import subprocess
import sys

from binding import BindingError, Membership, canonical_uuid, capture_pane, check_membership, check_native, check_pane
from session_command import assert_descendant, decode_binding, read_private, write_result


def endpoint_owner(configured_path):
    """Darwin native daemon alias is a symlink; pin both alias and resolved socket."""
    if sys.platform != "darwin":
        raise BindingError("codex_peer_pid_platform_unverified")
    alias = Path(configured_path)
    before_alias = alias.lstat()
    target = alias.resolve(strict=True)
    before = target.lstat()
    if (before_alias.st_uid != os.getuid() or not stat.S_ISSOCK(before.st_mode)
            or before.st_uid != os.getuid()):
        raise BindingError("codex_daemon_socket_not_owned")
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as stream:
        stream.settimeout(3)
        stream.connect(str(alias))
        # macOS SDK sys/un.h: SOL_LOCAL=0, LOCAL_PEERPID=2. No RPC is sent.
        pid = stream.getsockopt(0, 2)
    if pid <= 1:
        raise BindingError("codex_daemon_peer_pid_unverified")
    started = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=3).strip()
    uid = subprocess.check_output(["ps", "-p", str(pid), "-o", "uid="], text=True, timeout=3).strip()
    if not started or uid != str(os.getuid()):
        raise BindingError("codex_daemon_process_not_owned")
    after_alias, after = alias.lstat(), target.lstat()
    if ((before_alias.st_dev, before_alias.st_ino) != (after_alias.st_dev, after_alias.st_ino)
            or alias.resolve(strict=True) != target or (before.st_dev, before.st_ino) != (after.st_dev, after.st_ino)):
        raise BindingError("codex_daemon_socket_changed")
    return {"configured_path": str(alias), "alias_device": before_alias.st_dev, "alias_inode": before_alias.st_ino,
            "socket_path": str(target), "socket_device": before.st_dev, "socket_inode": before.st_ino,
            "pid": pid, "process_started": started}


def verify_intent(request, action, read_member, read_pane, read_executor, read_native_id, prove_descendant):
    """Corroborate an explicit-status binding; no synthetic /status read is claimed."""
    binding = decode_binding(request["binding"])
    if binding.native.provider != "codex" or binding.native.source != "codex_explicit_status":
        raise BindingError("codex_status_binding_required")
    check_membership(binding.membership, read_member())
    pane = read_pane()
    check_pane(binding.pane, pane)
    check_native(pane, binding.native)
    if str(Path.cwd().resolve()) != pane.project:
        raise BindingError("codex_command_project_changed")
    if read_executor() != request["executor"]:
        raise BindingError("codex_command_executor_changed")
    prove_descendant(request["executor"]["pid"])
    native_id = read_native_id()
    if not canonical_uuid(native_id):
        raise BindingError("codex_command_native_id_unavailable")
    if native_id != binding.native.native_id:
        raise BindingError("native_binding_changed")
    check_pane(binding.pane, read_pane())
    check_membership(binding.membership, read_member())
    if read_executor() != request["executor"]:
        raise BindingError("codex_command_executor_changed")
    prove_descendant(request["executor"]["pid"])
    return {"status": "intent_verified", "action": action, "fixture_only": True,
            "request_id": request["request_id"], "native_id": native_id,
            "status_binding_corroborated": True, "daemon_descendant_verified": True,
            "product_membership_registry_verified": False}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("join", "leave"))
    parser.add_argument("--fixture-request", required=True)
    parser.add_argument("--result", required=True)
    args = parser.parse_args()
    result = {"status": "rejected", "action": args.action, "fixture_only": True}
    try:
        request = read_private(args.fixture_request)
        if request.get("fixture_only") is not True or not canonical_uuid(request.get("request_id")):
            raise BindingError("fixture_request_invalid")
        binding = decode_binding(request["binding"])
        def read_pane():
            def tmux(*arguments):
                return subprocess.check_output(["tmux", "-S", binding.pane.socket_path, *arguments], text=True, timeout=5)
            return capture_pane(tmux, binding.pane.socket_path, binding.pane.pane_id)
        result = verify_intent(request, args.action, lambda: Membership(**read_private(request["membership_file"])),
                               read_pane, lambda: endpoint_owner(request["executor"]["configured_path"]),
                               lambda: os.environ.get("CODEX_THREAD_ID"), assert_descendant)
    except (BindingError, OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as error:
        result["reason"] = str(error) if isinstance(error, BindingError) else type(error).__name__
        result["native_id_environment_present"] = canonical_uuid(os.environ.get("CODEX_THREAD_ID"))
    result["tmux_environment_present"] = bool(os.environ.get("TMUX"))
    write_result(args.result, result)
    print("WMUX_CODEX_FIXTURE_" + result["status"].upper())
    return 0 if result["status"] == "intent_verified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
