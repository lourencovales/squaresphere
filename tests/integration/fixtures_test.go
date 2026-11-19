// This file verifies the dev fixture tooling in scripts/: that
// scripts/import-corpus.sh derives a deterministic, feature-complete corpus,
// that scripts/seed-mail.sh APPENDs it into one account's own folder
// idempotently, and that scripts/reset-mail.sh expunges it again. The folder is
// not INBOX: INBOX of the fixture account holds the capture fixture the
// screenshots are taken against, so the suite must be able to seed and reset
// without touching it. It runs against the provided
// mail server and skips cleanly when the shared dev environment (or python3,
// which the scripts use) is unavailable, so a plain `go test ./...` stays green
// on a machine without those services.
//
// It is deliberately self-contained: it does not call the loaders in
// dev_env_test.go/imap_wrapper_test.go, so those tickets stay independent.
package integration

import (
	"bytes"
	"cmp"
	"crypto/tls"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// fixturesEnvPath is the shared, uncommitted dev/test environment file. Only the
// path is referenced here; credential values never enter the repository.
const fixturesEnvPath = "/home/claude/webmail-dev/dev.env"

// fixturesFolder is the mailbox on the fixture account that holds this suite's
// corpus. It is deliberately not INBOX: INBOX of the fixture account holds the
// capture fixture (the same corpus, loaded by `scripts/seed-mail.sh test1`), so
// a suite that seeded and reset INBOX would destroy every screenshot's mail.
const fixturesFolder = "FixtureCorpus"

// corpusCases are the MIME shapes the fixture corpus must cover. Each message
// carries X-Corpus-Case: <case> so the coverage can be asserted on the server
// with an IMAP SEARCH HEADER.
var corpusCases = []string{
	"multipart-alternative",
	"malformed-base64",
	"rfc2047-subject",
	"missing-charset",
	"rfc822-attachment",
	"html-only",
	"empty-body",
}

// TestFixtureCorpusSeedAndReset exercises the fixture scripts end to end: it
// derives the corpus, checks it covers every required MIME case, seeds one
// account's own folder, asserts the folder's count matches the corpus, re-seeds
// to prove idempotency, then resets and asserts the fixture messages are
// expunged. INBOX is never one of the mailboxes it seeds or resets — see
// TestFixtureCorpusResetLeavesInboxCorpus for that guarantee.
func TestFixtureCorpusSeedAndReset(t *testing.T) {
	loadFixturesEnv(t)
	root := fixturesRepoRoot(t)

	corpusDir := t.TempDir()
	runFixtureScript(t, root, "import-corpus.sh", corpusDir)

	files, err := filepath.Glob(filepath.Join(corpusDir, "*.eml"))
	if err != nil {
		t.Fatalf("glob corpus: %v", err)
	}
	if len(files) < 40 {
		t.Fatalf("corpus has %d messages, want ~50", len(files))
	}

	covered := make(map[string]bool, len(corpusCases))
	for _, file := range files {
		covered[corpusCase(t, file)] = true
	}
	for _, want := range corpusCases {
		if !covered[want] {
			t.Errorf("corpus is missing the %q case", want)
		}
	}

	account := cmp.Or(os.Getenv("WEBMAIL_FIXTURE_ACCOUNT"), "test1")
	other := "test2"
	if account == "test2" {
		other = "test3"
	}

	// Start from a clean folder so the count equals the corpus size exactly.
	runFixtureScript(t, root, "reset-mail.sh", account, fixturesFolder)

	deleteFixtureFolder(t, account)
	c := dialFixturesAccount(t, account)
	if got := selectMailbox(t, c, fixturesFolder); got != 0 {
		t.Fatalf("%s has %d messages after reset, want 0", fixturesFolder, got)
	}

	// A second account must be untouched by seeding the first.
	otherClient := dialFixturesAccount(t, other)
	selectMailbox(t, otherClient, "INBOX")
	otherBefore := headerCount(t, otherClient, "X-Webmail-Corpus", "v1")

	runFixtureScript(t, root, "seed-mail.sh", account, fixturesFolder)

	if got := selectMailbox(t, c, fixturesFolder); int(got) != len(files) {
		t.Errorf("%s has %d messages after seed, want %d", fixturesFolder, got, len(files))
	}
	if got := headerCount(t, c, "X-Webmail-Corpus", "v1"); int(got) != len(files) {
		t.Errorf("fixture messages after seed = %d, want %d", got, len(files))
	}
	for _, want := range corpusCases {
		if got := headerCount(t, c, "X-Corpus-Case", want); got == 0 {
			t.Errorf("no message on the server for case %q", want)
		}
	}
	if got := headerCount(t, otherClient, "X-Webmail-Corpus", "v1"); got != otherBefore {
		t.Errorf("seeding %s changed the fixture count on %s from %d to %d", account, other, otherBefore, got)
	}

	// Re-running seed must not duplicate the corpus.
	runFixtureScript(t, root, "seed-mail.sh", account, fixturesFolder)
	if got := selectMailbox(t, c, fixturesFolder); int(got) != len(files) {
		t.Errorf("%s has %d messages after re-seeding, want %d (idempotent)", fixturesFolder, got, len(files))
	}

	runFixtureScript(t, root, "reset-mail.sh", account, fixturesFolder)
	if got := selectMailbox(t, c, fixturesFolder); got != 0 {
		t.Errorf("%s has %d messages after reset, want 0", fixturesFolder, got)
	}
}

// TestFixtureCorpusResetLeavesInboxCorpus is the regression test for the
// capture fixture dying to `go test ./...`. INBOX of the fixture account holds
// the corpus that every screenshot is taken against; the suite's own reset must
// therefore be scoped to its own folder and leave INBOX alone. Before the
// scripts took a mailbox argument, the reset below expunged INBOX and this test
// failed on the changed count.
func TestFixtureCorpusResetLeavesInboxCorpus(t *testing.T) {
	loadFixturesEnv(t)
	root := fixturesRepoRoot(t)

	corpusDir := t.TempDir()
	runFixtureScript(t, root, "import-corpus.sh", corpusDir)
	files, err := filepath.Glob(filepath.Join(corpusDir, "*.eml"))
	if err != nil {
		t.Fatalf("glob corpus: %v", err)
	}

	account := cmp.Or(os.Getenv("WEBMAIL_FIXTURE_ACCOUNT"), "test1")

	// This is the capture workflow: the corpus lives in INBOX.
	runFixtureScript(t, root, "seed-mail.sh", account)

	deleteFixtureFolder(t, account)
	c := dialFixturesAccount(t, account)
	before := selectMailbox(t, c, "INBOX")
	if int(before) < len(files) {
		t.Fatalf("INBOX has %d messages, want at least the %d-message corpus", before, len(files))
	}

	// Exactly what the suite runs, including its own folder argument.
	runFixtureScript(t, root, "reset-mail.sh", account, fixturesFolder)

	if got := selectMailbox(t, c, "INBOX"); got != before {
		t.Fatalf("resetting %q changed INBOX from %d to %d messages; the capture fixture must survive the suite",
			fixturesFolder, before, got)
	}
}

// loadFixturesEnv loads the shared dev environment through the suite's single
// loader. It skips when the file or the tools the scripts need are unavailable.
func loadFixturesEnv(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"bash", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s unavailable: %v", tool, err)
		}
	}
	loadDevEnv(t)
}

