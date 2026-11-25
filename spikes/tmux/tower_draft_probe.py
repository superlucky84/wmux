#!/usr/bin/env python3
"""Exercise existing tmux popup navigation between two live wmux demo panes."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tempfile

from popup_probe import pane_binding, private_json, private_text, tmux_for
from tui_history_probe import attached_client, pid_absent, wait_for, width


def verify_drafts(tmux, root, binary, env, report, panes):
    """Route only the caller and compare visible draft, cursor and history in each pane."""
    auth, research = "auth", "research"
    checks = report["checks"]

    def fmt(tower, expression):
        return tmux("display-message", "-p", "-t", panes[tower], expression).strip()

    def screen(tower):
        return tmux("capture-pane", "-p", "-t", panes[tower])

    def keys(tower, *values):
        tmux("send-keys", "-t", panes[tower], *values)

    def paste(tower, name, text):
        file = root / name
        file.write_text(text, encoding="utf-8")
        tmux("load-buffer", "-b", name, str(file))
        tmux("paste-buffer", "-p", "-d", "-b", name, "-t", panes[tower])

    def first_row(tower):
        rows = re.findall(fr"{tower}_ROW_\d\d", screen(tower))
        return rows[0] if rows else None

    def caret(tower, suffix):
        x, y, visible = map(int, fmt(tower, "#{cursor_x}|#{cursor_y}|#{cursor_flag}").split("|"))
        lines = screen(tower).splitlines()
        if visible != 1 or y >= len(lines) or suffix not in lines[y] or width(lines[y].split(suffix, 1)[0]) != x:
            return None
        return [x, y]

    anchors, drafts, carets = {}, {}, {}
    for tower in panes:
        wait_for(lambda: "실제 에이전트 미연결" in screen(tower), "demo_not_ready")
        paste(tower, tower + "-history", "\n".join(f"{tower}_ROW_{i:02} 한글 기록" for i in range(60)))
        wait_for(lambda: f"{tower}_ROW_59" in screen(tower), "history_paste_not_visible")
        keys(tower, "F5")
        wait_for(lambda: "입력 미리보기입니다." in screen(tower), "local_preview_not_visible")
        latest = first_row(tower)
        keys(tower, "PageUp")
        anchors[tower] = wait_for(lambda: first_row(tower) if first_row(tower) != latest else None,
                                  "history_did_not_scroll")
        suffix = tower + "_TAIL"
        drafts[tower] = [f"{tower}_초안 첫 줄", f"두 번째 줄 {suffix}"]
        paste(tower, tower + "-draft", "\n".join(drafts[tower]))
        wait_for(lambda: all(line in screen(tower) for line in drafts[tower]), "draft_paste_not_visible")
        keys(tower, *["Left"] * len(suffix))
        carets[tower] = wait_for(lambda: caret(tower, suffix), "draft_caret_not_observed")

    bindings = {tower: pane_binding(tmux, pane) for tower, pane in panes.items()}
    socket = root / "tmux.sock"
    pids = report["fixture_pids"]
    with attached_client(tmux, socket, env, pids, 110, 36, session=auth, flags="active-pane") as caller:
        caller_pid = pids[-1]
        with attached_client(tmux, socket, env, pids, 110, 36, session=auth, flags="ignore-size") as observer:
            observer_pid = pids[-1]
            for fd in (caller, observer):
                os.set_blocking(fd, False)
            output = {caller: b"", observer: b""}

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
                "binary": str(binary), "client_pids": [caller_pid],
                "targets": [{"key": ["tower", tower, ""], "binding": binding} for tower, binding in bindings.items()],
            })
            helper = Path(__file__).with_name("popup_probe.py").resolve()
            common = [sys.executable, "-B", str(helper), "--directory", str(root),
                      "--caller-pid", "#{client_pid}", "--source-pane", "#{pane_id}"]
            launch, observe, context = [shlex.quote(shlex.join(common + [mode]))
                                        for mode in ("--launch", "--observe", "--context")]
            route = shlex.quote(str(root / "route-#{client_pid}.conf"))
            private_text(root / "bindings.conf",
                         f"bind-key -T prefix p {{\n run-shell {launch}\n source-file -q -F {route}\n"
                         f" run-shell {observe}\n}}\nbind-key -T prefix q run-shell {context}\n")
            tmux("source-file", str(root / "bindings.conf"))

            def read(name):
                path = root / name
                return json.loads(path.read_text()) if path.exists() else {}

            def current_pane(fd, pid):
                name = f"context-{pid}.json"
                previous = read(name).get("observed_ns")
                os.write(fd, b"\x02q")

                def fresh_pane():
                    row = read(name)
                    if row.get("observed_ns") != previous:
                        return row.get("pane")
                    return None

                return wait(fresh_pane, "fresh_client_pane_not_observed")

            def open_popup():
                previous = read("latest.json").get("launch_id")
                output[caller] = output[observer] = b""
                os.write(caller, b"\x02p")
                wait(lambda: (read("latest.json").get("launch_id") != previous
                              and "합성 대상".encode() in output[caller]), "caller_popup_not_observed")
                if "합성 대상".encode() in output[observer]:
                    raise ValueError("observer_received_caller_popup")

            selection_keys = {None: b"\x1b", auth: b"\r", research: b"\x1b[B" * 3 + b"\r"}

            def finish_popup(tower):
                os.write(caller, selection_keys[tower])

                def finished():
                    row = read("latest.json")
                    return row if row.get("phase") == "finished" else None

                return wait(finished, "popup_did_not_finish")

            def choose(tower=None):
                open_popup()
                result = finish_popup(tower)
                if tower is None:
                    if result.get("outcome") != "cancelled":
                        raise ValueError("popup_cancel_not_observed")
                    return
                if (result.get("outcome") != "callback_finished_unconfirmed"
                        or result.get("intent", {}).get("tower_id") != tower
                        or current_pane(caller, caller_pid) != panes[tower]
                        or current_pane(observer, observer_pid) != panes[auth]):
                    raise ValueError("tower_navigation_misdirected")

            def verify_state(tower, focused=True):
                other = research if tower == auth else auth
                text = screen(tower)
                if (not all(line in text for line in drafts[tower]) or drafts[other][0] in text
                        or first_row(tower) != anchors[tower]):
                    raise ValueError(f"{tower}_draft_or_history_changed")
                if focused:
                    position = caret(tower, tower + "_TAIL")
                    if position is None:
                        raise ValueError(f"{tower}_caret_not_restored")
                    return position
                if fmt(tower, "#{cursor_flag}") != "0":
                    raise ValueError(f"{tower}_list_focus_not_preserved")
                return None

            def edit(tower):
                suffix = tower + "_TAIL"
                os.write(caller, b"EDIT_")
                drafts[tower][1] = drafts[tower][1].replace(suffix, "EDIT_" + suffix)
                wait(lambda: drafts[tower][1] in screen(tower), "caller_edit_not_at_expected_caret")
                verify_state(tower)

            choose()
            if current_pane(caller, caller_pid) != panes[auth] or verify_state(auth) != carets[auth]:
                raise ValueError("cancel_changed_origin")
            checks["cancel_keeps_auth_draft_and_caret"] = True

            choose(research)
            if verify_state(research) != carets[research]:
                raise ValueError("research_caret_changed")
            edit(research)
            os.write(caller, b"\t")
            wait(lambda: fmt(research, "#{cursor_flag}") == "0", "research_list_focus_not_observed")
            checks["research_edit_stays_in_research"] = True

            choose(auth)
            if verify_state(auth) != carets[auth]:
                raise ValueError("auth_caret_changed")
            edit(auth)
            verify_state(research, focused=False)
            checks["auth_round_trip_keeps_independent_edit_state"] = True

            def clock(tower):
                elapsed = re.search(r"·\s+(\d+)s", screen(tower))
                return int(elapsed[1]) if elapsed else -1

            elapsed = clock(research)
            if elapsed < 0:
                raise ValueError("research_clock_not_visible")
            next_status_tick = (elapsed // 8 + 1) * 8
            wait_for(lambda: clock(research) >= next_status_tick, "research_status_tick_not_observed", 12)
            verify_state(research, focused=False)
            checks["research_status_tick_while_away"] = next_status_tick

            tmux("resize-window", "-t", bindings[research]["window"], "-x", "80", "-y", "26")
            wait(lambda: fmt(research, "#{pane_width}|#{pane_height}") == "80|26"
                 and "메시지 작성" in screen(research) and "세션  3" not in screen(research), "research_resize_not_rendered")
            choose(research)
            verify_state(research, focused=False)
            os.write(caller, b"\t")
            wait(lambda: caret(research, research + "_TAIL"), "research_caret_not_restored_after_resize")
            verify_state(research)
            verify_state(auth)
            checks["away_resize_restores_research_history_focus_and_caret"] = True

            choose(auth)
            open_popup()
            tmux("respawn-pane", "-k", "-t", panes[research], str(binary))
            replacement = pane_binding(tmux, panes[research])
            pids.append(replacement["pid"])
            if replacement["pid"] == bindings[research]["pid"]:
                raise ValueError("research_fixture_was_not_replaced")
            wait(lambda: "실제 에이전트 미연결" in screen(research), "replacement_demo_not_ready")
            result = finish_popup(research)
            if (result.get("outcome") != "target_replaced"
                    or current_pane(caller, caller_pid) != panes[auth]
                    or current_pane(observer, observer_pid) != panes[auth]):
                raise ValueError("stale_tower_selection_was_not_rejected")
            if drafts[research][0] in screen(research) or first_row(research):
                raise ValueError("old_draft_or_history_reached_replacement")
            verify_state(auth)
            checks["stale_tower_intent_rejected_after_demo_restart"] = True

    report["tower_panes"] = panes


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new evidence file")
    env = {k: v for k, v in os.environ.items() if k not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    report = {"schema_version": 1, "status": "unverified", "checks": {}, "fixture_pids": [],
              "tmux_version": subprocess.check_output(["tmux", "-V"], text=True).strip(),
              "binary_sha256": hashlib.sha256(binary.read_bytes()).hexdigest(),
              "source_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
              "provider_submissions": 0}
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-tower-drafts-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            report["temporary_root"] = str(root)
            tmux = tmux_for(root, env)
            panes = {}
            try:
                for tower in ("auth", "research"):
                    pane, server_pid, pane_pid = tmux("new-session", "-d", "-s", tower, "-x", "110", "-y", "36",
                                                     "-P", "-F", "#{pane_id}|#{pid}|#{pane_pid}", str(binary)).strip().split("|")
                    panes[tower] = pane
                    if not report["fixture_pids"]:
                        report["fixture_pids"].append(int(server_pid))
                    report["fixture_pids"].append(int(pane_pid))
                tmux("set-option", "-g", "status", "off")
                tmux("set-option", "-s", "set-clipboard", "off")
                verify_drafts(tmux, root, binary, env, report, panes)
            finally:
                if (root / "tmux.sock").exists():
                    tmux("kill-server")
        for pid in report["fixture_pids"]:
            wait_for(lambda: pid_absent(pid), "fixture_process_still_present", 4)
        report["status"] = "tmux_tower_drafts_verified"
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
