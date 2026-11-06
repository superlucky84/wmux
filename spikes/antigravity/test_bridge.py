import unittest
import tempfile
from pathlib import Path
from local_bridge import BridgeCallError, call, checked_trajectory, validate_request


class BridgeRequestTests(unittest.TestCase):
    def test_missing_socket_never_confirms_non_delivery_for_an_existing_dispatch(self):
        with tempfile.TemporaryDirectory() as directory:
            with self.assertRaises(BridgeCallError) as caught:
                call(Path(directory) / "missing.sock", "own", "send", dispatch_id="dispatch", prompt="fixture")
            self.assertEqual("unknown", caught.exception.delivery)
            self.assertIsNone(caught.exception.attempted)
            self.assertFalse(caught.exception.response["retry"])

    def test_native_response_must_match_owned_cascade(self):
        valid = {"trajectory": {"cascadeId": "own", "steps": []}}
        self.assertEqual(valid, checked_trajectory(valid, "own"))
        for value in ({"trajectory": {"cascadeId": "other", "steps": []}}, {"steps": []},
                      {"trajectory": {"cascadeId": "own", "steps": "unknown"}}):
            with self.assertRaises(ValueError):
                checked_trajectory(value, "own")
    def test_only_owned_conversation_and_pinned_single_delivery_are_allowed(self):
        owner = {"conversation_id": "own", "allowed_delivery": {"dispatch_id": "dispatch", "prompt": "fixture only"}}
        valid = {"op": "send", "conversation_id": "own", "dispatch_id": "dispatch", "prompt": "fixture only"}
        self.assertEqual("send", validate_request(valid, owner))
        for changed in (dict(valid, conversation_id="other"), dict(valid, prompt="other"), dict(valid, dispatch_id="other"),
                        dict(valid, method="SendUserCascadeMessage"), dict(valid, op="arbitrary-rpc")):
            with self.assertRaises(ValueError):
                validate_request(changed, owner)
        self.assertEqual("snapshot", validate_request({"op": "snapshot", "conversation_id": "own"}, owner))
        with self.assertRaises(ValueError):
            validate_request({"op": "snapshot", "conversation_id": "own", "method": "GetAllCascadeTrajectories"}, owner)


if __name__ == "__main__":
    unittest.main()
