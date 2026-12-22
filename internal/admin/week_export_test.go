package admin_test

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func TestWeekViewRenderingClosedHolidaysCrewAndLinks(t *testing.T) {
	env := newTestEnv(t, true)
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Business.Holidays = config.HolidaysUS
	cfg.Overrides = []config.DateOverride{
		{Date: "2027-07-07", Label: "Annual audit", Closed: true},
	}
	cfg.Crews = []config.Crew{
		{Slug: "truck-1", Name: "Truck 1", Active: true},
		{Slug: "truck-2", Name: "Truck 2", Active: true},
	}
	if _, err := config.SaveConfig(env.dir, cfg, ""); err != nil {
		t.Fatal(err)
	}

	// Book one appointment for truck-1 on Tue 2027-07-06 09:00 EDT (13:00Z)
	// and one for truck-2 on Thu 2027-07-08 10:00 EDT (14:00Z).
	b1, err := env.svc.Book(context.Background(), booking.Request{
		Type:     "intro-call",
		Start:    time.Date(2027, 7, 6, 13, 0, 0, 0, time.UTC),
		Name:     "Alice CrewOne",
		Email:    "alice@example.com",
		TimeZone: "America/New_York",
		CrewSlug: "truck-1",
	}, time.Date(2027, 7, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Book 1: %v", err)
	}
	b2, err := env.svc.Book(context.Background(), booking.Request{
		Type:     "intro-call",
		Start:    time.Date(2027, 7, 8, 14, 0, 0, 0, time.UTC),
		Name:     "Bob CrewTwo",
		Email:    "bob@example.com",
		TimeZone: "America/New_York",
		CrewSlug: "truck-2",
	}, time.Date(2027, 7, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Book 2: %v", err)
	}

	env.signIn(t, "owner-secret-pass-123")

	// Today and Appointments both link to /admin/week.
	if body := env.get("/admin/day?date=2027-07-06").Body.String(); !strings.Contains(body, `href="/admin/week?date=2027-07-06"`) {
		t.Errorf("/admin/day missing link to /admin/week")
	}
	if body := env.get("/admin/bookings").Body.String(); !strings.Contains(body, `href="/admin/week"`) {
		t.Errorf("/admin/bookings missing link to /admin/week")
	}

	// Week view renders 7 columns Mon-Sun, prev/next/this-week links, holiday & closed labels, crew filter, no scripts or inline styles.
	rec := env.get("/admin/week?date=2027-07-07")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/week: %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"July 5 – 11, 2027",
		"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday",
		`href="/admin/week?date=2027-06-28"`,
		`href="/admin/week?date=2027-07-12"`,
		`href="/admin/week">This week<`,
		"week-day--holiday",
		"Holiday · Independence Day (observed)",
		"week-day--closed",
		"Closed · Annual audit",
		"Alice CrewOne",
		fmt.Sprintf(`href="/admin/bookings/%d"`, b1.ID),
		"Bob CrewTwo",
		fmt.Sprintf(`href="/admin/bookings/%d"`, b2.ID),
		"Truck 1",
		"Truck 2",
		"All crews",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/admin/week missing %q", want)
		}
	}
	if strings.Contains(body, "<script") {
		t.Errorf("/admin/week must not include any <script> tag")
	}
	if strings.Contains(body, "style=") {
		t.Errorf("/admin/week must not include inline styles")
	}

	// Crew filter narrows appointments to truck-1.
	frec := env.get("/admin/week?date=2027-07-07&crew=truck-1")
	if frec.Code != http.StatusOK {
		t.Fatalf("GET /admin/week?crew=truck-1: %d", frec.Code)
	}
	fbody := frec.Body.String()
	if !strings.Contains(fbody, "Alice CrewOne") || strings.Contains(fbody, "Bob CrewTwo") {
		t.Errorf("crew filter did not isolate truck-1")
	}

	// Meetings mode hides crew filter and crew labels on /admin/week.
	setMode(t, env, config.ModeMeetings)
	mbody := env.get("/admin/week?date=2027-07-07").Body.String()
	if strings.Contains(mbody, "All crews") || strings.Contains(mbody, "week-appt__crew") {
		t.Errorf("meetings mode should hide crew filter and crew labels on /admin/week")
	}

	// Invalid date returns 400.
	if bad := env.get("/admin/week?date=not-a-date"); bad.Code != http.StatusBadRequest {
		t.Errorf("bad date status = %d, want 400", bad.Code)
	}
}

