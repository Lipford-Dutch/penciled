package admin_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/ops"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func TestAdminInlineErrorsAriaAndPreservedValues(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// Service form: invalid Monday hours + invalid length keeps typed values and sets aria attributes.
	rec := env.postForm("/admin/event-types", url.Values{
		"csrf_token":    {csrf},
		"name":          {"Advisory Call"},
		"description":   {"Line one\nLine two"},
		"kind":          {"exact"},
		"length":        {"-5"},
		"length_unit":   {"m"},
		"how_far_ahead": {"14"},
		"hours_mon":     {"not-a-time"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Appointment length:",
		"Monday hours:",
		`aria-invalid="true"`,
		`aria-describedby="err-hours_mon"`,
		`id="err-hours_mon"`,
		`href="#hours_mon"`,
		`value="Advisory Call"`,
		`value="not-a-time"`,
		"Line one\nLine two",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("service form error response missing %q", want)
		}
	}
	if strings.Contains(body, "hours.mon:") || strings.Contains(body, ".toml:") {
		t.Error("raw TOML key or file path leaked into error banner")
	}

	// Mail form: bad port produces plain "Port:" error with aria-invalid, not "mail.port:".
	mailPage := env.get("/admin/mail").Body.String()
	mrec := env.postForm("/admin/mail", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {extractFileHash(t, mailPage)},
		"host":       {"smtp.example.com"},
		"port":       {"abc"},
		"security":   {"starttls"},
		"from":       {"Shop <bookings@example.com>"},
	})
	if mrec.Code != http.StatusBadRequest {
		t.Fatalf("mail bad port status = %d, want 400", mrec.Code)
	}
	mbody := mrec.Body.String()
	if strings.Contains(mbody, "mail.port:") {
		t.Error("raw mail.port key leaked")
	}
	for _, want := range []string{"Port:", `aria-invalid="true"`, `aria-describedby="err-port"`, `value="smtp.example.com"`, `value="abc"`} {
		if !strings.Contains(mbody, want) {
			t.Errorf("mail error page missing %q", want)
		}
	}

	// Business form: bad travel minutes produces plain "Travel row 1 minutes:" error, not "service_area.travel[0].minutes".
	bizPage := env.get("/admin/business").Body.String()
	brec := env.postForm("/admin/business", url.Values{
		"csrf_token":                  {csrf},
		"file_hash":                   {extractFileHash(t, bizPage)},
		"business_name":               {"Acme Shop"},
		"time_zone":                   {"America/New_York"},
		"time_format":                 {"12h"},
		"mode":                        {"both"},
		"max_bookings_per_ip":         {"5"},
		"max_upcoming_per_email":      {"3"},
		"max_reschedules_per_booking": {"3"},
		"postal_codes":                {"32101"},
		"zone_name":                   {"north", "south"},
		"zone_codes":                  {"32101", "32102"},
		"travel_from":                 {"north"},
		"travel_to":                   {"south"},
		"travel_minutes":              {"fast"},
	})
	if brec.Code != http.StatusBadRequest {
		t.Fatalf("business bad travel status = %d, want 400", brec.Code)
	}
	bbody := brec.Body.String()
	if strings.Contains(bbody, "service_area.travel[0].minutes") {
		t.Error("raw service_area.travel[0].minutes leaked")
	}
	for _, want := range []string{"Travel row 1 minutes:", `aria-invalid="true"`, `aria-describedby="err-travel_minutes_0"`, `value="Acme Shop"`} {
		if !strings.Contains(bbody, want) {
			t.Errorf("business error page missing %q", want)
		}
	}
}

