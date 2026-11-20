from copy import deepcopy
from pathlib import Path
import unittest

from binding import BindingError
from codex_queue_receipt import QueueAttempt, add_receipt, pending_receipts
from codex_queue_receipt_probe import QueueRPC, verify_thread


THREAD = "11111111-1111-4111-8111-111111111111"
CLIENT = "22222222-2222-4222-8222-222222222222"
ATTEMPT = "33333333-3333-4333-8333-333333333333"
SECOND = "44444444-4444-4444-8444-444444444444"


def attempt(client=CLIENT):
    return QueueAttempt(THREAD, client, ATTEMPT, 3, "한글·줄바꿈\n탭\t원문")


def record(value=None, queued="native-queued-1"):
    value = value or attempt()
    return {
        "id": queued, "clientUserMessageId": value.dispatch_id,
        "input": value.input, "responsesapiClientMetadata": value.metadata}


class QueueReceiptTests(unittest.TestCase):
    def test_add_receipt_preserves_native_id_and_exact_binding(self):
        observed = add_receipt({"queuedSubmission": record()}, attempt())
        self.assertEqual("native-queued-1", observed["queued_id"])
        self.assertEqual(THREAD, observed["native_id"])
        self.assertEqual(ATTEMPT, observed["attempt_id"])
        self.assertEqual("pending_only", observed["state"])

    def test_attempt_rejects_invalid_ids_epoch_and_input(self):
        for changes in ({"thread_id": "other"}, {"dispatch_id": None}, {"attempt_id": []},
                        {"epoch": True}, {"epoch": 0}, {"text": ""}, {"text": "가" * 4096}):
            values = dict(thread_id=THREAD, dispatch_id=CLIENT, attempt_id=ATTEMPT, epoch=3, text="own")
            with self.subTest(changes=tuple(changes)), self.assertRaises(BindingError):
                QueueAttempt(**dict(values, **changes))

    def test_add_rejects_empty_native_id_wrong_client_input_and_unknown_fields(self):
        for change in (lambda r: r.update(id=""), lambda r: r.update(id="native\nid"),
                       lambda r: r.update(clientUserMessageId=SECOND),
                       lambda r: r["input"][0].update(text="other"),
                       lambda r: r["input"][0].update(text_elements=[{}]),
                       lambda r: r.update(extra="not reviewed")):
            changed = record()
            change(changed)
            with self.subTest(change=change), self.assertRaises(BindingError):
                add_receipt({"queuedSubmission": changed}, attempt())
        for value in ({}, {"queuedSubmission": None}, {"queuedSubmission": record(), "extra": 1}):
            with self.assertRaises(BindingError):
                add_receipt(value, attempt())

    def test_add_rejects_missing_metadata_and_each_changed_binding_field(self):
        fields = list(attempt().metadata)
        for field in fields:
            changed = record()
            changed["responsesapiClientMetadata"][field] = "other"
            with self.subTest(field=field), self.assertRaises(BindingError):
                add_receipt({"queuedSubmission": changed}, attempt())
        for metadata in (None, {}, {**attempt().metadata, "extra": "x"}):
            with self.assertRaises(BindingError):
                add_receipt({"queuedSubmission": dict(record(), responsesapiClientMetadata=metadata)}, attempt())

    def pages(self, values):
        calls = []
        def call(method, params):
            calls.append((method, params))
            return values[len(calls)-1]
        return call, calls

    def test_all_pages_bind_both_ids_and_never_submit(self):
        first, second = attempt(), attempt(SECOND)
        call, calls = self.pages([{"data": [record(first)], "nextCursor": "next-page"},
                                 {"data": [record(second, "native-queued-2")], "nextCursor": None}])
        observed = pending_receipts(call, THREAD, [first, second], {CLIENT: "native-queued-1", SECOND: "native-queued-2"})
        self.assertEqual("matched_pending", observed["outcome"])
        self.assertEqual(2, observed["pages"])
        self.assertEqual({"native-queued-1", "native-queued-2"}, {r["queued_id"] for r in observed["receipts"]})
        self.assertEqual(["thread/queue/list"]*2, [row[0] for row in calls])
        self.assertNotIn("cursor", calls[0][1])
        self.assertEqual("next-page", calls[1][1]["cursor"])
        self.assertFalse(observed["automatic_retry"])
        self.assertFalse(observed["consistent_snapshot_cursor_verified"])

    def test_empty_and_incomplete_results_are_not_non_acceptance(self):
        for rows in ([], [record()]):
            call, calls = self.pages([{"data": rows, "nextCursor": None}])
            observed = pending_receipts(call, THREAD, [attempt(), attempt(SECOND)])
            self.assertEqual("unconfirmed", observed["outcome"])
            self.assertFalse(observed["automatic_retry"])
            self.assertEqual(1, len(calls))

    def test_empty_intermediate_page_is_followed_until_explicit_end(self):
        call, calls = self.pages([{"data": [], "nextCursor": "second"}, {"data": [record()], "nextCursor": None}])
        self.assertEqual("matched_pending", pending_receipts(call, THREAD, [attempt()])["outcome"])
        self.assertEqual(2, len(calls))

    def test_duplicate_client_or_native_identity_across_pages_is_rejected(self):
        for item in (record(), record(attempt(SECOND))):
            call, calls = self.pages([{"data": [record()], "nextCursor": "next"}, {"data": [item], "nextCursor": None}])
            with self.subTest(item=item["clientUserMessageId"]), self.assertRaises(BindingError):
                pending_receipts(call, THREAD, [attempt(), attempt(SECOND)])

    def test_wrong_native_id_and_unowned_or_malformed_client_are_rejected(self):
        for changed in (dict(record(), id="other-native"), dict(record(), clientUserMessageId=SECOND),
                        dict(record(), clientUserMessageId=[])):
            call, calls = self.pages([{"data": [changed], "nextCursor": None}])
            with self.assertRaises(BindingError):
                pending_receipts(call, THREAD, [attempt()], {CLIENT: "native-queued-1"})

    def test_unknown_end_missing_data_and_repeated_or_bad_cursor_hold(self):
        for page in ({"data": []}, {"nextCursor": None}, {"data": {}, "nextCursor": None},
                     {"data": [], "nextCursor": ""}, {"data": [], "nextCursor": True}):
            call, calls = self.pages([page])
            with self.assertRaises(BindingError):
                pending_receipts(call, THREAD, [attempt()])
        call, calls = self.pages([{"data": [], "nextCursor": "loop"}]*2)
        with self.assertRaisesRegex(BindingError, "queue_cursor_invalid_or_repeated"):
            pending_receipts(call, THREAD, [attempt()])
        self.assertEqual(2, len(calls))

    def test_page_item_and_scope_bounds_stop_before_more_calls(self):
        call, calls = self.pages([{"data": [], "nextCursor": "one"}, {"data": [], "nextCursor": "two"}])
        with self.assertRaisesRegex(BindingError, "queue_page_limit"):
            pending_receipts(call, THREAD, [attempt()], max_pages=2)
        self.assertEqual(2, len(calls))
        for kwargs in ({"thread_id": SECOND}, {"max_pages": 0}, {"max_items": "1"}, {"attempts": [attempt(), attempt()]}):
            values = dict(call=call, thread_id=THREAD, attempts=[attempt()])
            with self.assertRaises(BindingError):
                pending_receipts(**dict(values, **kwargs))
        self.assertEqual(2, len(calls))
        call, calls = self.pages([{"data": [record(), record()], "nextCursor": None}])
        with self.assertRaises(BindingError):
            pending_receipts(call, THREAD, [attempt()], max_items=1)

    def test_timeout_is_not_retried_or_translated_to_empty(self):
        calls = []
        def timeout(method, params):
            calls.append(method)
            raise TimeoutError("owned fake transport")
        with self.assertRaises(TimeoutError):
            pending_receipts(timeout, THREAD, [attempt()])
        self.assertEqual(["thread/queue/list"], calls)


