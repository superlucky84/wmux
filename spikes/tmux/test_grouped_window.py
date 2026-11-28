import hashlib
import unittest
from grouped_window_probe import (ViewPending, SessionMissing, create_view, direct_route, modal_check, modal_pane_blocks,
                                  navigation_kind, owner_checks, pane_mode, require_approved_hooks, session_info,
                                  shared_pane_shown_elsewhere, target_path, view_hooks, view_route)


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
        self.assertIn("#{e|>=:#{S:#{?#{==:#{session_id},$1},#{session_attached},}},2}", command)
        attached = view_route(dict(self.caller, session="$2", session_name="wmux-view-a"), self.owner, self.target)
        self.assertIn("session_attached},1", attached)
        self.assertNotIn("#{e|>=:", attached)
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


class SharedPaneTests(unittest.TestCase):
    """tmux 3.8 removed the active-pane client flag; moves are allowed only where no other client is affected."""

    def setUp(self):
        self.caller = {"pid": 42, "created": "123", "session": "$1", "session_name": "source", "flags": "attached,focused"}
        self.target = {"window": "@7", "pane": "%8", "pid": 99}
        self.owner = {"original": "$1", "view": "$2", "group": "source", "marker": "a" * 32}

    def version(self, value):
        return lambda *arguments: value + "\n"

    def test_mode_follows_client_flag_then_server_version(self):
        self.assertEqual("client", pane_mode(self.version("3.5a"), dict(self.caller, flags="attached,active-pane")))
        for value in ("3.8", "3.8a", "next-3.9", "4.0"):
            self.assertEqual("shared", pane_mode(self.version(value), self.caller))
        for value in ("3.7c", "3.5a", "3.3a"):
            with self.assertRaisesRegex(ValueError, "calling_client_independent_pane_flag_missing"):
                pane_mode(self.version(value), self.caller)
        with self.assertRaisesRegex(ValueError, "tmux_version_unknown"):
            pane_mode(self.version("master"), self.caller)

    def test_shared_callbacks_recheck_other_viewers_instead_of_client_flag(self):
        shown = ("#{||:#{==:#{pane_active},1},#{==:#{S:#{?#{&&:#{==:#{window_id},@7},#{e|>:#{session_attached},"
                 "#{?#{==:#{session_id},$1},1,0}}},x,}},}}")
        for command in (direct_route(self.caller, "$1", self.target, "same_window", "shared"),
                        direct_route(self.caller, "$1", self.target, "single_window", "shared"),
                        view_route(self.caller, self.owner, self.target, "shared")):
            self.assertIn(shown, command)
            self.assertNotIn("active-pane", command)
        self.assertIn("session_id},$2},1,0", view_route(dict(self.caller, session="$2", session_name="wmux-view-a"),
                                                      self.owner, self.target, "shared"))
        self.assertIn("active-pane", direct_route(self.caller, "$1", self.target, "same_window"))
        with self.assertRaisesRegex(ValueError, "pane_mode_unknown"):
            direct_route(self.caller, "$1", self.target, "same_window", "other")

    def fake(self, active, rows):
        def tmux(*arguments):
            if arguments[0] == "display-message":
                self.assertEqual("$1:@7.%8", arguments[3])
                return active + "\n"
            return rows
        return tmux

    def test_preflight_holds_only_when_another_client_shows_target_window_and_pane_would_change(self):
        self.assertFalse(shared_pane_shown_elsewhere(self.fake("0", "42|@7\n43|@9\n"), 42, "$1", self.target))
        self.assertTrue(shared_pane_shown_elsewhere(self.fake("0", "42|@9\n43|@7\n"), 42, "$1", self.target))
        self.assertFalse(shared_pane_shown_elsewhere(self.fake("1", "42|@9\n43|@7\n"), 42, "$1", self.target))


