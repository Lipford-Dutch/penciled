package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// The customer's pages have a Call button only when the customer dials.
func TestCallButtonOnlyWhenTheCustomerDials(t *testing.T) {
	env := newTestEnv(t)
	body := `name = "Phone call"
kind = "exact"
length = "30m"
minimum_notice = "0m"
how_far_ahead = "30d"
enabled = true

[[meeting]]
method = "we_call"

[[meeting]]
method = "you_call"
phone = "(386) 555-0142"

[hours]
fri = ["09:00-17:00"]
`
	if err := os.WriteFile(filepath.Join(env.dataDir, "types", "phone-call.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		method, phone string
		line          string
		button        string // "" when the business dials
	}{
		{config.MethodWeCall, "555 123 4567", "will call you at 555 123 4567 at the appointment time.", ""},
		{config.MethodYouCall, "", "Call (386) 555-0142 at the appointment time.", `<a class="button" href="tel:3865550142">`},
	}
	for i, c := range cases {
		b, err := env.svc.Book(t.Context(), booking.Request{
			Type: "phone-call", Start: time.Date(2027, 3, 12, 14+i, 0, 0, 0, time.UTC),
			Name: "Ann", Email: "ann@example.com", Meeting: c.method, Phone: c.phone,
		}, fixedNow)
		if err != nil {
			t.Fatal(err)
		}
		for _, query := range []string{"", "?action=cancel", "?action=reschedule"} {
			rec := env.get("/b/" + b.RescheduleToken + query)
			if query == "?action=cancel" {
				rec = env.get("/b/" + b.CancelToken + query)
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("%s%s: %d", c.method, query, rec.Code)
			}
			html, line, button := rec.Body.String(), c.line, c.button
			if query == "?action=reschedule" { // the form replaces the meeting block
				line, button = "", ""
			}
			if !strings.Contains(html, line) {
				t.Errorf("%s%s: page lacks %q", c.method, query, line)
			}
			links := 0
			if button != "" {
				links = 1
			}
			if got := strings.Count(html, `href="tel:`); got != links || !strings.Contains(html, button) {
				t.Errorf("%s%s: page has %d tel: links, want %d %s", c.method, query, got, links, button)
			}
		}
	}
}
