#!/usr/bin/env python3
"""Stable reviewed command; current private server identity lives in owner.json."""
import argparse
import json
from pathlib import Path
import subprocess
import sys

from binding import BindingError
from codex_fixture_hook import append_event, collect
from session_command import read_private


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("project", "owner-file", "output"):
        parser.add_argument("--" + name, required=True)
    parser.add_argument("--role", choices=("existing", "wmux", "guard"), required=True)
    parser.add_argument("--revision", choices=("v1", "v2"), default="v1")
    args = parser.parse_args()
    result = 0
    try:
        raw = sys.stdin.buffer.read(65537)
        if len(raw) > 65536:
            raise BindingError("owned_hook_payload_too_large")
        payload = json.loads(raw)
        owner = read_private(args.owner_file)
        if owner.get("fixture_only") is not True or owner.get("project") != args.project:
            raise BindingError("owned_hook_owner_scope_invalid")
        row = collect(payload, args.project, owner["pid"], owner["started"], args.role, args.revision)
        append_event(args.output, row)
    except (BindingError, OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as error:
        try:
            append_event(Path(args.output).with_suffix(".rejected"), {
                "role": args.role, "reason": str(error) if isinstance(error, BindingError) else type(error).__name__})
        except (BindingError, OSError):
            pass
        result = 1
    finally:
        if args.role == "guard":
            print(json.dumps({"decision": "block", "reason": "WMUX_FIXTURE_NO_MODEL"}))
            result = 0
    return result


if __name__ == "__main__":
    raise SystemExit(main())
