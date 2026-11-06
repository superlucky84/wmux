import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from metadata import binary_digest, observe_commands


class MetadataArtifactTests(unittest.TestCase):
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
