#!/usr/bin/env python3
"""Owned hook trust/config probe with a denied local provider and prompt gate."""
import argparse
from contextlib import ExitStack
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import select
import shutil
import subprocess
import tempfile
import threading
import time

from binding import BindingError, canonical_uuid
from codex_session_command import endpoint_owner
from probe import file_digest, private_json, process_stopped


def observe_shared_daemon(binary):
    """Monitor the shared daemon; our private server need not match its version."""
    result = subprocess.run([str(binary), "app-server", "daemon", "version"], capture_output=True, text=True, timeout=10)
    data = json.loads(result.stdout)
    version = {key:data.get(key) for key in ("status","socketPath","cliVersion","appServerVersion")}
    if (result.returncode or version["status"] != "running" or not isinstance(version["socketPath"], str)
            or not Path(version["socketPath"]).is_absolute()
            or any(not isinstance(version[key], str) or not version[key] for key in ("cliVersion","appServerVersion"))):
        raise BindingError("shared_daemon_monitor_unavailable")
    return version, endpoint_owner(version["socketPath"])


class DenyProvider:
    """No auth, no inference: count requests, discard contents, always reject."""
    def __enter__(self):
        self.requests = 0
        self.request_routes = []
        owner = self
        class Handler(BaseHTTPRequestHandler):
            def deny(self):
                owner.requests += 1
                route = self.path.split("?", 1)[0]
                owner.request_routes.append({"method":self.command, "route":route if route in
                    ("/models", "/v1/models", "/responses", "/v1/responses") else "other"})
                self.send_response(503)
                self.send_header("Content-Length", "0")
                self.end_headers()
            do_GET = do_POST = do_PUT = deny
            def log_message(self, *args):
                pass
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.server.daemon_threads = True
        self.url = "http://127.0.0.1:"+str(self.server.server_port)+"/v1"
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        return self

    def __exit__(self, *args):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=2)


