package compose_test

import (
	"bytes"
	"io"
	"net/mail"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
)

// calendarICS is a minimal iCalendar body for the write-path tests.
const calendarICS = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nMETHOD:REQUEST\r\nEND:VCALENDAR\r\n"

func calendarMessage(t *testing.T) *compose.Message {
	t.Helper()
	return &compose.Message{
		From:    []*mail.Address{mustAddress(t, "Alice <alice@example.com>")},
		To:      []*mail.Address{mustAddress(t, "Bob <bob@example.net>")},
		Subject: "Invitation: Project sync",
		Date:    fixedDate,
		Text:    "Invitation: Project sync",
		Calendar: &compose.CalendarPart{
			Method:    "REQUEST",
			Component: "vevent",
			Data:      []byte(calendarICS),
		},
	}
}

func TestWriteCalendarPartPlacementAndParams(t *testing.T) {
	e := build(t, calendarMessage(t))

	if got := mediaType(t, e); got != "multipart/alternative" {
		t.Fatalf("top media type = %q, want multipart/alternative", got)
	}
	mr := e.MultipartReader()
	if mr == nil {
		t.Fatal("no multipart reader")
	}

	plain := nextPart(t, mr)
	if got := mediaType(t, plain); got != "text/plain" {
		t.Errorf("first part type = %q, want text/plain", got)
	}

	cal := nextPart(t, mr)
	mediaType, params, err := cal.Header.ContentType()
	if err != nil {
		t.Fatalf("calendar ContentType: %v", err)
	}
	if mediaType != "text/calendar" {
		t.Fatalf("calendar part type = %q, want text/calendar (last part)", mediaType)
	}
	if params["method"] != "REQUEST" {
		t.Errorf("method param = %q, want REQUEST", params["method"])
	}
	if params["component"] != "vevent" {
		t.Errorf("component param = %q, want vevent", params["component"])
	}
	if params["charset"] != "utf-8" {
		t.Errorf("charset param = %q, want utf-8", params["charset"])
	}
	if disp := cal.Header.Get("Content-Disposition"); disp != "" {
		t.Errorf("Content-Disposition = %q, want none", disp)
	}
	if got := readBody(t, cal); got != calendarICS {
		t.Errorf("calendar body = %q, want %q", got, calendarICS)
	}

	if _, err := mr.NextPart(); err != io.EOF {
		t.Errorf("expected exactly two parts, got err %v", err)
	}
}

func TestWriteCalendarWithAttachmentWrapsMixed(t *testing.T) {
	msg := calendarMessage(t)
	msg.HTML = "<p>Invitation</p>"
	msg.Attachments = []compose.Attachment{{Filename: "notes.txt", Data: []byte("hi")}}
	e := build(t, msg)

	if got := mediaType(t, e); got != "multipart/mixed" {
		t.Fatalf("top media type = %q, want multipart/mixed", got)
	}
	mr := e.MultipartReader()
	if mr == nil {
		t.Fatal("no multipart reader")
	}

	alternative := nextPart(t, mr)
	if got := mediaType(t, alternative); got != "multipart/alternative" {
		t.Fatalf("first part type = %q, want multipart/alternative", got)
	}
	alt := alternative.MultipartReader()
	if alt == nil {
		t.Fatal("no alternative multipart reader")
	}
	if got := mediaType(t, nextPart(t, alt)); got != "text/plain" {
		t.Errorf("alternative first part = %q, want text/plain", got)
	}
	if got := mediaType(t, nextPart(t, alt)); got != "text/html" {
		t.Errorf("alternative second part = %q, want text/html", got)
	}
	cal := nextPart(t, alt)
	calType, calParams, err := cal.Header.ContentType()
	if err != nil || calType != "text/calendar" || calParams["method"] != "REQUEST" {
		t.Errorf("alternative calendar part = %q %v (err %v), want text/calendar method=REQUEST", calType, calParams, err)
	}
	if disp := cal.Header.Get("Content-Disposition"); disp != "" {
		t.Errorf("calendar Content-Disposition = %q, want none", disp)
	}

	att := nextPart(t, mr)
	if disp, _, _ := att.Header.ContentDisposition(); disp != "attachment" {
		t.Errorf("attachment disposition = %q, want attachment", disp)
	}
}

// TestWriteWithoutCalendarUnchanged proves a message without a CalendarPart
// still renders exactly the plain+HTML alternative it always did, with no
// text/calendar part and no multipart/mixed container.
func TestWriteWithoutCalendarUnchanged(t *testing.T) {
	var buf bytes.Buffer
	msg := &compose.Message{
		From:    []*mail.Address{mustAddress(t, "Alice <alice@example.com>")},
		To:      []*mail.Address{mustAddress(t, "Bob <bob@example.com>")},
		Subject: "hello",
		Date:    fixedDate,
		Text:    "plain body",
		HTML:    "<p>html body</p>",
	}
	if err := compose.Write(&buf, msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	raw := buf.String()
	if strings.Contains(raw, "text/calendar") {
		t.Errorf("message without a CalendarPart contains a text/calendar part:\n%s", raw)
	}
	if strings.Contains(raw, "multipart/mixed") {
		t.Errorf("message without attachments is multipart/mixed:\n%s", raw)
	}

	e := build(t, msg)
	mr := e.MultipartReader()
	if mr == nil {
		t.Fatal("no multipart reader")
	}
	nextPart(t, mr)
	nextPart(t, mr)
	if _, err := mr.NextPart(); err != io.EOF {
		t.Errorf("expected exactly two parts, got err %v", err)
	}
}
