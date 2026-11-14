#!/usr/bin/env python3
"""Minimal SessionStart facts from our private app-server child only."""
import argparse
import json
import os
from pathlib import Path
import stat
import subprocess
import sys

from binding import BindingError, canonical_uuid
from session_command import assert_descendant


def collect(payload, project, owner, started, role, revision):
    expected_event = "UserPromptSubmit" if role == "guard" else "SessionStart"
    if (not isinstance(payload, dict) or payload.get("hook_event_name") != expected_event
            or not canonical_uuid(payload.get("session_id")) or payload.get("cwd") != project
            or payload.get("agent_id") or (role != "guard" and payload.get("source") not in ("startup", "resume"))):
        raise BindingError("owned_hook_payload_out_of_scope")
    if str(Path.cwd().resolve()) != project:
        raise BindingError("owned_hook_cwd_changed")
    for unused in range(2):
        current = subprocess.check_output(["ps", "-p", str(owner), "-o", "lstart="], text=True, timeout=3).strip()
        if current != started:
            raise BindingError("owned_hook_server_changed")
        assert_descendant(owner)
    return {"event":expected_event, "native_id":payload["session_id"], "source":payload.get("source", "prompt"),
            "role":role, "revision":revision, "owner_pid":owner, "owner_started":started,
            "caller_descendant_verified":True, "cwd_verified":True}


def append_event(path, row):
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_APPEND | os.O_NOFOLLOW, 0o600)
    try:
        info = os.fstat(descriptor)
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077:
            raise BindingError("owned_hook_output_not_private")
        data = (json.dumps(row)+"\n").encode()
        if os.write(descriptor, data) != len(data):
            raise BindingError("owned_hook_short_write")
    finally:
        os.close(descriptor)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--owner", required=True, type=int)
    parser.add_argument("--started", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--role", choices=("existing", "existing-late", "wmux", "guard"), required=True)
    parser.add_argument("--revision", choices=("v1", "v2"), default="v1")
    args = parser.parse_args()
    payload = None
    result = 0
    try:
        raw = sys.stdin.buffer.read(65537)
        if len(raw) > 65536:
            raise BindingError("owned_hook_payload_too_large")
        payload = json.loads(raw)
        append_event(args.output, collect(payload, args.project, args.owner, args.started, args.role, args.revision))
    except (BindingError, OSError, ValueError, TypeError, subprocess.SubprocessError) as error:
        try:
            data = payload if isinstance(payload, dict) else {}
            append_event(Path(args.output).with_suffix(".rejected"), {
                "reason":str(error) if isinstance(error, BindingError) else type(error).__name__, "role":args.role,
                "native_id_present":canonical_uuid(data.get("session_id")), "payload_cwd_matches":data.get("cwd") == args.project,
                "process_cwd_matches":str(Path.cwd().resolve()) == args.project, "agent_id_present":bool(data.get("agent_id")),
                "event_matches":data.get("hook_event_name") == "SessionStart", "source_matches":data.get("source") in ("startup","resume")})
        except (OSError, BindingError):
            pass
        print("WMUX_OWNED_HOOK_REJECTED", file=sys.stderr)
        result = 1
    if args.role == "guard":
        print(json.dumps({"decision":"block", "reason":"WMUX_FIXTURE_NO_MODEL"}))
        return 0
    return result


if __name__ == "__main__":
    raise SystemExit(main())
