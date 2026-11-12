from dataclasses import asdict, replace
from pathlib import Path
from unittest.mock import Mock, patch
import unittest
import uuid

from binding import BindingError, Membership, NativeIdentity, PaneIdentity, make_binding
from codex_session_command import verify_intent


class CodexSessionCommandTests(unittest.TestCase):
    def setUp(self):
        self.member = Membership(str(uuid.uuid4()), str(uuid.uuid4()), 1, True)
        self.pane = PaneIdentity("/socket", 1, 2, 40, "start", "%0", 42, "start", str(Path.cwd()))
        self.native = NativeIdentity("codex", str(uuid.uuid4()), 42, "start", self.pane.project, "codex_explicit_status", ())
        self.request = {"binding": asdict(make_binding(self.member, self.pane, self.native)),
                        "executor": {"pid": 100, "process_started": "daemon-start"}, "request_id": str(uuid.uuid4())}

    def run_intent(self, member=None, pane=None, executor=None, native_id=None, descendant=None):
        return verify_intent(self.request, "join", member or Mock(return_value=self.member), pane or Mock(return_value=self.pane),
                             executor or Mock(return_value=self.request["executor"]), native_id or Mock(return_value=self.native.native_id),
                             descendant or Mock())

    def test_current_command_id_and_owned_daemon_chain_corroborate_explicit_status(self):
        descendant = Mock()
        self.assertEqual("intent_verified", self.run_intent(descendant=descendant)["status"])
        self.assertEqual(2, descendant.call_count)
        descendant.assert_called_with(100)

    def test_excluded_or_old_epoch_blocks_command_native_and_executor_queries(self):
        for member in (replace(self.member, active=False), replace(self.member, epoch=3)):
            native, executor = Mock(), Mock()
            with self.assertRaises(BindingError):
                self.run_intent(member=Mock(return_value=member), native_id=native, executor=executor)
            native.assert_not_called()
            executor.assert_not_called()

    def test_missing_or_changed_native_id_is_rejected(self):
        for value, reason in ((None, "codex_command_native_id_unavailable"),
                              (str(uuid.uuid4()), "native_binding_changed")):
            with self.assertRaisesRegex(BindingError, "^" + reason + "$"):
                self.run_intent(native_id=Mock(return_value=value))

    def test_matching_environment_cannot_replace_daemon_process_proof(self):
        with self.assertRaisesRegex(BindingError, "^caller_not_in_native_process_tree$"):
            self.run_intent(descendant=Mock(side_effect=BindingError("caller_not_in_native_process_tree")))
        with self.assertRaisesRegex(BindingError, "^codex_command_executor_changed$"):
            self.run_intent(executor=Mock(return_value=dict(self.request["executor"], pid=101)))

    def test_changes_during_native_observation_are_rejected(self):
        cases = {"pane": {"pane": Mock(side_effect=[self.pane, replace(self.pane, pid=43)])},
                 "membership": {"member": Mock(side_effect=[self.member, replace(self.member, epoch=2)])},
                 "executor": {"executor": Mock(side_effect=[self.request["executor"], {"pid": 101}])}}
        for name, callbacks in cases.items():
            with self.subTest(name=name), self.assertRaises(BindingError):
                self.run_intent(**callbacks)


if __name__ == "__main__":
    unittest.main()
