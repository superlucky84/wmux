import unittest

from edge_probe import completed_task_notifications


class NotificationIdentityTests(unittest.TestCase):
    def test_only_exact_native_completed_task_is_accepted(self):
        def row(task, status="completed", kind="user"):
            return {"type": kind, "message": {"content": "<task-notification><task-id>" + task +
                    "</task-id><status>" + status + "</status></task-notification>"}}
        valid = row("owned")
        mixed = row("owned</task-id><task-id>other")
        self.assertEqual([valid], completed_task_notifications(
            [valid, row("other"), row("owned", "failed"), row("owned", kind="assistant"), mixed], "owned"))


if __name__ == "__main__":
    unittest.main()
