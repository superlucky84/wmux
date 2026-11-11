#!/usr/bin/env python3
"""Phase 0: owned CLI hooks and child-local connection metadata; never save keys."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import signal
import stat
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

from local_bridge import (BridgeBootstrapError, call as bridge_call, checked_trajectory, matches_owned_socket,
                          reap_failed_worker, start_bridge, unlink_owned_socket)


def loopback_endpoint(address):
    try:
        parsed = urllib.parse.urlsplit(address if "://" in address else "http://" + address)
    except ValueError:
        return None
    if parsed.scheme != "http" or parsed.hostname not in ("127.0.0.1", "localhost", "::1"):
        return None
    if parsed.username or parsed.password or parsed.query or parsed.fragment or parsed.path not in ("", "/"):
        return None
    try:
        port = parsed.port
    except ValueError:
        return None
    return ("http://" + parsed.netloc, port) if port and 0 < port < 65536 else None


def scoped_payload(payload, project):
    if not isinstance(payload, dict) or payload.get("workspacePaths") != [str(project)]:
        return False
    try:
        return str(uuid.UUID(payload.get("conversationId", ""))) == payload["conversationId"]
    except (ValueError, TypeError, AttributeError):
        return False


def append_event(output, result):
    record = (json.dumps(result) + "\n").encode()
    descriptor = os.open(output, os.O_WRONLY | os.O_APPEND | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    try:
        if os.write(descriptor, record) != len(record):
            raise OSError("hook_event_short_write")
    finally:
        os.close(descriptor)


def read_event_log(output):
    """Return complete owned events plus integrity; cleanup can still proceed."""
    try:
        body = Path(output).read_bytes()
    except FileNotFoundError:
        return [], True
    except OSError:
        return [], False
    rows, intact = [], True
    for line in body.splitlines(keepends=True):
        if not line.endswith(b"\n"):
            intact = False
            continue
        try:
            row = json.loads(line)
            valid = (isinstance(row, dict) and row.get("owned_process_chain") is True
                     and row.get("event") in ("SessionStart", "PreInvocation", "PostInvocation", "Stop", "PreToolUse", "CommandChild")
                     and str(uuid.UUID(row.get("conversation_id", ""))) == row["conversation_id"])
        except (ValueError, TypeError, AttributeError):
            valid = False
        if valid:
            rows.append(row)
        else:
            intact = False
    return rows, intact


def bridge_process_state(pid, state):
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return "stopped"
    actual = subprocess.run(["ps", "-ww", "-p", str(pid), "-o", "stat=", "-o", "command="],
                            capture_output=True, text=True, timeout=3)
    fields = actual.stdout.strip().split(None, 1)
    if actual.returncode != 0 or len(fields) != 2:
        try:
            os.kill(pid, 0)
        except ProcessLookupError:
            return "stopped"
        raise RuntimeError("bridge_process_inspection_failed")
    if fields[0].startswith("Z"):
        return "stopped"
    if str(state) in fields[1] and str(Path(__file__).resolve()) in fields[1]:
        return "owned"
    return "unverified"


def cleanup_bridge(report, bridge_socket, state):
    rows = report["events"]
    cids = {row["conversation_id"] for row in rows}
    registrations = [row for row in rows if row["event"] == "CommandChild" and row.get("bridge_ready_verified") is True]
    if len(registrations) != 1 or len(cids) != 1:
        raise RuntimeError("bridge_cleanup_registration_ambiguous_or_missing")
    registration = registrations[0]
    pid, identity = registration.get("bridge_pid"), registration.get("bridge_socket_identity")
    if type(pid) is not int or pid <= 1 or not isinstance(identity, list) or len(identity) != 2 or any(type(value) is not int for value in identity):
        raise RuntimeError("bridge_cleanup_identity_invalid")
    if matches_owned_socket(bridge_socket, identity):
        try:
            report["bridge_quit_acknowledged"] = bridge_call(bridge_socket, next(iter(cids)), "quit") == {"stopped": True}
        except (OSError, ValueError) as error:
            report["bridge_quit_error"] = type(error).__name__
    process_state = bridge_process_state(pid, state)
    if process_state == "owned":
        os.kill(pid, signal.SIGTERM)
        deadline = time.monotonic() + 3
        while process_state == "owned" and time.monotonic() < deadline:
            time.sleep(.05)
            process_state = bridge_process_state(pid, state)
    if process_state != "stopped":
        raise RuntimeError("bridge_cleanup_process_not_confirmed_stopped")
    report["owned_bridge_process_stopped"] = True
    unlink_owned_socket(bridge_socket, identity)
    report["bridge_stopped"] = not matches_owned_socket(bridge_socket, identity)


def restore_fixture_hooks(hook_path, original, installed):
    if hook_path.is_symlink():
        raise RuntimeError("fixture_hooks_changed")
    current = hook_path.read_bytes() if hook_path.exists() else None
    if current == original:
        return True
    if current != installed:
        raise RuntimeError("fixture_hooks_changed")
    if original is None:
        hook_path.unlink()
    else:
        hook_path.write_bytes(original)
    return hook_path.read_bytes() == original if original is not None else not hook_path.exists()


def cleanup_fixture(report, *, output, bridge_socket, state, bridge_delivery, tmux, hook_path, original, installed, made_directory):
    report["events"], report["event_log_intact"] = read_event_log(output)
    if not report["event_log_intact"]:
        report["status"] = "unverified"
        report.setdefault("reason", "hook_event_log_incomplete_or_invalid")
    errors = []
    if bridge_delivery:
        report["bridge_stopped"] = False
        try:
            cleanup_bridge(report, bridge_socket, state)
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError) as error:
            errors.append({"stage": "bridge", "error": type(error).__name__})
    report["fixture_stopped"] = False
    try:
        tmux("kill-server")
        report["fixture_stopped"] = True
    except (OSError, subprocess.SubprocessError) as error:
        errors.append({"stage": "server", "error": type(error).__name__})
    report["fixture_hooks_restored"] = False
    try:
        report["fixture_hooks_restored"] = restore_fixture_hooks(hook_path, original, installed)
    except (OSError, RuntimeError) as error:
        errors.append({"stage": "hooks", "error": type(error).__name__})
    report["fixture_hook_directory_cleaned"] = not made_directory
    if made_directory:
        try:
            hook_path.parent.rmdir()
            report["fixture_hook_directory_cleaned"] = True
        except OSError as error:
            errors.append({"stage": "hook_directory", "error": type(error).__name__})
    report["cleanup_errors"] = errors
    report["cleanup_complete"] = (not errors and report["fixture_stopped"] and report["fixture_hooks_restored"]
                                  and report["fixture_hook_directory_cleaned"]
                                  and (not bridge_delivery or report["bridge_stopped"]))
    if not report["cleanup_complete"]:
        report["status"] = "unverified"
        report.setdefault("reason", "fixture_cleanup_incomplete")


def collect(args):
    owner = json.loads(Path(args.state).read_text())
    payload = ({"conversationId": owner.get("conversation_id"), "workspacePaths": [str(Path.cwd().resolve())]}
               if args.event == "CommandChild" else json.load(sys.stdin))
    project = Path(args.project).resolve()
    if not scoped_payload(payload, project):
        return
    pid = os.getppid()
    matched = False
    for unused in range(8):
        if pid == owner["pid"]:
            start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=3).strip()
            matched = start == owner["start"]
            break
        if pid <= 1:
            break
        parent = subprocess.check_output(["ps", "-p", str(pid), "-o", "ppid="], text=True, timeout=3).strip()
        if not parent:
            break
        pid = int(parent)
    if not matched:
        return
    cid = payload["conversationId"]
    if args.event == "PreInvocation":
        owner["conversation_id"] = cid
        Path(args.state).write_text(json.dumps(owner))
    fields = ("ANTIGRAVITY_LS_ADDRESS", "ANTIGRAVITY_CSRF_TOKEN", "ANTIGRAVITY_AGENTAPI_EXE", "ANTIGRAVITY_CONTROL_OUT")
    result = {"event": args.event, "conversation_id": cid, "owned_process_chain": True,
              "observed_ns": time.time_ns(),
              "environment_fields_present": {key: bool(os.environ.get(key)) for key in fields},
              "environment_conversation_matches": os.environ.get("ANTIGRAVITY_CONVERSATION_ID") == cid}
    bridge_requested = args.event == "CommandChild" and bool(owner.get("bridge_socket"))
    if bridge_requested and not result["environment_conversation_matches"]:
        raise ValueError("bridge_environment_conversation_mismatch")
    if isinstance(payload.get("lastUserInput"), str):
        result["last_user_input_sha256"] = hashlib.sha256(payload["lastUserInput"].encode()).hexdigest()
    if args.event == "PreToolUse":
        result["exact_command_allowed"] = (not owner.get("command_allowed_once") and
                                           exact_command_allowed(payload, owner.get("allowed_command"), project))
        if result["exact_command_allowed"]:
            owner["command_allowed_once"] = True
            Path(args.state).write_text(json.dumps(owner))
        result["tool_argument_keys"] = sorted(payload.get("toolCall", {}).get("args", {}))
    for key in ("invocationNum", "executionNum", "fullyIdle", "terminationReason"):
        if type(payload.get(key)) in (str, int, bool):
            result[key] = payload[key]
    local = loopback_endpoint(os.environ.get("ANTIGRAVITY_LS_ADDRESS", ""))
    csrf = os.environ.get("ANTIGRAVITY_CSRF_TOKEN")
    if local and csrf:
        endpoint, port = local
        listeners = subprocess.run(["lsof", "-a", "-p", str(pid), "-iTCP", "-sTCP:LISTEN", "-n", "-P", "-Fn"],
                                   capture_output=True, text=True, timeout=3)
        owned = any(re.search(r":%d$" % port, line) for line in listeners.stdout.splitlines() if line.startswith("n"))
        result["local_port_owned"] = owned
        if owned:
            request = urllib.request.Request(endpoint + "/exa.language_server_pb.LanguageServerService/GetCascadeTrajectory",
                        data=json.dumps({"cascadeId": cid}).encode(),
                        headers={"Content-Type": "application/json", "x-codeium-csrf-token": csrf})
            try:
                with urllib.request.urlopen(request, timeout=3) as response:
                    body = response.read((2 << 20) + 1)
                    result["rpc_http_status"] = response.status
                if len(body) > 2 << 20:
                    raise ValueError("bridge_response_too_large")
                trajectory = checked_trajectory(json.loads(body), cid)
                result["rpc_response_keys"] = sorted(trajectory)
                result["rpc_trajectory_bound"] = True
            except urllib.error.HTTPError as error:
                result["rpc_http_status"] = error.code
            except (OSError, ValueError):
                result["rpc_observation"] = "unverified"
    if bridge_requested:
        if (not local or result.get("rpc_http_status") != 200 or not result.get("local_port_owned")
                or result.get("rpc_trajectory_bound") is not True):
            raise ValueError("bridge_requires_owned_authenticated_local_rpc")
        registration = {}
        result["bridge_pid"] = start_bridge(owner, local[0], local[1], csrf, os.environ.get("ANTIGRAVITY_AGENTAPI_EXE", ""),
                                             ready_record=registration)
        result.update(bridge_ready_verified=True, bridge_socket_identity=registration["socket_identity"])
    try:
        append_event(args.output, result)
    except OSError:
        if not bridge_requested:
            raise
        worker_pid = result["bridge_pid"]
        reaped = reap_failed_worker(worker_pid)
        if reaped:
            unlink_owned_socket(owner["bridge_socket"], registration["socket_identity"])
        raise BridgeBootstrapError("bridge_registration_failed", worker_pid, reaped) from None
    if args.event == "PreToolUse":
        print(json.dumps({"decision": "auto_approve" if result["exact_command_allowed"] else "deny",
                          "reason": "wmux exact owned diagnostic command only"}))
    elif args.event == "PreInvocation" and not args.command_child:
        print(json.dumps({"terminationBehavior": "terminate", "injectSteps": [
            {"errorMessage": {"userMessage": "WMUX_PREINVOCATION_BLOCKED"}}]}))
    else:
        print("{}")


def exact_command_allowed(payload, command, project):
    tool = payload.get("toolCall", {})
    if not isinstance(tool, dict):
        return False
    value = tool.get("args", {})
    if not command or tool.get("name") != "run_command" or not isinstance(value, dict):
        return False
    if set(value) - {"CommandLine", "Cwd", "WaitMsBeforeAsync", "toolSummary", "RunPersistent"}:
        return False
    if value.get("RunPersistent", False) is not False:
        return False
    if value.get("Cwd", str(project)) != str(project):
        return False
    if "Cwd" not in value and payload.get("workspacePaths") != [str(project)]:
        return False
    proposed = value.get("CommandLine")
    if not isinstance(proposed, str):
        return False
    if proposed == command:
        return True
    try:
        expected = shlex.split(command)
        return (all(re.fullmatch(r"[A-Za-z0-9/_.,:=+-]+", token) for token in expected)
                and shlex.split(proposed) == expected)
    except ValueError:
        return False


def response_path(steps, token):
    path = ("plannerResponse", "response")
    matches = [step for step in steps if step.get("type") == "CORTEX_STEP_TYPE_PLANNER_RESPONSE"
               and field_at(step, path).strip() == token]
    if len(matches) != 1:
        raise RuntimeError("native_response_field_not_unique")
    modified = field_at(matches[0], ("plannerResponse", "modifiedResponse"))
    if modified and modified.strip() != token:
        raise RuntimeError("native_bootstrap_modified_response_differs")
    return path


def field_at(value, path):
    try:
        for key in path:
            value = value[key]
    except (KeyError, TypeError, IndexError):
        return ""
    return value if isinstance(value, str) else ""


def approve_fixture_trust(visible, project, pid, start, tmux):
    path_pattern = r"(?:^|[\s│┃])" + re.escape(str(project)) + r"(?=$|[\s│┃])"
    if not re.search(path_pattern, visible):
        raise RuntimeError("trust_path_not_visible")
    if not re.search(r"(?m)^\s*> Yes, I trust this folder\s*$", visible):
        raise RuntimeError("trust_yes_not_selected")
    if tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip() != str(pid):
        raise RuntimeError("fixture_trust_process_changed")
    actual = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=3).strip()
    if actual != start:
        raise RuntimeError("fixture_trust_process_changed")
    tmux("send-keys", "-t", "fixture:0.0", "Enter")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--binary")
    parser.add_argument("--allow-fixture-trust", action="store_true",
                        help="use prior user permission to trust exactly --project after checking the displayed path")
    parser.add_argument("--allow-model-calls", action="store_true",
                        help="one fixture prompt; the native hook gate is itself under test")
    parser.add_argument("--inspect-startup", action="store_true")
    parser.add_argument("--command-child", action="store_true",
                        help="one actual model input; allow only an exact owned run_command diagnostic")
    parser.add_argument("--bridge-delivery", action="store_true",
                        help="with --command-child: one peer send and intact draft submission, three fixture inputs total")
    parser.add_argument("--during-work", action="store_true",
                        help="with --bridge-delivery: add one active direct input and require RUNNING before peer send (four inputs)")
    parser.add_argument("--probe-participation", action="store_true",
                        help="with --command-child only: validate admission/epoch/pane replacement after one owned diagnostic input")
    parser.add_argument("--collect", action="store_true")
    parser.add_argument("--event", choices=("SessionStart", "PreInvocation", "PostInvocation", "Stop", "PreToolUse", "CommandChild"))
    parser.add_argument("--state")
    args = parser.parse_args()
    if args.collect:
        collect(args)
        return 0
    if not args.binary or not args.allow_model_calls:
        parser.error("--binary and --allow-model-calls are required; hook gating is under test")
    if args.bridge_delivery and not args.command_child:
        parser.error("--bridge-delivery requires --command-child")
    if args.during_work and not args.bridge_delivery:
        parser.error("--during-work requires --bridge-delivery")
    if args.probe_participation and (not args.command_child or args.bridge_delivery):
        parser.error("--probe-participation requires --command-child without --bridge-delivery")
    project = Path(args.project).resolve(strict=True)
    binary = str(Path(args.binary).resolve(strict=True))
    hook_path = project / ".agents" / "hooks.json"
    if hook_path.is_symlink():
        parser.error("fixture hooks file must not be a symlink")
    original = hook_path.read_bytes() if hook_path.exists() else None
    previous = json.loads(original) if original is not None else {}
    if not isinstance(previous, dict):
        parser.error("fixture hooks must be an object")
    made_directory = not hook_path.parent.exists()
    hook_path.parent.mkdir(exist_ok=True)
    env = {key: value for key, value in os.environ.items() if key not in ("TMUX", "TMUX_PANE")}
    report = {"schema_version": 1, "provider": "antigravity", "case": "owned-hook-local-interface",
              "status": "unverified", "fixture_only": True, "fixture_prompt_submissions": 0,
              "model_inference": "not_started", "automatic_delivery": "unverified"}
    with tempfile.TemporaryDirectory(prefix="wmux-agy-hooks-", dir="/tmp") as temporary:
        directory = Path(temporary)
        sock, state, output = directory / "tmux.sock", directory / "owner.json", directory / "hooks.jsonl"
        bridge_socket = directory / "bridge.sock"
        dispatch_id = str(uuid.uuid4())
        peer_token = "WMUX_NATIVE_PEER_" + uuid.uuid4().hex[:10].upper()
        peer_prompt = "WMUX_DISPATCH_" + dispatch_id + ": Reply with exactly " + peer_token + ". Do not use tools."
        marker = "wmux-phase0-" + uuid.uuid4().hex[:8]
        child_command = shlex.join([sys.executable, str(Path(__file__).resolve()), "--collect", "--event", "CommandChild",
                                   "--project", str(project), "--state", str(state), "--output", str(output)])
        config = dict(previous)
        config[marker] = {}
        for event in ("SessionStart", "PreInvocation", "PostInvocation", "Stop", "PreToolUse"):
            command = shlex.join([sys.executable, str(Path(__file__).resolve()), "--collect", "--event", event,
                                 "--project", str(project), "--state", str(state), "--output", str(output)])
            if args.command_child:
                command += " --command-child"
            handler = {"type": "command", "command": command, "timeout": 10}
            config[marker][event] = [{"matcher": "", "hooks": [handler]}] if event == "PreToolUse" else [handler]
        installed = json.dumps(config).encode()

        def tmux(*argv):
            return subprocess.check_output(["tmux", "-S", str(sock), "-f", "/dev/null", *argv],
                                           env=env, text=True, stderr=subprocess.DEVNULL, timeout=10)

        def screen():
            return tmux("capture-pane", "-p", "-t", "fixture:0.0")

        def wait(check, reason, seconds=20):
            deadline = time.monotonic() + seconds
            while time.monotonic() < deadline:
                value = check()
                if value:
                    return value
                time.sleep(.2)
            raise RuntimeError(reason)

        def events():
            rows, intact = read_event_log(output)
            if not intact:
                raise RuntimeError("hook_event_log_incomplete_or_invalid")
            return rows

        try:
            hook_path.write_bytes(installed)
            tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "170", "-y", "55",
                 binary, "--settings", '{"toolPermission":"strict","notifications":false}', "--model", "gemini-3.8-flash-low")
            pid = int(tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip())
            start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=3).strip()
            owner = {"pid": pid, "start": start, "allowed_command": child_command if args.command_child else None}
            if args.bridge_delivery:
                owner.update(bridge_socket=str(bridge_socket), allowed_delivery={"dispatch_id": dispatch_id, "prompt": peer_prompt})
                if args.during_work:
                    owner["allowed_delivery"]["required_native_state"] = "CASCADE_RUN_STATUS_RUNNING"
            state.write_text(json.dumps(owner))
            report["fixture_pid"] = pid
            time.sleep(4)
            visible = screen()
            if "Do you trust the contents of this project?" in visible:
                if not args.allow_fixture_trust:
                    raise RuntimeError("fixture_trust_required")
                approve_fixture_trust(visible, project, pid, start, tmux)
                report["fixture_path_trusted"] = True
                wait(lambda: "Do you trust the contents of this project?" not in screen(), "fixture_trust_not_closed", 5)
            version = re.search(r"Antigravity CLI ([0-9.]+)", screen())
            report["native_tui_version"] = version[1] if version else "unknown"
            tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "/hooks")
            tmux("send-keys", "-t", "fixture:0.0", "Enter")
            wait(lambda: "PreInvocation" in screen(), "fixture_hook_types_not_visible")
            if args.command_child and not re.search(r"PreToolUse\s+.*1 hook", screen()):
                raise RuntimeError("exact_command_gate_not_visible_before_model_input")
            tmux("send-keys", "-t", "fixture:0.0", "Down", "Down")
            time.sleep(.3)
            tmux("send-keys", "-t", "fixture:0.0", "Enter")
            wait(lambda: marker in screen(), "fixture_hook_not_visible")
            report["hook_visible_in_native_tui"] = True
            tmux("send-keys", "-t", "fixture:0.0", "Escape")
            wait(lambda: "PreInvocation — Matchers" not in screen(), "fixture_hook_detail_not_closed", 5)
            tmux("send-keys", "-t", "fixture:0.0", "Escape")
            wait(lambda: not re.search(r"(?m)^\s*Hooks\s*$", screen()), "fixture_hook_picker_not_closed", 5)
            time.sleep(.3)
            prompt = "Reply with exactly WMUX_HOOK_GATE_" + uuid.uuid4().hex[:10].upper()
            answer_token = "WMUX_COMMAND_CHILD_" + uuid.uuid4().hex[:10].upper()
            if args.command_child:
                prompt = ("Use run_command exactly once with Cwd=" + str(project) + ". Exact CommandLine on next line:\n" +
                          child_command + "\nAfter the command finishes reply with exactly " + answer_token +
                          ". Do not use other tools or commands. This diagnostic only checks its own process metadata.")
            tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + prompt + "\x1b[201~")
            wait(lambda: (answer_token if args.command_child else prompt) in screen(), "fixture_prompt_not_visible", 5)
            tmux("send-keys", "-t", "fixture:0.0", "Enter")
            report.update(fixture_prompt_submissions=1, model_inference="unverified_until_gate_observed")
            if args.command_child:
                report.update(model_submissions=1, model_inference="allowed_for_owned_command_diagnostic")
                def command_finished():
                    rows = events()
                    visible = screen()
                    gates = [row for row in rows if row["event"] == "PreToolUse"]
                    permission = re.search(r"Requesting permission for:\s*(.*?)\s*Run this command\?", visible, re.S)
                    if permission and not report.get("single_owned_command_permission_approved"):
                        normalize = lambda value: re.sub(r"[\s\"']", "", value)
                        if (len(gates) != 1 or gates[0].get("exact_command_allowed") is not True
                                or normalize(permission[1]) != normalize(child_command)
                                or "> 1. Yes, run command" not in visible):
                            raise RuntimeError("owned_command_permission_not_exact")
                        if tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip() != str(pid):
                            raise RuntimeError("owned_command_permission_process_changed")
                        actual_start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=3).strip()
                        if actual_start != start:
                            raise RuntimeError("owned_command_permission_process_changed")
                        tmux("send-keys", "-t", "fixture:0.0", "Enter")
                        report["single_owned_command_permission_approved"] = True
                    return (any(row["event"] == "CommandChild" for row in rows) and
                            any(row["event"] == "Stop" and row.get("fullyIdle") is True for row in rows) and
                            re.search(r"(?m)^\s*(?:[✦✧●⏺•]\s*)?" + re.escape(answer_token) + r"\s*$", visible))
                wait(command_finished, "owned_command_child_not_observed", 90)
                if not any(row.get("last_user_input_sha256") == hashlib.sha256(prompt.encode()).hexdigest() for row in events()):
                    raise RuntimeError("owned_command_prompt_not_bound")
                report["status"] = "owned_command_child_observation_verified"
            else:
                wait(lambda: any(row["event"] == "PreInvocation" for row in events()) and "WMUX_PREINVOCATION_BLOCKED" in screen(),
                     "fixture_model_gate_not_observed", 30)
                if any(row["event"] == "PostInvocation" for row in events()):
                    raise RuntimeError("unexpected_model_invocation")
                report.update(status="owned_hook_gate_verified", model_inference="blocked_before_first_invocation", model_submissions=0)
            rows = events()
            if len({row["conversation_id"] for row in rows}) != 1:
                report["status"] = "unverified"
                raise RuntimeError("fixture_conversation_ambiguous")
            if args.probe_participation:
                report["status"] = "unverified"
                sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "participation"))
                from cooperative import check_antigravity_fixture
                report["participation"] = check_antigravity_fixture(tmux, sock, project, pid, start, events)
                report["participation"]["source_sha256"]["hook_probe.py"] = hashlib.sha256(Path(__file__).read_bytes()).hexdigest()
                report["status"] = "native_cooperative_participation_verified"
            if args.bridge_delivery:
                report["status"] = "unverified"
                cid = rows[0]["conversation_id"]
                registrations = [row for row in rows if row.get("event") == "CommandChild" and row.get("bridge_ready_verified") is True]
                if len(registrations) != 1 or not matches_owned_socket(bridge_socket, registrations[0].get("bridge_socket_identity")):
                    raise RuntimeError("owned_bridge_ready_identity_missing")
                report["bridge_ready_verified"] = True
                report["bridge_socket_identity"] = registrations[0]["bridge_socket_identity"]
                report["bridge_socket_mode"] = oct(bridge_socket.stat().st_mode & 0o777)
                if report["bridge_socket_mode"] != "0o600":
                    raise RuntimeError("owned_bridge_socket_permissions_invalid")
                def strings(value):
                    if isinstance(value, str):
                        yield value
                    elif isinstance(value, list):
                        for item in value:
                            yield from strings(item)
                    elif isinstance(value, dict):
                        for item in value.values():
                            yield from strings(item)

                def snapshot():
                    if not matches_owned_socket(bridge_socket, report["bridge_socket_identity"]):
                        raise RuntimeError("owned_bridge_socket_identity_changed")
                    raw = bridge_call(bridge_socket, cid, "snapshot")["trajectory"]
                    trajectory = raw.get("trajectory", raw)
                    steps = trajectory.get("steps") if isinstance(trajectory, dict) else None
                    report["native_snapshot_shape"] = {"keys": sorted(raw), "status": raw.get("status"),
                        "cascade_id": trajectory.get("cascadeId"), "trajectory_id": trajectory.get("trajectoryId"),
                        "trajectory_keys": sorted(trajectory) if isinstance(trajectory, dict) else [],
                        "step_types": sorted({step.get("type", "unknown") for step in steps}) if isinstance(steps, list) else []}
                    if not isinstance(steps, list):
                        raise RuntimeError("native_trajectory_steps_unknown")
                    return raw, steps

                reply_field = None
                def bound_reply(source, token, suffix=False):
                    raw, steps = snapshot()
                    inputs = [index for index, step in enumerate(steps) if step.get("type") != "CORTEX_STEP_TYPE_PLANNER_RESPONSE"
                              and source in strings(step)]
                    def matches(step):
                        values = [field_at(step, reply_field)] if reply_field else list(strings(step))
                        return any(value.strip().endswith(token) if suffix else value.strip() == token for value in values)
                    replies = [index for index, step in enumerate(steps) if step.get("type") == "CORTEX_STEP_TYPE_PLANNER_RESPONSE" and matches(step)]
                    if len(inputs) > 1 or len(replies) > 1:
                        raise RuntimeError("native_input_or_reply_ambiguous")
                    if (len(inputs) == len(replies) == 1 and inputs[0] < replies[0]
                            and raw.get("status") == "CASCADE_RUN_STATUS_IDLE"):
                        return {"input_step": inputs[0], "reply_step": replies[0],
                                "trajectory_id": raw["trajectory"].get("trajectoryId"),
                                "input_step_type": steps[inputs[0]].get("type"),
                                "reply_step_type": steps[replies[0]].get("type")}
                    return None

                report["bootstrap_binding"] = wait(lambda: bound_reply(prompt, answer_token), "bootstrap_native_reply_not_bound", 10)
                unused, boot_steps = snapshot()
                reply_field = response_path(boot_steps, answer_token)
                report["native_response_field"] = list(reply_field)
                active_prompt, active_token = None, "WMUX_ACTIVE_" + uuid.uuid4().hex[:10].upper()
                if args.during_work:
                    active_prompt = "Write the numbers from 1 to 400 separated by spaces. End with " + active_token + " on its own line. Do not use tools."
                    tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + active_prompt + "\x1b[201~")
                    wait(lambda: active_token in screen(), "active_prompt_not_visible", 5)
                    tmux("send-keys", "-t", "fixture:0.0", "Enter")
                    report["model_submissions"] += 1
                    report["fixture_prompt_submissions"] += 1
                    sampled_states = set()
                    def running():
                        raw, unused = snapshot()
                        sampled_states.add(raw.get("status"))
                        report["active_state_samples"] = sorted(sampled_states)
                        return raw.get("status") == "CASCADE_RUN_STATUS_RUNNING"
                    wait(running, "native_working_not_observed", 10)
                draft_token = "WMUX_DRAFT_" + uuid.uuid4().hex[:10].upper()
                draft_reply = "WMUX_DRAFT_DONE_" + uuid.uuid4().hex[:10].upper()
                draft = "작성 중 " + draft_token + "; Reply with exactly " + draft_reply + ". Do not use tools."
                def composer():
                    lines = screen().splitlines()
                    for index in range(len(lines) - 1, -1, -1):
                        if lines[index].lstrip().startswith(">"):
                            return "\n".join(lines[index:])
                    return ""
                tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + draft + "\x1b[201~")
                wait(lambda: draft in composer(), "native_draft_not_visible", 5)
                report.update(dispatch_id=dispatch_id, delivery="delivery_unknown", automatic_retry=False)
                if not matches_owned_socket(bridge_socket, report["bridge_socket_identity"]):
                    raise RuntimeError("owned_bridge_socket_identity_changed")
                report["agentapi_send_result"] = bridge_call(bridge_socket, cid, "send", dispatch_id=dispatch_id, prompt=peer_prompt)
                report["model_submissions"] += 1
                if report["agentapi_send_result"].get("exit_code") != 0:
                    raise RuntimeError("agentapi_send_not_confirmed")
                report["peer_binding"] = wait(lambda: bound_reply(peer_prompt, peer_token), "native_peer_reply_not_bound", 60)
                if args.during_work:
                    active = bound_reply(active_prompt, active_token, suffix=True)
                    if not active or active["reply_step"] >= report["peer_binding"]["reply_step"]:
                        raise RuntimeError("native_active_response_not_preserved_in_order")
                    unused, current_steps = snapshot()
                    active_text = field_at(current_steps[active["reply_step"]], reply_field).strip()
                    before_token = active_text[:-len(active_token)]
                    if re.findall(r"\b\d+\b", before_token) != [str(number) for number in range(1, 401)] or peer_token in active_text:
                        raise RuntimeError("native_active_response_changed_or_incomplete")
                    report.update(active_binding=active, active_response_complete=True, original_reply_before_peer_reply=True)
                report["draft_preserved"] = draft in composer()
                unused, steps = snapshot()
                report["draft_not_submitted_or_merged"] = not any(draft_token in value for step in steps for value in strings(step))
                if not report["draft_preserved"] or not report["draft_not_submitted_or_merged"]:
                    raise RuntimeError("native_peer_draft_invariant_failed")
                report["delivery"] = "reply_observed"
                tmux("send-keys", "-t", "fixture:0.0", "Enter")
                report["model_submissions"] += 1
                report["fixture_prompt_submissions"] += 1
                report["draft_binding"] = wait(lambda: bound_reply(draft, draft_reply), "native_draft_submission_not_bound", 60)
                report.update(status="native_agentapi_working_delivery_verified" if args.during_work else "native_agentapi_delivery_verified", automatic_delivery="fixture_candidate",
                              draft_submitted_intact=True, binding_source="owned CLI command child + local RPC + native trajectory steps",
                              native_client_dispatch_id="fixture text marker; structured field not established")
        except (RuntimeError, OSError, ValueError, subprocess.SubprocessError) as error:
            report["reason"] = str(error) if isinstance(error, RuntimeError) else type(error).__name__
            if args.inspect_startup:
                try:
                    diagnostic = re.sub(r"https?://[^\s]+|[\w.+-]+@[\w.-]+\.[A-Za-z]+|/(?:Users|private|tmp|home)/[^\s]+", "[private]", screen())
                    print("[owned hook diagnostic]\n" + diagnostic[:6000], file=sys.stderr)
                except (OSError, subprocess.SubprocessError):
                    pass
        finally:
            cleanup_fixture(report, output=output, bridge_socket=bridge_socket, state=state,
                            bridge_delivery=args.bridge_delivery, tmux=tmux, hook_path=hook_path,
                            original=original, installed=installed, made_directory=made_directory)
    Path(args.output).write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps({key: value for key, value in report.items() if key != "events"}, indent=2))
    return 0 if report["status"].endswith("_verified") else 1


if __name__ == "__main__":
    sys.exit(main())
