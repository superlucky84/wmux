#!/usr/bin/env python3
"""Capture tmux OSC 52 on an owned PTY without accessing any pasteboard."""
import argparse
import base64
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import select
import shutil
import struct
import subprocess
import tempfile
import termios
import time

from popup_probe import tmux_for
from tui_history_probe import pid_absent, wait_for


OSC52 = re.compile(rb"\x1b\]52;([^;]*);([A-Za-z0-9+/=]*)(?:\x07|\x1b\\)")


def exercise(root, terminfo, report):
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env.update(TERM="xterm-ghostty", TERMINFO=str(terminfo))
    tmux = tmux_for(root, env)
    text = "한글 복사 WMUX_CLIPBOARD_WIRE"
    socket = root / "tmux.sock"
    master, slave = os.openpty()
    tty_name = os.ttyname(slave)
    child = None

    def attach_pty():
        os.setsid()
        fcntl.ioctl(slave, termios.TIOCSCTTY, 0)

    try:
        sizes = struct.pack("HHHH", 30, 100, 0, 0)
        fcntl.ioctl(slave, termios.TIOCSWINSZ, sizes)
        pids = tmux("new-session", "-d", "-s", "fixture", "-P", "-F", "#{pid}|#{pane_pid}", "/bin/sleep", "30")
        report["fixture_pids"] = [int(pid) for pid in pids.strip().split("|")]
        tmux("set-option", "-s", "set-clipboard", "external")
        command = [shutil.which("tmux"), "-S", str(socket), "-f", "/dev/null", "attach-session", "-t", "fixture"]
        child = subprocess.Popen(command, stdin=slave, stdout=slave, stderr=slave, preexec_fn=attach_pty, env=env)
        os.close(slave)
        slave = None
        report["fixture_pids"].append(child.pid)

        def get_client():
            clients = tmux("list-clients", "-F", "#{client_pid}|#{client_tty}|#{client_termname}").strip().splitlines()
            return clients[0] if len(clients) == 1 else None

        pid, tty, terminal = wait_for(get_client, "synthetic_client_not_attached").split("|")
        if (int(pid), tty, terminal) != (child.pid, tty_name, "xterm-ghostty"):
            raise ValueError("wrong_pty_client")
        tmux("set-buffer", "-w", "-t", tty, "-b", "wire-fixture", "--", text)
        local_buffer = tmux("save-buffer", "-b", "wire-fixture", "-")
        emitted = bytearray()
        deadline = time.monotonic() + 4
        while time.monotonic() < deadline:
            if select.select([master], [], [], 0.1)[0]:
                emitted.extend(os.read(master, 8192))
                matches = OSC52.findall(emitted)
                if matches:
                    selector, encoded = matches[-1]
                    data = base64.b64decode(encoded, validate=True)
                    report.update({"sequence_selector": selector.decode("ascii"), "sequence_decoded_bytes": len(data),
                                   "sequence_payload_sha256": hashlib.sha256(data).hexdigest(),
                                   "decoded_matches_input": data == text.encode(), "tmux_buffer_matches_input": local_buffer == text})
                    if data != text.encode() or local_buffer != text:
                        raise ValueError("osc52_payload_mismatch")
                    return
        raise ValueError("osc52_sequence_not_observed")
    finally:
        os.close(master)
        if slave is not None:
            os.close(slave)
        try:
            if socket.exists():
                tmux("kill-server")
        except subprocess.CalledProcessError:
            if not report.get("fixture_pids") or not pid_absent(report["fixture_pids"][0]):
                raise
        finally:
            if child:
                try:
                    child.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    child.kill()
                    child.wait(timeout=3)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--terminfo", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    terminfo = args.terminfo.resolve(strict=True)
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new evidence file")
    report = {"schema_version": 1, "status": "unverified", "synthetic_outer_pty": True,
              "tmux_version": subprocess.check_output(["tmux", "-V"], text=True).strip(),
              "ghostty_app_started": False, "os_clipboard_accessed": False, "provider_submissions": 0}
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-clip-wire-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            report["temporary_root"] = str(root)
            exercise(root, terminfo, report)
        for pid in report["fixture_pids"]:
            wait_for(lambda: pid_absent(pid), "owned_pty_process_still_present", 3)
        report["status"] = "tmux_osc52_payload_verified"
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    report["temporary_root_removed"] = "temporary_root" in report and not Path(report["temporary_root"]).exists()
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    raise SystemExit(main())
