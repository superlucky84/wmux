#!/usr/bin/env python3
"""Check where clients of a destroyed user session land while a helper view exists; owned tmux servers only."""
import argparse
import fcntl
import hashlib
import json
import os
from pathlib import Path
import struct
import subprocess
import tempfile
import termios
import time
import uuid

from grouped_window_probe import binding, create_view, pane_mode, release_view, session_info, validate_view, view_route, windows
from popup_probe import clients, private_text, tmux_for
from tui_history_probe import attached_client, pid_absent, wait_for

VALUES = ("on", "off", "no-detached", "previous", "next")
PHASES = ("caller_in_view", "view_pending_cleanup")


class Bystander:
    """A fixture client on its own session; tmux may detach it or move it elsewhere."""

    def __init__(self, tmux, socket, env, pids, session):
        self.tmux = tmux
        self.master, slave = os.openpty()
        self.tty = os.ttyname(slave)

        def claim_terminal():
            os.setsid()
            fcntl.ioctl(slave, termios.TIOCSCTTY, 0)

        try:
            fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 30, 100, 0, 0))
            self.child = subprocess.Popen(["tmux", "-S", str(socket), "-f", "/dev/null", "attach-session", "-t", session],
                                          stdin=slave, stdout=slave, stderr=slave, preexec_fn=claim_terminal, env=env)
        finally:
            os.close(slave)
        pids.append(self.child.pid)
        os.set_blocking(self.master, False)
        wait_for(lambda: self.child.pid in clients(tmux), "bystander_not_attached")

    def session(self):
        self.drain()
        row = clients(self.tmux).get(self.child.pid)
        return row["session"] if row else None

    def drain(self):
        try:
            while os.read(self.master, 65536):
                pass
        except (BlockingIOError, OSError):
            pass

    def close(self):
        if self.master < 0:
            return
        try:
            if self.child.pid in clients(self.tmux):
                self.tmux("detach-client", "-t", self.tty)
        except subprocess.CalledProcessError:
            pass
        try:
            self.child.wait(timeout=3)
        except subprocess.TimeoutExpired:
            self.child.kill()
            self.child.wait(timeout=3)
        os.close(self.master)
        self.master = -1


