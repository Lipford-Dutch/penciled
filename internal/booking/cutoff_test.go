package booking

import (
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

func TestCutoffPassed(t *testing.T) {
	start := time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC)
	et := &config.EventType{CancelCutoff: 24 * time.Hour}
	cases := []struct {
		name string
		et   *config.EventType
		now  time.Time
		want bool
	}{
		{"no type", nil, start.Add(-time.Minute), false},
		{"no cutoff", &config.EventType{}, start.Add(-time.Minute), false},
		{"well before", et, start.Add(-48 * time.Hour), false},
		{"a minute before the cutoff", et, start.Add(-24*time.Hour - time.Minute), false},
		{"at the cutoff", et, start.Add(-24 * time.Hour), true},
		{"inside", et, start.Add(-time.Hour), true},
		{"after start", et, start.Add(time.Hour), true},
	}
	for _, c := range cases {
		if got := CutoffPassed(c.et, start, c.now); got != c.want {
			t.Errorf("%s: CutoffPassed = %v, want %v", c.name, got, c.want)
		}
	}
}
