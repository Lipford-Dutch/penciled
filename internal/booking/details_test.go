package booking

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

// detailsSpy records the details hooks a Service calls.
type detailsSpy struct {
	tx, sync []string // "upcoming,email" per call
}

func (d *detailsSpy) Booked(context.Context, Booking) error               { return nil }
func (d *detailsSpy) Cancelled(context.Context, Booking) error            { return nil }
func (d *detailsSpy) Rescheduled(context.Context, Booking, Booking) error { return nil }
func (d *detailsSpy) OnDetailsTx(_ context.Context, _ *store.Tx, _, _ Booking, up, email bool) error {
	d.tx = append(d.tx, flags(up, email))
	return nil
}
func (d *detailsSpy) DetailsChanged(_ context.Context, _, _ Booking, up, email bool) error {
	d.sync = append(d.sync, flags(up, email))
	return nil
}

func flags(up, email bool) string {
	s := map[bool]string{true: "1", false: "0"}
	return s[up] + s[email]
}

// visitWithQuestion is the service fixture with a required question on
// the visit.
func visitWithQuestion(t *testing.T) *Service {
	t.Helper()
	dir := serviceDir(t)
	path := filepath.Join(dir, "types", "service-visit.toml")
	body, _ := os.ReadFile(path)
	q := "\n[[question]]\nid = \"pets\"\nlabel = \"Any pets?\"\nkind = \"choice\"\nrequired = true\noptions = [\"None\", \"Dog\"]\n\n[hours]"
	if err := os.WriteFile(path, []byte(strings.Replace(string(body), "[hours]", q, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return newService(t, dir)
}

func TestUpdateDetailsRoundTrip(t *testing.T) {
	s := visitWithQuestion(t)
	spy := &detailsSpy{}
	s.Notifiers = []Notifier{spy}
	ctx := context.Background()
	if _, err := s.Store.CreateWebhook(ctx, "sink", "https://example.test", []string{"booking.updated"}, now); err != nil {
		t.Fatal(err)
	}
	r := visitReq(sv8, "ann", "32101")
	r.Answers = map[string]string{"pets": "None"}
	b, err := s.Book(ctx, r, now)
	if err != nil {
		t.Fatal(err)
	}
	d := Details{Name: " Ann Park ", Email: "annp@example.com", Phone: "(555) 999-0000",
		Street: "9 Oak St", City: "Shelbyville", PostalCode: "32110", Answers: map[string]string{"pets": "Dog"}}
	res, err := s.UpdateDetails(ctx, b.ID, d, now)
	if err != nil || !res.Changed || res.OutsideArea != "" {
		t.Fatalf("UpdateDetails = %+v, %v", res, err)
	}
	got, _ := s.Get(ctx, ByID(b.ID))
	if got.Name != "Ann Park" || got.Email != "annp@example.com" || got.Phone != "(555) 999-0000" ||
		got.Address() != "9 Oak St, Shelbyville 32110" || got.Zone != "south" ||
		len(got.Answers) != 1 || got.Answers[0].Value != "Dog" || got.ChangedBy != ChangedByOwner {
		t.Fatalf("stored %+v", got)
	}
	if !got.Start.Equal(b.Start) || got.Meeting != b.Meeting || got.CancelToken != b.CancelToken {
		t.Fatal("the edit changed the time, the meeting or the tokens")
	}
	// Upcoming: the calendar is queued; no email unless asked.
	if len(spy.tx) != 1 || spy.tx[0] != "10" || len(spy.sync) != 1 || spy.sync[0] != "10" {
		t.Fatalf("hooks tx=%v sync=%v", spy.tx, spy.sync)
	}
	if j, err := s.Store.ClaimWebhook(ctx, now); err != nil || !strings.Contains(j.Body, "booking.updated") {
		t.Fatalf("no booking.updated webhook: %v", err)
	}

	// Asking for the email passes it on.
	d.Name, d.EmailCustomer = "Ann P", true
	if _, err := s.UpdateDetails(ctx, b.ID, d, now); err != nil {
		t.Fatal(err)
	}
	if spy.tx[1] != "11" {
		t.Fatalf("email not passed: %v", spy.tx)
	}

	// The same details again change nothing and send nothing.
	if res, err := s.UpdateDetails(ctx, b.ID, d, now); err != nil || res.Changed || len(spy.tx) != 2 {
		t.Fatalf("no-op edit = %+v, %v, hooks %v", res, err, spy.tx)
	}

	// After the appointment: saved, but no calendar update and no email.
	later := sv8.Add(24 * time.Hour)
	d.Name = "Ann Q"
	if _, err := s.UpdateDetails(ctx, b.ID, d, later); err != nil {
		t.Fatal(err)
	}
	if spy.tx[2] != "00" {
		t.Fatalf("past appointment hooks: %v", spy.tx)
	}
}

func TestUpdateDetailsValidation(t *testing.T) {
	s := visitWithQuestion(t)
	ctx := context.Background()
	r := visitReq(sv8, "ann", "32101")
	r.Answers = map[string]string{"pets": "None"}
	b, err := s.Book(ctx, r, now)
	if err != nil {
		t.Fatal(err)
	}
	good := Details{Name: "Ann", Email: "ann@example.com", Phone: "555 123 4567",
		Street: "1 Main St", City: "Town", PostalCode: "32101", Answers: map[string]string{"pets": "None"}}
	cases := []struct {
		field string
		edit  func(*Details)
	}{
		{"name", func(d *Details) { d.Name = "  " }},
		{"name", func(d *Details) { d.Name = "Ann\nBcc: x" }},
		{"email", func(d *Details) { d.Email = "Ann <ann@example.com>" }},
		{"phone", func(d *Details) { d.Phone = "" }},
		{"phone", func(d *Details) { d.Phone = "call me" }},
		{"street", func(d *Details) { d.Street = "" }},
		{"postal_code", func(d *Details) { d.PostalCode = "32-101!" }},
		{"answers.pets", func(d *Details) { d.Answers = map[string]string{"pets": "Cat"} }},
		{"answers.pets", func(d *Details) { d.Answers = nil }},
		{"answers", func(d *Details) { d.Answers = map[string]string{"pets": "Dog", "bad id!": "x"} }},
	}
	for _, c := range cases {
		d := good
		c.edit(&d)
		_, err := s.UpdateDetails(ctx, b.ID, d, now)
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Field != c.field {
			t.Errorf("%s: err = %v", c.field, err)
		}
	}
	if got, _ := s.Get(ctx, ByID(b.ID)); got.Name != "ann" {
		t.Fatalf("a refused edit was saved: %+v", got)
	}

	// Outside the service area: kept, with the owner's message as a warning.
	d := good
	d.PostalCode = "90210"
	res, err := s.UpdateDetails(ctx, b.ID, d, now)
	if err != nil || res.OutsideArea != "We do not travel to that area yet. Call us on 555 0142." {
		t.Fatalf("outside area = %+v, %v", res, err)
	}
	if got, _ := s.Get(ctx, ByID(b.ID)); got.PostalCode != "90210" || got.Zone != "" {
		t.Fatalf("outside address not kept: %+v", got)
	}

	if _, err := s.UpdateDetails(ctx, 9999, good, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing booking: %v", err)
	}
}

// A meeting takes no address; its phone is optional unless "We call you".
func TestUpdateDetailsMeeting(t *testing.T) {
	s := newService(t, fixtureDir(t))
	ctx := context.Background()
	b, err := s.Book(ctx, req("intro-call", call9, "ann"), now)
	if err != nil {
		t.Fatal(err)
	}
	d := Details{Name: "Ann", Email: "ann@example.com", Street: "ignored", PostalCode: "32101"}
	if _, err := s.UpdateDetails(ctx, b.ID, d, now); err != nil {
		t.Fatal(err)
	}
	d.Phone = "555 123 4567"
	if _, err := s.UpdateDetails(ctx, b.ID, d, now); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, ByID(b.ID))
	if got.HasAddress() || got.Phone != "555 123 4567" {
		t.Fatalf("meeting stored %+v", got)
	}
	d.Phone = "nope"
	var ve *ValidationError
	if _, err := s.UpdateDetails(ctx, b.ID, d, now); !errors.As(err, &ve) || ve.Field != "phone" {
		t.Fatalf("bad phone: %v", err)
	}
}
