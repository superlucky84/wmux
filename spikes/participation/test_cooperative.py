from dataclasses import replace
from pathlib import Path
import subprocess
import sys
import unittest
import uuid

from binding import BindingError, PaneIdentity
from cooperative import antigravity_identity


class CooperativeIdentityTests(unittest.TestCase):
    def test_command_child_proof_requires_owned_environment_rpc_cid_and_current_process(self):
        pane = PaneIdentity("/owned/socket", 1, 2, 40, "server", "%0", 42, "process", "/owned/project")
        native_id = str(uuid.uuid4())
        row = {"event": "CommandChild", "conversation_id": native_id, "owned_process_chain": True,
               "environment_conversation_matches": True, "rpc_trajectory_bound": True}
        native = antigravity_identity(pane, [row], 42, "process", Path("/owned/project"))
        self.assertEqual(native_id, native.native_id)
        for changes in ({"owned_process_chain": False}, {"environment_conversation_matches": False},
                        {"rpc_trajectory_bound": False}, {"owned_process_chain": 1}):
            with self.subTest(changes=changes), self.assertRaises(BindingError):
                antigravity_identity(pane, [dict(row, **changes)], 42, "process", Path("/owned/project"))
        for rows in ([], [row, row], [row, {"event": "Stop", "conversation_id": str(uuid.uuid4())}]):
            with self.subTest(rows=rows), self.assertRaises(BindingError):
                antigravity_identity(pane, rows, 42, "process", Path("/owned/project"))
        for changed in (replace(pane, pid=43), replace(pane, process_started="new"), replace(pane, project="/other")):
            with self.subTest(pane=changed), self.assertRaisesRegex(BindingError, "^native_command_child_target_changed$"):
                antigravity_identity(changed, [row], 42, "process", Path("/owned/project"))

    def test_participation_flag_cannot_start_without_command_child_or_add_peer_delivery(self):
        script = Path(__file__).resolve().parents[1] / "antigravity/hook_probe.py"
        base = [sys.executable, "-B", str(script), "--project", "/missing", "--binary", sys.executable,
                "--output", "/missing/report.json", "--allow-model-calls", "--probe-participation"]
        for extra in ([], ["--command-child", "--bridge-delivery"]):
            with self.subTest(extra=extra):
                result = subprocess.run(base + extra, capture_output=True, text=True, timeout=5)
                self.assertEqual(2, result.returncode)
                self.assertIn("--probe-participation requires", result.stderr)


if __name__ == "__main__":
    unittest.main()
