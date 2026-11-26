#!/usr/bin/env python3
"""Join a helper view to an existing tmux group through the real popup; owned server only."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shlex
import subprocess
import sys
import tempfile
import uuid

import grouped_window_probe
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

    def sizes(exclude=None):
        rows = tmux("list-clients", "-F", "#{client_pid}|#{window_id}|#{window_width}x#{window_height}").splitlines()
        return sorted(row for row in rows if row.split("|", 1)[0] != str(exclude))

    def selected(session):
        return tmux("display-message", "-p", "-t", session, "#{window_id}").strip()

    def sessions():
        return sorted(tmux("list-sessions", "-F", "#{session_id}").splitlines())

    destination_format = "#{session_id}|#{window_id}|#{pane_id}"
    try:
        original, initial_window, initial_pane, server = tmux(
            # Matching the caller size avoids a second pane resize; libedit then misplaces the first line's cursor.
            "new-session", "-d", "-s", "source", "-x", "100", "-y", "30", "-P", "-F",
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
        tmux("set-window-option", "-g", "window-size", "smallest")
        tmux("select-pane", "-t", initial_pane)
        peer = tmux("new-session", "-d", "-t", original, "-s", "group-peer", "-P", "-F", "#{session_id}").strip()
        group = session_info(tmux, original)["group"]
        members = sorted((original, peer))
        original_windows = windows(tmux, original)
        if not group or group_members(tmux, group) != members or windows(tmux, peer) != original_windows:
            raise ValueError("preexisting_group_not_observed")

        def read(name, default=None):
            path = root / name
            return json.loads(path.read_text()) if path.exists() else default

        def screen(target):
            return tmux("capture-pane", "-p", "-t", target["pane"])

        for tag, target in zip("ABC", native):
            wait_for(lambda: f"WMUX_{tag}>" in screen(target), "synthetic_pane_not_started")

        keys = [("tower", "auth", ""), ("session", "auth", "auth-claude"), ("session", "auth", "auth-codex")]
        # The caller is the smallest client, so any change in the size-relevant client set would show.
        with attached_client(tmux, socket, env, pids, 100, 30, session=original, flags="active-pane") as caller:
            caller_pid = pids[-1]
            with attached_client(tmux, socket, env, pids, 120, 38, session=original) as second:
                second_pid = pids[-1]
                with attached_client(tmux, socket, env, pids, 120, 38, session=peer) as observer:
                    observer_pid = pids[-1]
                    output = {caller: b"", second: b"", observer: b""}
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

                    wait(lambda: all(row.endswith("|" + initial_window + "|100x30") for row in sizes()),
                         "smallest_client_size_not_observed")
                    baseline_sizes = sizes(caller_pid)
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
                                 f" run-shell {observe}\n}}\nbind-key -T prefix q run-shell {context}\n"
                                 f"bind-key -T prefix u switch-client -t {shlex.quote(original)}\n")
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

                    def others_unchanged():
                        confirm_context(second, second_pid, original, initial_pane)
                        confirm_context(observer, observer_pid, peer, initial_pane)
                        if selected(original) != initial_window or selected(peer) != initial_window:
                            raise ValueError("existing_member_selection_changed")
                        if sizes(caller_pid) != baseline_sizes:
                            report["observed_sizes"] = sizes()
                            raise ValueError("shared_window_size_changed")

                    def choose(index, outcome, kind):
                        previous = read("latest.json", {}).get("launch_id")
                        for fd in output:
                            output[fd] = b""
                        os.write(caller, b"\x02p")
                        title = "합성 대상".encode()
                        wait(lambda: read("latest.json", {}).get("launch_id") != previous and title in output[caller],
                             "caller_popup_not_observed")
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
                        return result

                    draft = "한글 초안 JOIN_TAIL"
                    os.write(caller, draft.encode())
                    wait(lambda: draft in screen(native[0]), "caller_draft_not_visible")
                    os.write(caller, b"\x01")
                    try:
                        wait(lambda: tmux("display-message", "-p", "-t", initial_pane, "#{cursor_x}").strip() == "8",
                             "origin_edit_point_not_observed")
                    except ValueError:
                        report["edit_point_diagnostic"] = {
                            "cursor": tmux("display-message", "-p", "-t", initial_pane,
                                           "#{cursor_x},#{cursor_y}|#{pane_width}x#{pane_height}").strip(),
                            "screen": [line for line in screen(native[0]).splitlines() if line.strip()][-3:]}
                        raise

                    def approve(pending, group=None):
                        # Stands in for "allow once" on the hold screen: the exact hook commands shown are
                        # approved, and the exact group shown is granted for the next move only.
                        manifest = read("manifest.json")
                        manifest["approved_view_hooks"] = manifest.get("approved_view_hooks", []) + pending
                        if group:
                            manifest["group_join_once"] = group
                        private_json(root / "manifest.json", manifest)

                    def setting(value):
                        manifest = read("manifest.json")
                        manifest["join_existing_tmux_group"] = value
                        private_json(root / "manifest.json", manifest)

                    held = "candidate_requires_source_without_other_group_members"
                    shown_group = {"group": group, "members": members}

                    def marker():
                        return tmux("show-options", "-gqv", "@wmux_fixture_hook").strip()

                    approved_command = "set-option -g @wmux_fixture_hook fired"
                    tmux("set-hook", "-g", "client-session-changed", approved_command)
                    result = choose(2, held, "create_view")
                    pending = result.get("pending_view_hooks", [])
                    if [(item["scope"], item["hook"], item["command"]) for item in pending] != [
                            ("global", "client-session-changed", approved_command)]:
                        report["pending_view_hooks"] = pending
                        raise ValueError("pending_hook_not_reported_exactly")
                    if result.get("pending_group_join") != shown_group:
                        raise ValueError("pending_group_not_reported_exactly")
                    confirm_context(caller, caller_pid, original, initial_pane)
                    others_unchanged()
                    if sessions() != members or marker():
                        raise ValueError("hook_hold_changed_server")
                    checks["existing_group_and_unapproved_hook_hold_on_one_screen_by_default"] = {
                        "group_members": len(members),
                        "pending": [{key: item[key] for key in ("scope", "hook", "command_sha256")} for item in pending]}

                    approve(pending, result["pending_group_join"])
                    choose(2, "callback_finished_unconfirmed", "create_view")
                    manifest = read("manifest.json")
                    owner = manifest["owner"]
                    view = owner["view"]
                    if (owner["members"] != sorted(members + [view]) or group_members(tmux, group) != owner["members"]
                            or windows(tmux, view) != original_windows):
                        raise ValueError("joined_view_membership_not_exact")
                    if owner.get("group_join") != "once" or "group_join_once" in manifest:
                        raise ValueError("one_time_grant_not_consumed")
                    confirm_context(caller, caller_pid, view, native[2]["pane"])
                    others_unchanged()
                    if marker() != "fired":
                        raise ValueError("approved_hook_did_not_run")
                    checks["allow_once_joins_and_approved_hook_runs_when_caller_enters_view"] = True
                    os.write(caller, b"JOIN_VIEW_C\r")
                    wait(lambda: read("input-C.json") == ["JOIN_VIEW_C"], "view_input_not_delivered")
                    if read("input-A.json") or read("input-B.json") or draft not in screen(native[0]):
                        raise ValueError("view_input_reached_other_pane")
                    checks["shared_original_moves_only_caller_into_joined_view"] = True
                    caller_view = [row for row in sizes() if row.startswith(f"{caller_pid}|")]
                    if caller_view != [f"{caller_pid}|{native[2]['window']}|100x30"]:
                        report["observed_sizes"] = sizes()
                        raise ValueError("caller_view_window_size_unexpected")
                    checks["switching_existing_caller_keeps_other_clients_window_size"] = {
                        "other_clients": baseline_sizes, "caller_in_view": caller_view[0]}

                    choose(1, "callback_finished_unconfirmed", "owned_view")
                    confirm_context(caller, caller_pid, view, native[1]["pane"])
                    others_unchanged()
                    os.write(caller, b"JOIN_VIEW_B\r")
                    wait(lambda: read("input-B.json") == ["JOIN_VIEW_B"], "owned_view_input_not_delivered")
                    if read("input-A.json") or read("input-C.json") != ["JOIN_VIEW_C"]:
                        raise ValueError("owned_view_input_reached_other_pane")
                    checks["joined_view_is_reused_while_caller_uses_it"] = True

                    tmux("set-hook", "-g", "client-session-changed", "set-option -g @wmux_fixture_hook changed")
                    result = choose(2, "view_hooks_present", None)
                    if (len(result.get("pending_view_hooks", [])) != 1
                            or result["pending_view_hooks"][0]["command_sha256"] == pending[0]["command_sha256"]):
                        raise ValueError("changed_hook_command_not_reported")
                    confirm_context(caller, caller_pid, view, native[1]["pane"])
                    others_unchanged()
                    if marker() != "fired" or sessions() != sorted(members + [view]):
                        raise ValueError("changed_hook_hold_changed_server")
                    tmux("set-hook", "-g", "client-session-changed", approved_command)
                    checks["changed_hook_command_holds_reuse_until_confirmed_again"] = True

                    os.write(caller, b"\x02u")
                    wait(lambda: any(line == f"{caller_pid}|{original}" for line in
                                     tmux("list-clients", "-F", "#{client_pid}|#{session_id}").splitlines()),
                         "caller_did_not_return_to_original")
                    result = choose(0, "callback_finished_unconfirmed", "same_window")
                    if result.get("previous_view_cleanup") != "removed" or sessions() != members:
                        raise ValueError("returned_caller_view_not_removed")
                    confirm_context(caller, caller_pid, original, initial_pane)
                    others_unchanged()
                    os.write(caller, b"X\x05\r")
                    wait(lambda: read("input-A.json") == ["X" + draft], "origin_draft_or_edit_point_changed")
                    if any(binding(tmux, member, target["window"], target["pane"]) != target
                           for member in members for target in native):
                        raise ValueError("existing_group_processes_changed")
                    checks["cleanup_after_return_restores_exact_existing_group"] = True
                    tmux("set-hook", "-gu", "client-session-changed")

                    # The one-time grant ended with the view; the next cross-window move asks again.
                    result = choose(2, held, "create_view")
                    if result.get("pending_group_join") != shown_group or result.get("pending_view_hooks") or sessions() != members:
                        raise ValueError("one_time_grant_outlived_view")
                    confirm_context(caller, caller_pid, original, initial_pane)
                    others_unchanged()
                    checks["one_time_grant_ends_with_view_cleanup"] = True

                    # A grant applies only to the exact group shown; a member added since then asks again.
                    approve([], shown_group)
                    late = tmux("new-session", "-d", "-t", original, "-s", "late-peer", "-P", "-F", "#{session_id}").strip()
                    result = choose(2, held, "create_view")
                    grown = sorted(members + [late])
                    if (result.get("pending_group_join") != {"group": group, "members": grown} or sessions() != grown
                            or "group_join_once" in read("manifest.json")):
                        raise ValueError("stale_grant_applied_to_changed_group")
                    tmux("kill-session", "-t", late)
                    if sessions() != members:
                        raise ValueError("late_member_not_removed")
                    confirm_context(caller, caller_pid, original, initial_pane)
                    others_unchanged()
                    checks["one_time_grant_bound_to_exact_group_members"] = True

                    # Even an approved hook may change the shared group; that cannot be undone.
                    tmux("set-hook", "-g", "session-created", "new-window -d /bin/sleep 60")
                    result = choose(2, held, "create_view")
                    if windows(tmux, original) != original_windows:
                        raise ValueError("hold_ran_structural_hook")
                    approve(result["pending_view_hooks"], result["pending_group_join"])
                    result = choose(2, "view_join_changed_group:removed", "create_view")
                    added = sorted(set(windows(tmux, original)) - set(original_windows))
                    remaining = [item["hook"] for item in read("manifest.json").get("approved_view_hooks", [])]
                    if ([item["hook"] for item in result.get("revoked_view_hooks", [])] != ["session-created"]
                            or "session-created" in remaining or sessions() != members or len(added) != 1
                            or windows(tmux, peer) != windows(tmux, original)):
                        report["post_create_hold"] = {"outcome": result.get("outcome"), "added_windows": added,
                                                      "remaining": remaining}
                        raise ValueError("post_create_hold_not_exact")
                    pids.append(int(tmux("display-message", "-p", "-t", original + ":" + added[0], "#{pane_pid}").strip()))
                    confirm_context(caller, caller_pid, original, initial_pane)
                    others_unchanged()
                    with_hook_window = windows(tmux, original)
                    result = choose(2, held, "create_view")
                    if ([item["hook"] for item in result.get("pending_view_hooks", [])] != ["session-created"]
                            or "group_join_once" in read("manifest.json")
                            or windows(tmux, original) != with_hook_window or sessions() != members):
                        raise ValueError("revoked_hook_ran_again")
                    checks["structural_change_by_approved_hook_holds_and_revokes_approval"] = {
                        "hook_window_remains_in_existing_group": True, "next_attempt_holds_before_creation": True}
                    tmux("set-hook", "-gu", "session-created")
                    tmux("kill-window", "-t", original + ":" + added[0])
                    confirm_context(caller, caller_pid, original, initial_pane)
                    others_unchanged()

                    # With the setting on, the same move joins without asking; cleanup still restores the group.
                    setting(True)
                    choose(2, "callback_finished_unconfirmed", "create_view")
                    owner = read("manifest.json")["owner"]
                    if owner.get("group_join") != "setting" or group_members(tmux, group) != sorted(members + [owner["view"]]):
                        raise ValueError("setting_join_not_exact")
                    confirm_context(caller, caller_pid, owner["view"], native[2]["pane"])
                    others_unchanged()
                    os.write(caller, b"\x02u")
                    wait(lambda: any(line == f"{caller_pid}|{original}" for line in
                                     tmux("list-clients", "-F", "#{client_pid}|#{session_id}").splitlines()),
                         "caller_did_not_return_to_original")
                    result = choose(0, "callback_finished_unconfirmed", "same_window")
                    if result.get("previous_view_cleanup") != "removed" or sessions() != members:
                        raise ValueError("setting_view_not_removed")
                    confirm_context(caller, caller_pid, original, initial_pane)
                    others_unchanged()
                    setting(False)
                    checks["setting_on_joins_without_asking_and_cleans_up"] = True

        # The same approval rule applies when the original has no group yet.
        solo, solo_window, solo_pane = tmux("new-session", "-d", "-s", "solo", "-x", "100", "-y", "30", "-P", "-F",
                                            destination_format, "/bin/sleep", "60").strip().split("|")
        pids.append(binding(tmux, solo, solo_window, solo_pane)["pid"])
        before_solo = sessions()
        tmux("set-hook", "-g", "session-created", "set-option -g @wmux_solo_hook fired")
        try:
            grouped_window_probe.create_view(tmux, solo, uuid.uuid4().hex)
        except grouped_window_probe.ViewPending as error:
            solo_pending = error.hooks
        else:
            raise ValueError("standalone_hook_not_held")
        if sessions() != before_solo or tmux("show-options", "-gqv", "@wmux_solo_hook").strip():
            raise ValueError("standalone_hold_changed_server")
        solo_owner = grouped_window_probe.create_view(tmux, solo, uuid.uuid4().hex, False, solo_pending)
        if (tmux("show-options", "-gqv", "@wmux_solo_hook").strip() != "fired"
                or grouped_window_probe.release_view(tmux, solo_owner) != "removed" or sessions() != before_solo):
            raise ValueError("standalone_approved_view_not_exact")
        tmux("set-hook", "-gu", "session-created")
        tmux("kill-session", "-t", solo)
        checks["standalone_original_uses_same_hook_approval"] = True

        if windows(tmux, original) != original_windows or windows(tmux, peer) != original_windows:
            raise ValueError("original_group_windows_changed")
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
              "source_sha256": {name: hashlib.sha256(Path(__file__).with_name(name).read_bytes()).hexdigest()
                                for name in ("existing_group_join_probe.py", "grouped_window_probe.py")},
              "provider_submissions": 0, "user_configuration_changed": False, "product_implemented": False,
              "product_policy": "2026-11-26 user decision: existing groups held unless join_existing_tmux_group or allow-once; view hooks need exact command approval"}
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-join-group-", dir="/tmp") as temporary:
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
            report["status"] = "tmux_existing_group_join_candidate_verified"
    except (OSError, ValueError) as error:
        report["fixture_processes_absent"] = False
        report.setdefault("reason", str(error))
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    raise SystemExit(main())
