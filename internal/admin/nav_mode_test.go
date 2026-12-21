package admin_test

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// setMode writes [business] mode into the env's config.toml.
func setMode(t *testing.T, env *testEnv, mode string) {
	t.Helper()
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Business.Mode = mode
	if _, err := config.SaveConfig(env.dir, cfg, ""); err != nil {
		t.Fatal(err)
	}
}

// The top nav has the five sections, Settings has its own sub-navigation,
// and the current section stays marked on sub-pages.
func TestNavItemsAndActiveState(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	top := []string{
		`href="/admin/day"`, ">Today<", `href="/admin/bookings"`, ">Appointments<",
		`href="/admin/event-types"`, ">Services<", `href="/admin/connect"`, ">Calendars &amp; email<",
		`href="/admin/business"`, ">Settings<",
	}
	settingsSub := []string{">Business<", ">Days off<", ">Crews<", ">Brand &amp; embed<", ">Integrations<", ">Password<"}
	cases := []struct {
		path, current string // current: the link marked aria-current, top then sub
		sub           []string
	}{
		{"/admin/day", `href="/admin/day" aria-current="page">Today<`, nil},
		{"/admin/day?date=2027-03-09", `href="/admin/day" aria-current="page">Today<`, nil},
		{"/admin/bookings/new", `href="/admin/bookings" aria-current="page">Appointments<`, nil},
		{"/admin/event-types/intro-call", `href="/admin/event-types" aria-current="page">Services<`, nil},
		{"/admin/connect", `href="/admin/connect" aria-current="page">Calendars &amp; email<`, []string{`href="/admin/connect" aria-current="page">Overview<`}},
		{"/admin/mail", `href="/admin/connect" aria-current="page">Calendars &amp; email<`, []string{`href="/admin/mail" aria-current="page">Email<`}},
		{"/admin/calendars", `href="/admin/connect" aria-current="page">Calendars &amp; email<`, []string{`href="/admin/calendars" aria-current="page">Calendars<`}},
		{"/admin/business", `href="/admin/business" aria-current="page">Settings<`, append([]string{`href="/admin/business" aria-current="page">Business<`}, settingsSub...)},
		{"/admin/availability", `href="/admin/business" aria-current="page">Settings<`, []string{`href="/admin/availability" aria-current="page">Days off<`}},
		{"/admin/crews", `href="/admin/business" aria-current="page">Settings<`, []string{`href="/admin/crews" aria-current="page">Crews<`}},
		{"/admin/brand", `href="/admin/business" aria-current="page">Settings<`, []string{`href="/admin/brand" aria-current="page">Brand &amp; embed<`}},
		{"/admin/integrations", `href="/admin/business" aria-current="page">Settings<`, []string{`href="/admin/integrations" aria-current="page">Integrations<`, `href="/admin/tokens"`, `href="/admin/webhooks"`}},
		{"/admin/tokens", `href="/admin/business" aria-current="page">Settings<`, []string{`href="/admin/integrations" aria-current="page">Integrations<`}},
		{"/admin/webhooks", `href="/admin/business" aria-current="page">Settings<`, []string{`href="/admin/integrations" aria-current="page">Integrations<`}},
		{"/admin/password", `href="/admin/business" aria-current="page">Settings<`, []string{`href="/admin/password" aria-current="page">Password<`}},
	}
	for _, tc := range cases {
		rec := env.get(tc.path)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d", tc.path, rec.Code)
			continue
		}
		body := rec.Body.String()
		for _, want := range append(append(top, tc.current), tc.sub...) {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", tc.path, want)
			}
		}
		if n := strings.Count(body, `aria-current="page"`); n != 1+min(len(tc.sub), 1) {
			t.Errorf("%s marks %d links current", tc.path, n)
		}
		for _, old := range []string{">Day sheet<", ">Bookings<", ">Event types<", ">Tokens<"} {
			if strings.Contains(body, old) {
				t.Errorf("%s still shows %q", tc.path, old)
			}
		}
	}
	hub := env.get("/admin/connect").Body.String()
	for _, want := range []string{`href="/admin/calendars"`, `href="/admin/mail"`, "Email is off"} {
		if !strings.Contains(hub, want) {
			t.Errorf("hub lacks %q", want)
		}
	}
}

