package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFieldLabelAndPlain(t *testing.T) {
	cases := []struct {
		key  string
		want string
	}{
		{"hours.mon", "Monday hours"},
		{"hours.sun", "Sunday hours"},
		{"mail.port", "Port"},
		{"service_area.travel[0].minutes", "Travel row 1 minutes"},
		{"service_area.zones[2].postal_codes", "Zone 3 postal codes"},
		{"windows[1].start", "Window 2 start"},
		{"business.name", "Business name"},
		{"server.max_bookings_per_ip", "Appointments per internet address, per hour"},
		{"crews[0].hours.fri", "Crew 1 Friday hours"},
	}
	for _, tc := range cases {
		if got := FieldLabel(tc.key); got != tc.want {
			t.Errorf("FieldLabel(%q) = %q, want %q", tc.key, got, tc.want)
		}
		fe := FieldError{File: "types/x.toml", Key: tc.key, Msg: "is invalid"}
		wantPlain := tc.want + ": is invalid"
		if got := fe.Plain(); got != wantPlain {
			t.Errorf("FieldError(%q).Plain() = %q, want %q", tc.key, got, wantPlain)
		}
	}
}

func TestDurationPartsRoundTrip(t *testing.T) {
	cases := []struct {
		val, unit string
		want      time.Duration
		splitVal  int
		splitUnit string
	}{
		{"30", "m", 30 * time.Minute, 30, "m"},
		{"90", "m", 90 * time.Minute, 90, "m"},
		{"2", "h", 2 * time.Hour, 2, "h"},
		{"3", "d", 72 * time.Hour, 3, "d"},
		{"0", "m", 0, 0, "m"},
	}
	for _, tc := range cases {
		d, msg := ParseDurationParts(tc.val, tc.unit, false)
		if msg != "" || d != tc.want {
			t.Errorf("ParseDurationParts(%q, %q) = %v, %q; want %v", tc.val, tc.unit, d, msg, tc.want)
		}
		sv, su := SplitDuration(d)
		if sv != tc.splitVal || su != tc.splitUnit {
			t.Errorf("SplitDuration(%v) = (%d, %q), want (%d, %q)", d, sv, su, tc.splitVal, tc.splitUnit)
		}
	}
	// Legacy Go syntax still works when unit is empty.
	if d, msg := ParseDurationParts("1h30m", "", true); msg != "" || d != 90*time.Minute {
		t.Errorf("legacy 1h30m = %v, %q", d, msg)
	}
	if _, msg := ParseDurationParts("0", "m", true); msg == "" {
		t.Error("expected error for 0 when requiredPositive")
	}
	if _, msg := ParseDurationParts("-5", "m", false); msg == "" {
		t.Error("expected error for negative duration")
	}
}

func TestFlexibleTimeAndRangesRoundTrip(t *testing.T) {
	cases := []struct {
		in      string
		allow24 bool
		want    TimeOfDay
	}{
		{"8am", false, 8 * 60},
		{"8:00 AM", false, 8 * 60},
		{"12pm", false, 12 * 60},
		{"12:00 PM", false, 12 * 60},
		{"12am", false, 0},
		{"12am", true, 24 * 60},
		{"1:30 p.m.", false, 13*60 + 30},
		{"08:00", false, 8 * 60},
		{"17:45", false, 17*60 + 45},
		{"24:00", true, 24 * 60},
	}
	for _, tc := range cases {
		got, msg := ParseFlexibleTimeOfDay(tc.in, tc.allow24)
		if msg != "" || got != tc.want {
			t.Errorf("ParseFlexibleTimeOfDay(%q, %v) = %d, %q; want %d", tc.in, tc.allow24, got, msg, tc.want)
		}
	}

	ranges, msg := ParseTimeRanges("8am-12pm, 1:00 PM - 5:00 PM")
	if msg != "" || len(ranges) != 2 {
		t.Fatalf("ParseTimeRanges = %v, %q", ranges, msg)
	}
	if got := FormatTimeRanges(ranges, TimeFormat12h); got != "8:00 AM - 12:00 PM, 1:00 PM - 5:00 PM" {
		t.Errorf("12h format = %q", got)
	}
	if got := FormatTimeRanges(ranges, TimeFormat24h); got != "08:00-12:00, 13:00-17:00" {
		t.Errorf("24h format = %q", got)
	}
	// Round-trip 12h output back through ParseTimeRanges.
	rt, msg := ParseTimeRanges(FormatTimeRanges(ranges, TimeFormat12h))
	if msg != "" || len(rt) != 2 || rt[0] != ranges[0] || rt[1] != ranges[1] {
		t.Errorf("12h round-trip = %v, %q", rt, msg)
	}
}

func TestArchivedAndMultilineDescriptionRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	cfg, et, err := LoadType(dir, "estimate-visit")
	if err != nil {
		t.Fatal(err)
	}
	et.Archived = true
	et.Description = "Line one.\nLine two."
	fh, _ := EventTypeHash(dir, et.Slug)
	if _, err := SaveEventType(dir, et, fh); err != nil {
		t.Fatalf("SaveEventType: %v", err)
	}
	_, loaded, err := LoadType(dir, "estimate-visit")
	if err != nil {
		t.Fatalf("LoadType: %v", err)
	}
	if !loaded.Archived {
		t.Error("Archived did not round-trip")
	}
	if loaded.Description != "Line one.\nLine two." {
		t.Errorf("Description = %q, want multiline", loaded.Description)
	}
	if loaded.SlotRules().Enabled {
		t.Error("archived service SlotRules().Enabled should be false")
	}
	if err := DeleteEventType(dir, "estimate-visit"); err != nil {
		t.Fatalf("DeleteEventType: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "types", "estimate-visit.toml")); !os.IsNotExist(err) {
		t.Errorf("file still exists after delete: %v", err)
	}
	remaining, errs := LoadValidTypes(dir, cfg)
	if len(errs) != 0 || len(remaining) != 1 || remaining[0].Slug != "intro-call" {
		t.Errorf("after delete: got %v, %v; want only intro-call", remaining, errs)
	}
}
