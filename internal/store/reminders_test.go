package store

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAnswersRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	b := sample("c1", "r1")
	b.Answers = []Answer{
		{QuestionID: "gate", Label: "Gate code", Kind: "text", Value: "1234"},
		{QuestionID: "terms", Label: "I agree", Kind: "checkbox", Value: "yes"},
	}
	plain := sample("c2", "r2")
	var id int64
	if err := s.WithTx(ctx, func(tx *Tx) error {
		got, err := tx.Insert(ctx, b)
		id = got.ID
		if err != nil {
			return err
		}
		_, err = tx.Insert(ctx, plain)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ByID(ctx, id)
	if err != nil || !reflect.DeepEqual(got.Answers, b.Answers) {
		t.Fatalf("ByID answers %+v %v", got.Answers, err)
	}
	list, err := s.List(ctx, ListFilter{})
	if err != nil || len(list) != 2 || len(list[0].Answers) != 2 || list[1].Answers != nil {
		t.Fatalf("List %+v %v", list, err)
	}
	if got, _ := s.ByToken(ctx, "r1"); len(got.Answers) != 2 {
		t.Fatalf("ByToken answers %+v", got.Answers)
	}
}

func TestReminderQueue(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	b := sample("c1", "r1")
	if err := s.WithTx(ctx, func(tx *Tx) error {
		var err error
		b, err = tx.Insert(ctx, b)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	start := b.Start
	now := start.Add(-48 * time.Hour)
	leads := []time.Duration{72 * time.Hour, 24 * time.Hour, 2 * time.Hour}
	schedule := func(at, st time.Time) {
		t.Helper()
		if err := s.WithTx(ctx, func(tx *Tx) error { return tx.ScheduleReminders(ctx, b.ID, st, leads, at) }); err != nil {
			t.Fatal(err)
		}
	}
	// The 72h reminder is already past: not queued.
	schedule(now, start)
	rs, err := s.Reminders(ctx, b.ID)
	if err != nil || len(rs) != 2 || rs[0].Lead != 24*time.Hour || rs[1].Lead != 2*time.Hour {
		t.Fatalf("reminders %+v %v", rs, err)
	}
	// Again: no duplicates.
	schedule(now, start)
	if rs, _ = s.Reminders(ctx, b.ID); len(rs) != 2 {
		t.Fatalf("duplicated: %+v", rs)
	}

	if due, _ := s.DueReminders(ctx, start.Add(-24*time.Hour-time.Second), 10); len(due) != 0 {
		t.Fatalf("due early: %+v", due)
	}
	due, err := s.DueReminders(ctx, start.Add(-24*time.Hour), 10)
	if err != nil || len(due) != 1 || due[0].Lead != 24*time.Hour {
		t.Fatalf("due %+v %v", due, err)
	}

	// Claim once only; sent stays sent even when scheduled again.
	if ok, err := s.ClaimReminder(ctx, due[0].ID, now); !ok || err != nil {
		t.Fatalf("claim %v %v", ok, err)
	}
	if ok, _ := s.ClaimReminder(ctx, due[0].ID, now); ok {
		t.Fatal("second claim")
	}
	if err := s.FinishReminder(ctx, due[0].ID, ReminderSent, 0, time.Time{}, "", now); err != nil {
		t.Fatal(err)
	}

	// Cancelling touches only what has not gone out; scheduling again brings
	// back only the cancelled ones.
	err = s.WithTx(ctx, func(tx *Tx) error {
		n, err := tx.CancelReminders(ctx, b.ID, now)
		if n != 1 {
			t.Errorf("cancelled %d, want 1", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	schedule(now, start)
	rs, _ = s.Reminders(ctx, b.ID)
	if rs[0].Status != ReminderSent || rs[1].Status != ReminderPending {
		t.Fatalf("after revive %+v", rs)
	}

	// A claimed reminder cannot be cancelled out from under the sender, and a
	// stuck one fails, never back to pending.
	if ok, _ := s.ClaimReminder(ctx, rs[1].ID, now); !ok {
		t.Fatal("claim 2h")
	}
	_ = s.WithTx(ctx, func(tx *Tx) error { _, err := tx.CancelReminders(ctx, b.ID, now); return err })
	if err := s.FailStuckReminders(ctx, now.Add(time.Minute), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	rs, _ = s.Reminders(ctx, b.ID)
	if rs[1].Status != ReminderFailed || !strings.Contains(rs[1].LastError, "interrupted") {
		t.Fatalf("stuck %+v", rs[1])
	}
}

// A webhook payload names the booking but never its intake answers or any
// other personal detail.
func TestWebhookPayloadHasNoAnswers(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	if _, err := s.CreateWebhook(ctx, "sink", "https://example.test", []string{"booking.created"}, now); err != nil {
		t.Fatal(err)
	}
	b := sample("c1", "r1")
	b.Note = "secret note"
	b.Answers = []Answer{{QuestionID: "gate", Label: "Gate code", Kind: "text", Value: "GATE-9931"}}
	if err := s.WithTx(ctx, func(tx *Tx) error {
		got, err := tx.Insert(ctx, b)
		if err != nil {
			return err
		}
		return tx.EnqueueBooking(ctx, "booking.created", got)
	}); err != nil {
		t.Fatal(err)
	}
	j, err := s.ClaimWebhook(ctx, now)
	if err != nil || j.ID == 0 {
		t.Fatalf("job %+v %v", j, err)
	}
	for _, leak := range []string{"GATE-9931", "Gate code", "gate", "answers", "a@example.com", "secret note"} {
		if strings.Contains(j.Body, leak) {
			t.Errorf("webhook payload carries %q: %s", leak, j.Body)
		}
	}
}
