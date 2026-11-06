import unittest
from grouped_window_probe import SessionMissing, direct_route, navigation_kind, owner_checks, session_info, target_path, view_route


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

    def test_helper_is_needed_only_for_cross_window_with_another_source_client(self):
        same = dict(self.target, pane="%9")
        different = dict(self.target, window="@9")
        rows = {42: self.caller, 43: dict(self.caller, pid=43)}
        self.assertEqual("same_window", navigation_kind(self.caller, "$1", self.target, same, rows))
        self.assertEqual("create_view", navigation_kind(self.caller, "$1", self.target, different, rows))
        rows[43] = dict(rows[43], session="$3")
        self.assertEqual("single_window", navigation_kind(self.caller, "$1", self.target, different, rows))
        self.assertEqual("owned_view", navigation_kind(dict(self.caller, session="$2"), "$1", self.target,
                                                       different, rows, self.owner))
        with self.assertRaises(ValueError):
            navigation_kind(dict(self.caller, session="$3"), "$1", self.target, different, rows, self.owner)

    def test_direct_window_callback_rechecks_exclusivity_and_pane_callback_never_switches_window(self):
        same = direct_route(self.caller, "$1", self.target, "same_window")
        self.assertIn("window_active},1", same)
        self.assertNotIn("select-window", same)
        cross = direct_route(self.caller, "$1", self.target, "single_window")
        for check in ("session_attached},1", "client_pid},42", "client_created},123", "client_session},source",
                      "session_id},$1", "pane_pid},99", "$1:@7.%8"):
            self.assertIn(check, cross)
        self.assertIn("select-window", cross)
        self.assertNotIn("switch-client", cross)
        with self.assertRaises(ValueError):
            direct_route(dict(self.caller, session="$2"), "$1", self.target, "single_window")
