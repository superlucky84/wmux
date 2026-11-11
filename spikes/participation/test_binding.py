from dataclasses import replace
import json
import os
from pathlib import Path
import stat
import subprocess
import tempfile
import time
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch
import uuid

from binding import (BindingError, Membership, NativeIdentity, PaneIdentity, make_binding,
                     read_claude_identity, recheck)


class BindingTests(unittest.TestCase):
    def setUp(self):
        self.member = Membership(str(uuid.uuid4()), str(uuid.uuid4()), 1, True)
        self.pane = PaneIdentity("/owned/tmux.sock", 1, 2, 40, "server-start", "%0", 42, "process-start", "/owned/project")
        self.native = NativeIdentity("claude", str(uuid.uuid4()), 42, "process-start", "/owned/project",
                                     "claude_pid_registry", (1, 3))
        self.binding = make_binding(self.member, self.pane, self.native)

    def test_excluded_or_other_membership_is_rejected_before_reading_pane_or_native_data(self):
        cases = ((replace(self.member, active=False, epoch=2), "membership_inactive"),
                 (replace(self.member, epoch=3), "membership_epoch_changed"),
                 (replace(self.member, controller_id=str(uuid.uuid4())), "membership_target_changed"),
                 (replace(self.member, session_id=str(uuid.uuid4())), "membership_target_changed"),
                 (replace(self.member, epoch=True), "membership_invalid"))
        for current, reason in cases:
            with self.subTest(reason=reason):
                pane, native = Mock(), Mock()
                with self.assertRaisesRegex(BindingError, "^" + reason + "$"):
                    recheck(self.binding, lambda: current, pane, native)
                pane.assert_not_called()
                native.assert_not_called()

    def test_server_pane_or_reused_pid_changes_are_rejected_before_native_lookup(self):
        for field, value in (("socket_inode", 9), ("server_pid", 45), ("server_started", "new-server"),
                             ("pane_id", "%1"), ("pid", 43), ("process_started", "new-process"), ("project", "/other")):
            with self.subTest(field=field):
                current, native = replace(self.pane, **{field: value}), Mock()
                reason = "tmux_server_changed" if field in ("socket_inode", "server_pid", "server_started") else "pane_binding_changed"
                with self.assertRaisesRegex(BindingError, "^" + reason + "$"):
                    recheck(self.binding, lambda: self.member, lambda: current, native)
                native.assert_not_called()

    def test_native_id_endpoint_or_invalid_proof_is_rejected(self):
        cases = ((replace(self.native, native_id=str(uuid.uuid4())), "native_binding_changed"),
                 (replace(self.native, endpoint_identity=(1, 9)), "native_binding_changed"),
                 (replace(self.native, native_id="missing"), "native_identity_invalid"),
                 (replace(self.native, provider="codex"), "native_identity_invalid"),
                 (replace(self.native, pid=43), "native_identity_invalid"))
        for native, reason in cases:
            with self.subTest(reason=reason):
                with self.assertRaisesRegex(BindingError, "^" + reason + "$"):
                    recheck(self.binding, lambda: self.member, lambda: self.pane, lambda unused: native)

    def test_exclusion_or_pane_change_during_native_read_cannot_confirm_old_selection(self):
        for kind in ("membership", "pane"):
            with self.subTest(kind=kind):
                member, pane = [self.member], [self.pane]
                def native(unused):
                    if kind == "membership":
                        member[0] = replace(self.member, epoch=2, active=False)
                    else:
                        pane[0] = replace(self.pane, pid=43)
                    return self.native
                with self.assertRaises(BindingError):
                    recheck(self.binding, lambda: member[0], lambda: pane[0], native)

    def test_confirm_rejoin_uses_new_epoch_without_changing_native_conversation(self):
        member = replace(self.member, epoch=3)
        new_binding = make_binding(member, self.pane, self.native)
        self.assertEqual(new_binding, recheck(new_binding, lambda: member, lambda: self.pane, lambda unused: self.native))
        self.assertEqual(self.binding.native, new_binding.native)
        with self.assertRaisesRegex(BindingError, "^membership_epoch_changed$"):
            recheck(self.binding, lambda: member, lambda: self.pane, lambda unused: self.native)

    def test_registry_scope_freshness_and_endpoint_owner_are_required(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary).resolve()
            registry = root / "sessions" / "42.json"
            registry.parent.mkdir()
            started = time.strftime("%a %b %d %H:%M:%S %Y", time.localtime())
            pane = replace(self.pane, project=str(root), process_started=started)
            endpoint = root / "peer.sock"
            data = {"pid": 42, "sessionId": self.native.native_id, "cwd": str(root),
                    "peerProtocol": 1, "messagingSocketPath": str(endpoint)}
            endpoint_info = SimpleNamespace(st_mode=stat.S_IFSOCK | 0o600, st_uid=os.getuid(), st_dev=1, st_ino=3)
            owned = subprocess.CompletedProcess([], 0, stdout="n" + str(endpoint) + "\n", stderr="")
            cases = (({}, None), ({"pid": 43}, "native_registry_identity_mismatch"),
                     ({"cwd": "/other"}, "native_registry_project_mismatch"),
                     ({"peerProtocol": 2}, "native_registry_protocol_unverified"),
                     ({"sessionId": "invalid"}, "native_identity_invalid"))
            for changes, reason in cases:
                with self.subTest(changes=changes):
                    registry.write_text(json.dumps(dict(data, **changes)))
                    with patch("binding.Path.lstat", return_value=endpoint_info), patch("binding.subprocess.run", return_value=owned):
                        if reason:
                            with self.assertRaisesRegex(BindingError, "^" + reason + "$"):
                                read_claude_identity(pane, root)
                        else:
                            self.assertEqual(self.native.native_id, read_claude_identity(pane, root).native_id)
            registry.write_text(json.dumps(data))
            os.utime(registry, (time.time() - 120, time.time() - 120))
            with self.assertRaisesRegex(BindingError, "^native_registry_predates_process$"):
                read_claude_identity(pane, root)
            registry.write_text(json.dumps(data))
            unowned = subprocess.CompletedProcess([], 0, stdout="n/other/socket\n", stderr="")
            with patch("binding.Path.lstat", return_value=endpoint_info), patch("binding.subprocess.run", return_value=unowned):
                with self.assertRaisesRegex(BindingError, "^native_endpoint_owner_unverified$"):
                    read_claude_identity(pane, root)

    def test_registry_symlink_is_rejected_and_its_target_is_preserved(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / "sessions").mkdir()
            target = root / "sentinel"
            target.write_text("preserve")
            (root / "sessions/42.json").symlink_to(target)
            with self.assertRaisesRegex(BindingError, "^native_identity_unavailable$"):
                read_claude_identity(self.pane, root)
            self.assertEqual("preserve", target.read_text())


if __name__ == "__main__":
    unittest.main()