// fixturesRequireEnv returns the named variable, failing when it is empty.
func fixturesRequireEnv(t *testing.T, name string) string {
	t.Helper()
	if v := os.Getenv(name); v != "" {
		return v
	}
	t.Fatalf("dev environment is missing %s (check %s)", name, fixturesEnvPath)
	return ""
}

// fixturesRepoRoot walks up from this test file to the module root (the tree
// containing go.mod).
func fixturesRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve the test file path")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("go.mod not found above %s", filepath.Dir(file))
		}
		dir = parent
	}
}

// runFixtureScript runs one of the scripts in scripts/ from the repo root and
// fails the test with its combined output on error.
func runFixtureScript(t *testing.T, root, name string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), filepath.Join(root, "scripts", name), args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	t.Logf("%s %v: %s", name, args, strings.TrimSpace(string(out)))
}

// dialFixturesAccount opens an implicit-TLS IMAP connection and logs in as the
// named test account.
func dialFixturesAccount(t *testing.T, account string) *imapclient.Client {
	t.Helper()
	host := fixturesRequireEnv(t, "WEBMAIL_IMAP_HOST")
	port := fixturesRequireEnv(t, "WEBMAIL_IMAP_PORT")
	suffix := strings.TrimPrefix(account, "test")
	user := fixturesRequireEnv(t, "WEBMAIL_TEST"+suffix+"_USER")
	pass := fixturesRequireEnv(t, "WEBMAIL_TEST"+suffix+"_PASS")

	addr := net.JoinHostPort(host, port)
	c, err := imapclient.DialTLS(addr, &imapclient.Options{
		TLSConfig: &tls.Config{ServerName: host},
		Dialer:    &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Fatalf("dial IMAP %s: %v", addr, err)
	}
	t.Cleanup(func() {
		if err := c.Logout().Wait(); err != nil {
			t.Logf("logout %s: %v", account, err)
		}
	})
	if err := c.Login(user, pass).Wait(); err != nil {
		t.Fatalf("login %s: %v", account, err)
	}
	return c
}

// deleteFixtureFolder registers cleanup that removes the suite's folder over its
// own connection (removeMailbox unselects before deleting), so test1's folder
// list after a run is the one the capture fixture documents. A cleanup that
// cannot remove it is logged rather than failed: a stale empty folder is a
// cosmetic leak, not a fixture defect.
func deleteFixtureFolder(t *testing.T, account string) {
	t.Helper()
	host := fixturesRequireEnv(t, "WEBMAIL_IMAP_HOST")
	port, err := strconv.Atoi(fixturesRequireEnv(t, "WEBMAIL_IMAP_PORT"))
	if err != nil {
		t.Fatalf("WEBMAIL_IMAP_PORT: %v", err)
	}
	suffix := strings.TrimPrefix(account, "test")
	user := fixturesRequireEnv(t, "WEBMAIL_TEST"+suffix+"_USER")
	pass := fixturesRequireEnv(t, "WEBMAIL_TEST"+suffix+"_PASS")
	t.Cleanup(func() { removeMailbox(t, host, port, user, pass, fixturesFolder) })
}

// selectMailbox selects the named mailbox and returns its message count
// (EXISTS). headerCount searches whatever this last selected.
func selectMailbox(t *testing.T, c *imapclient.Client, name string) uint32 {
	t.Helper()
	data, err := c.Select(name, nil).Wait()
	if err != nil {
		t.Fatalf("SELECT %s: %v", name, err)
	}
	return data.NumMessages
}

// headerCount returns how many messages in the selected mailbox match the given
// header field.
func headerCount(t *testing.T, c *imapclient.Client, key, value string) uint32 {
	t.Helper()
	criteria := &imap.SearchCriteria{
		Header: []imap.SearchCriteriaHeaderField{{Key: key, Value: value}},
	}
	data, err := c.Search(criteria, &imap.SearchOptions{ReturnCount: true}).Wait()
	if err != nil {
		t.Fatalf("SEARCH HEADER %s %s: %v", key, value, err)
	}
	return data.Count
}

// corpusCase reads the X-Corpus-Case header out of one corpus message file.
func corpusCase(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	head, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	for line := range bytes.SplitSeq(head, []byte("\r\n")) {
		if value, ok := bytes.CutPrefix(line, []byte("X-Corpus-Case: ")); ok {
			return string(value)
		}
	}
	t.Fatalf("%s: no X-Corpus-Case header", path)
	return ""
}
