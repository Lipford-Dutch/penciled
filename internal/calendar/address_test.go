package calendar

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

const visitType = `name = "Home visit"
kind = "window"
length = "1h"
how_far_ahead = "21d"
needs_address = true

[[windows]]
start = "08:00"
end = "10:00"
capacity = 1

[hours]
fri = ["08:00-10:00"]
`

func TestWriteBackAddressIsLocation(t *testing.T) {
	e, svc := connected(t, googleTOML)
	if err := os.WriteFile(filepath.Join(e.dir, "types", "home-visit.toml"), []byte(visitType), 0o644); err != nil {
		t.Fatal(err)
	}
	r := booking.Request{Type: "home-visit", Start: visit8, Name: "Cal", Email: "cal@example.com",
		Phone: "555 123 4567", Street: "1 Main St", City: "Town", PostalCode: "32101"}
	b, err := svc.Book(ctx, r, now)
	if err != nil {
		t.Fatal(err)
	}
	if ev := e.google.Events("primary")[eventID(b)]; ev.Location != "1 Main St, Town 32101" {
		t.Errorf("location = %q", ev.Location)
	}
	m, err := svc.Book(ctx, booking.Request{Type: "intro-call", Start: call10, Name: "Ann", Email: "ann@example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if ev, ok := e.google.Events("primary")[eventID(m)]; !ok || ev.Location != "" {
		t.Errorf("meeting event = %+v", ev)
	}
}
