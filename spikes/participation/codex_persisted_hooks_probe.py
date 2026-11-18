#!/usr/bin/env python3
"""Phase 0: project-only native hook trust writes and interrupted-write reconciliation."""
import argparse
from copy import deepcopy
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import time

from binding import BindingError
from codex_hook_file_fixture import child_publish, digest, prepare, publish, reconcile, with_states
from codex_hooks_probe import DenyProvider, OwnedRPC, observe_shared_daemon
from codex_hooks_runtime import owned_metadata
from probe import file_digest, private_json, process_stopped


class ProjectConfigRPC(OwnedRPC):
    def __init__(self, binary, env, errors, barrier, project):
        self.project = Path(project).resolve(strict=True)
        self.config_file = self.project / ".codex" / "config.toml"
        self.reviewed_hashes, self.disabled_inherited_keys = {}, set()
        self.guard_key, self.guard_hash = None, None
        super().__init__(binary, env, errors, barrier)

    def validate_config(self, method, params):
        if self.config_file.is_symlink() or self.config_file.parent.is_symlink() or not self.config_file.is_file():
            raise BindingError("owned_config_path_changed")
        if method == "config/read":
            if params != {"cwd": str(self.project), "includeLayers": True}:
                raise BindingError("config_read_out_of_owned_project")
            return
        if method != "config/batchWrite" or set(params) != {"filePath", "expectedVersion", "edits", "reloadUserConfig"}:
            raise BindingError("project_config_write_scope_invalid")
        if (params["filePath"] != str(self.config_file) or not isinstance(params["expectedVersion"], str)
                or not params["expectedVersion"] or params["reloadUserConfig"] is not False):
            raise BindingError("project_config_write_target_or_version_invalid")
        edits = params["edits"]
        if (not isinstance(edits, list) or len(edits) != 1 or not isinstance(edits[0], dict)
                or set(edits[0]) != {"keyPath", "mergeStrategy", "value"}
                or edits[0]["keyPath"] != "hooks.state" or edits[0]["mergeStrategy"] != "replace"
                or not isinstance(edits[0]["value"], dict)):
            raise BindingError("project_config_write_edit_invalid")
        states = edits[0]["value"]
        for key, state in states.items():
            if not isinstance(state, dict) or set(state) - {"enabled", "trusted_hash"}:
                raise BindingError("project_config_hook_state_invalid")
            if key in self.disabled_inherited_keys:
                if state != {"enabled": False}:
                    raise BindingError("inherited_hook_can_only_be_disabled_in_fixture")
                continue
            if key not in self.reviewed_hashes:
                raise BindingError("project_config_hook_key_not_reviewed")
            if "enabled" in state and type(state["enabled"]) is not bool:
                raise BindingError("project_config_hook_enabled_invalid")
            if state.get("trusted_hash") not in self.reviewed_hashes[key]:
                raise BindingError("project_config_hash_not_reviewed")
        if self.guard_key is not None and (states.get(self.guard_key, {}).get("trusted_hash") != self.guard_hash
                or states[self.guard_key].get("enabled", True) is not True):
            raise BindingError("persisted_prompt_guard_must_remain_trusted_and_enabled")
        if not self.disabled_inherited_keys <= set(states):
            raise BindingError("inherited_hook_disable_missing")

    def call(self, method, params):
        if method in ("config/read", "config/batchWrite"):
            self.validate_config(method, params)
            return self._request(method, params)
        return super().call(method, params)


def project_layer(response, project):
    rows = [row for row in response.get("layers", []) if row.get("name") == {
        "type": "project", "dotCodexFolder": str(Path(project) / ".codex")}]
    if (len(rows) != 1 or rows[0].get("disabledReason") or not isinstance(rows[0].get("version"), str)
            or not rows[0]["version"] or not isinstance(rows[0].get("config"), dict)):
        raise BindingError("owned_project_config_layer_unverified")
    return rows[0]


def write_params(rpc, version, states):
    return {"filePath": str(rpc.config_file), "expectedVersion": version, "reloadUserConfig": False,
            "edits": [{"keyPath": "hooks.state", "mergeStrategy": "replace", "value": states}]}


