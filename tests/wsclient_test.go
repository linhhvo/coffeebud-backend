package tests

// Minimal RFC 6455 client, standard library only. It speaks just enough of the
// protocol for CRASH-03: handshake, masked text/binary frames, and reading
// server frames. No dependency is added for testing.

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

type wsClient struct {
	conn   net.Conn
	reader *bufio.Reader
}

// dialWS upgrades to /ws with the session cookie. It returns the HTTP status
// so the caller can report a failed handshake instead of guessing.
func (a *testApp) dialWS(cookie *http.Cookie) (*wsClient, int) {
	return a.dialWSWithOrigin(cookie, os.Getenv("ALLOWED_ORIGIN"))
}

// dialWSWithOrigin sends an explicit Origin ("" omits the header). SEC-04
// needs to try a foreign origin with a valid cookie.
func (a *testApp) dialWSWithOrigin(cookie *http.Cookie, origin string) (*wsClient, int) {
	a.t.Helper()
	u, err := url.Parse(a.srv.URL)
	if err != nil {
		a.t.Fatalf("parse test server URL: %v", err)
	}
	conn, err := net.DialTimeout("tcp", u.Host, 10*time.Second)
	if err != nil {
		a.t.Fatalf("dial websocket: %v", err)
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		// Keeps a deliberately non-reading client from buffering forever in the
		// kernel, so CRASH-03 reaches the server's write path quickly.
		_ = tcp.SetReadBuffer(1024)
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		conn.Close()
		a.t.Fatalf("nonce: %v", err)
	}
	key := base64.StdEncoding.EncodeToString(nonce)

	var b strings.Builder
	fmt.Fprintf(&b, "GET /ws HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n", u.Host)
	fmt.Fprintf(&b, "Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", key)
	if cookie != nil {
		fmt.Fprintf(&b, "Cookie: %s=%s\r\n", cookie.Name, cookie.Value)
	}
	if origin != "" {
		fmt.Fprintf(&b, "Origin: %s\r\n", origin)
	}
	b.WriteString("\r\n")

	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(conn, b.String()); err != nil {
		conn.Close()
		a.t.Fatalf("websocket handshake write: %v", err)
	}
	br := bufio.NewReader(conn)
	tp := textproto.NewReader(br)
	statusLine, err := tp.ReadLine()
	if err != nil {
		conn.Close()
		a.t.Fatalf("websocket handshake read: %v", err)
	}
	fields := strings.SplitN(statusLine, " ", 3)
	if len(fields) < 2 {
		conn.Close()
		a.t.Fatalf("bad status line %q", statusLine)
	}
	status, err := strconv.Atoi(fields[1])
	if err != nil {
		conn.Close()
		a.t.Fatalf("bad status line %q", statusLine)
	}
	if _, err := tp.ReadMIMEHeader(); err != nil {
		conn.Close()
		a.t.Fatalf("websocket handshake headers: %v", err)
	}
	_ = conn.SetDeadline(time.Time{})
	if status != http.StatusSwitchingProtocols {
		conn.Close()
		return nil, status
	}
	return &wsClient{conn: conn, reader: br}, status
}

func (c *wsClient) close() {
	_ = c.conn.Close()
}

// writeFrame sends one masked client frame. Clients must mask (RFC 6455 5.3).
func (c *wsClient) writeFrame(opcode byte, payload []byte) error {
	header := make([]byte, 0, 14)
	header = append(header, 0x80|opcode) // FIN + opcode
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, 0x80|byte(n))
	case n <= 65535:
		header = append(header, 0x80|126, 0, 0)
		binary.BigEndian.PutUint16(header[len(header)-2:], uint16(n))
	default:
		header = append(header, 0x80|127, 0, 0, 0, 0, 0, 0, 0, 0)
		binary.BigEndian.PutUint64(header[len(header)-8:], uint64(n))
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	header = append(header, mask[:]...)
	frame := make([]byte, len(header)+n)
	copy(frame, header)
	for i := 0; i < n; i++ {
		frame[len(header)+i] = payload[i] ^ mask[i%4]
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := c.conn.Write(frame)
	return err
}

// readFrame reads one frame, unmasking if needed. opcode 0x8 is close.
func (c *wsClient) readFrame(timeout time.Duration) (byte, []byte, error) {
	_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
	var h [2]byte
	if _, err := io.ReadFull(c.reader, h[:]); err != nil {
		return 0, nil, err
	}
	opcode := h[0] & 0x0f
	masked := h[1]&0x80 != 0
	n := uint64(h[1] & 0x7f)
	switch n {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.reader, ext[:]); err != nil {
			return 0, nil, err
		}
		n = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.reader, ext[:]); err != nil {
			return 0, nil, err
		}
		n = binary.BigEndian.Uint64(ext[:])
	}
	if n > 8<<20 {
		return 0, nil, fmt.Errorf("frame too large: %d bytes", n)
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.reader, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(c.reader, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return opcode, payload, nil
}

// expectClose waits for the server to close the connection.
func (c *wsClient) expectClose(t *testing.T, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			t.Fatalf("websocket did not close within %s", timeout)
		}
		op, _, err := c.readFrame(left)
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				t.Fatalf("websocket did not close within %s", timeout)
			}
			return // EOF or reset both mean the connection is gone
		}
		if op == 0x8 {
			return
		}
	}
}

// readText returns the next text frame (the server's event JSON).
func (c *wsClient) readText(t *testing.T, timeout time.Duration) []byte {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			t.Fatalf("no text frame within %s", timeout)
		}
		op, payload, err := c.readFrame(left)
		if err != nil {
			t.Fatalf("websocket read: %v", err)
		}
		switch op {
		case 0x1:
			return payload
		case 0x8:
			t.Fatalf("websocket closed while waiting for an event: %q", payload)
		}
	}
}

// expectNoText fails if any event frame arrives within d (used to prove a
// failed request emits no success events).
func (c *wsClient) expectNoText(t *testing.T, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return
		}
		op, payload, err := c.readFrame(left)
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				return
			}
			t.Fatalf("websocket read: %v", err)
		}
		if op == 0x1 {
			t.Fatalf("unexpected event after a failed request: %s", payload)
		}
	}
}
