import copy
import hashlib
import unittest

from cron_fixture import cron_gate, native_job_id, pending_cron_state, tool_exchange
from cron_replay import reconcile_cron
from reconcile import ProbeFailure


class CronFixtureTests(unittest.TestCase):
    def setUp(self):
        self.policy = {"phase": "create", "cron": "7 3 8 11 *", "prompt_sha256": hashlib.sha256(b"owned fixture").hexdigest()}
        self.payload = {"tool_name": "CronCreate", "tool_input": {"cron": "7 3 8 11 *", "prompt": "owned fixture", "recurring": False}}

    def decision(self, payload, policy=None, first=True):
        return cron_gate(payload, self.policy if policy is None else policy, first)["hookSpecificOutput"]["permissionDecision"]

    def test_only_exact_first_nonrecurring_session_job_is_allowed(self):
        self.assertEqual("allow", self.decision(self.payload))
        self.assertEqual("deny", self.decision(self.payload, first=False))
        for fields in ({"cron": "* * * * *"}, {"prompt": "other"}, {"recurring": True},
                       {"durable": True}, {"durable": "false"}, {"other": "field"}):
            value = dict(self.payload, tool_input=dict(self.payload["tool_input"], **fields))
            self.assertEqual("deny", self.decision(value))
        self.assertEqual("deny", self.decision(dict(self.payload, tool_name="Bash")))

    def test_delete_requires_owned_native_id_cleanup_phase_and_first_attempt(self):
        policy = {"phase": "delete", "job_id": "a1b2c3d4"}
        valid = {"tool_name": "CronDelete", "tool_input": {"id": "a1b2c3d4"}}
        self.assertEqual("allow", self.decision(valid, policy))
        self.assertEqual("deny", self.decision(valid))
        self.assertEqual("deny", self.decision(valid, policy, first=False))
        self.assertEqual("deny", self.decision(dict(valid, tool_input={"id": "other-id"}), policy))
        self.assertEqual("deny", self.decision(self.payload, policy))

    def test_job_id_must_come_from_one_owned_tool_result(self):
        self.assertEqual(("a1b2c3d4", "structured_owned_tool_result"), native_job_id({"toolUseResult": {"id": "a1b2c3d4"}}))
        result = {"message": {"content": [{"type": "tool_result", "content": '{"job_id":"a1b2c3d4"}'}]}}
        self.assertEqual("a1b2c3d4", native_job_id(result)[0])
        result["message"]["content"][0]["content"] = "Created scheduled job a1b2c3d4"
        self.assertEqual(("a1b2c3d4", "single_hex_id_in_owned_tool_result"), native_job_id(result))
        for value in ({}, {"toolUseResult": {"id": "a1b2c3d4", "job_id": "b1b2c3d4"}},
                      {"message": {"content": [{"type": "tool_result", "content": "a1b2c3d4 b1b2c3d4"}]}}):
            with self.assertRaises(ProbeFailure):
                native_job_id(value)

    def test_missing_or_malformed_cron_count_never_means_empty(self):
        for value in ({}, {"session_crons_count": None}, {"session_crons_count": False},
                      {"session_crons_count": -1}, {"session_crons_count": "0"}):
            self.assertEqual("unknown", pending_cron_state(value))
        self.assertEqual("empty", pending_cron_state({"session_crons_count": 0}))
        self.assertEqual("pending", pending_cron_state({"session_crons_count": 1}))

    def test_successful_tool_result_must_belong_to_original_input_and_exact_tool_id(self):
        rows = [{"sessionId": "own", "uuid": "original", "type": "user"},
                {"sessionId": "own", "uuid": "call", "type": "assistant", "parentUuid": "original",
                 "message": {"content": [{"type": "tool_use", "name": "CronCreate", "id": "tool"}]}},
                {"sessionId": "own", "uuid": "result", "type": "user", "parentUuid": "call",
                 "message": {"content": [{"type": "tool_result", "tool_use_id": "tool", "is_error": False}]}}]
        events = [{"session_id": "own", "event": "PostToolUse", "tool_name": "CronCreate", "tool_use_id": "tool"}]
        self.assertIsNotNone(tool_exchange(rows, events, "own", "original", "CronCreate"))
        for mutate in (lambda r: r[2].update(parentUuid="original"),
                       lambda r: r[2]["message"]["content"][0].update(is_error=True),
                       lambda r: r.append(copy.deepcopy(r[2]))):
            changed = copy.deepcopy(rows)
            mutate(changed)
            with self.assertRaises(ProbeFailure):
                tool_exchange(changed, events, "own", "original", "CronCreate")
        self.assertIsNone(tool_exchange(rows, [], "own", "original", "CronCreate"))
        with self.assertRaises(ProbeFailure):
            tool_exchange(rows, events + [{"session_id": "own", "event": "PostToolUseFailure", "tool_use_id": "tool"}],
                          "own", "original", "CronCreate")

    def test_replay_preserves_pending_stop_and_rejects_wrong_cleanup_counts_or_stops(self):
        sid, job = "own", "a1b2c3d4"
        created, deleted = "WMUX_CRON_CREATED_AABBCCDDEEFF", "WMUX_CRON_DELETED_FFEEDDCCBBAA"
        prompt = 'Use CronCreate exactly once with cron "7 3 8 11 *", prompt "owned fixture", recurring=false. ' + created
        rows, events, checks = [], [], {}
        for phase, tool, token, text, value in (("created", "CronCreate", created, prompt, self.payload["tool_input"]),
                                               ("deleted", "CronDelete", deleted, "Delete owned cron. " + deleted, {"id": job})):
            user_id, call_id, result_id = phase + "-user", phase + "-call", phase + "-result"
            rows += [{"sessionId": sid, "uuid": user_id, "type": "user", "message": {"content": text}},
                     {"sessionId": sid, "uuid": call_id, "parentUuid": user_id, "type": "assistant",
                      "message": {"content": [{"type": "tool_use", "name": tool, "id": phase + "-tool", "input": value}]}},
                     {"sessionId": sid, "uuid": result_id, "parentUuid": call_id, "type": "user", "toolUseResult": {"id": job},
                      "message": {"content": [{"type": "tool_result", "tool_use_id": phase + "-tool", "is_error": False}]}},
                     {"sessionId": sid, "uuid": phase + "-reply", "parentUuid": result_id, "type": "assistant",
                      "message": {"id": phase + "-message", "stop_reason": "end_turn", "content": [{"type": "text", "text": token}]}}]
            offset = 10 if phase == "created" else 30
            events += [{"session_id": sid, "event": "PostToolUse", "tool_name": tool, "tool_use_id": phase + "-tool", "observed_ns": offset},
                       {"session_id": sid, "event": "Stop", "observed_ns": offset + 5,
                        "last_assistant_message_sha256": hashlib.sha256(token.encode()).hexdigest(),
                        "session_crons_count": 1 if phase == "created" else 0}]
            checks[phase] = {"input_uuid": user_id, "tool_use_id": phase + "-tool", "assistant_message_id": phase + "-message"}
        report = {"fixture_session_id": sid, "cron_removed": True, "fixture_stopped": True, "model_calls": 2,
                  "checks": checks, "events": events, "native_job_id": job, "cron": self.policy["cron"],
                  "fixture_target_local": "2026-11-08T03:07:00+09:00"}
        observed = reconcile_cron(report, rows)
        self.assertTrue(observed["first_response_ended_with_pending_cron"])
        self.assertFalse(observed["logical_business_completion_inferred"])
        self.assertEqual(2, observed["ended_replies"])
        for mutate in (lambda r: r["events"][1].update(session_crons_count=None),
                       lambda r: r["events"][3].update(session_crons_count=1),
                       lambda r: r["events"].append(copy.deepcopy(r["events"][1])),
                       lambda r: r.update(native_job_id="other-id")):
            changed = copy.deepcopy(report)
            mutate(changed)
            with self.assertRaises(ProbeFailure):
                reconcile_cron(changed, rows)


if __name__ == "__main__":
    unittest.main()
