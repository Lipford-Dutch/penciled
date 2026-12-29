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

func anyway(r Request) Request {
	r.Admin, r.Override = true, true
	return r
}

func TestBookAnywayIgnoresPublicRules(t *testing.T) {
	s := newService(t, serviceDir(t))
	ctx := context.Background()
	// 07:30 today: inside the 4h minimum notice and before the 09:00 hours.
	early := mustTime("2027-03-01T12:30:00Z")
	if _, err := s.Book(ctx, req("intro-call", early, "ann"), now); !errors.Is(err, ErrSlotTaken) {
		t.Fatalf("public Book at 07:30 = %v, want ErrSlotTaken", err)
	}
	r := req("intro-call", early, "ann")
	r.Override = true
	var ve *ValidationError
	if _, err := s.Book(ctx, r, now); !errors.As(err, &ve) {
		t.Fatalf("Override without Admin = %v, want a ValidationError", err)
	}
	b, err := s.Book(ctx, anyway(req("intro-call", early, "ann")), now)
	if err != nil {
		t.Fatalf("Book anyway: %v", err)
	}
	if !b.Start.Equal(early) || !b.End.Equal(early.Add(30*time.Minute)) || b.ChangedBy != store.ChangedByAdmin {
		t.Fatalf("booked %+v", b)
	}

	// Past how far ahead, and over a window's capacity of 2.
	far := mustTime("2027-06-04T13:00:00Z") // a Friday months out
	for i, name := range []string{"bo", "cy", "di"} {
		r := anyway(visitReq(far, name, "32101"))
		r.End = far.Add(2 * time.Hour)
		if _, err := s.Book(ctx, r, now); err != nil {
			t.Fatalf("visit %d: %v", i, err)
		}
	}

	// A window needs an end after its start; the service area still applies.
	r = anyway(visitReq(far, "ed", "32101"))
	if _, err := s.Book(ctx, r, now); !errors.As(err, &ve) || ve.Field != "end" {
		t.Fatalf("window without end = %v, want end ValidationError", err)
	}
	r = anyway(visitReq(far, "ed", "99999"))
	r.End = far.Add(time.Hour)
	if _, err := s.Book(ctx, r, now); !errors.Is(err, ErrOutsideArea) {
		t.Fatalf("outside the area = %v, want ErrOutsideArea", err)
	}
}

func TestConflictsAfterServiceRemoval(t *testing.T) {
	s := newService(t, serviceDir(t))
	start := mustTime("2027-03-12T14:00:00Z")
	if _, err := s.Book(t.Context(), req("intro-call", start, "Pat"), now); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.DataDir, "types", "intro-call.toml")); err != nil {
		t.Fatal(err)
	}
	got, err := s.Conflicts(t.Context(), "service-visit", start, start.Add(time.Hour), "")
	if err != nil || len(got) != 1 || got[0].What != "Pat · Appointment (intro-call)" {
		t.Fatalf("conflicts = %+v, %v", got, err)
	}
}

func TestConflictsListsBookingsAndBusyTime(t *testing.T) {
	s := newService(t, serviceDir(t))
	ctx := context.Background()
	start := mustTime("2027-03-12T14:00:00Z")
	if _, err := s.Book(ctx, req("intro-call", start, "ann"), now); err != nil {
		t.Fatal(err)
	}
	s.Busy = []BusySource{fakeBusy{{Start: start.Add(10 * time.Minute), End: start.Add(20 * time.Minute)}}}
	got, err := s.Conflicts(ctx, "intro-call", start.Add(15*time.Minute), time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.HasPrefix(got[0].What, "ann · ") || got[1].What != "Busy on a calendar" {
		t.Fatalf("Conflicts = %+v", got)
	}
	if got, _ := s.Conflicts(ctx, "intro-call", start.Add(2*time.Hour), time.Time{}, ""); len(got) != 0 {
		t.Fatalf("Conflicts at a free time = %+v", got)
	}

	// A calendar that cannot be read is a conflict, and the owner can still book.
	s.Busy = []BusySource{failingBusy{}}
	got, err = s.Conflicts(ctx, "intro-call", start, time.Time{}, "")
	if err != nil || len(got) != 2 || !got[1].Start.IsZero() {
		t.Fatalf("Conflicts with a failing calendar = %+v, %v", got, err)
	}
	if _, err := s.Book(ctx, anyway(req("intro-call", start, "bo")), now); err != nil {
		t.Fatalf("Book anyway over a conflict: %v", err)
	}
}
