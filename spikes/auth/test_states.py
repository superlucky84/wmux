import unittest
from probe import claude_state, codex_state


class AuthenticationStateTest(unittest.TestCase):
    def test_claude_requires_consistent_exit_code_and_explicit_boolean(self):
        self.assertEqual("ready", claude_state(0, '{"loggedIn":true,"email":"private@example.com"}'))
        self.assertEqual("logged_out", claude_state(1, '{"loggedIn":false}'))
        for code, body in ((1, '{"loggedIn":true}'), (0, '{"loggedIn":false}'), (0, '{"loggedIn":"true"}'),
                           (0, '{}'), (0, '[]'), (0, 'broken')):
            self.assertEqual("unknown", claude_state(code, body))

    def test_codex_ignores_key_preview_but_does_not_infer_readiness_from_errors(self):
        self.assertEqual("ready", codex_state(0, 'Logged in using ChatGPT'))
        self.assertEqual("ready", codex_state(0, 'Logged in using an API key - private-preview'))
        self.assertEqual("logged_out", codex_state(1, 'Not logged in\n'))
        for code, body in ((1, 'Logged in using ChatGPT'), (0, 'Not logged in'),
                           (0, 'Error: Logged in using ChatGPT is not available'), (0, 'unknown')):
            self.assertEqual("unknown", codex_state(code, body))


if __name__ == "__main__":
    unittest.main()
