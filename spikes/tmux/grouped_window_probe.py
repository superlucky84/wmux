#!/usr/bin/env python3
"""Phase 0 grouped-window candidate; isolated tmux, synthetic panes, no provider."""
import argparse
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import struct
import subprocess
import sys
import tempfile
import termios
import time
import uuid

from popup_probe import clients, intent_key, private_json, private_text, tmux_for


class SessionMissing(ValueError):
    pass


def checked_id(value, prefix):
    if not isinstance(value, str) or not re.fullmatch(re.escape(prefix) + r"\d+", value):
        raise ValueError("native_identity_invalid")
    return value


def target_path(session, binding):
    return (checked_id(session, "$") + ":" + checked_id(binding["window"], "@") + "." +
            checked_id(binding["pane"], "%"))


def session_info(tmux, session):
    checked_id(session, "$")
    if session not in tmux("list-sessions", "-F", "#{session_id}").splitlines():
        raise SessionMissing("owned_session_missing")
    fields = ("session_id", "session_name", "session_group", "session_group_size", "session_attached", "@wmux_phase0_owner")
    values = tmux("display-message", "-p", "-t", session, "|".join("#{" + field + "}" for field in fields)).strip().split("|")
    if len(values) != len(fields) or values[0] != session:
        raise ValueError("session_identity_changed")
    return dict(zip(("id", "name", "group", "group_size", "attached", "marker"), values))


def windows(tmux, session):
    return sorted(tmux("list-windows", "-t", checked_id(session, "$"), "-F", "#{window_id}").splitlines())


def binding(tmux, session, window, pane):
    target = target_path(session, {"window": window, "pane": pane})
    values = tmux("display-message", "-p", "-t", target, "#{session_id}|#{window_id}|#{pane_id}|#{pane_pid}|#{pane_dead}").strip().split("|")
    if len(values) != 5 or values[:3] != [session, window, pane] or values[4] != "0":
        raise ValueError("native_pane_binding_changed")
    start = subprocess.check_output(["ps", "-p", values[3], "-o", "lstart="], text=True, timeout=3).strip()
    return {"window": window, "pane": pane, "pid": int(values[3]), "start": start}


def group_members(tmux, group):
    return sorted(line.split("|", 1)[0] for line in tmux("list-sessions", "-F", "#{session_id}|#{session_group}").splitlines()
                  if line.split("|", 1)[1] == group)


# Hooks that run only because a helper view is created, entered or removed.
VIEW_HOOKS = ("session-created", "session-closed", "client-session-changed",
              "after-new-session", "after-set-option", "after-switch-client", "after-kill-session")


class ViewPending(ValueError):
    """Hold shown on one screen: joining an existing group and/or hooks not approved by exact command."""
    def __init__(self, hooks, group=None):
        super().__init__("candidate_requires_source_without_other_group_members" if group else "view_hooks_present")
        self.hooks = hooks
        self.group = group


class ViewChangedGroup(ValueError):
    def __init__(self, cleanup, hooks):
        super().__init__("view_join_changed_group:" + cleanup)
        self.hooks = hooks


def view_hooks(tmux, original):
    found = []
    for scope, arguments in (("global", ("-g",)), ("session", ("-t", checked_id(original, "$")))):
        for line in tmux("show-hooks", *arguments).splitlines():
            name, _, command = line.partition(" ")
            hook = name.split("[", 1)[0]
            if hook in VIEW_HOOKS and command.strip():
                found.append({"scope": scope, "hook": hook, "command": command.strip(),
                              "command_sha256": hashlib.sha256(command.strip().encode()).hexdigest()})
    return sorted(found, key=lambda item: (item["scope"], item["hook"], item["command_sha256"]))


def hook_key(item):
    return (item["scope"], item["hook"], item["command_sha256"])


def unapproved_hooks(tmux, original, approved):
    allowed = {hook_key(item) for item in approved}
    return [item for item in view_hooks(tmux, original) if hook_key(item) not in allowed]


def require_approved_hooks(tmux, original, approved):
    pending = unapproved_hooks(tmux, original, approved)
    if pending:
        raise ViewPending(pending)


def group_state(tmux, members):
    return {"windows": windows(tmux, members[0]),
            "selected": {member: tmux("display-message", "-p", "-t", member, "#{window_id}").strip() for member in members},
            "clients": sorted(tmux("list-clients", "-F", "#{client_pid}|#{session_id}").splitlines()),
            # tmux sizes windows lazily, so only windows that clients currently show are compared.
            "sizes": sorted(tmux("list-clients", "-F", "#{client_pid}|#{window_id}|#{window_width}x#{window_height}").splitlines())}


def owner_members(owner):
    return owner.get("members") or sorted((owner["original"], owner["view"]))


