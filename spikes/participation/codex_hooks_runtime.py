"""Native hook cases for a private server, with exact request-scoped hash trust."""
from copy import deepcopy
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import time

from binding import BindingError
from hook_settings import edit_hooks
from probe import process_stopped


def owned_metadata(response, source, commands):
    entries = response["data"]
    if len(entries) != 1 or entries[0]["errors"]:
        raise BindingError("hook_metadata_errors")
    rows = [row for row in entries[0]["hooks"] if row.get("sourcePath") == str(source)]
    if (len(rows) != len(commands) or len({row["key"] for row in rows}) != len(rows)
            or {row.get("command") for row in rows} != set(commands)
            or any(row.get("source") != "project" or row.get("isManaged") or row.get("handlerType") != "command"
                   or not re.fullmatch(r"sha256:[0-9a-f]{64}", row.get("currentHash", "")) for row in rows)):
        error = BindingError("owned_hook_metadata_mismatch")
        error.observation = {"expected_command_count":len(commands), "matching_source_rows":len(rows),
                             "observed_source_kinds":sorted({row.get("source", "unknown") for row in entries[0]["hooks"]})}
        raise error
    return rows


def runtime_probe(rpc, project, root, baseline, report, trust_config):
    directory = project/".codex"
    if directory.exists() or directory.is_symlink():
        raise BindingError("hook_fixture_project_config_already_exists")
    directory.mkdir(mode=0o700)
    files = {}
    hook_file, config_file, events_file = directory/"hooks.json", directory/"config.toml", root/"events.ndjson"
    def write(path, text):
        if path in files:
            if path.is_symlink() or path.read_text() != files[path]:
                raise BindingError("hook_fixture_config_changed_externally")
            path.write_text(text)
        else:
            descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(descriptor, "w") as stream:
                stream.write(text)
        files[path] = text
    def save(document):
        write(hook_file, json.dumps(document, indent=2)+"\n")
    def passed(name, **facts):
        report["cases"][name] = dict(passed=True, **facts)
        print("[codex-hooks] "+name, file=sys.stderr, flush=True)
    def events():
        return [json.loads(line) for line in events_file.read_text().splitlines()] if events_file.exists() else []
    def command(role, revision="v1"):
        return shlex.join([sys.executable, "-B", str(Path(__file__).with_name("codex_fixture_hook.py").resolve()),
                           "--project", str(project), "--owner", str(rpc.process.pid), "--started", started,
                           "--output", str(events_file), "--role", role, "--revision", revision])
    def group(role, revision="v1"):
        return {"hooks":[{"type":"command", "command":command(role, revision), "timeout":10}]}
    def metadata(commands, sid=None):
        commands = list(commands)+[command("guard")]
        response = rpc.call("hooks/list", {"threadId":sid} if sid else {"cwds":[str(project)]})
        if sid:
            all_rows = [row for entry in response["data"] for row in entry["hooks"]]
            if any(row["enabled"] for row in all_rows if row["key"] in {entry["key"] for entry in baseline}):
                raise BindingError("inherited_hook_not_disabled_in_private_thread")
        return owned_metadata(response, hook_file, commands)
    def start(rows, trusted, expected, disable_owned=False):
        guard = next(row for row in rows if row["command"] == command("guard"))
        trusted = dict(trusted, **{guard["key"]:guard["currentHash"]})
        config = deepcopy(disabled_global)
        config["hooks"]["state"].update(trust_config(rows, trusted)["hooks"]["state"])
        if disable_owned:
            for row in rows:
                if row["command"] == command("wmux", "v2"):
                    config["hooks"]["state"].setdefault(row["key"], {})["enabled"] = False
        offset = len(events())
        result = rpc.call("thread/start", {"cwd":str(project), "ephemeral":True, "config":config})
        sid = result["thread"]["id"]
        current = metadata([row["command"] for row in rows if row["command"] != command("guard")], sid)
        observation = {"native_id":sid,
            "metadata":[{key:row[key] for key in ("key","currentHash","trustStatus","enabled")} for row in current]}
        report.setdefault("thread_observations", []).append(observation)
        current_guard = next(row for row in current if row["command"] == command("guard"))
        if current_guard["trustStatus"] != "trusted" or not current_guard["enabled"] or current_guard["currentHash"] != guard["currentHash"]:
            raise BindingError("prompt_guard_not_verified")
        rpc.guarded_threads.add(sid)
        rpc.call("turn/start", {"threadId":sid, "input":[{"type":"text", "text":"WMUX_OWNED_HOOK_GATE"}]})
        deadline = time.monotonic()+10
        while time.monotonic() < deadline:
            actual = [event for event in events()[offset:] if event["native_id"] == sid]
            metadata([row["command"] for row in rows if row["command"] != command("guard")], sid)
            guard_runs = [run for run in rpc.hook_completions if run["thread_id"] == sid and run["event"] == "userPromptSubmit"]
            if guard_runs and any(run["status"] != "blocked" for run in guard_runs):
                raise BindingError("native_prompt_guard_did_not_block")
            if {event["role"] for event in actual} == set(expected)|{"guard"} and len(guard_runs) == 1:
                break
            time.sleep(.05)
        else:
            raise BindingError("owned_hook_runtime_events_missing")
        time.sleep(.3)
        actual = [event for event in events()[offset:] if event["native_id"] == sid]
        if sorted(event["role"] for event in actual) != sorted(list(expected)+["guard"]):
            raise BindingError("owned_hook_runtime_events_unexpected")
        observation["roles_observed"] = sorted(event["role"] for event in actual)
        return sid, current
    def reviewed(rows, commands):
        return {row["key"]:row["currentHash"] for row in rows if row["command"] in commands}
    try:
        started = subprocess.check_output(["ps", "-p", str(rpc.process.pid), "-o", "lstart="], text=True, timeout=3).strip()
        report["owned_server_started"] = started
        if not started or any(row["isManaged"] for row in baseline):
            raise BindingError("private_hook_server_scope_unverified")
        disabled_global = trust_config(baseline, {}, enabled=False)
        write(config_file, "[features]\nhooks = true\n")
        original = {"description":"owned pre-existing fixture hook", "hooks":{"SessionStart":[group("existing")], "UserPromptSubmit":[group("guard")]}}
        save(original)
        rows = metadata([command("existing")])
        if any(row["trustStatus"] != "untrusted" for row in rows):
            raise BindingError("new_hook_not_pending_review")
        sid, current = start(rows, {}, [])
        if any(row["trustStatus"] != "untrusted" for row in current if row["command"] != command("guard")):
            raise BindingError("unreviewed_hook_marked_trusted")
        passed("untrusted_project_hook_skipped", native_id=sid)
        trusted_existing = reviewed(rows, [command("existing")])
        sid, current = start(rows, trusted_existing, ["existing"])
        if any(row["trustStatus"] != "trusted" for row in current):
            raise BindingError("request_hash_trust_not_applied")
        passed("exact_reviewed_hash_runs_in_owned_server_chain", native_id=sid)
        owned = {"SessionStart":group("wmux")}
        installed = edit_hooks(original, owned)
        if edit_hooks(installed, owned, expect_installed=True) != installed:
            raise BindingError("hook_setup_not_idempotent")
        save(installed)
        rows = metadata([command("existing"),command("wmux")])
        sid, current = start(rows, trusted_existing, ["existing"])
        if next(row for row in current if row["command"] == command("wmux"))["trustStatus"] != "untrusted":
            raise BindingError("new_owned_hook_not_pending_review")
        passed("live_setup_preserves_existing_and_waits_for_review", native_id=sid)
        old_trusted = reviewed(rows, [command("existing"),command("wmux")])
        sid, current = start(rows, old_trusted, ["existing","wmux"])
        passed("reviewed_setup_runs_after_runtime_reload", native_id=sid)
        passed("repeat_setup_has_no_duplicate", owned_groups=installed["hooks"]["SessionStart"].count(owned["SessionStart"]))
        changed_owned = {"SessionStart":group("wmux", "v2")}
        changed = deepcopy(installed)
        changed["hooks"]["SessionStart"][1] = changed_owned["SessionStart"]
        try:
            edit_hooks(changed, owned, remove=True, expect_installed=True)
        except BindingError:
            pass
        else:
            raise BindingError("modified_owned_definition_removal_accepted")
        save(changed)
        rows = metadata([command("existing"),command("wmux", "v2")])
        sid, current = start(rows, old_trusted, ["existing"])
        if next(row for row in current if row["command"] == command("wmux", "v2"))["trustStatus"] != "modified":
            raise BindingError("changed_hook_not_requiring_review")
        passed("changed_definition_old_hash_blocked_and_conflict_preserved", native_id=sid)
        sid, current = start(rows, reviewed(rows, [command("existing"),command("wmux", "v2")]), ["existing","wmux"])
        passed("modified_definition_requires_new_review", native_id=sid)
        changed["description"] = "fixture user setting changed while installed"
        changed["hooks"]["SessionStart"].append(group("existing-late"))
        removed = edit_hooks(changed, changed_owned, remove=True, expect_installed=True)
        if removed["description"] != changed["description"] or removed["hooks"]["SessionStart"] != [group("existing"),group("existing-late")]:
            raise BindingError("hook_removal_changed_user_entries")
        save(removed)
        rows = metadata([command("existing"),command("existing-late")])
        sid, current = start(rows, reviewed(rows, [command("existing"),command("existing-late")]), ["existing","existing-late"])
        passed("live_remove_preserves_late_user_hook_and_setting", native_id=sid)
        save(edit_hooks(removed, changed_owned))
        rows = metadata([command("existing"),command("existing-late"),command("wmux", "v2")])
        trusted_user = reviewed(rows, [command("existing"),command("existing-late")])
        sid, current = start(rows, trusted_user, ["existing","existing-late"])
        passed("reapply_new_key_waits_for_review", native_id=sid)
        all_trusted = reviewed(rows, [command("existing"),command("existing-late"),command("wmux", "v2")])
        sid, current = start(rows, all_trusted, ["existing","existing-late","wmux"])
        passed("reapply_reviewed_hash_runs_with_user_hooks", native_id=sid)
        sid, current = start(rows, all_trusted, ["existing","existing-late"], disable_owned=True)
        if next(row for row in current if row["command"] == command("wmux", "v2"))["enabled"]:
            raise BindingError("request_hook_disable_not_applied")
        passed("request_scoped_disable_preserves_user_hooks", native_id=sid)
        report["case_count"] = len(report["cases"])
        report["status"] = "codex_request_scoped_hook_trust_and_runtime_verified"
    finally:
        try:
            report["hook_events"] = events()
            rejected = events_file.with_suffix(".rejected")
            report["hook_rejections"] = [json.loads(line) for line in rejected.read_text().splitlines()] if rejected.exists() else []
            report["event_log_intact"] = True
        except (OSError, ValueError, TypeError):
            report["event_log_intact"] = False
            report["status"] = "unverified"
        try:
            rpc.close()
            report["owned_server_stopped"] = process_stopped(rpc.process.pid)
        except (OSError, subprocess.SubprocessError):
            report["owned_server_stopped"] = False
            report["status"] = "unverified"
        clean = True
        for path, text in files.items():
            try:
                if path.is_file() and not path.is_symlink() and path.read_text() == text:
                    path.unlink()
                else:
                    clean = False
            except OSError:
                clean = False
        try:
            directory.rmdir()
        except OSError:
            clean = False
        report["owned_project_config_removed"] = clean
