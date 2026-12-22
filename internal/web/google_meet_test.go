package web

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

func TestGoogleMeetConfirmationPageICSAndReschedule(t *testing.T) {
	env := newTestEnv(t)
	body := `name = "Meet call"
kind = "exact"
length = "30m"
minimum_notice = "0m"
how_far_ahead = "30d"
enabled = true

[[meeting]]
method = "google_meet"

[[meeting]]
method = "we_call"

[hours]
fri = ["09:00-17:00"]
`
	if err := os.WriteFile(filepath.Join(env.dataDir, "types", "meet-call.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	start := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
	b, err := env.svc.Book(t.Context(), booking.Request{
		Type: "meet-call", Start: start, Name: "Ann", Email: "ann@example.com", Meeting: config.MethodGoogleMeet,
	}, fixedNow)
	if err != nil {
		t.Fatal(err)
	}

	// Before the Meet link exists, confirmation page says it is on its way by email.
	rec := env.get("/b/" + b.RescheduleToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /b/token: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Your Google Meet link is on its way by email") {
		t.Errorf("confirmation page missing waiting text:\n%s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "Join the call") {
		t.Error("confirmation page showed Join button before link existed")
	}

	// Once the link is stored, confirmation page and .ics show it.
	meetURL := "https://meet.google.com/abc-defg-hij"
	if _, err := env.svc.Store.SetBookingMeetingURL(t.Context(), b.ID, meetURL, false, fixedNow); err != nil {
		t.Fatal(err)
	}
	rec = env.get("/b/" + b.RescheduleToken)
	if !strings.Contains(rec.Body.String(), `href="`+meetURL+`"`) || !strings.Contains(rec.Body.String(), "Join the call") {
		t.Errorf("confirmation page missing Join button after link stored:\n%s", rec.Body.String())
	}
	icsRec := env.get("/b/" + b.RescheduleToken + "/booking.ics")
	if icsRec.Code != http.StatusOK || !strings.Contains(icsRec.Body.String(), "URL:"+meetURL) || !strings.Contains(icsRec.Body.String(), "LOCATION:"+meetURL) {
		t.Errorf("booking.ics missing Meet URL/LOCATION:\n%s", icsRec.Body.String())
	}

	// Rescheduling while keeping google_meet preserves the link.
	newStart := time.Date(2027, 3, 12, 15, 0, 0, 0, time.UTC)
	form := url.Values{
		"start":   {newStart.Format(time.RFC3339)},
		"meeting": {config.MethodGoogleMeet},
	}
	postRec := env.postForm("/b/"+b.RescheduleToken+"/reschedule", form)
	if postRec.Code != http.StatusSeeOther {
		t.Fatalf("POST reschedule: %d\n%s", postRec.Code, postRec.Body.String())
	}
	after, err := env.svc.Get(t.Context(), booking.ByID(b.ID))
	if err != nil {
		t.Fatal(err)
	}
	if after.Meeting.URL != meetURL {
		t.Fatalf("after reschedule meeting_url = %q, want %q", after.Meeting.URL, meetURL)
	}
}
