#!/usr/bin/env python3
"""Owned Antigravity shell metadata and fixture participation; never saves keys."""
import argparse
from dataclasses import asdict
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import time
import urllib.request

from binding import (BindingError, Membership, NativeIdentity, PaneIdentity, canonical_uuid,
                     check_pane, recheck)
from session_command import (assert_descendant, caller_pane, decode_binding, read_private,
                             write_result)

sys.path.append(str(Path(__file__).resolve().parents[1] / "antigravity"))
from hook_probe import append_event, loopback_endpoint, scoped_payload
from local_bridge import checked_trajectory


def owned_pane(owner):
    pane = caller_pane()
    check_pane(PaneIdentity(**owner["pane"]), pane)
    return pane


def shell_identity(pane, environment=None, facts=None):
    env = os.environ if environment is None else environment
    facts = {} if facts is None else facts
    fields = ("ANTIGRAVITY_CONVERSATION_ID", "ANTIGRAVITY_LS_ADDRESS",
              "ANTIGRAVITY_CSRF_TOKEN", "ANTIGRAVITY_AGENTAPI_EXE")
    facts["environment_fields_present"] = {key: bool(env.get(key)) for key in fields}
    cid = env.get("ANTIGRAVITY_CONVERSATION_ID")
    if not canonical_uuid(cid):
        raise BindingError("shell_current_conversation_unavailable")
    facts["conversation_id"] = cid
    local = loopback_endpoint(env.get("ANTIGRAVITY_LS_ADDRESS", ""))
    csrf = env.get("ANTIGRAVITY_CSRF_TOKEN")
    if not local or not csrf:
        raise BindingError("shell_local_connection_unavailable")
    endpoint, port = local
    listeners = subprocess.run(["lsof", "-a", "-p", str(pane.pid), "-iTCP", "-sTCP:LISTEN", "-n", "-P", "-Fn"],
                               capture_output=True, text=True, timeout=3)
    # Match the complete port, not a substring of another port.
    names = [line[1:] for line in listeners.stdout.splitlines() if line.startswith("n")]
    if listeners.returncode or not any(name.rsplit(":", 1)[-1] == str(port) for name in names):
        raise BindingError("shell_local_endpoint_not_owned")
    facts["local_port_owned"] = True
    request = urllib.request.Request(endpoint + "/exa.language_server_pb.LanguageServerService/GetCascadeTrajectory",
                                     data=json.dumps({"cascadeId": cid}).encode(),
                                     headers={"Content-Type": "application/json", "x-codeium-csrf-token": csrf})
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with opener.open(request, timeout=3) as response:
        body = response.read((2 << 20) + 1)
        facts["rpc_http_status"] = response.status
    if len(body) > 2 << 20:
        raise BindingError("shell_rpc_response_too_large")
    trajectory = checked_trajectory(json.loads(body), cid)
    facts["rpc_trajectory_bound"] = True
    facts["rpc_step_count"] = len(trajectory["trajectory"]["steps"])
    return NativeIdentity("antigravity", cid, pane.pid, pane.process_started, pane.project,
                          "antigravity_command_child", ("owned_loopback", port))


def observe(owner, action, request_path=None):
    facts = {"fixture_only": True, "action": action, "status": "unverified"}
    pane = owned_pane(owner)
    facts.update(caller_descendant_verified=True, pane_pid=pane.pid, process_started=pane.process_started,
                 project=pane.project)
    if action == "inspect":
        try:
            native = shell_identity(pane, facts=facts)
            check_pane(pane, owned_pane(owner))
            facts.update(status="identity_verified", native=asdict(native))
        except (BindingError, OSError, ValueError, subprocess.SubprocessError) as error:
            facts["reason"] = str(error) if isinstance(error, BindingError) else type(error).__name__
        return facts
    request = read_private(request_path)
    if request.get("fixture_only") is not True or not canonical_uuid(request.get("request_id")):
        raise BindingError("fixture_request_invalid")
    binding = decode_binding(request["binding"])
    if binding.native.provider != "antigravity":
        raise BindingError("fixture_provider_unsupported")
    check_pane(binding.pane, pane)
    recheck(binding, lambda: Membership(**read_private(request["membership_file"])),
            lambda: owned_pane(owner), lambda current: shell_identity(current, facts=facts))
    facts.update(status="intent_verified", binding=asdict(binding), request_id=request["request_id"],
                 product_membership_registry_verified=False)
    return facts


