import unittest
from unittest.mock import MagicMock, patch

from peer_transport import PeerSendFailure, send_peer_bytes
from reconcile import ProbeFailure


class PeerWriteBoundaryTests(unittest.TestCase):
    def test_initial_hold_never_opens_a_socket(self):
        with patch("peer_transport.socket.socket") as socket_factory:
            def waiting():
                raise ProbeFailure("fixture_waiting")
            with self.assertRaises(PeerSendFailure) as caught:
                send_peer_bytes("owned.sock", b"synthetic", waiting)
        socket_factory.assert_not_called()
        self.assertFalse(caught.exception.write_started)
        self.assertEqual("not_sent", caught.exception.delivery)

    def test_connect_failure_cannot_have_written_this_fresh_attempt(self):
        peer = MagicMock()
        peer.connect.side_effect = FileNotFoundError()
        with patch("peer_transport.socket.socket") as factory:
            factory.return_value.__enter__.return_value = peer
            with self.assertRaises(PeerSendFailure) as caught:
                send_peer_bytes("owned.sock", b"synthetic", lambda: None)
        peer.sendall.assert_not_called()
        self.assertEqual("not_sent", caught.exception.delivery)
        self.assertFalse(caught.exception.write_started)

    def test_partial_write_failure_is_unknown_and_never_retried(self):
        peer, checks, prefixes = MagicMock(), [], []
        def partial_write(data):
            prefixes.append(data[:4])
            raise BrokenPipeError()
        peer.sendall.side_effect = partial_write
        with patch("peer_transport.socket.socket") as factory:
            factory.return_value.__enter__.return_value = peer
            with self.assertRaises(PeerSendFailure) as caught:
                send_peer_bytes("owned.sock", b"synthetic", lambda: checks.append(True))
        self.assertEqual(2, len(checks))
        self.assertEqual([b"synt"], prefixes)
        peer.sendall.assert_called_once()
        self.assertTrue(caught.exception.write_started)
        self.assertEqual("delivery_unknown", caught.exception.delivery)
        self.assertFalse(caught.exception.observation()["automatic_retry"])
        self.assertFalse(caught.exception.observation()["native_acceptance_confirmed"])


if __name__ == "__main__":
    unittest.main()
