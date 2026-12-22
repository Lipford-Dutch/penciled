package web

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

func TestPublicPagesShowBusinessContactDetails(t *testing.T) {
	env := newTestEnv(t)
	env.appendConfig(t, "")
	// Without phone/email set, no contact-lines block appears on index or picker.
	if body := env.get("/").Body.String(); strings.Contains(body, `class="contact-lines"`) {
		t.Errorf("index showed contact-lines when phone/email unset")
	}
	if body := env.get("/intro-call").Body.String(); strings.Contains(body, `class="contact-lines"`) {
		t.Errorf("picker showed contact-lines when phone/email unset")
	}

	// Set business phone and email.
	env.setBusinessContact(t, "555-0142", "hello@example.com")

	for _, path := range []string{"/", "/intro-call"} {
		body := env.get(path).Body.String()
		for _, want := range []string{`class="contact-lines"`, "555-0142", "tel:5550142", "mailto:hello@example.com"} {
			if !strings.Contains(body, want) {
				t.Errorf("GET %s missing %q", path, want)
			}
		}
	}
}

func (e *testEnv) setBusinessContact(t *testing.T, phone, email string) {
	t.Helper()
	path := filepath.Join(e.dataDir, "config.toml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(raw), "[business]\n", "[business]\nphone = \""+phone+"\"\nemail = \""+email+"\"\n", 1)
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCustomerCancelReasonFieldAndVisibility(t *testing.T) {
	env := newTestEnv(t)
	b := bookIntro(t, env, "2027-03-12T14:00:00Z")

	// Cancel confirmation page has optional reason field.
	body := env.get("/b/" + b.CancelToken + "?action=cancel").Body.String()
	if !strings.Contains(body, `name="reason"`) || !strings.Contains(body, "Reason (optional)") {
		t.Fatalf("cancel confirm page missing reason field")
	}

	// Customer submits cancel with a reason.
	rec := env.postForm("/b/"+b.CancelToken+"/cancel", url.Values{"reason": {"My plans changed"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST cancel = %d, want 303", rec.Code)
	}
	got, err := env.svc.Get(context.Background(), booking.ByID(b.ID))
	if err != nil {
		t.Fatal(err)
	}
	if got.CancelReason != "My plans changed" {
		t.Errorf("stored CancelReason = %q, want %q", got.CancelReason, "My plans changed")
	}
	// Customer's own cancelled page does not echo their own reason back.
	after := env.get("/b/" + b.CancelToken).Body.String()
	if strings.Contains(after, "My plans changed") {
		t.Errorf("customer cancelled page should not show visitor-written reason")
	}

	// When the owner cancels and writes a reason, the customer page shows it.
	b2 := bookIntro(t, env, "2027-03-12T15:00:00Z")
	if _, err := env.svc.CancelWithReason(context.Background(), booking.ByID(b2.ID), "Shop closed for weather", time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	afterOwner := env.get("/b/" + b2.CancelToken).Body.String()
	if !strings.Contains(afterOwner, "Shop closed for weather") {
		t.Errorf("customer cancelled page missing owner-written cancel reason")
	}
}

func TestEmbedAutoHeightScriptAndOriginRule(t *testing.T) {
	env := newTestEnv(t)

	// Without allowed_origins, embed.js is NOT included even in embed mode.
	if body := env.get("/intro-call?embed=1").Body.String(); strings.Contains(body, "embed.js") {
		t.Errorf("embed.js loaded with empty allowed_origins")
	}

	env.appendConfig(t, "[embed]\nallowed_origins = [\"https://www.example.com\", \"http://localhost:8080\"]\n")

	// Non-embed page does NOT load embed.js.
	if body := env.get("/intro-call").Body.String(); strings.Contains(body, "embed.js") {
		t.Errorf("embed.js loaded without ?embed=1")
	}

	// Embed pages (index and picker) load embed.js with data-origins set to the canonical origins.
	for _, p := range []string{"/?embed=1", "/intro-call?embed=1"} {
		body := env.get(p).Body.String()
		if !strings.Contains(body, "embed.js") {
			t.Errorf("GET %s missing embed.js", p)
		}
		if !strings.Contains(body, `data-origins="https://www.example.com http://localhost:8080"`) {
			t.Errorf("GET %s missing expected data-origins attribute", p)
		}
	}

	// Verify static embed.js never posts to "*".
	scriptBytes, err := embeddedFS.ReadFile("static/embed.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(scriptBytes)
	if strings.Contains(script, `postMessage(msg, "*")`) || strings.Contains(script, `postMessage(msg, '*')`) {
		t.Errorf("embed.js must never postMessage to wildcard origin")
	}
	if !strings.Contains(script, `"penciled:resize"`) {
		t.Errorf("embed.js missing penciled:resize message type")
	}
}