def read_events(path):
    if not path.exists():
        return []
    body = path.read_bytes()
    if body and not body.endswith(b"\n"):
        raise BindingError("persisted_hook_log_incomplete")
    rows = [json.loads(line) for line in body.splitlines()]
    if any(not isinstance(row, dict) for row in rows):
        raise BindingError("persisted_hook_log_invalid")
    return rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project")
    parser.add_argument("--output")
    parser.add_argument("--publish-once")
    parser.add_argument("--crash-after-publish", action="store_true")
    args = parser.parse_args()
    if args.publish_once:
        child_publish(args.publish_once, args.crash_after_publish)
        return 0
    if not args.project or not args.output or args.crash_after_publish:
        parser.error("--project and --output are required for the native probe")
    project, output = Path(args.project).resolve(strict=True), Path(args.output)
    if output.exists() or output.is_symlink():
        parser.error("output must be a new evidence file")
    directory = project / ".codex"
    if directory.exists() or directory.is_symlink():
        parser.error("owned fixture .codex directory must be absent")
    binary = Path(shutil.which("codex")).resolve(strict=True)
    binary_hash = file_digest(binary)
    global_paths = [Path.home()/".codex/config.toml", Path.home()/".codex/hooks.json"]
    def global_hashes():
        return {str(path): file_digest(path) if path.exists() else None for path in global_paths}
    shared_before = observe_shared_daemon(binary)
    report = {"schema_version": 1, "provider": "codex", "fixture_only": True, "status": "unverified",
        "scope": "project-state readback, native self-trust rejection boundary, and file publication crash; no runtime input",
        "provider_submissions": 0, "assistant_responses": 0, "guarded_turn_requests": 0,
        "local_shell_commands_submitted": 0, "config_api_writes": 0, "global_settings_changed_intentionally": False,
        "home_or_codex_home_changed": False, "credential_files_read_directly": False,
        "cli_hook_browser_verified": False, "product_installer_verified": False,
        "uncooperative_writer_atomic_cas_verified": False, "power_loss_recovery_verified": False,
        "binary_sha256_before": binary_hash,
        "private_cli_version": subprocess.check_output([str(binary), "--version"], text=True, timeout=10).strip(),
        "shared_daemon_before": shared_before, "global_settings_sha256_before": global_hashes(),
        "source_sha256": {name: file_digest(Path(__file__).with_name(name)) for name in (
            "codex_persisted_hooks_probe.py", "codex_hook_file_fixture.py", "codex_persisted_fixture_hook.py",
            "codex_fixture_hook.py", "codex_hooks_probe.py", "codex_hooks_runtime.py", "session_command.py")},
        "cases": {}, "servers": [], "project_observations": [], "publications": [],
        "project_state_native_trust_verified": False, "hook_runtime_verified": False}
    rpc, root, events_file, barrier = None, None, None, None
    files = {}
    env = {key:value for key,value in os.environ.items() if key not in ("TMUX", "TMUX_PANE", "CODEX_THREAD_ID", "CODEX_TURN_ID")}
    def passed(name, **facts):
        report["cases"][name] = {"passed": True, **facts}
        print("[codex-persisted] " + name, file=sys.stderr, flush=True)
    def write_owned(path, body):
        if path in files:
            if path.is_symlink() or path.read_bytes() != files[path]:
                raise BindingError("owned_project_file_changed_externally")
            path.write_bytes(body)
        else:
            descriptor = os.open(path, os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW, 0o600)
            with os.fdopen(descriptor, "wb") as stream:
                stream.write(body)
        files[path] = body
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-codex-persisted-", dir="/tmp") as temporary:
            root = Path(temporary).resolve()
            owner_file, events_file = root/"owner.json", root/"events.jsonl"
            directory.mkdir(mode=0o700)
            config_file, hook_file = directory/"config.toml", directory/"hooks.json"
            write_owned(config_file, b'# existing fixture setting\nhide_agent_reasoning = false\n[features]\nhooks = true\n')
            with (root/"stderr.log").open("wb") as errors, DenyProvider() as barrier:
                helper = Path(__file__).with_name("codex_persisted_fixture_hook.py").resolve()
                commands = {}
                def command(role, revision="v1"):
                    return shlex.join([sys.executable, "-B", str(helper), "--project", str(project),
                        "--owner-file", str(owner_file), "--output", str(events_file), "--role", role, "--revision", revision])
                def group(role, revision="v1"):
                    return {"hooks": [{"type":"command", "command":command(role, revision), "timeout":10}]}
                definitions = {"description":"existing fixture hook preserved", "hooks": {
                    "SessionStart":[group("existing"), group("wmux")], "UserPromptSubmit":[group("guard")]}}
                baseline_keys, reviewed, guard_key, guard_hash = set(), {}, None, None
                def stop_server():
                    nonlocal rpc
                    if rpc is not None:
                        row = report["servers"][-1]
                        row.update(methods=rpc.methods, owned_thread_ids=sorted(rpc.threads), hook_completions=rpc.hook_completions)
                        report["guarded_turn_requests"] += rpc.methods.count("turn/start")
                        rpc.close()
                        row["stopped"] = process_stopped(rpc.process.pid)
                        rpc = None
                def start_server():
                    nonlocal rpc
                    rpc = ProjectConfigRPC(binary, env, errors, barrier, project)
                    report["servers"].append({"pid":rpc.process.pid})
                    started = subprocess.check_output(["ps", "-p", str(rpc.process.pid), "-o", "lstart="], text=True, timeout=3).strip()
                    report["servers"][-1]["started"] = started
                    private_json(owner_file, {"fixture_only":True, "project":str(project), "pid":rpc.process.pid, "started":started})
                    rpc.call("initialize", {"clientInfo":{"name":"wmux_owned_project_trust", "version":"0.0.0"},
                        "capabilities":{"experimentalApi":True}})
                    rpc.disabled_inherited_keys, rpc.reviewed_hashes = baseline_keys, reviewed
                    rpc.guard_key, rpc.guard_hash = guard_key, guard_hash
                def metadata(revision="v1", sid=None):
                    response = rpc.call("hooks/list", {"threadId":sid} if sid else {"cwds":[str(project)]})
                    rows = owned_metadata(response, hook_file, [command("existing"),command("wmux",revision),command("guard")])
                    return rows
                def save_states(states, reason):
                    layer = project_layer(rpc.call("config/read", {"cwd":str(project),"includeLayers":True}), project)
                    rpc.validate_config("config/batchWrite", write_params(rpc, layer["version"], states))
                    before = files[config_file]
                    after = with_states(before, states)
                    publish(project, before, after)
                    files[config_file] = after
                    report["publications"].append({"reason":reason, "before_sha256":digest(before), "after_sha256":digest(after),
                        "native_project_version_before":layer["version"], "method":"owned_file_fixture"})
                    current = project_layer(rpc.call("config/read", {"cwd":str(project),"includeLayers":True}), project)
                    if current["config"].get("hooks",{}).get("state") != states:
                        raise BindingError("persisted_project_states_not_read_back")
                    if current["config"].get("hide_agent_reasoning") is not False:
                        raise BindingError("existing_fixture_setting_changed")
                def observe(stage, revision, states):
                    rows = metadata(revision)
                    layer = project_layer(rpc.call("config/read", {"cwd":str(project), "includeLayers":True}), project)
                    if layer["config"].get("hooks",{}).get("state") != states:
                        raise BindingError("project_state_file_readback_changed")
                    if any(row["trustStatus"] != "untrusted" for row in rows):
                        raise BindingError("project_self_trust_boundary_changed")
                    report["project_observations"].append({"stage":stage,"owner_pid":rpc.process.pid,
                        "project_version":layer["version"],"stored_states":deepcopy(states),
                        "native_metadata":[{key:row[key] for key in ("key","currentHash","trustStatus","enabled")} for row in rows],
                        "native_trust_granted":False,"runtime_inputs_submitted":0})
                    return rows
                try:
                    start_server()
                    baseline = rpc.call("hooks/list", {"cwds":[str(project)]})
                    baseline_rows = [row for entry in baseline["data"] for row in entry["hooks"]]
                    if any(entry["errors"] for entry in baseline["data"]) or any(row["isManaged"] for row in baseline_rows):
                        raise BindingError("inherited_hook_scope_unverified")
                    baseline_keys.update(row["key"] for row in baseline_rows)
                    write_owned(hook_file,(json.dumps(definitions,indent=2)+"\n").encode())
                    rows = metadata()
                    if any(row["trustStatus"] != "untrusted" for row in rows):
                        raise BindingError("new_project_hook_not_untrusted")
                    for row in rows:
                        reviewed.setdefault(row["key"],set()).add(row["currentHash"])
                    guard = next(row for row in rows if row["command"]==command("guard"))
                    guard_key, guard_hash = guard["key"], guard["currentHash"]
                    rpc.guard_key, rpc.guard_hash = guard_key, guard_hash
                    states = {key:{"enabled":False} for key in baseline_keys}
                    states.update({row["key"]:{"trusted_hash":row["currentHash"]} for row in rows})
                    passed("new_project_definitions_require_review")
                    save_states(states,"reviewed_v1")
                    observe("persisted_v1","v1",states)
                    passed("project_state_roundtrips_but_does_not_grant_native_trust")
                    stop_server()
                    start_server()
                    reloaded=observe("after_restart","v1",states)
                    if {row["key"]:row["currentHash"] for row in reloaded}!={row["key"]:row["currentHash"] for row in rows}:
                        raise BindingError("stable_definition_hash_changed_after_restart")
                    passed("stored_hash_survives_restart_without_native_self_trust")
                    before = files[config_file]
                    external = before+b"\n# fixture user added after snapshot\n"
                    write_owned(config_file,external)
                    try:
                        publish(project,before,with_states(before,states))
                    except BindingError as error:
                        if str(error)!="fixture_config_changed_before_publish":raise
                    else:
                        raise BindingError("stale_file_snapshot_overwrote_user_change")
                    if config_file.read_bytes()!=external:raise BindingError("external_fixture_change_lost")
                    passed("observed_stale_file_snapshot_rejected_and_user_change_preserved",atomic_external_cas=False)
                    definitions["hooks"]["SessionStart"][1]=group("wmux","v2")
                    write_owned(hook_file,(json.dumps(definitions,indent=2)+"\n").encode())
                    changed = metadata("v2")
                    owned = next(row for row in changed if row["command"]==command("wmux","v2"))
                    if owned["trustStatus"]!="untrusted" or states[owned["key"]]["trusted_hash"]==owned["currentHash"]:
                        raise BindingError("stored_hash_drift_not_observed")
                    observe("changed_definition","v2",states)
                    passed("definition_hash_drift_detected_without_native_trust")
                    reviewed.setdefault(owned["key"],set()).add(owned["currentHash"])
                    states[owned["key"]]={"trusted_hash":owned["currentHash"]}
                    save_states(states,"reviewed_v2")
                    if b"# fixture user added after snapshot" not in config_file.read_bytes():
                        raise BindingError("publish_dropped_external_fixture_comment")
                    observe("reviewed_v2","v2",states)
                    passed("reviewed_file_update_preserves_existing_definition_and_user_setting")
                    stopped_snapshot=files[config_file]
                    disabled=deepcopy(states)
                    disabled[owned["key"]]["enabled"]=False
                    layer=project_layer(rpc.call("config/read",{"cwd":str(project),"includeLayers":True}),project)
                    rpc.validate_config("config/batchWrite",write_params(rpc,layer["version"],disabled))
                    after=with_states(stopped_snapshot,disabled)
                    request_path=root/"publish-request.json"
                    prepare(request_path,project,stopped_snapshot,after)
                    child=subprocess.Popen([sys.executable,"-B",str(Path(__file__).resolve()),"--publish-once",str(request_path),
                        "--crash-after-publish"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
                    report["publication_child"]={"pid":child.pid,"publish_attempts":1}
                    try:
                        child.wait(timeout=10)
                    except subprocess.TimeoutExpired:
                        child.terminate()
                        child.wait(timeout=3)
                        raise
                    report["publication_child"].update({"returncode":child.returncode,"stopped":process_stopped(child.pid),
                        "journal_present":request_path.with_suffix(".journal.json").exists(),
                        "ack_present":request_path.with_suffix(".ack.json").exists()})
                    if child.returncode!=17 or request_path.with_suffix(".ack.json").exists():
                        raise BindingError("publication_crash_not_observed")
                    outcome=reconcile(request_path)
                    if outcome!="committed" or config_file.read_bytes()!=after:
                        raise BindingError("publication_after_crash_not_committed")
                    files[config_file]=after
                    stop_server()
                    start_server()
                    observe("reconciled_after_crash","v2",disabled)
                    passed("published_before_ack_crash_reconciled_without_republish",outcome=outcome,publish_attempts=1)
                    write_owned(config_file,after+b"\n# fixture user changed during recovery\n")
                    preserved=config_file.read_bytes()
                    if reconcile(request_path)!="conflict_preserved" or config_file.read_bytes()!=preserved:
                        raise BindingError("recovery_overwrote_external_change")
                    passed("recovery_external_change_is_preserved_without_replay")
                    report.update(status="project_state_boundary_and_file_crash_reconciliation_verified",audit_completed=True)
                finally:
                    errors_list=[]
                    try:
                        report["hook_events"]=read_events(events_file)
                        report["hook_rejections"]=read_events(events_file.with_suffix(".rejected"))
                    except (BindingError,OSError,ValueError) as error:
                        errors_list.append({"stage":"events","error":type(error).__name__})
                    try:stop_server()
                    except (OSError,subprocess.SubprocessError) as error:
                        errors_list.append({"stage":"server","error":type(error).__name__})
                    report["cleanup_errors"]=errors_list
            report["local_provider_requests"]=barrier.request_routes
            if any(row not in ({"method":"GET","route":"/v1/models"},{"method":"GET","route":"/models"})
                   for row in barrier.request_routes):
                raise BindingError("unexpected_local_inference_or_unknown_http_request")
            report["local_inference_requests"]=0
            report["local_provider_stopped"]=not barrier.thread.is_alive()
    except (BindingError,OSError,ValueError,TypeError,KeyError,subprocess.SubprocessError) as error:
        report.update(status="unverified",reason=str(error) if isinstance(error,BindingError) else type(error).__name__)
    finally:
        if barrier is not None and hasattr(barrier,"request_routes"):
            report["local_provider_requests"]=barrier.request_routes
            report["local_provider_stopped"]=not barrier.thread.is_alive()
            report["local_inference_or_unknown_requests"]=sum(row not in (
                {"method":"GET","route":"/v1/models"},{"method":"GET","route":"/models"})
                for row in barrier.request_routes)
            if report["local_inference_or_unknown_requests"]:
                report.update(status="unverified",reason="unexpected_local_inference_or_unknown_http_request")
        # Only remove files still equal to this fixture's last known publication.
        clean=True
        for path,body in files.items():
            try:
                if path.is_symlink() or path.read_bytes()!=body:clean=False
                else:path.unlink()
            except OSError:clean=False
        if files:
            try:directory.rmdir()
            except OSError:clean=False
        report["owned_project_config_removed"]=clean and not directory.exists()
        report["temporary_directory_removed"]=root is None or not root.exists()
        report["global_settings_sha256_after"]=global_hashes()
        report["global_settings_preserved"]=report["global_settings_sha256_before"]==report["global_settings_sha256_after"]
        report["binary_preserved"]=file_digest(binary)==binary_hash
        report["shared_daemon_after"]=observe_shared_daemon(binary)
        report["shared_daemon_preserved"]=shared_before==report["shared_daemon_after"]
        report["cleanup_complete"]=(not report.get("cleanup_errors") and report["owned_project_config_removed"]
            and report["temporary_directory_removed"] and all(row.get("stopped") for row in report["servers"]))
        if not all(report[key] for key in ("cleanup_complete","binary_preserved","global_settings_preserved","shared_daemon_preserved")):
            report.update(status="unverified",reason=report.get("reason","preservation_or_cleanup_unverified"))
        with output.open("x") as stream:json.dump(report,stream,ensure_ascii=False,indent=2);stream.write("\n")
    print(json.dumps({key:report.get(key) for key in ("status","reason","cases","guarded_turn_requests",
        "local_inference_requests","cleanup_complete","shared_daemon_preserved")},ensure_ascii=False))
    return 0 if report.get("audit_completed") and report["status"]!="unverified" else 1


if __name__=="__main__":raise SystemExit(main())
