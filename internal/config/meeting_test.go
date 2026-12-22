package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const meetingBase = "name = \"Talk\"\nkind = \"exact\"\nlength = \"30m\"\nbuffer_before = \"0m\"\nbuffer_after = \"0m\"\nminimum_notice = \"0m\"\nhow_far_ahead = \"7d\"\n[hours]\nmon = [\"09:00-17:00\"]\n"

// writeMeetingType writes config.toml (with an optional extra business
// line) and types/talk.toml with body before the base keys.
func writeMeetingType(t *testing.T, bizExtra, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "types"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[business]\nname = \"Shop\"\ntime_zone = \"UTC\"\n" + bizExtra
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	// [[meeting]] tables must come after the top-level keys and before [hours].
	src := strings.Replace(meetingBase, "[hours]", body+"\n[hours]", 1)
	if err := os.WriteFile(filepath.Join(dir, "types", "talk.toml"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestMeetingsParseEveryMethod(t *testing.T) {
	body := `
[[meeting]]
method = "video"
url = "https://meet.example.com/room"
instructions = "Use the waiting room"
[[meeting]]
method = "office"
[[meeting]]
method = "we_call"
[[meeting]]
method = "you_call"
phone = "555 123 4567"
[[meeting]]
method = "other"
text = "We meet at the cafe on Main St"
`
	dir := writeMeetingType(t, "office_address = \"1 Office Rd, Town\"\n", body)
	cfg, et, err := LoadType(dir, "talk")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range et.Meetings {
		got = append(got, m.Method)
	}
	if strings.Join(got, ",") != "office,we_call,you_call,video,other" || et.NeedsAddress {
		t.Fatalf("methods = %v, needs address %v", got, et.NeedsAddress)
	}
	ms := et.MeetingsFor(cfg.Business)
	if len(ms) != 5 || ms[0].Address != "1 Office Rd, Town" || ms[3].URL != "https://meet.example.com/room" {
		t.Fatalf("resolved = %+v", ms)
	}
	// The writer keeps every setting.
	again, errs := parseEventTypeBytes(FormatEventType(et, "UTC"), "talk.toml", "talk", "UTC", nil)
	if len(errs) > 0 || len(again.Meetings) != 5 || again.Meetings[3].Instructions != "Use the waiting room" || again.Meetings[4].Text != et.Meetings[4].Text {
		t.Fatalf("round trip: %+v %v", again, errs)
	}
}

// A visit written before meeting methods existed loads as the address
// method, behaves as before and is written back the same way.
func TestMeetingsOldNeedsAddress(t *testing.T) {
	dir := writeMeetingType(t, "", "needs_address = true\n")
	_, et, err := LoadType(dir, "talk")
	if err != nil {
		t.Fatal(err)
	}
	if !et.NeedsAddress || len(et.Meetings) != 1 || et.Meetings[0].Method != MethodAddress {
		t.Fatalf("got %+v", et.Meetings)
	}
	out := string(FormatEventType(et, "UTC"))
	if !strings.Contains(out, "needs_address = true") || strings.Contains(out, "[[meeting]]") {
		t.Fatalf("written as:\n%s", out)
	}
}

// The repo's fixture data folder loads unchanged: no service there names a
// method, so none has any.
func TestMeetingsFixtureFolderLoads(t *testing.T) {
	_, types, err := Load(filepath.Join("..", "..", "testdata", "data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, et := range types {
		if len(et.Meetings) != 0 || et.NeedsAddress {
			t.Errorf("%s: meetings %+v", et.Slug, et.Meetings)
		}
	}
	_, types, err = Load(filepath.Join("..", "..", "testdata", "service"))
	if err != nil {
		t.Fatal(err)
	}
	visits := 0
	for _, et := range types {
		if et.NeedsAddress {
			visits++
			if len(et.Meetings) != 1 || et.Meetings[0].Method != MethodAddress {
				t.Errorf("%s: meetings %+v", et.Slug, et.Meetings)
			}
		}
	}
	if visits == 0 {
		t.Error("the service fixture has no visit type")
	}
}

func TestMeetingsInvalid(t *testing.T) {
	cases := map[string]string{
		"unknown method":  "[[meeting]]\nmethod = \"zoom\"\n",
		"twice":           "[[meeting]]\nmethod = \"we_call\"\n[[meeting]]\nmethod = \"we_call\"\n",
		"http link":       "[[meeting]]\nmethod = \"video\"\nurl = \"http://meet.example.com\"\n",
		"script link":     "[[meeting]]\nmethod = \"video\"\nurl = \"javascript:alert(1)\"\n",
		"other no text":   "[[meeting]]\nmethod = \"other\"\n",
		"wrong key":       "[[meeting]]\nmethod = \"we_call\"\nurl = \"https://x.example\"\n",
		"bad phone":       "[[meeting]]\nmethod = \"you_call\"\nphone = \"call me\"\n",
		"address + video": "needs_address = true\n[[meeting]]\nmethod = \"video\"\nurl = \"https://x.example\"\n",
	}
	for name, body := range cases {
		dir := writeMeetingType(t, "", body)
		if _, _, err := LoadType(dir, "talk"); err == nil || !strings.Contains(err.Error(), "meeting") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// An office with no address anywhere, or "you call us" with no number, is
// not offered, and the admin is told why.
func TestMeetingsUnusableLeftOut(t *testing.T) {
	dir := writeMeetingType(t, "", "[[meeting]]\nmethod = \"office\"\n[[meeting]]\nmethod = \"we_call\"\n")
	cfg, et, err := LoadType(dir, "talk")
	if err != nil {
		t.Fatal(err)
	}
	if ms := et.MeetingsFor(cfg.Business); len(ms) != 1 || ms[0].Method != MethodWeCall {
		t.Fatalf("offered %+v", ms)
	}
	if et.MeetingProblem(cfg.Business) == "" {
		t.Error("no problem reported")
	}
}
