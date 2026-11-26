#!/usr/bin/env python3
"""Check helper views under each destroy-unattached value; owned tmux servers only."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import uuid

from grouped_window_probe import binding, create_view, pane_mode, release_view, session_info, view_route, windows
from popup_probe import clients, private_text, tmux_for
from tui_history_probe import attached_client, pid_absent, wait_for

VALUES = ("off", "on", "keep-last", "keep-group")


def exercise(root, value, pids):
    env = {key: item for key, item in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    socket = root / "tmux.sock"
    tmux = tmux_for(root, env)
    target_format = "#{session_id}|#{window_id}|#{pane_id}"
    result = {}

    def sessions():
        return sorted(tmux("list-sessions", "-F", "#{session_id}").splitlines())

    def client_rows():
        return sorted(tmux("list-clients", "-F", "#{client_pid}|#{session_id}").splitlines())

    try:
        source, first_window, first_pane, server = tmux(
            "new-session", "-d", "-s", "source", "-x", "100", "-y", "30", "-P", "-F",
            target_format + "|#{pid}", "/bin/sleep", "60").strip().split("|")
        pids.append(int(server))
        targets = [binding(tmux, source, first_window, first_pane)]
        targets.append(binding(tmux, *tmux("new-window", "-d", "-t", source + ":", "-P", "-F", target_format,
                                           "/bin/sleep", "60").strip().split("|")))
        pids.extend(target["pid"] for target in targets)
        tmux("set-option", "-g", "status", "off")
        elsewhere = tmux("new-session", "-d", "-s", "elsewhere", "-x", "100", "-y", "30", "-P", "-F", "#{session_id}",
                         "/bin/sleep", "60").strip()
        # Fixture-only session that the other client can move to; it must not be destroyed itself.
        tmux("set-option", "-t", elsewhere, "destroy-unattached", "off")
        route = root / "route.conf"
        private_text(route, "# no navigation selected\n")
        tmux("bind-key", "-T", "prefix", "y", "source-file", str(route))
        with attached_client(tmux, socket, env, pids, 100, 30, session=source, flags="active-pane") as caller_fd:
            caller_pid = pids[-1]
            with attached_client(tmux, socket, env, pids, 100, 30, session=source):
                other_pid = pids[-1]
                rows = clients(tmux)
                caller_tty, other_tty = rows[caller_pid]["name"], rows[other_pid]["name"]
                tmux("set-option", "-g", "destroy-unattached", value)

                def where(pid):
                    return clients(tmux)[pid]["session"]

                def callback(owner):
                    caller = dict(clients(tmux)[caller_pid])
                    caller["session_name"] = session_info(tmux, caller["session"])["name"]
                    private_text(route, view_route(caller, owner, targets[1], pane_mode(tmux, caller)))
                    os.write(caller_fd, b"\x02y")

                def return_and_release(owner):
                    tmux("switch-client", "-c", caller_tty, "-t", source)
                    wait_for(lambda: where(caller_pid) == source, "caller_not_returned")
                    time.sleep(0.4)
                    if owner["view"] not in sessions():
                        raise ValueError("owned_view_destroyed_before_cleanup")
                    return release_view(tmux, owner)

                # Without the override a detached helper view may not survive until the caller enters it.
                tmux("new-session", "-d", "-t", source, "-s", "raw-view", "-x", "100", "-y", "30")
                time.sleep(0.5)
                raw = "raw-view" in tmux("list-sessions", "-F", "#{session_name}").split()
                result["detached_view_without_override_survives"] = raw
                if raw:
                    tmux("kill-session", "-t", "=raw-view:")
                baseline = sessions()

                owner = create_view(tmux, source, uuid.uuid4().hex)
                time.sleep(0.5)
                if owner["view"] not in sessions() or owner["destroy_unattached"] != value:
                    raise ValueError("owned_view_destroyed_before_entry")
                callback(owner)
                wait_for(lambda: where(caller_pid) == owner["view"], "callback_did_not_move_caller")
                if (tmux("display-message", "-p", "-t", owner["view"], "#{window_id}").strip() != targets[1]["window"]
                        or where(other_pid) != source
                        or tmux("display-message", "-p", "-t", source, "#{window_id}").strip() != first_window):
                    raise ValueError("other_client_or_original_selection_changed")
                result["callback_moves_caller_into_owned_view"] = True
                result["cleanup"] = return_and_release(owner)
                if result["cleanup"] != "removed" or sessions() != baseline or where(other_pid) != source:
                    raise ValueError("cleanup_changed_original")
                result["owned_view_survives_until_cleanup"] = True

                # The other client leaves the original after the route was chosen but before the callback.
                owner = create_view(tmux, source, uuid.uuid4().hex)
                tmux("switch-client", "-c", other_tty, "-t", elsewhere)
                wait_for(lambda: where(other_pid) == elsewhere, "other_client_not_moved")
                callback(owner)
                time.sleep(0.8)
                if where(caller_pid) != source or source not in sessions():
                    raise ValueError("callback_moved_caller_without_other_original_client")
                if release_view(tmux, owner) != "removed":
                    raise ValueError("held_view_not_removed")
                result["callback_holds_when_other_original_client_left"] = True
                tmux("switch-client", "-c", other_tty, "-t", source)
                wait_for(lambda: where(other_pid) == source, "other_client_not_restored")

                if (tmux("show-options", "-g", "-v", "destroy-unattached").strip() != value
                        or tmux("show-options", "-t", source, "-qv", "destroy-unattached").strip()
                        or windows(tmux, source) != sorted(target["window"] for target in targets)
                        or any(binding(tmux, source, target["window"], target["pane"]) != target for target in targets)):
                    raise ValueError("user_option_or_original_changed")
                result["global_and_original_options_and_panes_preserved"] = True

                # For comparison only: the same departure followed by an unguarded switch.
                owner = create_view(tmux, source, uuid.uuid4().hex)
                tmux("switch-client", "-c", other_tty, "-t", elsewhere)
                wait_for(lambda: where(other_pid) == elsewhere, "other_client_not_moved")
                tmux("switch-client", "-c", caller_tty, "-t", owner["view"])
                time.sleep(0.6)
                result["unguarded_switch_keeps_original"] = source in sessions()
                if not result["unguarded_switch_keeps_original"]:
                    result["unguarded_cleanup"] = release_view(tmux, owner)
                    if (result["unguarded_cleanup"] != "retained_source_missing"
                            or any(target["window"] not in windows(tmux, owner["view"]) for target in targets)):
                        raise ValueError("lost_original_did_not_retain_panes_in_view")
    finally:
        if socket.exists():
            try:
                tmux("kill-server")
            except subprocess.CalledProcessError:
                # destroy-unattached may already have ended the server once the fixture clients detached.
                pass
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new evidence file")
    report = {"schema_version": 1, "status": "unverified", "checks": {}, "fixture_pids": [],
              "tmux_version": subprocess.check_output(["tmux", "-V"], text=True).strip(),
              "source_sha256": {name: hashlib.sha256(Path(__file__).with_name(name).read_bytes()).hexdigest()
                                for name in ("view_destroy_unattached_probe.py", "grouped_window_probe.py")},
              "provider_submissions": 0, "user_configuration_changed": False, "product_implemented": False,
              "temporary_roots_removed": []}
    try:
        for value in VALUES:
            with tempfile.TemporaryDirectory(prefix="wmux-destroy-", dir="/tmp") as temporary:
                root = Path(temporary).resolve()
                report["temporary_roots_removed"].append(str(root))
                report["checks"][value] = exercise(root, value, report["fixture_pids"])
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    report["temporary_roots_removed"] = all(not Path(path).exists() for path in report["temporary_roots_removed"])
    try:
        wait_for(lambda: all(pid_absent(pid) for pid in report["fixture_pids"]), "owned_fixture_process_still_present", 4)
        report["fixture_processes_absent"] = True
        if "reason" not in report:
            report["status"] = "tmux_view_destroy_unattached_verified"
    except (OSError, ValueError) as error:
        report["fixture_processes_absent"] = False
        report.setdefault("reason", str(error))
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    raise SystemExit(main())
