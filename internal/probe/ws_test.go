package probe

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// serveOnce accepts one Unix socket client, completes (or corrupts) the
// handshake and hands the raw connection to handle.
func serveOnce(t *testing.T, badAccept bool, handle func(net.Conn, *bufio.Reader)) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "wmux-ws-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		request, err := http.ReadRequest(reader)
		if err != nil {
			return
		}
		sum := sha1.Sum([]byte(request.Header.Get("Sec-WebSocket-Key") + wsGUID))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		if badAccept {
			accept = "wrong"
		}
		io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+accept+"\r\n\r\n")
		handle(conn, reader)
	}()
	return socket
}

func serverFrame(final bool, opcode byte, payload []byte) []byte {
	first := opcode
	if final {
		first |= 0x80
	}
	frame := []byte{first}
	if len(payload) < 126 {
		frame = append(frame, byte(len(payload)))
	} else {
		frame = append(frame, 126)
		frame = binary.BigEndian.AppendUint16(frame, uint16(len(payload)))
	}
	return append(frame, payload...)
}

func readClientFrame(t *testing.T, reader *bufio.Reader) (byte, []byte) {
	t.Helper()
	head := make([]byte, 2)
	if _, err := io.ReadFull(reader, head); err != nil {
		t.Fatal(err)
	}
	if head[1]&0x80 == 0 {
		t.Fatal("client frame must be masked")
	}
	length := int(head[1] & 0x7f)
	if length == 126 {
		ext := make([]byte, 2)
		io.ReadFull(reader, ext)
		length = int(binary.BigEndian.Uint16(ext))
	}
	mask := make([]byte, 4)
	io.ReadFull(reader, mask)
	payload := make([]byte, length)
	io.ReadFull(reader, payload)
	for i := range payload {
		payload[i] ^= mask[i%4]
	}
	return head[0] & 0x0f, payload
}

func TestWebSocketFragmentsPingAndMasking(t *testing.T) {
	received := make(chan string, 2)
	socket := serveOnce(t, false, func(conn net.Conn, reader *bufio.Reader) {
		conn.Write(serverFrame(false, 0x1, []byte("한글 ")))
		conn.Write(serverFrame(true, 0x9, []byte("p")))
		conn.Write(serverFrame(true, 0x0, make([]byte, 200)))
		opcode, payload := readClientFrame(t, reader) // pong
		received <- string([]byte{opcode}) + string(payload)
		opcode, payload = readClientFrame(t, reader)
		received <- string([]byte{opcode}) + string(payload)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := dialUnixWebSocket(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	message, err := conn.ReadText(1024)
	if err != nil || len(message) != len("한글 ")+200 || string(message[:len("한글 ")]) != "한글 " {
		t.Fatalf("fragmented message: %v %d", err, len(message))
	}
	if err := conn.WriteText([]byte(`{"id":1}`)); err != nil {
		t.Fatal(err)
	}
	if pong := <-received; pong != "\x0ap" {
		t.Fatalf("pong = %q", pong)
	}
	if text := <-received; text != "\x01{\"id\":1}" {
		t.Fatalf("client text = %q", text)
	}
}

func TestWebSocketRejectsBadHandshakeAndOversizedMessage(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	socket := serveOnce(t, true, func(net.Conn, *bufio.Reader) {})
	if _, err := dialUnixWebSocket(ctx, socket); err == nil {
		t.Fatal("accepted a wrong Sec-WebSocket-Accept")
	}
	socket = serveOnce(t, false, func(conn net.Conn, _ *bufio.Reader) {
		conn.Write(serverFrame(true, 0x1, make([]byte, 300)))
		time.Sleep(100 * time.Millisecond)
	})
	conn, err := dialUnixWebSocket(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ReadText(100); err == nil || err.Error() != "frame_read_failed_or_oversized" {
		t.Fatalf("oversized: %v", err)
	}
}
