#!/usr/bin/env python3
"""Reproduce races between a key-slot check and a write on an owned tmux server."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

from popup_key_probe import CANDIDATE, query, slot
from popup_probe import private_text, tmux_for
from tui_history_probe import pid_absent, wait_for


def exercise(root, report):
    tmux = tmux_for(root)
    socket = root / "tmux.sock"
    lock = "wmux-phase0-popup-key"
    checks = report["checks"]

    def binding(key):
        result = query(socket, "list-keys", "-T", "prefix", key)
        if result.returncode or not result.stdout.strip():
            raise ValueError("expected_binding_not_observed")
        return result.stdout

    def config(name, marker):
        path = root / name
        private_text(path, f"bind-key -T prefix -N wmux-phase0-fixture {CANDIDATE} display-message {marker}\n")
        return str(path)

    install = config("install.conf", "WMUX_FIXTURE")
    late_install = config("user-install.conf", "LATE_USER_INSTALL_FIXTURE")
    late_remove = config("user-remove.conf", "LATE_USER_REMOVAL_FIXTURE")
    try:
        pids = tmux("new-session", "-d", "-s", "fixture", "-P", "-F", "#{pid}|#{pane_pid}", "/bin/sleep", "30")
        report["fixture_pids"] = [int(pid) for pid in pids.strip().split("|")]
        original_p = binding("p")
        tmux("wait-for", "-L", lock)
        try:
            if slot(socket, "prefix", CANDIDATE) != "unbound":
                raise ValueError("fixture_slot_not_initially_free")

            # Each invocation is a separate tmux client; user reloads ignore this lock.
            tmux("source-file", late_install)
            if "LATE_USER_INSTALL_FIXTURE" not in binding(CANDIDATE) or slot(socket, "prefix", CANDIDATE) != "occupied":
                raise ValueError("late_binding_not_visible_after_free_check")
            checks["checked_free_slot_became_occupied_under_wait_lock"] = True

            tmux("source-file", install)
            owned = binding(CANDIDATE)
            if "WMUX_FIXTURE" not in owned or "LATE_USER_INSTALL_FIXTURE" in owned:
                raise ValueError("stale_install_overwrite_not_reproduced")
            checks["stale_install_overwrites_later_binding"] = True

            # The replacement keeps the same note to exercise full-binding comparison.
            tmux("source-file", late_remove)
            replacement = binding(CANDIDATE)
            if replacement == owned or "LATE_USER_REMOVAL_FIXTURE" not in replacement:
                raise ValueError("late_replacement_not_visible_after_ownership_check")
            checks["full_binding_recheck_detects_replacement_with_same_note"] = True

            tmux("unbind-key", "-T", "prefix", CANDIDATE)
            if slot(socket, "prefix", CANDIDATE) != "unbound":
                raise ValueError("stale_removal_not_reproduced")
            checks["stale_removal_deletes_later_binding"] = True
            if binding("p") != original_p:
                raise ValueError("other_slot_changed")
            checks["original_p_binding_preserved"] = True
        finally:
            tmux("wait-for", "-U", lock)
    finally:
        if socket.exists():
            tmux("kill-server")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True, type=Path)
    args = parser.parse_args()
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new evidence file")
    report = {
        "schema_version": 1,
        "status": "unverified",
        "tmux_version": subprocess.check_output(["tmux", "-V"], text=True).strip(),
        "candidate": CANDIDATE,
        "source_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
        "provider_submissions": 0,
        "checks": {},
        "fixture_pids": [],
    }
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-key-race-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            report["temporary_root"] = str(root)
            exercise(root, report)
        for pid in report["fixture_pids"]:
            wait_for(lambda: pid_absent(pid), "owned_fixture_process_still_present", 4)
        report["status"] = "tmux_key_update_races_reproduced"
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    if "temporary_root" in report:
        report["temporary_root_removed"] = not Path(report["temporary_root"]).exists()
        report["fixture_processes_absent"] = all(pid_absent(pid) for pid in report["fixture_pids"])
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    raise SystemExit(main())
