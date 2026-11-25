#!/usr/bin/env python3
"""Observe OSC 52 requests in an owned Ghostty instance with clipboard access denied."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import plistlib
import shutil
import subprocess
import tempfile
import time

from popup_probe import tmux_for
from tui_history_probe import pid_absent, wait_for, width


DENIAL = b"application attempted to write clipboard, but 'clipboard-write' is set to deny"
TEXT = "한글 복사 WMUX_CLIPBOARD_WIRE"


def descends_from(pid, ancestor):
    while pid > 1:
        parent = subprocess.check_output(
            ["/bin/ps", "-o", "ppid=", "-p", str(pid)], text=True, timeout=3
        ).strip()
        if not parent.isdigit() or int(parent) == pid:
            return False
        pid = int(parent)
        if pid == ancestor:
            return True
    return False


def copy_row(tmux, pane, policy):
    tmux("set-option", "-s", "set-clipboard", policy)
    tmux("set-buffer", "--", "before fixture copy")
    tmux("copy-mode", "-t", pane)
    for command in ("top-line", "start-of-line", "begin-selection"):
        tmux("send-keys", "-t", pane, "-X", command)
    tmux("send-keys", "-t", pane, "-N", str(len(TEXT)), "-X", "cursor-right")
    position = tmux("display-message", "-p", "-t", pane, "#{copy_cursor_x}|#{copy_cursor_y}|#{scroll_position}").strip()
    if position != f"{width(TEXT)}|0|0":
        raise ValueError("copy_selection_end_cell_mismatch")
    tmux("send-keys", "-t", pane, "-X", "copy-selection-and-cancel")
    if tmux("display-message", "-p", "-t", pane, "#{pane_in_mode}").strip() != "0":
        raise ValueError("copy_mode_did_not_close")
    if tmux("save-buffer", "-") != TEXT:
        raise ValueError("local_copy_buffer_mismatch")


def exercise(ghostty, root, report):
    tmux_path = shutil.which("tmux")
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env["GHOSTTY_LOG"] = "stderr,no-macos"
    tmux = tmux_for(root, env)
    socket = root / "tmux.sock"
    log = root / "ghostty.stderr"
    child = None

    def denial_count():
        if child.poll() is not None:
            raise ValueError("owned_ghostty_exited")
        return log.read_bytes().count(DENIAL)

    try:
        pane = tmux("new-session", "-d", "-s", "fixture", "-P", "-F", "#{pane_id}",
                    "/bin/sh", "-c", 'printf "%s [end]\\n" "$1"; exec /bin/sleep 45', "fixture", TEXT).strip()
        pair = tmux("display-message", "-p", "-t", pane, "#{pid}|#{pane_pid}").strip()
        report["fixture_pids"] = [int(value) for value in pair.split("|")]
        tmux("set-option", "-t", "fixture", "status", "off")
        tmux("set-option", "-s", "copy-command", "")
        tmux("set-window-option", "-t", pane, "mode-keys", "emacs")
        wait_for(lambda: tmux("capture-pane", "-p", "-t", pane).startswith(TEXT + " [end]\n"),
                 "fixture_text_not_visible")

        command = [
            str(ghostty), "--config-default-files=false", "--window-save-state=never",
            "--shell-integration=none", "--quit-after-last-window-closed=true",
            "--confirm-close-surface=false", "--copy-on-select=false",
            "--clipboard-read=deny", "--clipboard-write=deny",
            "-e", tmux_path, "-S", str(socket), "-f", "/dev/null", "attach-session", "-t", "fixture",
        ]
        with log.open("wb") as stderr:
            child = subprocess.Popen(command, cwd=root, env=env, stdout=subprocess.DEVNULL, stderr=stderr)
        report["fixture_pids"].append(child.pid)

        def sole_client():
            if child.poll() is not None:
                raise ValueError("owned_ghostty_exited_before_attach")
            rows = tmux("list-clients", "-F", "#{client_pid}|#{client_tty}|#{client_termname}|#{client_termfeatures}").splitlines()
            return rows[0] if len(rows) == 1 else None

        pid, tty, terminal, features = wait_for(sole_client, "sole_ghostty_client_not_observed").split("|")
        if terminal != "xterm-ghostty" or not descends_from(int(pid), child.pid):
            raise ValueError("client_not_from_owned_ghostty_process")
        report["fixture_pids"].append(int(pid))
        report["terminal"] = terminal
        if "clipboard" not in features.split(","):
            raise ValueError("client_clipboard_not_advertised")
        if denial_count() != 0:
            raise ValueError("write_denial_seen_before_test")

        copy_row(tmux, pane, "off")
        time.sleep(0.5)
        observed = denial_count()
        report["cases"]["copy_mode_off"] = {"local_buffer_matched": True, "new_denials": observed}
        if observed != 0:
            raise ValueError("write_denial_seen_with_tmux_off")

        copy_row(tmux, pane, "external")
        wait_for(lambda: denial_count() >= 1, "copy_mode_write_denial_not_observed", 4)
        observed = denial_count()
        report["cases"]["copy_mode_external"] = {"local_buffer_matched": True, "new_denials": observed}
        if observed != 1:
            raise ValueError("unexpected_copy_mode_denial_count")

        tmux("set-option", "-s", "set-clipboard", "off")
        tmux("set-buffer", "-b", "local-fixture", "--", TEXT)
        if tmux("save-buffer", "-b", "local-fixture", "-") != TEXT:
            raise ValueError("named_local_buffer_mismatch")
        time.sleep(0.5)
        observed = denial_count() - 1
        report["cases"]["set_buffer_local_off"] = {"local_buffer_matched": True, "new_denials": observed}
        if observed != 0:
            raise ValueError("write_denial_seen_with_plain_set_buffer")

        tmux("set-buffer", "-w", "-t", tty, "-b", "targeted-fixture", "--", TEXT)
        if tmux("save-buffer", "-b", "targeted-fixture", "-") != TEXT:
            raise ValueError("targeted_local_buffer_mismatch")
        wait_for(lambda: denial_count() >= 2, "targeted_write_denial_not_observed", 4)
        observed = denial_count() - 1
        report["cases"]["set_buffer_write_off"] = {"local_buffer_matched": True, "new_denials": observed}
        if observed != 1:
            raise ValueError("unexpected_targeted_denial_count")
    finally:
        try:
            if socket.exists():
                tmux("kill-server")
        finally:
            if child:
                try:
                    child.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    child.terminate()
                    try:
                        child.wait(timeout=3)
                    except subprocess.TimeoutExpired:
                        child.kill()
                        child.wait(timeout=3)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--ghostty", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    ghostty = args.ghostty.resolve(strict=True)
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new evidence file")
    with (ghostty.parents[1] / "Info.plist").open("rb") as manifest:
        version = plistlib.load(manifest)["CFBundleShortVersionString"]
    report = {
        "schema_version": 1,
        "status": "unverified",
        "ghostty_version": version,
        "tmux_version": subprocess.check_output(["tmux", "-V"], text=True).strip(),
        "macos_version": subprocess.check_output(["sw_vers", "-productVersion"], text=True).strip(),
        "clipboard_policy": {"read": "deny", "write": "deny"},
        "clipboard_destination_read_back": False,
        "fixture_utf8_bytes": len(TEXT.encode()),
        "fixture_sha256": hashlib.sha256(TEXT.encode()).hexdigest(),
        "source_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
        "provider_submissions": 0,
        "cases": {},
        "fixture_pids": [],
    }
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-gclip-policy-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            report["temporary_root"] = str(root)
            exercise(ghostty, root, report)
        for pid in report["fixture_pids"]:
            wait_for(lambda: pid_absent(pid), "owned_fixture_process_still_present", 4)
        report["status"] = "ghostty_osc52_write_denial_verified"
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    report["temporary_root_removed"] = ("temporary_root" in report and not Path(report["temporary_root"]).exists())
    report["fixture_processes_absent"] = all(pid_absent(pid) for pid in report["fixture_pids"])
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    raise SystemExit(main())
