package mail_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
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
			if got, err := st.VisitorMail(ctx, b.ID); tc.customer == store.MailStatusSent && got != tc.customer {
				t.Errorf("after Retry the customer's mail is %q, %v; want %q", got, err, tc.customer)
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

// The customer has their email, the owner's copy waits, and the next try fails
// before it reaches either: the customer's email must still count as sent.
func TestAFailedTryDoesNotUnsendTheCustomersEmail(t *testing.T) {
	type env struct {
		dir string
		db  *sql.DB
	}
	exec := func(t *testing.T, e env, query string) {
		if _, err := e.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	password := func(e env) string { return filepath.Join(e.dir, "secrets", "smtp_password") }
	for _, tc := range []struct {
		name          string
		breaks, mends func(*testing.T, env)
	}{
		{"no connection", nil, nil},
		{"no password", func(t *testing.T, e env) {
			if err := os.Rename(password(e), password(e)+".away"); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T, e env) {
			if err := os.Rename(password(e)+".away", password(e)); err != nil {
				t.Fatal(err)
			}
		}},
		{"no sequence number", func(t *testing.T, e env) { exec(t, e, "ALTER TABLE booking_ics RENAME TO away") },
			func(t *testing.T, e env) { exec(t, e, "ALTER TABLE away RENAME TO booking_ics") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			serve := func(opts fakesmtp.Options) *fakesmtp.Server {
				opts.Username, opts.Password = "shop", "secret-pass"
				srv, err := fakesmtp.Start(opts)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { srv.Close() })
				return srv
			}
			first := serve(fakesmtp.Options{RefuseRcpt: "owner@example.com", RcptReply: "450 4.2.0 Try later"})
			dir, st, svc := setupMailFixture(t, first.Port(), "Fixture Plumbing")
			db, err := sql.Open("sqlite", filepath.Join(dir, store.FileName))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			e := env{dir, db}
			now := time.Date(2027, 3, 9, 12, 0, 0, 0, time.UTC)
			n := &mail.Notifier{DataDir: dir, Store: st, Clock: func() time.Time { return now }}
			svc.Notifiers, svc.AsyncNotify = []booking.Notifier{n}, true
			b, err := svc.Book(ctx, booking.Request{Type: "intro-call", Start: now.AddDate(0, 0, 3).Add(2 * time.Hour), Name: "Ann Avery", Email: "ann@example.com"}, now)
			if err != nil {
				t.Fatal(err)
			}
			try := func(wantErr bool) {
				t.Helper()
				if _, err := n.ProcessPending(ctx, 20); (err != nil) != wantErr {
					t.Fatalf("error %v, want one: %v", err, wantErr)
				}
				now = now.Add(15 * time.Minute)
				if got, err := st.VisitorMail(ctx, b.ID); err != nil || got != store.MailStatusSent {
					t.Errorf("the customer's email is %q, %v; want sent", got, err)
				}
			}

			try(true) // the customer's goes out, the owner's has to wait
			_ = first.Close()
			if tc.breaks != nil {
				tc.breaks(t, e)
			}
			try(true) // reaches nobody
			if tc.mends != nil {
				tc.mends(t, e)
			}
			second := serve(fakesmtp.Options{})
			cfg, err := os.ReadFile(filepath.Join(dir, "config.toml"))
			if err != nil {
				t.Fatal(err)
			}
			cfg = bytes.Replace(cfg, fmt.Appendf(nil, "port = %d", first.Port()), fmt.Appendf(nil, "port = %d", second.Port()), 1)
			if err := os.WriteFile(filepath.Join(dir, "config.toml"), cfg, 0o600); err != nil {
				t.Fatal(err)
			}
			try(false) // the owner's goes out

			if len(first.Messages()) != 1 || len(second.Messages()) != 1 || second.Messages()[0].To[0] != "owner@example.com" {
				t.Errorf("%d, then %d messages; want the customer's, then the owner's", len(first.Messages()), len(second.Messages()))
			}
			// What the owner reads: sent to both, and no failed try for the customer.
			if got, err := st.LatestMailStatus(ctx, []int64{b.ID}); err != nil || got[b.ID].Status != store.MailStatusSent {
				t.Errorf("the booking's mail is %+v, %v; want sent", got[b.ID], err)
			}
			logs, err := st.MailLogs(ctx, b.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range logs {
				if l.RecipientRole == store.MailRoleVisitor && l.Status != store.MailStatusSent {
					t.Errorf("a failed try for the customer: %+v", l)
				}
			}
		})
	}
}
