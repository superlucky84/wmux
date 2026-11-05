#!/usr/bin/env python3
"""Phase 0: inspect only a newly started Antigravity process and its own RPC port."""
import argparse
import json
import os
from pathlib import Path
import re
import signal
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
    args = parser.parse_args()
    binary = Path(args.binary).resolve(strict=True)
    project = Path(args.project).resolve(strict=True)
    profile = "wmux-phase0-" + uuid.uuid4().hex[:12]
    csrf = str(uuid.uuid4())  # This fixture's local RPC token, never a login credential.
    log_path = Path.home() / ".gemini" / profile / "cli.log"
    report = {"schema_version": 1, "provider": "antigravity", "model_calls": 0,
              "fixture_only": True, "automatic_delivery": "unverified",
              "status": "fixture_rpc_unverified", "local_rpc_token_recorded": False}
    with tempfile.TemporaryFile() as output:
        process = subprocess.Popen(
            [str(binary), "--hub", "--csrf_token", csrf, "--app_data_dir", profile],
            cwd=str(project), stdin=subprocess.PIPE, stdout=output, stderr=output, start_new_session=True)
        report["fixture_pid"] = process.pid
        try:
            deadline = time.monotonic() + 20
            while process.poll() is None and time.monotonic() < deadline:
                try:
                    logs = log_path.read_text(errors="replace")
                except OSError:
                    time.sleep(.1)
                    continue
                match = re.search(r"listening on random port at (\d+) for HTTP(?:\s|$)", logs)
                if not match:
                    time.sleep(.1)
                    continue
                port = int(match[1])
                # A log alone must not let the probe connect to an unrelated server.
                ports = subprocess.run(["lsof", "-a", "-p", str(process.pid), "-iTCP", "-sTCP:LISTEN", "-n", "-P", "-Fn"],
                                       capture_output=True, text=True, timeout=5)
                listeners = [line for line in ports.stdout.splitlines() if line.startswith("n")]
                if not any(re.search(r":%d$" % port, line) for line in listeners):
                    time.sleep(.1)
                    continue
                report["port_owned_by_fixture_pid"] = True
                request = urllib.request.Request(
                    "http://127.0.0.1:%d/exa.language_server_pb.LanguageServerService/GetAllCascadeTrajectories" % port,
                    data=b"{}", headers={"Content-Type": "application/json", "x-codeium-csrf-token": csrf})
                try:
                    with urllib.request.urlopen(request, timeout=3) as response:
                        raw = response.read((1 << 20) + 1)
                    if len(raw) > 1 << 20:
                        report["status"] = "rpc_response_too_large"
                        break
                    result = json.loads(raw)
                except urllib.error.HTTPError as error:
                    report.update(status="rpc_http_error", http_status=error.code)
                    break  # No protocol fallback or anonymous retry.
                except (OSError, ValueError):
                    time.sleep(.1)
                    continue
                if not isinstance(result, dict):
                    report["status"] = "rpc_response_unknown"
                    break
                # Do not retain IDs, titles, or content from a registry response.
                report["response_keys"] = [key for key in result if re.fullmatch(r"[A-Za-z_]{1,80}", key)]
                report["status"] = "fixture_rpc_available" if "code" not in result else "rpc_error"
                report["response_empty"] = result == {}
                break
        finally:
            try:
                os.killpg(process.pid, signal.SIGTERM)
            except ProcessLookupError:
                pass
            try:
                process.wait(timeout=3)
            except subprocess.TimeoutExpired:
                os.killpg(process.pid, signal.SIGKILL)
                process.wait()
            if process.stdin:
                process.stdin.close()
            report["fixture_stopped"] = process.poll() is not None
    Path(args.output).write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report, indent=2))
    return 0 if report["status"] == "fixture_rpc_available" else 1


if __name__ == "__main__":
    raise SystemExit(main())
