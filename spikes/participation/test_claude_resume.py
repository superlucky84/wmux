from dataclasses import replace
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from binding import BindingError, PaneIdentity
from claude_resume_probe import is_no_response_placeholder, lifecycle_observed, owned_resume_arguments, owned_transcript_counts


class ClaudeResumeTests(unittest.TestCase):
    def setUp(self):
        self.sid = "11111111-2222-4333-8444-555555555555"
        self.pane = PaneIdentity("/tmp/owned.sock", 1, 2, 301, "server-start", "%0", 302, "pane-start", "/owned")

    def test_resume_accepts_only_current_fixture_canonical_id(self):
        self.assertEqual(owned_resume_arguments(self.sid, {self.sid}), ["--resume", self.sid])
        self.assertEqual(owned_resume_arguments(self.sid, {self.sid}, True), "/resume " + self.sid)
        for sid in (None, "", "latest", "other-session", self.sid.upper(), "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"):
            if sid == self.sid:
                continue
            with self.assertRaisesRegex(BindingError, "resume_id_not_created_in_owned_fixture"):
                owned_resume_arguments(sid, {self.sid})
        with self.assertRaises(BindingError):
            owned_resume_arguments(self.sid, set())

    def test_resume_hooks_require_current_cid_process_source_and_all_roles(self):
        rows = [{"event": "SessionStart", "source": "resume", "role": role, "pane_pid": self.pane.pid,
                 "process_started": self.pane.process_started, "session_id": self.sid,
                 "caller_descendant_verified": True} for role in ("existing", "wmux", "guard")]
        roles = ("existing", "wmux", "guard")
        self.assertTrue(lifecycle_observed(rows, self.pane, self.sid, "resume", roles))
        self.assertFalse(lifecycle_observed(rows[:-1], self.pane, self.sid, "resume", roles))
        self.assertFalse(lifecycle_observed(rows+rows, self.pane, self.sid, "resume", roles))
        self.assertFalse(lifecycle_observed(rows, replace(self.pane, pid=999), self.sid, "resume", roles))
        for key, value in (("source", "startup"), ("session_id", "other"), ("process_started", "other"),
                           ("caller_descendant_verified", False)):
            self.assertFalse(lifecycle_observed([{**row, key: value} for row in rows], self.pane, self.sid, "resume", roles))

    def test_unowned_id_cannot_even_enumerate_transcript_paths(self):
        with patch.object(Path, "glob") as paths:
            with self.assertRaises(BindingError):
                owned_transcript_counts(Path("/unused"), self.sid, set())
        paths.assert_not_called()

    def test_transcript_requires_unique_regular_owned_id_and_complete_records(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            project = root / "projects" / "owned"
            project.mkdir(parents=True)
            path = project / (self.sid + ".jsonl")
            path.write_text(json.dumps({"type":"user","sessionId":self.sid,"private":"never return"})+'\n')
            result = owned_transcript_counts(root,self.sid,{self.sid})
            self.assertEqual(result["user_records"],1)
            self.assertEqual(result["assistant_records"],0)
            self.assertNotIn("never return",json.dumps(result))
            for body in (b'{}',b'[]\n',b'{broken}\n',b'{"sessionId":"other"}\n'):
                path.write_bytes(body)
                with self.assertRaises((BindingError,ValueError)):
                    owned_transcript_counts(root,self.sid,{self.sid})
            path.write_bytes(b'{}\n')
            other = root / "projects" / "other"
            other.mkdir()
            (other/path.name).write_bytes(b'{}\n')
            with self.assertRaisesRegex(BindingError,"owned_transcript_missing_or_ambiguous"):
                owned_transcript_counts(root,self.sid,{self.sid})

    def test_transcript_symlink_is_not_followed(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            project = root / "projects" / "owned"
            project.mkdir(parents=True)
            target = root / "keep"
            target.write_bytes(b'{}\n')
            (project/(self.sid+'.jsonl')).symlink_to(target)
            with self.assertRaises(OSError):
                owned_transcript_counts(root,self.sid,{self.sid})
            self.assertEqual(target.read_bytes(),b'{}\n')

    def test_only_exact_zero_token_synthetic_no_response_is_excluded(self):
        row = {"type":"assistant", "isApiErrorMessage":False, "message":{
            "model":"<synthetic>","role":"assistant","type":"message","stop_reason":"stop_sequence",
            "content":[{"type":"text","text":"No response requested."}],
            "usage":{"input_tokens":0,"output_tokens":0,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,
                     "server_tool_use":{"web_search_requests":0,"web_fetch_requests":0}}}}
        self.assertTrue(is_no_response_placeholder(row))
        for key,value in (("model","real-model"),("content",[{"type":"text","text":"other"}]),
                          ("content",[{"type":"tool_use","name":"unexpected"}]),("role","user")):
            self.assertFalse(is_no_response_placeholder({**row,"message":{**row["message"],key:value}}))
        self.assertFalse(is_no_response_placeholder({**row,"isApiErrorMessage":True}))
        for value in (1,False,None):
            self.assertFalse(is_no_response_placeholder({**row,"message":{**row["message"],
                "usage":{**row["message"]["usage"],"input_tokens":value}}}))
        with tempfile.TemporaryDirectory() as temporary:
            root=Path(temporary);project=root/'projects'/'owned';project.mkdir(parents=True)
            (project/(self.sid+'.jsonl')).write_text(json.dumps(row)+'\n')
            counts=owned_transcript_counts(root,self.sid,{self.sid})
            self.assertEqual(counts['assistant_records'],1)
            self.assertEqual(counts['synthetic_no_response_records'],1)
            self.assertEqual(counts['model_or_unclassified_assistant_records'],0)


if __name__ == "__main__":
    unittest.main()
