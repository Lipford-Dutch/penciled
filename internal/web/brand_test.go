package web

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// appendConfig adds TOML to the test data folder's config.toml.
func (e *testEnv) appendConfig(t *testing.T, toml string) {
	t.Helper()
	path := filepath.Join(e.dataDir, "config.toml")
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(old, []byte("\n"+toml)...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// appendType adds TOML lines to the top of types/<slug>.toml.
func (e *testEnv) prependType(t *testing.T, slug, toml string) {
	t.Helper()
	path := filepath.Join(e.dataDir, "types", slug+".toml")
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte(toml+"\n"), old...), 0o644); err != nil {
		t.Fatal(err)
	}
}

func frameAncestors(rec interface{ Header() http.Header }) string {
	csp := rec.Header().Get("Content-Security-Policy")
	_, fa, _ := strings.Cut(csp, "frame-ancestors ")
	fa, _, _ = strings.Cut(fa, ";")
	return fa
}

func TestFrameAncestorsLockedByDefault(t *testing.T) {
	env := newTestEnv(t)
	b := bookIntro(t, env, "2027-03-12T14:00:00Z")
	for _, p := range []string{"/", "/intro-call", "/intro-call?embed=1", "/b/" + b.RescheduleToken, "/nope", "/healthz", "/admin"} {
		if got := frameAncestors(env.get(p)); got != "'none'" {
			t.Errorf("GET %s frame-ancestors = %q, want 'none' with [embed] empty", p, got)
		}
	}
}

func TestFrameAncestorsAllowedOnPublicPagesOnly(t *testing.T) {
	env := newTestEnv(t)
	env.appendConfig(t, "[embed]\nallowed_origins = [\"https://WWW.Example.com\", \"http://localhost:8080\"]\n")
	b := bookIntro(t, env, "2027-03-12T14:00:00Z")
	want := "'self' https://www.example.com http://localhost:8080"
	for _, p := range []string{"/", "/intro-call", "/intro-call?embed=1", "/b/" + b.RescheduleToken + "?embed=1", "/nope"} {
		rec := env.get(p)
		if got := frameAncestors(rec); got != want {
			t.Errorf("GET %s frame-ancestors = %q, want %q", p, got, want)
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "default-src 'self'; ") {
			t.Errorf("GET %s CSP = %q, want default-src 'self' kept", p, csp)
		}
	}
	// The booking post inside the frame answers with a frameable redirect too.
	rec := env.postForm("/intro-call", url.Values{
		"start": {"2027-03-12T15:00:00Z"}, "name": {"Ann"}, "email": {"ann@example.com"}, "embed": {"1"},
	})
	if got := frameAncestors(rec); got != want {
		t.Errorf("POST /intro-call frame-ancestors = %q", got)
	}
	for _, p := range []string{"/admin", "/admin/sign-in", "/api/v1/event-types", "/mcp", "/healthz", "/llms.txt", "/.well-known/penciled.json", env.srv.AssetPath("penciled.css"), "/static/brand.css"} {
		if got := frameAncestors(env.get(p)); got != "'none'" {
			t.Errorf("GET %s frame-ancestors = %q, want 'none'", p, got)
		}
	}
}

