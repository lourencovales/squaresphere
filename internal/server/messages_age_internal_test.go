package server

import (
	"testing"
	"time"
)

// TestAgeLabelRendersTheRelativeBuckets pins the list's relative date label at
// the MailMessage seam (v1.9 ticket 02): minutes under an hour, hours under a
// day, days under a week, then the calendar day — carrying the year only once it
// is not the current one. The reference instant is a parameter so the buckets are
// exact instead of racing the clock.
func TestAgeLabelRendersTheRelativeBuckets(t *testing.T) {
	now := time.Date(2026, 7, 4, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		date time.Time
		want string
	}{
		{"no date", time.Time{}, ""},
		{"seconds", now.Add(-30 * time.Second), "0m"},
		{"minutes", now.Add(-30 * time.Minute), "30m"},
		{"just under an hour", now.Add(-59 * time.Minute), "59m"},
		{"hours", now.Add(-3 * time.Hour), "3h"},
		{"just under a day", now.Add(-23*time.Hour - 30*time.Minute), "23h"},
		{"days", now.Add(-4 * 24 * time.Hour), "4d"},
		{"just under a week", now.Add(-6*24*time.Hour - 12*time.Hour), "6d"},
		{"a week is a calendar day", time.Date(2026, 6, 27, 12, 0, 0, 0, time.UTC), "Jun 27"},
		{"earlier this year", time.Date(2026, 1, 20, 8, 0, 0, 0, time.UTC), "Jan 20"},
		{"a previous year", time.Date(2025, 11, 1, 8, 0, 0, 0, time.UTC), "Nov 1, 2025"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := MailMessage{UID: 1, Date: tc.date}
			if got := msg.AgeLabel(now); got != tc.want {
				t.Errorf("AgeLabel(%v) = %q, want %q", tc.date, got, tc.want)
			}
		})
	}
}

// TestAgeLabelRendersInTheUserTimezone proves the relative label still localizes
// through Location: the same instant is a different calendar day in Lisbon, and
// the label says so. The bucket checks above deliberately leave Location nil.
func TestAgeLabelRendersInTheUserTimezone(t *testing.T) {
	lisbon, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	// 23:30 UTC on 2 July is 00:30 on 3 July in Lisbon (WEST, +01:00).
	date := time.Date(2026, 7, 2, 23, 30, 0, 0, time.UTC)

	utc := MailMessage{Date: date}
	if got, want := utc.AgeLabel(now), "Jul 2, 2026"; got != want {
		t.Errorf("UTC AgeLabel = %q, want %q", got, want)
	}
	user := MailMessage{Date: date, Location: lisbon}
	if got, want := user.AgeLabel(now), "Jul 3, 2026"; got != want {
		t.Errorf("Lisbon AgeLabel = %q, want %q", got, want)
	}
}

// TestDateLabelIsTheAgeLabelOfNow proves the template's seam: DateLabel is the
// relative label at the current instant, so a list row reads "3h" rather than a
// timestamp.
func TestDateLabelIsTheAgeLabelOfNow(t *testing.T) {
	msg := MailMessage{Date: time.Now().Add(-3 * time.Hour)}
	if got, want := msg.DateLabel(), "3h"; got != want {
		t.Errorf("DateLabel = %q, want %q", got, want)
	}
	if got := (MailMessage{}).DateLabel(); got != "" {
		t.Errorf("DateLabel of a message without a date = %q, want empty", got)
	}
}
