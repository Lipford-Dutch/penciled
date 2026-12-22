package store

import (
	"context"
	"testing"
	"time"
)

// seedSearch stores three customers' bookings: Ann (past, then an
// upcoming visit), Bob (cancelled) and Cy (a private note), and returns them.
func seedSearch(t *testing.T, s *Store) []Booking {
	t.Helper()
	ctx := context.Background()
	day := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
	mk := func(i int, name, email, phone string, start time.Time) Booking {
		b := sample("c"+name+string(rune('0'+i)), "r"+name+string(rune('0'+i)))
		b.Name, b.Email, b.Phone, b.Start, b.End = name, email, phone, start, start.Add(time.Hour)
		return b
	}
	in := []Booking{
		mk(1, "Ann Lee", "ann@example.com", "(555) 123-4567", day.AddDate(0, -1, 0)),
		mk(2, "Ann Lee", "ANN@example.com", "", day),
		mk(3, "Bob Stone", "bob@example.com", "+1 386.555.0142", day.AddDate(0, 0, 1)),
		mk(4, "Cy Park", "cy@example.com", "", day.AddDate(0, 0, 2)),
	}
	in[0].Note = "Bring the blue folder"
	in[1].Street, in[1].City, in[1].PostalCode = "1 Elm Rd", "Springfield", "32101"
	in[2].Status = StatusCancelled
	var out []Booking
	if err := s.WithTx(ctx, func(tx *Tx) error {
		for _, b := range in {
			b, err := tx.Insert(ctx, b)
			if err != nil {
				return err
			}
			out = append(out, b)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPrivateNote(ctx, out[3].ID, "Gate code 4411", day); err != nil {
		t.Fatal(err)
	}
	return out
}

func ids(list []Booking) []int64 {
	out := make([]int64, len(list))
	for i, b := range list {
		out[i] = b.ID
	}
	return out
}

func TestSearchMatchesEachField(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	bs := seedSearch(t, s)
	ann1, ann2, bob, cy := bs[0].ID, bs[1].ID, bs[2].ID, bs[3].ID
	cases := []struct {
		q    string
		want []int64 // newest first
	}{
		{"ann lee", []int64{ann2, ann1}},              // name, case ignored, past and upcoming
		{"bob@EXAMPLE", []int64{bob}},                 // email, cancelled included
		{"555-123-4567", []int64{ann1}},               // phone, other formatting
		{"5551234567", []int64{ann1}},                 // phone, digits only
		{"(386) 555 0142", []int64{bob}},              // phone with country code stored
		{"elm rd", []int64{ann2}},                     // street
		{"springfield", []int64{ann2}},                // city
		{"32101", []int64{ann2}},                      // postal code
		{"blue folder", []int64{ann1}},                // customer note
		{"gate code", []int64{cy}},                    // private note
		{"%", nil},                                    // wildcards are literal
		{"_", nil},                                    //
		{"12", nil},                                   // too few digits for a phone
		{"   ", nil},                                  // empty
		{"nobody", nil},                               //
		{"example.com", []int64{cy, bob, ann2, ann1}}, // newest first
	}
	for _, c := range cases {
		got, err := s.Search(ctx, c.q)
		if err != nil {
			t.Fatalf("%q: %v", c.q, err)
		}
		if g := ids(got); len(g) != len(c.want) || (len(g) > 0 && !equalIDs(g, c.want)) {
			t.Errorf("Search(%q) = %v, want %v", c.q, g, c.want)
		}
	}
}

func equalIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestByCustomer(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	bs := seedSearch(t, s)
	got, err := s.ByCustomer(ctx, "Ann@Example.com", "")
	if err != nil || !equalIDs(ids(got), []int64{bs[1].ID, bs[0].ID}) {
		t.Fatalf("by email = %v, %v", ids(got), err)
	}
	got, err = s.ByCustomer(ctx, "", "555.123.4567")
	if err != nil || !equalIDs(ids(got), []int64{bs[0].ID}) {
		t.Fatalf("by phone = %v, %v", ids(got), err)
	}
	if got, _ := s.ByCustomer(ctx, "", ""); len(got) != 0 {
		t.Fatalf("nothing given = %v", ids(got))
	}
}

func TestPrivateNoteRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	bs := seedSearch(t, s)
	now := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	if n, _ := s.PrivateNote(ctx, bs[3].ID); n != "Gate code 4411" {
		t.Fatalf("note = %q", n)
	}
	if err := s.SetPrivateNote(ctx, bs[3].ID, "New code", now); err != nil {
		t.Fatal(err)
	}
	notes, err := s.PrivateNotes(ctx, ids(bs))
	if err != nil || len(notes) != 1 || notes[bs[3].ID] != "New code" {
		t.Fatalf("notes = %v, %v", notes, err)
	}
	if err := s.SetPrivateNote(ctx, bs[3].ID, "", now); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.PrivateNote(ctx, bs[3].ID); n != "" {
		t.Fatalf("cleared note = %q", n)
	}
	if err := s.SetPrivateNote(ctx, 9999, "x", now); err != ErrNoBooking {
		t.Fatalf("missing booking: %v", err)
	}
	// The note is never part of a Booking.
	b, _ := s.ByID(ctx, bs[3].ID)
	if b.Note != "" {
		t.Fatalf("customer note picked up %q", b.Note)
	}
}

func TestUpdateDetailsRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t, t.TempDir())
	bs := seedSearch(t, s)
	b := bs[1] // a visit with answers to replace
	b.Name, b.Email, b.Phone = "Ann Park", "annp@example.com", "555 000 1111"
	b.Street, b.City, b.PostalCode, b.Zone = "9 Oak St", "Shelbyville", "32110", "north"
	b.Answers = []Answer{{QuestionID: "q1", Label: "Gate?", Kind: "text", Value: "Side gate"}}
	b.UpdatedAt, b.ChangedBy = b.UpdatedAt.Add(time.Hour), ChangedByOwner
	if err := s.WithTx(ctx, func(tx *Tx) error { return tx.UpdateDetails(ctx, b) }); err != nil {
		t.Fatal(err)
	}
	got, err := s.ByID(ctx, b.ID)
	if err != nil || got.Name != b.Name || got.Email != b.Email || got.Phone != b.Phone ||
		got.Address() != "9 Oak St, Shelbyville 32110" || got.Zone != "north" ||
		len(got.Answers) != 1 || got.Answers[0] != b.Answers[0] || got.ChangedBy != ChangedByOwner {
		t.Fatalf("got %+v, %v", got, err)
	}
	b.Street, b.City, b.PostalCode, b.Zone, b.Answers = "", "", "", "", nil
	if err := s.WithTx(ctx, func(tx *Tx) error { return tx.UpdateDetails(ctx, b) }); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ByID(ctx, b.ID); got.HasAddress() || len(got.Answers) != 0 {
		t.Fatalf("address and answers kept: %+v", got)
	}
	if err := s.WithTx(ctx, func(tx *Tx) error { b.ID = 9999; return tx.UpdateDetails(ctx, b) }); err != ErrNoBooking {
		t.Fatalf("missing booking: %v", err)
	}
}
