#!/usr/bin/env python3
"""Phase 0 login-state fixtures; never login/logout or read credential files."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile


def claude_state(exit_code, output):
    try:
        data = json.loads(output)
    except ValueError:
        return "unknown"
    if not isinstance(data, dict):
        return "unknown"
    if exit_code == 0 and data.get("loggedIn") is True:
        return "ready"
    if exit_code == 1 and data.get("loggedIn") is False:
        return "logged_out"
    return "unknown"


def codex_state(exit_code, output):
    if exit_code == 0 and re.search(r"(?mi)^Logged in using (?:ChatGPT|an API key)\b", output):
        return "ready"
    if exit_code == 1 and re.search(r"(?mi)^Not logged in\s*$", output):
        return "logged_out"
    return "unknown"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    report = {"schema_version": 1, "model_calls": 0, "credential_files_read_directly": False,
              "login_or_logout_performed": False, "scope": "current CLI invocation; run in a host environment that can access native credential stores", "providers": {}}

    def run(argv, env=None):
        return subprocess.run(argv, env=env, stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=15)

    try:
        current = run(["claude", "auth", "status", "--json"])
        provider = {"current_exit_code": current.returncode, "current_state": claude_state(current.returncode, current.stdout)}
        isolated_env = {key: value for key, value in os.environ.items()
                        if not key.startswith("ANTHROPIC_") and key not in ("CLAUDE_CODE_OAUTH_TOKEN", "CLAUDECODE")}
        with tempfile.TemporaryDirectory(prefix="wmux-claude-auth-", dir="/tmp") as directory:
            isolated_env["CLAUDE_CONFIG_DIR"] = directory
            isolated = run(["claude", "auth", "status", "--json"], env=isolated_env)
            provider.update(isolated_exit_code=isolated.returncode, isolated_state=claude_state(isolated.returncode, isolated.stdout),
                            isolation="fresh CLAUDE_CONFIG_DIR; credential environment variables absent")
        report["providers"]["claude"] = provider
        current = run(["codex", "login", "status"])
        provider = {"current_exit_code": current.returncode,
                    "current_state": codex_state(current.returncode, current.stdout + "\n" + current.stderr)}
        isolated_env = {key: value for key, value in os.environ.items()
                        if key not in ("OPENAI_API_KEY", "CODEX_API_KEY", "CODEX_ACCESS_TOKEN")}
        isolated = run(["codex", "-c", 'cli_auth_credentials_store="ephemeral"', "login", "status"], env=isolated_env)
        provider.update(isolated_exit_code=isolated.returncode,
                        isolated_state=codex_state(isolated.returncode, isolated.stdout + "\n" + isolated.stderr),
                        isolation="per-process ephemeral credential store; CODEX_HOME unchanged")
        report["providers"]["codex"] = provider
        report["status"] = "auth_states_verified" if all(value["current_state"] == "ready" and value["isolated_state"] == "logged_out"
                                                             for value in report["providers"].values()) else "auth_states_partial"
    except (OSError, subprocess.SubprocessError):
        report["status"] = "auth_check_unavailable"
    Path(args.output).write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report, indent=2))
    return 0 if report["status"] == "auth_states_verified" else 1


if __name__ == "__main__":
    raise SystemExit(main())
