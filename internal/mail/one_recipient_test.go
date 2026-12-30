package mail_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

// One job is the customer's email and the owner's copy. A problem with one of
// them never sends the other one again.
func TestOneRecipientsProblemDoesNotRepeatTheOther(t *testing.T) {
	const ann, owner = "ann@example.com", "owner@example.com"
	for _, tc := range []struct {
		name     string
		opts     fakesmtp.Options
		got      map[string]int // messages the mail server took, by address
		tries    int
		problem  string
		customer string // what the customer's mail is afterwards
	}{
		{"owner refused", fakesmtp.Options{RefuseRcpt: owner}, map[string]int{ann: 1}, 1, "owner: rcpt to: 550", store.MailStatusSent},
		{"customer refused", fakesmtp.Options{RefuseRcpt: ann}, map[string]int{owner: 1}, 1, "visitor: rcpt to: 550", store.MailStatusFailed},
		{"owner refused for now", fakesmtp.Options{RefuseRcpt: owner, RcptReply: "450 4.2.0 Try later"}, map[string]int{ann: 1}, 5, "owner: rcpt to: 450", store.MailStatusSent},
		{"no answer for the owner", fakesmtp.Options{SlowRcpt: owner, AcceptDelay: time.Hour}, map[string]int{ann: 1, owner: 5}, 5, "owner: finish data", store.MailStatusSent},
		{"no answer for the customer", fakesmtp.Options{SlowRcpt: ann, AcceptDelay: time.Hour}, map[string]int{ann: 5, owner: 1}, 5, "visitor: finish data", store.MailStatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.opts.Username, tc.opts.Password = "shop", "secret-pass"
			srv, err := fakesmtp.Start(tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			defer srv.Close()
			dir, st, svc := setupMailFixture(t, srv.Port(), "Fixture Plumbing")
			now := time.Date(2027, 3, 9, 12, 0, 0, 0, time.UTC)
			n := &mail.Notifier{DataDir: dir, Store: st, Clock: func() time.Time { return now }, TotalTimeout: 200 * time.Millisecond}
			svc.Notifiers = []booking.Notifier{n}
			svc.AsyncNotify = true
			ctx := context.Background()
			b, err := svc.Book(ctx, booking.Request{Type: "intro-call", Start: now.AddDate(0, 0, 3).Add(2 * time.Hour), Name: "Ann Avery", Email: ann}, now)
			if err != nil {
				t.Fatal(err)
			}
			count := func() map[string]int {
				got := map[string]int{}
				for _, m := range srv.Messages() {
					got[m.To[0]]++
				}
				return got
			}
			for range 8 {
				_, _ = n.ProcessPending(ctx, 20)
				now = now.Add(15 * time.Minute)
			}
			if got := count(); !reflect.DeepEqual(got, tc.got) {
				t.Errorf("sent %v, want %v", got, tc.got)
			}
			// The owner sees it under Delivery and can retry.
			items, err := st.DeliveryItems(ctx, now)
			if err != nil || len(items) != 1 {
				t.Fatalf("delivery items %+v, %v; want one", items, err)
			}
			if it := items[0]; it.State != store.DeliveryStateFailed || it.Attempts != tc.tries || !strings.Contains(it.Error, tc.problem) {
				t.Errorf("delivery item %+v, want failed after %d with %q", it, tc.tries, tc.problem)
			}
			if got, err := st.VisitorMail(ctx, b.ID); err != nil || got != tc.customer {
				t.Errorf("customer's mail is %q, %v; want %q", got, err, tc.customer)
			}
			// Retry by hand sends only what is missing, too.
			if ok, err := st.RetryDeliveryItem(ctx, items[0].Kind, items[0].ID, "", now); !ok || err != nil {
				t.Fatalf("retry: %v, %v", ok, err)
			}
			_, _ = n.ProcessPending(ctx, 20)
			for who, want := range tc.got {
				if got := count()[who]; want == 1 && got != 1 {
					t.Errorf("after a retry by hand: %d to %s, want 1", got, who)
				}
			}
		})
	}
}
