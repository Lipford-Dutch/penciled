package store

import (
	"context"
	"testing"
)

func TestAddressRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	visit := sample("c1", "r1")
	visit.Street, visit.City, visit.PostalCode, visit.Zone = "1 Main St", "Town", "32101", "north"
	meeting := sample("c2", "r2")
	if err := s.WithTx(ctx, func(tx *Tx) error {
		var err error
		if visit, err = tx.Insert(ctx, visit); err != nil {
			return err
		}
		meeting, err = tx.Insert(ctx, meeting)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ByToken(ctx, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Address() != "1 Main St, Town 32101" || got.Zone != "north" || !got.HasAddress() {
		t.Errorf("visit = %+v", got)
	}
	// Moving or cancelling a booking keeps its address.
	got.Status = StatusCancelled
	if err := s.WithTx(ctx, func(tx *Tx) error { return tx.Update(ctx, got) }); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.ByID(ctx, visit.ID); again.Address() != got.Address() {
		t.Errorf("after update: %+v", again)
	}
	m, err := s.ByID(ctx, meeting.ID)
	if err != nil || m.HasAddress() || m.Address() != "" {
		t.Errorf("meeting = %+v, %v", m, err)
	}
	list, err := s.List(ctx, ListFilter{IncludeCancelled: true})
	if err != nil || len(list) != 2 || list[0].Street == "" && list[1].Street == "" {
		t.Errorf("list = %+v, %v", list, err)
	}
}
