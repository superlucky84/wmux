import subprocess
import hashlib
import io
import tarfile
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from metadata import binary_digest, metadata_environment, observe_commands, run_metadata_command, verify_archive_binary


class MetadataArtifactTests(unittest.TestCase):
    def test_update_optout_is_only_in_child_environment_and_unknown_commands_never_start(self):
        source = {"AGY_CLI_DISABLE_AUTO_UPDATE": "false", "OWNED_MARKER": "fixture"}
        child = metadata_environment(source)
        self.assertEqual("true", child["AGY_CLI_DISABLE_AUTO_UPDATE"])
        self.assertEqual("false", source["AGY_CLI_DISABLE_AUTO_UPDATE"])
        self.assertEqual("fixture", child["OWNED_MARKER"])
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory) / "agy"
            binary.write_bytes(b"fixture")
            digest = binary_digest(binary)
            with patch("metadata.subprocess.run", return_value=subprocess.CompletedProcess([], 0, "help", "")) as invoke:
                run_metadata_command(binary, digest, ["--help"])
                self.assertEqual("true", invoke.call_args.kwargs["env"]["AGY_CLI_DISABLE_AUTO_UPDATE"])
                self.assertEqual(subprocess.DEVNULL, invoke.call_args.kwargs["stdin"])
            for argv in (["auth", "status"], ["login"], ["--print", "fixture"], ["update"], ["install"], ["help", "--token"]):
                with patch("metadata.subprocess.run") as invoke:
                    with self.assertRaisesRegex(ValueError, "metadata_command_not_allowed"):
                        run_metadata_command(binary, digest, argv)
                    invoke.assert_not_called()

    def test_archive_and_executable_must_both_match_without_extracting_files(self):
        with tempfile.TemporaryDirectory() as directory:
            binary, archive = Path(directory) / "agy", Path(directory) / "archive.tar.gz"
            body = b"owned archive executable"
            binary.write_bytes(body)
            with tarfile.open(archive, "w:gz") as bundle:
                member = tarfile.TarInfo("antigravity")
                member.size = len(body)
                bundle.addfile(member, io.BytesIO(body))
            manifest = {"sha512": hashlib.sha512(archive.read_bytes()).hexdigest()}
            self.assertEqual(binary_digest(binary), verify_archive_binary(binary, archive, manifest))
            binary.write_bytes(b"replacement")
            with self.assertRaisesRegex(ValueError, "binary_differs_from_verified_archive"):
                verify_archive_binary(binary, archive, manifest)
            with self.assertRaisesRegex(ValueError, "archive_sha512_mismatch"):
                verify_archive_binary(binary, archive, {"sha512": "a" * 128})

    def test_successful_commands_do_not_verify_a_replaced_executable(self):
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory) / "agy"
            binary.write_bytes(b"verified-original")
            before = binary_digest(binary)
            def replace(arguments, **unused):
                binary.write_bytes(b"replacement")
                return subprocess.CompletedProcess(arguments, 0, "1.5.0\n", "")
            with patch("metadata.subprocess.run", side_effect=replace) as invoke:
                result = observe_commands(binary, "1.5.0", before)
            self.assertEqual("metadata_artifact_changed", result["status"])
            self.assertEqual("unknown", result["authentication"])
            self.assertFalse(result["binary_matches_archive"])
            self.assertTrue(result["artifact_changed_during_commands"])
            self.assertEqual(1, invoke.call_count)

    def test_catalog_on_unchanged_binary_does_not_imply_login(self):
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory) / "agy"
            binary.write_bytes(b"verified-original")
            results = [subprocess.CompletedProcess([], 0, "1.5.0\n", ""),
                       subprocess.CompletedProcess([], 0, "--model --conversation", ""),
                       subprocess.CompletedProcess([], 0, "fixture-model\tSynthetic model\n", "")]
            with patch("metadata.subprocess.run", side_effect=results):
                result = observe_commands(binary, "1.5.0", binary_digest(binary))
            self.assertEqual("metadata_verified", result["status"])
            self.assertEqual("unknown", result["authentication"])
            self.assertEqual(["fixture-model"], result["model_ids"])
            self.assertTrue(result["binary_matches_archive"])
            self.assertFalse(result["artifact_changed_during_commands"])