func TestEmbedModeIsChromelessAndKeepsItself(t *testing.T) {
	env := newTestEnv(t)
	plain := env.get("/intro-call?day=2027-03-12").Body.String()
	for _, want := range []string{"Scheduled with penciled", "All services"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("normal page lacks %q", want)
		}
	}

	rec := env.get("/intro-call?day=2027-03-12&embed=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("embed status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, gone := range []string{"Scheduled with penciled", "All services"} {
		if strings.Contains(body, gone) {
			t.Errorf("embed page still shows %q", gone)
		}
	}
	for _, want := range []string{`<body class="embed">`, `name="embed" value="1"`, "day=2027-03-12&amp;embed=1&amp;tz="} {
		if !strings.Contains(body, want) {
			t.Errorf("embed page lacks %q", want)
		}
	}

	// Booking keeps embed through the redirect and on the manage page.
	rec = env.postForm("/intro-call", url.Values{
		"start": {"2027-03-12T14:00:00Z"}, "name": {"Ann"}, "email": {"ann@example.com"}, "embed": {"1"},
	})
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(loc, "/b/") || !strings.HasSuffix(loc, "?embed=1") {
		t.Fatalf("POST embed = %d %q, want 303 to /b/<token>?embed=1", rec.Code, loc)
	}
	page := env.get(loc).Body.String()
	for _, want := range []string{`<body class="embed">`, "action=reschedule&amp;embed=1", "action=cancel&amp;embed=1"} {
		if !strings.Contains(page, want) {
			t.Errorf("embed booking page lacks %q", want)
		}
	}
	if strings.Contains(page, "Scheduled with penciled") {
		t.Error("embed booking page shows the footer")
	}
	cancelPage := env.get(loc + "&action=cancel").Body.String()
	if !strings.Contains(cancelPage, `name="embed" value="1"`) {
		t.Error("embed cancel form lacks the embed field")
	}
	token := strings.TrimSuffix(strings.TrimPrefix(loc, "/b/"), "?embed=1")
	rec = env.postForm("/b/"+token+"/cancel", url.Values{"embed": {"1"}})
	if got := rec.Header().Get("Location"); got != "/b/"+token+"?embed=1" {
		t.Errorf("cancel redirect = %q, want embed kept", got)
	}
}

func onePNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBrandAccentAndLogoOnPublicPages(t *testing.T) {
	env := newTestEnv(t)
	plain := env.get("/").Body.String()
	if strings.Contains(plain, "/static/brand.css") || strings.Contains(plain, "brand-logo") {
		t.Fatal("unbranded page links brand assets")
	}
	if css := env.get("/static/brand.css").Body.String(); strings.Contains(css, "--brand:") {
		t.Errorf("brand.css without an accent = %q, want empty", css)
	}

	rel, err := config.WriteLogo(env.dataDir, onePNG(t))
	if err != nil {
		t.Fatal(err)
	}
	env.appendConfig(t, "[brand]\naccent = \"#1F3A93\"\nlogo = \""+rel+"\"\n")

	for _, p := range []string{"/", "/intro-call", "/nope"} {
		body := env.get(p).Body.String()
		for _, want := range []string{`<link rel="stylesheet" href="/static/brand.css?v=`, `<img class="brand-logo" src="/static/logo?v=`, `alt="Fixture Plumbing &amp; Heating"`} {
			if !strings.Contains(body, want) {
				t.Errorf("GET %s lacks %q", p, want)
			}
		}
	}

	rec := env.get("/static/brand.css?v=x")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("brand.css = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	css := rec.Body.String()
	for _, want := range []string{"--brand:#1f3a93", "--on-brand:#ffffff", "--brand-text:", "prefers-color-scheme: dark"} {
		if !strings.Contains(css, want) {
			t.Errorf("brand.css lacks %q:\n%s", want, css)
		}
	}

	rec = env.get("/static/logo?v=1")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("logo = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "sandbox") {
		t.Errorf("logo CSP = %q", csp)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("logo lacks nosniff")
	}

	// A logo swapped for markup on disk is neither served nor shown.
	if err := os.WriteFile(filepath.Join(env.dataDir, filepath.FromSlash(rel)), []byte(`<svg onload="alert(1)"/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := env.get("/static/logo"); rec.Code != http.StatusNotFound {
		t.Errorf("swapped logo served: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if body := env.get("/").Body.String(); strings.Contains(body, "brand-logo") {
		t.Error("page shows a logo that fails the check")
	}
}

func TestPrefillFromQuery(t *testing.T) {
	env := newTestEnv(t)
	rec := env.get("/intro-call?day=2027-03-12&name=+Ann+Lee+&email=ann%40example.com&phone=555+123+4567")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`id="visitor-name" name="name" type="text" autocomplete="name" maxlength="200" required value="Ann Lee"`, `value="ann@example.com"`, "name=Ann&#43;Lee"} {
		if !strings.Contains(body, want) {
			t.Errorf("prefilled page lacks %q", want)
		}
	}
	// A meeting has no phone field, so a phone in the link is not carried.
	if strings.Contains(body, "555") {
		t.Error("meeting page carries the phone")
	}
	// Nothing was booked.
	if list, _ := env.svc.List(context.Background(), booking.Filter{}); len(list) != 0 {
		t.Fatalf("prefill booked %d", len(list))
	}

	// Markup is escaped; overlong values and control characters are dropped.
	rec = env.get("/intro-call?name=" + url.QueryEscape(`"><script>alert(1)</script>`) + "&email=" + strings.Repeat("a", 300) + "%40x.com")
	body = rec.Body.String()
	if strings.Contains(body, "<script>alert(1)") {
		t.Fatal("prefill not escaped")
	}
	if !strings.Contains(body, `value="&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;"`) {
		t.Error("escaped name missing")
	}
	if strings.Contains(body, strings.Repeat("a", 300)) {
		t.Error("overlong email prefilled")
	}
	rec = env.get("/intro-call?name=Ann%0aBcc:%20x")
	if strings.Contains(rec.Body.String(), "Bcc") {
		t.Error("name with a newline prefilled")
	}
}

func TestPrefillVisitPhoneAndPostal(t *testing.T) {
	env := newEnvFrom(t, "service")
	rec := env.get("/service-visit?postal=32110&name=Ann&email=ann%40example.com&phone=555+123+4567")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`value="Ann"`, `value="ann@example.com"`, `value="555 123 4567"`, `value="32110"`, "We serve 32110"} {
		if !strings.Contains(body, want) {
			t.Errorf("visit prefill lacks %q", want)
		}
	}
	// Without a postal code the check form keeps what the link filled in.
	body = env.get("/service-visit?name=Ann&phone=555+123+4567").Body.String()
	for _, want := range []string{`name="name" value="Ann"`, `name="phone" value="555 123 4567"`, `name="action" value="check_postal"`} {
		if !strings.Contains(body, want) {
			t.Errorf("postal check form lacks %q", want)
		}
	}
}

func bookIntro(t *testing.T, env *testEnv, start string) booking.Booking {
	t.Helper()
	st, _ := time.Parse(time.RFC3339, start)
	b, err := env.svc.Book(context.Background(), booking.Request{
		Type: "intro-call", Start: st, Name: "Ann", Email: "ann@example.com", TimeZone: "America/New_York",
	}, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCancelCutoffLocksSelfService(t *testing.T) {
	env := newTestEnv(t)
	env.prependType(t, "intro-call", `cancel_cutoff = "48h"`)
	// fixedNow is Monday 2027-03-01 12:00Z. 14:00Z on Tuesday is 26 hours away.
	near := bookIntro(t, env, "2027-03-02T14:00:00Z")
	far := bookIntro(t, env, "2027-03-12T14:00:00Z")

	page := env.get("/b/" + near.RescheduleToken)
	body := page.Body.String()
	wantAll(t, "locked", body, "Bookmark it or copy the link to view your booking again.")
	wantNone(t, "locked", body, "view, change or cancel")
	for _, want := range []string{"too close to the start to cancel or reschedule online", "Add to calendar"} {
		if !strings.Contains(body, want) {
			t.Errorf("locked page lacks %q", want)
		}
	}
	for _, gone := range []string{"?action=reschedule", "?action=cancel"} {
		if strings.Contains(body, gone) {
			t.Errorf("locked page offers %q", gone)
		}
	}
	if strings.Contains(env.get("/b/"+near.RescheduleToken+"?action=cancel").Body.String(), "Confirm cancellation") {
		t.Error("locked booking shows the cancel form")
	}

	rec := env.postForm("/b/"+near.CancelToken+"/cancel", url.Values{})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "too close to the start to cancel this booking online") {
		t.Errorf("locked cancel = %d\n%s", rec.Code, rec.Body.String())
	}
	rec = env.postForm("/b/"+near.RescheduleToken+"/reschedule", url.Values{"start": {"2027-03-12T15:00:00Z"}})
	if rec.Code != http.StatusForbidden {
		t.Errorf("locked reschedule = %d", rec.Code)
	}
	got, err := env.svc.Get(context.Background(), booking.ByID(near.ID))
	if err != nil || got.Status != booking.StatusConfirmed || !got.Start.Equal(near.Start) {
		t.Fatalf("locked booking changed: %+v %v", got, err)
	}

	// The owner can still cancel it.
	if _, err := env.svc.Cancel(context.Background(), booking.ByID(near.ID), fixedNow); err != nil {
		t.Errorf("owner cancel inside the cutoff: %v", err)
	}

	// A booking further out says when online changes close, and can change.
	body = env.get("/b/" + far.RescheduleToken).Body.String()
	for _, want := range []string{"until 2 days before the start", "?action=reschedule", "?action=cancel"} {
		if !strings.Contains(body, want) {
			t.Errorf("open booking page lacks %q", want)
		}
	}
	if !strings.Contains(env.get("/intro-call").Body.String(), "until 2 days before the start") {
		t.Error("picker does not state the cutoff")
	}
	rec = env.postForm("/b/"+far.CancelToken+"/cancel", url.Values{})
	if rec.Code != http.StatusSeeOther {
		t.Errorf("cancel outside the cutoff = %d", rec.Code)
	}
}

// breakFile puts line at the top of a settings file.
func (e *testEnv) breakFile(t *testing.T, name, line string) {
	t.Helper()
	path := filepath.Join(e.dataDir, name)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte(line+"\n"), good...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Cancelling depends on the service's own cutoff and nothing else, so an
// error in another setting neither blocks it nor lifts the cutoff. Moving a
// booking needs every setting. The booking is 26 hours away.
func TestCutoffWhileSettingsHaveErrors(t *testing.T) {
	const intro = "types/intro-call.toml"
	unreadable := func(t *testing.T, env *testEnv) { // a folder in the file's place
		path := filepath.Join(env.dataDir, intro)
		if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o755)); err != nil {
			t.Fatal(err)
		}
	}
	line := func(file, text string) func(*testing.T, *testEnv) {
		return func(t *testing.T, env *testEnv) { env.breakFile(t, file, text) }
	}
	for _, c := range []struct {
		name, cutoff       string // cutoff "" leaves the key out
		damage             func(*testing.T, *testEnv)
		cancel, reschedule int
	}{
		{"no cutoff, settings broken", "", line("config.toml", "not toml"), 303, 503},
		{"no cutoff, service setting broken", "", line(intro, `archived = "maybe"`), 303, 503},
		{"zero, settings broken", "0m", line("config.toml", "not toml"), 303, 503},
		{"zero, service setting broken", "0m", line(intro, "unknown_key = 1"), 303, 503},
		{"outside, settings broken", "24h", line("config.toml", "not toml"), 303, 503},
		{"outside, service setting broken", "24h", line(intro, "unknown_key = 1"), 303, 503},
		{"inside, settings broken", "48h", line("config.toml", "not toml"), 403, 403},
		{"inside, service setting broken", "48h", line(intro, "unknown_key = 1"), 403, 403},
		{"malformed duration", "", line(intro, `cancel_cutoff = "two days"`), 503, 503},
		{"malformed type", "", line(intro, "cancel_cutoff = 48"), 503, 503},
		{"over the maximum", "", line(intro, `cancel_cutoff = "721h"`), 503, 503},
		{"file is not TOML", "48h", line(intro, "not toml"), 503, 503},
		{"file cannot be read", "", unreadable, 503, 503},
		{"service is gone", "48h", func(t *testing.T, env *testEnv) {
			if err := os.Remove(filepath.Join(env.dataDir, intro)); err != nil {
				t.Fatal(err)
			}
		}, 303, 500},
	} {
		t.Run(c.name, func(t *testing.T) {
			env := newTestEnv(t)
			if c.cutoff != "" {
				env.prependType(t, "intro-call", `cancel_cutoff = "`+c.cutoff+`"`)
			}
			b := bookIntro(t, env, "2027-03-02T14:00:00Z")
			c.damage(t, env)
			link := "/b/" + b.CancelToken

			page := env.get(link).Body.String()
			wantNone(t, "page", page, "?action=reschedule")
			if got := strings.Contains(page, "?action=cancel"); got != (c.cancel == 303) {
				t.Errorf("page offers cancel = %v, but posting it gives %d", got, c.cancel)
			}
			if got := strings.Contains(page, "too close to the start"); got != (c.cancel == 403) {
				t.Errorf("page says too close = %v", got)
			}
			if got := strings.Contains(page, "You cannot cancel or reschedule online right now"); got != (c.cancel == 503) {
				t.Errorf("page says changes are off = %v", got)
			}
			// The calendar file is offered exactly when it can be made.
			ics := env.get(link + "/booking.ics").Code
			if got := strings.Contains(page, "/booking.ics"); got != (ics == http.StatusOK) {
				t.Errorf("page offers the calendar file = %v, but it answers %d", got, ics)
			}

			rec := env.postForm(link+"/reschedule", url.Values{"start": {"2027-03-12T15:00:00Z"}})
			if rec.Code != c.reschedule {
				t.Errorf("reschedule = %d, want %d", rec.Code, c.reschedule)
			}
			if c.reschedule == 503 {
				wantAll(t, "reschedule", rec.Body.String(), "We cannot reschedule this booking online right now")
			}
			rec = env.postForm(link+"/cancel", url.Values{})
			if rec.Code != c.cancel {
				t.Errorf("cancel = %d, want %d", rec.Code, c.cancel)
			}
			if c.cancel == 503 {
				wantAll(t, "cancel", rec.Body.String(), "We cannot cancel this booking online right now")
				wantAll(t, "log", env.logText(), "cancel booking", "did not load")
			}
			got, err := env.svc.Get(context.Background(), booking.ByID(b.ID))
			if err != nil || !got.Start.Equal(b.Start) || (got.Status == booking.StatusCancelled) != (c.cancel == 303) {
				t.Errorf("stored booking: %+v %v", got, err)
			}
		})
	}
}

func TestCancelCutoffShowsContact(t *testing.T) {
	env := newTestEnv(t)
	env.prependType(t, "intro-call", `cancel_cutoff = "48h"`)
	path := filepath.Join(env.dataDir, "config.toml")
	src, _ := os.ReadFile(path)
	src = bytes.Replace(src, []byte(`time_zone = "America/New_York"`), []byte("time_zone = \"America/New_York\"\nphone = \"555 123 4567\"\nemail = \"office@example.com\""), 1)
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	b := bookIntro(t, env, "2027-03-02T14:00:00Z")
	body := env.get("/b/" + b.RescheduleToken).Body.String()
	for _, want := range []string{`href="tel:5551234567"`, "mailto:office@example.com"} {
		if !strings.Contains(body, want) {
			t.Errorf("locked page lacks contact %q", want)
		}
	}
}

func TestSpanLabel(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Minute:           "30 minutes",
		time.Minute:                "1 minute",
		time.Hour:                  "1 hour",
		24 * time.Hour:             "24 hours",
		48 * time.Hour:             "2 days",
		90 * time.Minute:           "1 hour 30 minutes",
		25*time.Hour + time.Minute: "25 hours 1 minute",
	} {
		if got := spanLabel(d); got != want {
			t.Errorf("spanLabel(%v) = %q, want %q", d, got, want)
		}
	}
}

// A var() naming a property nothing defines drops the whole declaration.
func TestStylesheetsUseOnlyDefinedProperties(t *testing.T) {
	files, err := filepath.Glob("static/*.css")
	if err != nil || len(files) == 0 {
		t.Fatalf("stylesheets: %v %v", files, err)
	}
	var css strings.Builder
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		css.Write(b)
	}
	defined := map[string]bool{}
	for _, m := range regexp.MustCompile(`(--[\w-]+)\s*:`).FindAllStringSubmatch(css.String(), -1) {
		defined[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`var\(\s*(--[\w-]+)`).FindAllStringSubmatch(css.String(), -1) {
		if !defined[m[1]] {
			t.Errorf("%s is used but never defined", m[1])
		}
	}
}