class QueueRPCScopeTests(unittest.TestCase):
    def setUp(self):
        self.rpc = QueueRPC.__new__(QueueRPC)
        self.rpc.project = Path("/owned-fixture")
        self.rpc.threads, self.rpc.attempts = {THREAD}, {CLIENT: attempt()}
        self.rpc.attempted_adds, self.rpc.deletions = set(), {"native-queued-1"}
        self.rpc.start_attempted, self.rpc.sequence = False, 1
        self.calls = []
        self.rpc._request = lambda method, params: self.calls.append((method, params)) or {}

    def test_forbidden_methods_never_reach_transport(self):
        for method in ("turn/start", "turn/steer", "thread/queue/start", "thread/list", "thread/shellCommand",
                       "account/login/start", "config/batchWrite", "thread/loaded/list"):
            with self.subTest(method=method), self.assertRaises(BindingError):
                self.rpc.call(method, {"threadId": THREAD})
        self.assertEqual([], self.calls)

    def test_unowned_thread_and_queue_delete_are_blocked(self):
        for method, params in (("thread/queue/list", {"threadId": SECOND, "limit": 1}),
                               ("thread/queue/delete", {"threadId": THREAD, "queuedSubmissionId": "other"}),
                               ("thread/resume", {"threadId": THREAD, "path": "/other"}),
                               ("thread/queue/list", {"threadId": THREAD, "limit": 50})):
            with self.assertRaises(BindingError):
                self.rpc.call(method, params)
        self.assertEqual([], self.calls)

    def test_add_barrier_is_set_before_transport_failure(self):
        def fail(method, params):
            self.calls.append(method)
            raise BindingError("owned_fake_eof")
        self.rpc._request = fail
        with self.assertRaisesRegex(BindingError, "owned_fake_eof"):
            self.rpc.call("thread/queue/add", attempt().params)
        with self.assertRaisesRegex(BindingError, "already_attempted"):
            self.rpc.call("thread/queue/add", attempt().params)
        self.assertEqual(["thread/queue/add"], self.calls)

    def test_changed_add_payload_is_blocked_before_write(self):
        changed = deepcopy(attempt().params)
        changed["input"][0]["text"] = "other"
        with self.assertRaises(BindingError):
            self.rpc.call("thread/queue/add", changed)
        self.assertEqual([], self.calls)

    def test_thread_creation_is_single_and_has_hooks_disabled(self):
        self.rpc.threads = set()
        params = self.rpc.start_params
        self.assertEqual({"features": {"hooks": False}}, params["config"])
        self.rpc.call("thread/start", params)
        with self.assertRaises(BindingError):
            self.rpc.call("thread/start", params)
        self.assertEqual(1, len(self.calls))

    def test_binding_requires_exact_provider_cwd_and_native_id(self):
        value = dict(thread={"id": THREAD}, modelProvider="wmux_phase0_no_model", model="wmux-fixture-no-model", cwd="/owned-fixture")
        self.assertEqual(THREAD, verify_thread(value, Path("/owned-fixture"), THREAD))
        for change in ({"thread": {"id": SECOND}}, {"cwd": "/other"}, {"modelProvider": "openai"}, {"model": "other"}):
            with self.assertRaises(BindingError):
                verify_thread(dict(value, **change), Path("/owned-fixture"), THREAD)


if __name__ == "__main__":
    unittest.main()
