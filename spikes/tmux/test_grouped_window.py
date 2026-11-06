import unittest
from grouped_window_probe import SessionMissing, owner_checks, session_info, target_path, view_route


class GroupedWindowScopeTests(unittest.TestCase):
    def test_absent_session_is_detected_before_display_can_fall_back(self):
        calls = []
        def fake(*arguments):
            calls.append(arguments[0])
            if arguments[0] == "list-sessions":
                return "$1\n"
            raise AssertionError("display must not inspect another session")
        with self.assertRaises(SessionMissing):
            session_info(fake, "$2")
        self.assertEqual(["list-sessions"], calls)

    def test_display_identity_mismatch_is_not_treated_as_confirmed_absence(self):
        def fake(*arguments):
            if arguments[0] == "list-sessions":
                return "$1\n$2\n"
            return "$1|source|source|2|1|\n"
        with self.assertRaisesRegex(ValueError, "session_identity_changed") as caught:
            session_info(fake, "$2")
        self.assertNotIsInstance(caught.exception, SessionMissing)

    def setUp(self):
        self.owner = {"original": "$1", "view": "$2", "group": "source", "marker": "a" * 32}
        self.caller = {"pid": 42, "created": "123", "session": "$1", "session_name": "source"}
        self.target = {"window": "@7", "pane": "%8", "pid": 99}

    def test_pane_is_qualified_by_session_and_window_and_input_cannot_be_command_text(self):
        self.assertEqual("$2:@7.%8", target_path("$2", self.target))
        for field, value in (("window", "@7; kill-server"), ("pane", "%8; kill-server")):
            with self.assertRaises(ValueError):
                target_path("$2", dict(self.target, **{field: value}))
        with self.assertRaises(ValueError):
            owner_checks(dict(self.owner, original="$2"))
        with self.assertRaises(ValueError):
            owner_checks(dict(self.owner, marker="changed"))

    def test_native_callback_is_bound_to_exclusive_owned_group_and_current_caller(self):
        command = view_route(self.caller, self.owner, self.target)
        for check in ("client_pid},42", "client_created},123", "client_session},source", "session_attached},0",
                      "session_group_size},2", "@wmux_phase0_owner}," + "a" * 32, "pane_pid},99", "#{S:", "session_id},$1"):
            self.assertIn(check, command)
        attached = view_route(dict(self.caller, session="$2", session_name="wmux-view-a"), self.owner, self.target)
        self.assertIn("session_attached},1", attached)
        self.assertNotIn("switch-client -t %8", attached)
        with self.assertRaises(ValueError):
            view_route(dict(self.caller, session="$3"), self.owner, self.target)
