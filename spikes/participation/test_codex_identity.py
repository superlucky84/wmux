from pathlib import Path
import unittest
from unittest.mock import Mock
import uuid

from binding import BindingError, PaneIdentity
from codex_identity import composer, current_worktree_choice, read_codex_identity, status_id, status_shapes


class CodexIdentityTests(unittest.TestCase):
    def test_native_location_dialog_is_not_a_composer_and_never_receives_status_input(self):
        screen = ("Where should the new conversation run?\n"
                  "› 1. Use current Git worktree  Keep using the current working directory\n"
                  "  2. Create new Git worktree   Create a separate checkout\n\n  Enter select · Esc back\n")
        self.assertTrue(current_worktree_choice(screen))
        self.assertEqual("", composer(screen))
        pane = PaneIdentity("/owned/socket", 1, 2, 40, "server", "%0", 42, "process", "/owned")
        tmux = Mock(return_value=screen)
        with self.assertRaisesRegex(BindingError, "^codex_fixture_composer_not_ready$"):
            read_codex_identity(pane, tmux)
        self.assertTrue(all(call.args[0] == "capture-pane" for call in tmux.call_args_list))

    def test_location_confirmation_requires_known_prompt_and_selected_current_worktree(self):
        selected = "› 1. Use current Git worktree  Keep using the current working directory"
        for screen in (selected, "Where should the new conversation run?\n  " + selected.lstrip("› "),
                       "Where should the forked conversation run?\n" + selected,
                       "Where should the new conversation run?\n› 2. Create new Git worktree"):
            with self.subTest(screen=screen):
                self.assertFalse(current_worktree_choice(screen))
                self.assertEqual("", composer(screen))
        self.assertIn("› /status", composer("› /status\n\n  shortcuts\n" + "\n" * 30))

    def test_status_diagnostics_preserve_format_without_values(self):
        native_id = str(uuid.uuid4())
        shape = status_shapes("│ Session: " + native_id + " private@example.com token-secret │")[0]
        self.assertIn("Session: <uuid>", shape)
        for value in (native_id, "private", "example", "token", "secret"):
            self.assertNotIn(value, shape)

    def test_status_requires_one_distinct_explicit_session_uuid(self):
        first, second = str(uuid.uuid4()), str(uuid.uuid4())
        self.assertEqual(first, status_id("Session: " + first + "\n"))
        self.assertEqual(first, status_id("Session: " + first + "\nSession: " + first + "\n"))
        for screen in ("Directory: /owned", "Session: unknown", "Session: " + first + "\nSession: " + second):
            with self.subTest(screen=screen), self.assertRaisesRegex(BindingError, "^codex_status_thread_unavailable_or_ambiguous$"):
                status_id(screen)

    def test_status_proof_is_read_from_owned_composer_after_builtin_submission(self):
        native_id = str(uuid.uuid4())
        panes = iter(("header\n› Ask something\n", "header\n› /status\n",
                      "› /status\nSession: " + native_id + "\n› Ask something\n"))
        calls = []
        def tmux(*args):
            calls.append(args)
            return next(panes) if args[0] == "capture-pane" else ""
        pane = PaneIdentity("/owned/socket", 1, 2, 40, "server", "%0", 42, "process", str(Path("/owned")))
        proof = read_codex_identity(pane, tmux)
        self.assertEqual(native_id, proof.native_id)
        self.assertEqual(("send-keys", "-t", "%0", "-l", "--", "/status"), calls[1])
        self.assertEqual(("send-keys", "-t", "%0", "Escape"), calls[-1])
        self.assertEqual(1, sum(call[-1] == "Enter" for call in calls))

    def test_pending_status_or_trust_screen_never_sends_enter(self):
        pane = PaneIdentity("/owned/socket", 1, 2, 40, "server", "%0", 42, "process", "/owned")
        for screen in ("Trust this folder?\n›", "header\n› /status", "not ready"):
            with self.subTest(screen=screen):
                tmux = Mock(return_value=screen)
                with self.assertRaises(BindingError):
                    read_codex_identity(pane, tmux)
                self.assertTrue(all(call.args[0] == "capture-pane" for call in tmux.call_args_list))

    def test_identical_status_response_after_composer_consumption_still_binds(self):
        native_id = str(uuid.uuid4())
        ready = "Session: " + native_id + "\n› Ask something\n"
        frames = iter((ready, "Session: " + native_id + "\n› /status\n", ready))
        tmux = Mock(side_effect=lambda *args: next(frames) if args[0] == "capture-pane" else "")
        pane = PaneIdentity("/owned/socket", 1, 2, 40, "server", "%0", 42, "process", "/owned")
        self.assertEqual(native_id, read_codex_identity(pane, tmux).native_id)


if __name__ == "__main__":
    unittest.main()
