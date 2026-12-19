package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIBookAnswers(t *testing.T) {
	dir := fixtureCopy(t)
	t.Setenv("PENCILED_DATA", dir)
	path := filepath.Join(dir, "types", "intro-call.toml")
	body, _ := os.ReadFile(path)
	extra := "reminders = [\"24h\"]\n\n[[question]]\nid = \"topic\"\nlabel = \"Topic\"\nkind = \"text\"\nrequired = true\n\n[[question]]\nid = \"sms\"\nlabel = \"Text me\"\nkind = \"checkbox\"\n\n[hours]"
	if err := os.WriteFile(path, []byte(strings.Replace(string(body), "[hours]", extra, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	const s = "2027-03-12T14:00:00Z"

	// types --json lists the questions and reminders.
	out := expect(t, exitOK, "types", "--json")
	if !strings.Contains(out, `"reminder_minutes": [`) || !strings.Contains(out, `"id": "topic"`) {
		t.Fatalf("types --json:\n%s", out)
	}

	expect(t, exitError, "book", "intro-call", s, "--name", "A", "--email", "a@example.com", fixedNow)
	expect(t, exitUsage, "book", "intro-call", s, "--name", "A", "--email", "a@example.com", "--answer", "topic", fixedNow)
	expect(t, exitUsage, "book", "intro-call", s, "--name", "A", "--email", "a@example.com", "--answer", "topic=a", "--answer", "topic=b", fixedNow)
	expect(t, exitError, "book", "intro-call", s, "--name", "A", "--email", "a@example.com", "--answer", "topic=a", "--answer", "nope=1", fixedNow)

	out = expect(t, exitOK, "book", "intro-call", s, "--name", "A", "--email", "a@example.com",
		"--answer", "topic=Roof = leaking", "--answer", "sms=yes", "--json", fixedNow)
	var b jsonBooking
	if err := json.Unmarshal([]byte(out), &b); err != nil {
		t.Fatal(err)
	}
	if len(b.Answers) != 2 || b.Answers[0].Value != "Roof = leaking" || b.Answers[1].Value != "yes" {
		t.Fatalf("answers %+v", b.Answers)
	}
	out = expect(t, exitOK, "day", "2027-03-12", fixedNow)
	if !strings.Contains(out, "Topic: Roof = leaking") || !strings.Contains(out, "Text me: yes") {
		t.Fatalf("day sheet:\n%s", out)
	}
	if out = expect(t, exitOK, "day", "2027-03-12", "--json", fixedNow); !strings.Contains(out, `"answers"`) {
		t.Fatalf("day --json:\n%s", out)
	}
}
