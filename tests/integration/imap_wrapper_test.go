package integration

import (
	"fmt"
	"net"
	"strconv"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// loadWrapperEnv loads the shared dev environment through the suite's single
// loader, skipping when the file is absent so `go test ./...` stays green on a
// machine without the dev services.
func loadWrapperEnv(t *testing.T) {
	t.Helper()
	loadDevEnv(t)
}

// TestIMAPWrapperLogsInAllTestAccounts drives internal/imap against the provided
// mail server: it dials implicit TLS on 993, authenticates each of the three test
// accounts, and logs out.
func TestIMAPWrapperLogsInAllTestAccounts(t *testing.T) {
	loadWrapperEnv(t)

	host := devEnv("SQUARESPHERE_IMAP_HOST")
	if host == "" {
		t.Skip("SQUARESPHERE_IMAP_HOST not set")
	}
	port, err := strconv.Atoi(devEnv("SQUARESPHERE_IMAP_PORT"))
	if err != nil {
		t.Fatalf("SQUARESPHERE_IMAP_PORT: %v", err)
	}

	for i := range 3 {
		n := i + 1
		user := devEnv(fmt.Sprintf("SQUARESPHERE_TEST%d_USER", n))
		pass := devEnv(fmt.Sprintf("SQUARESPHERE_TEST%d_PASS", n))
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