def exercise(root, value, pids):
    env = {key: item for key, item in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    socket = root / "tmux.sock"
    tmux = tmux_for(root, env)
    target_format = "#{session_id}|#{window_id}|#{pane_id}"
    result = {}

    def sessions():
        return sorted(tmux("list-sessions", "-F", "#{session_id}").splitlines())

    try:
        source, first_window, first_pane, server = tmux(
            "new-session", "-d", "-s", "source", "-x", "100", "-y", "30", "-P", "-F",
            target_format + "|#{pid}", "/bin/sleep", "60").strip().split("|")
        pids.append(int(server))
        targets = [binding(tmux, source, first_window, first_pane)]
        targets.append(binding(tmux, *tmux("new-window", "-d", "-t", source + ":", "-P", "-F", target_format,
                                           "/bin/sleep", "60").strip().split("|")))
        pids.extend(target["pid"] for target in targets)
        # An unrelated detached user session that sorts first; tmux starts its search from the first name.
        idle = tmux("new-session", "-d", "-s", "aaa-idle", "-x", "100", "-y", "30", "-P", "-F", "#{session_id}",
                    "/bin/sleep", "60").strip()
        pids.append(int(tmux("display-message", "-p", "-t", idle, "#{pane_pid}").strip()))
        time.sleep(0.05)
        tmux("set-option", "-g", "status", "off")
        tmux("set-option", "-g", "detach-on-destroy", value)
        route = root / "route.conf"
        private_text(route, "# no navigation selected\n")
        tmux("bind-key", "-T", "prefix", "y", "source-file", str(route))
        with attached_client(tmux, socket, env, pids, 100, 30, session=source, flags="active-pane") as caller_fd:
            caller_pid = pids[-1]
            with attached_client(tmux, socket, env, pids, 100, 30, session=source):
                other_pid = pids[-1]
                rows = clients(tmux)
                caller_tty = rows[caller_pid]["name"]
                baseline = sessions()

                def where(pid):
                    row = clients(tmux).get(pid)
                    return row["session"] if row else None

                def selected(session):
                    return tmux("display-message", "-p", "-t", session, "#{window_id}").strip()

                def callback(owner, target):
                    caller = dict(clients(tmux)[caller_pid])
                    caller["session_name"] = session_info(tmux, caller["session"])["name"]
                    private_text(route, view_route(caller, owner, target, pane_mode(tmux, caller)))
                    os.write(caller_fd, b"\x02y")
                    time.sleep(0.5)

                def return_caller():
                    tmux("switch-client", "-c", caller_tty, "-t", source)
                    wait_for(lambda: where(caller_pid) == source, "caller_not_returned")

                for phase in PHASES:
                    observed = {}
                    owner = create_view(tmux, source, uuid.uuid4().hex)
                    callback(owner, targets[1])
                    wait_for(lambda: where(caller_pid) == owner["view"], "callback_did_not_move_caller")
                    if phase == "view_pending_cleanup":
                        return_caller()
                    victim = tmux("new-session", "-d", "-s", "victim", "-x", "100", "-y", "30", "-P", "-F",
                                  "#{session_id}", "/bin/sleep", "60").strip()
                    pids.append(int(tmux("display-message", "-p", "-t", victim, "#{pane_pid}").strip()))
                    bystander = Bystander(tmux, socket, env, pids, victim)
                    try:
                        if bystander.session() != victim:
                            raise ValueError("bystander_not_on_victim")
                        # The user's own session ends while the helper view exists.
                        tmux("kill-session", "-t", victim)
                        wait_for(lambda: bystander.session() != victim, "bystander_not_released")
                        time.sleep(0.3)
                        landed = bystander.session()
                        observed["bystander_landed"] = ({None: "detached", owner["view"]: "view", source: "original", idle: "other_user_session"}
                                                        .get(landed, "other"))
                        if observed["bystander_landed"] == "other":
                            raise ValueError("bystander_landed_in_unknown_session")
                        if where(other_pid) != source or selected(source) != first_window:
                            raise ValueError("original_client_or_selection_changed")

                        if observed["bystander_landed"] == "view":
                            if phase == "caller_in_view":
                                try:
                                    validate_view(tmux, owner, caller_pid)
                                except ValueError as error:
                                    observed["reuse_check"] = str(error)
                                else:
                                    raise ValueError("foreign_client_in_view_not_detected")
                                # The native callback also requires the caller to be the only client of the view.
                                callback(owner, targets[0])
                                if selected(owner["view"]) != targets[1]["window"] or where(caller_pid) != owner["view"]:
                                    raise ValueError("callback_moved_with_foreign_client_in_view")
                                observed["callback_holds_with_foreign_client"] = True
                                return_caller()
                            else:
                                callback(owner, targets[1])
                                if where(caller_pid) != source:
                                    raise ValueError("callback_entered_view_with_foreign_client")
                                observed["callback_holds_with_foreign_client"] = True
                            if windows(tmux, owner["view"]) != windows(tmux, source):
                                raise ValueError("view_windows_not_shared")
                            observed["cleanup_with_foreign_client"] = release_view(tmux, owner)
                            if observed["cleanup_with_foreign_client"] != "retained_attached_client":
                                raise ValueError("view_with_foreign_client_not_retained")
                            if bystander.session() != owner["view"]:
                                raise ValueError("foreign_client_moved_by_cleanup")
                            bystander.close()
                            wait_for(lambda: where(bystander.child.pid) is None, "bystander_not_detached")
                        elif phase == "caller_in_view":
                            return_caller()
                    finally:
                        bystander.close()
                    observed["cleanup"] = release_view(tmux, owner)
                    if observed["cleanup"] != "removed" or sessions() != baseline:
                        raise ValueError("view_not_removed_after_foreign_client_left")
                    if (where(other_pid) != source or selected(source) != first_window
                            or windows(tmux, source) != sorted(target["window"] for target in targets)
                            or any(binding(tmux, source, target["window"], target["pane"]) != target
                                   for target in targets)):
                        raise ValueError("original_changed")
                    result[phase] = observed
                if tmux("show-options", "-g", "-v", "detach-on-destroy").strip() != value:
                    raise ValueError("global_option_changed")
    finally:
        if socket.exists():
            try:
                tmux("kill-server")
            except subprocess.CalledProcessError:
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
                                for name in ("view_detach_on_destroy_probe.py", "grouped_window_probe.py")},
              "provider_submissions": 0, "user_configuration_changed": False, "product_implemented": False,
              "temporary_roots_removed": []}
    try:
        for value in VALUES:
            with tempfile.TemporaryDirectory(prefix="wmux-detach-", dir="/tmp") as temporary:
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
            report["status"] = "tmux_view_detach_on_destroy_verified"
    except (OSError, ValueError) as error:
        report["fixture_processes_absent"] = False
        report.setdefault("reason", str(error))
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    raise SystemExit(main())
