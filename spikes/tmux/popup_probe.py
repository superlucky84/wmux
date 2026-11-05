#!/usr/bin/env python3
"""Phase 0: real tmux popup and two owned PTY clients; synthetic input only."""
import argparse
import fcntl
import json
import os
from pathlib import Path
import re
import shlex
import signal
import struct
import subprocess
import sys
import tempfile
import termios
import time
import uuid


def private_json(path, value):
    temporary = path.with_suffix(".new")
    fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as stream:
        json.dump(value, stream, ensure_ascii=False)
        stream.write("\n")
    temporary.replace(path)


def private_text(path, value):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as stream:
        stream.write(value)


def route_command(caller, target):
    if (type(caller.get("pid")) is not int or caller["pid"] <= 1
            or type(target.get("pid")) is not int or target["pid"] <= 1
            or not re.fullmatch(r"\d+", caller.get("created", ""))
            or not re.fullmatch(r"%\d+", target.get("pane", ""))):
        raise ValueError("native_callback_identity_invalid")
    checks = ["#{==:#{client_pid}," + str(caller["pid"]) + "}",
              "#{==:#{client_created}," + caller["created"] + "}",
              "#{m:*active-pane*,#{client_flags}}", "#{==:#{pane_pid}," + str(target["pid"]) + "}",
              "#{==:#{pane_dead},0}"]
    condition = checks[-1]
    for check in reversed(checks[:-1]):
        condition = "#{&&:" + check + "," + condition + "}"
    return "if-shell -F -t " + target["pane"] + " " + shlex.quote(condition) + " " + shlex.quote("select-pane -t " + target["pane"]) + " ''\n"


def intent_key(intent):
    if not isinstance(intent, dict) or intent.get("schema_version") != 1:
        raise ValueError("picker_schema_unknown")
    kind = intent.get("kind")
    if kind == "cancel" and set(intent) == {"schema_version", "kind"}:
        return None
    expected = {"schema_version", "kind", "tower_id"}
    if kind == "session":
        expected.add("session_id")
    if kind not in ("tower", "session") or set(intent) != expected:
        raise ValueError("picker_fields_unknown")
    return (kind, intent.get("tower_id"), intent.get("session_id", ""))


def tmux_for(directory):
    def command(*args, timeout=10):
        return subprocess.check_output(["tmux", "-S", str(directory / "tmux.sock"), "-f", "/dev/null", *args],
                                       text=True, stderr=subprocess.PIPE, timeout=timeout)
    return command


CLIENT_FORMAT = "#{client_pid}|#{client_name}|#{client_created}|#{session_id}|#{pane_id}|#{client_flags}"


def clients(tmux):
    rows = {}
    for line in tmux("list-clients", "-F", CLIENT_FORMAT).splitlines():
        pid, name, created, session, pane, flags = line.split("|", 5)
        rows[int(pid)] = dict(pid=int(pid), name=name, created=created, session=session, pane=pane, flags=flags)
    return rows


def pane_binding(tmux, pane):
    value = tmux("display-message", "-p", "-t", pane, "#{pane_id}|#{pane_pid}|#{session_id}|#{window_id}").strip()
    pane_id, pid, session, window = value.split("|")
    start = subprocess.check_output(["ps", "-p", pid, "-o", "lstart="], text=True, timeout=3).strip()
    return dict(pane=pane_id, pid=int(pid), start=start, session=session, window=window)


