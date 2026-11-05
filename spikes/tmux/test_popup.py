import unittest
from popup_probe import intent_key, route_command


class IntentScopeTests(unittest.TestCase):
    def test_callback_is_pinned_to_client_creation_and_native_pane_pid(self):
        caller, target = {"pid": 42, "created": "123"}, {"pane": "%7", "pid": 99}
        command = route_command(caller, target)
        for expected in ("client_pid},42", "client_created},123", "active-pane", "pane_pid},99", "pane_dead},0", "select-pane -t %7"):
            self.assertIn(expected, command)
        with self.assertRaises(ValueError):
            route_command(caller, {"pane": "%7; kill-server", "pid": 99})
        with self.assertRaises(ValueError):
            route_command({"pid": 42, "created": "0;other"}, target)
    def test_intent_does_not_accept_pane_aliases_or_conflicting_fields(self):
        self.assertEqual(("session", "auth", "auth-claude"), intent_key(
            {"schema_version": 1, "kind": "session", "tower_id": "auth", "session_id": "auth-claude"}))
        self.assertIsNone(intent_key({"schema_version": 1, "kind": "cancel"}))
        for value in ({"schema_version": 1, "kind": "cancel", "pane": "%1"},
                      {"schema_version": 1, "kind": "tower", "tower_id": "auth", "session_id": "other"},
                      {"schema_version": 2, "kind": "cancel"}, {"kind": "session", "pane": "0"}):
            with self.assertRaises(ValueError):
                intent_key(value)


if __name__ == "__main__":
    unittest.main()
