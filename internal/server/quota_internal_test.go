package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// fakeQuotaSource is a FolderSource that also implements the QuotaSource
// extension, so tests can drive the folder pane's quota states.
type fakeQuotaSource struct {
	fakeFolderSource
	quota imap.Quota
	err   error
}

func (f *fakeQuotaSource) Quota(_ context.Context, username, password string) (imap.Quota, error) {
	f.user, f.pass = username, password
	return f.quota, f.err
}

// TestFolderQuotaRendersUsageAndLimit covers the supported path: a STORAGE quota
// reaches the folder pane with the used/limit labels and the progress value.
func TestFolderQuotaRendersUsageAndLimit(t *testing.T) {
	src := &fakeQuotaSource{
		fakeFolderSource: fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}},
		quota:            imap.Quota{Used: 1024, Limit: 2048, Available: true},
	}
	s := folderTestServer(t, src)

	body := renderMail(t, s, "/mail", false)

	for _, want := range []string{
		`class="folder-quota"`,
		`1.0 KB of 2.0 KB used`,
		`<progress class="quota-bar" max="100" value="50"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("mail page missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Quota unavailable") {
		t.Errorf("mail page shows the unavailable state for an available quota:\n%s", body)
	}
	// The phone hides an unavailable quota's segment, so the state is only
	// marked on the element when there is nothing to show; an available quota
	// must not carry the modifier or the phone would drop the meter too.
	if strings.Contains(body, "folder-quota--unavailable") {
		t.Errorf("mail page marks an available quota unavailable:\n%s", body)
	}
}

// TestFolderQuotaUnavailableWithoutStorage covers a server that advertises
// QUOTA but reports no STORAGE resource: the pane degrades to the unavailable
// notice rather than showing a zero quota.
func TestFolderQuotaUnavailableWithoutStorage(t *testing.T) {
	src := &fakeQuotaSource{
		fakeFolderSource: fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}},
		quota:            imap.Quota{},
	}
	s := folderTestServer(t, src)

	body := renderMail(t, s, "/mail", false)

	if !strings.Contains(body, `class="folder-quota folder-quota--unavailable"`) {
		t.Errorf("mail page is missing the unavailable quota's modifier, which is what the phone hides:\n%s", body)
	}
	if !strings.Contains(body, "Quota unavailable") {
		t.Errorf("mail page missing the unavailable quota notice:\n%s", body)
	}
	if strings.Contains(body, `class="quota-usage"`) {
		t.Errorf("mail page shows a usage label for an unavailable quota:\n%s", body)
	}
}

// TestFolderQuotaErrorDoesNotFailFolderLoad pins the non-fatal contract: a
// quota command that fails logs and falls back to the unavailable state, while
// the folder tree still renders and the page stays a 200.
func TestFolderQuotaErrorDoesNotFailFolderLoad(t *testing.T) {
	src := &fakeQuotaSource{
		fakeFolderSource: fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}},
		err:              errors.New("imap: quota root INBOX: boom"),
	}
	s := folderTestServer(t, src)

	body := renderMail(t, s, "/mail", false)

	if !strings.Contains(body, "Quota unavailable") {
		t.Errorf("mail page missing the unavailable quota notice after a quota error:\n%s", body)
	}
	if !strings.Contains(body, `>INBOX<`) {
		t.Errorf("folder tree did not render despite the quota error:\n%s", body)
	}
}

// TestFolderQuotaUnavailableWithoutQuotaSource covers a source that only lists
// folders: the pane still renders the unavailable state, so the page works
// before (or without) a quota-capable source.
func TestFolderQuotaUnavailableWithoutQuotaSource(t *testing.T) {
	s := folderTestServer(t, &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}})

	body := renderMail(t, s, "/mail", false)

	if !strings.Contains(body, "Quota unavailable") {
		t.Errorf("mail page missing the unavailable quota notice without a QuotaSource:\n%s", body)
	}
}

// TestQuotaViewPercentClamps pins the progress calculation: the used fraction
// is capped to 0..100 and a non-positive limit reports 0.
func TestQuotaViewPercentClamps(t *testing.T) {
	tests := []struct {
		name string
		view QuotaView
		want int
	}{
		{"half", QuotaView{Used: 50, Limit: 100}, 50},
		{"over", QuotaView{Used: 150, Limit: 100}, 100},
		{"negative usage", QuotaView{Used: -5, Limit: 100}, 0},
		{"zero limit", QuotaView{Used: 10, Limit: 0}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.view.Percent(); got != tt.want {
				t.Errorf("Percent() = %d, want %d", got, tt.want)
			}
		})
	}
}
