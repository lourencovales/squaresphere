package integration

import (
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/addressbook"
)

// TestCardDAVListSmoke probes the real CardDAV deployment named by
// WEBMAIL_CARDDAV_URL (or the config default when unset) with the test1
// account. It is the only check that runs go-webdav against the actual Radicale
// server rather than the in-process fake, so it surfaces an interop break the
// unit tests cannot. A List error is reported as a failure with the suspected
// cause spelled out: go-webdav v0.8 sends an empty <C:filter test="anyof"/>,
// which an RFC-strict server may reject.
//
// It skips with the rest of the suite when dev.env is absent (loadDevEnv).
func TestCardDAVListSmoke(t *testing.T) {
	loadDevEnv(t)
	endpoint := devEnv("SQUARESPHERE_CARDDAV_URL")
	if endpoint == "" {
		t.Skipf("SQUARESPHERE_CARDDAV_URL is not set; the DAV lanes run against the endpoint a deployment configures, never the build's placeholder default")
	}
	user := requireEnv(t, "SQUARESPHERE_TEST1_USER")
	pass := requireEnv(t, "SQUARESPHERE_TEST1_PASS")

	store := addressbook.NewFactory(endpoint).ForUser(user, pass)
	contacts, err := store.List(t.Context())
	if err != nil {
		t.Fatalf("CardDAV List against %s failed: %v\n"+
			"If the server is RFC-strict about CardDAV REPORT filters, go-webdav v0.8's "+
			"empty <C:filter test=\"anyof\"/> is rejected; the concrete workaround is to "+
			"query with a prop-filter (e.g. on FN) or fall back to PROPFIND + GET per resource.",
			endpoint, err)
	}
	t.Logf("CardDAV List against %s succeeded: %d contacts", endpoint, len(contacts))
}
