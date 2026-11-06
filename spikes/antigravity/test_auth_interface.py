import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from auth_interface_probe import advertised_commands, audit_auth_interface
from metadata import binary_digest


class AuthHelpAuditTests(unittest.TestCase):
    def test_auth_words_in_flags_descriptions_or_examples_do_not_advertise_a_command(self):
        text = "Usage of agy:\n  --auth-hint  Example auth status\nAvailable subcommands:\n  models  List models\n  remote-control  Manage daemon (start, status, stop)\nExamples:\n  auth  status\n"
        self.assertEqual(["models", "remote-control"], advertised_commands(text))
        for invalid in ("auth status", "Available subcommands:\n  auth  One\n  auth  Two\n",
                        "Available subcommands:\n  models  List\n auth status\n",
                        "Available subcommands:\n\nAvailable subcommands:\n  auth  One\n"):
            with self.assertRaises(ValueError):
                advertised_commands(invalid)

    def test_no_advertised_auth_never_dispatches_guessed_auth_commands(self):
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory) / "agy"
            binary.write_bytes(b"fixture")
            values = [subprocess.CompletedProcess([], 0, "1.5.1\n", ""),
                      subprocess.CompletedProcess([], 0, "Available subcommands:\n  models  List models\n", "")]
            with patch("metadata.subprocess.run", side_effect=values) as invoke:
                report = audit_auth_interface(binary, "1.5.1", binary_digest(binary))
            self.assertEqual("auth_interface_audited", report["status"])
            self.assertFalse(report["auth_status_interface_advertised"])
            self.assertEqual("unknown", report["authentication"])
            self.assertEqual([[str(binary), "--version"], [str(binary), "--help"]], [call.args[0] for call in invoke.call_args_list])

    def test_advertised_auth_only_reads_its_help_and_never_confirms_login(self):
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory) / "agy"
            binary.write_bytes(b"fixture")
            values = [subprocess.CompletedProcess([], 0, "1.5.1\n", ""),
                      subprocess.CompletedProcess([], 0, "Available subcommands:\n  auth  Manage authentication\n", ""),
                      subprocess.CompletedProcess([], 0, "Available subcommands:\n  status  Show state\n  logout  End session\n", "")]
            with patch("metadata.subprocess.run", side_effect=values) as invoke:
                report = audit_auth_interface(binary, "1.5.1", binary_digest(binary))
            self.assertTrue(report["auth_status_interface_advertised"])
            self.assertEqual([str(binary), "help", "auth"], invoke.call_args_list[-1].args[0])
            self.assertEqual(0, report["auth_state_query_count"])
            self.assertEqual("unknown", report["authentication"])
            self.assertFalse(report["login_or_logout_requested"])

    def test_unknown_auth_help_layout_does_not_become_a_verified_negative(self):
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory) / "agy"
            binary.write_bytes(b"fixture")
            values = [subprocess.CompletedProcess([], 0, "1.5.1\n", ""),
                      subprocess.CompletedProcess([], 0, "Available subcommands:\n  auth  Manage authentication\n", ""),
                      subprocess.CompletedProcess([], 0, "A future unsupported help format with status", "")]
            with patch("metadata.subprocess.run", side_effect=values) as invoke:
                report = audit_auth_interface(binary, "1.5.1", binary_digest(binary))
            self.assertEqual("unverified", report["status"])
            self.assertEqual("auth_topic_help_layout_unverified", report["reason"])
            self.assertEqual("unknown", report["authentication"])
            self.assertEqual(0, report["auth_state_query_count"])
            self.assertEqual([str(binary), "help", "auth"], invoke.call_args_list[-1].args[0])
