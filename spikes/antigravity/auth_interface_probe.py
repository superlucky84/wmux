#!/usr/bin/env python3
"""Audit only advertised public auth help; never execute auth/login or a prompt."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess

from metadata import binary_digest, run_metadata_command, verify_archive_binary


def advertised_commands(text):
    lines = text.splitlines()
    headers = [index for index, line in enumerate(lines) if line.strip() == "Available subcommands:"]
    if len(headers) != 1:
        raise ValueError("help_command_layout_unverified")
    commands = []
    for line in lines[headers[0] + 1:]:
        if not line.strip():
            continue
        match = re.fullmatch(r"\s{2,}([a-z][a-z0-9-]{0,40})\s{2,}\S.*", line)
        if match is None:
            if line[:1].isspace():
                raise ValueError("help_command_layout_unverified")
            break
        commands.append(match.group(1))
    if not commands or len(commands) != len(set(commands)):
        raise ValueError("help_command_list_ambiguous")
    return sorted(commands)


def audit_auth_interface(binary, expected_version, verified_digest):
    report = {"schema_version": 1, "provider": "antigravity", "status": "unverified",
              "model_calls": 0, "provider_submissions": 0, "authentication": "unknown",
              "automatic_delivery": "unverified", "auth_state_query_count": 0,
              "scope": "advertised public help only; hidden or unpublished interfaces not audited",
              "metadata_auto_update_optout": "process_only_true", "credential_files_read_directly": False,
              "account_data_recorded": False, "login_or_logout_requested": False,
              "shell_configuration_changed": False, "browser_launch_requested": False,
              "binary_sha256_before_commands": verified_digest, "auth_help_topics": []}
    try:
        version = run_metadata_command(binary, verified_digest, ["--version"])
        if version.returncode or version.stdout.strip() != expected_version:
            raise ValueError("version_mismatch")
        report["version"] = version.stdout.strip()
        public = run_metadata_command(binary, verified_digest, ["--help"])
        if public.returncode:
            raise ValueError("help_failed")
        help_text = public.stdout + public.stderr
        commands = advertised_commands(help_text)
        report.update(public_help_sha256=hashlib.sha256(help_text.encode()).hexdigest(), advertised_commands=commands)
        roots = sorted(set(commands) & {"auth", "login", "account", "whoami", "status"})
        for root in roots:
            result = run_metadata_command(binary, verified_digest, ["help", root])
            detail = result.stdout + result.stderr
            if result.returncode:
                raise ValueError("auth_topic_help_unverified")
            topic = {"root": root, "help_exit_code": result.returncode,
                     "help_sha256": hashlib.sha256(detail.encode()).hexdigest(),
                     "state_query_executed": False}
            try:
                children = advertised_commands(detail)
            except ValueError:
                if root not in ("whoami", "status"):
                    raise ValueError("auth_topic_help_layout_unverified")
                children = []
            topic.update(advertised_children=children, status_candidate="status" in children or root in ("whoami", "status"))
            report["auth_help_topics"].append(topic)
        report.update(status="auth_interface_audited", auth_status_interface_advertised=any(
            topic["status_candidate"] for topic in report["auth_help_topics"]))
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        report["reason"] = str(error) if isinstance(error, ValueError) else type(error).__name__
    try:
        after = binary_digest(binary)
    except OSError:
        after = None
    report.update(binary_sha256_after_commands=after, binary_matches_archive=after == verified_digest,
                  artifact_changed_during_commands=after != verified_digest)
    if after != verified_digest:
        report.update(status="metadata_artifact_changed", authentication="unknown")
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True)
    parser.add_argument("--manifest", required=True)
    parser.add_argument("--archive", required=True)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    binary, archive = Path(args.binary).resolve(strict=True), Path(args.archive).resolve(strict=True)
    manifest = json.loads(Path(args.manifest).read_text())
    try:
        digest = verify_archive_binary(binary, archive, manifest)
    except ValueError as error:
        parser.error(str(error))
    report = audit_auth_interface(binary, manifest["version"], digest)
    report.update(archive_verified=True, archive_sha512=manifest["sha512"], source_url=manifest["url"])
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if report["status"] == "auth_interface_audited" else 1


if __name__ == "__main__":
    raise SystemExit(main())
