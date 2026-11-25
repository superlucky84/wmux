#!/usr/bin/env python3
"""Exercise wmux history and tmux's local copy buffer on a private server."""
import argparse
from contextlib import contextmanager
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import select
import struct
import subprocess
import tempfile
import termios
import time
import unicodedata

from popup_probe import tmux_for


def wait_for(check, reason, seconds=8):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        value = check()
        if value:
            return value
        time.sleep(0.05)
    raise ValueError(reason)


def width(text):
    # The fixture uses precomposed Hangul and ASCII only.
    return sum(2 if unicodedata.east_asian_width(char) in ("W", "F") else 1 for char in text)


def pid_absent(pid):
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return True
    return False


@contextmanager
def attached_client(tmux, socket, env, fixture_pids, columns, lines, *, session="fixture", flags=None):
    master, slave = os.openpty()
    child = None
    tty = os.ttyname(slave)

    def claim_terminal():
        os.setsid()
        fcntl.ioctl(slave, termios.TIOCSCTTY, 0)

    try:
        fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", lines, columns, 0, 0))
        command = ["tmux", "-S", str(socket), "-f", "/dev/null", "attach-session", "-t", session]
        if flags:
            command.extend(("-f", flags))
        child = subprocess.Popen(command, stdin=slave, stdout=slave, stderr=slave,
                                 preexec_fn=claim_terminal, env=env)
        fixture_pids.append(child.pid)
        os.close(slave)
        slave = None
        expected = f"{child.pid}|{tty}|{env['TERM']}"
        wait_for(lambda: expected in tmux("list-clients", "-F", "#{client_pid}|#{client_tty}|#{client_termname}").splitlines(),
                 "attached_client_not_observed")
        yield master
        tmux("detach-client", "-t", tty)
    finally:
        os.close(master)
        if slave is not None:
            os.close(slave)
        if child:
            try:
                child.wait(timeout=3)
            except subprocess.TimeoutExpired:
                child.kill()
                child.wait(timeout=3)


