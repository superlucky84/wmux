#!/usr/bin/env python3
"""Read exact tmux key slots, then verify popup key coexistence on a private server."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time

from popup_probe import tmux_for
from tui_history_probe import attached_client, pid_absent, wait_for


CANDIDATE = "F12"


def query(socket, *args):
    return subprocess.run(["tmux", "-N", "-S", str(socket), *args],
                          capture_output=True, text=True, timeout=5)


def table_bindings(socket, table):
    """Every binding of one table as {key: normalized line}, or None when the listing cannot be trusted.

    A per-key query cannot be used to tell bound from free: tmux 3.7.x sends a single match to the client status
    line instead of stdout and exits 0 for an unbound key, so both look like empty output. The full table is
    printed on every checked version. An empty listing is indeterminate too, because 3.7.x also sends a table
    with exactly one binding to the status line.
    """
    result = query(socket, "list-keys", "-T", table)
    if result.returncode != 0 or result.stderr.strip():
        return None
    bindings = {}
    for line in result.stdout.splitlines():
        fields = line.split()
        if not fields:
            continue
        index = fields.index("-T") if fields[0] == "bind-key" and "-T" in fields else -1
        if index < 0 or index + 2 >= len(fields) or fields[index + 1] != table or fields[index + 2] in bindings:
            return None
        # Column padding differs between versions (3.8 prints two spaces), so compare normalized lines.
        bindings[fields[index + 2]] = " ".join(fields)
    return bindings or None


def key_name_valid(socket, table, key):
    """tmux itself parses the key name; only the error text is trusted here, never the (version-dependent) output."""
    result = query(socket, "list-keys", "-T", table, key)
    return result.returncode == 0 or (result.returncode == 1 and result.stderr.strip() == f"unknown key: {key}")


def binding_line(socket, table, key):
    if not key_name_valid(socket, table, key):
        return None
    bindings = table_bindings(socket, table)
    return None if bindings is None else bindings.get(key, "")


def slot(socket, table, key):
    line = binding_line(socket, table, key)
    if line is None:
        return "indeterminate"
    return "occupied" if line else "unbound"


def current_slots(report):
    context = os.environ.get("TMUX", "").rsplit(",", 2)
    pane = os.environ.get("TMUX_PANE", "")
    if len(context) != 3 or not context[1].isdigit() or not re.fullmatch(r"%\d+", pane):
        raise ValueError("current_tmux_context_missing")
    socket, owner, _ = context
    if not Path(socket).is_absolute():
        raise ValueError("current_socket_path_invalid")

    def identity():
        result = query(socket, "display-message", "-p", "-t", pane, "#{pid}|#{pane_id}|#{session_id}|#{prefix}|#{prefix2}")
        fields = result.stdout.strip().split("|")
        if result.returncode or len(fields) != 5 or fields[:2] != [owner, pane] or not fields[2]:
            raise ValueError("current_context_not_verified")
        return fields

    before = identity()
    values = {key: slot(socket, "prefix", key) for key in ("p", "M-p", "P", CANDIDATE)}
    if identity() != before or "indeterminate" in values.values():
        raise ValueError("current_key_audit_indeterminate")
    report.update(prefix=before[3], secondary_prefix=before[4], slots=values, status="current_slots_observed")


def private_slots(root, binary, report):
    env = {k: v for k, v in os.environ.items() if k not in ("TMUX", "TMUX_PANE")}
    env["TERM"] = "xterm-256color"
    socket = root / "tmux.sock"
    tmux = tmux_for(root, env)
    checks = report["checks"]
    pids = report["fixture_pids"]
    try:
        server, source = tmux("new-session", "-d", "-s", "fixture", "-P", "-F", "#{pid}|#{pane_pid}",
                              "/bin/sleep", "45").strip().split("|")
        pids.extend((int(server), int(source)))
        destination = tmux("new-window", "-d", "-t", "fixture:", "-P", "-F", "#{pane_pid}", "/bin/sleep", "45")
        pids.append(int(destination.strip()))
        tmux("set-option", "-t", "fixture", "status", "off")
        tmux("set-option", "-t", "fixture", "prefix", "C-a")
        default = binding_line(socket, "prefix", "p") or ""
        observed = {key: slot(socket, "prefix", key) for key in ("p", "M-p", "P", CANDIDATE)}
        if (observed != {"p": "occupied", "M-p": "occupied", "P": "unbound", CANDIDATE: "unbound"}
                or "previous-window" not in default):
            raise ValueError("default_slot_results_unexpected")
        checks["default_prefix_slots"] = observed
        if (slot(socket, "wmux-absent-key-table", CANDIDATE) != "indeterminate"
                or slot(socket, "prefix", "not-a-tmux-key") != "indeterminate"):
            raise ValueError("invalid_query_misclassified_as_free")
        checks["invalid_key_and_missing_table_are_indeterminate"] = True

        tmux("bind-key", "-T", "root", CANDIDATE, "display-message", "owned root binding")
        root_binding = binding_line(socket, "root", CANDIDATE) or ""
        if slot(socket, "root", CANDIDATE) != "occupied" or slot(socket, "prefix", CANDIDATE) != "unbound":
            raise ValueError("root_binding_confused_with_prefix_slot")
        checks["root_and_prefix_bindings_are_distinct"] = True

        tmux("bind-key", "-T", "prefix", CANDIDATE, "display-message", "owned existing prefix binding")
        if slot(socket, "prefix", CANDIDATE) != "occupied":
            raise ValueError("new_binding_not_seen_by_recheck")
        checks["candidate_recheck_detects_later_binding"] = True
        tmux("unbind-key", "-T", "prefix", CANDIDATE)
        if slot(socket, "prefix", CANDIDATE) != "unbound":
            raise ValueError("fixture_slot_not_available_after_unbind")

        result = root / "popup-intent.json"
        tmux("bind-key", "-T", "prefix", CANDIDATE, "display-popup", "-E", "-w", "90%", "-h", "85%",
             str(binary), "--picker-result", str(result))
        with attached_client(tmux, socket, env, pids, 110, 36) as master:
            os.set_blocking(master, False)
            frame = bytearray()

            def popup_ready():
                try:
                    frame.extend(os.read(master, 8192))
                except BlockingIOError:
                    pass
                return "합성 대상".encode() in frame

            # tmux 3.4/3.5a can lose a prefix key sent right after the client attaches; let it settle first.
            time.sleep(1)
            os.write(master, b"\x01\x1b[24~")  # C-a, then xterm F12.
            wait_for(popup_ready, "alternate_key_did_not_open_popup")
            os.write(master, b"\x1b")

            def popup_result():
                try:
                    return json.loads(result.read_text())
                except (FileNotFoundError, json.JSONDecodeError):
                    return None

            if wait_for(popup_result, "popup_cancel_result_missing") != {"schema_version": 1, "kind": "cancel"}:
                raise ValueError("popup_cancel_result_unexpected")
            checks["candidate_opens_and_cancels_real_popup"] = True

            def window_index():
                return tmux("display-message", "-p", "-t", "fixture", "#{window_index}").strip()

            auth_window = window_index()
            os.write(master, b"\x01p")
            wait_for(lambda: window_index() != auth_window, "default_key_did_not_select_previous_window")
            if (binding_line(socket, "prefix", "p") != default
                    or binding_line(socket, "root", CANDIDATE) != root_binding):
                raise ValueError("unrelated_binding_changed")
            checks["default_previous_window_stays_functional"] = True
    finally:
        if socket.exists():
            tmux("kill-server")
    wait_for(lambda: pid_absent(pids[0]), "owned_server_shutdown_not_observed", 4)
    stopped = slot(socket, "prefix", CANDIDATE)
    checks["stopped_server"] = {"slot": stopped, "socket_path_present": socket.exists()}
    if stopped != "indeterminate":
        raise ValueError("stopped_server_misclassified")
    absent = root / "missing.sock"
    if slot(absent, "prefix", CANDIDATE) != "indeterminate" or absent.exists():
        raise ValueError("missing_server_misclassified_or_created")
    checks["missing_server_is_indeterminate"] = True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--current", action="store_true", help="read the current pane's server only")
    mode.add_argument("--binary", type=Path, help="use a demo binary on a private test server")
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new evidence file")
    report = {"schema_version": 1, "status": "unverified", "provider_submissions": 0,
              "tmux_version": subprocess.check_output(["tmux", "-V"], text=True).strip()}
    try:
        if args.current:
            current_slots(report)
        else:
            binary = args.binary.resolve(strict=True)
            report.update(checks={}, fixture_pids=[], fixture_prefix="C-a", candidate=CANDIDATE,
                          binary_sha256=hashlib.sha256(binary.read_bytes()).hexdigest(),
                          source_sha256=hashlib.sha256(Path(__file__).read_bytes()).hexdigest())
            with tempfile.TemporaryDirectory(prefix="wmux-popup-key-", dir="/tmp") as temporary:
                root = Path(temporary).resolve()
                report["temporary_root"] = str(root)
                private_slots(root, binary, report)
            for pid in report["fixture_pids"]:
                wait_for(lambda: pid_absent(pid), "owned_fixture_process_still_present", 4)
            report["status"] = "tmux_popup_key_coexistence_verified"
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    if "temporary_root" in report:
        report["temporary_root_removed"] = not Path(report["temporary_root"]).exists()
        report["fixture_processes_absent"] = all(pid_absent(pid) for pid in report["fixture_pids"])
    with args.output.open("x", encoding="utf-8") as output:
        json.dump(report, output, ensure_ascii=False, indent=2)
        output.write("\n")
    return int(report["status"] == "unverified")


if __name__ == "__main__":
    raise SystemExit(main())
