package mail_test

import (
	"bytes"
	"context"
	netmail "net/mail"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

const neverAnswers = 200 * time.Millisecond // how long a try waits for it

// idsTo lists the Message-ID of every mail the server took for one address
// since the first `skip` of all.
func idsTo(t *testing.T, srv *fakesmtp.Server, addr string, skip int) []string {
	t.Helper()
	var ids []string
	for _, m := range srv.Messages()[skip:] {
		if m.To[0] != addr {
			continue
		}
		msg, err := netmail.ReadMessage(bytes.NewReader(m.Raw))
		if err != nil {
			t.Fatal(err)
		}
		id := msg.Header.Get("Message-ID")
		if !strings.HasPrefix(id, "<") || !strings.HasSuffix(id, "@book.example.com>") || len(id) < 40 {
			t.Errorf("Message-ID %q", id)
		}
		ids = append(ids, id)
	}
	return ids
}

// one checks that there were want mails and all have one ID, and returns it.
func one(t *testing.T, what string, ids []string, want int) string {
	t.Helper()
	if len(ids) != want {
		t.Fatalf("%s: %d mails, want %d", what, len(ids), want)
	}
	if n := len(slices.Compact(slices.Sorted(slices.Values(ids)))); n != 1 {
		t.Errorf("%s: %d different Message-IDs in %d tries: %v", what, n, want, ids)
	}
	return ids[0]
}

// A mail server that takes an email and never says so gets it again. All tries
// must be one email to whoever reads it, and any other email must not be.
func TestEveryTryHasTheSameMessageID(t *testing.T) {
	t.Parallel()
	const ann, owner = "ann@example.com", "owner@example.com"
	seen := map[string]string{}
	differs := func(what, id string) {
		if other, ok := seen[id]; ok {
			t.Errorf("%s has the Message-ID of %s", what, other)
		}
		seen[id] = what
	}
	for _, install := range []string{"first install", "second install"} {
		srv, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "secret-pass", AcceptDelay: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		defer srv.Close()
		dir, st, svc := setupMailFixture(t, srv.Port(), "Fixture Plumbing")
		withReminders(t, dir, `reminders = ["2h", "24h"]`)
		now := time.Date(2027, 3, 9, 12, 0, 0, 0, time.UTC)
		n := &mail.Notifier{DataDir: dir, Store: st, Clock: func() time.Time { return now }, TotalTimeout: neverAnswers}
		svc.Notifiers = []booking.Notifier{n}
		svc.AsyncNotify = true
		ctx := context.Background()
		// send runs every try of what is queued, and says how many mails were
		// there before.
		send := func() int {
			before := len(srv.Messages())
			for range 6 {
				_, _ = n.ProcessPending(ctx, 20)
				now = now.Add(11 * time.Minute)
			}
			return before
		}
		start := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
		b, err := svc.Book(ctx, booking.Request{Type: "intro-call", Start: start, Name: "Ann Avery", Email: ann}, now)
		if err != nil {
			t.Fatal(err)
		}
		from := send()
		// Both share the time of one try, so each gets some of the five.
		toAnn, toOwner := idsTo(t, srv, ann, from), idsTo(t, srv, owner, from)
		if len(toAnn) < 2 || len(toOwner) < 2 {
			t.Fatalf("%d and %d tries, want two or more each", len(toAnn), len(toOwner))
		}
		differs(install+", confirmation", one(t, "confirmation", toAnn, len(toAnn)))
		differs(install+", owner's copy", one(t, "owner's copy", toOwner, len(toOwner)))

		// The owner presses Retry: still the same email.
		items, err := st.DeliveryItems(ctx, now)
		if err != nil || len(items) != 1 {
			t.Fatalf("delivery items %+v, %v", items, err)
		}
		if ok, err := st.RetryDeliveryItem(ctx, items[0].Kind, items[0].ID, "", now); !ok || err != nil {
			t.Fatalf("retry: %v, %v", ok, err)
		}
		from = send()
		again := idsTo(t, srv, ann, from)
		if len(again) == 0 || again[0] != toAnn[0] {
			t.Errorf("after Retry the Message-IDs are %v, want %s", again, toAnn[0])
		}

		// Both reminders, each tried three times.
		for _, lead := range []time.Duration{24 * time.Hour, 2 * time.Hour} {
			now, from = b.Start.Add(-lead), len(srv.Messages())
			for range 4 {
				_, _ = n.ProcessReminders(ctx, 20)
				now = now.Add(5 * time.Minute)
			}
			differs(install+", reminder "+lead.String(), one(t, "reminder", idsTo(t, srv, ann, from), 3))
		}
	}
}

// The words changed between two tries: a mail service that dropped the second
// one would keep the meeting link from the customer.
func TestAChangedEmailHasANewMessageID(t *testing.T) {
	t.Parallel()
	dir, st, srv, n, now := setupMeetMailEnvWith(t, fakesmtp.Options{SlowRcpt: "ann@example.com", AcceptDelay: time.Hour})
	n.TotalTimeout = neverAnswers
	svc := &booking.Service{DataDir: dir, Store: st, AsyncNotify: true, Notifiers: []booking.Notifier{n}}
	ctx := context.Background()
	b, err := svc.Book(ctx, booking.Request{Type: "meet-call", Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name: "Ann Avery", Email: "ann@example.com", Meeting: config.MethodGoogleMeet}, *now)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = n.ProcessPending(ctx, 20)
	if _, err := st.SetBookingMeetingURL(ctx, b.ID, "https://meet.google.com/xyz-uvwx-rst", true, *now); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		_, _ = n.ProcessPending(ctx, 20)
		*now = now.Add(time.Minute)
	}
	ids := idsTo(t, srv, "ann@example.com", 0)
	if len(ids) != 3 || ids[0] == ids[1] || ids[1] != ids[2] {
		t.Errorf("Message-IDs %v; want a new one with the link, and the same on the try after it", ids)
	}
}

