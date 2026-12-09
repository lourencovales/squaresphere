package imap_test

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2/imapclient"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

func TestDialRejectsEmptyHost(t *testing.T) {
	_, err := imap.Dial(imap.Config{})
	if !errors.Is(err, imap.ErrDial) {
		t.Fatalf("Dial(empty host) error = %v, want errors.Is(err, imap.ErrDial)", err)
	}
}

func TestDialUnreachablePort(t *testing.T) {
	// Reserve a port by listening, then close it so the dial is refused.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	ln.Close()
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}

	_, err = imap.Dial(imap.Config{Host: host, Port: port})
	if !errors.Is(err, imap.ErrDial) {
		t.Fatalf("Dial(refused port) error = %v, want errors.Is(err, imap.ErrDial)", err)
	}
}

func TestWordDecoderDecodesLegacyCharset(t *testing.T) {
	decoded, err := imap.WordDecoder().DecodeHeader("=?ISO-8859-1?Q?Andr=E9?= Pirard")
	if err != nil {
		t.Fatalf("DecodeHeader: %v", err)
	}
	if want := "André Pirard"; decoded != want {
		t.Errorf("DecodeHeader = %q, want %q", decoded, want)
	}
}

func TestLoginAndLogout(t *testing.T) {
	host, port := startFakeIMAP(t, "alice", "s3cret")

	c, err := imap.Dial(imap.Config{
		Host:      host,
		Port:      port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	if err := c.Login("alice", "s3cret"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if err := c.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
}

func TestUnilateralDataHandlerReceivesExists(t *testing.T) {
	fired := make(chan uint32, 1)
	handler := &imapclient.UnilateralDataHandler{
		Mailbox: func(data *imapclient.UnilateralDataMailbox) {
			if data.NumMessages != nil {
				select {
				case fired <- *data.NumMessages:
				default:
				}
			}
		},
	}

	// The fake server emits an untagged EXISTS right before completing LOGIN,
	// the same shape as a real server reporting mailbox growth.
	host, port := startFakeIMAPServer(t, "alice", "s3cret", "* 42 EXISTS")
	c, err := imap.Dial(imap.Config{
		Host:                  host,
		Port:                  port,
		TLSConfig:             &tls.Config{InsecureSkipVerify: true},
		UnilateralDataHandler: handler,
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()
	if err := c.Login("alice", "s3cret"); err != nil {
		t.Fatalf("Login: %v", err)
	}

	select {
	case n := <-fired:
		if n != 42 {
			t.Errorf("handler NumMessages = %d, want 42", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("UnilateralDataHandler.Mailbox was not invoked for the untagged EXISTS")
	}
}

// TestDialRequiresTLS13 pins the wrapper's TLS floor. A server that speaks only
// up to TLS 1.2 must be refused: the wrapper sets MinVersion to 1.3, so a revert
// to Go's default would negotiate 1.2 against this server and connect.
func TestDialRequiresTLS13(t *testing.T) {
	serverTLS := selfSignedTLSConfig(t)
	serverTLS.MaxVersion = tls.VersionTLS12
	host, port := startFakeIMAPServerWithTLS(t, serverTLS, "alice", "s3cret", "")

	_, err := imap.Dial(imap.Config{
		Host:      host,
		Port:      port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	})
	if !errors.Is(err, imap.ErrDial) {
		t.Fatalf("Dial(server limited to TLS 1.2) error = %v, want errors.Is(err, imap.ErrDial)", err)
	}
}

func TestLoginBadCredentials(t *testing.T) {
	host, port := startFakeIMAP(t, "alice", "s3cret")

	c, err := imap.Dial(imap.Config{
		Host:      host,
		Port:      port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()

	err = c.Login("alice", "wrong")
	if !errors.Is(err, imap.ErrAuth) {
		t.Fatalf("Login(bad password) error = %v, want errors.Is(err, imap.ErrAuth)", err)
	}
	if errors.Is(err, imap.ErrDial) {
		t.Errorf("Login(bad password) error = %v also matches ErrDial; a server rejection must not masquerade as a transport failure", err)
	}
}

// startFakeIMAP starts a minimal TLS IMAP server on a loopback port and returns
// its host and port. It speaks just enough IMAP for the wrapper tests: greeting,
// LOGIN (accepting wantUser/wantPass), CAPABILITY and LOGOUT. It serves
// connections until the test ends.
func startFakeIMAP(t *testing.T, wantUser, wantPass string) (string, int) {
	return startFakeIMAPServer(t, wantUser, wantPass, "")
}

// startFakeIMAPServer is startFakeIMAP with an extra untagged response written
// immediately before the successful LOGIN completion, so a test can drive the
// unilateral-data handler with a real unsolicited update. An empty loginUntagged
// adds nothing.
func startFakeIMAPServer(t *testing.T, wantUser, wantPass, loginUntagged string) (string, int) {
	t.Helper()
	return startFakeIMAPServerWithTLS(t, selfSignedTLSConfig(t), wantUser, wantPass, loginUntagged)
}

// startFakeIMAPServerWithTLS is startFakeIMAPServer with an explicit server TLS
// config, so a test can constrain the versions the fake server accepts.
func startFakeIMAPServerWithTLS(t *testing.T, serverTLS *tls.Config, wantUser, wantPass, loginUntagged string) (string, int) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })

	tlsLn := tls.NewListener(ln, serverTLS)
	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				return // listener closed at test cleanup
			}
			go serveFakeIMAP(conn, wantUser, wantPass, loginUntagged)
		}
	}()

	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return host, port
}

// serveFakeIMAP answers one connection's commands. It follows the tag the
// client sent so both success and failure command completions are well formed.
func serveFakeIMAP(conn net.Conn, wantUser, wantPass, loginUntagged string) {
	defer conn.Close()

	if _, err := conn.Write([]byte("* OK [CAPABILITY IMAP4rev1] fake ready\r\n")); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		tag, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		command, args, _ := strings.Cut(rest, " ")

		var reply string
		switch strings.ToUpper(command) {
		case "CAPABILITY":
			reply = fmt.Sprintf("* CAPABILITY IMAP4rev1\r\n%s OK CAPABILITY completed\r\n", tag)
		case "LOGIN":
			user, pass := parseLoginArgs(args)
			if user == wantUser && pass == wantPass {
				if loginUntagged != "" {
					reply = loginUntagged + "\r\n"
				}
				reply += fmt.Sprintf("%s OK LOGIN completed\r\n", tag)
			} else {
				reply = fmt.Sprintf("%s NO [AUTHENTICATIONFAILED] Authentication failed\r\n", tag)
			}
		case "LOGOUT":
			fmt.Fprintf(conn, "* BYE Logging out\r\n%s OK LOGOUT completed\r\n", tag)
			return
		default:
			reply = fmt.Sprintf("%s OK completed\r\n", tag)
		}
		if _, err := conn.Write([]byte(reply)); err != nil {
			return
		}
	}
}

// parseLoginArgs extracts the username and password from LOGIN arguments such
// as `"alice" "s3cret"`. The test credentials never contain spaces.
func parseLoginArgs(args string) (user, pass string) {
	fields := strings.Fields(args)
	if len(fields) < 2 {
		return "", ""
	}
	return strings.Trim(fields[0], `"`), strings.Trim(fields[1], `"`)
}

// selfSignedTLSConfig mints a short-lived self-signed certificate for 127.0.0.1
// so the fake server can complete a TLS handshake in tests.
func selfSignedTLSConfig(t *testing.T) *tls.Config {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
}