def create_view(tmux, original, marker, join_existing_group=False, approved_hooks=(), join_once=None):
    """join_existing_group is the user's setting; join_once is a one-time grant for the exact group shown."""
    source = session_info(tmux, original)
    members = group_members(tmux, source["group"]) if source["group"] else [original]
    group = None
    if members != [original]:
        group = {"group": source["group"], "members": members}
        if join_existing_group is True or join_once == group:
            group = None
    pending = unapproved_hooks(tmux, original, approved_hooks)
    if group or pending:
        raise ViewPending(pending, group)
    before = group_state(tmux, members)
    name = "wmux-view-" + marker[:12]
    size = tmux("show-options", "-t", original, "-v", "default-size").strip()
    if not size:
        size = tmux("show-options", "-g", "-v", "default-size").strip()
    if not re.fullmatch(r"\d+x\d+", size):
        raise ValueError("source_default_size_unknown")
    width, height = size.split("x")
    destroy = tmux("show-options", "-g", "-v", "destroy-unattached").strip()
    if destroy not in ("off", "on", "keep-last", "keep-group"):
        raise ValueError("destroy_unattached_unknown")
    command = ["new-session", "-d", "-t", original, "-s", name, "-x", width, "-y", height, "-P", "-F", "#{session_id}"]
    if destroy != "off":
        # The detached view would be destroyed before the caller enters it. Override only on the
        # owned view, in the same command list, so the server loop cannot run in between.
        command += [";", "set-option", "-t", "=" + name + ":", "destroy-unattached", "off"]
    view = tmux(*command).strip()
    tmux("set-option", "-t", view, "@wmux_phase0_owner", marker)
    info = session_info(tmux, view)
    owner = {"original": original, "view": view, "marker": marker, "group": info["group"], "default_size": size,
             "destroy_unattached": destroy}
    owner["members"] = sorted(members + [view])
    if members != [original]:
        # A one-time grant lasts as long as this view; cleanup ends it.
        owner["group_join"] = "setting" if join_existing_group is True else "once"
    # Approved hooks have run by now. Hooks added after the check, or approved hooks that changed
    # the group, cannot be undone, so hold the move and remove only the owned view.
    hooks = view_hooks(tmux, original)
    allowed = {hook_key(item) for item in approved_hooks}
    if any(hook_key(item) not in allowed for item in hooks) or group_state(tmux, members) != before:
        raise ViewChangedGroup(release_view(tmux, owner), hooks)
    if group_members(tmux, info["group"]) != owner_members(owner) or windows(tmux, original) != windows(tmux, view):
        raise ValueError("view_group_not_exact")
    return owner


# tmux 3.8 removed the active-pane client flag, so each window has one pane selection shared by its clients.
SHARED_PANE_FROM = (3, 8)


def server_version(tmux):
    match = re.search(r"(\d+)\.(\d+)", tmux("display-message", "-p", "#{version}").strip())
    if not match:
        raise ValueError("tmux_version_unknown")
    return int(match.group(1)), int(match.group(2))


def pane_mode(tmux, caller):
    """client: the caller has its own pane selection. shared: tmux 3.8+, where selecting a pane does it for everyone."""
    if "active-pane" in caller["flags"].split(","):
        return "client"
    if server_version(tmux) >= SHARED_PANE_FROM:
        return "shared"
    raise ValueError("calling_client_independent_pane_flag_missing")


def shared_pane_shown_elsewhere(tmux, caller_pid, session, target):
    """With a shared selection, the move is held unless the pane is already selected or no other client shows its window."""
    if tmux("display-message", "-p", "-t", target_path(session, target), "#{pane_active}").strip() == "1":
        return False
    return any(pid != str(caller_pid) and window == target["window"] for pid, window in
               (line.split("|", 1) for line in tmux("list-clients", "-F", "#{client_pid}|#{window_id}").splitlines()))


def modal_check(target):
    """tmux 3.8 modal pane: while a window has one, select-pane to any other pane is ignored without an error.

    Older versions do not know the variable and expand it to empty, so the same check holds on every version.
    """
    pane = checked_id(target["pane"], "%")
    return "#{||:#{==:#{window_modal_pane},},#{==:#{window_modal_pane}," + pane + "}}"


def modal_pane_blocks(tmux, session, target):
    modal = tmux("display-message", "-p", "-t", target_path(session, target), "#{window_modal_pane}").strip()
    return modal not in ("", target["pane"])


def pane_check(caller, target, mode):
    if mode == "client":
        return "#{m:*active-pane*,#{client_flags}}"
    if mode != "shared":
        raise ValueError("pane_mode_unknown")
    window, own = checked_id(target["window"], "@"), checked_id(caller["session"], "$")
    # Sessions whose current window is the target and that have a client other than the caller.
    shown = ("#{S:#{?#{&&:#{==:#{window_id}," + window + "},#{e|>:#{session_attached},#{?#{==:#{session_id}," +
             own + "},1,0}}},x,}}")
    return "#{||:#{==:#{pane_active},1},#{==:" + shown + ",}}"


def and_format(checks):
    condition = checks[-1]
    for check in reversed(checks[:-1]):
        condition = "#{&&:" + check + "," + condition + "}"
    return condition