def exercise(binary, root, report, mouse=False):
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    tmux = tmux_for(root, env)
    socket = root / "tmux.sock"
    pane = None

    def fmt(expression):
        return tmux("display-message", "-p", "-t", pane, expression).strip()

    def keys(*values):
        tmux("send-keys", "-t", pane, *values)

    def screen():
        return tmux("capture-pane", "-p", "-t", pane)

    def visible(value):
        current = screen()
        return current if value in current else None

    def rows():
        return re.findall(r"WMUX_ROW_\d\d 한글 복사", screen())

    def case(name, **details):
        report["cases"][name] = details

    def assert_cursor(suffix):
        x, y = map(int, fmt("#{cursor_x}|#{cursor_y}").split("|"))
        current = screen().splitlines()
        if y >= len(current) or suffix not in current[y] or width(current[y].split(suffix, 1)[0]) != x:
            raise ValueError("draft_cursor_not_at_expected_cell")
        return [x, y]

    def exercise_mouse(selected, row_index, column, older, draft, suffix, cursor):
        tmux("set-option", "-t", "fixture", "status", "off")
        tmux("set-option", "-t", "fixture", "mouse", "on")
        tmux("set-option", "-s", "copy-command", "")
        sentinel = "fixture-before-drag"
        tmux("set-buffer", "--", sentinel)
        if tmux("save-buffer", "-") != sentinel:
            raise ValueError("mouse_copy_baseline_not_set")

        with attached_client(tmux, socket, env, report["fixture_pids"], 110, 36) as master:
            output = bytearray()

            def mouse_ready():
                if select.select([master], [], [], 0)[0]:
                    output.extend(os.read(master, 8192))
                return b"\x1b[?1006h" in output

            def send_mouse(button, x, suffix="M"):
                os.write(master, f"\x1b[<{button};{x + 1};{row_index + 1}{suffix}".encode("ascii"))

            wait_for(mouse_ready, "sgr_mouse_mode_not_enabled")
            if fmt("#{pane_width}|#{pane_height}") != "110|36":
                raise ValueError("mouse_client_changed_fixture_dimensions")
            if fmt("#{pane_in_mode}") != "0" or not visible(selected):
                raise ValueError("mouse_selection_target_not_ready")
            end = column + width(selected)
            send_mouse(0, column)
            send_mouse(32, column + 1)
            wait_for(lambda: fmt("#{pane_in_mode}") == "1", "mouse_drag_did_not_enter_copy_mode")
            send_mouse(32, end)
            wait_for(lambda: fmt("#{copy_cursor_x}|#{copy_cursor_y}") == f"{end}|{row_index}",
                     "mouse_drag_did_not_reach_selected_cell")
            send_mouse(0, end, "m")
            wait_for(lambda: fmt("#{pane_in_mode}") == "0", "mouse_release_did_not_exit_copy_mode")
            copied = tmux("save-buffer", "-")
            report["mouse_copied_buffer_sha256"] = hashlib.sha256(copied.encode()).hexdigest()
            report["mouse_copied_buffer_bytes"] = len(copied.encode())
            if copied != selected:
                raise ValueError("mouse_copied_buffer_does_not_match_selection")
            if rows() != older or not visible(draft) or assert_cursor(suffix) != cursor:
                raise ValueError("mouse_copy_changed_reading_or_draft")
            case("tmux_mouse_drag_copy_and_return", selected_utf8_bytes=len(copied.encode()), cursor=cursor)

            send_mouse(64, column)
            wait_for(lambda: fmt("#{pane_in_mode}") == "1", "wheel_up_did_not_enter_copy_mode")
            scroll_position = int(fmt("#{scroll_position}"))
            send_mouse(65, column)
            wait_for(lambda: fmt("#{pane_in_mode}") == "0", "wheel_down_did_not_exit_copy_mode")
            if rows() != older or not visible(draft) or assert_cursor(suffix) != cursor:
                raise ValueError("mouse_wheel_changed_reading_or_draft")
            if tmux("save-buffer", "-") != copied:
                raise ValueError("mouse_wheel_changed_copy_buffer")
            case("tmux_mouse_wheel_routes_to_copy_mode", scroll_position=scroll_position,
                 application_page_unchanged=True, cursor=cursor)

    try:
        pane = tmux("new-session", "-d", "-s", "fixture", "-x", "110", "-y", "36", "-P", "-F", "#{pane_id}", str(binary)).strip()
        report["fixture_pids"] = [int(value) for value in fmt("#{pid}|#{pane_pid}").split("|")]
        tmux("set-option", "-s", "set-clipboard", "off")
        tmux("set-window-option", "-t", pane, "mode-keys", "emacs")
        tmux("set-window-option", "-t", pane, "remain-on-exit", "on")
        wait_for(lambda: visible("실제 에이전트 미연결"), "demo_did_not_start")
        preview = root / "preview.txt"
        preview.write_text("\n".join(f"WMUX_ROW_{i:02} 한글 복사" for i in range(60)), encoding="utf-8")
        tmux("load-buffer", "-b", "fixture-preview", str(preview))
        tmux("paste-buffer", "-p", "-d", "-b", "fixture-preview", "-t", pane)
        wait_for(lambda: visible("WMUX_ROW_59 한글 복사"), "long_draft_tail_not_visible")
        keys("F5")
        wait_for(lambda: visible("실제 세션으로 전송하지 않았습니다."), "local_preview_not_observed")
        tail_rows = rows()
        if not tail_rows or tail_rows[-1] != "WMUX_ROW_59 한글 복사" or "WMUX_ROW_00 한글 복사" in tail_rows:
            raise ValueError("latest_page_lost_tail")
        case("latest_long_preview_tail", labels_visible=len(tail_rows))

        draft, suffix = "한글 초안 TAIL", "TAIL"
        keys("-l", "--", draft)
        wait_for(lambda: visible(draft), "separate_draft_not_visible")
        keys(*["Left"] * len(suffix))
        keys("PageUp")
        wait_for(lambda: rows() and rows()[0] != tail_rows[0], "page_up_did_not_move_history")
        older = rows()
        if len(older) < 2 or older[0] >= tail_rows[0] or tail_rows[-1] in older:
            raise ValueError("page_up_did_not_move_inside_long_preview")
        anchor, selected = older[0], older[1]
        case("page_up_inside_one_preview", first_visible=anchor, copied_row=selected)

        before_copy = assert_cursor(suffix)
        row_index, row = next((i, line) for i, line in enumerate(screen().splitlines()) if selected in line)
        column = width(row.split(selected, 1)[0])
        tmux("copy-mode", "-t", pane)
        if fmt("#{pane_in_mode}") != "1":
            raise ValueError("native_copy_mode_not_active")

        def copy_position():
            return list(map(int, fmt("#{copy_cursor_x}|#{copy_cursor_y}|#{scroll_position}").split("|")))

        def move_right(target):
            while copy_position()[0] < target:
                previous = copy_position()[0]
                keys("-X", "cursor-right")
                if copy_position()[0] <= previous:
                    raise ValueError("copy_cursor_did_not_move_right")

        keys("-X", "top-line")
        keys("-N", str(row_index), "-X", "cursor-down")
        keys("-X", "start-of-line")
        move_right(column)
        report["copy_start"] = copy_position()
        if report["copy_start"] != [column, row_index, 0]:
            raise ValueError("copy_cursor_not_at_selected_text")
        keys("-X", "begin-selection")
        move_right(column + width(selected))
        report["copy_end"] = copy_position()
        keys("-X", "copy-selection-and-cancel")
        copied = tmux("save-buffer", "-")
        report["copied_buffer_sha256"] = hashlib.sha256(copied.encode()).hexdigest()
        report["copied_buffer_bytes"] = len(copied.encode())
        if copied != selected:
            raise ValueError("copied_tmux_buffer_does_not_match_selection")
        if fmt("#{pane_in_mode}") != "0" or rows() != older or not visible(draft) or assert_cursor(suffix) != before_copy:
            raise ValueError("copy_mode_changed_reading_or_draft")
        case("tmux_buffer_copy_and_return", selected_utf8_bytes=len(copied.encode()), cursor=before_copy)

        if mouse:
            exercise_mouse(selected, row_index, column, older, draft, suffix, before_copy)

        def elapsed():
            match = re.search(r"·\s+(\d+)s", screen())
            return int(match[1]) if match else -1

        current = elapsed()
        if current < 0:
            raise ValueError("status_clock_not_visible")
        following_tick = (current // 8 + 1) * 8
        wait_for(lambda: elapsed() >= following_tick, "status_tick_not_observed", 12)
        if rows() != older or not visible(draft) or assert_cursor(suffix) != before_copy:
            raise ValueError("status_tick_moved_reading_or_draft")
        case("new_status_keeps_page", observed_tick=following_tick)

        tmux("resize-window", "-t", "fixture:0", "-x", "80", "-y", "26")
        wait_for(lambda: fmt("#{pane_width}|#{pane_height}") == "80|26" and not visible("세션  3"), "narrow_frame_not_rendered")
        if not rows() or rows()[0] != anchor or not visible(draft):
            raise ValueError("resize_lost_reading_or_draft")
        resized_cursor = assert_cursor(suffix)
        keys("F3")
        wait_for(lambda: visible("Esc 닫기"), "picker_not_opened")
        keys("Escape")
        wait_for(lambda: visible(draft), "draft_not_restored_after_picker")
        if rows()[0] != anchor or assert_cursor(suffix) != resized_cursor:
            raise ValueError("picker_moved_reading_or_draft")
        case("resize_and_picker_keep_page_and_edit_position", first_visible=anchor, cursor=resized_cursor)

        keys("-l", "--", "EDIT")
        edited = draft.replace(suffix, "EDIT" + suffix)
        wait_for(lambda: visible(edited), "retained_cursor_did_not_edit_in_place")
        for _ in range(16):
            if tail_rows[-1] in rows() and visible("데모 상태 갱신"):
                break
            keys("PageDown")
            time.sleep(0.06)
        if tail_rows[-1] not in rows() or not visible(edited) or not visible("데모 상태 갱신"):
            raise ValueError("page_down_did_not_return_to_latest_preview_and_status")
        case("page_down_follows_newest_with_unsubmitted_draft", edited_in_place=True)

        keys("C-c")
        wait_for(lambda: fmt("#{pane_dead}") == "1", "owned_demo_exit_not_observed")
        report["demo_exit_observed"] = True
    finally:
        if socket.exists():
            tmux("kill-server")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--mouse", action="store_true", help="also verify drag and wheel with an attached fixture PTY")
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new evidence file")
    report = {"schema_version": 1, "status": "unverified", "fixture_only": True, "cases": {},
              "tmux_version": subprocess.check_output(["tmux", "-V"], text=True).strip(),
              "binary_sha256": hashlib.sha256(binary.read_bytes()).hexdigest(),
              "source_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
              "os_clipboard_tested": False, "ghostty_ime_tested": False, "provider_submissions": 0}
    if args.mouse:
        report["synthetic_sgr_mouse"] = True
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-history-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            report["temporary_root"] = str(root)
            exercise(binary, root, report, mouse=args.mouse)
        for pid in report["fixture_pids"]:
            wait_for(lambda: pid_absent(pid), "owned_process_still_present", 5)
        report["temporary_root_removed"] = not root.exists()
        report["fixture_processes_absent"] = True
        report["status"] = "tmux_history_and_local_copy_buffer_verified"
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
        report["temporary_root_removed"] = not Path(report["temporary_root"]).exists()
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    raise SystemExit(main())
