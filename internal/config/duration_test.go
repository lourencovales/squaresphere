package config_test

import (
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
)

// TestDurationUnmarshalText pins the TOML text form of Duration: a config file
// spells a duration as Go's canonical string and it must decode to the value it
// names.
func TestDurationUnmarshalText(t *testing.T) {
	var d config.Duration
	if err := d.UnmarshalText([]byte("1h30m0s")); err != nil {
		t.Fatalf("UnmarshalText: %v", err)
	}
	if got, want := d.Std(), 90*time.Minute; got != want {
		t.Errorf("Std = %v, want %v", got, want)
	}
	if err := d.UnmarshalText([]byte("not-a-duration")); err == nil {
		t.Error("UnmarshalText of a non-duration must fail")
	}
}