// The mails that go to the customer alone keep theirs too.
func TestCustomerOnlyMailsKeepTheirMessageID(t *testing.T) {
	t.Parallel()
	dir, st, srv, n, now := setupMeetMailEnvWith(t, fakesmtp.Options{AcceptDelay: time.Hour})
	n.TotalTimeout = neverAnswers
	svc := &booking.Service{DataDir: dir, Store: st, AsyncNotify: true, Notifiers: []booking.Notifier{n}}
	ctx := context.Background()
	b, err := svc.Book(ctx, booking.Request{Type: "meet-call", Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name: "Ann Avery", Email: "ann@example.com", Meeting: config.MethodGoogleMeet}, *now)
	if err != nil {
		t.Fatal(err)
	}
	send := func() int {
		before := len(srv.Messages())
		for range 6 {
			_, _ = n.ProcessPending(ctx, 20)
			*now = now.Add(11 * time.Minute)
		}
		return before
	}
	send() // the confirmation, until it is given up
	if _, err := svc.SetMeetingURL(ctx, booking.Ref{ID: b.ID}, "https://meet.google.com/xyz-uvwx-rst", *now); err != nil {
		t.Fatal(err)
	}
	link := one(t, "meeting link", idsTo(t, srv, "ann@example.com", send()), 5)
	// "On the way" is for visits only.
	makeVisit(t, dir, "estimate-visit")
	*now = time.Date(2027, 3, 14, 9, 0, 0, 0, time.UTC)
	visit, err := svc.Book(ctx, booking.Request{Type: "estimate-visit", Start: time.Date(2027, 3, 16, 12, 0, 0, 0, time.UTC),
		Name: "Ann Avery", Email: "ann@example.com", Phone: "555 123 4567", Street: "1 Main St", City: "Town", PostalCode: "32101"}, *now)
	if err != nil {
		t.Fatal(err)
	}
	send()
	*now = visit.Start.Add(-time.Hour)
	if _, err := svc.SendOnTheWay(ctx, visit.ID, "Soon", *now); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(booking.StatusHold)
	if way := one(t, "on the way", idsTo(t, srv, "ann@example.com", send()), 5); way == link {
		t.Errorf("two emails with the Message-ID %s", way)
	}
}
