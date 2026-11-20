from pathlib import Path
import unittest

from binding import BindingError
from codex_queue_receipt import digest
from codex_queue_receipt_diagnostic import QueueReadOnlyRPC, turn_facts


SID = "11111111-1111-4111-8111-111111111111"
CLIENT = "22222222-2222-4222-8222-222222222222"
OTHER = "33333333-3333-4333-8333-333333333333"


class QueueReadOnlyTests(unittest.TestCase):
    def test_all_writes_and_unowned_reads_are_blocked(self):
        rpc = QueueReadOnlyRPC.__new__(QueueReadOnlyRPC)
        rpc.threads, calls = {SID}, []
        rpc._request = lambda method, params: calls.append(method)
        for method in ("thread/start", "thread/resume", "thread/queue/add", "thread/queue/delete", "thread/archive",
                       "turn/start", "thread/queue/start", "thread/list", "config/batchWrite"):
            with self.subTest(method=method), self.assertRaises(BindingError):
                rpc.call(method, {"threadId": SID})
        with self.assertRaises(BindingError):
            rpc.call("thread/read", {"threadId": OTHER, "includeTurns": False})
        self.assertEqual([], calls)

    def test_only_fixed_metadata_and_bounded_page_reads_reach_transport(self):
        rpc = QueueReadOnlyRPC.__new__(QueueReadOnlyRPC)
        rpc.threads, calls = {SID}, []
        rpc._request = lambda method, params: calls.append(method)
        rpc.call("thread/read", {"threadId": SID, "includeTurns": False})
        rpc.call("thread/turns/list", {"threadId": SID, "limit": 10, "itemsView": "full", "sortDirection": "asc"})
        rpc.call("thread/queue/list", {"threadId": SID, "limit": 1})
        self.assertEqual(["thread/read", "thread/turns/list", "thread/queue/list"], calls)
        for params in ({"threadId": SID, "limit": 100, "itemsView": "full", "sortDirection": "asc"},
                       {"threadId": SID, "limit": 10, "itemsView": "full", "sortDirection": "asc", "cursor": ""}):
            with self.assertRaises(BindingError): rpc.call("thread/turns/list", params)
        self.assertEqual(3, len(calls))

    def receipt(self):
        return {"dispatch_id": CLIENT, "queued_id": "original-queued-id", "input_sha256": digest([{"type":"text", "text":"own"}])}

    def turn(self, client=CLIENT, text="own"):
        return {"id":"native-turn", "status":"failed", "error":{"message":"local failure"},
                "items":[{"type":"userMessage", "clientId":client, "content":[{"type":"text", "text":text}]}]}

    def test_reobserved_client_and_hash_do_not_claim_native_queued_id_in_history(self):
        result = turn_facts([self.turn()], [self.receipt()])[0]
        self.assertEqual("failed", result["status"])
        self.assertTrue(result["users"][0]["client_id_and_input_bound"])
        self.assertEqual("original-queued-id", result["users"][0]["queued_id_from_prior_add"])
        self.assertNotIn("queued_id", result["users"][0]["native_item_fields"])
        self.assertIn("native_error_sha256", result)
        self.assertNotIn("message", result)

    def test_missing_client_id_remains_unbound(self):
        result = turn_facts([self.turn(client=None)], [self.receipt()])[0]
        self.assertFalse(result["users"][0]["client_id_and_input_bound"])
        self.assertIsNone(result["users"][0]["queued_id_from_prior_add"])

    def test_changed_hash_unowned_client_duplicate_turn_and_excess_history_rejected(self):
        for turns in ([self.turn(text="changed")], [self.turn(client=OTHER)], [self.turn(), self.turn()], [self.turn()]*5):
            with self.assertRaises(BindingError): turn_facts(turns, [self.receipt()])


if __name__ == "__main__":
    unittest.main()