def launch(directory, caller_pid, source_pane):
    manifest = json.loads((directory / "manifest.json").read_text())
    tmux = tmux_for(directory)
    token = uuid.uuid4().hex
    run = directory / ("popup-" + token)
    run.mkdir(mode=0o700)
    report = {"launch_id": token, "phase": "started", "caller_pid": caller_pid}
    latest = directory / "latest.json"
    route = directory / ("route-" + str(caller_pid) + ".conf")
    private_text(route, "# no navigation selected\n")
    try:
        before = clients(tmux)
        if caller_pid not in manifest["client_pids"] or caller_pid not in before:
            raise ValueError("calling_client_not_fixture")
        caller = before[caller_pid]
        if source_pane not in {row["binding"]["pane"] for row in manifest["targets"]}:
            raise ValueError("calling_pane_not_fixture")
        caller["pane"] = source_pane
        if "active-pane" not in caller["flags"].split(","):
            raise ValueError("calling_client_independent_pane_flag_missing")
        report["before"] = before
        private_json(latest, report)
        result = run / "intent.json"
        tmux("display-popup", "-E", "-c", caller["name"], "-w", "90%", "-h", "85%",
             manifest["binary"], "--picker-result", str(result), timeout=60)
        if not result.is_file() or result.is_symlink() or result.stat().st_mode & 0o777 != 0o600:
            raise ValueError("picker_result_missing_or_not_private")
        intent = json.loads(result.read_text())
        key = intent_key(intent)
        report["intent"] = intent
        if key is None:
            report["outcome"] = "cancelled"
        else:
            matches = [row["binding"] for row in manifest["targets"] if tuple(row["key"]) == key]
            if len(matches) != 1:
                raise ValueError("picker_target_unknown")
            current = clients(tmux).get(caller_pid)
            if (not current or any(current[field] != caller[field] for field in ("pid", "name", "created", "session"))
                    or "active-pane" not in current["flags"].split(",")):
                raise ValueError("calling_client_changed")
            expected = matches[0]
            try:
                actual = pane_binding(tmux, expected["pane"])
            except (OSError, subprocess.SubprocessError):
                raise ValueError("target_missing") from None
            if actual != expected:
                raise ValueError("target_replaced")
            private_text(route, route_command(caller, expected))
            report["outcome"] = "callback_ready"
            report["target_pane"] = expected["pane"]
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        report["outcome"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    report["phase"] = "route_ready"
    private_json(latest, report)


def observe(directory, caller_pid):
    path = directory / "latest.json"
    report = json.loads(path.read_text())
    if report["caller_pid"] != caller_pid:
        return
    report["after"] = clients(tmux_for(directory))
    if report["outcome"] == "callback_ready":
        report["outcome"] = "moved"
    report["phase"] = "finished"
    private_json(path, report)


def synthetic_input(directory, tag):
    import readline  # Native line editing; no provider or real shell command is submitted.
    readline.parse_and_bind("bind -e" if "libedit" in (readline.__doc__ or "") else "set editing-mode emacs")
    values = []
    while True:
        try:
            values.append(input("WMUX_" + tag + "> "))
        except EOFError:
            return
        private_json(directory / ("input-" + tag + ".json"), values)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary")
    parser.add_argument("--output")
    parser.add_argument("--launch", action="store_true")
    parser.add_argument("--observe", action="store_true")
    parser.add_argument("--context", action="store_true")
    parser.add_argument("--source-pane")
    parser.add_argument("--caller-pid", type=int)
    parser.add_argument("--directory")
    parser.add_argument("--input", choices=list("ABCDE"))
    args = parser.parse_args()
    if args.input:
        synthetic_input(Path(args.directory), args.input)
        return 0
    if args.launch:
        launch(Path(args.directory), args.caller_pid, args.source_pane)
        return 0
    if args.observe:
        observe(Path(args.directory), args.caller_pid)
        return 0
    if args.context:
        private_json(Path(args.directory) / ("context-" + str(args.caller_pid) + ".json"),
                     {"pane": args.source_pane, "observed_ns": time.time_ns()})
        return 0
    if not args.binary or not args.output:
        parser.error("--binary and --output are required")
    binary = str(Path(args.binary).resolve(strict=True))
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    report = {"schema_version": 1, "status": "unverified", "model_submissions": 0,
              "isolated_server": True, "global_configuration_changed": False, "checks": {}}
    processes, masters, buffers = [], [], {}
    with tempfile.TemporaryDirectory(prefix="wmux-popup-", dir="/tmp") as temporary:
        directory = Path(temporary)
        tmux = tmux_for(directory)
        executable = str(Path(__file__).resolve())

        def drain():
            for fd in masters:
                while True:
                    try:
                        part = os.read(fd, 65536)
                        if not part:
                            break
                        buffers[fd] = (buffers.get(fd, b"") + part)[-200000:]
                    except (BlockingIOError, OSError):
                        break

        def wait(check, reason, seconds=15):
            deadline = time.monotonic() + seconds
            while time.monotonic() < deadline:
                drain()
                value = check()
                if value:
                    return value
                time.sleep(.05)
            raise ValueError(reason)

        def attach(flags):
            master, slave = os.openpty()
            fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 38, 120, 0, 0))
            def session():
                os.setsid()
                fcntl.ioctl(slave, termios.TIOCSCTTY, 0)
            command = ["tmux", "-S", str(directory / "tmux.sock"), "attach-session", "-t", "fixture", "-f", flags]
            process = subprocess.Popen(command, stdin=slave, stdout=slave, stderr=slave, env=env, preexec_fn=session)
            os.close(slave)
            os.set_blocking(master, False)
            masters.append(master)
            processes.append(process)
            return process, master

        def latest():
            try:
                return json.loads((directory / "latest.json").read_text())
            except (OSError, ValueError):
                return {}

        def popup():
            old = latest().get("launch_id")
            buffers[caller_fd] = b""
            buffers[other_fd] = b""
            os.write(caller_fd, b"\x02p")
            wait(lambda: latest().get("launch_id") != old and latest().get("phase") == "started", "popup_launch_not_observed")
            wait(lambda: "관제탑".encode() in buffers.get(caller_fd, b""), "popup_ui_not_rendered")
            if "관제탑".encode() in buffers.get(other_fd, b""):
                raise ValueError("popup_visible_on_other_client")

        def finish_popup(keys):
            os.write(caller_fd, keys)
            return wait(lambda: latest() if latest().get("phase") == "finished" else None, "popup_did_not_finish")

        def client_pane(process, master):
            path = directory / ("context-" + str(process.pid) + ".json")
            old = json.loads(path.read_text()).get("observed_ns") if path.exists() else None
            os.write(master, b"\x02q")
            def current():
                value = json.loads(path.read_text()) if path.exists() else {}
                return value if value.get("observed_ns") != old and value.get("pane") else None
            return wait(current, "client_context_not_observed")["pane"]

        def cursor():
            return tmux("display-message", "-p", "-t", panes[0], "#{cursor_x}|#{cursor_y}").strip()

        def draft(index):
            value = "한글 초안 " + str(index) + " " + uuid.uuid4().hex[:8]
            os.write(caller_fd, value.encode())
            wait(lambda: value in tmux("capture-pane", "-p", "-t", panes[0]), "synthetic_draft_not_visible")
            os.write(caller_fd, b"\x01")  # Move to the start before opening the popup.
            time.sleep(.15)
            return value

        def submit_expected(prefix, value, count):
            os.write(caller_fd, prefix.encode() + b"\x05\r")
            def recorded():
                path = directory / "input-A.json"
                return json.loads(path.read_text()) if path.exists() else []
            values = wait(lambda: recorded() if len(recorded()) >= count else None, "draft_submission_not_observed")
            if values[-1] != prefix + value:
                raise ValueError("draft_or_cursor_not_preserved")

        try:
            report["tmux_version"] = subprocess.check_output(["tmux", "-V"], text=True).strip()
            panes = []
            for index, tag in enumerate("ABCDE"):
                command = [sys.executable, executable, "--input", tag, "--directory", str(directory)]
                if index == 0:
                    pane = tmux("new-session", "-d", "-s", "fixture", "-x", "120", "-y", "38", "-P", "-F", "#{pane_id}", *command).strip()
                else:
                    pane = tmux("split-window", "-d", "-t", panes[0], "-P", "-F", "#{pane_id}", *command).strip()
                panes.append(pane)
                tmux("select-layout", "-t", "fixture", "tiled")
            tmux("set-option", "-g", "status", "off")
            catalog = tmux("list-commands")
            report["native_commands_available"] = {name: name + " " in catalog for name in ("display-popup", "switch-client")}
            tmux("set-option", "-g", "window-size", "latest")
            tmux("select-pane", "-t", panes[0])
            caller, caller_fd = attach("active-pane")
            other, other_fd = attach("ignore-size")
            wait(lambda: len(clients(tmux)) == 2, "two_clients_not_attached")
            keys = [("tower", "auth", ""), ("session", "auth", "auth-claude"),
                    ("session", "auth", "auth-codex"), ("tower", "research", ""),
                    ("session", "research", "research-agy")]
            manifest = {"binary": binary, "client_pids": [caller.pid, other.pid],
                        "targets": [{"key": key, "binding": pane_binding(tmux, pane)} for key, pane in zip(keys, panes)]}
            private_json(directory / "manifest.json", manifest)
            common = [sys.executable, executable, "--directory", str(directory), "--caller-pid", "#{client_pid}"]
            launcher = shlex.join(common + ["--launch", "--source-pane", "#{pane_id}"])
            observer = shlex.join(common + ["--observe"])
            context = shlex.join(common + ["--context", "--source-pane", "#{pane_id}"])
            configuration = ("bind-key -T prefix p {\n run-shell " + shlex.quote(launcher) +
                "\n source-file -q -F " + shlex.quote(str(directory / "route-#{client_pid}.conf")) +
                "\n run-shell " + shlex.quote(observer) + "\n}\n" +
                "bind-key -T prefix q run-shell " + shlex.quote(context) + "\n")
            private_text(directory / "bindings.conf", configuration)
            tmux("source-file", str(directory / "bindings.conf"))
            wait(lambda: "WMUX_A>" in tmux("capture-pane", "-p", "-t", panes[0]), "source_not_ready")

            value = draft(1)
            position = cursor()
            popup()
            result = finish_popup(b"\x1b")
            if result.get("outcome") != "cancelled" or cursor() != position:
                raise ValueError("popup_cancel_changed_source")
            submit_expected("X", value, 1)
            report["checks"]["cancel_preserves_cursor_and_draft"] = True

            value = draft(2)
            position = cursor()
            popup()
            result = finish_popup(b"\x1b[B\r")
            if result.get("outcome") != "moved" or result.get("target_pane") != panes[1] or cursor() != position:
                raise ValueError("session_selection_not_client_scoped")
            selected_caller = client_pane(caller, caller_fd)
            selected_other = client_pane(other, other_fd)
            if selected_caller != panes[1] or selected_other != panes[0]:
                raise ValueError("other_client_selection_changed")
            result["native_context_panes"] = {"caller": selected_caller, "other": selected_other}
            os.write(caller_fd, b"WMUX_B_ONLY\r")
            target_input = directory / "input-B.json"
            wait(lambda: target_input.exists(), "selected_client_input_not_recorded")
            if json.loads(target_input.read_text()) != ["WMUX_B_ONLY"]:
                raise ValueError("selected_client_input_reached_wrong_pane")
            if len(json.loads((directory / "input-A.json").read_text())) != 1:
                raise ValueError("navigation_submitted_original_draft")
            result["physical_input_reached_target_only"] = True
            report["checks"]["session_selection"] = result
            popup()
            result = finish_popup(b"\r")
            if (result.get("outcome") != "moved" or result.get("target_pane") != panes[0]
                    or client_pane(caller, caller_fd) != panes[0] or client_pane(other, other_fd) != panes[0]):
                raise ValueError("tower_return_not_observed")
            submit_expected("Y", value, 2)
            report["checks"]["tower_return_preserves_original_edit_position"] = True

            value = draft(3)
            popup()
            tmux("respawn-pane", "-k", "-t", panes[1], sys.executable, executable, "--input", "B", "--directory", str(directory))
            result = finish_popup(b"\x1b[B\r")
            if result.get("outcome") != "target_replaced" or client_pane(caller, caller_fd) != panes[0]:
                raise ValueError("restarted_target_was_not_rejected")
            submit_expected("Z", value, 3)
            report["checks"]["same_pane_new_pid_rejected"] = True

            value = draft(4)
            popup()
            fcntl.ioctl(caller_fd, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 80, 0, 0))
            os.kill(caller.pid, signal.SIGWINCH)
            time.sleep(.3)
            drain()
            fcntl.ioctl(caller_fd, termios.TIOCSWINSZ, struct.pack("HHHH", 38, 120, 0, 0))
            os.kill(caller.pid, signal.SIGWINCH)
            time.sleep(.3)
            result = finish_popup(b"\x1b")
            if result.get("outcome") != "cancelled":
                raise ValueError("resized_popup_not_cancelled")
            submit_expected("W", value, 4)
            report["checks"]["popup_resize_preserves_underlying_edit"] = True

            caller_name = clients(tmux)[caller.pid]["name"]
            tmux("refresh-client", "-t", caller_name, "-f", "!active-pane")
            previous_launch = latest().get("launch_id")
            os.write(caller_fd, b"\x02p")
            result = wait(lambda: latest() if latest().get("launch_id") != previous_launch and latest().get("phase") == "finished" else None,
                          "unqualified_client_not_rejected")
            if result.get("outcome") != "calling_client_independent_pane_flag_missing":
                raise ValueError("unqualified_client_was_not_blocked")
            report["checks"]["missing_client_flag_blocks_navigation"] = True
            tmux("refresh-client", "-t", caller_name, "-f", "active-pane")
            popup()
            tmux("detach-client", "-t", caller_name)
            wait(lambda: caller.poll() is not None, "owned_client_did_not_detach")
            if client_pane(other, other_fd) != panes[0]:
                raise ValueError("lost_caller_redirected_other_client")
            report["checks"]["disconnected_caller_never_retargets_other_client"] = True
            report["status"] = "tmux_popup_navigation_verified"
        except (ValueError, OSError, subprocess.SubprocessError) as error:
            report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
            report["last_launch"] = latest()
            private_json(Path(args.output), report)
        finally:
            try:
                tmux("kill-server")
                report["fixture_stopped"] = True
            except (OSError, subprocess.SubprocessError):
                report["fixture_stopped"] = False
            drain()
            for fd in masters:
                os.close(fd)
            for process in processes:
                try:
                    process.wait(timeout=1)
                except subprocess.TimeoutExpired:
                    process.terminate()
                    try:
                        process.wait(timeout=1)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.wait(timeout=3)
            report["owned_clients_stopped"] = all(p.poll() is not None for p in processes)
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if report["status"].endswith("_verified") else 1


if __name__ == "__main__":
    sys.exit(main())
