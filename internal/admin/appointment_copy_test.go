package admin_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

func TestAppointmentDeliveryLabelsAndNoteAccess(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	b := bookMorningVisit(t, env)
	for _, kind := range []string{store.MailKindOnTheWay, store.MailKindMeetingLink} {
		if err := env.st.RecordMail(t.Context(), store.MailLog{
			BookingID: b.ID, Kind: kind, RecipientRole: store.MailRoleVisitor,
			Status: store.MailStatusSent, At: env.now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.st.PutCalendarEvent(t.Context(), store.CalendarEvent{
		BookingID: b.ID, Provider: "google", CalendarID: "primary", EventID: "e1", State: store.EventAbandoned,
	}); err != nil {
		t.Fatal(err)
	}
	body := env.get(fmt.Sprintf("/admin/bookings/%d", b.ID)).Body.String()
	wantAll(t, "appointment", body, ">On the way<", ">Meeting link<", ">Customer<", ">Sent<", ">Calendar removed<", "Apps you give admin access can also read it.")
	wantNone(t, "appointment", body, "on_the_way", "meeting_link", ">visitor<", "abandoned", "Only you see this note")
}

func TestMissingServiceOnAppointments(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	b := bookMorningVisit(t, env)
	if err := os.Remove(filepath.Join(env.dir, "types", b.EventType+".toml")); err != nil {
		t.Fatal(err)
	}
	detail := env.get(fmt.Sprintf("/admin/bookings/%d?action=cancel", b.ID)).Body.String()
	wantAll(t, "detail", detail, `Appointment (<span class="mono">estimate-visit</span>)`, "You are cancelling the appointment for Cy")
	wantAll(t, "list", env.get("/admin/bookings").Body.String(), "Appointment (estimate-visit)")
	day := env.get("/admin/day?date=2027-03-08&action=close").Body.String()
	wantAll(t, "day", day, "Cy</a> · Appointment (estimate-visit)", "Cy · Appointment (estimate-visit)</a>")
	wantAll(t, "week", env.get("/admin/week?date=2027-03-08").Body.String(), "Appointment (estimate-visit)")
	wantAll(t, "CSV", env.get("/admin/bookings/export?tab=upcoming").Body.String(), ",estimate-visit,")
}

func TestDeliveryLabelsMatchAppointment(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	b := bookMorningVisit(t, env)
	ctx := t.Context()
	kinds := []string{"confirmation", "reschedule", "cancellation", "on_the_way", "completed", "meeting_link"}
	if err := env.st.WithTx(ctx, func(tx *store.Tx) error {
		for _, kind := range kinds {
			if _, err := tx.EnqueueMail(ctx, store.MailOutboxJob{
				BookingID: b.ID, Kind: kind, CreatedAt: env.now, NextTryAt: env.now.Add(time.Hour),
			}); err != nil {
				return err
			}
		}
		return tx.ScheduleReminders(ctx, b.ID, b.Start, []time.Duration{48 * time.Hour, 90 * time.Minute}, env.now)
	}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range kinds {
		if err := env.st.RecordMail(ctx, store.MailLog{
			BookingID: b.ID, Kind: kind, RecipientRole: store.MailRoleVisitor, Status: store.MailStatusFailed, At: env.now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	rems, err := env.st.Reminders(ctx, b.ID)
	if err != nil || len(rems) != 2 {
		t.Fatalf("reminders = %v, %v", rems, err)
	}
	for _, rem := range rems {
		if err := env.st.FinishReminder(ctx, rem.ID, store.ReminderFailed, 1, time.Time{}, "", env.now); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"/admin/delivery", fmt.Sprintf("/admin/bookings/%d", b.ID)} {
		body := env.get(path).Body.String()
		wantAll(t, path, body, ">Confirmation<", ">Appointment update<", ">Cancellation<", ">On the way<",
			">Visit completed<", ">Meeting link<", ">48h before<", ">90m before<", ">Failed<")
		wantNone(t, path, body, ">2880m before<", ">failed<")
	}
}

func TestSetupFinishedWhenAutomaticSignInFails(t *testing.T) {
	env := newTestEnv(t, false)
	db, err := sql.Open("sqlite", filepath.Join(env.dir, store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TRIGGER fail_session BEFORE INSERT ON admin_sessions BEGIN SELECT RAISE(FAIL, 'session unavailable'); END"); err != nil {
		t.Fatal(err)
	}
	rec := env.postForm("/admin/setup", url.Values{
		"csrf_token": {extractCSRF(t, env.get("/admin/setup").Body.String())},
		"password":   {"owner-secret-pass-123"}, "password_confirm": {"owner-secret-pass-123"},
		"business_name": {"Bright Spark Electric"}, "time_zone": {"America/Chicago"},
	})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("setup returned %d", rec.Code)
	}
	wantAll(t, "setup", rec.Body.String(), "Setup is complete", "Sign in with the password you just chose.")
	wantNone(t, "setup", rec.Body.String(), "Something went wrong", "session unavailable")
}