class ModalPaneTests(unittest.TestCase):
    """tmux 3.8 ignores select-pane to any other pane while the window has a modal pane, without an error."""

    def setUp(self):
        self.caller = {"pid": 42, "created": "123", "session": "$1", "session_name": "source"}
        self.target = {"window": "@7", "pane": "%8", "pid": 99}
        self.owner = {"original": "$1", "view": "$2", "group": "source", "marker": "a" * 32}

    def test_every_callback_rechecks_the_modal_pane_in_both_modes(self):
        check = "#{||:#{==:#{window_modal_pane},},#{==:#{window_modal_pane},%8}}"
        self.assertEqual(check, modal_check(self.target))
        for mode in ("client", "shared"):
            for command in (direct_route(self.caller, "$1", self.target, "same_window", mode),
                            direct_route(self.caller, "$1", self.target, "single_window", mode),
                            view_route(self.caller, self.owner, self.target, mode)):
                self.assertIn(check, command)
        with self.assertRaises(ValueError):
            modal_check(dict(self.target, pane="%8}},1}"))

    def test_preflight_holds_only_for_another_pane_of_a_window_with_a_modal_pane(self):
        def fake(modal):
            def tmux(*arguments):
                self.assertEqual(("display-message", "-p", "-t", "$1:@7.%8", "#{window_modal_pane}"), arguments)
                return modal + "\n"
            return tmux
        self.assertFalse(modal_pane_blocks(fake(""), "$1", self.target))
        self.assertFalse(modal_pane_blocks(fake("%8"), "$1", self.target))
        self.assertTrue(modal_pane_blocks(fake("%9"), "$1", self.target))


class ViewHookApprovalTests(unittest.TestCase):
    def fake(self, hooks_global="", hooks_session="", members="$1|source\n$3|source\n"):
        calls = []
        def tmux(*arguments):
            calls.append(arguments)
            if arguments[0] == "list-sessions" and "#{session_id}" == arguments[-1]:
                return "".join(line.split("|")[0] + "\n" for line in members.splitlines())
            if arguments[0] == "list-sessions":
                return members
            if arguments[0] == "display-message":
                return "$1|source|" + ("source" if "$3" in members else "") + "|2|2|\n"
            if arguments[0] == "show-hooks":
                return hooks_global if arguments[1] == "-g" else hooks_session
            raise AssertionError("stopped before " + arguments[0])
        return tmux, calls

    def test_only_nonempty_view_hooks_are_reported_with_scope_and_command_hash(self):
        tmux, _ = self.fake("session-created\nclient-session-changed[0] set -g @x 1\npane-exited[0] run true\n",
                            "session-closed[3] run-shell true\nafter-new-session\n")
        hooks = view_hooks(tmux, "$1")
        self.assertEqual([("global", "client-session-changed", "set -g @x 1"), ("session", "session-closed", "run-shell true")],
                         [(item["scope"], item["hook"], item["command"]) for item in hooks])
        self.assertEqual(hashlib.sha256(b"set -g @x 1").hexdigest(), hooks[0]["command_sha256"])
        with self.assertRaises(ValueError):
            view_hooks(tmux, "$1; kill-server")

    def test_existing_group_is_held_by_default_with_exact_group_shown(self):
        tmux, calls = self.fake()
        with self.assertRaisesRegex(ViewPending, "candidate_requires_source_without_other_group_members") as caught:
            create_view(tmux, "$1", "a" * 32)
        self.assertEqual({"group": "source", "members": ["$1", "$3"]}, caught.exception.group)
        self.assertEqual([], caught.exception.hooks)
        self.assertFalse(any(call[0] == "new-session" for call in calls))

    def test_group_and_hook_holds_are_reported_together(self):
        tmux, calls = self.fake(hooks_global="session-created[0] run-shell true\n")
        with self.assertRaises(ViewPending) as caught:
            create_view(tmux, "$1", "a" * 32)
        self.assertEqual(["$1", "$3"], caught.exception.group["members"])
        self.assertEqual(["session-created"], [item["hook"] for item in caught.exception.hooks])
        self.assertFalse(any(call[0] == "new-session" for call in calls))

    def passes_hold(self, **options):
        tmux, calls = self.fake()
        try:
            create_view(tmux, "$1", "a" * 32, **options)
        except AssertionError:
            pass  # the fake stops at the first state read after the hold
        return calls[-1][0] == "list-windows"

    def test_setting_or_one_time_grant_for_the_exact_group_passes_the_hold(self):
        self.assertTrue(self.passes_hold(join_existing_group=True))
        self.assertTrue(self.passes_hold(join_once={"group": "source", "members": ["$1", "$3"]}))
        for stale in ({"group": "source", "members": ["$1", "$3", "$4"]}, {"group": "other", "members": ["$1", "$3"]}):
            with self.assertRaises(ViewPending):
                self.passes_hold(join_once=stale)
        with self.assertRaises(ViewPending):
            self.passes_hold(join_existing_group="yes")

    def test_unapproved_hook_holds_before_creating_with_or_without_existing_group(self):
        for members, join in (("$1|source\n$3|source\n", True), ("$1|\n", False)):
            tmux, calls = self.fake(hooks_session="client-session-changed[0] run-shell true\n", members=members)
            with self.assertRaises(ViewPending) as caught:
                create_view(tmux, "$1", "a" * 32, join_existing_group=join)
            self.assertEqual(["client-session-changed"], [item["hook"] for item in caught.exception.hooks])
            self.assertFalse(any(call[0] == "new-session" for call in calls))

    def test_approval_is_bound_to_scope_hook_and_exact_command(self):
        tmux, _ = self.fake("session-created[0] new-window htop\n")
        approved = view_hooks(tmux, "$1")
        require_approved_hooks(tmux, "$1", approved)
        for changed in ("session-created[0] new-window top\n", "session-closed[0] new-window htop\n"):
            tmux, _ = self.fake(changed)
            with self.assertRaises(ViewPending):
                require_approved_hooks(tmux, "$1", approved)
        tmux, _ = self.fake(hooks_session="session-created[0] new-window htop\n")
        with self.assertRaises(ViewPending):
            require_approved_hooks(tmux, "$1", approved)

    def test_callback_requires_exact_recorded_member_count(self):
        owner = {"original": "$1", "view": "$2", "group": "source", "marker": "a" * 32, "members": ["$1", "$2", "$3"]}
        checks = "".join(owner_checks(owner))
        self.assertIn("session_group_size},3", checks)
        self.assertNotIn("session_group_size},2", checks)