// Meetings mode hides service area, zones, travel, crews, the visit option
// and On the way / Done; both and visits show them. Saving the business
// form in meetings mode keeps the service area that is not on it.
func TestMeetingsModeHidesOnSiteFeatures(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	b := bookMorningVisit(t, env)
	env.now = time.Date(2027, 3, 8, 12, 0, 0, 0, time.UTC) // the morning of the visit
	pages := map[string][]string{
		"/admin/business":                                {"<h2>Service area</h2>", "<h2>Zones</h2>", "<h2>Travel table</h2>", `name="postal_codes"`},
		"/admin/event-types/intro-call":                  {"Visit at the customer's address", `id="travel_buffer"`},
		"/admin/bookings/" + strconv.FormatInt(b.ID, 10): {"Visit status", "On the way"},
		"/admin/day?date=2027-03-08":                     {`/on-the-way"`},
		"/admin/availability":                            {`href="/admin/crews"`},
	}
	check := func(mode string, wantShown bool) {
		t.Helper()
		for path, markers := range pages {
			body := env.get(path).Body.String()
			for _, m := range markers {
				if strings.Contains(body, m) != wantShown {
					t.Errorf("mode %s: %s shows %q = %v, want %v", mode, path, m, !wantShown, wantShown)
				}
			}
		}
	}
	check("both (missing)", true)
	setMode(t, env, config.ModeVisits)
	check(config.ModeVisits, true)
	setMode(t, env, config.ModeMeetings)
	check(config.ModeMeetings, false)
	if body := env.get("/admin/business").Body.String(); !strings.Contains(body, `<option value="meetings" selected>`) {
		t.Error("business page does not show the meetings mode as chosen")
	}

	// Save the business page as the browser would send it in meetings mode.
	before, _ := config.LoadConfig(env.dir)
	page := env.get("/admin/business").Body.String()
	form := url.Values{
		"csrf_token": {extractCSRF(t, page)}, "file_hash": {extractFileHash(t, page)},
		"business_name": {"Clear Counsel"}, "time_zone": {"America/New_York"}, "time_format": {"12h"},
		"mode": {"meetings"}, "holidays": {""},
		"max_bookings_per_ip": {"5"}, "max_upcoming_per_email": {"3"}, "max_reschedules_per_booking": {"3"},
	}
	if rec := env.postForm("/admin/business", form); rec.Code != http.StatusSeeOther {
		t.Fatalf("save business in meetings mode: %d\n%s", rec.Code, rec.Body.String())
	}
	after, _ := config.LoadConfig(env.dir)
	if after.Business.Name != "Clear Counsel" || after.Business.Mode != config.ModeMeetings {
		t.Errorf("business = %+v", after.Business)
	}
	if strings.Join(after.Service.PostalCodes, ",") != strings.Join(before.Service.PostalCodes, ",") || len(after.Service.Zones) != len(before.Service.Zones) || len(after.Service.Travel) != len(before.Service.Travel) {
		t.Errorf("service area changed: %+v -> %+v", before.Service, after.Service)
	}

	// Switch back to both from Settings.
	page = env.get("/admin/business").Body.String()
	form.Set("csrf_token", extractCSRF(t, page))
	form.Set("file_hash", extractFileHash(t, page))
	form.Set("mode", "both")
	if rec := env.postForm("/admin/business", form); rec.Code != http.StatusSeeOther {
		t.Fatalf("save business mode both: %d", rec.Code)
	}
	if cfg, _ := config.LoadConfig(env.dir); cfg.Business.Mode != config.ModeBoth {
		t.Errorf("mode = %q, want both", cfg.Business.Mode)
	}
	check("both", true)
}

// The type form in meetings mode keeps a visit type's address and travel
// settings even though it does not show them.
func TestMeetingsModeTypeFormKeepsHiddenVisitSettings(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	setMode(t, env, config.ModeMeetings)
	page := env.get("/admin/event-types/estimate-visit").Body.String()
	for _, want := range []string{`type="hidden" name="needs_address" value="1"`, `type="hidden" name="travel_buffer" value="30m"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("type form lacks %q", want)
		}
	}
}
