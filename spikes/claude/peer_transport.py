"""Phase 0 socket write boundary; EOF never proves native acceptance."""
import socket
import subprocess

from reconcile import ProbeFailure


class PeerSendFailure(ProbeFailure):
    def __init__(self, reason, write_started):
        super().__init__(reason)
        self.write_started = write_started
        self.delivery = "delivery_unknown" if write_started else "not_sent"

    def observation(self):
        return {"reason": str(self), "write_started": self.write_started, "delivery": self.delivery,
                "native_acceptance_confirmed": False, "automatic_retry": False}


def send_peer_bytes(endpoint, payload, recheck, timeout=5):
    """One fresh attempt; recheck and sendall are separate operations, not a lock."""
    write_started = False
    try:
        if not isinstance(payload, bytes) or not payload or not 0 < timeout <= 5:
            raise ProbeFailure("peer_transport_arguments_invalid")
        recheck()
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as peer:
            peer.settimeout(timeout)
            peer.connect(endpoint)
            recheck()
            # sendall may write only a prefix before raising. Set this first.
            write_started = True
            peer.sendall(payload)
            peer.shutdown(socket.SHUT_WR)
            if peer.recv(4096):
                raise ProbeFailure("unexpected_peer_response")
        return {"write_started": True, "delivery": "delivery_unknown", "socket_eof_observed": True,
                "native_acceptance_confirmed": False, "automatic_retry": False}
    except (OSError, ValueError, subprocess.SubprocessError, ProbeFailure) as error:
        reason = str(error) if isinstance(error, ProbeFailure) else type(error).__name__
        raise PeerSendFailure(reason, write_started) from None
