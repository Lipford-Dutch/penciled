package admin_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

func TestSingleCrewZeroCrewChrome(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")

	for _, path := range []string{"/admin/day", "/admin/bookings", "/admin/event-types/intro-call"} {
		rec := env.get(path)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(body, "All crews") || strings.Contains(body, "Eligible crews") || strings.Contains(body, "Reassign crew") {
			t.Fatalf("single-crew %s leaked crew chrome", path)
		}
	}
}

func TestMultiCrewAdminFlowAndJobStatusActions(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	ctx := t.Context()

	// Add two crews via /admin/crews.
	for _, name := range []string{"Truck 1", "Truck 2"} {
		page := env.get("/admin/crews")
		if page.Code != http.StatusOK {
			t.Fatalf("GET /admin/crews = %d", page.Code)
		}
		csrf := extractCSRF(t, page.Body.String())
		fh, err := config.ConfigHash(env.dir)
		if err != nil {
			t.Fatal(err)
		}
		rec := env.postForm("/admin/crews", url.Values{
			"csrf_token": {csrf},
			"file_hash":  {fh},
			"action":     {"add"},
			"name":       {name},
			"active":     {"1"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("add crew %s = %d: %s", name, rec.Code, rec.Body.String())
		}
	}

	// Verify config now has 2 crews.
	cfg, err := config.LoadConfig(env.dir)
	if err != nil || !cfg.MultiCrew() {
		t.Fatalf("expected MultiCrew config, got %+v, %v", cfg, err)
	}

	// Book two overlapping intro-call slots on Monday 2027-03-08 14:00 UTC.
	slot := time.Date(2027, 3, 8, 14, 0, 0, 0, time.UTC)
	b1, err := env.svc.Book(ctx, booking.Request{
		Type: "intro-call", Start: slot, Name: "Ann", Email: "ann@example.com",
	}, env.now)
	if err != nil {
		t.Fatalf("Book 1: %v", err)
	}
	b2, err := env.svc.Book(ctx, booking.Request{
		Type: "intro-call", Start: slot, Name: "Bob", Email: "bob@example.com",
	}, env.now)
	if err != nil {
		t.Fatalf("Book 2: %v", err)
	}
	if b1.CrewSlug != "truck-1" || b2.CrewSlug != "truck-2" {
		t.Fatalf("crews = %q, %q; want truck-1, truck-2", b1.CrewSlug, b2.CrewSlug)
	}

	// /admin/day shows crew filter pills and grouped crew sections.
	dayPage := env.get("/admin/day?date=2027-03-08")
	if dayPage.Code != http.StatusOK {
		t.Fatalf("GET /admin/day = %d", dayPage.Code)
	}
	body := dayPage.Body.String()
	for _, want := range []string{"All crews", "Truck 1", "Truck 2", "Ann", "Bob"} {
		if !strings.Contains(body, want) {
			t.Fatalf("/admin/day missing %q", want)
		}
	}

	// Filter day sheet to truck-2 -> only Bob appears.
	t2Page := env.get("/admin/day?date=2027-03-08&crew=truck-2")
	if t2Page.Code != http.StatusOK {
		t.Fatalf("GET /admin/day?crew=truck-2 = %d", t2Page.Code)
	}
	if strings.Contains(t2Page.Body.String(), "Ann") || !strings.Contains(t2Page.Body.String(), "Bob") {
		t.Fatalf("day sheet crew filter failed")
	}

	// Filter /admin/bookings by crew.
	bkPage := env.get("/admin/bookings?crew=truck-1")
	if bkPage.Code != http.StatusOK {
		t.Fatalf("GET /admin/bookings?crew=truck-1 = %d", bkPage.Code)
	}
	if !strings.Contains(bkPage.Body.String(), "Ann") || strings.Contains(bkPage.Body.String(), "Bob") {
		t.Fatalf("/admin/bookings crew filter failed")
	}

	// A meeting has no job-status actions.
	if body := env.get(fmt.Sprintf("/admin/bookings/%d", b1.ID)).Body.String(); strings.Contains(body, "/on-the-way") || strings.Contains(body, "/done") {
		t.Fatalf("meeting detail page offers job-status actions")
	}

	// A visit on its own day: "On the way" with a note, then "Mark done".
	visit, err := env.svc.Book(ctx, booking.Request{
		Type: "estimate-visit", Start: time.Date(2027, 3, 8, 13, 0, 0, 0, time.UTC), Name: "Cy", Email: "cy@example.com",
		Phone: "555 123 4567", Street: "1 Main St", City: "Town", PostalCode: "32101",
	}, env.now)
	if err != nil {
		t.Fatalf("Book visit: %v", err)
	}
	env.now = time.Date(2027, 3, 8, 13, 30, 0, 0, time.UTC)
	detail := env.get(fmt.Sprintf("/admin/bookings/%d", visit.ID))
	if detail.Code != http.StatusOK {
		t.Fatalf("GET detail = %d", detail.Code)
	}
	csrf := extractCSRF(t, detail.Body.String())
	otwRec := env.postForm(fmt.Sprintf("/admin/bookings/%d/on-the-way", visit.ID), url.Values{
		"csrf_token": {csrf},
		"note":       {"20 minutes out"},
	})
	if otwRec.Code != http.StatusSeeOther {
		t.Fatalf("POST on-the-way = %d: %s", otwRec.Code, otwRec.Body.String())
	}
	doneRec := env.postForm(fmt.Sprintf("/admin/bookings/%d/done", visit.ID), url.Values{
		"csrf_token": {csrf},
	})
	if doneRec.Code != http.StatusSeeOther {
		t.Fatalf("POST done = %d: %s", doneRec.Code, doneRec.Body.String())
	}

	updated, err := env.svc.Get(ctx, booking.ByID(visit.ID))
	if err != nil {
		t.Fatal(err)
	}
	if updated.OnTheWaySent.IsZero() || updated.OnTheWayNote != "20 minutes out" || updated.CompletedAt.IsZero() {
		t.Fatalf("status timestamps not persisted: %+v", updated)
	}

	// After sending, detail page shows status pills, Undo, and no duplicate send buttons.
	afterBody := env.get(fmt.Sprintf("/admin/bookings/%d", visit.ID)).Body.String()
	if !strings.Contains(afterBody, "On the way ·") || !strings.Contains(afterBody, "20 minutes out") || !strings.Contains(afterBody, "Sending in a moment") {
		t.Fatalf("detail page missing held status")
	}
	if strings.Contains(afterBody, fmt.Sprintf(`action="/admin/bookings/%d/on-the-way"`, visit.ID)) ||
		strings.Contains(afterBody, fmt.Sprintf(`action="/admin/bookings/%d/done"`, visit.ID)) {
		t.Fatalf("detail page still shows duplicate send forms")
	}

	// Webhooks page accepts booking.on_the_way and booking.completed.
	whPage := env.get("/admin/webhooks")
	if whPage.Code != http.StatusOK {
		t.Fatalf("GET /admin/webhooks = %d", whPage.Code)
	}
	whCSRF := extractCSRF(t, whPage.Body.String())
	whRec := env.postForm("/admin/webhooks", url.Values{
		"csrf_token": {whCSRF},
		"name":       {"Dispatch"},
		"url":        {"https://example.test/dispatch"},
		"event":      {"booking.on_the_way", "booking.completed"},
	})
	if whRec.Code != http.StatusOK || !strings.Contains(whRec.Body.String(), "whsec_") {
		t.Fatalf("POST /admin/webhooks with status events = %d", whRec.Code)
	}
}
