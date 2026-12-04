package booking

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

// race fires n bookings at one start, each through its own Service and
// database handle on the same file, and returns how many succeeded. Any
// error other than ErrSlotTaken fails the test.
func race(t *testing.T, slug string, start time.Time, n int) int {
	t.Helper()
	dir := fixtureDir(t)
	newService(t, dir) // create the database before the burst

	services := make([]*Service, n)
	for i := range services {
		services[i] = newService(t, dir)
	}
	var wg sync.WaitGroup
	gate := make(chan struct{})
	errs := make([]error, n)
	for i, s := range services {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			_, errs[i] = s.Book(ctx, req(slug, start, fmt.Sprint("v", i)), now)
		}()
	}
	close(gate)
	wg.Wait()

	ok := 0
	for i, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, ErrSlotTaken):
			t.Errorf("request %d: %v", i, err)
		}
	}
	list, err := services[0].List(ctx, Filter{})
	if err != nil || len(list) != ok {
		t.Errorf("stored %d bookings (%v), %d succeeded", len(list), err, ok)
	}
	return ok
}

func TestConcurrentExactSlot(t *testing.T) {
	if got := race(t, "intro-call", call9, 24); got != 1 {
		t.Errorf("%d bookings of one exact slot succeeded, want 1", got)
	}
}

func TestConcurrentWindow(t *testing.T) {
	friday8 := mustTime("2027-03-12T13:00:00Z") // crew-visit 08:00-12:00, capacity 5
	if got := race(t, "crew-visit", friday8, 24); got != 5 {
		t.Errorf("%d bookings of a capacity-5 window succeeded, want 5", got)
	}
}

// TestConcurrentOpen opens many stores on a fresh file at once, so their
// migrations race.
func TestConcurrentOpen(t *testing.T) {
	dir := fixtureDir(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := store.Open(ctx, dir)
			if err != nil {
				t.Errorf("open: %v", err)
				return
			}
			st.Close()
		}()
	}
	wg.Wait()
}
