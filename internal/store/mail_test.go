package store

import (
	"context"
	"testing"
	"time"
)

func TestICSSequence(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	var b Booking
	if err := s.WithTx(ctx, func(tx *Tx) error {
		var err error
		b, err = tx.Insert(ctx, sample("c1", "r1"))
		return err
	}); err != nil {
		t.Fatal(err)
	}

	for want := 0; want <= 3; want++ {
		got, err := s.NextICSSequence(ctx, b.ID)
		if err != nil {
			t.Fatalf("NextICSSequence #%d: %v", want, err)
		}
		if got != want {
			t.Fatalf("NextICSSequence = %d, want %d", got, want)
		}
	}
}

func TestMailLogAndLatestStatus(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	var b1, b2, b3 Booking
	if err := s.WithTx(ctx, func(tx *Tx) error {
		var err error
		if b1, err = tx.Insert(ctx, sample("c1", "r1")); err != nil {
			return err
		}
		if b2, err = tx.Insert(ctx, sample("c2", "r2")); err != nil {
			return err
		}
		b3, err = tx.Insert(ctx, sample("c3", "r3"))
		return err
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

	// b1: both visitor and owner sent.
	if err := s.RecordMail(ctx, MailLog{
		BookingID: b1.ID, Kind: MailKindConfirmation, RecipientRole: MailRoleVisitor,
		Status: MailStatusSent, At: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordMail(ctx, MailLog{
		BookingID: b1.ID, Kind: MailKindConfirmation, RecipientRole: MailRoleOwner,
		Status: MailStatusSent, At: now,
	}); err != nil {
		t.Fatal(err)
	}

	// b2: visitor failed, owner sent -> overall failed with error.
	if err := s.RecordMail(ctx, MailLog{
		BookingID: b2.ID, Kind: MailKindConfirmation, RecipientRole: MailRoleVisitor,
		Status: MailStatusFailed, Error: "dial tcp: connection refused", At: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordMail(ctx, MailLog{
		BookingID: b2.ID, Kind: MailKindConfirmation, RecipientRole: MailRoleOwner,
		Status: MailStatusSent, At: now,
	}); err != nil {
		t.Fatal(err)
	}

	// b3: no mail_log rows -> omitted (off).
	got, err := s.LatestMailStatus(ctx, []int64{b1.ID, b2.ID, b3.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got[b1.ID].Status != MailStatusSent {
		t.Errorf("b1 status = %+v, want sent", got[b1.ID])
	}
	if got[b2.ID].Status != MailStatusFailed || got[b2.ID].Error != "dial tcp: connection refused" {
		t.Errorf("b2 status = %+v, want failed with error", got[b2.ID])
	}
	if _, ok := got[b3.ID]; ok {
		t.Errorf("b3 should be omitted from map, got %+v", got[b3.ID])
	}

	// After a subsequent reschedule where both succeed, b2 flips to sent.
	if err := s.RecordMail(ctx, MailLog{
		BookingID: b2.ID, Kind: MailKindReschedule, RecipientRole: MailRoleVisitor,
		Status: MailStatusSent, At: now.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordMail(ctx, MailLog{
		BookingID: b2.ID, Kind: MailKindReschedule, RecipientRole: MailRoleOwner,
		Status: MailStatusSent, At: now.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	got, err = s.LatestMailStatus(ctx, []int64{b2.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got[b2.ID].Status != MailStatusSent {
		t.Errorf("b2 after recovery = %+v, want sent", got[b2.ID])
	}

	logs, err := s.MailLogs(ctx, b2.ID)
	if err != nil || len(logs) != 4 {
		t.Fatalf("MailLogs(b2) = %d, %v; want 4", len(logs), err)
	}
}
