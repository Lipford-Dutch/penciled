package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateBookingWithAnswers(t *testing.T) {
	e := newTestEnv(t, "data")
	path := filepath.Join(e.svc.DataDir, "types", "intro-call.toml")
	body, _ := os.ReadFile(path)
	extra := "reminders = [\"24h\"]\n\n[[question]]\nid = \"consent\"\nlabel = \"I agree to the terms\"\nkind = \"checkbox\"\nrequired = true\n\n[hours]"
	if err := os.WriteFile(path, []byte(strings.Replace(string(body), "[hours]", extra, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	tok := e.token("read", "book")

	res, _ := e.callTool(tok, "get_event_type", map[string]any{"slug": "intro-call"})
	var et eventTypeJSON
	if err := json.Unmarshal([]byte(res.Content[0].Text), &et); err != nil {
		t.Fatal(err)
	}
	if len(et.Questions) != 1 || et.Questions[0].Kind != "checkbox" || len(et.ReminderMinutes) != 1 || et.ReminderMinutes[0] != 1440 {
		t.Fatalf("event type %+v", et)
	}

	args := map[string]any{"event_type": "intro-call", "start": at9, "name": "Ann", "email": "ann@example.com"}
	res, _ = e.callTool(tok, "create_booking", args)
	if !res.IsError || !strings.Contains(res.Content[0].Text, "answers.consent") {
		t.Fatalf("unticked required box: %+v", res)
	}
	args["answers"] = map[string]any{"consent": "yes"}
	res, _ = e.callTool(tok, "create_booking", args)
	if res.IsError {
		t.Fatalf("create_booking: %+v", res)
	}
	var b bookingJSON
	if err := json.Unmarshal([]byte(res.Content[0].Text), &b); err != nil {
		t.Fatal(err)
	}
	if len(b.Answers) != 1 || b.Answers[0].ID != "consent" || b.Answers[0].Value != "yes" {
		t.Fatalf("answers %+v", b.Answers)
	}

	// The tool's schema offers answers as a string map.
	for _, d := range e.srv.toolDefs() {
		if d.tool.Name == "create_booking" {
			props := d.tool.InputSchema["properties"].(map[string]any)
			if _, ok := props["answers"]; !ok {
				t.Fatal("create_booking schema lacks answers")
			}
		}
	}
}