class OwnedRPC:
    """Private stdio child: scoped metadata, fixed local shell, guarded fixture input."""
    def __init__(self, binary, env, errors, barrier=None):
        command = [str(binary)]
        self.guarded_threads, self.barrier = set(), barrier
        if barrier is not None:
            command += ["-c", 'model_provider="wmux_phase0_no_model"', "-c", 'model="wmux-fixture-no-model"',
                        "-c", 'model_providers.wmux_phase0_no_model={name="wmux denied fixture", base_url='+json.dumps(barrier.url)+
                        ', wire_api="responses", requires_openai_auth=false, request_max_retries=0, stream_max_retries=0, supports_websockets=false}']
        command += ["app-server", "--stdio"]
        self.process = subprocess.Popen(command, stdin=subprocess.PIPE,
                                        stdout=subprocess.PIPE, stderr=errors, env=env)
        self.buffer, self.sequence, self.threads, self.methods = b"", 0, set(), []
        self.notification_counts = {}
        self.hook_completions = []

    def call(self, method, params):
        if method not in ("initialize", "hooks/list", "thread/start", "thread/resume", "thread/shellCommand", "turn/start"):
            raise BindingError("hook_probe_rpc_forbidden")
        if method in ("thread/resume", "thread/shellCommand", "turn/start") or (method == "hooks/list" and params.get("threadId")):
            if params.get("threadId") not in self.threads:
                raise BindingError("hook_probe_thread_out_of_scope")
        if method == "thread/shellCommand" and (params.get("command") != "/usr/bin/true" or params.get("timeoutMs") != 1000):
            raise BindingError("hook_probe_shell_command_forbidden")
        if method == "turn/start" and (getattr(self, "barrier", None) is None
                or params.get("threadId") not in self.guarded_threads
                or params.get("input") != [{"type":"text", "text":"WMUX_OWNED_HOOK_GATE"}]):
            raise BindingError("hook_probe_turn_forbidden")
        return self._request(method, params)

    def _request(self, method, params):
        """Transport only; callers must enforce their own method/target scope."""
        self.sequence += 1
        identifier = self.sequence
        self.process.stdin.write((json.dumps({"id": identifier, "method": method, "params": params})+"\n").encode())
        self.process.stdin.flush()
        self.methods.append(method)
        deadline = time.monotonic()+15
        while time.monotonic() < deadline:
            if b"\n" not in self.buffer:
                if not select.select([self.process.stdout], [], [], max(0, deadline-time.monotonic()))[0]:
                    break
                part = os.read(self.process.stdout.fileno(), 65536)
                if not part:
                    raise BindingError("hook_probe_rpc_eof")
                self.buffer += part
                if len(self.buffer) > 8*1024*1024:
                    raise BindingError("hook_probe_rpc_frame_too_large")
                continue
            line, self.buffer = self.buffer.split(b"\n", 1)
            reply = json.loads(line)
            if "method" in reply:
                self.notification_counts[reply["method"]] = self.notification_counts.get(reply["method"], 0)+1
                params = reply.get("params", {})
                if reply["method"] == "hook/completed" and params.get("threadId") in self.threads:
                    run = params.get("run", {})
                    self.hook_completions.append({"thread_id":params["threadId"], "event":run.get("eventName"),
                                                  "status":run.get("status"), "source":run.get("source")})
                if "id" in reply:
                    # This server is our own child; no approval is granted.
                    self.process.stdin.write((json.dumps({"id": reply["id"], "error": {
                        "code": -32601, "message": "owned metadata probe declines server requests"}})+"\n").encode())
                    self.process.stdin.flush()
                continue
            if reply.get("id") != identifier:
                raise BindingError("hook_probe_rpc_reply_mismatch")
            if "error" in reply:
                error = BindingError("hook_probe_rpc_error_"+str(reply["error"].get("code")))
                error.rpc_error = reply["error"]
                raise error
            result = reply["result"]
            if method == "thread/start":
                sid = result["thread"]["id"]
                if not canonical_uuid(sid):
                    raise BindingError("hook_probe_native_id_invalid")
                self.threads.add(sid)
                if self.barrier is not None:
                    if result.get("modelProvider") != "wmux_phase0_no_model" or result.get("model") != "wmux-fixture-no-model":
                        raise BindingError("private_provider_not_pinned")
            return result
        raise BindingError("hook_probe_rpc_timeout")

    def close(self):
        if not self.process.stdin.closed:
            try:
                self.process.stdin.close()
            except OSError:
                pass
        try:
            self.process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            self.process.terminate()
            try:
                self.process.wait(timeout=3)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait(timeout=3)
        self.process.stdout.close()


