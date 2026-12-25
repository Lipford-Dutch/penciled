package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/http/httptest"
	netmail "net/mail"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

// meetingMethods are the [[meeting]] tables the end-to-end test gives
// intro-call: every method but the visit, which cannot be combined.
const meetingMethods = `
[[meeting]]
method = "video"
url = "https://meet.example.com/room?pwd=a&b=1"
[[meeting]]
method = "we_call"
[[meeting]]
method = "you_call"
phone = "+1 (386) 555-0142"
[[meeting]]
method = "office"
address = "12 Main St, Suite 4, Springfield"
[[meeting]]
method = "other"
text = "Meet at the cafe on Main St"
`

// mailParts decodes every text part of a raw message: text/plain,
// text/html and text/calendar, by content type.
func mailParts(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	var walk func(ctype string, hdr func(string) string, body io.Reader)
	walk = func(ctype string, hdr func(string) string, body io.Reader) {
		mt, params, _ := mime.ParseMediaType(ctype)
		if strings.HasPrefix(mt, "multipart/") {
			mr := multipart.NewReader(body, params["boundary"])
			for {
				p, err := mr.NextRawPart()
				if err != nil {
					return
				}
				walk(p.Header.Get("Content-Type"), p.Header.Get, p)
			}
		}
		if strings.EqualFold(hdr("Content-Transfer-Encoding"), "quoted-printable") {
			body = quotedprintable.NewReader(body)
		}
		b, _ := io.ReadAll(body)
		out[mt] += string(b)
	}
	walk(msg.Header.Get("Content-Type"), msg.Header.Get, msg.Body)
	return out
}

// checkDials wants link to be the only tel: link in html, or no tel: link
// at all when link is "".
func checkDials(t *testing.T, where, html, link string) {
	t.Helper()
	want := 0
	if link != "" {
		want = 1
	}
	if got := strings.Count(html, "tel:"); got != want || !strings.Contains(html, link) {
		t.Errorf("%s has %d tel: links, want %d %s", where, got, want, link)
	}
}

