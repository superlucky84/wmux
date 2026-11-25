#!/usr/bin/env python3
"""Exercise popup navigation on an owned tmux server with an existing group."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shlex
import subprocess
import sys
import tempfile

from grouped_window_probe import binding, group_members, session_info, windows
from popup_probe import private_json, private_text, tmux_for
from tui_history_probe import attached_client, pid_absent, wait_for


def exercise(root, binary, report):
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    socket = root / "tmux.sock"
    tmux = tmux_for(root, env)
    checks = report["checks"]
    pids = report["fixture_pids"]
    input_script = Path(__file__).with_name("popup_probe.py").resolve()
    driver = Path(__file__).with_name("grouped_window_probe.py").resolve()

    def input_command(tag):
        return [sys.executable, "-B", str(input_script), "--input", tag, "--directory", str(root)]

    destination_format = "#{session_id}|#{window_id}|#{pane_id}"
    try:
        original, initial_window, initial_pane, server = tmux(
            "new-session", "-d", "-s", "source", "-x", "120", "-y", "38", "-P", "-F",
            destination_format + "|#{pid}", *input_command("A")).strip().split("|")
        pids.append(int(server))
        native = [binding(tmux, original, initial_window, initial_pane)]
        pids.append(native[0]["pid"])
        for command, tag in ((("split-window", "-d", "-t", initial_pane), "B"),
                             (("new-window", "-d", "-t", original + ":"), "C")):
            target = tmux(*command, "-P", "-F", destination_format, *input_command(tag)).strip().split("|")
            native.append(binding(tmux, *target))
            pids.append(native[-1]["pid"])

        tmux("set-option", "-g", "status", "off")
        tmux("set-option", "-g", "assume-paste-time", "0")
        tmux("set-option", "-s", "set-clipboard", "off")
        tmux("select-pane", "-t", initial_pane)
        peer = tmux("new-session", "-d", "-t", original, "-s", "group-peer",
                    "-P", "-F", "#{session_id}").strip()
        group = session_info(tmux, original)["group"]
        expected_members = sorted((original, peer))
        original_windows = windows(tmux, original)
        if not group or group_members(tmux, group) != expected_members or windows(tmux, peer) != original_windows:
            raise ValueError("preexisting_group_not_observed")
        checks["preexisting_members_share_same_windows"] = True

        def read(name, default=None):
            path = root / name
            return json.loads(path.read_text()) if path.exists() else default

        def screen(target):
            return tmux("capture-pane", "-p", "-t", target["pane"])

        for tag, target in zip("ABC", native):
            wait_for(lambda: f"WMUX_{tag}>" in screen(target), "synthetic_pane_not_started")

        keys = [("tower", "auth", ""), ("session", "auth", "auth-claude"), ("session", "auth", "auth-codex")]
        with attached_client(tmux, socket, env, pids, 120, 38, session=original, flags="active-pane") as caller:
            caller_pid = pids[-1]
            with attached_client(tmux, socket, env, pids, 120, 38, session=peer, flags="ignore-size") as observer:
                observer_pid = pids[-1]
                output = {caller: b"", observer: b""}
                for fd in output:
                    os.set_blocking(fd, False)

                def wait(check, reason):
                    def poll():
                        for fd in output:
                            try:
                                output[fd] = (output[fd] + os.read(fd, 65536))[-65536:]
                            except BlockingIOError:
                                pass
                        return check()
                    return wait_for(poll, reason)

                private_json(root / "manifest.json", {
                    "binary": str(binary), "original": original, "caller_pid": caller_pid,
                    "targets": [{"key": key, "binding": target} for key, target in zip(keys, native)],
                })
                common = [sys.executable, "-B", str(driver), "--directory", str(root), "--caller-pid", "#{client_pid}",
                          "--session", "#{session_id}", "--window", "#{window_id}", "--pane", "#{pane_id}"]
                launch, observe, context = [shlex.quote(shlex.join(common + ["--mode", mode]))
                                            for mode in ("launch", "observe", "context")]
                route = shlex.quote(str(root / "route.conf"))
                private_text(root / "bindings.conf",
                             f"bind-key -T prefix p {{\n run-shell {launch}\n source-file -q {route}\n"
                             f" run-shell {observe}\n}}\nbind-key -T prefix q run-shell {context}\n")
                tmux("source-file", str(root / "bindings.conf"))

                def confirm_context(fd, pid, session, pane):
                    name = f"context-{pid}.json"
                    previous = read(name, {}).get("observed_ns")
                    os.write(fd, b"\x02q")

                    def fresh():
                        row = read(name, {})
                        return row if row.get("observed_ns") != previous else None

                    actual = wait(fresh, "fresh_client_context_not_observed")
                    if (actual["session"], actual["pane"]) != (session, pane):
                        raise ValueError("client_selected_unexpected_session_or_pane")

                def choose(index, outcome, kind, expected):
                    previous = read("latest.json", {}).get("launch_id")
                    for fd in output:
                        output[fd] = b""
                    os.write(caller, b"\x02p")
                    title = "합성 대상".encode()
                    try:
                        wait(lambda: read("latest.json", {}).get("launch_id") != previous and title in output[caller],
                             "caller_popup_not_observed")
                    except ValueError:
                        row = read("latest.json", {})
                        report["popup_diagnostic"] = {
                            "launch": {key: row.get(key) for key in ("phase", "outcome", "route_kind")},
                            "fixture_frame_tail": output[caller][-1100:].decode("utf-8", "replace"),
                        }
                        raise
                    if any(title in output[fd] for fd in output if fd != caller):
                        raise ValueError("popup_displayed_to_other_client")
                    os.write(caller, b"\x1b[B" * index + b"\r")

                    def finished():
                        row = read("latest.json", {})
                        return row if row.get("phase") == "finished" else None

                    result = wait(finished, "popup_selection_not_finished")
                    if (result.get("outcome"), result.get("route_kind")) != (outcome, kind):
                        report["last_observed_route"] = {key: result.get(key) for key in ("outcome", "route_kind")}
                        raise ValueError("unexpected_popup_route")
                    confirm_context(caller, caller_pid, original, expected)
                    confirm_context(observer, observer_pid, peer, initial_pane)
                    if "owner" in read("manifest.json") or group_members(tmux, group) != expected_members:
                        raise ValueError("preexisting_group_membership_changed")

                draft = "한글 초안 GROUP_TAIL"
                os.write(caller, draft.encode())
                wait(lambda: draft in screen(native[0]), "caller_draft_not_visible")
                os.write(caller, b"\x01")
                wait(lambda: tmux("display-message", "-p", "-t", initial_pane, "#{cursor_x}").strip() == "8",
                     "origin_edit_point_not_observed")

                choose(2, "callback_finished_unconfirmed", "single_window", native[2]["pane"])
                os.write(caller, b"GROUP_OTHER_WINDOW\r")
                wait(lambda: read("input-C.json") == ["GROUP_OTHER_WINDOW"], "cross_window_input_not_delivered")
                if read("input-A.json") or read("input-B.json") or draft not in screen(native[0]):
                    raise ValueError("cross_window_route_changed_other_input")
                checks["sole_original_client_can_move_despite_peer_session_client"] = True

                choose(0, "callback_finished_unconfirmed", "single_window", initial_pane)
                os.write(caller, b"X\x05\r")
                wait(lambda: read("input-A.json") == ["X" + draft], "origin_draft_or_edit_point_changed")
                checks["return_preserves_origin_draft_and_edit_point"] = True

                with attached_client(tmux, socket, env, pids, 120, 38, session=original,
                                     flags="ignore-size") as second:
                    second_pid = pids[-1]
                    os.set_blocking(second, False)
                    output[second] = b""
                    choose(2, "candidate_requires_source_without_other_group_members", "create_view", initial_pane)
                    confirm_context(second, second_pid, original, initial_pane)
                    checks["shared_original_cross_window_does_not_join_existing_group"] = True

                    choose(1, "callback_finished_unconfirmed", "same_window", native[1]["pane"])
                    confirm_context(second, second_pid, original, initial_pane)
                    os.write(caller, b"GROUP_SAME_WINDOW\r")
                    wait(lambda: read("input-B.json") == ["GROUP_SAME_WINDOW"], "same_window_input_not_delivered")
                    if read("input-A.json") != ["X" + draft] or read("input-C.json") != ["GROUP_OTHER_WINDOW"]:
                        raise ValueError("same_window_input_reached_other_pane")
                    checks["same_window_moves_only_caller_with_three_clients"] = True
                    choose(0, "callback_finished_unconfirmed", "same_window", initial_pane)
                    confirm_context(second, second_pid, original, initial_pane)

        if (windows(tmux, original) != original_windows or windows(tmux, peer) != original_windows
                or any(binding(tmux, peer, target["window"], target["pane"]) != target for target in native)):
            raise ValueError("original_group_windows_or_processes_changed")
        if sorted(tmux("list-sessions", "-F", "#{session_id}").splitlines()) != expected_members:
            raise ValueError("unplanned_session_created")
        checks["original_group_windows_and_processes_preserved"] = True
    finally:
        if socket.exists():
            tmux("kill-server")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new evidence file")
    report = {"schema_version": 1, "status": "unverified", "checks": {}, "fixture_pids": [],
              "tmux_version": subprocess.check_output(["tmux", "-V"], text=True).strip(),
              "binary_sha256": hashlib.sha256(binary.read_bytes()).hexdigest(),
              "source_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
              "provider_submissions": 0}
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-old-group-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            report["temporary_root"] = str(root)
            exercise(root, binary, report)
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    report["temporary_root_removed"] = "temporary_root" in report and not Path(report["temporary_root"]).exists()
    try:
        wait_for(lambda: all(pid_absent(pid) for pid in report["fixture_pids"]), "owned_fixture_process_still_present", 4)
        report["fixture_processes_absent"] = True
        if "reason" not in report:
            report["status"] = "tmux_preexisting_group_boundary_verified"
    except (OSError, ValueError) as error:
        report["fixture_processes_absent"] = False
        report.setdefault("reason", str(error))
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    raise SystemExit(main())
