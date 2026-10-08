package integration

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// loadWrapperEnv loads the shared dev environment for the wrapper test, setting
// only variables the caller has not already supplied. It skips the test when the
// file is absent, so `go test ./...` stays green on a machine without the dev
// services. It parses the file directly rather than sharing dev_env_test.go's
// loader so this file stays self-contained.
func loadWrapperEnv(t *testing.T) {
	t.Helper()
	if os.Getenv("WEBMAIL_TEST1_USER") != "" {
		return
	}
	data, err := os.ReadFile(devEnvPath)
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

// TestIMAPWrapperLogsInAllTestAccounts drives internal/imap against the provided
// mail server: it dials implicit TLS on 993, authenticates each of the three test
// accounts, and logs out.
func TestIMAPWrapperLogsInAllTestAccounts(t *testing.T) {
	loadWrapperEnv(t)

	host := os.Getenv("WEBMAIL_IMAP_HOST")
	if host == "" {
		t.Skip("WEBMAIL_IMAP_HOST not set")
	}
	port, err := strconv.Atoi(os.Getenv("WEBMAIL_IMAP_PORT"))
	if err != nil {
		t.Fatalf("WEBMAIL_IMAP_PORT: %v", err)
	}

	for i := range 3 {
		n := i + 1
		user := os.Getenv(fmt.Sprintf("WEBMAIL_TEST%d_USER", n))
		pass := os.Getenv(fmt.Sprintf("WEBMAIL_TEST%d_PASS", n))
		if user == "" || pass == "" {
			t.Fatalf("dev environment is missing credentials for test%d", n)
		}

		t.Run(fmt.Sprintf("test%d", n), func(t *testing.T) {
			c, err := imap.Dial(imap.Config{
				Host:   host,
				Port:   port,
				Dialer: &net.Dialer{Timeout: 10 * time.Second},
			})
			if err != nil {
				t.Fatalf("dial %s:%d: %v", host, port, err)
			}
			if err := c.Login(user, pass); err != nil {
				c.Close()
				t.Fatalf("login %s: %v", user, err)
			}
			if err := c.Logout(); err != nil {
				t.Fatalf("logout %s: %v", user, err)
			}
		})
	}
}
