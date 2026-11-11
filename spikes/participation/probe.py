#!/usr/bin/env python3
"""Phase 0: invitation checks for already running owned native CLI panes."""
import argparse
from dataclasses import asdict, replace
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import time
import uuid

from binding import BindingError, Membership, capture_pane, make_binding, read_claude_identity, recheck
from codex_identity import read_codex_identity

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "tmux"))
from popup_probe import private_json, tmux_for


def file_digest(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for part in iter(lambda: stream.read(1 << 20), b""):
            digest.update(part)
    return digest.hexdigest()


def process_stopped(pid):
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return True
    result = subprocess.run(["ps", "-p", str(pid), "-o", "stat="], capture_output=True, text=True, timeout=3)
    if result.returncode == 0 and result.stdout.strip().startswith("Z"):
        return True
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return True
    return False


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--provider", choices=("claude", "codex"), default="claude")
    args = parser.parse_args()
    project = Path(args.project).resolve(strict=True)
    if not project.is_dir():
        parser.error("--project must be a directory")
    report = {"schema_version": 1, "status": "unverified", "provider": args.provider, "fixture_only": True,
              "scope": "controller-side invitation of two already running owned panes; fixture membership epochs",
              "model_calls": 0, "provider_submissions": 0, "native_messages_sent": 0,
              "native_session_ids_supplied_at_launch": False, "credential_files_read_directly": False,
              "peer_key_files_read": 0, "conversation_contents_read": False,
              "product_membership_registry_verified": False, "cases": {}}
    binary = None
    root = None
    pane_pids, server_pids = set(), set()
    server_running = False
    try:
        installed = shutil.which(args.provider)
        if not installed:
            raise BindingError("provider_not_installed")
        binary = Path(installed).resolve(strict=True)
        report["binary_sha256_before"] = file_digest(binary)
        report["provider_version"] = subprocess.check_output([str(binary), "--version"], text=True, timeout=10).strip()
        if args.provider == "claude":
            auth = subprocess.run([str(binary), "auth", "status", "--json"], capture_output=True, text=True, timeout=15)
            try:
                logged_in = json.loads(auth.stdout).get("loggedIn")
            except (ValueError, AttributeError):
                logged_in = None
            command = [str(binary), "--safe-mode", "--tools", "", "--effort", "low", "--strict-mcp-config"]
        else:
            auth = subprocess.run([str(binary), "login", "status"], capture_output=True, text=True, timeout=15)
            logged_in = re.search(r"(?m)^Logged in using (?:ChatGPT|an API key)\b", auth.stdout + "\n" + auth.stderr) is not None
            daemon = subprocess.run([str(binary), "app-server", "daemon", "version"], capture_output=True, text=True, timeout=10)
            try:
                parsed = json.loads(daemon.stdout)
            except ValueError:
                raise BindingError("codex_shared_daemon_unavailable") from None
            if not isinstance(parsed, dict):
                raise BindingError("codex_shared_daemon_unavailable")
            daemon_info = {key: parsed.get(key) for key in ("status", "socketPath", "cliVersion", "appServerVersion")}
            if (daemon.returncode != 0 or daemon_info.get("status") != "running"
                    or not isinstance(daemon_info.get("socketPath"), str) or not Path(daemon_info["socketPath"]).is_absolute()
                    or not isinstance(daemon_info.get("cliVersion"), str) or not daemon_info["cliVersion"]
                    or daemon_info.get("cliVersion") != daemon_info.get("appServerVersion")):
                raise BindingError("codex_shared_daemon_unavailable")
            report["shared_daemon_identity_before"] = daemon_info
            report["status_commands_only_in_owned_fixture_composers"] = True
            command = [str(binary), "--remote", "unix://" + daemon_info["socketPath"], "-C", str(project)]
        report["cli_auth_ready"] = auth.returncode == 0 and logged_in is True
        if not report["cli_auth_ready"]:
            raise BindingError("cli_auth_not_ready")
        config_root = Path(os.environ.get("CLAUDE_CONFIG_DIR", str(Path.home() / ".claude")))
        env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
        with tempfile.TemporaryDirectory(prefix="wmux-join-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            socket_path = root / "tmux.sock"
            tmux = tmux_for(root, env=env)

            def read_native(current):
                if args.provider == "claude":
                    return read_claude_identity(current, config_root)
                return read_codex_identity(current, tmux)

            def pane(target):
                value = capture_pane(tmux, socket_path, target)
                pane_pids.add(value.pid)
                server_pids.add(value.server_pid)
                if value.project != str(project):
                    raise BindingError("fixture_project_changed")
                return value

            def bound(target):
                deadline = time.monotonic() + 25
                reason = "native_identity_unavailable"
                if args.provider == "codex":
                    previous, unchanged_since = None, time.monotonic()
                    while time.monotonic() < deadline:
                        visible = tmux("capture-pane", "-p", "-t", target)
                        if visible != previous:
                            previous, unchanged_since = visible, time.monotonic()
                        elif "›" in visible and time.monotonic() - unchanged_since >= 1.5:
                            break
                        time.sleep(.1)
                    else:
                        raise BindingError("codex_fixture_screen_not_stable")
                while time.monotonic() < deadline:
                    try:
                        current = pane(target)
                        native = read_native(current)
                        if pane(target) != current:
                            raise BindingError("pane_binding_changed")
                        return current, native
                    except BindingError as error:
                        reason = str(error)
                        if reason.startswith("codex_status_"):
                            raise
                        time.sleep(.15)
                visible = tmux("capture-pane", "-p", "-t", target)
                report["startup_blockers"] = {
                    "folder_trust_visible": "trust this folder" in visible.lower(),
                    "login_visible": "sign in" in visible.lower() or "log in" in visible.lower(),
                    "registry_reason": reason}
                raise BindingError(reason)

            def exercise(name, binding, membership, target, native_override=None, expected=None, after_native=None):
                native_reads = 0
                def native_reader(current):
                    nonlocal native_reads
                    native_reads += 1
                    observed = read_native(current)
                    if after_native is not None:
                        after_native()
                    return native_override if native_override is not None else observed
                outcome = None
                observation = None
                try:
                    recheck(binding, lambda: membership[0], lambda: pane(target), native_reader)
                except BindingError as error:
                    outcome = str(error)
                    observation = getattr(error, "observation", None)
                details = {"passed": outcome == expected, "expected_reason": expected,
                           "reason": outcome, "native_identity_reads": native_reads,
                           "provider_submissions": 0}
                if observation is not None:
                    details["native_observation"] = observation
                report["cases"][name] = details
                if outcome != expected:
                    raise BindingError("fixture_unexpected_outcome_" + name)
                return details

            try:
                tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "140", "-y", "50", *command)
                server_running = True
                first_id = tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_id}").strip()
                tmux("new-window", "-t", "fixture", "-n", "second", "-c", str(project), *command)
                second_id = tmux("display-message", "-p", "-t", "fixture:1.0", "#{pane_id}").strip()
                first, first_native = bound(first_id)
                second, second_native = bound(second_id)
                if first_native.native_id == second_native.native_id or first.pid == second.pid:
                    raise BindingError("fixture_native_panes_not_distinct")
                report["bindings_observed"] = [{"pane": asdict(value), "native": asdict(native)}
                                                for value, native in ((first, first_native), (second, second_native))]
                report["cases"]["same_project_distinct_native_panes"] = {"passed": True, "native_ids_distinct": True,
                                                                       "same_project": first.project == second.project}
                controller_id, session_id = str(uuid.uuid4()), str(uuid.uuid4())
                member = [Membership(controller_id, session_id, 1, True)]
                selected = make_binding(member[0], first, first_native)
                exercise("confirm_existing_pane", selected, member, first_id)
                exercise("different_pane", selected, member, second_id, expected="pane_binding_changed")
                other_controller = [replace(member[0], controller_id=str(uuid.uuid4()))]
                exercise("different_controller", selected, other_controller, first_id, expected="membership_target_changed")
                other_session = [replace(member[0], session_id=str(uuid.uuid4()))]
                exercise("different_session", selected, other_session, first_id, expected="membership_target_changed")
                member[0] = replace(member[0], epoch=2, active=False)
                exercise("excluded_membership", selected, member, first_id, expected="membership_inactive")
                member[0] = replace(member[0], epoch=3, active=True)
                exercise("old_membership_after_rejoin", selected, member, first_id, expected="membership_epoch_changed")
                rejoined = make_binding(member[0], first, first_native)
                exercise("confirm_rejoined_membership", rejoined, member, first_id)
                mutated = replace(first_native, native_id=str(uuid.uuid4()))
                details = exercise("changed_native_proof", rejoined, member, first_id,
                                   native_override=mutated, expected="native_binding_changed")
                details["mutation_scope"] = "synthetic native evidence mutation; native conversation was not switched"
                def change_membership():
                    member[0] = replace(member[0], epoch=4)
                exercise("membership_changes_during_read", rejoined, member, first_id,
                         after_native=change_membership, expected="membership_epoch_changed")
                member[0] = rejoined.membership
                if pane(first_id) != first or read_native(first) != first_native:
                    raise BindingError("fixture_native_changed_during_membership_checks")
                report["membership_checks_preserved_native_pane"] = True
                def respawn():
                    tmux("respawn-pane", "-k", "-t", first_id, "-c", str(project),
                         sys.executable, "-c", "import time; time.sleep(60)")
                exercise("pane_respawn_during_read", rejoined, member, first_id,
                         after_native=respawn, expected="pane_binding_changed")
                replacement = pane(first_id)
                report["same_pane_id_new_pid_observed"] = replacement.pane_id == first.pane_id and replacement.pid != first.pid
                details = exercise("old_invitation_after_respawn", rejoined, member, first_id, expected="pane_binding_changed")
                if details["native_identity_reads"] != 0:
                    raise BindingError("fixture_replacement_registry_was_read")
                tmux("kill-server")
                server_running = False
                tmux("new-session", "-d", "-s", "fixture", "-c", str(project), sys.executable, "-c", "import time; time.sleep(60)")
                server_running = True
                reused_id = tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_id}").strip()
                details = exercise("server_replaced_at_same_socket_path", rejoined, member, reused_id, expected="tmux_server_changed")
                if details["native_identity_reads"] != 0 or reused_id != first_id:
                    raise BindingError("fixture_server_reuse_not_verified")
                report["same_socket_path_and_pane_id_reused"] = True
            finally:
                if server_running:
                    tmux("kill-server")
                    server_running = False
                deadline = time.monotonic() + 3
                while time.monotonic() < deadline and not all(process_stopped(pid) for pid in pane_pids | server_pids):
                    time.sleep(.05)
                report["owned_pane_processes_stopped"] = all(process_stopped(pid) for pid in pane_pids)
                report["owned_tmux_servers_stopped"] = all(process_stopped(pid) for pid in server_pids)
        report["temporary_directory_removed"] = not root.exists()
        if (len(report["cases"]) == 13 and all(case["passed"] for case in report["cases"].values())
                and report["owned_pane_processes_stopped"] and report["owned_tmux_servers_stopped"]
                and report["temporary_directory_removed"]):
            report["status"] = args.provider + "_existing_pane_invitation_verified"
    except (BindingError, OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, BindingError) else type(error).__name__
        if getattr(error, "observation", None) is not None:
            report["native_observation"] = error.observation
    if root is not None:
        report["temporary_directory_removed"] = not root.exists()
    if binary is not None:
        report["binary_sha256_after"] = file_digest(binary)
        report["binary_unchanged"] = report["binary_sha256_after"] == report.get("binary_sha256_before")
        if not report["binary_unchanged"]:
            report["status"] = "unverified"
    if args.provider == "codex" and report.get("shared_daemon_identity_before"):
        daemon = subprocess.run([str(binary), "app-server", "daemon", "version"], capture_output=True, text=True, timeout=10)
        try:
            parsed = json.loads(daemon.stdout)
            after = {key: parsed.get(key) for key in report["shared_daemon_identity_before"]}
            report["shared_daemon_maintained"] = daemon.returncode == 0 and after == report["shared_daemon_identity_before"]
        except (ValueError, AttributeError):
            report["shared_daemon_maintained"] = False
        if not report["shared_daemon_maintained"]:
            report["status"] = "unverified"
    report["case_count"] = len(report["cases"])
    report["source_sha256"] = {name: file_digest(Path(__file__).with_name(name))
                               for name in ("binding.py", "probe.py", "codex_identity.py")}
    private_json(Path(args.output), report)
    print(json.dumps({key: value for key, value in report.items() if key not in ("cases", "bindings_observed", "source_sha256")}, indent=2))
    return 0 if report["status"].endswith("_verified") else 1


if __name__ == "__main__":
    sys.exit(main())