class DestroyUnattachedTests(unittest.TestCase):
    def creation(self, destroy):
        class Created(Exception):
            pass
        calls = []
        def tmux(*arguments):
            calls.append(arguments)
            if arguments[0] == "new-session":
                raise Created()
            if arguments[0] == "list-sessions":
                return "$1\n" if arguments[-1] == "#{session_id}" else "$1|\n"
            if arguments[0] == "display-message":
                return "$1|source||0|1|\n" if "|" in arguments[-1] else "@1\n"
            if arguments[0] == "show-options":
                return destroy + "\n" if arguments[-1] == "destroy-unattached" else "80x24\n"
            return ""
        with self.assertRaises(Created):
            create_view(tmux, "$1", "a" * 32)
        return calls[-1]

    def test_view_overrides_only_itself_in_the_creating_command_list(self):
        for destroy in ("on", "keep-last", "keep-group"):
            command = self.creation(destroy)
            self.assertEqual(("new-session", "-d", "-t", "$1", "-s", "wmux-view-aaaaaaaaaaaa"), command[:6])
            self.assertEqual((";", "set-option", "-t", "=wmux-view-aaaaaaaaaaaa:", "destroy-unattached", "off"), command[-6:])
            self.assertNotIn("-g", command[command.index(";"):])

    def test_view_is_created_without_override_when_option_is_off(self):
        self.assertNotIn(";", self.creation("off"))

    def test_unknown_option_value_holds_before_creation(self):
        with self.assertRaisesRegex(ValueError, "destroy_unattached_unknown"):
            self.creation("sometimes")
