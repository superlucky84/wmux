import io
import json
import os
from pathlib import Path
from types import SimpleNamespace
import unittest

from antigravity_acp_resume_probe import acp_request, session_resume_params
from binding import BindingError


CID = "0a89b40e-826d-4f04-9be4-9141781756e1"


class ACPResumeTest(unittest.TestCase):
    def request(self, *responses):
        read_fd, write_fd = os.pipe()
        notifications = []
        with os.fdopen(read_fd, "rb") as reader, io.BytesIO() as requests:
            with os.fdopen(write_fd, "wb") as writer:
                for response in responses:
                    writer.write(json.dumps(dict(response, jsonrpc="2.0")).encode() + b"\n")
            result = acp_request(SimpleNamespace(stdin=requests, stdout=reader), bytearray(), 2,
                                 "session/resume", {"sessionId": CID}, notifications, CID)
            return result, notifications, json.loads(requests.getvalue())

    def test_metadata_and_response_match_live_fixture_request(self):
        response, notifications, request = self.request(
            {"method": "session/update", "params": {"sessionId": CID, "update": {"sessionUpdate": "current_mode_update"}}},
            {"id": 2, "result": {}},
        )
        self.assertEqual(response["result"], {})
        self.assertEqual(notifications, ["current_mode_update"])
        self.assertEqual(request["method"], "session/resume")

    def test_different_cid_notification_is_rejected(self):
        with self.assertRaisesRegex(BindingError, "acp_unsolicited_or_unbound_message"):
            self.request({"method": "session/update", "params": {"sessionId": "other"}})

    def test_history_or_tool_updates_are_rejected(self):
        with self.assertRaisesRegex(BindingError, "acp_resume_non_metadata_update"):
            self.request({"method": "session/update", "params": {"sessionId": CID,
                         "update": {"sessionUpdate": "agent_message_chunk"}}})

    def test_unsupported_client_requests_are_rejected(self):
        with self.assertRaisesRegex(BindingError, "acp_unsolicited_or_unbound_message"):
            self.request({"id": 20, "method": "session/request_permission"})

    def test_mismatched_response_id_is_rejected(self):
        with self.assertRaisesRegex(BindingError, "acp_response_id_mismatch"):
            self.request({"id": 3, "result": {}})

    def test_exact_workspace_idle_status_is_required(self):
        project = Path("/private/tmp/project")
        status = {"conversation_id": CID, "session_id_matches": True, "agent_state": "idle",
                  "owned_process_chain": True, "project": str(project)}
        self.assertEqual(session_resume_params(status, project), {"sessionId": CID, "cwd": str(project), "mcpServers": []})
        for key, value in (("conversation_id", None), ("session_id_matches", False), ("agent_state", "working"),
                           ("owned_process_chain", False), ("project", "/different")):
            with self.subTest(key=key), self.assertRaisesRegex(BindingError, "owned_idle_cid_unverified"):
                session_resume_params(dict(status, **{key: value}), project)


if __name__ == "__main__":
    unittest.main()