func TestBookingsCSVExportQuotingFormulaInjectionAndDateRange(t *testing.T) {
	env := newTestEnv(t, true)
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Crews = []config.Crew{
		{Slug: "truck-1", Name: "Truck 1", Active: true},
		{Slug: "truck-2", Name: "Truck 2", Active: true},
	}
	if _, err := config.SaveConfig(env.dir, cfg, ""); err != nil {
		t.Fatal(err)
	}

	// Seed a past booking and two upcoming bookings with quotes, commas,
	// newlines, formula-injection prefixes, and intake answers.
	seedN := 0
	seed := func(b store.Booking) int64 {
		t.Helper()
		seedN++
		if b.CancelToken == "" {
			b.CancelToken = fmt.Sprintf("cancel-%d", seedN)
		}
		if b.RescheduleToken == "" {
			b.RescheduleToken = fmt.Sprintf("resched-%d", seedN)
		}
		var id int64
		err := env.st.WithTx(context.Background(), func(tx *store.Tx) error {
			ins, err := tx.Insert(context.Background(), b)
			if err != nil {
				return err
			}
			id = ins.ID
			return nil
		})
		if err != nil {
			t.Fatalf("seed booking: %v", err)
		}
		return id
	}

	// env.now is 2027-03-01 12:00Z.
	seed(store.Booking{
		EventType: "intro-call",
		Kind:      "exact",
		Start:     time.Date(2027, 2, 15, 15, 0, 0, 0, time.UTC), // Past: 2027-02-15 10:00 EST
		End:       time.Date(2027, 2, 15, 15, 30, 0, 0, time.UTC),
		Name:      "Past Customer",
		Email:     "past@example.com",
		TimeZone:  "America/New_York",
		Status:    store.StatusConfirmed,
		CrewSlug:  "truck-1",
		ChangedBy: store.ChangedByVisitor,
		CreatedAt: time.Date(2027, 2, 10, 12, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2027, 2, 10, 12, 0, 0, 0, time.UTC),
	})
	seed(store.Booking{
		EventType:  "estimate-visit",
		Kind:       "window",
		Start:      time.Date(2027, 3, 8, 13, 0, 0, 0, time.UTC), // Upcoming: 2027-03-08 08:00-10:00 EST
		End:        time.Date(2027, 3, 8, 15, 0, 0, 0, time.UTC),
		Name:       `=HYPERLINK("http://evil","Click")`,
		Email:      "ann@example.com",
		Phone:      "+1 (386) 555-0142",
		Street:     "1 Main St, Apt \"B\"",
		City:       "Northtown",
		PostalCode: "32101",
		TimeZone:   "America/New_York",
		Note:       "@SUM(A1:A2)\nSecond line",
		Status:     store.StatusConfirmed,
		CrewSlug:   "truck-1",
		ChangedBy:  store.ChangedByAdmin,
		CreatedAt:  time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC),
		UpdatedAt:  time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC),
		Answers: []store.Answer{
			{QuestionID: "gate", Label: "Gate code", Kind: "text", Value: "-1234"},
			{QuestionID: "pets", Label: "Pets on site", Kind: "checkbox", Value: "yes"},
		},
	})
	seed(store.Booking{
		EventType: "intro-call",
		Kind:      "exact",
		Start:     time.Date(2027, 3, 20, 14, 0, 0, 0, time.UTC), // Upcoming: 2027-03-20 10:00 EDT
		End:       time.Date(2027, 3, 20, 14, 30, 0, 0, time.UTC),
		Name:      "March Twenty",
		Email:     "twenty@example.com",
		TimeZone:  "America/New_York",
		Status:    store.StatusCancelled,
		CrewSlug:  "truck-2",
		ChangedBy: store.ChangedByOwner,
		CreatedAt: time.Date(2027, 3, 1, 11, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2027, 3, 1, 11, 0, 0, 0, time.UTC),
	})

	// Unauthenticated request redirects to sign-in.
	if unauth := env.get("/admin/bookings/export"); unauth.Code != http.StatusSeeOther || !strings.HasPrefix(unauth.Header().Get("Location"), "/admin/sign-in") {
		t.Fatalf("unauthenticated export = %d %q", unauth.Code, unauth.Header().Get("Location"))
	}

	env.signIn(t, "owner-secret-pass-123")

	// Export upcoming tab: headers, RFC 4180 CRLF, quoting, formula-injection escaping, intake answer columns.
	rec := env.get("/admin/bookings/export?tab=upcoming")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/bookings/export?tab=upcoming: %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, "appointments-upcoming.csv") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	raw := rec.Body.String()
	if !strings.Contains(raw, "\r\n") {
		t.Errorf("expected RFC 4180 CRLF line endings")
	}

	rows, err := csv.NewReader(strings.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(rows) != 3 { // header + 2 upcoming bookings
		t.Fatalf("upcoming rows = %d, want 3", len(rows))
	}
	wantHeader := []string{
		"id", "date", "start", "end", "time zone", "status", "service", "crew",
		"customer name", "email", "phone", "street", "city", "postal code", "customer note",
		"meeting method", "meeting details", "Gate code", "Pets on site", "created", "changed by",
	}
	if strings.Join(rows[0], "|") != strings.Join(wantHeader, "|") {
		t.Errorf("header = %v\nwant     %v", rows[0], wantHeader)
	}
	r1 := rows[1]
	if r1[8] != `'=HYPERLINK("http://evil","Click")` {
		t.Errorf("formula '=' not escaped: %q", r1[8])
	}
	if r1[10] != "'+1 (386) 555-0142" {
		t.Errorf("formula '+' not escaped: %q", r1[10])
	}
	if r1[11] != `1 Main St, Apt "B"` {
		t.Errorf("street quoting round-trip failed: %q", r1[11])
	}
	if r1[14] != "'@SUM(A1:A2)\nSecond line" {
		t.Errorf("formula '@' / newline not preserved: %q", r1[14])
	}
	if r1[17] != "'-1234" {
		t.Errorf("formula '-' in intake answer not escaped: %q", r1[17])
	}
	if r1[18] != "Yes" {
		t.Errorf("checkbox intake answer = %q, want Yes", r1[18])
	}
	if r1[20] != store.ChangedByAdmin {
		t.Errorf("changed by = %q, want %q", r1[20], store.ChangedByAdmin)
	}

	// Past tab exports only the past booking.
	pastRec := env.get("/admin/bookings/export?tab=past")
	if pastRec.Code != http.StatusOK {
		t.Fatalf("GET past export: %d", pastRec.Code)
	}
	pastRows, err := csv.NewReader(strings.NewReader(pastRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(pastRows) != 2 || pastRows[1][8] != "Past Customer" {
		t.Errorf("past rows = %+v", pastRows)
	}

	// Date range filter spans past + upcoming within [2027-02-01, 2027-03-10].
	rangeRec := env.get("/admin/bookings/export?from=2027-02-01&to=2027-03-10")
	if rangeRec.Code != http.StatusOK {
		t.Fatalf("GET range export: %d", rangeRec.Code)
	}
	if cd := rangeRec.Header().Get("Content-Disposition"); !strings.Contains(cd, "appointments-2027-02-01-to-2027-03-10.csv") {
		t.Errorf("range Content-Disposition = %q", cd)
	}
	rangeRows, err := csv.NewReader(strings.NewReader(rangeRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rangeRows) != 3 || rangeRows[1][8] != "Past Customer" || rangeRows[2][1] != "2027-03-08" {
		t.Errorf("range rows = %+v", rangeRows)
	}

	// Crew filter applies to CSV export.
	crewRec := env.get("/admin/bookings/export?tab=upcoming&crew=truck-2")
	crewRows, err := csv.NewReader(strings.NewReader(crewRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(crewRows) != 2 || crewRows[1][8] != "March Twenty" {
		t.Errorf("crew export rows = %+v", crewRows)
	}

	// Invalid date range returns 400.
	if bad := env.get("/admin/bookings/export?from=2027-03-20&to=2027-03-01"); bad.Code != http.StatusBadRequest {
		t.Errorf("inverted range status = %d, want 400", bad.Code)
	}
	if bad := env.get("/admin/bookings/export?from=not-a-date"); bad.Code != http.StatusBadRequest {
		t.Errorf("bad from status = %d, want 400", bad.Code)
	}
}
