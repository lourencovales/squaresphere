package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// fakeMoveProbe is the MoveProbe seam stand-in: it reports the configured answer
// and records the account it was asked about, so a test can prove the list asks
// once per render with the session's credentials.
type fakeMoveProbe struct {
	available bool
	err       error

	calls    int
	username string
	password string
}

func (p *fakeMoveProbe) MoveAvailable(_ context.Context, username, password string) (bool, error) {
	p.calls++
	p.username, p.password = username, password
	if p.err != nil {
		return false, p.err
	}
	return p.available, nil
}

// moveProbeServer builds the real templates over a fake message store and the
// given MOVE probe.
func moveProbeServer(t *testing.T, store MessageStore, probe MoveProbe) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	return New(slog.New(slog.NewTextHandler(io.Discard, nil)), ren, nil,
		WithMessages(store), WithMoveProbe(probe))
}

// TestMessagePageReportsMoveAvailability proves the list model carries the
// server's MOVE capability: true when the server advertises RFC 6851, false when
// it does not, asked with the session account (D11 renders on this flag).
func TestMessagePageReportsMoveAvailability(t *testing.T) {
	for _, available := range []bool{true, false} {
		probe := &fakeMoveProbe{available: available}
		s := moveProbeServer(t, &fakeMessageStore{}, probe)

		page := s.messagePage(t.Context(), &AuthUser{ID: 7, Username: "test1@example.test", Password: "s3cret"},
			"INBOX", 1, listFilter{})
		if page.MoveAvailable != available {
			t.Errorf("MoveAvailable = %v, want %v", page.MoveAvailable, available)
		}
		if probe.calls != 1 {
			t.Errorf("probe calls = %d, want 1 per render", probe.calls)
		}
		if probe.username != "test1@example.test" || probe.password != "s3cret" {
			t.Errorf("probe asked for %q with password %q, want the session account", probe.username, probe.password)
		}
	}
}

// TestMessagePageMoveUnavailableWhenTheProbeFails proves a failed capability
// probe hides the move rather than failing the list: the page still renders and
// the failure is logged.
func TestMessagePageMoveUnavailableWhenTheProbeFails(t *testing.T) {
	probe := &fakeMoveProbe{err: errors.New("server is unreachable")}
	s := moveProbeServer(t, &fakeMessageStore{}, probe)

	page := s.messagePage(t.Context(), &AuthUser{ID: 7, Username: "test1@example.test", Password: "s3cret"},
		"INBOX", 1, listFilter{})
	if page.MoveAvailable {
		t.Error("MoveAvailable = true after a failed probe, want false")
	}
	if page.Error != "" {
		t.Errorf("page error = %q, want the list unaffected by the probe", page.Error)
	}
}

// TestMessagePageWithoutAProbeReportsNoMove proves a server built without a
// probe advertises no move at all, rather than guessing.
func TestMessagePageWithoutAProbeReportsNoMove(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{})

	page := s.messagePage(t.Context(), &AuthUser{ID: 7, Username: "test1@example.test"}, "INBOX", 1, listFilter{})
	if page.MoveAvailable {
		t.Error("MoveAvailable = true with no probe wired, want false")
	}
}

// TestMailPageMirrorsTheListMoveAvailability proves the page shell and the list
// agree: mailPage reads the flag from the list model it renders, so one render
// cannot show a move control the list did not offer.
func TestMailPageMirrorsTheListMoveAvailability(t *testing.T) {
	for _, available := range []bool{true, false} {
		page := mailPage{Messages: MessagePage{MoveAvailable: available}}
		if got := page.MoveAvailable(); got != available {
			t.Errorf("mailPage.MoveAvailable() = %v, want %v", got, available)
		}
	}
}

// TestMoveProbeFailureIsLogged proves the probe failure is visible in the log
// rather than silently degrading the page: an operator needs to know a server
// stopped answering CAPABILITY.
func TestMoveProbeFailureIsLogged(t *testing.T) {
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	var logs strings.Builder
	s := New(slog.New(slog.NewTextHandler(&logs, nil)), ren, nil,
		WithMessages(&fakeMessageStore{}),
		WithMoveProbe(&fakeMoveProbe{err: errors.New("server is unreachable")}))

	s.messagePage(t.Context(), &AuthUser{ID: 7, Username: "test1@example.test"}, "INBOX", 1, listFilter{})
	if got := logs.String(); !strings.Contains(got, "probe MOVE capability") {
		t.Errorf("logs = %q, want the probe failure logged", got)
	}
}