def trust_config(metadata, trusted, enabled=None):
    """Trust only an inspected key/hash in this request's config layer."""
    states = {}
    for row in metadata:
        state = {}
        if row["key"] in trusted:
            state["trusted_hash"] = trusted[row["key"]]
        if enabled is not None:
            state["enabled"] = bool(enabled)
        if state:
            states[row["key"]] = state
    return {"hooks":{"state":states}}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--metadata-only", action="store_true")
    args = parser.parse_args()
    project = Path(args.project).resolve(strict=True)
    report = {"schema_version": 1, "status": "unverified", "fixture_only": True, "provider": "codex",
              "scope": "private app-server hook metadata/runtime, not CLI trust UI or production installer",
              "provider_submissions": 0, "local_shell_commands_submitted": 0, "http_model_request_count": "not_measured",
              "global_settings_changed": False, "hook_trust_bypassed": False, "cases": {}}
    binary = Path(shutil.which("codex")).resolve(strict=True)
    report["binary_sha256_before"] = file_digest(binary)
    version, owner = observe_shared_daemon(binary)
    report["shared_daemon_version_before"] = version
    report["shared_daemon_executor_before"] = owner
    report["private_cli_version"] = subprocess.check_output([str(binary), "--version"], text=True, timeout=10).strip()
    global_paths = (Path.home()/".codex/config.toml", Path.home()/".codex/hooks.json")
    before_globals = {str(path): file_digest(path) if path.exists() else None for path in global_paths}
    report["global_setting_sha256_before"] = before_globals
    env = {key:value for key,value in os.environ.items() if key not in ("TMUX", "TMUX_PANE", "CODEX_THREAD_ID", "CODEX_TURN_ID")}
    rpc, root, barrier = None, None, None
    try:
        with tempfile.TemporaryDirectory(prefix="wmux-codex-hooks-", dir="/tmp") as directory:
            root = Path(directory).resolve()
            with ExitStack() as stack:
                errors = stack.enter_context((root/"stderr.log").open("wb"))
                if not args.metadata_only:
                    barrier = stack.enter_context(DenyProvider())
                rpc = OwnedRPC(binary, env, errors, barrier)
                report["owned_server_pid"] = rpc.process.pid
                try:
                    rpc.call("initialize", {"clientInfo": {"name":"wmux_phase0_owned_hook_probe", "version":"0.0.0"},
                                            "capabilities":{"experimentalApi": True}})
                    baseline = rpc.call("hooks/list", {"cwds":[str(project)]})
                    rows = [row for entry in baseline["data"] for row in entry["hooks"]]
                    report["baseline_hook_metadata"] = [{key:row.get(key) for key in
                        ("key","currentHash","trustStatus","enabled","eventName","source","isManaged")} for row in rows]
                    report["baseline_errors"] = sum(len(entry["errors"]) for entry in baseline["data"])
                    if args.metadata_only:
                        report["status"] = "hook_metadata_observed"
                    else:
                        from codex_hooks_runtime import runtime_probe
                        runtime_probe(rpc, project, root, rows, report, trust_config)
                finally:
                    report["rpc_methods"] = rpc.methods
                    report["local_shell_commands_submitted"] = rpc.methods.count("thread/shellCommand")
                    report["guarded_turn_requests"] = rpc.methods.count("turn/start")
                    report["owned_thread_ids"] = sorted(rpc.threads)
                    report["notification_counts"] = rpc.notification_counts
                    report["hook_completions"] = rpc.hook_completions
                    rpc.close()
                    report["owned_server_stopped"] = process_stopped(rpc.process.pid)
                if barrier is not None:
                    report["local_provider_http_requests"] = barrier.requests
    except (BindingError, OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, BindingError) else type(error).__name__
        if getattr(error, "observation", None) is not None:
            report["observation"] = error.observation
    report["temporary_directory_removed"] = root is not None and not root.exists()
    if barrier is not None:
        report["local_provider_http_requests"] = barrier.requests
        report["local_provider_request_routes"] = barrier.request_routes
        report["local_provider_stopped"] = not barrier.thread.is_alive()
        report["local_provider_inference_requests"] = sum(row["method"] != "GET" or row["route"] not in ("/models", "/v1/models")
                                                           for row in barrier.request_routes)
        if report["local_provider_inference_requests"] or not report["local_provider_stopped"]:
            report["status"] = "unverified"
    report["global_settings_preserved"] = before_globals == {str(path):file_digest(path) if path.exists() else None for path in global_paths}
    report["binary_unchanged"] = report["binary_sha256_before"] == file_digest(binary)
    after_version, after_owner = observe_shared_daemon(binary)
    report["shared_daemon_version_after"] = after_version
    report["shared_daemon_preserved"] = version == after_version and owner == after_owner
    report["source_sha256"] = {name:file_digest(Path(__file__).with_name(name)) for name in
                               ("codex_hooks_probe.py", "codex_hooks_runtime.py", "codex_fixture_hook.py", "hook_settings.py", "session_command.py",
                                "codex_session_command.py", "codex_session_flow_probe.py", "probe.py")}
    report["case_count"] = len(report["cases"])
    if not all(report.get(key) for key in ("owned_server_stopped", "temporary_directory_removed", "global_settings_preserved",
                                          "binary_unchanged", "shared_daemon_preserved")):
        report["status"] = "unverified"
    if not args.metadata_only and not report.get("owned_project_config_removed"):
        report["status"] = "unverified"
    private_json(Path(args.output), report)
    print(json.dumps({key:report.get(key) for key in ("status","reason","owned_server_stopped","global_settings_preserved")}))
    return 0 if report["status"] in ("hook_metadata_observed", "codex_request_scoped_hook_trust_and_runtime_verified") else 1


if __name__ == "__main__":
    raise SystemExit(main())
