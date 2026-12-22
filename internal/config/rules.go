package config

import "github.com/Lipford-Dutch/penciled/internal/slots"

// SlotRules converts an EventType into the pure slots.Rules consumed by the
// slot engine.
func (et *EventType) SlotRules() slots.Rules {
	var hours [7][]slots.TimeRange
	for wd := range et.Hours {
		if len(et.Hours[wd]) == 0 {
			continue
		}
		hours[wd] = make([]slots.TimeRange, len(et.Hours[wd]))
		for i, r := range et.Hours[wd] {
			hours[wd][i] = slots.TimeRange{
				Start: slots.TimeOfDay(r.Start),
				End:   slots.TimeOfDay(r.End),
			}
		}
	}
	windows := make([]slots.WindowRule, len(et.Windows))
	for i, w := range et.Windows {
		windows[i] = slots.WindowRule{
			Start:    slots.TimeOfDay(w.Start),
			End:      slots.TimeOfDay(w.End),
			Capacity: w.Capacity,
			Days:     w.Days,
		}
	}
	return slots.Rules{
		Kind:          slots.Kind(et.Kind),
		Location:      et.Location,
		Length:        et.Length,
		Step:          et.Step,
		BufferBefore:  et.BufferBefore,
		BufferAfter:   et.BufferAfter,
		MinimumNotice: et.MinimumNotice,
		HowFarAhead:   et.HowFarAhead,
		DailyCap:      et.DailyCap,
		Enabled:       et.Enabled && !et.Archived,
		Hours:         hours,
		Windows:       windows,
	}
}