def hook(owner_path, output, event, role):
    # This gate returns terminate even when metadata collection fails.
    try:
        owner = read_private(owner_path)
        payload = json.load(sys.stdin)
        pane = PaneIdentity(**owner["pane"])
        if not scoped_payload(payload, Path(pane.project)):
            return
        assert_descendant(pane.pid)
        started = subprocess.check_output(["ps", "-p", str(pane.pid), "-o", "lstart="],
                                          text=True, timeout=3).strip()
        if started != pane.process_started:
            return
        record = {"event": event, "role": role, "conversation_id": payload["conversationId"],
                  "project": pane.project, "owned_process_chain": True, "pid": pane.pid,
                  "process_started": pane.process_started, "observed_ns": time.time_ns(),
                  "environment_fields_present": {key: bool(os.environ.get(key)) for key in
                      ("ANTIGRAVITY_CONVERSATION_ID", "ANTIGRAVITY_LS_ADDRESS",
                       "ANTIGRAVITY_CSRF_TOKEN", "ANTIGRAVITY_AGENTAPI_EXE")},
                  "environment_conversation_matches": os.environ.get("ANTIGRAVITY_CONVERSATION_ID") == payload["conversationId"]}
        if isinstance(payload.get("lastUserInput"), str):
            record["last_user_input_sha256"] = hashlib.sha256(payload["lastUserInput"].encode()).hexdigest()
        for name in ("invocationNum", "executionNum"):
            value = payload.get(name)
            if type(value) is int and value >= 0:
                record[name] = value
        if type(payload.get("fullyIdle")) is bool:
            record["fullyIdle"] = payload["fullyIdle"]
        if payload.get("terminationReason") == "TERMINAL_CUSTOM_HOOK":
            record["terminationReason"] = "TERMINAL_CUSTOM_HOOK"
        append_event(output, record)
    finally:
        if event == "PreInvocation":
            print(json.dumps({"terminationBehavior": "terminate", "injectSteps": [
                {"errorMessage": {"userMessage": "WMUX_LOCAL_ONLY_GATE"}}]}))


def statusline(owner_path, output):
    """Consume only allowed fields; never persist the complete status payload."""
    try:
        owner = read_private(owner_path)
        pane = owned_pane(owner)
        payload = json.load(sys.stdin)
        if not isinstance(payload, dict) or payload.get("cwd") != pane.project:
            raise BindingError("statusline_project_unverified")
        cid = payload.get("conversation_id")
        if cid not in (None, "") and not canonical_uuid(cid):
            raise BindingError("statusline_conversation_invalid")
        append_event(output, {"event": "StatusLine", "conversation_id": cid or None,
                              "session_id_matches": payload.get("session_id") == cid,
                              "agent_state": payload.get("agent_state") if payload.get("agent_state") in
                              ("idle", "working", "tool_use", "reviewing", "authenticating", "initializing", "error") else None,
                              "owned_process_chain": True, "observed_ns": time.time_ns(),
                              "pid": pane.pid, "process_started": pane.process_started, "project": pane.project})
    finally:
        print("WMUX_LOCAL_STATUS")


def edit_group(config, name, definition, install):
    """Pure fixture edit: preserve other groups; conflicting owned data is retained."""
    if not isinstance(config, dict) or not isinstance(definition, dict):
        raise BindingError("fixture_hook_config_invalid")
    result = dict(config)
    if name in result and result[name] != definition:
        raise BindingError("fixture_owned_hook_changed")
    if install:
        result[name] = definition
    elif name in result:
        del result[name]
    else:
        raise BindingError("fixture_owned_hook_missing")
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("inspect", "join", "leave", "hook", "statusline"))
    parser.add_argument("--owner", required=True)
    parser.add_argument("--result", required=True)
    parser.add_argument("--fixture-request")
    parser.add_argument("--event", choices=("SessionStart", "PreInvocation", "PostInvocation", "Stop"))
    parser.add_argument("--role")
    args = parser.parse_args()
    if args.action == "statusline":
        statusline(args.owner, args.result)
        return 0
    if args.action == "hook":
        if not args.event or not args.role:
            parser.error("hook event and role required")
        hook(args.owner, args.result, args.event, args.role)
        return 0
    result = {"fixture_only": True, "action": args.action, "status": "rejected"}
    try:
        result = observe(read_private(args.owner), args.action, args.fixture_request)
    except (BindingError, OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError) as error:
        result["reason"] = str(error) if isinstance(error, BindingError) else type(error).__name__
    write_result(args.result, result)
    print("WMUX_LOCAL_" + result["status"].upper())
    return 0 if result["status"] in ("identity_verified", "intent_verified") else 1


if __name__ == "__main__":
    raise SystemExit(main())
