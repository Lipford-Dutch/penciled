package calendar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func writeGoogleMeetType(t *testing.T, dir string) {
	t.Helper()
	body := `name = "Meet call"
kind = "exact"
length = "30m"
minimum_notice = "0m"
how_far_ahead = "30d"
enabled = true

[[meeting]]
method = "google_meet"
instructions = "Join a minute early"

[hours]
fri = ["09:00-17:00"]
`
	if err := os.WriteFile(filepath.Join(dir, "types", "meet-call.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGoogleMeetCreateStoreRescheduleAndCancel(t *testing.T) {
	e, svc := connected(t, googleTOML)
	writeGoogleMeetType(t, e.dir)

	b, err := svc.Book(ctx, booking.Request{
		Type:    "meet-call",
		Start:   call9,
		Name:    "Ann Avery",
		Email:   "ann@example.com",
		Meeting: config.MethodGoogleMeet,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	id := eventID(b)
	ev, ok := e.google.Events("primary")[id]
	if !ok {
		t.Fatalf("event %s not created", id)
	}
	if len(ev.Attendees) != 0 {
		t.Errorf("attendees = %+v, want none (customer must never be added as a Google attendee)", ev.Attendees)
	}
	if ev.ConferenceData == nil || ev.ConferenceData.CreateRequest == nil ||
		ev.ConferenceData.CreateRequest.ConferenceSolutionKey == nil ||
		ev.ConferenceData.CreateRequest.ConferenceSolutionKey.Type != "hangoutsMeet" ||
		ev.ConferenceData.CreateRequest.RequestID != id {
		t.Fatalf("conferenceData = %+v, want hangoutsMeet createRequest with requestId %q", ev.ConferenceData, id)
	}
	if !config.ValidVideoURL(ev.HangoutLink) {
		t.Fatalf("hangoutLink = %q, want valid https URL", ev.HangoutLink)
	}

	// Stored on the booking in SQLite.
	stored, err := svc.Get(ctx, booking.ByID(b.ID))
	if err != nil {
		t.Fatal(err)
	}
	if stored.Meeting.URL != ev.HangoutLink {
		t.Fatalf("stored meeting_url = %q, want %q", stored.Meeting.URL, ev.HangoutLink)
	}
	if stored.Meeting.Note != "Join a minute early" {
		t.Errorf("stored meeting_note = %q", stored.Meeting.Note)
	}

	// Reschedule keeps the same Meet link and sends conferenceDataVersion=1 on PATCH.
	moved, err := svc.RescheduleMeeting(ctx, booking.ByID(b.ID), call10, now, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Meeting.URL != ev.HangoutLink {
		t.Fatalf("after reschedule meeting_url = %q, want %q", moved.Meeting.URL, ev.HangoutLink)
	}
	evAfter := e.google.Events("primary")[id]
	if evAfter.HangoutLink != ev.HangoutLink {
		t.Fatalf("google hangoutLink after reschedule = %q, want %q", evAfter.HangoutLink, ev.HangoutLink)
	}
	if evAfter.Start.DateTime != "2027-03-12T15:00:00Z" {
		t.Errorf("start after reschedule = %q", evAfter.Start.DateTime)
	}
	qs := e.google.WriteQueries()
	var sawInsert, sawPatch bool
	for _, q := range qs {
		if strings.HasPrefix(q, "POST ") && strings.Contains(q, "conferenceDataVersion=1") {
			sawInsert = true
		}
		if strings.HasPrefix(q, "PATCH ") && strings.Contains(q, "conferenceDataVersion=1") {
			sawPatch = true
		}
	}
	if !sawInsert || !sawPatch {
		t.Errorf("write queries = %v, want POST and PATCH with conferenceDataVersion=1", qs)
	}

	// Cancel deletes the event as today.
	if _, err := svc.Cancel(ctx, booking.ByID(b.ID), now); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.google.Events("primary")[id]; ok {
		t.Error("event still present after cancel")
	}
}

func TestGoogleMeetUniqueRequestIDPerBooking(t *testing.T) {
	e, svc := connected(t, googleTOML)
	writeGoogleMeetType(t, e.dir)

	b1, err := svc.Book(ctx, booking.Request{Type: "meet-call", Start: call9, Name: "Ann", Email: "ann@example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := svc.Book(ctx, booking.Request{Type: "meet-call", Start: call10, Name: "Ben", Email: "ben@example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}
	s1, _ := svc.Get(ctx, booking.ByID(b1.ID))
	s2, _ := svc.Get(ctx, booking.ByID(b2.ID))
	if s1.Meeting.URL == "" || s2.Meeting.URL == "" || s1.Meeting.URL == s2.Meeting.URL {
		t.Fatalf("links = %q and %q, want distinct non-empty Meet links", s1.Meeting.URL, s2.Meeting.URL)
	}
}

func TestGoogleMeetCreationFailureKeepsBookingAndRecordsDeliveryError(t *testing.T) {
	e, svc := connected(t, googleTOML)
	writeGoogleMeetType(t, e.dir)
	e.google.SetFailMeet(true)

	b, err := svc.Book(ctx, booking.Request{Type: "meet-call", Start: call9, Name: "Ann", Email: "ann@example.com"}, now)
	if err != nil {
		t.Fatalf("Meet failure should not undo booking: %v", err)
	}
	stored, err := svc.Get(ctx, booking.ByID(b.ID))
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != booking.StatusConfirmed || stored.Meeting.URL != "" {
		t.Fatalf("stored = %+v, want confirmed with empty URL", stored)
	}
	r := row(t, e, b.ID)
	if r.State != store.EventPending || !strings.Contains(r.LastError, "Google Meet") {
		t.Fatalf("calendar_events row = %+v, want pending with Meet error", r)
	}
	items, err := e.st.DeliveryItems(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Kind != store.DeliveryKindCalendar || !strings.Contains(items[0].SubKind, "Google Meet link") {
		t.Fatalf("delivery items = %+v, want Google Meet link failure", items)
	}
}

func TestGooglePatchClearsOldLocationOnMethodChange(t *testing.T) {
	e, svc := connected(t, googleTOML)
	body := `name = "Consult"
kind = "exact"
length = "30m"
minimum_notice = "0m"
how_far_ahead = "30d"
enabled = true

[[meeting]]
method = "office"
address = "12 Main St, Springfield"

[[meeting]]
method = "video"
url = "https://video.example.com/room"

[[meeting]]
method = "google_meet"

[hours]
fri = ["09:00-17:00"]
`
	if err := os.WriteFile(filepath.Join(e.dir, "types", "consult.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	b, err := svc.Book(ctx, booking.Request{
		Type:    "consult",
		Start:   call9,
		Name:    "Ann Avery",
		Email:   "ann@example.com",
		Meeting: config.MethodOffice,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	id := eventID(b)
	if ev := e.google.Events("primary")[id]; ev.Location != "12 Main St, Springfield" {
		t.Fatalf("initial location = %q, want office address", ev.Location)
	}

	// Change from office to video: location must update from the office address to the video link.
	if _, err := svc.ChangeMeeting(ctx, booking.ByID(b.ID), booking.MeetingChoice{Method: config.MethodVideo}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ev := e.google.Events("primary")[id]; ev.Location != "https://video.example.com/room" {
		t.Fatalf("after office->video location = %q, want video link", ev.Location)
	}

	// Change from video to google_meet (before link exists, so Location() is ""):
	// PATCH must send "location":"" and clear the previous location on Google Calendar.
	if _, err := svc.ChangeMeeting(ctx, booking.ByID(b.ID), booking.MeetingChoice{Method: config.MethodGoogleMeet}, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	ev := e.google.Events("primary")[id]
	if ev.Location != "" {
		t.Fatalf("after video->google_meet location = %q, want cleared empty location", ev.Location)
	}
	if !config.ValidVideoURL(ev.HangoutLink) {
		t.Fatalf("hangoutLink = %q, want Meet link created on patch", ev.HangoutLink)
	}

	// Reschedule the Meet booking: link must remain unchanged.
	if _, err := svc.RescheduleMeeting(ctx, booking.ByID(b.ID), call10, now.Add(3*time.Minute), 0, nil); err != nil {
		t.Fatal(err)
	}
	evAfter := e.google.Events("primary")[id]
	if evAfter.HangoutLink != ev.HangoutLink {
		t.Fatalf("after reschedule hangoutLink = %q, want unchanged %q", evAfter.HangoutLink, ev.HangoutLink)
	}
}
