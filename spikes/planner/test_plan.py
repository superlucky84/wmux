import unittest
from probe import FIELDS, valid_plan, classify_codex_items, diagnostic_preview, DISABLED_CODE_MODE_NOTICE, claude_result_succeeded


class PlanBoundaryTest(unittest.TestCase):
    def test_rejects_wrong_target_run_completion_condition_and_extra_authority(self):
        self.assertTrue(valid_plan(dict(FIELDS)))
        for replacement in ({"target_session": "uninvited-session"}, {"source_run": "latest"},
                            {"condition": "response_ended"}, {"action": "send_now"},
                            {"permission": "all"}, {"target_session": ["session-C"]}):
            with self.subTest(replacement=replacement):
                self.assertFalse(valid_plan(dict(FIELDS, **replacement)))
        self.assertFalse(valid_plan("registered successfully"))
        incomplete = dict(FIELDS)
        del incomplete["source_run"]
        self.assertFalse(valid_plan(incomplete))

    def test_native_error_item_is_not_a_tool_call_and_unknown_items_remain_unknown(self):
        result = classify_codex_items([{"type": "agent_message"}, {"type": "error"}])
        self.assertEqual(0, result["general_tool_uses"])
        self.assertEqual(1, result["provider_error_items"])
        self.assertEqual([], result["unknown_item_types"])
        result = classify_codex_items([{"type": "command_execution"}, {"type": "future_action"}])
        self.assertEqual(1, result["general_tool_uses"])
        self.assertEqual(["future_action"], result["unknown_item_types"])

    def test_transient_diagnostic_redacts_accounts_credentials_urls_and_paths(self):
        text = diagnostic_preview('Error user@example.com https://example.com/?token=secret /Users/example/private/file token=secret-value Authorization: Bearer-long-secret')
        for private in ('user@example.com', 'example.com', '/Users/example', 'secret-value', 'Bearer-long-secret'):
            self.assertNotIn(private, text)
        self.assertIn('Error', text)

    def test_only_exact_notice_with_actual_disabled_host_is_an_expected_restriction(self):
        item = {"type": "error", "message": DISABLED_CODE_MODE_NOTICE}
        value = classify_codex_items([item], ["code_mode_host"])
        self.assertEqual(1, value["provider_error_items"])
        self.assertEqual(1, value["expected_restriction_notices"])
        self.assertEqual(0, value["unexpected_provider_error_items"])
        self.assertEqual(1, classify_codex_items([item])["unexpected_provider_error_items"])
        changed = dict(item, message=DISABLED_CODE_MODE_NOTICE + " Unexpected provider failure.")
        self.assertEqual(1, classify_codex_items([changed], ["code_mode_host"])["unexpected_provider_error_items"])

    def test_claude_success_subtype_with_api_error_is_still_failure(self):
        self.assertTrue(claude_result_succeeded({"subtype": "success", "is_error": False}))
        self.assertFalse(claude_result_succeeded({"subtype": "success", "is_error": True}))
        self.assertFalse(claude_result_succeeded({"subtype": "success"}))
        self.assertFalse(claude_result_succeeded({"subtype": "success", "is_error": 0}))


if __name__ == "__main__":
    unittest.main()
