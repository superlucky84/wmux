#!/usr/bin/env python3
"""Fixture-only join/leave intent from inside one owned Claude TUI's shell mode."""
import argparse
from dataclasses import asdict
import json
import os
from pathlib import Path
import stat
import subprocess

from binding import (BindingError, Membership, NativeIdentity, PaneIdentity, SessionBinding,
                     canonical_uuid, capture_pane, check_pane, read_claude_identity, recheck)


def read_private(path):
    descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(descriptor, "rb") as stream:
        info = os.fstat(stream.fileno())
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid()
                or info.st_mode & 0o077 or info.st_size > 65536):
            raise BindingError("fixture_file_not_private")
        raw = stream.read(65537)
    if len(raw) > 65536:
        raise BindingError("fixture_file_too_large")
    return json.loads(raw)


def write_result(path, value):
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    with os.fdopen(descriptor, "w") as stream:
        json.dump(value, stream, ensure_ascii=False)
        stream.write("\n")


def parent_pid(pid):
    return int(subprocess.check_output(["ps", "-p", str(pid), "-o", "ppid="],
                                       text=True, timeout=3).strip())


def assert_descendant(owner_pid):
    current, seen = os.getpid(), set()
    for unused in range(64):
        if current <= 1 or current in seen:
            break
        seen.add(current)
        if current == owner_pid:
            return
        current = parent_pid(current)
    raise BindingError("caller_not_in_native_process_tree")


def caller_pane(environment=None):
    environment = os.environ if environment is None else environment
    parts = environment.get("TMUX", "").rsplit(",", 2)
    if len(parts) != 3 or not parts[0] or not parts[1].isdigit():
        raise BindingError("caller_tmux_unavailable")
    socket_path, pane_id = parts[0], environment.get("TMUX_PANE", "")
    def tmux(*arguments):
        return subprocess.check_output(["tmux", "-S", socket_path, *arguments], text=True, timeout=5)
    pane = capture_pane(tmux, socket_path, pane_id)
    if pane.server_pid != int(parts[1]) or str(Path.cwd().resolve()) != pane.project:
        raise BindingError("caller_tmux_target_changed")
    assert_descendant(pane.pid)
    return pane


def decode_binding(data):
    native = dict(data["native"])
    native["endpoint_identity"] = tuple(native["endpoint_identity"])
    return SessionBinding(Membership(**data["membership"]), PaneIdentity(**data["pane"]), NativeIdentity(**native))


def request_intent(path, action):
    request = read_private(path)
    if request.get("fixture_only") is not True or not canonical_uuid(request.get("request_id")):
        raise BindingError("fixture_request_invalid")
    binding = decode_binding(request["binding"])
    if binding.native.provider != "claude":
        raise BindingError("fixture_provider_unsupported")
    # Check caller ancestry even when the environment points at a real target.
    check_pane(binding.pane, caller_pane())
    root = Path(os.environ.get("CLAUDE_CONFIG_DIR", str(Path.home() / ".claude")))
    recheck(binding, lambda: Membership(**read_private(request["membership_file"])),
            caller_pane, lambda pane: read_claude_identity(pane, root))
    return {"status": "intent_verified", "action": action, "request_id": request["request_id"],
            "fixture_only": True, "binding": asdict(binding), "caller_descendant_verified": True,
            "product_membership_registry_verified": False}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("join", "leave"))
    parser.add_argument("--fixture-request", required=True)
    parser.add_argument("--result", required=True)
    args = parser.parse_args()
    result = {"status": "rejected", "action": args.action, "fixture_only": True}
    try:
        result = request_intent(args.fixture_request, args.action)
    except (BindingError, OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as error:
        result["reason"] = str(error) if isinstance(error, BindingError) else type(error).__name__
    write_result(args.result, result)
    print("WMUX_FIXTURE_" + result["status"].upper())
    return 0 if result["status"] == "intent_verified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
