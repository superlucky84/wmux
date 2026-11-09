import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import uuid

from local_bridge import checked_readiness, matches_owned_socket, unlink_owned_socket, validate_bootstrap


class BridgeBootstrapTests(unittest.TestCase):
    def owner(self, path):
        return {"bridge_socket": str(path), "pid": 42, "start": "owned-start", "conversation_id": str(uuid.uuid4())}

    def test_worker_start_failure_is_distinct_from_ready_identity_mismatch(self):
        path = Path("/unused/bridge.sock")
        owner = self.owner(path)
        with self.assertRaisesRegex(ValueError, "^bridge_ready_worker_failed_bind_OSError$"):
            checked_readiness({"ready": False, "stage": "bind", "error": "OSError"}, 43, owner, path)
        for packet in ({"ready": False}, {"ready": True, "pid": 44},
                       {"ready": True, "pid": 43, "conversation_id": str(uuid.uuid4())}):
            with self.assertRaisesRegex(ValueError, "^bridge_ready_identity_mismatch$"):
                checked_readiness(packet, 43, owner, path)

    def test_existing_regular_file_and_dangling_link_are_preserved(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "bridge.sock"
            owner = self.owner(path)
            path.write_text("owned sentinel")
            with self.assertRaisesRegex(ValueError, "bridge_socket_path_occupied"):
                validate_bootstrap(owner, "http://127.0.0.1:43110", 43110)
            self.assertEqual("owned sentinel", path.read_text())
            path.unlink()
            path.symlink_to(Path(directory) / "missing")
            with self.assertRaisesRegex(ValueError, "bridge_socket_path_occupied"):
                validate_bootstrap(owner, "http://127.0.0.1:43110", 43110)
            self.assertTrue(path.is_symlink())

    def test_public_directory_remote_endpoint_port_or_identity_changes_are_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "bridge.sock"
            owner = self.owner(path)
            self.assertEqual(path, validate_bootstrap(owner, "http://127.0.0.1:43110", 43110))
            for address, port in (("http://203.0.113.1:43110", 43110), ("http://127.0.0.1:43110", 43111),
                                  ("http://user@127.0.0.1:43110", 43110), ("http://127.0.0.1:43110/?q=1", 43110)):
                with self.assertRaises(ValueError):
                    validate_bootstrap(owner, address, port)
            for changes in ({"pid": True}, {"pid": 1}, {"start": ""}, {"conversation_id": "unknown"}):
                with self.assertRaises(ValueError):
                    validate_bootstrap(dict(owner, **changes), "http://127.0.0.1:43110", 43110)
            Path(directory).chmod(0o755)
            try:
                with self.assertRaisesRegex(ValueError, "bridge_directory_not_private"):
                    validate_bootstrap(owner, "http://127.0.0.1:43110", 43110)
            finally:
                Path(directory).chmod(0o700)

    def test_cleanup_never_unlinks_a_different_or_unverified_identity(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "sentinel"
            path.write_text("retained")
            with patch("local_bridge.socket_identity", return_value=(7, 9)):
                self.assertFalse(matches_owned_socket(path, [7, 8]))
                self.assertFalse(unlink_owned_socket(path, [7, 8]))
                self.assertFalse(unlink_owned_socket(path, None))
                self.assertFalse(unlink_owned_socket(path, [True, 9]))
            self.assertEqual("retained", path.read_text())
            with patch("local_bridge.socket_identity", side_effect=ValueError("not a socket")):
                self.assertFalse(unlink_owned_socket(path, [7, 9]))
            self.assertTrue(path.exists())