// TestMeetingMethodsEndToEnd books intro-call once per meeting method
// through the public form, and checks the confirmation page, the customer's
// and the owner's emails, the .ics file, the API and the Google Calendar
// event. Only the side that dials gets a tel: link.
func TestMeetingMethodsEndToEnd(t *testing.T) {
	smtp, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "test-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer smtp.Close()
	dir := fixtureWithMail(t, smtp.Port())
	google := useFakeGoogle(t)
	appendConfig(t, dir, "\n[calendar.google]\nclient_id = \"client-1\"\nclient_secret_env = \"PENCILED_TEST_GOOGLE_SECRET\"\nbusy = []\n")
	t.Setenv("PENCILED_DATA", dir)
	expect(t, exitOK, "connect", "google")
	path := filepath.Join(dir, "types", "intro-call.toml")
	src, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(src), "\n[hours]", meetingMethods+"\n[hours]", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	var tok jsonToken
	if err := json.Unmarshal([]byte(expect(t, exitOK, "tokens", "create", "--name", "e2e", "--scope", "read", "--json", fixedNow)), &tok); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	svc, done, err := openService(context.Background(), dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	srv, _, err := newWebServer(svc, web.Options{Now: func() time.Time { return now }, Logf: t.Logf}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// The public page offers the choice but gives out no link or number.
	resp, _ := http.Get(ts.URL + "/intro-call?day=2027-03-12")
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, want := range []string{"How would you like to meet?", `value="video"`, `value="we_call"`, "Video call"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("public page lacks %q", want)
		}
	}
	for _, secret := range []string{"meet.example.com", "555-0142", "12 Main St", "cafe on Main"} {
		if strings.Contains(string(page), secret) {
			t.Errorf("public page gives out %q before booking", secret)
		}
	}

	cases := []struct {
		method, phone string
		page          []string // on the confirmation page (HTML-escaped)
		mail          string   // in the plain-text email
		location      string   // the .ics LOCATION and Google location
		apiField      string   // the API meeting field that carries it
		customerDials string   // the tel: link on the page and in the customer's email
		ownerDials    string   // the tel: link in the owner's email
	}{
		{"video", "", []string{`href="https://meet.example.com/room?pwd=a&amp;b=1"`, "Join the call"}, "Join: https://meet.example.com/room?pwd=a&b=1", "https://meet.example.com/room?pwd=a&b=1", "url", "", ""},
		{"we_call", "555 123 4567", []string{"will call you at 555 123 4567"}, "will call you at 555 123 4567", "We call you: 555 123 4567", "phone", "", `href="tel:5551234567"`},
		{"you_call", "", []string{"(386) 555-0142 at the appointment time"}, "Call +1 (386) 555-0142 at the appointment time.", "You call us: +1 (386) 555-0142", "phone", `href="tel:&#43;13865550142"`, ""},
		{"office", "", []string{"Meet us at 12 Main St, Suite 4, Springfield.", "Open in a map"}, "Meet us at 12 Main St, Suite 4, Springfield.", "12 Main St, Suite 4, Springfield", "address", "", ""},
		{"other", "", []string{"Meet at the cafe on Main St"}, "Meet at the cafe on Main St", "Meet at the cafe on Main St", "method", "", ""},
	}
	// Friday 9, 10 and 11 AM, then Monday 9 and 10 AM, New York: an hour
	// apart, clear of the 10-minute buffer.
	starts := []string{"2027-03-12T14:00:00Z", "2027-03-12T15:00:00Z", "2027-03-12T16:00:00Z", "2027-03-15T13:00:00Z", "2027-03-15T14:00:00Z"}
	for i, c := range cases {
		t.Run(c.method, func(t *testing.T) {
			before := len(smtp.Messages())
			form := url.Values{"start": {starts[i]}, "name": {"Ann " + c.method}, "email": {"ann" + c.method + "@example.com"},
				"meeting": {c.method}, "phone": {c.phone}, "idempotency_key": {"k-" + c.method}, "tz": {"America/New_York"}}
			resp, err := client.PostForm(ts.URL+"/intro-call", form)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusSeeOther {
				t.Fatalf("book: %d", resp.StatusCode)
			}
			resp, _ = http.Get(ts.URL + resp.Header.Get("Location"))
			conf, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			for _, want := range append([]string{"How you meet"}, c.page...) {
				if !strings.Contains(string(conf), want) {
					t.Errorf("confirmation page lacks %q", want)
				}
			}

			msgs := smtp.Messages()
			if len(msgs) <= before {
				t.Fatal("no mail sent")
			}
			checkDials(t, "confirmation page", string(conf), c.customerDials)
			var parts, owner map[string]string
			for _, m := range msgs[before:] {
				if p := mailParts(t, m.Raw); strings.Contains(p["text/plain"], "You are booked") {
					parts = p
				} else if strings.Contains(p["text/plain"], "New appointment") {
					owner = p
				}
			}
			if parts == nil || owner == nil {
				t.Fatal("no confirmation for the customer or the owner")
			}
			checkDials(t, "customer email", parts["text/html"], c.customerDials)
			checkDials(t, "owner email", owner["text/html"], c.ownerDials)
			if !strings.Contains(parts["text/plain"], "How you meet: ") || !strings.Contains(parts["text/plain"], c.mail) {
				t.Errorf("email lacks %q:\n%s", c.mail, parts["text/plain"])
			}
			if !strings.Contains(parts["text/html"], "How you meet:") {
				t.Error("HTML email lacks the meeting block")
			}
			ics := strings.ReplaceAll(parts["text/calendar"], "\r\n ", "") // unfold
			ics = strings.NewReplacer(`\,`, ",", `\;`, ";").Replace(ics)
			if !strings.Contains(ics, "LOCATION:"+c.location) {
				t.Errorf("ics LOCATION is not %q:\n%s", c.location, ics)
			}
			if c.method == "video" && !strings.Contains(ics, "URL:https://meet.example.com/room?pwd=a&b=1") {
				t.Errorf("ics lacks URL:\n%s", ics)
			}
			if !strings.Contains(ics, "DESCRIPTION:") || !strings.Contains(ics, "How you meet") {
				t.Errorf("ics DESCRIPTION lacks the meeting:\n%s", ics)
			}

			req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/bookings?status=all", nil)
			req.Header.Set("Authorization", "Bearer "+tok.Token)
			resp, err = http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			var list struct {
				Bookings []struct {
					Email   string            `json:"email"`
					Meeting map[string]string `json:"meeting"`
				} `json:"bookings"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&list)
			resp.Body.Close()
			found := false
			for _, b := range list.Bookings {
				if b.Email == form.Get("email") {
					found = true
					if b.Meeting["method"] != c.method || b.Meeting[c.apiField] == "" {
						t.Errorf("API meeting = %v", b.Meeting)
					}
				}
			}
			if !found {
				t.Error("API does not list the booking")
			}

			var loc string
			for _, ev := range google.Events("primary") {
				if strings.Contains(ev.Summary, "Ann "+c.method) {
					loc = ev.Location
				}
			}
			if loc != c.location {
				t.Errorf("Google location = %q, want %q", loc, c.location)
			}
		})
	}
}
