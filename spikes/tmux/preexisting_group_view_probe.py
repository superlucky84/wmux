#!/usr/bin/env python3
"""Measure native tmux effects when a view joins an existing session group."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import uuid

from grouped_window_probe import binding, create_view, group_members, release_view, session_info, windows
from popup_probe import tmux_for
from tui_history_probe import attached_client, pid_absent, wait_for


def exercise(root, report):
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    socket = root / "tmux.sock"
    tmux = tmux_for(root, env)
    checks = report["checks"]
    pids = report["fixture_pids"]
    target_format = "#{session_id}|#{window_id}|#{pane_id}"

    def current_window(session):
        return tmux("display-message", "-p", "-t", session, "#{window_id}").strip()

    def size(session, window):
        target = session + ":" + window
        return tmux("display-message", "-p", "-t", target, "#{window_width}x#{window_height}").strip()

    def assert_clients_unchanged():
        now = tmux("list-clients", "-F", "#{client_pid}|#{session_id}").splitlines()
        if any(row not in now for row in original_clients):
            raise ValueError("existing_client_session_changed")
        if any(current_window(session) != first_window for session in (source, peer)):
            raise ValueError("existing_session_selected_window_changed")

    try:
        source, first_window, first_pane, server = tmux(
            "new-session", "-d", "-s", "source", "-x", "110", "-y", "36",
            "-P", "-F", target_format + "|#{pid}", "/bin/sleep", "60").strip().split("|")
        pids.append(int(server))
        first = binding(tmux, source, first_window, first_pane)
        pids.append(first["pid"])
        second = binding(tmux, *tmux("new-window", "-d", "-t", source + ":", "-P", "-F", target_format,
                                     "/bin/sleep", "60").strip().split("|"))
        pids.append(second["pid"])
        tmux("set-option", "-g", "status", "off")
        tmux("set-window-option", "-g", "window-size", "smallest")
        peer = tmux("new-session", "-d", "-t", source, "-s", "group-peer", "-x", "110", "-y", "36",
                    "-P", "-F", "#{session_id}").strip()
        group = session_info(tmux, source)["group"]
        original_members = sorted((source, peer))
        original_windows = windows(tmux, source)
        if not group or group_members(tmux, group) != original_members:
            raise ValueError("existing_group_not_observed")
        try:
            create_view(tmux, source, uuid.uuid4().hex)
        except ValueError as error:
            if str(error) != "candidate_requires_source_without_other_group_members":
                raise
        else:
            raise ValueError("existing_candidate_did_not_reject_group")
        if group_members(tmux, group) != original_members:
            raise ValueError("existing_candidate_changed_membership")
        checks["existing_candidate_declines_group_without_creating_view"] = True

        with attached_client(tmux, socket, env, pids, 110, 36, session=source):
            with attached_client(tmux, socket, env, pids, 110, 36, session=peer):
                original_clients = tmux("list-clients", "-F", "#{client_pid}|#{session_id}").splitlines()
                if len(original_clients) != 2:
                    raise ValueError("expected_two_existing_clients")
                wait_for(lambda: size(source, first_window) == "110x36", "existing_client_size_not_observed")

                # This hook changes only a marker on the owned fixture server.
                tmux("set-hook", "-g", "session-created", "set-option -g @wmux_fixture_join_hook fired")
                marker = uuid.uuid4().hex
                view = tmux("new-session", "-d", "-t", source, "-s", "test-view", "-x", "110", "-y", "36",
                            "-P", "-F", "#{session_id}").strip()
                tmux("set-option", "-t", view, "@wmux_phase0_owner", marker)
                owner = {"original": source, "view": view, "group": group, "marker": marker}
                members_with_view = sorted((source, peer, view))
                if group_members(tmux, group) != members_with_view or any(
                        windows(tmux, member) != original_windows for member in members_with_view):
                    raise ValueError("view_did_not_share_original_windows")
                assert_clients_unchanged()
                checks["detached_view_joins_without_changing_existing_selection"] = True
                wait_for(lambda: tmux("show-options", "-g", "-qv", "@wmux_fixture_join_hook").strip() == "fired",
                         "session_created_hook_not_observed")
                checks["joining_view_runs_session_created_hook"] = True

                tmux("select-window", "-t", view + ":" + second["window"])
                if current_window(view) != second["window"]:
                    raise ValueError("view_selected_window_not_observed")
                assert_clients_unchanged()
                checks["view_window_selection_is_independent"] = True
                tmux("select-window", "-t", view + ":" + first_window)

                with attached_client(tmux, socket, env, pids, 80, 24, session=view):
                    wait_for(lambda: all(size(member, first_window) == "80x24" for member in members_with_view),
                             "smaller_view_did_not_resize_shared_window")
                    assert_clients_unchanged()
                    checks["smaller_view_resizes_shared_window"] = {"before": "110x36", "during": "80x24"}
                wait_for(lambda: size(source, first_window) == "110x36", "shared_size_not_restored_after_detach")
                with attached_client(tmux, socket, env, pids, 80, 24, session=view, flags="ignore-size"):
                    time.sleep(0.25)
                    if any(size(member, first_window) != "110x36" for member in members_with_view):
                        raise ValueError("ignore_size_view_resized_original_window")
                    assert_clients_unchanged()
                    checks["ignore_size_view_preserves_shared_window_size"] = True

                extra = binding(tmux, *tmux("new-window", "-d", "-t", view + ":", "-P", "-F", target_format,
                                             "/bin/sleep", "60").strip().split("|"))
                pids.append(extra["pid"])
                if any(extra["window"] not in windows(tmux, member) for member in members_with_view):
                    raise ValueError("new_view_window_not_shared")
                tmux("kill-window", "-t", view + ":" + extra["window"])
                if any(windows(tmux, member) != original_windows for member in members_with_view):
                    raise ValueError("shared_window_catalog_not_restored")
                checks["view_window_creation_and_removal_propagate_to_group"] = True

                if release_view(tmux, owner) != "retained_group_changed":
                    raise ValueError("existing_cleanup_guard_did_not_hold")
                checks["existing_cleanup_guard_retains_three_member_group_view"] = True
                if session_info(tmux, view)["marker"] != marker or any(
                        line.endswith("|" + view) for line in tmux("list-clients", "-F", "#{client_pid}|#{session_id}").splitlines()):
                    raise ValueError("fixture_view_not_eligible_for_explicit_cleanup")
                tmux("kill-session", "-t", view)
                assert_clients_unchanged()
                if group_members(tmux, group) != original_members or any(
                        windows(tmux, member) != original_windows
                        or any(binding(tmux, member, target["window"], target["pane"]) != target
                               for target in (first, second))
                        for member in original_members):
                    raise ValueError("existing_group_changed_after_explicit_view_removal")
                checks["explicit_removal_of_empty_fixture_view_preserves_existing_group"] = True
    finally:
        if socket.exists():
            tmux("kill-server")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new evidence file")
    report = {
        "schema_version": 1, "status": "unverified", "checks": {}, "fixture_pids": [],
        "tmux_version": subprocess.check_output(["tmux", "-V"], text=True).strip(),
        "source_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
        "provider_submissions": 0,
    }
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-existing-view-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            report["temporary_root"] = str(root)
            exercise(root, report)
        wait_for(lambda: all(pid_absent(pid) for pid in report["fixture_pids"]), "owned_fixture_process_still_present", 4)
        report["status"] = "tmux_existing_group_view_effects_verified"
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    report["temporary_root_removed"] = "temporary_root" in report and not Path(report["temporary_root"]).exists()
    report["fixture_processes_absent"] = all(pid_absent(pid) for pid in report["fixture_pids"])
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    raise SystemExit(main())