func TestMailTestFailureUsesAlertRole(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	cfg, _ := config.LoadConfig(env.dir)
	cfg.Mail = &config.Mail{
		Host:     "127.0.0.1",
		Port:     1, // closed port so test fails immediately
		Security: "none",
	}
	cfg.Mail.From.Address = "shop@example.com"
	cfg.Mail.OwnerTo.Address = "shop@example.com"
	fh, _ := config.ConfigHash(env.dir)
	if _, err := config.SaveConfig(env.dir, cfg, fh); err != nil {
		t.Fatal(err)
	}
	rec := env.postForm("/admin/mail/test", url.Values{"csrf_token": {csrf}, "test_to": {"shop@example.com"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("mail test status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `notice--danger" role="alert"`) {
		t.Errorf("mail test failure should use role=alert:\n%s", body)
	}
}

func TestDuration12hTimesAndMultilineDescriptionRoundTrip(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	rec := env.postForm("/admin/event-types", url.Values{
		"csrf_token":          {csrf},
		"name":                {"Kitchen Consult"},
		"description":         {"First line.\r\nSecond line."},
		"kind":                {"window"},
		"length":              {"90"},
		"length_unit":         {"m"},
		"buffer_before":       {"15"},
		"buffer_before_unit":  {"m"},
		"buffer_after":        {"0"},
		"buffer_after_unit":   {"m"},
		"minimum_notice":      {"2"},
		"minimum_notice_unit": {"d"},
		"how_far_ahead":       {"30"},
		"cancel_cutoff":       {"12"},
		"cancel_cutoff_unit":  {"h"},
		"daily_cap":           {"4"},
		"enabled":             {"1"},
		"hours_mon":           {"8am-12pm, 1:00 PM - 5:00 PM"},
		"win_start":           {"8:00 AM"},
		"win_end":             {"10am"},
		"win_capacity":        {"2"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create status = %d\n%s", rec.Code, rec.Body.String())
	}

	_, et, err := config.LoadType(env.dir, "kitchen-consult")
	if err != nil {
		t.Fatal(err)
	}
	if et.Length != 90*time.Minute || et.MinimumNotice != 48*time.Hour || et.CancelCutoff != 12*time.Hour {
		t.Errorf("durations = %v / %v / %v", et.Length, et.MinimumNotice, et.CancelCutoff)
	}
	if et.Description != "First line.\nSecond line." {
		t.Errorf("description = %q", et.Description)
	}
	if len(et.Hours[time.Monday]) != 2 || et.Hours[time.Monday][0].Start != 8*60 || et.Hours[time.Monday][1].End != 17*60 {
		t.Errorf("hours = %+v", et.Hours[time.Monday])
	}
	if len(et.Windows) != 1 || et.Windows[0].Start != 8*60 || et.Windows[0].End != 10*60 {
		t.Errorf("windows = %+v", et.Windows)
	}

	// Re-open edit form in 12h mode and verify friendly formatting.
	editBody := env.get("/admin/event-types/kitchen-consult").Body.String()
	for _, want := range []string{
		`8:00 AM - 12:00 PM, 1:00 PM - 5:00 PM`,
		`value="8:00 AM"`,
		`value="10:00 AM"`,
		"First line.\nSecond line.",
	} {
		if !strings.Contains(editBody, want) {
			t.Errorf("edit form missing %q", want)
		}
	}
}

func TestConfirmStepsForDestructiveActions(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	ctx := context.Background()

	// Seed an ICS feed, a CalDAV calendar, Google credentials, a day override, and an API token.
	cfg, _ := config.LoadConfig(env.dir)
	cfg.Calendar.ICS = []config.ICSFeed{{Name: "work", URL: "https://example.com/work.ics"}}
	cfg.Calendar.CalDAV = []config.CalDAV{{Name: "icloud", URL: "https://caldav.icloud.com/123/", Username: "u@icloud.com", PasswordEnv: "CALDAV_PW", Busy: true}}
	cfg.Calendar.Google = &config.Google{ClientID: "cid.apps.googleusercontent.com", ClientSecretEnv: "G_SEC"}
	cfg.Overrides = []config.DateOverride{{Date: "2027-07-04", Label: "Holiday", Closed: true}}
	fh, _ := config.ConfigHash(env.dir)
	if _, err := config.SaveConfig(env.dir, cfg, fh); err != nil {
		t.Fatal(err)
	}
	_, tok, err := ops.CreateToken(ctx, env.svc.Store, "bot", []string{ops.ScopeRead}, env.now)
	if err != nil {
		t.Fatal(err)
	}

	// Each confirm GET renders the .cancel-confirm panel with the right POST action.
	checks := []struct {
		url    string
		action string
	}{
		{"/admin/calendars?confirm=ics&name=work", `action="/admin/calendars/ics/remove"`},
		{"/admin/calendars?confirm=caldav&name=icloud", `action="/admin/calendars/caldav/remove"`},
		{"/admin/calendars?confirm=google-remove", `action="/admin/calendars/google/remove"`},
		{fmt.Sprintf("/admin/tokens?revoke=%d", tok.ID), fmt.Sprintf(`action="/admin/tokens/%d/revoke"`, tok.ID)},
		{"/admin/availability?remove=2027-07-04", `value="remove"`},
	}
	for _, c := range checks {
		rec := env.get(c.url)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", c.url, rec.Code)
		}
		body := rec.Body.String()
		_, panel, found := strings.Cut(body, `class="cancel-confirm"`)
		form, _, closed := strings.Cut(panel, "</form>")
		if !found || !closed || !strings.Contains(form, c.action) || !strings.Contains(form, `method="post"`) ||
			!strings.Contains(form, `name="csrf_token" value="`+csrf+`"`) {
			t.Errorf("GET %s missing confirmation POST with %q and session token", c.url, c.action)
		}
	}
}

func retryLocation(t *testing.T, env *testEnv, csrf, action, kind string, id int64) string {
	t.Helper()
	rec := env.postForm("/admin/delivery/"+action, url.Values{
		"csrf_token": {csrf}, "kind": {kind}, "id": {fmt.Sprint(id)},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("%s: status %d", action, rec.Code)
	}
	return rec.Header().Get("Location")
}

func claimWebhookAfterFailures(t *testing.T, env *testEnv, failures int, at time.Time) store.WebhookJob {
	t.Helper()
	ctx := t.Context()
	if _, err := env.st.CreateWebhook(ctx, "sink", "https://example.test", nil, env.now); err != nil {
		t.Fatal(err)
	}
	if err := env.st.QueueWebhookTest(ctx, 1, env.now); err != nil {
		t.Fatal(err)
	}
	// Leave enough time for the automatic backoff before the final claim.
	for i := 0; i < failures; i++ {
		now := at.Add(-time.Duration(failures-i) * 2 * time.Hour)
		job, err := env.st.ClaimWebhook(ctx, now)
		if err != nil || job.ID == 0 {
			t.Fatalf("claim %d: %v", i, err)
		}
		if err := env.st.FinishWebhook(ctx, job, 503, "", now); err != nil {
			t.Fatal(err)
		}
	}
	job, err := env.st.ClaimWebhook(ctx, at)
	if err != nil || job.ID == 0 || job.Attempts != failures {
		t.Fatalf("claim after %d failures: got %d attempts, %v", failures, job.Attempts, err)
	}
	return job
}

func TestDeliveryRetryDuringWebhookSend(t *testing.T) {
	for _, tc := range []struct {
		failures, code int
		state          string
	}{
		{1, 200, ""},
		{3, 503, "Retrying"},
		{7, 503, "Failed"},
	} {
		t.Run(fmt.Sprintf("%d prior failures", tc.failures), func(t *testing.T) {
			env := newTestEnv(t, true)
			csrf := env.signIn(t, "owner-secret-pass-123")
			claimAt := env.now
			if tc.code == 200 {
				// After a clock correction an interrupted retry has four minutes left.
				claimAt = env.now.Add(3 * time.Minute)
			}
			job := claimWebhookAfterFailures(t, env, tc.failures, claimAt)
			var locations []string
			for _, action := range []string{"retry", "retry-all"} {
				loc := retryLocation(t, env, csrf, action, store.DeliveryKindWebhook, job.ID)
				locations = append(locations, loc)
				body := env.get(loc).Body.String()
				wantNone(t, action, body, "queued to retry now", "no longer need", "will try again by itself")
				wantAll(t, action, body, "Nothing was queued.", "may be in the middle of a send.", "Check this page again in a few minutes.")
			}
			if err := env.st.FinishWebhook(t.Context(), job, tc.code, "", env.now); err != nil {
				t.Fatal(err)
			}
			for _, loc := range locations {
				body := env.get(loc).Body.String()
				wantNone(t, loc, body, "middle of a send", "queued to retry now", "no longer need")
				if tc.state == "" {
					wantAll(t, loc, body, "already queued, being sent or finished.")
				} else {
					wantAll(t, loc, body, tc.state, "Nothing was queued. Check the status below.")
				}
			}
		})
	}
}

func TestDeliveryRetryAlreadyQueued(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	job := claimWebhookAfterFailures(t, env, 7, env.now)
	if err := env.st.FinishWebhook(t.Context(), job, 503, "", env.now); err != nil {
		t.Fatal(err)
	}
	retry := func() string {
		return retryLocation(t, env, csrf, "retry", store.DeliveryKindWebhook, job.ID)
	}
	wantAll(t, "first retry", env.get(retry()).Body.String(), "Item queued to retry now.")
	loc := retry()
	body := env.get(loc).Body.String()
	wantAll(t, "queued", body, "already queued, being sent or finished.")
	wantNone(t, "queued", body, "no longer need")
	if _, err := env.st.PauseOutbound(t.Context(), "test", env.now); err != nil {
		t.Fatal(err)
	}
	body = env.get(loc).Body.String()
	wantAll(t, "paused", body, "Held", "Nothing was queued. Check the status below.")
	wantNone(t, "paused", body, "no longer need")
}

func TestDeliveryRetryWhileReminderSending(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	b := bookVisit(t, env)
	ctx := t.Context()
	if err := env.st.WithTx(ctx, func(tx *store.Tx) error {
		return tx.ScheduleReminders(ctx, b.ID, b.Start, []time.Duration{time.Hour}, env.now)
	}); err != nil {
		t.Fatal(err)
	}
	rems, err := env.st.Reminders(ctx, b.ID)
	if err != nil || len(rems) != 1 {
		t.Fatalf("reminders = %v, %v", rems, err)
	}
	id := rems[0].ID
	if ok, err := env.st.ClaimReminder(ctx, id, env.now); err != nil || !ok {
		t.Fatal("claim reminder", err)
	}
	// A webhook with the same numeric ID must not determine the reminder's message.
	if job := claimWebhookAfterFailures(t, env, 1, env.now); job.ID != id {
		t.Fatalf("wanted matching IDs, got webhook %d and reminder %d", job.ID, id)
	}
	loc := retryLocation(t, env, csrf, "retry", store.DeliveryKindReminder, id)
	body := env.get(loc).Body.String()
	wantAll(t, "sending", body, "already queued, being sent or finished.")
	wantNone(t, "sending", body, "no longer need", "middle of a send")
}

func TestDeliveryOffersRetryForInterruptedFirstSend(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	ctx := t.Context()
	if _, err := env.st.CreateWebhook(ctx, "sink", "https://example.test", nil, env.now); err != nil {
		t.Fatal(err)
	}
	if err := env.st.QueueWebhookTest(ctx, 1, env.now); err != nil {
		t.Fatal(err)
	}
	job, err := env.st.ClaimWebhook(ctx, env.now.Add(30*24*time.Hour))
	if err != nil || job.ID == 0 || job.Attempts != 0 {
		t.Fatal("first send", err)
	}
	page := env.get("/admin/delivery").Body.String()
	if n, err := env.st.FailedDeliveryCount(ctx, env.now); err != nil || n != 1 {
		t.Fatalf("interrupted first send count = %d, %v", n, err)
	}
	wantAll(t, "interrupted", page, `action="/admin/delivery/retry"`, "Retry all failed (1)")
	rec := env.postForm("/admin/delivery/retry", url.Values{
		"csrf_token": {csrf}, "kind": {store.DeliveryKindWebhook}, "id": {fmt.Sprint(job.ID)},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("retry: status %d", rec.Code)
	}
	wantAll(t, "retry", env.get(rec.Header().Get("Location")).Body.String(), "Item queued to retry now.")
	if next, err := env.st.ClaimWebhook(ctx, env.now); err != nil || next.EventID != job.EventID {
		t.Fatalf("could not reclaim the first send: %v", err)
	}
}

func TestDeliveryPageAndRetryAndDashboardLink(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	ctx := context.Background()

	// Enable mail so dashboard shows MailWarning.
	cfg, _ := config.LoadConfig(env.dir)
	cfg.Mail = &config.Mail{Host: "127.0.0.1", Port: 2525, Security: "none"}
	cfg.Mail.From.Address = "shop@example.com"
	cfg.Mail.OwnerTo.Address = "shop@example.com"
	fh, _ := config.ConfigHash(env.dir)
	if _, err := config.SaveConfig(env.dir, cfg, fh); err != nil {
		t.Fatal(err)
	}

	// Create a booking and a failed mail_outbox row + a failed calendar_events row.
	open, err := env.svc.Open(ctx, "intro-call", env.now, env.now.Add(14*24*time.Hour), env.now)
	if err != nil || len(open) == 0 {
		t.Fatalf("open = %d, %v", len(open), err)
	}
	b, err := env.svc.Book(ctx, booking.Request{
		Admin: true, Type: "intro-call", Start: open[0].Start, Name: "Sam", Email: "sam@example.com", TimeZone: "UTC",
	}, env.now)
	if err != nil {
		t.Fatal(err)
	}
	var mailID int64
	if err := env.svc.Store.WithTx(ctx, func(tx *store.Tx) error {
		id, err := tx.EnqueueMail(ctx, store.MailOutboxJob{BookingID: b.ID, Kind: store.MailKindConfirmation, CreatedAt: env.now, NextTryAt: env.now})
		if err != nil {
			return err
		}
		mailID = id
		return tx.PutCalendarEvent(ctx, store.CalendarEvent{
			BookingID: b.ID, Provider: "google", CalendarID: "primary",
			EventID: "ev-retry", State: store.EventPending, Attempts: 2, LastError: "503 unavailable",
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.svc.Store.MarkMailOutboxFailed(ctx, mailID, 3, "smtp timeout", env.now); err != nil {
		t.Fatal(err)
	}

	// Dashboard warning links to /admin/delivery.
	dash := env.get("/admin").Body.String()
	if !strings.Contains(dash, `href="/admin/delivery"`) {
		t.Errorf("dashboard warning does not link to /admin/delivery")
	}

	// Delivery page lists both failed items with appointment link and error.
	del := env.get("/admin/delivery").Body.String()
	for _, want := range []string{"Email and calendar delivery", "smtp timeout", "503 unavailable", fmt.Sprintf("/admin/bookings/%d", b.ID), "Retry all failed"} {
		if !strings.Contains(del, want) {
			t.Errorf("delivery page missing %q", want)
		}
	}

	// Single item retry.
	rec := env.postForm("/admin/delivery/retry", url.Values{
		"csrf_token": {csrf}, "kind": {store.DeliveryKindMail}, "id": {fmt.Sprintf("%d", mailID)},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("retry single status = %d", rec.Code)
	}
	// Retry all remaining.
	rec = env.postForm("/admin/delivery/retry-all", url.Values{"csrf_token": {csrf}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("retry all status = %d", rec.Code)
	}
	if n, _ := env.svc.Store.FailedDeliveryCount(ctx, env.now); n != 0 {
		t.Errorf("FailedDeliveryCount after retry = %d, want 0", n)
	}
}

func TestArchiveRestoreAndDeleteService(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	ctx := context.Background()

	// Archive intro-call.
	fh, _ := config.EventTypeHash(env.dir, "intro-call")
	rec := env.postForm("/admin/event-types/intro-call/archive", url.Values{"csrf_token": {csrf}, "file_hash": {fh}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("archive status = %d", rec.Code)
	}
	// Hidden from default admin list, visible with ?archived=1.
	list := env.get("/admin/event-types").Body.String()
	if strings.Contains(list, "/admin/event-types/intro-call") {
		t.Error("archived service shown in default admin list")
	}
	if !strings.Contains(list, "Show archived (1)") {
		t.Error("missing Show archived toggle")
	}
	archList := env.get("/admin/event-types?archived=1").Body.String()
	if !strings.Contains(archList, "Intro call") || !strings.Contains(archList, "Restore") {
		t.Error("archived service missing from ?archived=1 view")
	}

	// Restore intro-call.
	fh, _ = config.EventTypeHash(env.dir, "intro-call")
	rec = env.postForm("/admin/event-types/intro-call/restore", url.Values{"csrf_token": {csrf}, "file_hash": {fh}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("restore status = %d", rec.Code)
	}
	if !strings.Contains(env.get("/admin/event-types").Body.String(), "Intro call") {
		t.Error("restored service missing from admin list")
	}

	// Book on intro-call: delete must now be refused.
	open, err := env.svc.Open(ctx, "intro-call", env.now, env.now.Add(14*24*time.Hour), env.now)
	if err != nil || len(open) == 0 {
		t.Fatalf("open = %d, %v", len(open), err)
	}
	if _, err := env.svc.Book(ctx, booking.Request{
		Admin: true, Type: "intro-call", Start: open[0].Start, Name: "Ann", Email: "ann@example.com", TimeZone: "UTC",
	}, env.now); err != nil {
		t.Fatal(err)
	}
	rec = env.postForm("/admin/event-types/intro-call/delete", url.Values{"csrf_token": {csrf}})
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "err=has_bookings") {
		t.Fatalf("delete with bookings = %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	if _, _, err := config.LoadType(env.dir, "intro-call"); err != nil {
		t.Error("service with bookings was deleted")
	}

	// estimate-visit has 0 bookings: confirm step works and delete succeeds.
	conf := env.get("/admin/event-types/estimate-visit?action=delete").Body.String()
	if !strings.Contains(conf, `class="cancel-confirm"`) || !strings.Contains(conf, `/admin/event-types/estimate-visit/delete`) {
		t.Error("missing delete confirm step for service with 0 bookings")
	}
	rec = env.postForm("/admin/event-types/estimate-visit/delete", url.Values{"csrf_token": {csrf}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("delete with 0 bookings = %d", rec.Code)
	}
	if _, _, err := config.LoadType(env.dir, "estimate-visit"); err == nil {
		t.Error("service with 0 bookings was not deleted")
	}
}
