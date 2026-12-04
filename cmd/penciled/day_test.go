package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func serviceCopy(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "service"))); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCLIServiceVisitAndDay(t *testing.T) {
	dir := serviceCopy(t)
	t.Setenv("PENCILED_DATA", dir)
	visit := func(want int, start, postal string) string {
		code, out, errs := call(t, "book", "service-visit", start, "--name", "V", "--email", "v@example.com",
			"--street", "1 Main St", "--city", "Town", "--postal", postal, fixedNow)
		if code != want {
			t.Fatalf("book %s %s: exit %d, want %d: %s", start, postal, code, want, errs)
		}
		return out + errs
	}
	if out := visit(exitError, "2027-03-12T13:00:00Z", "90210"); !strings.Contains(out, "We do not travel to that area yet") {
		t.Errorf("out of area: %s", out)
	}
	if out := expect(t, exitOK, "bookings", "--json", fixedNow); strings.TrimSpace(out) != "[]" {
		t.Errorf("out of area stored a booking: %s", out)
	}
	visit(exitOK, "2027-03-12T13:00:00Z", "32101")
	expect(t, exitError, "book", "service-visit", "2027-03-12T15:00:00Z", "--name", "V", "--email", "v@example.com")

	far := expect(t, exitOK, "slots", "service-visit", "--from", "2027-03-12", "--to", "2027-03-12", "--postal", "32110", "--json", fixedNow)
	near := expect(t, exitOK, "slots", "service-visit", "--from", "2027-03-12", "--to", "2027-03-12", "--postal", "32101", "--json", fixedNow)
	const w10 = `"start": "2027-03-12T15:00:00Z"`
	if strings.Contains(far, w10) || !strings.Contains(near, w10) {
		t.Errorf("far:\n%s\nnear:\n%s", far, near)
	}
	_, _, errs := call(t, "slots", "service-visit", fixedNow)
	if !strings.Contains(errs, "flat buffer") {
		t.Errorf("slots without --postal did not say travel uses the flat buffer: %q", errs)
	}

	out := expect(t, exitOK, "day", "2027-03-12", "--json", fixedNow)
	var d jsonDay
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatal(err)
	}
	if d.Date != "2027-03-12" || len(d.Jobs) != 1 || d.Jobs[0].Zone != "north" || d.Jobs[0].TravelSource != "none" {
		t.Errorf("day = %+v", d)
	}
	if out := expect(t, exitOK, "day", "2027-03-13", "--json", fixedNow); !strings.Contains(out, `"jobs": []`) {
		t.Errorf("empty day: %s", out)
	}
	if out := expect(t, exitOK, "day", "2027-03-12", fixedNow); !strings.Contains(out, "08:00 to 10:00") || !strings.Contains(out, "1 Main St, Town 32101") {
		t.Errorf("day text: %s", out)
	}
	expect(t, exitUsage, "day", "tomorrow")
	expect(t, exitError, "day", "--link")

	t.Setenv("PENCILED_TEST_DAY", "abcdefghijklmnopqrstuvwxyz")
	cfg := filepath.Join(dir, "config.toml")
	body, _ := os.ReadFile(cfg)
	if err := os.WriteFile(cfg, append([]byte("[server]\nbase_url = \"https://book.example.com\"\nday_sheet_secret_env = \"PENCILED_TEST_DAY\"\n"), body...), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := expect(t, exitOK, "day", "--link", "2027-03-12"); strings.TrimSpace(out) != "https://book.example.com/day/abcdefghijklmnopqrstuvwxyz?date=2027-03-12" {
		t.Errorf("link = %q", out)
	}
	if out := expect(t, exitOK, "check", fixedNow); !strings.Contains(out, "day sheet: ok") {
		t.Errorf("check: %s", out)
	}
	t.Setenv("PENCILED_TEST_DAY", "short")
	if _, _, errs := call(t, "check", fixedNow); !strings.Contains(errs, "at least 24") {
		t.Errorf("check with a short secret: %s", errs)
	}
	expect(t, exitError, "check", fixedNow)
}
