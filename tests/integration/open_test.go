// This file exercises the message-open path (internal/imap/open.go plus
// internal/mailparse) end to end against the provided mail server: it APPENDs a
// multipart/alternative message and an oversized text message into a scratch
// mailbox, opens each with one or two UID FETCHes, and asserts the decoded
// subject/body and the truncation flag.
//
// It is deliberately self-contained so the other integration tickets stay
// independent, and it skips cleanly when the shared dev environment file is
// absent. It uses the test3 lane (fixture tests use test1, sync uses test2).
package integration

import (
	"crypto/tls"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// openEnvPath is the shared, uncommitted dev/test environment file. Only the
// path is referenced here; credential values never enter the repository.
const openEnvPath = "/home/claude/webmail-dev/dev.env"

// openAccountSuffix is the provisioned test account lane this test owns.
const openAccountSuffix = "3"

// openMailbox is a scratch mailbox the test creates and removes.
const openMailbox = "OpenParseTest"

// openHugeBodyBytes is the size of the oversized body appended for the
// truncation assertion; it is well above the cap the test opens it with.
const openHugeBodyBytes = 3000

// openPartCap is the per-part cap the truncation case opens with.
const openPartCap int64 = 1024

// TestOpenMessageFetchAndParse opens a real corpus-shaped message and asserts
// the decoded subject and bodies, then opens an oversized message and asserts
// the fetch was capped and the truncation surfaced.
func TestOpenMessageFetchAndParse(t *testing.T) {
	host, port, user, pass := openAccountEnv(t)
	ctx := t.Context()

	seeder := openDial(t, host, port, user, pass)
	altUID, hugeUID := openSeedMailbox(t, seeder, openMailbox)
	t.Cleanup(func() { openRemoveMailbox(t, host, port, user, pass, openMailbox) })

	registry, err := imap.NewRegistry(imap.Config{Host: host, Port: port}, imap.RegistryOptions{
		Pool: imap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() {
		if err := registry.Close(); err != nil {
			t.Logf("registry close: %v", err)
		}
	})

	lease, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()
	if _, err := lease.Select(ctx, openMailbox); err != nil {
		t.Fatalf("Select %q: %v", openMailbox, err)
	}

	t.Run("multipart/alternative", func(t *testing.T) {
		opened, err := lease.OpenMessage(ctx, altUID, imap.OpenOptions{})
		if err != nil {
			t.Fatalf("OpenMessage: %v", err)
		}
		if got := opened.Message.Header.Subject; got != "Open parse alternative" {
			t.Errorf("Subject = %q, want the decoded subject", got)
		}
		if got := opened.Message.Plain; !strings.Contains(got, "Plain open body.") {
			t.Errorf("Plain = %q, want the text/plain alternative", got)
		}
		if got := opened.Message.HTML; !strings.Contains(got, "HTML open body") {
			t.Errorf("HTML = %q, want the raw text/html alternative", got)
		}
		if opened.Message.Truncated {
			t.Error("Truncated = true for a small alternative message")
		}
	})

	t.Run("oversized part is truncated", func(t *testing.T) {
		opened, err := lease.OpenMessage(ctx, hugeUID, imap.OpenOptions{MaxPartBytes: openPartCap})
		if err != nil {
			t.Fatalf("OpenMessage: %v", err)
		}
		if got := opened.Message.Header.Subject; got != "Open parse huge" {
			t.Errorf("Subject = %q, want the decoded subject", got)
		}
		if !opened.Message.Truncated || !opened.Message.PlainTruncated {
			t.Errorf("Truncated = %v / PlainTruncated = %v, want both true", opened.Message.Truncated, opened.Message.PlainTruncated)
		}
		if got := int64(len(opened.Message.Plain)); got != openPartCap {
			t.Errorf("len(Plain) = %d, want the %d-byte cap", got, openPartCap)
		}
	})
}

// openAccountEnv loads the shared dev environment and returns the IMAP host,
// port and the test3 lane's credentials, skipping when the file is absent.
func openAccountEnv(t *testing.T) (host string, port int, user, pass string) {
	t.Helper()
	openLoadEnv(t)

	host = os.Getenv("WEBMAIL_IMAP_HOST")
	if host == "" {
		t.Skip("WEBMAIL_IMAP_HOST not set")
	}
	p, err := strconv.Atoi(os.Getenv("WEBMAIL_IMAP_PORT"))
	if err != nil {
		t.Fatalf("WEBMAIL_IMAP_PORT: %v", err)
	}
	user = os.Getenv("WEBMAIL_TEST" + openAccountSuffix + "_USER")
	pass = os.Getenv("WEBMAIL_TEST" + openAccountSuffix + "_PASS")
	if user == "" || pass == "" {
		t.Fatalf("dev environment is missing credentials for test%s", openAccountSuffix)
	}
	return host, p, user, pass
}

// openLoadEnv loads the shared dev environment, setting only variables the
// caller has not already supplied. It skips the test when the file is absent.
func openLoadEnv(t *testing.T) {
	t.Helper()
	if os.Getenv("WEBMAIL_TEST1_USER") != "" {
		return
	}
	data, err := os.ReadFile(openEnvPath)
	if err != nil {
		t.Skipf("dev environment unavailable: %v (see docs/dev-environment.md)", err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		assignment, ok := strings.CutPrefix(strings.TrimSpace(line), "export ")
		if !ok {
			continue
		}
		name, value, ok := strings.Cut(assignment, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if _, exists := os.LookupEnv(name); !exists {
			t.Setenv(name, value)
		}
	}
}

// openDial opens an implicit-TLS IMAP connection and logs in.
func openDial(t *testing.T, host string, port int, user, pass string) *imapclient.Client {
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
		t.Fatalf("login: %v", err)
	}
	return c
}

// openSeedMailbox recreates the scratch mailbox and APPENDs the two test
// messages, returning their UIDs: the multipart/alternative message and the
// oversized text message.
func openSeedMailbox(t *testing.T, c *imapclient.Client, mailbox string) (alt, huge goimap.UID) {
	t.Helper()
	if err := c.Delete(mailbox).Wait(); err != nil {
		t.Logf("delete pre-existing %q: %v", mailbox, err)
	}
	if err := c.Create(mailbox, nil).Wait(); err != nil {
		t.Fatalf("create %q: %v", mailbox, err)
	}

	altRaw := openAlternativeMessage()
	hugeRaw := openHugeMessage(openHugeBodyBytes)
	return openAppend(t, c, mailbox, altRaw), openAppend(t, c, mailbox, hugeRaw)
}

// openAppend APPENDs one raw message and returns its UID.
func openAppend(t *testing.T, c *imapclient.Client, mailbox string, raw string) goimap.UID {
	t.Helper()
	cmd := c.Append(mailbox, int64(len(raw)), &goimap.AppendOptions{Time: time.Now()})
	if _, err := cmd.Write([]byte(raw)); err != nil {
		t.Fatalf("append write: %v", err)
	}
	if err := cmd.Close(); err != nil {
		t.Fatalf("append close: %v", err)
	}
	data, err := cmd.Wait()
	if err != nil {
		t.Fatalf("append wait: %v", err)
	}
	return data.UID
}

// openAlternativeMessage builds a deterministic multipart/alternative message.
func openAlternativeMessage() string {
	const boundary = "open-alt"
	headers := []string{
		"From: Open Fixture <fixture@webmail.test>",
		"To: Open Inbox <inbox@webmail.test>",
		"Subject: Open parse alternative",
		"Date: Tue, 06 Oct 2026 12:00:00 +0000",
		"Message-ID: <open-alt@webmail.test>",
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=\"" + boundary + "\"",
	}
	body := "--" + boundary + "\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 7bit\r\n\r\n" +
		"Plain open body.\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 7bit\r\n\r\n" +
		"<p>HTML open body</p>\r\n" +
		"--" + boundary + "--\r\n"
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + body
}

// openHugeMessage builds a single-part text/plain message whose body is size
// bytes long.
func openHugeMessage(size int) string {
	headers := []string{
		"From: Open Fixture <fixture@webmail.test>",
		"To: Open Inbox <inbox@webmail.test>",
		"Subject: Open parse huge",
		"Date: Tue, 06 Oct 2026 12:00:00 +0000",
		"Message-ID: <open-huge@webmail.test>",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: 8bit",
	}
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + strings.Repeat("x", size)
}

// openRemoveMailbox expunges the scratch mailbox's messages and deletes it,
// opening its own connection so it still runs if the test connection is gone.
func openRemoveMailbox(t *testing.T, host string, port int, user, pass, mailbox string) {
	t.Helper()
	c, err := imapclient.DialTLS(net.JoinHostPort(host, strconv.Itoa(port)), &imapclient.Options{
		TLSConfig: &tls.Config{ServerName: host},
		Dialer:    &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Logf("cleanup dial: %v", err)
		return
	}
	defer func() { _ = c.Close() }()
	if err := c.Login(user, pass).Wait(); err != nil {
		t.Logf("cleanup login: %v", err)
		return
	}
	if _, err := c.Select(mailbox, nil).Wait(); err != nil {
		t.Logf("cleanup select %q (already gone?): %v", mailbox, err)
		return
	}
	var all goimap.UIDSet
	all.AddRange(1, 0) // 1:* — every message
	if _, err := c.Store(all, &goimap.StoreFlags{Op: goimap.StoreFlagsAdd, Silent: true, Flags: []goimap.Flag{goimap.FlagDeleted}}, nil).Collect(); err != nil {
		t.Logf("cleanup store deleted: %v", err)
	}
	if _, err := c.UIDExpunge(all).Collect(); err != nil {
		t.Logf("cleanup expunge: %v", err)
	}
	if err := c.Unselect().Wait(); err != nil {
		t.Logf("cleanup unselect: %v", err)
	}
	if err := c.Delete(mailbox).Wait(); err != nil {
		t.Logf("cleanup delete %q: %v", mailbox, err)
	}
}
