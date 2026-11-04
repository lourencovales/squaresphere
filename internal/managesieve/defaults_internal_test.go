package managesieve

import (
	"errors"
	"net"
	"testing"
	"time"
)

// TestConfigDefaults pins the fallbacks a zero Config gets, so a deployment that
// sets none of them still dials the standard port, mode and timeouts.
func TestConfigDefaults(t *testing.T) {
	var cfg Config
	if got := cfg.port(); got != DefaultPort {
		t.Errorf("port() = %d, want DefaultPort %d", got, DefaultPort)
	}
	if got := cfg.tlsMode(); got != TLSImplicit {
		t.Errorf("tlsMode() = %q, want %q", got, TLSImplicit)
	}
	if got := cfg.timeout(); got != defaultTimeout {
		t.Errorf("timeout() = %v, want %v", got, defaultTimeout)
	}
	d := cfg.dialer()
	if d == nil || d.Timeout != dialTimeout {
		t.Errorf("dialer() = %+v, want a dialer with the %v dial timeout", d, dialTimeout)
	}
}

// TestConfigOverridesAreKept proves an explicit setting wins over each default:
// a Config that names its port, mode, dialer and timeout must be used verbatim.
func TestConfigOverridesAreKept(t *testing.T) {
	dial := &net.Dialer{Timeout: 3 * time.Second}
	cfg := Config{Port: 14190, TLSMode: TLSStartTLS, Timeout: 7 * time.Second, Dialer: dial}

	if got := cfg.port(); got != 14190 {
		t.Errorf("port() = %d, want 14190", got)
	}
	if got := cfg.tlsMode(); got != TLSStartTLS {
		t.Errorf("tlsMode() = %q, want %q", got, TLSStartTLS)
	}
	if got := cfg.timeout(); got != 7*time.Second {
		t.Errorf("timeout() = %v, want 7s", got)
	}
	if got := cfg.dialer(); got != dial {
		t.Errorf("dialer() = %p, want the configured dialer %p", got, dial)
	}
}

// TestClosingQuoteFindsTheEndOfAQuotedString pins the parser the response
// reader relies on: escapes are skipped, an unescaped quote closes the string,
// and a string that never closes reports -1 rather than running off the end.
func TestClosingQuoteFindsTheEndOfAQuotedString(t *testing.T) {
	cases := map[string]int{
		`"simple" trailing`:       7,
		`"escaped \" quote" rest`: 17,
		`"back\\slash"`:           12,
		`"unterminated`:           -1,
		`"`:                       -1,
	}
	for s, want := range cases {
		if got := closingQuote(s); got != want {
			t.Errorf("closingQuote(%q) = %d, want %d", s, got, want)
		}
	}
}

// TestResponseErrorSeparatesServerRefusalsFromProtocolErrors proves a NO/BYE
// reply becomes the server's own message (shown verbatim to the user) while
// anything else is a protocol error, so a broken exchange is never reported as
// the user's script being refused.
func TestResponseErrorSeparatesServerRefusalsFromProtocolErrors(t *testing.T) {
	var serverErr *ServerError
	if err := responseError(`NO "unknown command"`); !errors.As(err, &serverErr) {
		t.Errorf("NO reply = %v, want *ServerError", err)
	} else if serverErr.Response != `NO "unknown command"` {
		t.Errorf("ServerError.Response = %q, want the reply verbatim", serverErr.Response)
	}
	if err := responseError(`BYE "shutting down"`); !errors.As(err, &serverErr) {
		t.Errorf("BYE reply = %v, want *ServerError", err)
	}

	err := responseError("OK but not a literal")
	if err == nil {
		t.Fatal("responseError(OK) = nil, want a protocol error")
	}
	if !errors.Is(err, ErrProtocol) {
		t.Errorf("responseError(OK) = %v, want ErrProtocol", err)
	}
}
