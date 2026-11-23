import copy
import unittest
import uuid

from claude_peer_resume_probe import ProbeFailure, observe_receipt, text_hash, verify_restored_receipt


class PeerResumeTest(unittest.TestCase):
    def setUp(self):
        self.sid, self.user, self.parent, self.reply, self.dispatch = (str(uuid.uuid4()) for _ in range(5))
        self.marker = "owned-peer-marker"
        self.sent = "<cross-session-message>" + self.marker + "</cross-session-message>"
        self.native = self.sent + "\n<native-metadata />"
        self.answer = "fixed reply"
        self.message_id = "msg_local"
        self.rows = [
            {"type": "user", "sessionId": self.sid, "uuid": self.user,
             "origin": {"kind": "peer", "from": "wmux-phase0", "msg_id": self.dispatch, "verifiedPeerPid": 42},
             "message": {"content": [{"type": "text", "text": self.native}]}},
            {"type": "system", "sessionId": self.sid, "uuid": self.parent, "parentUuid": self.user},
            {"type": "assistant", "sessionId": self.sid, "uuid": self.reply, "parentUuid": self.parent,
             "message": {"id": self.message_id, "stop_reason": "end_turn", "content": self.answer}},
        ]

    def observe(self, rows):
        return observe_receipt(rows, self.sid, self.dispatch, 42, self.sent, self.marker,
                               self.answer, self.message_id, {})

    def test_native_metadata_and_indirect_parent_can_be_retained(self):
        original = self.observe(self.rows)
        self.assertEqual(original["input_sha256"], text_hash(self.native))
        self.assertEqual(original["reply_parent_uuid"], self.parent)
        restored = copy.deepcopy(self.rows)
        restored += [{"type": "system", "sessionId": self.sid, "uuid": str(uuid.uuid4())}]
        verify_restored_receipt(original, self.observe(restored))

    def test_changed_session_dispatch_or_sender_cannot_match(self):
        for target, field in ((None, "sessionId"), ("origin", "msg_id"), ("origin", "verifiedPeerPid")):
            with self.subTest(field=field):
                different = copy.deepcopy(self.rows)
                row = different[0][target] if target else different[0]
                row[field] = str(uuid.uuid4())
                self.assertIsNone(self.observe(different))

    def test_duplicate_receipt_is_ambiguous(self):
        with self.assertRaisesRegex(ProbeFailure, "peer_receipt_ambiguous"):
            self.observe(self.rows + [copy.deepcopy(self.rows[0])])

    def test_marker_alone_does_not_match_sent_text(self):
        self.rows[0]["message"]["content"] = self.marker
        with self.assertRaisesRegex(ProbeFailure, "peer_receipt_content_or_id_changed"):
            self.observe(self.rows)

    def test_duplicate_marker_is_rejected(self):
        self.rows[0]["message"]["content"] = self.native + self.marker
        with self.assertRaisesRegex(ProbeFailure, "peer_receipt_content_or_id_changed"):
            self.observe(self.rows)

    def test_metadata_drift_changes_native_input_hash(self):
        original = self.observe(self.rows)
        self.rows[0]["message"]["content"] = self.native + " changed metadata"
        with self.assertRaisesRegex(ProbeFailure, "restored_peer_receipt_or_reply_changed"):
            verify_restored_receipt(original, self.observe(self.rows))

    def test_different_native_user_uuid_is_detected_even_with_same_origin(self):
        original = self.observe(self.rows)
        new_user = str(uuid.uuid4())
        self.rows[0]["uuid"] = self.rows[1]["parentUuid"] = new_user
        with self.assertRaisesRegex(ProbeFailure, "restored_peer_receipt_or_reply_changed"):
            verify_restored_receipt(original, self.observe(self.rows))

    def test_unbound_reply_cannot_complete_comparison(self):
        original = self.observe(self.rows)
        self.rows[1]["parentUuid"] = str(uuid.uuid4())
        with self.assertRaisesRegex(ProbeFailure, "restored_peer_receipt_or_reply_absent"):
            verify_restored_receipt(original, self.observe(self.rows))

    def test_unexpected_response_message_id_is_rejected(self):
        self.rows[2]["message"]["id"] = "msg_different"
        with self.assertRaisesRegex(ProbeFailure, "peer_reply_binding_changed"):
            self.observe(self.rows)

    def test_changed_answer_uuid_is_detected_after_resume(self):
        original = self.observe(self.rows)
        self.rows[2]["uuid"] = str(uuid.uuid4())
        with self.assertRaisesRegex(ProbeFailure, "restored_peer_receipt_or_reply_changed"):
            verify_restored_receipt(original, self.observe(self.rows))


if __name__ == "__main__":
    unittest.main()
