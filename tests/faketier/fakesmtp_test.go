// This file holds the SMTP half of the fake tier: a ~60-line in-memory go-smtp
// backend that advertises STARTTLS and AUTH (PLAIN with a LOGIN fallback),
// authenticates the one fake account, and records every accepted transaction so
// a test can assert the envelope and DATA the submission client produced.
package faketier

import (
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"
)

// recordedEnvelope is one transaction the fake SMTP server accepted.
type recordedEnvelope struct {
	From string
	Rcpt []string
	Data []byte
}

// fakeSMTP is a running in-process submission server. It records the
// transactions it accepts so a send test can inspect them.
type fakeSMTP struct {
	host string
	port int
	tls  *tls.Config

	mu        sync.Mutex
	envelopes []recordedEnvelope
}

// fakeSMTPBackend implements gosmtp.Backend and the AUTH surface its session
// exposes. It admits exactly the one fake account.
type fakeSMTPBackend struct {
	owner *fakeSMTP
}

func (b *fakeSMTPBackend) NewSession(*gosmtp.Conn) (gosmtp.Session, error) {
	return &fakeSMTPSession{owner: b.owner}, nil
}

// fakeSMTPSession implements gosmtp.Session plus AuthSession.
type fakeSMTPSession struct {
	owner  *fakeSMTP
	authed bool
	from   string
	rcpt   []string
}

func (s *fakeSMTPSession) AuthMechanisms() []string { return []string{"PLAIN", "LOGIN"} }

func (s *fakeSMTPSession) Auth(mech string) (sasl.Server, error) {
	switch strings.ToUpper(mech) {
	case "PLAIN":
		return sasl.NewPlainServer(func(_, user, pass string) error { return s.check(user, pass) }), nil
	case "LOGIN":
		return &loginSASL{session: s}, nil
	default:
		return nil, gosmtp.ErrAuthUnknownMechanism
	}
}

func (s *fakeSMTPSession) check(user, pass string) error {
	if user == fakeUser && pass == fakePass {
		s.authed = true
		return nil
	}
	return errors.New("invalid credentials")
}

func (s *fakeSMTPSession) Mail(from string, _ *gosmtp.MailOptions) error {
	if !s.authed {
		return gosmtp.ErrAuthRequired
	}
	s.from = from
	s.rcpt = nil
	return nil
}

func (s *fakeSMTPSession) Rcpt(to string, _ *gosmtp.RcptOptions) error {
	s.rcpt = append(s.rcpt, to)
	return nil
}

func (s *fakeSMTPSession) Data(r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.owner.mu.Lock()
	defer s.owner.mu.Unlock()
	s.owner.envelopes = append(s.owner.envelopes, recordedEnvelope{
		From: s.from,
		Rcpt: append([]string(nil), s.rcpt...),
		Data: data,
	})
	return nil
}

func (s *fakeSMTPSession) Reset()        {}
func (s *fakeSMTPSession) Logout() error { return nil }

// loginSASL is the server side of AUTH LOGIN, which go-sasl does not ship.
type loginSASL struct {
	session *fakeSMTPSession
	user    string
}

func (l *loginSASL) Next(response []byte) (challenge []byte, done bool, err error) {
	switch {
	case l.user == "" && len(response) > 0:
		l.user = string(response)
		return []byte("Password:"), false, nil
	case l.user == "":
		return []byte("Username:"), false, nil
	default:
		if err := l.session.check(l.user, string(response)); err != nil {
			return nil, false, err
		}
		return nil, true, nil
	}
}

// startFakeSMTP starts the in-process submission server over loopback STARTTLS
// and returns it. The server is closed when the test ends.
func startFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	serverTLS, clientTLS := selfSignedTLS(t)

	f := &fakeSMTP{tls: clientTLS}
	srv := gosmtp.NewServer(&fakeSMTPBackend{owner: f})
	srv.TLSConfig = serverTLS
	srv.Domain = "fake.test"
	srv.ErrorLog = log.New(io.Discard, "", 0)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port %q: %v", portStr, err)
	}
	f.host = host
	f.port = port
	return f
}

// recorded returns a copy of the transactions the server accepted.
func (f *fakeSMTP) recorded() []recordedEnvelope {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordedEnvelope(nil), f.envelopes...)
}
