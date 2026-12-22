package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

func TestBrandFooterAndAutoHeightSnippets(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	// Save email footer and allowed_origins.
	rec := env.postMultipart(t, "/admin/brand", brandFields(t, env, csrf, map[string]string{
		"email_footer":    "Licensed & insured.\nCall with questions.",
		"allowed_origins": "https://www.example.com",
	}), "", nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/brand = %d\n%s", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Brand.EmailFooter != "Licensed & insured.\nCall with questions." {
		t.Errorf("EmailFooter = %q", cfg.Brand.EmailFooter)
	}

	// Reject footer over 500 characters.
	rec = env.postMultipart(t, "/admin/brand", brandFields(t, env, csrf, map[string]string{
		"email_footer": strings.Repeat("x", config.MaxEmailFooterRunes+1),
	}), "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("over-long email_footer = %d, want 400", rec.Code)
	}

	// Brand page includes both the All services index snippet and per-service snippet,
	// each with the auto-height listener script and without fixed height="900".
	body := env.get("/admin/brand").Body.String()
	for _, want := range []string{
		"All services",
		"/?embed=1",
		"/intro-call?embed=1",
		"penciled:resize",
		"addEventListener",
		"Licensed &amp; insured.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("brand page missing %q", want)
		}
	}
	if strings.Contains(body, `height=&#34;900&#34;`) || strings.Contains(body, `height="900"`) {
		t.Errorf("brand page still contains fixed 900px height")
	}
}

func TestOwnerCancelReasonStoredShownAndWebhoooked(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	ctx := context.Background()

	// Register a webhook for booking.canceled.
	if _, err := env.svc.Store.CreateWebhook(ctx, "hook", "https://hooks.example.com/in", []string{"booking.canceled"}, env.now); err != nil {
		t.Fatal(err)
	}

	b, err := env.svc.Book(ctx, booking.Request{
		Type:  "intro-call",
		Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name:  "Ann",
		Email: "ann@example.com",
	}, env.now)
	if err != nil {
		t.Fatal(err)
	}

	// Owner cancel confirmation page has the optional reason field.
	confirmBody := env.get("/admin/bookings/1?action=cancel").Body.String()
	if !strings.Contains(confirmBody, `name="reason"`) || !strings.Contains(confirmBody, "Reason (optional)") {
		t.Fatalf("admin cancel confirm page missing reason field")
	}

	// Submit owner cancel with reason.
	rec := env.postForm("/admin/bookings/1/cancel", url.Values{
		"csrf_token": {csrf},
		"reason":     {"Emergency repair"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST admin cancel = %d\n%s", rec.Code, rec.Body.String())
	}

	// Detail page shows the cancellation reason to the owner.
	detail := env.get("/admin/bookings/1").Body.String()
	if !strings.Contains(detail, "Cancellation reason") || !strings.Contains(detail, "Emergency repair") {
		t.Errorf("admin detail page missing cancel reason")
	}

	// Webhook payload includes reason.
	job, err := env.svc.Store.ClaimWebhook(ctx, env.now.Add(time.Second))
	if err != nil || job.ID == 0 {
		t.Fatalf("ClaimWebhook = %+v, %v", job, err)
	}
	var payload struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(job.Body), &payload); err != nil {
		t.Fatalf("unmarshal webhook body: %v", err)
	}
	if payload.Type != "booking.canceled" {
		t.Errorf("webhook type = %q, want booking.canceled", payload.Type)
	}
	if payload.Data["reason"] != "Emergency repair" {
		t.Errorf("webhook data.reason = %v, want %q", payload.Data["reason"], "Emergency repair")
	}

	// Booking record confirms ChangedByOwner.
	got, err := env.svc.Get(ctx, booking.ByID(b.ID))
	if err != nil {
		t.Fatal(err)
	}
	if got.ChangedBy != booking.ChangedByOwner || got.CancelReason != "Emergency repair" {
		t.Errorf("booking = %+v", got)
	}
}