def navigation_kind(caller, original, source, target, rows, owner=None):
    if owner and caller["session"] == owner["view"]:
        return "owned_view"
    if caller["session"] != original:
        raise ValueError("calling_client_source_changed")
    if source["window"] == target["window"]:
        return "same_window"
    attached = [row for row in rows.values() if row["session"] == original]
    if not any(row["pid"] == caller["pid"] for row in attached):
        raise ValueError("calling_client_missing")
    return "create_view" if len(attached) > 1 else "single_window"


def direct_route(caller, original, target, kind, mode="client"):
    if (kind not in ("same_window", "single_window") or caller.get("session") != original
            or type(caller.get("pid")) is not int or caller["pid"] <= 1
            or not re.fullmatch(r"\d+", caller.get("created", ""))
            or not re.fullmatch(r"[A-Za-z0-9_-]+", caller.get("session_name", ""))
            or type(target.get("pid")) is not int or target["pid"] <= 1):
        raise ValueError("direct_callback_identity_invalid")
    full = target_path(original, target)
    checks = ["#{==:#{session_id}," + original + "}", "#{==:#{client_pid}," + str(caller["pid"]) + "}",
              "#{==:#{client_created}," + caller["created"] + "}",
              "#{==:#{client_session}," + caller["session_name"] + "}", pane_check(caller, target, mode),
              "#{==:#{window_id}," + target["window"] + "}", "#{==:#{pane_pid}," + str(target["pid"]) + "}",
              "#{==:#{pane_dead},0}", modal_check(target)]
    action = "select-pane -t " + shlex.quote(full)
    if kind == "same_window":
        checks.append("#{==:#{window_active},1}")
    else:
        checks.append("#{==:#{session_attached},1}")
        action = "select-window -t " + shlex.quote(original + ":" + target["window"]) + " ; " + action
    return "if-shell -F -t " + shlex.quote(full) + " " + shlex.quote(and_format(checks)) + " " + shlex.quote(action) + "\n"


def owner_checks(owner):
    original, view = checked_id(owner["original"], "$"), checked_id(owner["view"], "$")
    if (original == view or not re.fullmatch(r"[a-f0-9]{32}", owner["marker"])
            or not re.fullmatch(r"[A-Za-z0-9_-]+", owner["group"])):
        raise ValueError("view_owner_identity_invalid")
    source_member = ("#{S:#{?#{&&:#{==:#{session_id}," + original + "},#{==:#{session_group}," +
                     owner["group"] + "}},1,}}")
    return ["#{==:#{session_id}," + view + "}", "#{==:#{@wmux_phase0_owner}," + owner["marker"] + "}",
            "#{==:#{session_group}," + owner["group"] + "}",
            "#{==:#{session_group_size}," + str(len(owner_members(owner))) + "}",
            "#{==:" + source_member + ",1}"]


def view_route(caller, owner, target, mode="client"):
    if (type(caller.get("pid")) is not int or caller["pid"] <= 1
            or not re.fullmatch(r"\d+", caller.get("created", ""))
            or not re.fullmatch(r"[A-Za-z0-9_-]+", caller.get("session_name", ""))
            or caller.get("session") not in (owner["original"], owner["view"])
            or type(target.get("pid")) is not int or target["pid"] <= 1):
        raise ValueError("view_callback_identity_invalid")
    full = target_path(owner["view"], target)
    checks = owner_checks(owner) + ["#{==:#{client_pid}," + str(caller["pid"]) + "}",
        "#{==:#{client_created}," + caller["created"] + "}", "#{==:#{client_session}," + caller["session_name"] + "}",
        pane_check(caller, target, mode), "#{==:#{session_attached}," +
        ("1" if caller["session"] == owner["view"] else "0") + "}",
        "#{==:#{window_id}," + target["window"] + "}", "#{==:#{pane_pid}," + str(target["pid"]) + "}", "#{==:#{pane_dead},0}",
        modal_check(target)]
    if caller["session"] == owner["original"]:
        # The view is only needed while another client stays on the original. Without it, leaving the
        # original could also let destroy-unattached remove that session, so hold the move.
        source_attached = ("#{S:#{?#{==:#{session_id}," + checked_id(owner["original"], "$") + "},#{session_attached},}}")
        checks.append("#{e|>=:" + source_attached + ",2}")
    action = ("switch-client -t " + shlex.quote(owner["view"]) + " ; select-window -t " +
              shlex.quote(owner["view"] + ":" + target["window"]) + " ; select-pane -t " + shlex.quote(full))
    return "if-shell -F -t " + shlex.quote(full) + " " + shlex.quote(and_format(checks)) + " " + shlex.quote(action) + "\n"


def validate_view(tmux, owner, caller_pid):
    source, view = session_info(tmux, owner["original"]), session_info(tmux, owner["view"])
    if view["marker"] != owner["marker"]:
        raise ValueError("view_owner_marker_changed")
    if (source["group"] != owner["group"] or view["group"] != owner["group"]
            or group_members(tmux, owner["group"]) != owner_members(owner)
            or windows(tmux, owner["original"]) != windows(tmux, owner["view"])):
        raise ValueError("view_group_changed")
    if any(row["session"] == owner["view"] and row["pid"] != caller_pid for row in clients(tmux).values()):
        raise ValueError("view_has_unexpected_client")


