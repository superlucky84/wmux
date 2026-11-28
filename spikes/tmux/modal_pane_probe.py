#!/usr/bin/env python3
"""Floating (tmux 3.7+) and modal (3.8+) panes as move targets; owned server, synthetic panes, no provider."""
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

from grouped_window_probe import SHARED_PANE_FROM, binding, server_version, session_info, view_route, windows
from popup_probe import clients, private_json, private_text, tmux_for

SOURCES = ("modal_pane_probe.py", "grouped_window_probe.py")
FLOATING_FROM = (3, 7)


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
              "binary_sha256": hashlib.sha256(Path(binary).read_bytes()).hexdigest(),
              "source_sha256": {name: hashlib.sha256((here / name).read_bytes()).hexdigest() for name in SOURCES}}
    processes, masters, buffers = [], [], {}
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    with tempfile.TemporaryDirectory(prefix="wmux-modal-", dir="/tmp") as temporary:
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
            seen = {"caller": context(caller, caller_fd), "other": context(other, other_fd)}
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

        def active(window):
            return tmux("display-message", "-p", "-t", original + ":" + window, "#{pane_id}").strip()

        def modal(window):
            return tmux("display-message", "-p", "-t", original + ":" + window, "#{window_modal_pane}").strip()

        def pane(command_args, tag=None):
            """A synthetic input pane (tags A-E record what is typed), or a plain process when no input is expected."""
            command = ([sys.executable, "-B", input_script, "--input", tag, "--directory", str(directory)] if tag
                       else ["/bin/sleep", "600"])
            session, window, pane_id = tmux(*command_args, "-P", "-F", "#{session_id}|#{window_id}|#{pane_id}",
                                            *command).strip().split("|")
            return binding(tmux, session, window, pane_id)

        def targets(items):
            keys = [("tower", "auth", ""), ("session", "auth", "auth-claude"), ("session", "auth", "auth-codex"),
                    ("tower", "research", "")]
            state = manifest() if (directory / "manifest.json").exists() else {
                "binary": binary, "original": original, "caller_pid": caller.pid}
            state["targets"] = [{"key": key, "binding": item} for key, item in zip(keys, items)]
            private_json(directory / "manifest.json", state)

        def guard(target, mode):
            """Prepare the native callback now (preflight state), fire it later with prefix r."""
            owner = manifest()["owner"]
            row = dict(clients(tmux)[caller.pid], session_name=session_info(tmux, owner["view"])["name"])
            private_text(directory / "guard.conf", view_route(row, owner, target, mode) + "run-shell " + shlex.quote(context_command) + "\n")
            tmux("bind-key", "r", "source-file", str(directory / "guard.conf"))

        def fire():
            path = directory / ("context-" + str(caller.pid) + ".json")
            stamp = json.loads(path.read_text())["observed_ns"]
            os.write(caller_fd, b"\x02r")
            wait(lambda: json.loads(path.read_text())["observed_ns"] != stamp, "native_guard_queue_stalled")

        try:
            A = pane(["new-session", "-d", "-s", "source", "-x", "120", "-y", "38"], "A")
            original = tmux("display-message", "-p", "-t", A["pane"], "#{session_id}").strip()
            version = server_version(tmux)
            report["server_version"] = ".".join(map(str, version))
            if version < FLOATING_FROM:
                raise ValueError("floating_panes_require_tmux_3_7")
            B = pane(["new-window", "-d", "-t", original + ":"], "B")
            C = pane(["split-window", "-d", "-t", B["pane"]], "C")
            T = pane(["new-window", "-d", "-t", original + ":"])
            D = pane(["new-pane", "-d", "-t", T["pane"]], "D")
            W0, W1, W2 = A["window"], B["window"], T["window"]
            if (tmux("display-message", "-p", "-t", D["pane"], "#{pane_floating_flag}|#{window_id}").strip() != "1|" + W2
                    or active(W2) != T["pane"] or active(W1) != B["pane"]):
                raise ValueError("fixture_floating_pane_unexpected")
            original_windows = windows(tmux, original)
            tmux("set-option", "-g", "status", "off")
            tmux("set-option", "-g", "window-size", "latest")
            caller, caller_fd = attach(original, "active-pane")
            other, other_fd = attach(original, "ignore-size")
            wait(lambda: len(clients(tmux)) == 2, "two_clients_not_ready")
            mode = "client" if "active-pane" in clients(tmux)[caller.pid]["flags"].split(",") else "shared"
            report["pane_mode"] = mode
            if (mode == "shared") != (version >= SHARED_PANE_FROM):
                raise ValueError("pane_mode_does_not_match_version")
            targets([A, B, C, D])
            common = [sys.executable, "-B", script, "--directory", str(directory), "--caller-pid", "#{client_pid}",
                      "--session", "#{session_id}", "--window", "#{window_id}", "--pane", "#{pane_id}"]
            context_command = shlex.join(common + ["--mode", "context"])
            private_text(directory / "bindings.conf",
                         "bind-key -T prefix p {\n run-shell " + shlex.quote(shlex.join(common + ["--mode", "launch"])) +
                         "\n source-file -q " + shlex.quote(str(directory / "route.conf")) +
                         "\n run-shell " + shlex.quote(shlex.join(common + ["--mode", "observe"])) + "\n}\n" +
                         "bind-key -T prefix q run-shell " + shlex.quote(context_command) + "\n")
            tmux("source-file", str(directory / "bindings.conf"))
            wait(lambda: "WMUX_A>" in tmux("capture-pane", "-p", "-t", A["pane"]), "source_not_ready")
            if where() != {"caller": (original, W0, A["pane"]), "other": (original, W0, A["pane"])}:
                raise ValueError("fixture_start_unexpected")

            result = choose(3)
            owner = manifest().get("owner")
            if (result.get("outcome") != "callback_finished_unconfirmed" or result.get("route_kind") != "create_view"
                    or not owner or where() != {"caller": (owner["view"], W2, D["pane"]), "other": (original, W0, A["pane"])}):
                raise ValueError("floating_pane_move_not_observed")
            typed(caller_fd, "CALLER_D", "D", 1)
            typed(other_fd, "OTHER_A", "A", 1)
            report["checks"]["floating_pane_target_moves_caller_only"] = {"route_kind": "create_view", "pane_mode": mode}

            result = choose(0)
            if result.get("route_kind") != "owned_view" or where()["caller"] != (owner["view"], W0, A["pane"]):
                raise ValueError("caller_not_returned_to_tower")

            if version < SHARED_PANE_FROM:
                # No modal panes before 3.8: the unknown variable expands to empty and must not block the callback.
                guard(C, mode)
                fire()
                if where() != {"caller": (owner["view"], W1, C["pane"]), "other": (original, W0, A["pane"])}:
                    raise ValueError("modal_check_blocked_without_modal_support")
                report["checks"]["modal_check_passes_where_modal_panes_do_not_exist"] = True
            else:
                M = pane(["new-pane", "-O", "-d", "-t", B["pane"]], "E")
                if (modal(W1) != M["pane"] or active(W1) != M["pane"]
                        or tmux("display-message", "-p", "-t", M["pane"], "#{pane_modal_flag}").strip() != "1"):
                    raise ValueError("fixture_modal_pane_unexpected")
                select = subprocess.run(["tmux", "-S", str(directory / "tmux.sock"), "select-pane", "-t", B["pane"]],
                                        capture_output=True, text=True, timeout=5)
                if select.returncode != 0 or select.stderr.strip() or active(W1) != M["pane"]:
                    raise ValueError("modal_select_pane_behavior_changed")
                report["checks"]["select_pane_to_other_pane_is_ignored_without_error"] = {
                    "exit_code": 0, "window_selection_stayed_on_modal_pane": True}

                before = where()
                result = choose(1)
                if result.get("outcome") != "target_window_has_modal_pane" or where() != before or active(W1) != M["pane"]:
                    raise ValueError("move_under_modal_pane_not_held")
                report["checks"]["other_pane_of_modal_window_held_before_route"] = True

                targets([A, B, M, D])
                result = choose(2)
                if (result.get("outcome") != "callback_finished_unconfirmed"
                        or where() != {"caller": (owner["view"], W1, M["pane"]), "other": (original, W0, A["pane"])}):
                    raise ValueError("modal_pane_itself_not_reachable")
                typed(caller_fd, "CALLER_M", "E", 1)
                report["checks"]["modal_pane_itself_moves_caller_only"] = True
                result = choose(0)
                if where()["caller"] != (owner["view"], W0, A["pane"]):
                    raise ValueError("caller_not_returned_to_tower")

                # The route is prepared with no modal pane; one opens before the callback runs.
                tmux("kill-pane", "-t", M["pane"])
                wait(lambda: modal(W1) == "" and active(W1) == B["pane"], "modal_pane_not_closed")
                targets([A, B, C, D])
                guard(C, mode)
                late = pane(["new-pane", "-O", "-d", "-t", B["pane"]])
                before = where()
                fire()
                if where() != before or active(W1) != late["pane"]:
                    raise ValueError("native_guard_moved_under_modal_pane")
                tmux("kill-pane", "-t", late["pane"])
                wait(lambda: modal(W1) == "", "late_modal_pane_not_closed")
                fire()
                if where() != {"caller": (owner["view"], W1, C["pane"]), "other": (original, W0, A["pane"])}:
                    raise ValueError("native_guard_control_did_not_move_caller")
                report["checks"]["native_callback_rechecks_modal_pane_after_preflight"] = {
                    "held_while_modal_open": True, "moves_once_closed": True}

            typed(caller_fd, "CALLER_C", "C", 1)
            if (windows(tmux, original) != original_windows
                    or any(binding(tmux, original, item["window"], item["pane"]) != item for item in (A, B, C, D, T))):
                raise ValueError("original_panes_changed")
            if recorded("A") != ["OTHER_A"] or recorded("B"):
                raise ValueError("unexpected_input_reached_other_pane")
            report["checks"]["panes_and_processes_preserved"] = True
            report["status"] = "tmux_floating_modal_pane_targets_verified"
        except (ValueError, OSError, subprocess.SubprocessError) as error:
            report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
            report["last_launch"] = {key: value for key, value in latest().items()
                                     if key in ("outcome", "route_kind", "pane_mode", "phase", "intent", "target_pane")}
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
