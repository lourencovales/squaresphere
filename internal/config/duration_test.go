package config_test

import (
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/config"
)

// TestDurationTextRoundTrip pins the TOML text form of Duration: it must marshal
// to Go's canonical duration string and unmarshal back to the same value, so a
// config file written by the app can be read by the app.
func TestDurationTextRoundTrip(t *testing.T) {
	d := config.Duration(90 * time.Minute)

	text, err := d.MarshalText()
	if err != nil {
		t.Fatalf("MarshalText: %v", err)
	}
	if got, want := string(text), "1h30m0s"; got != want {
		t.Errorf("MarshalText = %q, want %q", got, want)
	}
	if got := d.String(); got != "1h30m0s" {
		t.Errorf("String = %q, want %q", got, "1h30m0s")
	}
	if got := d.Std(); got != 90*time.Minute {
		t.Errorf("Std = %v, want %v", got, 90*time.Minute)
	}

	var back config.Duration
	if err := back.UnmarshalText(text); err != nil {
		t.Fatalf("UnmarshalText: %v", err)
	}
	if back != d {
		t.Errorf("round trip = %v, want %v", back, d)
	}

	if err := back.UnmarshalText([]byte("not-a-duration")); err == nil {
		t.Error("UnmarshalText of a non-duration must fail")
	}
}
