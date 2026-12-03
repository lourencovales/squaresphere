package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// refusingDeleteServer answers every delete POST with 200 and an error page,
// which is what the app does when it refuses a write: the status carries no
// information, only the re-rendered page does.
func refusingDeleteServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		switch r.URL.Path {
		case "/contacts/delete":
			_, _ = w.Write([]byte(`<ul><li class="contact-row"><span class="contact-name">spike-contact-keep</span></li></ul>
<p class="contacts-error">The contact could not be deleted.</p>`))
		case "/calendar/delete":
			_, _ = w.Write([]byte(`<p class="calendar-error">The event could not be deleted.</p>`))
		case "/filters/delete":
			_, _ = w.Write([]byte(`<p class="filters-error">The script could not be deleted.</p>`))
		case "/settings/identities/delete":
			_, _ = w.Write([]byte(`<p class="settings-error">The identity could not be deleted.</p>`))
		default:
			_, _ = w.Write([]byte(`<p class="contacts-notice">Deleted.</p>`))
		}
	}))
}

func TestRemoveTreatsA200WithAnErrorAsAFailure(t *testing.T) {
	t.Parallel()
	server := refusingDeleteServer(t)
	defer server.Close()

	c := newSweepClient(server.URL)
	found := sweepFound{
		contacts:   []string{"/contacts/c1"},
		events:     []sweepEvent{{title: "spike-event-a", path: "/calendar/events/e1"}},
		filters:    []string{"spike-filter-a"},
		identities: []sweepIdentity{{id: "i1", name: "spike-identity-a"}},
	}

	problems := c.remove(t.Context(), found)
	if len(problems) != 4 {
		t.Fatalf("remove() reported %d problems, want one per refused delete: %v", len(problems), problems)
	}
	for _, want := range []string{
		`delete contact "/contacts/c1": The contact could not be deleted.`,
		`delete event "spike-event-a": The event could not be deleted.`,
		`delete filter script "spike-filter-a": The script could not be deleted.`,
		`delete identity "spike-identity-a": The identity could not be deleted.`,
	} {
		if !slices.Contains(problems, want) {
			t.Errorf("remove() did not report %q; got %v", want, problems)
		}
	}
}

func TestRemoveReportsNoProblemWhenThePageCarriesNoError(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<p class="contacts-notice">Deleted.</p>`))
	}))
	defer server.Close()

	c := newSweepClient(server.URL)
	problems := c.remove(t.Context(), sweepFound{contacts: []string{"/contacts/c1"}})
	if len(problems) != 0 {
		t.Fatalf("remove() reported %v for a clean delete response, want nothing", problems)
	}
}

func TestSweepVerdictFailsTheRunAndNamesTheLeftover(t *testing.T) {
	t.Parallel()
	left := sweepFound{
		contacts:   []string{"/contacts/c1"},
		events:     []sweepEvent{{title: "spike-grid-9", path: "/calendar/events/e9"}},
		filters:    []string{"spike-filter-9"},
		identities: []sweepIdentity{{id: "i9", name: "spike-identity-9"}},
	}
	result := sweepResult{
		contacts:  2,
		left:      left.count(),
		leftovers: left.leftovers(),
		problems: []string{`1 probe rows still listed after the sweep: ` +
			strings.Join(left.leftovers(), ", ")},
	}

	status, evidence := result.checkVerdict()
	if status != "FAIL" {
		t.Fatalf("checkVerdict() status = %q, want FAIL for a sweep that left rows behind", status)
	}
	for _, want := range []string{`contact "/contacts/c1"`, `event "spike-grid-9"`,
		`filter script "spike-filter-9"`, `identity "spike-identity-9"`} {
		if !strings.Contains(evidence, want) {
			t.Errorf("checkVerdict() evidence does not name %s: %s", want, evidence)
		}
	}
	if !strings.Contains(evidence, "removed 2 contacts") {
		t.Errorf("checkVerdict() evidence does not say what was removed: %s", evidence)
	}
}

func TestSweepVerdictPassesWhenNothingIsLeft(t *testing.T) {
	t.Parallel()
	status, evidence := sweepResult{contacts: 3}.checkVerdict()
	if status != "PASS" {
		t.Fatalf("checkVerdict() status = %q, want PASS: %s", status, evidence)
	}
	want := "removed 3 contacts, 0 events, 0 filter scripts, 0 identities; verified 0 probe rows left"
	if evidence != want {
		t.Errorf("checkVerdict() evidence = %q, want %q", evidence, want)
	}
}
