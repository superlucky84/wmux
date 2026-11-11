from copy import deepcopy
import unittest

from binding import BindingError
from hook_settings import edit_hooks


class HookSettingsTests(unittest.TestCase):
    def setUp(self):
        self.existing = {"hooks": [{"type": "command", "command": "existing"}], "matcher": "clear"}
        self.owned = {"SessionStart": {"hooks": [{"type": "command", "command": "owned"}], "matcher": ""},
                      "ConfigChange": {"hooks": [{"type": "command", "command": "observe"}]}}
        self.original = {"env": {"KEEP": "before"}, "hooks": {"SessionStart": [self.existing]}}

    def test_install_and_reinstall_preserve_other_hooks_and_input(self):
        before = deepcopy(self.original)
        result = edit_hooks(self.original, self.owned)
        self.assertEqual(before, self.original)
        self.assertEqual(self.existing, result["hooks"]["SessionStart"][0])
        self.assertEqual(result, edit_hooks(result, self.owned, expect_installed=True))

    def test_remove_preserves_settings_and_hooks_added_during_installation(self):
        result = edit_hooks(self.original, self.owned)
        result["env"]["KEEP"] = "during"
        result["hooks"]["SessionStart"].append({"hooks": [{"type": "command", "command": "late"}]})
        result = edit_hooks(result, self.owned, remove=True)
        self.assertEqual("during", result["env"]["KEEP"])
        self.assertEqual([self.existing, {"hooks": [{"type": "command", "command": "late"}]}], result["hooks"]["SessionStart"])
        self.assertNotIn("ConfigChange", result["hooks"])

    def test_modified_missing_or_duplicate_owned_hook_is_preserved_as_conflict(self):
        for kind in ("modified", "missing", "duplicate"):
            with self.subTest(kind=kind):
                document = edit_hooks(self.original, self.owned)
                rows = document["hooks"]["SessionStart"]
                if kind == "modified":
                    rows[-1]["hooks"][0]["command"] = "user edited"
                elif kind == "missing":
                    rows.pop()
                else:
                    rows.append(deepcopy(rows[-1]))
                before = deepcopy(document)
                with self.assertRaisesRegex(BindingError, "^owned_hook_conflict$"):
                    edit_hooks(document, self.owned, remove=True)
                self.assertEqual(before, document)

    def test_changed_wrapper_or_duplicate_install_is_a_conflict(self):
        for duplicate in (False, True):
            document = edit_hooks(self.original, self.owned)
            rows = document["hooks"]["SessionStart"]
            if duplicate:
                rows.append(deepcopy(rows[-1]))
            else:
                rows[-1]["matcher"] = "resume"
            with self.assertRaisesRegex(BindingError, "^owned_hook_conflict$"):
                edit_hooks(document, self.owned)

    def test_reapply_uses_owned_receipt_and_preserves_modified_handler_as_conflict(self):
        for kind in ("modified", "extra_wrapper"):
            document = edit_hooks(self.original, self.owned)
            rows = document["hooks"]["SessionStart"]
            if kind == "modified":
                rows[-1]["hooks"][0]["command"] = "user edited"
            else:
                rows.append(dict(deepcopy(rows[-1]), matcher="resume"))
            before = deepcopy(document)
            with self.assertRaisesRegex(BindingError, "^owned_hook_conflict$"):
                edit_hooks(document, self.owned, expect_installed=True)
            self.assertEqual(before, document)

    def test_invalid_existing_settings_are_not_replaced(self):
        for document in (None, [], {"hooks": []}, {"hooks": {"Stop": {}}}, {"hooks": {"Stop": [42]}}):
            with self.subTest(document=document):
                with self.assertRaisesRegex(BindingError, "^settings_invalid$"):
                    edit_hooks(document, self.owned)

    def test_install_remove_without_original_hooks_restores_document(self):
        original = {"env": {"KEEP": "yes"}}
        self.assertEqual(original, edit_hooks(edit_hooks(original, self.owned), self.owned, remove=True))


if __name__ == "__main__":
    unittest.main()
