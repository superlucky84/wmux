import unittest

from antigravity_restart_probe import owned_hook_rows, resume_arguments
from binding import BindingError


class AntigravityRestartTests(unittest.TestCase):
    def test_resume_accepts_only_canonical_id_observed_in_this_fixture(self):
        cid = "11111111-2222-4aaa-8bbb-555555555555"
        self.assertEqual(resume_arguments(cid, {cid}), ["--conversation", cid])
        for proposed in ("latest", "", None, "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee", cid.upper()):
            if proposed == cid:
                continue
            with self.assertRaisesRegex(BindingError, "resume_id_not_created_in_owned_fixture"):
                resume_arguments(proposed, {cid})
        with self.assertRaises(BindingError):
            resume_arguments(cid, set())

    def test_hook_diagnostics_keep_only_owned_workspace_group_rows(self):
        screen = ("account@example.invalid\n > [wmux-restart-owned] wmux-restart-owned 1 hook (workspace) [on/off]\n"
                  " [user-hook] private data (global)\nWMUX_LOCAL_STATUS\n")
        rows = owned_hook_rows(screen)
        self.assertEqual(set(rows), {"wmux-restart-owned"})
        self.assertNotIn("private", str(rows))
        self.assertNotIn("account@", str(rows))
        for invalid in ("[wmux-restart-owned] handler (global)",
                        "[wmux-restart-owned] first (workspace)\n[wmux-restart-owned] second (workspace)"):
            with self.assertRaisesRegex(BindingError, "owned_hook_menu_source_unverified"):
                owned_hook_rows(invalid)


if __name__ == "__main__":
    unittest.main()
