#!/usr/bin/env python3
"""Phase 0 Antigravity metadata only; never submits a prompt or logs credentials."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys


def metadata_environment(base=None):
    env = dict(os.environ if base is None else base)
    env["AGY_CLI_DISABLE_AUTO_UPDATE"] = "true"
    return env


def binary_digest(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def run_metadata_command(binary, verified_digest, arguments, timeout=15):
    arguments = tuple(arguments)
    safe = arguments in (("--version",), ("--help",), ("models",))
    safe = safe or (len(arguments) == 2 and arguments[0] == "help"
                    and re.fullmatch(r"[a-z][a-z0-9-]{0,40}", arguments[1]) is not None)
    if not safe:
        raise ValueError("metadata_command_not_allowed")
    if binary_digest(binary) != verified_digest:
        raise ValueError("metadata_artifact_changed")
    result = subprocess.run([str(binary), *arguments], capture_output=True, text=True, timeout=timeout,
                            stdin=subprocess.DEVNULL, env=metadata_environment())
    if binary_digest(binary) != verified_digest:
        raise ValueError("metadata_artifact_changed")
    return result


def verify_archive_binary(binary, archive, manifest):
    expected = manifest.get("sha512", "")
    if not re.fullmatch(r"[a-f0-9]{128}", expected):
        raise ValueError("invalid_manifest_sha512")
    if hashlib.sha512(archive.read_bytes()).hexdigest() != expected:
        raise ValueError("archive_sha512_mismatch")
    import tarfile
    with tarfile.open(archive, "r:gz") as bundle:
        member = bundle.getmember("antigravity")
        if not member.isfile():
            raise ValueError("archive_binary_not_regular")
        with bundle.extractfile(member) as stream:
            verified_digest = hashlib.sha256(stream.read()).hexdigest()
    if binary_digest(binary) != verified_digest:
        raise ValueError("binary_differs_from_verified_archive")
    return verified_digest


def observe_commands(binary, expected_version, verified_digest):
    report = {"binary_sha256_before_commands": verified_digest,
              "metadata_auto_update_optout": "process_only_true"}

    def run(arguments, timeout):
        return run_metadata_command(binary, verified_digest, arguments, timeout)

    try:
        version = run(["--version"], 15)
        if version.returncode or version.stdout.strip() != expected_version:
            raise ValueError("version_mismatch")
        report["version"] = version.stdout.strip()
        help_result = run(["--help"], 15)
        if help_result.returncode:
            raise ValueError("help_failed")
        help_text = help_result.stdout + help_result.stderr
        report["help_features"] = {flag: flag in help_text for flag in (
            "--conversation", "--input-format", "--output-format", "--json-schema",
            "--model", "--settings", "--hub")}
        models = run(["models"], 45)
        report["models_exit_code"] = models.returncode
        rows = models.stdout.strip().splitlines()
        ids = [row.split("\t", 1)[0] for row in rows
               if re.fullmatch(r"[a-z][a-z0-9.-]{1,100}\t[^\r\n]+", row)]
        if models.returncode == 0 and ids and len(ids) == len(rows) and len(set(ids)) == len(ids):
            report.update(status="metadata_verified", authentication="unknown",
                          catalog_access="verified_authentication_not_implied",
                          model_ids=ids, model_count=len(ids))
        else:
            report.update(status="models_unverified", authentication="unknown")
    except subprocess.TimeoutExpired:
        report.update(status="command_timeout", authentication="unknown")
    except (OSError, ValueError) as error:
        report.update(status=str(error) if isinstance(error, ValueError) else "command_failed", authentication="unknown")
    try:
        after = binary_digest(binary)
    except OSError:
        after = None
    changed = after != verified_digest
    report.update(binary_sha256_after_commands=after, artifact_changed_during_commands=changed,
                  binary_matches_archive=not changed)
    if changed:
        report.update(status="metadata_artifact_changed", authentication="unknown")
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True)
    parser.add_argument("--manifest", required=True)
    parser.add_argument("--archive", required=True)
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    binary = Path(args.binary).resolve(strict=True)
    archive = Path(args.archive).resolve(strict=True)
    manifest = json.loads(Path(args.manifest).read_text())
    try:
        verified_digest = verify_archive_binary(binary, archive, manifest)
    except ValueError as error:
        parser.error(str(error))
    report = {
        "schema_version": 1, "provider": "antigravity", "model_calls": 0,
        "automatic_delivery": "unverified", "archive_sha512": manifest["sha512"],
        "archive_verified": True, "binary_matches_archive_before_commands": True,
        "source_url": manifest["url"], "shell_install_run": False,
        "cli_authentication_only": True, "account_data_recorded": False,
    }
    report.update(observe_commands(binary, manifest["version"], verified_digest))
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if report["status"] == "metadata_verified" else 1


if __name__ == "__main__":
    sys.exit(main())
