import copy
import hashlib
import unittest

from reconcile import ProbeFailure, bound_terminal_stop, peer_queued_attachment, peer_receipt, terminal_reply


SID = "11111111-1111-4111-8111-111111111111"
DISPATCH = "22222222-2222-4222-8222-222222222222"
INPUT = "33333333-3333-4333-8333-333333333333"


def receipt():
    return {
        "sessionId": SID, "type": "user", "uuid": INPUT,
        "origin": {"kind": "peer", "from": "wmux-phase0", "msg_id": DISPATCH, "verifiedPeerPid": 42},
        "message": {"content": "fixture instruction"},
    }


class ReconciliationTests(unittest.TestCase):
    def test_peer_stop_never_completes_cancelled_original_input(self):
        original = {"sessionId": SID, "type": "user", "uuid": "original", "message": {"content": "cancelled work"}}
        peer = receipt()
        peer["parentUuid"] = "original"
        reply = {"sessionId": SID, "type": "assistant", "uuid": "reply", "parentUuid": INPUT,
                 "message": {"id": "native-peer-answer", "stop_reason": "end_turn", "content": "DONE"}}
        stop = {"session_id": SID, "event": "Stop", "last_assistant_message_sha256": hashlib.sha256(b"DONE").hexdigest()}
        rows = [original, peer, reply]
        self.assertIsNone(bound_terminal_stop(rows, [stop], SID, "original", "DONE"))
        self.assertEqual((reply, stop), bound_terminal_stop(rows, [stop], SID, INPUT, "DONE"))
        self.assertIsNone(bound_terminal_stop(rows, [dict(stop, session_id="other")], SID, INPUT, "DONE"))
        self.assertIsNone(bound_terminal_stop(rows, [dict(stop, event="StopFailure")], SID, INPUT, "DONE"))
        with self.assertRaisesRegex(ProbeFailure, "terminal_stop_ambiguous"):
            bound_terminal_stop(rows, [stop, stop], SID, INPUT, "DONE")

    def test_queued_peer_attachment_does_not_become_a_separate_user_receipt(self):
        item = {"sessionId": SID, "type": "attachment", "uuid": INPUT,
                "attachment": {"type": "queued_command", "source_uuid": INPUT, "delivery_id": DISPATCH,
                               "origin": receipt()["origin"]}}
        self.assertEqual(item, peer_queued_attachment([item], SID, DISPATCH, 42))
        self.assertIsNone(peer_receipt([item], SID, DISPATCH, 42))
        self.assertIsNone(peer_queued_attachment([item], "other", DISPATCH, 42))
        self.assertIsNone(peer_queued_attachment([item], SID, DISPATCH, 99))
        with self.assertRaisesRegex(ProbeFailure, "peer_attachment_ambiguous"):
            peer_queued_attachment([item, item], SID, DISPATCH, 42)
        broken = copy.deepcopy(item)
        broken["attachment"]["source_uuid"] = "invalid"
        with self.assertRaisesRegex(ProbeFailure, "peer_attachment_identity_invalid"):
            peer_queued_attachment([broken], SID, DISPATCH, 42)

    def test_native_receipt_uses_authenticated_origin_not_body_or_flat_id(self):
        original = receipt()
        self.assertEqual(peer_receipt([original], SID, DISPATCH, 42)["uuid"], INPUT)
        for field, value in [("kind", "human"), ("from", "other"), ("verifiedPeerPid", 99), ("msg_id", "other")]:
            changed = copy.deepcopy(original)
            changed["origin"][field] = value
            changed["message"]["content"] = DISPATCH
            changed["msg_id"] = DISPATCH
            self.assertIsNone(peer_receipt([changed], SID, DISPATCH, 42))
        self.assertIsNone(peer_receipt([original], "another-session", DISPATCH, 42))

    def test_ambiguous_or_unusable_receipts_do_not_confirm_acceptance(self):
        with self.assertRaisesRegex(ProbeFailure, "peer_receipt_ambiguous"):
            peer_receipt([receipt(), receipt()], SID, DISPATCH, 42)
        changed = receipt()
        changed["uuid"] = "unknown"
        with self.assertRaisesRegex(ProbeFailure, "peer_receipt_uuid_invalid"):
            peer_receipt([changed], SID, DISPATCH, 42)

    def test_terminal_reply_follows_attachment_parents_to_exact_input(self):
        attachment = {"sessionId": SID, "type": "attachment", "uuid": "attachment", "parentUuid": INPUT}
        reply = {"sessionId": SID, "type": "assistant", "uuid": "reply", "parentUuid": "attachment",
                 "message": {"id": "native-message", "stop_reason": "end_turn",
                             "content": [{"type": "thinking", "thinking": "private"},
                                         {"type": "text", "text": "DONE"}]}}
        entries = [receipt(), attachment, reply]
        self.assertEqual(terminal_reply(entries, SID, INPUT, "DONE")["uuid"], "reply")
        self.assertIsNone(terminal_reply(entries, SID, INPUT, "private"))
        for stop_reason in [None, "max_tokens", "tool_use"]:
            changed = copy.deepcopy(entries)
            changed[-1]["message"]["stop_reason"] = stop_reason
            self.assertIsNone(terminal_reply(changed, SID, INPUT, "DONE"))

    def test_other_input_broken_chain_cycle_and_other_session_cannot_complete_target(self):
        target = receipt()
        reply = {"sessionId": SID, "type": "assistant", "uuid": "reply", "parentUuid": INPUT,
                 "message": {"id": "native-message", "stop_reason": "end_turn",
                             "content": [{"type": "text", "text": "DONE"}]}}
        for middle in [
            {"sessionId": SID, "type": "user", "uuid": "middle", "parentUuid": INPUT},
            {"sessionId": SID, "type": "attachment", "uuid": "middle", "parentUuid": "missing"},
            {"sessionId": SID, "type": "attachment", "uuid": "middle", "parentUuid": "middle"},
            {"sessionId": "other", "type": "attachment", "uuid": "middle", "parentUuid": INPUT},
        ]:
            changed = copy.deepcopy(reply)
            changed["parentUuid"] = "middle"
            self.assertIsNone(terminal_reply([target, middle, changed], SID, INPUT, "DONE"))

    def test_linked_tool_result_preserves_input_but_unknown_or_mixed_result_does_not(self):
        call = {"sessionId": SID, "type": "assistant", "uuid": "call", "parentUuid": INPUT,
                "message": {"content": [{"type": "tool_use", "id": "tool-1", "name": "Read"}]}}
        result = {"sessionId": SID, "type": "user", "uuid": "result", "parentUuid": "call",
                  "message": {"content": [{"type": "tool_result", "tool_use_id": "tool-1", "is_error": True}]}}
        reply = {"sessionId": SID, "type": "assistant", "uuid": "reply", "parentUuid": "result",
                 "message": {"id": "native-message", "stop_reason": "end_turn", "content": "DONE"}}
        self.assertEqual("reply", terminal_reply([receipt(), call, result, reply], SID, INPUT, "DONE")["uuid"])
        wrong = copy.deepcopy(result)
        wrong["message"]["content"][0]["tool_use_id"] = "other-tool"
        self.assertIsNone(terminal_reply([receipt(), call, wrong, reply], SID, INPUT, "DONE"))
        mixed = copy.deepcopy(result)
        mixed["message"]["content"].append({"type": "text", "text": "a different user instruction"})
        self.assertIsNone(terminal_reply([receipt(), call, mixed, reply], SID, INPUT, "DONE"))


if __name__ == "__main__":
    unittest.main()
