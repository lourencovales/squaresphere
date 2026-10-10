package managesieve

import (
	"bufio"
	"encoding/base64"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// TestManagerCachesConnection proves the Manager reuses one authenticated
// connection across Do calls instead of dialling per request.
func TestManagerCachesConnection(t *testing.T) {
	h := startServer(t, testStore(), nil)
	m := NewManager(plainConfig(h))
	defer m.Close()

	for i := range 3 {
		err := m.Do(t.Context(), testUser, testPass, func(c Conn) error {
			_, err := c.ListScripts(t.Context())
			return err
		})
		if err != nil {
			t.Fatalf("do %d: %v", i, err)
		}
	}
	if got := h.dialCount(); got != 1 {
		t.Errorf("dial count = %d, want 1 (the connection must be reused)", got)
	}
}

// TestManagerReconnects proves a dead cached connection is replaced before the
// next command runs, so a client never sees a stale socket.
func TestManagerReconnects(t *testing.T) {
	h := startServer(t, testStore(), nil)
	m := NewManager(plainConfig(h))
	defer m.Close()

	if err := m.Do(t.Context(), testUser, testPass, func(c Conn) error {
		_, err := c.ListScripts(t.Context())
		return err
	}); err != nil {
		t.Fatalf("first do: %v", err)
	}

	// Drop the server-side socket; the client's next NOOP probe fails and the
	// Manager must dial again.
	h.dropLast()

	if err := m.Do(t.Context(), testUser, testPass, func(c Conn) error {
		_, err := c.ListScripts(t.Context())
		return err
	}); err != nil {
		t.Fatalf("do after drop: %v", err)
	}
	if got := h.dialCount(); got != 2 {
		t.Errorf("dial count = %d, want 2 (the dead connection must be replaced)", got)
	}
}

// TestManagerClosed proves Do refuses once the Manager is closed.
func TestManagerClosed(t *testing.T) {
	h := startServer(t, testStore(), nil)
	m := NewManager(plainConfig(h))
	if err := m.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	err := m.Do(t.Context(), testUser, testPass, func(Conn) error { return nil })
	if !errors.Is(err, ErrManagerClosed) {
		t.Errorf("do after close = %v, want ErrManagerClosed", err)
	}
}

// TestClientTransportErrorIsErrConn proves a socket read failure is reported as
// ErrConn, which the Manager keys reconnect on.
func TestClientTransportErrorIsErrConn(t *testing.T) {
	h := startServer(t, testStore(), nil)
	c, err := Dial(t.Context(), plainConfig(h), testUser, testPass)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	h.dropLast()
	if _, err := c.ListScripts(t.Context()); !errors.Is(err, ErrConn) {
		t.Errorf("list after drop = %v, want ErrConn", err)
	}
}

// TestLoginMechanism exercises the LOGIN SASL fallback against a scripted
// server: the migadu test server only implements PLAIN, so the LOGIN exchange
// is driven here at the wire level, with SASL-IR advertised so the username
// rides on the AUTHENTICATE line.
func TestLoginMechanism(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	done := make(chan error, 1)
	go func() {
		done <- serveLoginScript(ln)
	}()

	cfg := Config{
		Host:    "127.0.0.1",
		Port:    ln.Addr().(*net.TCPAddr).Port,
		TLSMode: TLSNone,
		Timeout: 5 * time.Second,
	}
	c, err := Dial(t.Context(), cfg, testUser, testPass)
	if err != nil {
		t.Fatalf("dial LOGIN: %v", err)
	}
	defer c.Close()

	if _, err := c.ListScripts(t.Context()); err != nil {
		t.Fatalf("list after LOGIN: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("scripted server: %v", err)
	}
}

// serveLoginScript accepts one connection and drives a ManageSieve exchange that
// advertises only LOGIN, verifying the client sends its username as the SASL
// initial response and the password after the Password: challenge.
func serveLoginScript(ln net.Listener) error {
	conn, err := ln.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	w := bufio.NewWriter(conn)
	r := bufio.NewReader(conn)
	write := func(s string) error {
		if _, err := w.WriteString(s + "\r\n"); err != nil {
			return err
		}
		return w.Flush()
	}

	if err := write(`"IMPLEMENTATION" "test"`); err != nil {
		return err
	}
	if err := write(`"SIEVE" "fileinto"`); err != nil {
		return err
	}
	if err := write(`"SASL" "LOGIN"`); err != nil {
		return err
	}
	if err := write(`"SASL-IR"`); err != nil {
		return err
	}
	if err := write(`OK "ready"`); err != nil {
		return err
	}

	line, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	mech, ir, ok := parseAuthenticate(strings.TrimSpace(line))
	if !ok || mech != "LOGIN" {
		return errors.New("expected AUTHENTICATE LOGIN, got: " + strings.TrimSpace(line))
	}
	if ir != testUser {
		return errors.New("initial response = " + ir + ", want " + testUser)
	}

	// Challenge for the password, matching go-sasl's LOGIN client expectation.
	if err := write(`"` + base64.StdEncoding.EncodeToString([]byte("Password:")) + `"`); err != nil {
		return err
	}
	resp, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	password, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.Trim(strings.TrimSpace(resp), `"`)))
	if err != nil {
		return err
	}
	if string(password) != testPass {
		return errors.New("password response mismatch")
	}
	if err := write(`OK "Authenticated"`); err != nil {
		return err
	}

	// One command exchange proves the client resumes reading after auth.
	if _, err := r.ReadString('\n'); err != nil {
		return err
	}
	return write("OK")
}

// parseAuthenticate parses `AUTHENTICATE "MECH" ["base64"]`, returning the
// mechanism and the decoded initial response.
func parseAuthenticate(line string) (mech, ir string, ok bool) {
	verb, rest, found := strings.Cut(line, " ")
	if !found || !strings.EqualFold(verb, "AUTHENTICATE") {
		return "", "", false
	}
	rest = strings.TrimSpace(rest)
	end := closingQuote(rest)
	if end < 0 {
		return "", "", false
	}
	mech = unquote(rest[:end+1])
	arg := strings.TrimSpace(rest[end+1:])
	if arg == "" {
		return mech, "", true
	}
	decoded, err := base64.StdEncoding.DecodeString(unquote(arg))
	if err != nil {
		return mech, "", false
	}
	return mech, string(decoded), true
}
