package config

import "testing"

func TestInvalidOverrides(t *testing.T) {
	const base = "[business]\nname='Test'\ntime_zone='UTC'\n[[override]]\n"
	for _, bad := range []string{
		"date='2027-02-29'\nclosed=true", "date='2027-3-12'\nclosed=true",
		"date='2027-03-12'", "date='2027-03-12'\nclosed=true\nhours=['09:00-10:00']",
		"date='2027-03-12'\nhours=['09:00-09:00']", "date='2027-03-12'\nhours=['09:00-25:00']",
		"date='2027-03-12'\nhours=['10:00-12:00','09:00-10:30']",
		"date='2027-03-12'\nclosed=true\n[[override]]\ndate='2027-03-12'\nclosed=true",
	} {
		if _, errs := parseConfigBytes([]byte(base+bad), "config.toml"); len(errs) == 0 {
			t.Errorf("accepted %s", bad)
		}
	}
}
