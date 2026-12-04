package admin

import (
	"fmt"
	"testing"
	"time"
)

func TestRateLimiterSweep(t *testing.T) {
	rl := newRateLimiter()
	t0 := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	for i := 0; i < rateSweepLimit+50; i++ {
		rl.RecordFailure(fmt.Sprintf("10.0.%d.%d:1234", i/256, i%256), t0)
	}
	if len(rl.perIP) <= rateSweepLimit {
		t.Fatalf("expected > %d entries before sweep, got %d", rateSweepLimit, len(rl.perIP))
	}
	// Advance past the 15-minute window and record one new failure: stale keys are swept.
	t1 := t0.Add(rateWindow + time.Minute)
	rl.RecordFailure("192.0.2.1:9999", t1)
	if len(rl.perIP) != 1 {
		t.Fatalf("expected 1 entry after sweep, got %d", len(rl.perIP))
	}
}
