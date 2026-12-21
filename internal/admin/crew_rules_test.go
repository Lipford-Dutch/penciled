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

func TestCrewRemovalGuardAndConfirmStep(t *testing.T) {
	env := newTestEnv(t, true)
	env.signIn(t, "owner-secret-pass-123")
	ctx := t.Context()

	// Add two crews.
	for _, name := range []string{"Truck 1", "Truck 2"} {
		page := env.get("/admin/crews")
		csrf := extractCSRF(t, page.Body.String())
		fh, _ := config.ConfigHash(env.dir)
		rec := env.postForm("/admin/crews", url.Values{
			"csrf_token": {csrf},
			"file_hash":  {fh},
			"action":     {"add"},
			"name":       {name},
			"active":     {"1"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("add crew %s = %d", name, rec.Code)
		}
	}

	// Book an upcoming appointment on Truck 1.
	slot := time.Date(2027, 3, 8, 14, 0, 0, 0, time.UTC)
	b1, err := env.svc.Book(ctx, booking.Request{
		Type: "intro-call", Start: slot, Name: "Ann", Email: "ann@example.com",
	}, env.now)
	if err != nil {
		t.Fatalf("book: %v", err)
	}

	// Attempting to remove Truck 1 while it has an upcoming confirmed booking must be refused
	// and list the appointment with a link to reassign.
	page := env.get("/admin/crews")
	csrf := extractCSRF(t, page.Body.String())
	fh, _ := config.ConfigHash(env.dir)
	rec := env.postForm("/admin/crews", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
		"action":     {"remove"},
		"slug":       {"truck-1"},
		"confirm":    {"1"},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("remove crew with upcoming booking = %d, want 409", rec.Code)
	}
	body := rec.Body.String()
	wantLink := fmt.Sprintf("/admin/bookings/%d", b1.ID)
	if !strings.Contains(body, wantLink) || !strings.Contains(body, "Ann") {
		t.Fatalf("blocked removal response missing link %q or customer name: %s", wantLink, body)
	}
	cfg, _ := config.LoadConfig(env.dir)
	if cfg.CrewBySlug("truck-1") == nil {
		t.Fatalf("truck-1 was removed despite upcoming booking")
	}

	// GET ?remove=truck-1 shows the blocked appointment with a link to reassign.
	blockedGet := env.get("/admin/crews?remove=truck-1")
	if blockedGet.Code != http.StatusOK || !strings.Contains(blockedGet.Body.String(), fmt.Sprintf("/admin/bookings/%d", b1.ID)) {
		t.Fatalf("GET /admin/crews?remove=truck-1 did not list blocked appointment")
	}

	// GET ?remove=truck-2 shows the confirmation step without removing truck-2.
	confirmGet := env.get("/admin/crews?remove=truck-2")
	if confirmGet.Code != http.StatusOK || !strings.Contains(confirmGet.Body.String(), "Confirm removal") {
		t.Fatalf("GET /admin/crews?remove=truck-2 missing confirm step")
	}

	// Removing Truck 2 (no bookings) without confirm=1 must not remove it.
	recNoConfirm := env.postForm("/admin/crews", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
		"action":     {"remove"},
		"slug":       {"truck-2"},
	})
	if recNoConfirm.Code == http.StatusSeeOther {
		t.Fatalf("remove without confirm should not succeed directly")
	}
	cfg, _ = config.LoadConfig(env.dir)
	if cfg.CrewBySlug("truck-2") == nil {
		t.Fatalf("truck-2 was removed without confirm step")
	}

	// Removing Truck 2 WITH confirm=1 succeeds.
	recConfirm := env.postForm("/admin/crews", url.Values{
		"csrf_token": {csrf},
		"file_hash":  {fh},
		"action":     {"remove"},
		"slug":       {"truck-2"},
		"confirm":    {"1"},
	})
	if recConfirm.Code != http.StatusSeeOther {
		t.Fatalf("confirmed remove = %d: %s", recConfirm.Code, recConfirm.Body.String())
	}
	cfg, _ = config.LoadConfig(env.dir)
	if cfg.CrewBySlug("truck-2") != nil {
		t.Fatalf("truck-2 still present after confirmed removal")
	}

	// Webhooks page lists and accepts booking.reassigned.
	whPage := env.get("/admin/webhooks")
	if !strings.Contains(whPage.Body.String(), "booking.reassigned") {
		t.Fatalf("/admin/webhooks missing booking.reassigned event")
	}
	whCSRF := extractCSRF(t, whPage.Body.String())
	whRec := env.postForm("/admin/webhooks", url.Values{
		"csrf_token": {whCSRF},
		"name":       {"Dispatch"},
		"url":        {"https://example.test/dispatch"},
		"event":      {"booking.reassigned"},
	})
	if whRec.Code != http.StatusOK || !strings.Contains(whRec.Body.String(), "whsec_") {
		t.Fatalf("POST /admin/webhooks with booking.reassigned = %d", whRec.Code)
	}

	// Business settings form saves holidays = "us".
	bizPage := env.get("/admin/business")
	bizCSRF := extractCSRF(t, bizPage.Body.String())
	fh, _ = config.ConfigHash(env.dir)
	bizRec := env.postForm("/admin/business", url.Values{
		"csrf_token":    {bizCSRF},
		"file_hash":     {fh},
		"business_name": {"Acme"},
		"time_zone":     {"America/New_York"},
		"time_format":   {"12h"},
		"holidays":      {"us"},
	})
	if bizRec.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/business with holidays = %d: %s", bizRec.Code, bizRec.Body.String())
	}
	cfg, err = config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Business.Holidays != "us" {
		t.Fatalf("Business.Holidays = %q, want us", cfg.Business.Holidays)
	}
}
