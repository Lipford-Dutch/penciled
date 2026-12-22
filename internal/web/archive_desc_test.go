package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

func TestArchivedServicePublicPage(t *testing.T) {
	env := newTestEnv(t)
	_, et, err := config.LoadType(env.dataDir, "intro-call")
	if err != nil {
		t.Fatal(err)
	}
	et.Archived = true
	fh, _ := config.EventTypeHash(env.dataDir, et.Slug)
	if _, err := config.SaveEventType(env.dataDir, et, fh); err != nil {
		t.Fatal(err)
	}

	// Hidden from index.
	idx := env.get("/")
	if strings.Contains(idx.Body.String(), "/intro-call") {
		t.Error("archived service still listed on index")
	}

	// Direct link returns 410 "no longer available".
	rec := env.get("/intro-call")
	if rec.Code != http.StatusGone {
		t.Fatalf("GET /intro-call status = %d, want 410", rec.Code)
	}
	if !strings.Contains(strings.ToLower(rec.Body.String()), "no longer available") {
		t.Errorf("expected 'no longer available' in body:\n%s", rec.Body.String())
	}
}

func TestMultilineDescriptionOnPublicPage(t *testing.T) {
	env := newTestEnv(t)
	_, et, err := config.LoadType(env.dataDir, "intro-call")
	if err != nil {
		t.Fatal(err)
	}
	et.Description = "First line.\nSecond line."
	fh, _ := config.EventTypeHash(env.dataDir, et.Slug)
	if _, err := config.SaveEventType(env.dataDir, et, fh); err != nil {
		t.Fatal(err)
	}
	rec := env.get("/intro-call")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "First line.\nSecond line.") {
		t.Errorf("public page did not preserve description newline")
	}
}

func TestRescheduleCancelledBookingPlainError(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	open, err := env.svc.Open(ctx, "intro-call", fixedNow, fixedNow.Add(14*24*time.Hour), fixedNow)
	if err != nil || len(open) < 2 {
		t.Fatalf("open = %d, %v", len(open), err)
	}
	b, err := env.svc.Book(ctx, booking.Request{
		Type: "intro-call", Start: open[0].Start, Name: "Ann", Email: "ann@example.com", TimeZone: "UTC",
	}, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.Cancel(ctx, booking.ByToken(b.CancelToken), fixedNow); err != nil {
		t.Fatal(err)
	}
	rec := env.postForm("/b/"+b.RescheduleToken+"/reschedule", url.Values{
		"start": {open[1].Start.UTC().Format(time.RFC3339)},
	})
	body := rec.Body.String()
	if strings.Contains(body, "booking: is cancelled") {
		t.Errorf("raw booking error leaked to visitor:\n%s", body)
	}
	if !strings.Contains(body, "already been cancelled") {
		t.Errorf("expected plain cancelled sentence:\n%s", body)
	}
}
