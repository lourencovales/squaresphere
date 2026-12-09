// This file drives a real send round-trip against the provided submission
// server: it builds a message with the compose writer, submits it over SMTP
// with the session credentials, and asserts it lands in the recipient account's
// INBOX over IMAP, then expunges it again. It skips cleanly when the shared dev
// environment is unavailable, so `go test ./...` stays green without those
// services. It is deliberately self-contained: it does not call the helpers in
// login_test.go or compose_test.go.
package integration

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"net"
	"net/mail"
	"strconv"
	"testing"
	"time"

	imapv2 "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
	"git.assilvestrar.club/lourenco/squaresphere/internal/smtp"
)

// sendPollInterval and sendPollTimeout bound how long the test waits for the
// submission server to deliver to the recipient INBOX. Local delivery is
// normally sub-second; the poll absorbs a slow queue without flaking.
const (
	sendPollInterval = 500 * time.Millisecond
	sendPollTimeout  = 30 * time.Second
)

// TestSendRoundTrip submits a message to the provided submission server and
// verifies it arrives in the recipient's INBOX. The message is self-addressed
// on the compose lane's account (test3) so it does not disturb another lane's
// fixtures, and it is expunged on the way out.
func TestSendRoundTrip(t *testing.T) {
	loadDevEnv(t)

	user := requireEnv(t, "SQUARESPHERE_TEST3_USER")
	pass := requireEnv(t, "SQUARESPHERE_TEST3_PASS")
	smtpHost := requireEnv(t, "SQUARESPHERE_SMTP_HOST")
	smtpPort := requireEnv(t, "SQUARESPHERE_SMTP_PORT")
	imapHost := requireEnv(t, "SQUARESPHERE_IMAP_HOST")
	imapPort := requireEnv(t, "SQUARESPHERE_IMAP_PORT")

	// A unique subject lets the verification search find exactly this message
	// even if the mailbox already holds mail from another test.
	subject := fmt.Sprintf("webmail-send-itest-%d", time.Now().UnixNano())
	body := "send round-trip body " + subject

	recipient, err := mail.ParseAddress(user)
	if err != nil {
		t.Fatalf("parse test account address %q: %v", user, err)
	}
	msg := &compose.Message{
		From:    []*mail.Address{recipient},
		To:      []*mail.Address{recipient},
		Subject: subject,
		Date:    time.Now(),
		Text:    body,
		Headers: []compose.HeaderField{
			{Key: "Message-ID", Value: fmt.Sprintf("<%s@assilvestrar.club>", subject)},
		},
	}
	var raw bytes.Buffer
	if err := compose.Write(&raw, msg); err != nil {
		t.Fatalf("compose message: %v", err)
	}

	port, err := strconv.Atoi(smtpPort)
	if err != nil {
		t.Fatalf("SQUARESPHERE_SMTP_PORT: %v", err)
	}
	client := smtp.NewClient(smtp.Config{
		Host:        smtpHost,
		Port:        port,
		TLSMode:     "starttls",
		DialTimeout: 10 * time.Second,
		Timeout:     30 * time.Second,
	})
	if err := client.Send(t.Context(), user, pass, &smtp.Message{
		From:       user,
		Recipients: []string{user},
		Data:       raw.Bytes(),
	}); err != nil {
		t.Fatalf("Send %s: %v", subject, err)
	}

	imapPortNum, err := strconv.Atoi(imapPort)
	if err != nil {
		t.Fatalf("SQUARESPHERE_IMAP_PORT: %v", err)
	}
	c := dialSendIMAP(t, imapHost, imapPortNum, user, pass)
	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		t.Fatalf("SELECT INBOX: %v", err)
	}

	uids := waitForMessage(t, c, subject)
	if len(uids) != 1 {
		t.Fatalf("INBOX holds %d messages for %q, want 1", len(uids), subject)
	}

	set := imapv2.UIDSetNum(uids...)
	if err := c.Store(set, &imapv2.StoreFlags{
		Op:     imapv2.StoreFlagsAdd,
		Flags:  []imapv2.Flag{imapv2.FlagDeleted},
		Silent: true,
	}, nil).Close(); err != nil {
		t.Errorf("mark test message deleted: %v", err)
	}
	if err := c.UIDExpunge(set).Close(); err != nil {
		t.Errorf("expunge test message: %v", err)
	}
}

// waitForMessage polls INBOX for the unique subject until it appears or the
// timeout elapses.
func waitForMessage(t *testing.T, c *imapclient.Client, subject string) []imapv2.UID {
	t.Helper()
	deadline := time.Now().Add(sendPollTimeout)
	for {
		data, err := c.UIDSearch(&imapv2.SearchCriteria{
			Header: []imapv2.SearchCriteriaHeaderField{{Key: "Subject", Value: subject}},
		}, nil).Wait()
		if err != nil {
			t.Fatalf("UID SEARCH Subject %q: %v", subject, err)
		}
		if uids := data.AllUIDs(); len(uids) > 0 {
			return uids
		}
		if time.Now().After(deadline) {
			t.Fatalf("message %q did not arrive in INBOX within %v", subject, sendPollTimeout)
		}
		time.Sleep(sendPollInterval)
	}
}

// dialSendIMAP opens an authenticated implicit-TLS IMAP connection.
func dialSendIMAP(t *testing.T, host string, port int, user, pass string) *imapclient.Client {
	t.Helper()
	c, err := imapclient.DialTLS(net.JoinHostPort(host, strconv.Itoa(port)), &imapclient.Options{
		TLSConfig: &tls.Config{ServerName: host},
		Dialer:    &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Fatalf("dial IMAP: %v", err)
	}
	t.Cleanup(func() {
		if err := c.Logout().Wait(); err != nil {
			t.Logf("logout: %v", err)
		}
	})
	if err := c.Login(user, pass).Wait(); err != nil {
		t.Fatalf("login %s: %v", user, err)
	}
	return c
}
