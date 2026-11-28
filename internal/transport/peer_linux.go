package transport

import (
	"net"

	"golang.org/x/sys/unix"
)

// peerOf reads the user ID and process ID of the process on the other end of a Unix socket.
func peerOf(conn *net.UnixConn) (Peer, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return Peer{}, err
	}
	peer, credErr := Peer{UID: -1}, error(nil)
	if err := raw.Control(func(fd uintptr) {
		var cred *unix.Ucred
		if cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED); credErr == nil {
			peer.UID, peer.PID = int(cred.Uid), int(cred.Pid)
		}
	}); err != nil {
		return Peer{}, err
	}
	return peer, credErr
}
