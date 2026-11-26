#!/usr/bin/env python3
"""tmux 3.8+ shared pane selection: move only when no other client's input target changes; owned server only."""
import argparse
import fcntl
import hashlib
import json
import os
from pathlib import Path
import shlex
import struct
import subprocess
import sys
import tempfile
import termios
import time

from grouped_window_probe import SHARED_PANE_FROM, binding, release_view, server_version, session_info, view_route, windows
from popup_probe import clients, private_json, private_text, tmux_for

SOURCES = ("shared_pane_probe.py", "grouped_window_probe.py")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new evidence file")
    binary = str(Path(args.binary).resolve(strict=True))
    here = Path(__file__).resolve().parent
    report = {"schema_version": 1, "status": "unverified", "checks": {}, "model_calls": 0, "provider_submissions": 0,
              "isolated_server": True, "user_configuration_changed": False, "product_implemented": False,
              "tmux_version": subprocess.check_output(["tmux", "-V"], text=True).strip(),
              "source_sha256": {name: hashlib.sha256((here / name).read_bytes()).hexdigest() for name in SOURCES}}
    processes, masters, buffers = [], [], {}
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    with tempfile.TemporaryDirectory(prefix="wmux-shared-", dir="/tmp") as temporary:
        directory = Path(temporary)
        report["temporary_root"] = str(directory)
        tmux = tmux_for(directory)
        script, input_script = str(here / "grouped_window_probe.py"), str(here / "popup_probe.py")

        def drain():
            for fd in masters:
                while True:
                    try:
                        part = os.read(fd, 65536)
                        if not part:
                            break
                        buffers[fd] = (buffers.get(fd, b"") + part)[-200000:]
                    except (OSError, BlockingIOError):
                        break

        def wait(check, reason, seconds=15):
            deadline = time.monotonic() + seconds
            while time.monotonic() < deadline:
                drain()
                result = check()
                if result:
                    return result
                time.sleep(.04)
            raise ValueError(reason)

        def attach(session, flags):
            master, slave = os.openpty()
            fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 38, 120, 0, 0))

            def setup():
                os.setsid()
                fcntl.ioctl(slave, termios.TIOCSCTTY, 0)
            process = subprocess.Popen(["tmux", "-S", str(directory / "tmux.sock"), "attach-session", "-t", session, "-f", flags],
                                       stdin=slave, stdout=slave, stderr=slave, preexec_fn=setup, env=env)
            os.close(slave)
            os.set_blocking(master, False)
            masters.append(master)
            processes.append(process)
            return process, master

        def latest():
            path = directory / "latest.json"
            return json.loads(path.read_text()) if path.exists() else {}

        def manifest():
            return json.loads((directory / "manifest.json").read_text())

        def context(process, fd):
            path = directory / ("context-" + str(process.pid) + ".json")
            old = json.loads(path.read_text())["observed_ns"] if path.exists() else None
            os.write(fd, b"\x02q")
            return wait(lambda: json.loads(path.read_text()) if path.exists() and json.loads(path.read_text())["observed_ns"] != old else None,
                        "fresh_client_context_missing")

        def where():
            """Physical input target of each client, observed from a key pressed in that client."""
            seen = {"caller": context(caller, caller_fd)}
            if other.poll() is None:
                seen["other"] = context(other, other_fd)
            return {name: (row["session"], row["window"], row["pane"]) for name, row in seen.items()}

        def popup():
            old = latest().get("launch_id")
            for fd in masters:
                buffers[fd] = b""
            os.write(caller_fd, b"\x02p")
            wait(lambda: latest().get("launch_id") != old and latest().get("phase") == "started", "popup_not_started")
            wait(lambda: "관제탑".encode() in buffers.get(caller_fd, b"") and "합성 대상".encode() in buffers.get(caller_fd, b""),
                 "popup_not_ready")
            time.sleep(.2)
            if any("관제탑".encode() in buffers.get(fd, b"") for fd in masters if fd != caller_fd):
                raise ValueError("popup_reached_other_client")

        def choose(index):
            popup()
            os.write(caller_fd, b"\x1b[B" * index + b"\r")
            return wait(lambda: latest() if latest().get("phase") == "finished" else None, "popup_not_finished")

        def recorded(tag):
            path = directory / ("input-" + tag + ".json")
            return json.loads(path.read_text()) if path.exists() else []

        def typed(fd, text, tag, count):
            os.write(fd, text.encode() + b"\r")
            values = wait(lambda: recorded(tag) if len(recorded(tag)) == count else None, "input_" + text + "_missing")
            if values[-1] != text:
                raise ValueError("input_" + text + "_misdirected")

        def selected(window):
            return tmux("display-message", "-p", "-t", original + ":" + window, "#{pane_id}").strip()

        def held(result, before, reason="shared_pane_target_window_shown_by_other_client"):
            if result.get("outcome") != reason or result.get("pane_mode") != "shared":
                raise ValueError("shared_move_not_held")
            if where() != before:
                raise ValueError("held_move_changed_a_client")

        try:
            native = []
            for index, tag in enumerate("ABCD"):
                command = [sys.executable, "-B", input_script, "--input", tag, "--directory", str(directory)]
                if index == 0:
                    result = tmux("new-session", "-d", "-s", "source", "-x", "120", "-y", "38", "-P", "-F",
                                  "#{session_id}|#{window_id}|#{pane_id}", *command)
                elif index == 1:
                    result = tmux("new-window", "-d", "-t", original + ":", "-P", "-F", "#{session_id}|#{window_id}|#{pane_id}", *command)
                else:
                    result = tmux("split-window", "-d", "-t", native[1 if index == 2 else 0]["pane"], "-P", "-F",
                                  "#{session_id}|#{window_id}|#{pane_id}", *command)
                session, window, pane = result.strip().split("|")
                if index == 0:
                    original = session
                native.append(binding(tmux, session, window, pane))
            version = server_version(tmux)
            report["server_version"] = ".".join(map(str, version))
            if version < SHARED_PANE_FROM:
                raise ValueError("shared_pane_mode_requires_tmux_3_8")
            A, B, C, D = native
            W0, W1 = A["window"], B["window"]
            original_windows = windows(tmux, original)
            tmux("set-option", "-g", "status", "off")
            tmux("set-option", "-g", "window-size", "latest")
            # tmux 3.8 accepts the removed flag without error; the candidate must not rely on it.
            caller, caller_fd = attach(original, "active-pane")
            other, other_fd = attach(original, "ignore-size")
            wait(lambda: len(clients(tmux)) == 2, "two_clients_not_ready")
            if "active-pane" in clients(tmux)[caller.pid]["flags"].split(","):
                raise ValueError("active_pane_flag_still_present")
            report["checks"]["removed_flag_accepted_but_absent"] = True
            keys = [("tower", "auth", ""), ("session", "auth", "auth-claude"), ("session", "auth", "auth-codex"),
                    ("tower", "research", "")]
            private_json(directory / "manifest.json", {"binary": binary, "original": original, "caller_pid": caller.pid,
                                                        "targets": [{"key": key, "binding": target} for key, target in zip(keys, native)]})
            common = [sys.executable, "-B", script, "--directory", str(directory), "--caller-pid", "#{client_pid}",
                      "--session", "#{session_id}", "--window", "#{window_id}", "--pane", "#{pane_id}"]
            context_command = shlex.join(common + ["--mode", "context"])
            private_text(directory / "bindings.conf",
                         "bind-key -T prefix p {\n run-shell " + shlex.quote(shlex.join(common + ["--mode", "launch"])) +
                         "\n source-file -q " + shlex.quote(str(directory / "route.conf")) +
                         "\n run-shell " + shlex.quote(shlex.join(common + ["--mode", "observe"])) + "\n}\n" +
                         "bind-key -T prefix q run-shell " + shlex.quote(context_command) + "\n" +
                         "bind-key -T prefix u switch-client -t " + shlex.quote(original) + "\n")
            tmux("source-file", str(directory / "bindings.conf"))
            wait(lambda: "WMUX_A>" in tmux("capture-pane", "-p", "-t", A["pane"]), "source_not_ready")

            start = where()
            if start != {"caller": (original, W0, A["pane"]), "other": (original, W0, A["pane"])}:
                raise ValueError("fixture_start_unexpected")
            held(choose(3), start)
            if "owner" in manifest() or selected(W0) != A["pane"]:
                raise ValueError("held_same_window_changed_state")
            report["checks"]["same_window_held_while_other_client_shows_it"] = True

            result = choose(2)
            owner = manifest().get("owner")
            if (result.get("outcome") != "callback_finished_unconfirmed" or result.get("route_kind") != "create_view"
                    or not owner or where() != {"caller": (owner["view"], W1, C["pane"]), "other": (original, W0, A["pane"])}):
                raise ValueError("unshown_window_move_not_observed")
            typed(caller_fd, "CALLER_C", "C", 1)
            typed(other_fd, "OTHER_A", "A", 1)
            if tmux("display-message", "-p", "-t", original, "#{window_id}").strip() != W0:
                raise ValueError("original_session_window_changed")
            report["checks"]["window_nobody_else_shows_moves_caller_only"] = {
                "route_kind": "create_view", "target_window_selection_now": "caller_target",
                "note": "shared selection of the target window now points at the caller's pane; no other client showed it"}

            result = choose(0)
            if (result.get("outcome") != "callback_finished_unconfirmed" or result.get("route_kind") != "owned_view"
                    or where() != {"caller": (owner["view"], W0, A["pane"]), "other": (original, W0, A["pane"])}):
                raise ValueError("already_selected_move_not_observed")
            report["checks"]["already_selected_pane_moves_even_when_shown"] = True

            # The other user switches to the window the caller left; its selection is the caller's last pane.
            tmux("select-window", "-t", original + ":" + W1)
            before = where()
            if before != {"caller": (owner["view"], W0, A["pane"]), "other": (original, W1, C["pane"])}:
                raise ValueError("fixture_other_switch_unexpected")
            held(choose(1), before)
            if selected(W1) != C["pane"]:
                raise ValueError("held_move_changed_shared_selection")
            typed(other_fd, "OTHER_STILL_C", "C", 2)
            report["checks"]["inactive_pane_in_window_shown_by_other_client_held"] = True

            # Preflight passes while nobody shows the window; the native callback must re-check at move time.
            tmux("select-window", "-t", original + ":" + W0)
            row = dict(clients(tmux)[caller.pid], session_name=session_info(tmux, owner["view"])["name"])
            if row["session"] != owner["view"]:
                raise ValueError("caller_not_in_view")
            private_text(directory / "guard.conf", view_route(row, owner, B, "shared") + "run-shell " + shlex.quote(context_command) + "\n")
            tmux("bind-key", "r", "source-file", str(directory / "guard.conf"))
            tmux("select-window", "-t", original + ":" + W1)
            before = where()
            path = directory / ("context-" + str(caller.pid) + ".json")
            stamp = json.loads(path.read_text())["observed_ns"]
            os.write(caller_fd, b"\x02r")
            wait(lambda: json.loads(path.read_text())["observed_ns"] != stamp, "native_guard_queue_stalled")
            if where() != before or selected(W1) != C["pane"]:
                raise ValueError("native_guard_moved_a_client")
            # Control: the same callback moves the caller once the other client leaves that window.
            tmux("select-window", "-t", original + ":" + W0)
            stamp = json.loads(path.read_text())["observed_ns"]
            os.write(caller_fd, b"\x02r")
            wait(lambda: json.loads(path.read_text())["observed_ns"] != stamp, "native_guard_control_stalled")
            if where() != {"caller": (owner["view"], W1, B["pane"]), "other": (original, W0, A["pane"])}:
                raise ValueError("native_guard_control_did_not_move_caller")
            result = choose(0)
            if result.get("outcome") != "callback_finished_unconfirmed" or where()["caller"] != (owner["view"], W0, A["pane"]):
                raise ValueError("caller_not_returned_to_tower")
            report["checks"]["native_callback_rechecks_viewers_after_preflight"] = {"held_while_shown": True,
                                                                                 "moves_once_unshown": True}

            tmux("detach-client", "-t", clients(tmux)[other.pid]["name"])
            other.wait(timeout=3)
            os.write(caller_fd, b"\x02u")
            wait(lambda: clients(tmux).get(caller.pid, {}).get("session") == original, "caller_did_not_leave_view")
            result = choose(3)
            if (result.get("route_kind") != "same_window" or result.get("previous_view_cleanup") != "removed"
                    or where() != {"caller": (original, W0, D["pane"])}):
                raise ValueError("sole_client_same_window_move_not_observed")
            typed(caller_fd, "SOLE_D", "D", 1)
            result = choose(1)
            if result.get("route_kind") != "single_window" or where() != {"caller": (original, W1, B["pane"])}:
                raise ValueError("sole_client_window_move_not_observed")
            typed(caller_fd, "SOLE_B", "B", 1)
            if "owner" in manifest() or owner["view"] in tmux("list-sessions", "-F", "#{session_id}").splitlines():
                raise ValueError("sole_client_created_view")
            report["checks"]["sole_client_moves_directly_in_same_and_other_window"] = True

            if (windows(tmux, original) != original_windows
                    or any(binding(tmux, original, item["window"], item["pane"]) != item for item in native)):
                raise ValueError("original_panes_changed")
            if recorded("A") != ["OTHER_A"]:
                raise ValueError("unexpected_input_reached_source")
            report["checks"]["panes_and_processes_preserved"] = True
            report["status"] = "tmux_shared_pane_policy_verified"
        except (ValueError, OSError, subprocess.SubprocessError) as error:
            report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
            report["last_launch"] = {key: value for key, value in latest().items() if key in ("outcome", "route_kind", "pane_mode", "phase")}
        finally:
            try:
                tmux("kill-server")
                report["fixture_server_stopped"] = True
            except (OSError, subprocess.SubprocessError):
                report["fixture_server_stopped"] = False
            drain()
            for fd in masters:
                os.close(fd)
            for process in processes:
                try:
                    process.wait(timeout=2)
                except subprocess.TimeoutExpired:
                    process.terminate()
                    process.wait(timeout=3)
            report["owned_clients_stopped"] = all(process.poll() is not None for process in processes)
    report["temporary_root_removed"] = not Path(report.pop("temporary_root")).exists()
    if not (report["fixture_server_stopped"] and report["owned_clients_stopped"] and report["temporary_root_removed"]):
        report["status"] = "unverified"
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    sys.exit(main())