def release_view(tmux, owner):
    try:
        view = session_info(tmux, owner["view"])
    except SessionMissing:
        return "already_absent"
    except (OSError, subprocess.SubprocessError):
        return "retained_view_unavailable"
    if view["marker"] != owner["marker"]:
        return "retained_owner_marker_changed"
    try:
        source = session_info(tmux, owner["original"])
    except SessionMissing:
        return "retained_source_missing"
    except (OSError, subprocess.SubprocessError):
        return "retained_source_unavailable"
    if (source["group"] != owner["group"] or view["group"] != owner["group"]
            or group_members(tmux, owner["group"]) != owner_members(owner)):
        return "retained_group_changed"
    if any(row["session"] == owner["view"] for row in clients(tmux).values()):
        return "retained_attached_client"
    if windows(tmux, owner["original"]) != windows(tmux, owner["view"]):
        return "retained_windows_not_shared"
    condition = and_format(owner_checks(owner) + ["#{==:#{session_attached},0}"])
    tmux("if-shell", "-F", "-t", owner["view"], condition, "kill-session -t " + shlex.quote(owner["view"]))
    try:
        session_info(tmux, owner["view"])
        return "retained_native_guard"
    except SessionMissing:
        return "removed"


def launch(directory, caller_pid, session, window, pane):
    tmux = tmux_for(directory)
    manifest = json.loads((directory / "manifest.json").read_text())
    report = {"launch_id": uuid.uuid4().hex, "phase": "started", "caller_pid": caller_pid}
    route = directory / "route.conf"
    private_text(route, "# no navigation selected\n")
    try:
        caller = clients(tmux).get(caller_pid)
        if (caller_pid != manifest["caller_pid"] or not caller or caller["session"] != session
                or session not in (manifest["original"], manifest.get("owner", {}).get("view"))):
            raise ValueError("calling_client_not_fixture")
        caller["session_name"] = session_info(tmux, session)["name"]
        mode = pane_mode(tmux, caller)
        report["pane_mode"] = mode
        source = binding(tmux, session, window, pane)
        if source not in [item["binding"] for item in manifest["targets"]]:
            raise ValueError("calling_pane_replaced")
        private_json(directory / "latest.json", report)
        result = directory / ("intent-" + report["launch_id"] + ".json")
        tmux("display-popup", "-E", "-c", caller["name"], "-w", "90%", "-h", "85%", manifest["binary"],
             "--picker-result", str(result), timeout=60)
        if result.is_symlink() or not result.is_file() or result.stat().st_mode & 0o777 != 0o600:
            raise ValueError("picker_result_not_private")
        intent = json.loads(result.read_text())
        report["intent"] = intent
        key = intent_key(intent)
        if key is None:
            report["outcome"] = "cancelled"
        else:
            matches = [item["binding"] for item in manifest["targets"] if tuple(item["key"]) == key]
            if len(matches) != 1:
                raise ValueError("picker_target_unknown")
            target = matches[0]
            actual = binding(tmux, manifest["original"], target["window"], target["pane"])
            if actual != target or binding(tmux, session, window, pane) != source:
                raise ValueError("target_or_source_replaced")
            current = clients(tmux).get(caller_pid)
            if not current or any(current[field] != caller[field] for field in ("pid", "name", "created", "session")):
                raise ValueError("calling_client_changed")
            if modal_pane_blocks(tmux, manifest["original"], target):
                raise ValueError("target_window_has_modal_pane")
            if mode == "shared" and shared_pane_shown_elsewhere(tmux, caller_pid, manifest["original"], target):
                raise ValueError("shared_pane_target_window_shown_by_other_client")
            approved = manifest.get("approved_view_hooks", [])
            # "Allow once" on the hold screen covers only the next move, whatever it turns out to be.
            join_once = manifest.pop("group_join_once", None)
            if join_once is not None:
                private_json(directory / "manifest.json", manifest)
            if "owner" in manifest:
                # Reuse and cleanup run the same hooks again, so re-check the exact approval first.
                require_approved_hooks(tmux, manifest["original"], approved)
            if "owner" in manifest and caller["session"] == manifest["original"]:
                cleanup = release_view(tmux, manifest["owner"])
                report["previous_view_cleanup"] = cleanup
                if cleanup not in ("removed", "already_absent"):
                    raise ValueError("previous_view_" + cleanup)
                del manifest["owner"]
                private_json(directory / "manifest.json", manifest)
            kind = navigation_kind(caller, manifest["original"], source, target, clients(tmux), manifest.get("owner"))
            report["route_kind"] = kind
            if kind == "create_view":
                try:
                    manifest["owner"] = create_view(tmux, manifest["original"], uuid.uuid4().hex,
                                                    manifest.get("join_existing_tmux_group", False), approved, join_once)
                except ViewChangedGroup as error:
                    # The culprit cannot be told apart, so every hook present loses its approval.
                    changed = {hook_key(item) for item in error.hooks}
                    manifest["approved_view_hooks"] = [item for item in approved if hook_key(item) not in changed]
                    private_json(directory / "manifest.json", manifest)
                    report["revoked_view_hooks"] = [item for item in approved if hook_key(item) in changed]
                    raise
                private_json(directory / "manifest.json", manifest)
                report["view_created"] = True
            if kind in ("create_view", "owned_view"):
                validate_view(tmux, manifest["owner"], caller_pid)
                private_text(route, view_route(caller, manifest["owner"], target, mode))
                report["view_session"] = manifest["owner"]["view"]
            else:
                private_text(route, direct_route(caller, manifest["original"], target, kind, mode))
            report.update(outcome="callback_ready", target_pane=target["pane"])
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        report["outcome"] = str(error) if isinstance(error, ValueError) else type(error).__name__
        if isinstance(error, ViewPending):
            report["pending_view_hooks"] = error.hooks
            if error.group:
                report["pending_group_join"] = error.group
    report["phase"] = "route_ready"
    private_json(directory / "latest.json", report)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary")
    parser.add_argument("--output")
    parser.add_argument("--directory")
    parser.add_argument("--caller-pid", type=int)
    parser.add_argument("--session")
    parser.add_argument("--window")
    parser.add_argument("--pane")
    parser.add_argument("--mode", choices=("launch", "context", "observe"))
    args = parser.parse_args()
    if args.mode:
        directory = Path(args.directory)
        if args.mode == "launch":
            launch(directory, args.caller_pid, args.session, args.window, args.pane)
        elif args.mode == "context":
            private_json(directory / ("context-" + str(args.caller_pid) + ".json"),
                         {"session": args.session, "window": args.window, "pane": args.pane, "observed_ns": time.time_ns()})
        else:
            report = json.loads((directory / "latest.json").read_text())
            report["phase"] = "finished"
            if report["outcome"] == "callback_ready":
                report["outcome"] = "callback_finished_unconfirmed"
            private_json(directory / "latest.json", report)
        return 0
    if not args.binary or not args.output:
        parser.error("--binary and --output are required")
    binary = str(Path(args.binary).resolve(strict=True))
    report = {"schema_version": 1, "status": "unverified", "model_calls": 0, "provider_submissions": 0,
              "scope": "on-demand grouped-session policy spike; synthetic panes only", "isolated_server": True,
              "user_configuration_changed": False, "product_policy": "approved_on_demand_grouped_view",
              "product_implemented": False, "checks": {}}
    processes, masters, buffers = [], [], {}
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    with tempfile.TemporaryDirectory(prefix="wmux-group-", dir="/tmp") as temporary:
        directory = Path(temporary)
        tmux = tmux_for(directory)
        script, input_script = str(Path(__file__).resolve()), str(Path(__file__).with_name("popup_probe.py").resolve())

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

        def fresh_context(process, fd):
            path = directory / ("context-" + str(process.pid) + ".json")
            old = json.loads(path.read_text())["observed_ns"] if path.exists() else None
            os.write(fd, b"\x02q")
            return wait(lambda: json.loads(path.read_text()) if path.exists() and json.loads(path.read_text())["observed_ns"] != old else None,
                        "fresh_client_context_missing")

        def popup():
            old = latest().get("launch_id")
            for fd in masters:
                buffers[fd] = b""
            os.write(caller_fd, b"\x02p")
            wait(lambda: latest().get("launch_id") != old and latest().get("phase") == "started", "popup_not_started")
            try:
                wait(lambda: "관제탑".encode() in buffers.get(caller_fd, b"")
                     and "합성 대상".encode() in buffers.get(caller_fd, b""), "popup_not_ready")
            except ValueError:
                report["popup_diagnostic"] = {"client_geometry": tmux("display-message", "-p", "-c", clients(tmux)[caller.pid]["name"],
                    "#{client_width}|#{client_height}|#{window_width}|#{window_height}").strip(),
                    "frame_bytes": len(buffers.get(caller_fd, b"")),
                    "synthetic_frame_tail": buffers.get(caller_fd, b"").decode("utf-8", "replace")[-1500:]}
                raise
            time.sleep(.2)
            if any("관제탑".encode() in buffers.get(fd, b"") for fd in masters if fd != caller_fd):
                raise ValueError("popup_reached_other_client")

        def finish(keys):
            os.write(caller_fd, keys)
            return wait(lambda: latest() if latest().get("phase") == "finished" else None, "popup_not_finished")

        def selection(index, expected_pane):
            popup()
            result = finish(b"\x1b[B" * index + b"\r")
            if result.get("outcome") != "callback_finished_unconfirmed" or fresh_context(caller, caller_fd)["pane"] != expected_pane:
                raise ValueError("view_selection_not_observed")
            if other.poll() is None and fresh_context(other, other_fd)["pane"] != original_pane:
                raise ValueError("other_client_moved")
            return result

        def recorded(tag):
            path = directory / ("input-" + tag + ".json")
            return json.loads(path.read_text()) if path.exists() else []

        def draft(index):
            value = "한글 초안 " + str(index) + " " + uuid.uuid4().hex[:8]
            os.write(caller_fd, value.encode())
            wait(lambda: value in tmux("capture-pane", "-p", "-t", original_pane), "source_draft_missing")
            os.write(caller_fd, b"\x01")
            time.sleep(.1)
            return value

        def submit(prefix, value, count):
            os.write(caller_fd, prefix.encode() + b"\x05\r")
            values = wait(lambda: recorded("A") if len(recorded("A")) == count else None, "source_submission_missing")
            if values[-1] != prefix + value:
                raise ValueError("source_draft_or_cursor_changed")

        try:
            report["tmux_version"] = subprocess.check_output(["tmux", "-V"], text=True).strip()
            native = []
            for index, tag in enumerate("ABCD"):
                command = [sys.executable, "-B", input_script, "--input", tag, "--directory", str(directory)]
                if index == 0:
                    result = tmux("new-session", "-d", "-s", "source", "-x", "120", "-y", "38", "-P", "-F",
                                  "#{session_id}|#{window_id}|#{pane_id}", *command)
                elif index == 1:
                    result = tmux("new-window", "-d", "-t", original + ":", "-P", "-F",
                                  "#{session_id}|#{window_id}|#{pane_id}", *command)
                else:
                    result = tmux("split-window", "-d", "-t", native[1 if index == 2 else 0]["pane"], "-P", "-F",
                                  "#{session_id}|#{window_id}|#{pane_id}", *command)
                session, window, pane = result.strip().split("|")
                if index == 0:
                    original, original_pane = session, pane
                native.append(binding(tmux, session, window, pane))
            original_windows = windows(tmux, original)
            tmux("set-option", "-g", "status", "off")
            tmux("set-option", "-g", "window-size", "latest")
            caller, caller_fd = attach(original, "active-pane")
            other, other_fd = attach(original, "ignore-size")
            wait(lambda: len(clients(tmux)) == 2, "two_clients_not_ready")
            keys = [("tower", "auth", ""), ("session", "auth", "auth-claude"), ("session", "auth", "auth-codex"),
                    ("tower", "research", "")]
            manifest = {"binary": binary, "original": original, "caller_pid": caller.pid,
                        "targets": [{"key": key, "binding": target} for key, target in zip(keys, native)]}
            private_json(directory / "manifest.json", manifest)
            common = [sys.executable, "-B", script, "--directory", str(directory), "--caller-pid", "#{client_pid}",
                      "--session", "#{session_id}", "--window", "#{window_id}", "--pane", "#{pane_id}"]
            context = shlex.join(common + ["--mode", "context"])
            config = ("bind-key -T prefix p {\n run-shell " + shlex.quote(shlex.join(common + ["--mode", "launch"])) +
                      "\n source-file -q " + shlex.quote(str(directory / "route.conf")) +
                      "\n run-shell " + shlex.quote(shlex.join(common + ["--mode", "observe"])) + "\n}\n" +
                      "bind-key -T prefix q run-shell " + shlex.quote(context) + "\n")
            private_text(directory / "bindings.conf", config)
            tmux("source-file", str(directory / "bindings.conf"))
            wait(lambda: "WMUX_A>" in tmux("capture-pane", "-p", "-t", original_pane), "source_not_ready")

            value = draft(1)
            popup()
            if finish(b"\x1b").get("outcome") != "cancelled" or "owner" in json.loads((directory / "manifest.json").read_text()):
                raise ValueError("cancel_created_view")
            submit("X", value, 1)
            report["checks"]["cancel_preserves_draft_without_creating_session"] = True

            value = draft(2)
            result = selection(3, native[3]["pane"])
            if result.get("route_kind") != "same_window" or "owner" in json.loads((directory / "manifest.json").read_text()):
                raise ValueError("same_window_created_view")
            os.write(caller_fd, b"SAME_WINDOW_ONLY\r")
            wait(lambda: recorded("D") == ["SAME_WINDOW_ONLY"], "same_window_input_misdirected")
            selection(0, original_pane)
            submit("S", value, 2)
            report["checks"]["same_window_two_clients_uses_no_helper_and_preserves_draft"] = True

            tmux("detach-client", "-t", clients(tmux)[other.pid]["name"])
            other.wait(timeout=3)
            value = draft(3)
            result = selection(2, native[2]["pane"])
            if result.get("route_kind") != "single_window" or "owner" in json.loads((directory / "manifest.json").read_text()):
                raise ValueError("sole_client_created_view")
            os.write(caller_fd, b"SINGLE_CLIENT_ONLY\r")
            wait(lambda: recorded("C") == ["SINGLE_CLIENT_ONLY"], "sole_client_input_misdirected")
            selection(0, original_pane)
            submit("T", value, 3)
            if fresh_context(caller, caller_fd)["session"] != original:
                raise ValueError("sole_client_left_original_session")
            report["checks"]["sole_client_window_move_uses_no_helper_and_preserves_draft"] = True

            caller_row = dict(clients(tmux)[caller.pid], session_name=session_info(tmux, original)["name"])
            private_text(directory / "direct-guard.conf", direct_route(caller_row, original, native[2], "single_window") +
                         "run-shell " + shlex.quote(context) + "\n")
            tmux("bind-key", "r", "source-file", str(directory / "direct-guard.conf"))
            other, other_fd = attach(original, "ignore-size")
            wait(lambda: len(clients(tmux)) == 2, "other_client_did_not_reattach")
            # tmux 3.4/3.5a can lose a prefix key sent right after another client attaches; let both settle.
            time.sleep(1)
            fresh_context(other, other_fd)
            fresh_context(caller, caller_fd)
            path = directory / ("context-" + str(caller.pid) + ".json")
            before = json.loads(path.read_text())["observed_ns"]
            os.write(caller_fd, b"\x02r")
            wait(lambda: json.loads(path.read_text())["observed_ns"] != before, "direct_guard_queue_stalled")
            if any(fresh_context(process, fd)["pane"] != original_pane for process, fd in
                   ((caller, caller_fd), (other, other_fd))):
                raise ValueError("late_attach_moved_an_original_client")
            if "owner" in json.loads((directory / "manifest.json").read_text()):
                raise ValueError("late_attach_created_unrequested_view")
            report["checks"]["sole_client_callback_holds_when_another_client_attaches"] = True

            value = draft(4)
            result = selection(2, native[2]["pane"])
            manifest = json.loads((directory / "manifest.json").read_text())
            owner = manifest["owner"]
            os.write(caller_fd, b"CALLER_ONLY\r")
            wait(lambda: recorded("C") == ["SINGLE_CLIENT_ONLY", "CALLER_ONLY"], "caller_input_misdirected")
            if value not in tmux("capture-pane", "-p", "-t", original_pane) or len(recorded("A")) != 3:
                raise ValueError("navigation_submitted_source_draft")
            if tmux("display-message", "-p", "-t", original, "#{window_id}").strip() != native[0]["window"]:
                raise ValueError("original_session_window_changed")
            if tmux("display-message", "-p", "-t", original + ":" + native[1]["window"], "#{pane_id}").strip() != native[1]["pane"]:
                raise ValueError("target_common_pane_changed")
            report["checks"]["different_window_selection"] = {"view_created_on_first_selection": result.get("view_created") is True,
                "view_default_size": owner["default_size"],
                "caller": fresh_context(caller, caller_fd), "other": fresh_context(other, other_fd),
                "original_session_window_preserved": True, "common_target_pane_preserved": True,
                "physical_input_reached_selected_pane_only": True, "same_native_binding": binding(tmux, original, native[2]["window"], native[2]["pane"]) == native[2]}
            tmux("detach-client", "-t", clients(tmux)[other.pid]["name"])
            other.wait(timeout=3)
            reused = selection(0, original_pane)
            if reused.get("route_kind") != "owned_view" or reused.get("view_session") != owner["view"] or reused.get("view_created"):
                raise ValueError("owned_view_not_reused_after_other_client_left")
            submit("Y", value, 4)
            report["checks"]["owned_view_reused_until_caller_leaves"] = True
            other, other_fd = attach(original, "ignore-size")
            wait(lambda: len(clients(tmux)) == 2, "other_client_did_not_return")
            report["checks"]["tower_return_preserves_original_draft_and_cursor"] = True
            selection(2, native[2]["pane"])
            os.write(other_fd, b"OBSERVER_ONLY\r")
            wait(lambda: len(recorded("A")) == 5, "observer_input_missing")
            if recorded("A")[-1] != "OBSERVER_ONLY" or recorded("C") != ["SINGLE_CLIENT_ONLY", "CALLER_ONLY"]:
                raise ValueError("observer_input_misdirected")
            selection(0, original_pane)
            report["checks"]["both_clients_physical_input_stays_independent"] = True

            tmux("bind-key", "u", "switch-client", "-t", original)
            os.write(caller_fd, b"\x02u")
            wait(lambda: clients(tmux).get(caller.pid, {}).get("session") == original, "caller_did_not_leave_view")
            if fresh_context(caller, caller_fd)["pane"] != original_pane:
                raise ValueError("manual_departure_changed_pane")
            departed_view = owner["view"]
            result = selection(3, native[3]["pane"])
            if (result.get("previous_view_cleanup") != "removed" or result.get("route_kind") != "same_window"
                    or "owner" in json.loads((directory / "manifest.json").read_text())
                    or departed_view in tmux("list-sessions", "-F", "#{session_id}").splitlines()):
                raise ValueError("departed_view_not_reconciled")
            selection(0, original_pane)
            recreated = selection(2, native[2]["pane"])
            owner = json.loads((directory / "manifest.json").read_text())["owner"]
            if not recreated.get("view_created") or owner["view"] == departed_view:
                raise ValueError("view_not_recreated_on_next_shared_window_move")
            selection(0, original_pane)
            report["checks"]["caller_departure_cleans_empty_view_and_later_recreates_on_demand"] = True

            popup()
            tmux("respawn-pane", "-k", "-t", native[2]["pane"], sys.executable, "-B", input_script,
                 "--input", "C", "--directory", str(directory))
            if finish(b"\x1b[B\x1b[B\r").get("outcome") != "target_or_source_replaced":
                raise ValueError("respawned_target_not_rejected")
            report["checks"]["same_pane_new_pid_rejected"] = True

            foreign, foreign_fd = attach(owner["view"], "ignore-size")
            wait(lambda: len(clients(tmux)) == 3, "foreign_fixture_client_missing")
            popup()
            if finish(b"\x1b[B\r").get("outcome") != "view_has_unexpected_client":
                raise ValueError("unexpected_view_client_not_rejected")
            if release_view(tmux, owner) != "retained_attached_client":
                raise ValueError("inhabited_view_was_removed")
            tmux("detach-client", "-t", clients(tmux)[foreign.pid]["name"])
            foreign.wait(timeout=3)
            report["checks"]["unexpected_view_client_blocks_navigation_and_cleanup"] = True

            marker = owner["marker"]
            tmux("set-option", "-t", owner["view"], "@wmux_phase0_owner", "changed")
            popup()
            if finish(b"\x1b[B\r").get("outcome") != "view_owner_marker_changed":
                raise ValueError("changed_view_owner_not_rejected")
            tmux("set-option", "-t", owner["view"], "@wmux_phase0_owner", marker)
            report["checks"]["owner_marker_change_blocks_navigation"] = True

            caller_name = clients(tmux)[caller.pid]["name"]
            tmux("refresh-client", "-t", caller_name, "-f", "!active-pane")
            previous = latest().get("launch_id")
            os.write(caller_fd, b"\x02p")
            result = wait(lambda: latest() if latest().get("launch_id") != previous and latest().get("phase") == "finished" else None,
                          "missing_client_flag_not_observed")
            if result.get("outcome") != "calling_client_independent_pane_flag_missing":
                raise ValueError("missing_client_flag_not_rejected")
            tmux("refresh-client", "-t", caller_name, "-f", "active-pane")
            report["checks"]["missing_client_flag_blocks_before_popup"] = True

            caller_row = dict(clients(tmux)[caller.pid], session_name=session_info(tmux, owner["view"])["name"])
            private_text(directory / "guard.conf", view_route(caller_row, owner, native[1]) + "run-shell " + shlex.quote(context) + "\n")
            tmux("bind-key", "r", "source-file", str(directory / "guard.conf"))
            foreign2, foreign2_fd = attach(owner["view"], "ignore-size")
            wait(lambda: len(clients(tmux)) == 3, "native_guard_foreign_client_missing")
            time.sleep(1)
            fresh_context(foreign2, foreign2_fd)
            fresh_context(caller, caller_fd)
            path = directory / ("context-" + str(caller.pid) + ".json")
            before = json.loads(path.read_text())["observed_ns"]
            os.write(caller_fd, b"\x02r")
            wait(lambda: json.loads(path.read_text())["observed_ns"] != before, "native_guard_queue_stalled")
            if any(fresh_context(process, fd)["pane"] != original_pane for process, fd in
                   ((caller, caller_fd), (other, other_fd), (foreign2, foreign2_fd))):
                raise ValueError("native_guard_moved_a_client")
            tmux("detach-client", "-t", clients(tmux)[foreign2.pid]["name"])
            foreign2.wait(timeout=3)
            report["checks"]["native_callback_rechecks_client_count_after_preflight"] = True

            tmux("detach-client", "-t", clients(tmux)[caller.pid]["name"])
            caller.wait(timeout=3)
            cleanup = release_view(tmux, owner)
            if cleanup != "removed" or fresh_context(other, other_fd)["pane"] != original_pane:
                raise ValueError("detached_view_cleanup_not_isolated")
            if windows(tmux, original) != original_windows or any(binding(tmux, original, item["window"], item["pane"]) != item for item in native[:2]):
                raise ValueError("view_cleanup_changed_original_processes")
            report["checks"]["empty_view_removed_without_closing_original_panes"] = True

            orphan = tmux("new-session", "-d", "-s", "orphan-source", "-P", "-F", "#{session_id}|#{window_id}|#{pane_id}",
                          sys.executable, "-B", input_script, "--input", "D", "--directory", str(directory)).strip().split("|")
            orphan_binding = binding(tmux, *orphan)
            orphan_owner = create_view(tmux, orphan[0], uuid.uuid4().hex)
            tmux("kill-session", "-t", orphan[0])
            if release_view(tmux, orphan_owner) != "retained_source_missing":
                raise ValueError("last_view_reference_not_preserved")
            if binding(tmux, orphan_owner["view"], orphan[1], orphan[2]) != orphan_binding:
                raise ValueError("orphaned_native_pane_was_closed")
            report["checks"]["source_loss_retains_last_native_pane_reference"] = True
            report["status"] = "grouped_window_candidate_verified"
        except (ValueError, OSError, subprocess.SubprocessError) as error:
            report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
            report["last_launch"] = latest()
            if isinstance(error, subprocess.CalledProcessError):
                report["failed_tmux_command"] = error.cmd[5] if "-f" in error.cmd else error.cmd[3]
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
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if report["status"] == "grouped_window_candidate_verified" and report["fixture_server_stopped"] and report["owned_clients_stopped"] else 1


if __name__ == "__main__":
    sys.exit(main())
