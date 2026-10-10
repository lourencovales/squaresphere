package calendar

import (
	"errors"
	"testing"
	"time"
)

func TestResolveTimezoneIANA(t *testing.T) {
	loc, err := ResolveTimezone("Europe/Lisbon")
	if err != nil {
		t.Fatalf("ResolveTimezone: %v", err)
	}
	if loc.String() != "Europe/Lisbon" {
		t.Errorf("loc = %q, want Europe/Lisbon", loc)
	}
}

func TestResolveTimezoneEmptyIsUTC(t *testing.T) {
	loc, err := ResolveTimezone("")
	if err != nil {
		t.Fatalf("ResolveTimezone: %v", err)
	}
	if loc != time.UTC {
		t.Errorf("loc = %v, want UTC", loc)
	}
}

func TestResolveTimezoneUnknown(t *testing.T) {
	_, err := ResolveTimezone("W. Europe Standard Time")
	if err == nil {
		t.Fatal("ResolveTimezone succeeded for a Windows zone name, want error")
	}
	if !errors.Is(err, ErrUnknownTimezone) {
		t.Errorf("error = %v, want ErrUnknownTimezone", err)
	}
}

func TestViewerTimeDoesNotModifyOriginal(t *testing.T) {
	lisbon := mustLocation(t, "Europe/Lisbon")
	newYork := mustLocation(t, "America/New_York")
	t0 := time.Date(2024, 3, 25, 9, 0, 0, 0, lisbon)

	viewer := ViewerTime(t0, newYork)
	if h := viewer.Hour(); h != 5 {
		t.Errorf("viewer hour = %d, want 5", h)
	}
	if t0.Hour() != 9 || t0.Location().String() != "Europe/Lisbon" {
		t.Errorf("ViewerTime mutated the original: %s", t0)
	}
}

func TestViewerTimeNilIsIdentity(t *testing.T) {
	t0 := time.Date(2024, 3, 25, 9, 0, 0, 0, time.UTC)
	if got := ViewerTime(t0, nil); !got.Equal(t0) {
		t.Errorf("ViewerTime(t, nil) = %s, want %s", got, t0)
	}
}
