#!/usr/bin/env python3
"""Minimal lifecycle metadata and unconditional prompt gate for an owned fixture."""
import argparse
import json
import os
from pathlib import Path
import stat
import subprocess
import sys

from binding import BindingError, canonical_uuid
from session_command import caller_pane


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--role", choices=("existing", "existing-late", "wmux", "guard"), required=True)
    args = parser.parse_args()
    event = None
    try:
        raw = sys.stdin.buffer.read(65537)
        if len(raw) > 65536:
            raise BindingError("hook_payload_too_large")
        payload = json.loads(raw)
        event = payload.get("hook_event_name")
        if (event not in ("SessionStart", "ConfigChange", "UserPromptSubmit")
                or not canonical_uuid(payload.get("session_id")) or payload.get("agent_id")
                or payload.get("cwd") != args.project):
            return
        pane = caller_pane()
        if pane.project != str(Path(args.project).resolve()):
            return
        row = {"event": event, "role": args.role, "session_id": payload["session_id"],
               "pane_pid": pane.pid, "process_started": pane.process_started,
               "caller_descendant_verified": True}
        if payload.get("source") in ("startup", "clear", "resume", "project_settings"):
            row["source"] = payload["source"]
        descriptor = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_APPEND | os.O_NOFOLLOW, 0o600)
        try:
            info = os.fstat(descriptor)
            if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077:
                raise BindingError("hook_output_not_private")
            encoded = (json.dumps(row) + "\n").encode()
            if os.write(descriptor, encoded) != len(encoded):
                raise BindingError("hook_output_short_write")
        finally:
            os.close(descriptor)
    except (BindingError, OSError, ValueError, TypeError, subprocess.SubprocessError):
        pass
    finally:
        # Guard must block even if ownership metadata could not be recorded.
        if args.role == "guard" and event == "UserPromptSubmit":
            print(json.dumps({"decision": "block", "reason": "WMUX_FIXTURE_NO_MODEL",
                              "hookSpecificOutput": {"hookEventName": "UserPromptSubmit",
                                                     "suppressOriginalPrompt": True}}))


if __name__ == "__main__":
    main()
