import copy
import hashlib
import unittest
import uuid

from permission_approval import reconcile_approved_peer
from reconcile import ProbeFailure


class ApprovalBindingTests(unittest.TestCase):
    def setUp(self):
        self.sid = str(uuid.uuid4())
        self.original_token = "WMUX_APPROVED_ABCDEF1234"
        self.peer_token = "WMUX_AFTER_PERMISSION_ABCDEF5678"
        self.dispatch = str(uuid.uuid4())
        ids = [str(uuid.uuid4()) for _ in range(6)]

        def row(index, kind, content):
            return {"sessionId": self.sid, "uuid": ids[index], "parentUuid": ids[index - 1] if index else None,
                    "type": kind, "message": {"role": kind, "content": content}}

        original = row(0, "user", "Use /usr/bin/true once. Reply with " + self.original_token)
        original["turnPosition"] = {"turnIndex": 1}
        call = row(1, "assistant", [{"type": "tool_use", "name": "Bash", "id": "owned-tool", "input": {"command": "/usr/bin/true"}}])
        result = row(2, "user", [{"type": "tool_result", "tool_use_id": "owned-tool", "content": "", "is_error": False}])
        reply = row(3, "assistant", [{"type": "text", "text": self.original_token}])
        reply["message"].update(id="original-reply", stop_reason="end_turn")
        peer = row(4, "user", "Reply with " + self.peer_token)
        peer.update(origin={"kind": "peer", "from": "wmux-phase0", "msg_id": self.dispatch, "verifiedPeerPid": 42},
                    turnPosition={"turnIndex": 2})
        peer_reply = row(5, "assistant", [{"type": "text", "text": self.peer_token}])
        peer_reply["message"].update(id="peer-reply", stop_reason="end_turn")
        self.rows = [original, call, result, reply, peer, peer_reply]
        self.report = {"fixture_session_id": self.sid, "model_calls": 2, "fixture_stopped": True,
                       "checks": {"permission_approval": {"input_uuid": ids[0], "native_tool_use_id": "owned-tool",
                                                          "one_time_yes_verified": True},
                                  "peer_permission": {"dispatch_id": self.dispatch, "sender_pid": 42,
                                                      "permission_preserved_after_send": True, "native_status_at_send": "waiting"}},
                       "events": [{"event": "PostToolUse", "session_id": self.sid, "tool_use_id": "owned-tool", "observed_ns": 10}]}
        for token, timestamp in ((self.original_token, 20), (self.peer_token, 30)):
            self.report["events"].append({"event": "Stop", "session_id": self.sid,
                                         "last_assistant_message_sha256": hashlib.sha256(token.encode()).hexdigest(),
                                         "observed_ns": timestamp})

    def test_success_requires_original_and_peer_separate_replies_and_stops_in_order(self):
        result = reconcile_approved_peer(self.report, self.rows)
        self.assertTrue(result["original_reply_and_stop_bound"])
        self.assertTrue(result["peer_reply_and_stop_bound"])
        self.assertEqual(2, result["ended_replies"])
        self.assertEqual("ineligible", result["automatic_delivery_for_waiting"])

    def test_wrong_command_cancelled_or_unbound_result_cannot_prove_original_success(self):
        mutations = [lambda rows: rows[1]["message"]["content"][0]["input"].update(command="/usr/bin/true; echo other"),
                     lambda rows: rows[1]["message"]["content"][0]["input"].update(run_in_background=True),
                     lambda rows: rows[2]["message"]["content"][0].update(is_error=True),
                     lambda rows: rows[2].update(parentUuid=rows[0]["uuid"]),
                     lambda rows: rows[1].update(parentUuid=rows[4]["uuid"])]
        for mutate in mutations:
            rows = copy.deepcopy(self.rows)
            mutate(rows)
            with self.assertRaises(ProbeFailure):
                reconcile_approved_peer(self.report, rows)

    def test_wrong_sender_turn_stop_or_order_is_rejected(self):
        rows = copy.deepcopy(self.rows)
        rows[4]["origin"]["verifiedPeerPid"] = 99
        with self.assertRaises(ProbeFailure):
            reconcile_approved_peer(self.report, rows)
        rows = copy.deepcopy(self.rows)
        rows[4]["turnPosition"]["turnIndex"] = 1
        with self.assertRaises(ProbeFailure):
            reconcile_approved_peer(self.report, rows)
        for change in (lambda r: r["events"].pop(1),
                       lambda r: r["events"].append(dict(r["events"][1])),
                       lambda r: r["events"].append({"event": "PostToolUse", "session_id": self.sid,
                                                     "tool_use_id": "unexpected-tool", "observed_ns": 11}),
                       lambda r: r["events"][1].update(observed_ns=40)):
            report = copy.deepcopy(self.report)
            change(report)
            with self.assertRaises(ProbeFailure):
                reconcile_approved_peer(report, self.rows)
        with self.assertRaises(ProbeFailure):
            reconcile_approved_peer(self.report, self.rows[:3] + [self.rows[4], self.rows[3], self.rows[5]])

    def test_absorbed_message_never_counts_as_separate_peer_completion(self):
        attachment = {"type": "attachment", "sessionId": self.sid, "uuid": str(uuid.uuid4()),
                      "parentUuid": self.rows[2]["uuid"], "attachment": {"type": "queued_command",
                          "prompt": "Reply with " + self.peer_token,
                          "source_uuid": str(uuid.uuid4()), "delivery_id": str(uuid.uuid4()),
                          "origin": copy.deepcopy(self.rows[4]["origin"])}}
        rows = copy.deepcopy(self.rows[:3]) + [attachment, copy.deepcopy(self.rows[3])]
        rows[-1]["parentUuid"] = attachment["uuid"]
        result = reconcile_approved_peer(self.report, rows)
        self.assertEqual("absorbed_mid_turn", result["delivery"])
        self.assertTrue(result["original_reply_and_stop_bound"])
        self.assertFalse(result["peer_reply_and_stop_bound"])
        self.assertEqual(1, result["ended_replies"])
        rows[-1]["message"]["content"][0]["text"] = self.peer_token
        result = reconcile_approved_peer(self.report, rows)
        self.assertFalse(result["original_reply_and_stop_bound"])
        self.assertTrue(result["absorbed_reply_bound_to_original_turn"])
        self.assertFalse(result["peer_reply_and_stop_bound"])
        self.assertEqual(1, result["ended_replies"])


if __name__ == "__main__":
    unittest.main()
