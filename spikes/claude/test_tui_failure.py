import unittest

from tui_failure_probe import api_error_rows, bound_api_errors, fixture_environment, DUMMY_KEY


class FailureBoundaryTests(unittest.TestCase):
    def test_environment_excludes_account_and_cloud_auth_routing(self):
        source = {"HOME": "/unchanged", "PATH": "/bin", "ANTHROPIC_AUTH_TOKEN": "real-token",
                  "ANTHROPIC_API_KEY": "real-key", "ANTHROPIC_BASE_URL": "https://real",
                  "CLAUDE_CODE_OAUTH_TOKEN": "real-oauth", "CLAUDE_CODE_USE_BEDROCK": "1",
                  "CLAUDE_CODE_USE_VERTEX": "1", "CLAUDE_CONFIG_DIR": "/real", "TMUX": "real"}
        env = fixture_environment(source, "/owned/config", 1234)
        self.assertEqual("/unchanged", env["HOME"])
        self.assertEqual("/owned/config", env["CLAUDE_CONFIG_DIR"])
        self.assertEqual(DUMMY_KEY, env["ANTHROPIC_API_KEY"])
        self.assertEqual("http://127.0.0.1:1234", env["ANTHROPIC_BASE_URL"])
        self.assertFalse(set(env.values()) & {"real-token", "real-key", "real-oauth", "https://real"})
        self.assertNotIn("CLAUDE_CODE_USE_BEDROCK", env)
        self.assertNotIn("CLAUDE_CODE_USE_VERTEX", env)
        self.assertNotIn("TMUX", env)

    def test_api_error_requires_native_assistant_flag(self):
        valid = {"type": "assistant", "isApiErrorMessage": True}
        rows = [valid, {"type": "assistant", "isApiErrorMessage": "true"},
                {"type": "user", "isApiErrorMessage": True}, {"type": "assistant"}]
        self.assertEqual([valid], api_error_rows(rows))

    def test_error_ancestry_accepts_attachments_but_rejects_other_input_cycles_and_duplicates(self):
        user = {"type": "user", "sessionId": "owned", "uuid": "input"}
        attachment = {"type": "attachment", "sessionId": "owned", "uuid": "context", "parentUuid": "input"}
        error = {"type": "assistant", "sessionId": "owned", "uuid": "error", "parentUuid": "context", "isApiErrorMessage": True}
        rows = [user, attachment, error]
        self.assertEqual([error], bound_api_errors(rows, "owned", "input"))
        self.assertEqual([], bound_api_errors(rows, "other", "input"))
        self.assertEqual([], bound_api_errors(rows + [attachment], "owned", "input"))
        self.assertEqual([], bound_api_errors([user, dict(attachment, type="user"), error], "owned", "input"))
        self.assertEqual([], bound_api_errors([user, dict(attachment, parentUuid="error"), error], "owned", "input"))


if __name__ == "__main__":
    unittest.main()
