#!/usr/bin/env python3
"""Phase 0: isolated native Antigravity TUI and optional peer delivery (two prompts)."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
import uuid


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--allow-fixture-trust", action="store_true",
                        help="requires user permission to trust exactly --project in Antigravity")
    parser.add_argument("--allow-model-calls", action="store_true",
                        help="also check a direct turn and a peer turn while a draft is present")
    parser.add_argument("--model", default="gemini-3.8-flash-low")
    parser.add_argument("--isolated-cli-profile", action="store_true",
                        help="probe the installed binary's internal --cli_dir_name with an owned RPC CSRF")
    args = parser.parse_args()
    binary = str(Path(args.binary).resolve(strict=True))
    project = Path(args.project).resolve(strict=True)
    # Terminal input was not observed in the native-server flag experiments.
    # Use the public entrypoint and only inspect our own startup metadata for CSRF.
    csrf = ""
    profile_args = []
    if args.isolated_cli_profile:
        csrf = str(uuid.uuid4())
        profile_args = ["--cli_dir_name=wmux-phase0-" + uuid.uuid4().hex[:12], "--csrf_token=" + csrf]
    env = {k: v for k, v in os.environ.items() if k not in ("TMUX", "TMUX_PANE")}
    report = {"schema_version": 1, "provider": "antigravity", "model_calls": 0, "delivery": "not_sent",
              "fixture_only": True, "automatic_delivery": "unverified", "status": "native_rpc_unverified",
              "entrypoint": "public terminal flags only", "rpc_auth": "no externally supplied CSRF; own PID ports only"}
    if args.isolated_cli_profile:
        report.update(entrypoint="terminal --cli_dir_name (internal)", rpc_auth="fixture-supplied local CSRF")
    with tempfile.TemporaryDirectory(prefix="wmux-agy-native-", dir="/tmp") as directory:
        directory = Path(directory)
        sock = str(directory / "tmux.sock")

        def tmux(*argv):
            return subprocess.check_output(["tmux", "-S", sock, "-f", "/dev/null", *argv],
                                           env=env, text=True, stderr=subprocess.DEVNULL, timeout=10)

        def capture():
            return tmux("capture-pane", "-p", "-t", "fixture:0.0")

        def wait(check, reason, seconds=90):
            deadline = time.monotonic() + seconds
            while time.monotonic() < deadline:
                value = check()
                if value:
                    return value
                time.sleep(.2)
            raise RuntimeError(reason)

        def rpc(method, payload):
            if method not in ("GetAllCascadeTrajectories", "GetCascadeTrajectory", "GetCascadeTrajectorySteps",
                              "SendAgentMessage", "SendUserCascadeMessage"):
                raise RuntimeError("rpc_method_not_allowed")
            if method != "GetAllCascadeTrajectories":
                target = payload.get("cascadeId", payload.get("recipient"))
                if target != report.get("fixture_conversation_id"):
                    raise RuntimeError("rpc_target_not_fixture")
            if method in ("SendAgentMessage", "SendUserCascadeMessage"):
                current_pid = tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip()
                current_start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=5).strip()
                if current_pid != str(pid) or current_start != process_start:
                    raise RuntimeError("fixture_process_changed")
                listeners = subprocess.run(["lsof", "-a", "-p", str(pid), "-iTCP", "-sTCP:LISTEN", "-n", "-P", "-Fn"],
                                           capture_output=True, text=True, timeout=5)
                if not any(re.search(r":%d$" % endpoint_port, line) for line in listeners.stdout.splitlines() if line.startswith("n")):
                    raise RuntimeError("fixture_port_ownership_changed")
                report["delivery"] = "delivery_unknown"
            request = urllib.request.Request(endpoint + "/" + method, data=json.dumps(payload).encode(),
                                             headers={"Content-Type": "application/json", "x-codeium-csrf-token": csrf})
            try:
                with urllib.request.urlopen(request, timeout=5) as response:
                    data = response.read((4 << 20) + 1)
                if len(data) > 4 << 20:
                    raise RuntimeError("rpc_response_too_large")
                result = json.loads(data)
            except urllib.error.HTTPError as error:
                report["rpc_error"] = {"method": method, "http_status": error.code}
                raise RuntimeError("fixture_rpc_error") from None
            if not isinstance(result, dict) or "code" in result:
                raise RuntimeError("fixture_rpc_response_unknown")
            return result

        def summaries():
            result = rpc("GetAllCascadeTrajectories", {})
            value = result.get("trajectorySummaries", {})
            if not isinstance(value, dict):
                raise RuntimeError("fixture_registry_unknown")
            if report.get("fixture_conversation_id") and set(value) != {report["fixture_conversation_id"]}:
                raise RuntimeError("fixture_registry_changed")
            return value

        def steps():
            result = rpc("GetCascadeTrajectory", {"cascadeId": report["fixture_conversation_id"]})
            trajectory = result.get("trajectory", result)
            value = trajectory.get("steps") if isinstance(trajectory, dict) else None
            if not isinstance(value, list):
                report["trajectory_response_keys"] = list(result)
                raise RuntimeError("trajectory_steps_unknown")
            return value

        def strings(value):
            if isinstance(value, str):
                yield value
            elif isinstance(value, list):
                for item in value:
                    yield from strings(item)
            elif isinstance(value, dict):
                for item in value.values():
                    yield from strings(item)

        def reply_idle(token):
            rows = summaries()
            if rows[report["fixture_conversation_id"]].get("status") != "CASCADE_RUN_STATUS_IDLE":
                return None
            trajectory = steps()
            matches = [i for i, step in enumerate(trajectory)
                       if step.get("type") == "CORTEX_STEP_TYPE_PLANNER_RESPONSE" and token in strings(step)]
            if len(matches) > 1:
                raise RuntimeError("fixture_reply_ambiguous")
            return {"index": matches[0], "steps": trajectory} if matches else None

        try:
            tmux("new-session", "-d", "-s", "fixture", "-c", str(project), "-x", "140", "-y", "50",
                 binary, *profile_args,
                 "--log-file", str(directory / "cli.log"), "--settings", '{"toolPermission":"strict","notifications":false}',
                 "--model", args.model)
            pid = int(tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_pid}").strip())
            report["fixture_pid"] = pid
            process_start = subprocess.check_output(["ps", "-p", str(pid), "-o", "lstart="], text=True, timeout=5).strip()
            time.sleep(4)  # The backend can listen before the workspace trust UI appears.
            if not args.isolated_cli_profile:
                command = subprocess.check_output(["ps", "-ww", "-p", str(pid), "-o", "command="], text=True, timeout=5)
                match = re.search(r"(?:^|\s)--csrf_token(?:=|\s+)([A-Za-z0-9_-]{16,128})(?:\s|$)", command)
                report["own_process_csrf_flag_present"] = match is not None
                if match:
                    csrf = match[1]
                    report["rpc_auth"] = "local CSRF from exact owned fixture PID argv; not recorded"
                else:
                    try:
                        startup = (directory / "cli.log").read_text(errors="replace")
                    except OSError:
                        startup = ""
                    match = re.search(r'"csrf(?:Token|_token)"\s*:\s*"([A-Za-z0-9_-]{16,128})"', startup)
                    report["own_startup_csrf_field_present"] = match is not None
                    if match:
                        csrf = match[1]
                        report["rpc_auth"] = "local CSRF from owned fixture startup metadata; not recorded"
            deadline = time.monotonic() + 20
            while time.monotonic() < deadline:
                screen = capture()
                if "Do you trust the contents of this project?" in screen:
                    report["trust_prompt_observed"] = True
                    if not args.allow_fixture_trust:
                        report["status"] = "folder_trust_required"
                        break
                    if str(project) not in screen:
                        report["status"] = "trust_path_not_visible"
                        break
                    if not re.search(r"(?m)^\s*> Yes, I trust this folder\s*$", screen):
                        report["status"] = "trust_yes_not_selected"
                        break
                    tmux("send-keys", "-t", "fixture:0.0", "Enter")
                    report["fixture_path_trusted"] = True
                    time.sleep(.5)
                    continue
                if re.search(r"(?i)sign in to|sign in with|log in to", screen):
                    report["status"] = "interactive_login_required"
                    break
                owned = subprocess.run(["lsof", "-a", "-p", str(pid), "-iTCP", "-sTCP:LISTEN", "-n", "-P", "-Fn"],
                                       capture_output=True, text=True, timeout=5)
                ports = set()
                for line in owned.stdout.splitlines():
                    match = re.fullmatch(r"n(?:127\.0\.0\.1|localhost|\[::1\]):(\d+)", line)
                    if match:
                        ports.add(int(match[1]))
                report["owned_listener_count"] = len(ports)
                for port in sorted(ports):
                    request = urllib.request.Request(
                        "http://127.0.0.1:%d/exa.language_server_pb.LanguageServerService/GetAllCascadeTrajectories" % port,
                        data=b"{}", headers={"Content-Type": "application/json", "x-codeium-csrf-token": csrf})
                    try:
                        with urllib.request.urlopen(request, timeout=2) as response:
                            result = json.loads(response.read(1 << 20))
                    except urllib.error.HTTPError as error:
                        report["last_http_status"] = error.code
                        continue
                    except (OSError, ValueError):
                        continue
                    if not isinstance(result, dict) or "code" in result:
                        continue
                    report["response_keys"] = [key for key in result if re.fullmatch(r"[A-Za-z_]{1,80}", key)]
                    report["response_empty"] = result == {}
                    endpoint = "http://127.0.0.1:%d/exa.language_server_pb.LanguageServerService" % port
                    endpoint_port = port
                    report["status"] = "native_rpc_available"
                    break
                if report["status"] == "native_rpc_available":
                    break
                time.sleep(.2)
            if report["status"] == "native_rpc_available" and args.allow_model_calls:
                if summaries():
                    raise RuntimeError("new_profile_registry_not_empty")
                report["initial_registry_empty"] = True
                token = "WMUX_AGY_INITIAL_" + uuid.uuid4().hex[:12].upper()
                prompt = "Reply with exactly " + token + " and nothing else. Do not use tools."
                tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + prompt + "\x1b[201~")
                wait(lambda: token in capture(), "fixture_input_not_visible", 10)
                tmux("send-keys", "-t", "fixture:0.0", "Enter")
                report["model_calls"] += 1
                rows = wait(summaries, "fixture_conversation_not_created", 20)
                if len(rows) != 1:
                    raise RuntimeError("fixture_conversation_ambiguous")
                sid = next(iter(rows))
                uuid.UUID(sid)
                report["fixture_conversation_id"] = sid
                report["requested_model"] = args.model
                direct = wait(lambda: reply_idle(token), "direct_reply_not_observed")
                direct_inputs = [step for step in direct["steps"] if step.get("type") == "CORTEX_STEP_TYPE_USER_INPUT"]
                if len(direct_inputs) != 1 or prompt not in strings(direct_inputs[0]):
                    raise RuntimeError("direct_input_not_bound")
                report["direct_reply_index"] = direct["index"]
                report["direct_input_bound"] = True
                draft = "미제출 한글 초안 " + uuid.uuid4().hex[:12]
                tmux("send-keys", "-t", "fixture:0.0", "-l", "--", "\x1b[200~" + draft + "\x1b[201~")
                wait(lambda: draft in capture(), "draft_not_visible", 10)
                peer_token = "WMUX_AGY_PEER_" + uuid.uuid4().hex[:12].upper()
                sender = "wmux-phase0:" + uuid.uuid4().hex
                peer_prompt = "Reply with exactly " + peer_token + " and nothing else. Do not use tools."
                rpc("SendAgentMessage", {"recipient": sid, "senderId": sender, "displayTitle": "wmux Phase 0 fixture", "content": peer_prompt})
                report["peer_rpc_acknowledged"] = True
                report["model_calls"] += 1
                rpc("SendUserCascadeMessage", {"cascadeId": sid, "deliveryStrategy": "MESSAGE_DELIVERY_STRATEGY_NEXT_INVOCATION"})
                peer = wait(lambda: reply_idle(peer_token), "peer_reply_not_observed")
                report["draft_preserved"] = draft in capture()
                report["peer_reply_index"] = peer["index"]
                report["native_step_types"] = [step.get("type") for step in peer["steps"]]
                report["peer_did_not_merge_into_user_input"] = len(
                    [step for step in peer["steps"] if step.get("type") == "CORTEX_STEP_TYPE_USER_INPUT"]) == 1
                report["peer_sender_observed"] = any(sender in strings(step) for step in peer["steps"])
                report["delivery"] = "rpc_acknowledged_reply_observed"
                report["status"] = "peer_delivery_verified" if (report["draft_preserved"] and report["peer_did_not_merge_into_user_input"]
                                                                and peer["index"] > direct["index"]) else "peer_delivery_limited"
                report["automatic_delivery"] = "limited"
        except RuntimeError as error:
            report["status"] = "blocked"
            report["reason"] = str(error)
        except (subprocess.SubprocessError, OSError, ValueError):
            report["status"] = "native_fixture_failed"
        finally:
            try:
                tmux("kill-server")
                report["fixture_stopped"] = True
            except (subprocess.SubprocessError, OSError):
                fixture_pid = report.get("fixture_pid")
                report["fixture_stopped"] = False
                if isinstance(fixture_pid, int) and fixture_pid > 0:
                    try:
                        os.kill(fixture_pid, 0)
                    except ProcessLookupError:
                        report["fixture_stopped"] = True
                    except OSError:
                        pass
    Path(args.output).write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report, indent=2))
    return 0 if report["status"] in ("native_rpc_available", "peer_delivery_verified") else 1


if __name__ == "__main__":
    raise SystemExit(main())
