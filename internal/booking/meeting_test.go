package booking

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// meetingDir is the fixture folder with intro-call offering several methods.
func meetingDir(t *testing.T) string {
	t.Helper()
	dir := fixtureDir(t)
	path := filepath.Join(dir, "types", "intro-call.toml")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	methods := `
[[meeting]]
method = "video"
url = "https://meet.example.com/room"
instructions = "Use the waiting room"
[[meeting]]
method = "we_call"
[[meeting]]
method = "you_call"
phone = "555 010 9999"
[[meeting]]
method = "office"
address = "1 Office Rd, Town"
[[meeting]]
method = "other"
text = "Meet at the cafe on Main St"
`
	out := strings.Replace(string(src), "\n[hours]", methods+"\n[hours]", 1)
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBookMeetingEveryMethod(t *testing.T) {
	ctx := context.Background()
	s := newService(t, meetingDir(t))
	cases := []struct {
		method string
		phone  string
		want   Meeting
	}{
		{config.MethodVideo, "", Meeting{Method: "video", URL: "https://meet.example.com/room", Note: "Use the waiting room"}},
		{config.MethodWeCall, "555 123 4567", Meeting{Method: "we_call"}},
		{config.MethodYouCall, "", Meeting{Method: "you_call", Phone: "555 010 9999"}},
		{config.MethodOffice, "", Meeting{Method: "office", Address: "1 Office Rd, Town"}},
		{config.MethodOther, "", Meeting{Method: "other", Note: "Meet at the cafe on Main St"}},
	}
	for i, c := range cases {
		// One weekday each, Monday 2027-03-15 on, 09:00 New York.
		r := req("intro-call", call9.AddDate(0, 0, 3+i), "ann"+c.method)
		r.Meeting, r.Phone = c.method, c.phone
		b, err := s.Book(ctx, r, now)
		if err != nil {
			t.Fatalf("%s: %v", c.method, err)
		}
		if b.Meeting != c.want {
			t.Errorf("%s: meeting = %+v", c.method, b.Meeting)
		}
		if c.method == config.MethodWeCall && b.Phone != "555 123 4567" {
			t.Errorf("we_call phone = %q", b.Phone)
		}
		if c.method != config.MethodWeCall && b.Phone != "" {
			t.Errorf("%s: phone kept %q", c.method, b.Phone)
		}
		got, _ := s.Get(ctx, ByID(b.ID))
		if got.Meeting != c.want {
			t.Errorf("%s: stored %+v", c.method, got.Meeting)
		}
	}
}

func TestBookMeetingChoiceRequired(t *testing.T) {
	ctx := context.Background()
	s := newService(t, meetingDir(t))
	var ve *ValidationError
	if _, err := s.Book(ctx, req("intro-call", call9, "ann"), now); !errors.As(err, &ve) || ve.Field != "meeting" {
		t.Fatalf("no choice: %v", err)
	}
	r := req("intro-call", call9, "ann")
	r.Meeting = "address"
	if _, err := s.Book(ctx, r, now); !errors.As(err, &ve) || ve.Field != "meeting" {
		t.Fatalf("address: %v", err)
	}
	r.Meeting = "we_call"
	if _, err := s.Book(ctx, r, now); !errors.As(err, &ve) || ve.Field != "phone" {
		t.Fatalf("we_call without phone: %v", err)
	}
	// The fixture's own types have no methods: booking stays as before.
	b, err := newService(t, fixtureDir(t)).Book(ctx, req("intro-call", call9, "bob"), now)
	if err != nil || b.Meeting != (Meeting{}) {
		t.Fatalf("plain type: %+v %v", b.Meeting, err)
	}
}

func TestRescheduleAndChangeMeeting(t *testing.T) {
	ctx := context.Background()
	s := newService(t, meetingDir(t))
	r := req("intro-call", call9, "ann")
	r.Meeting = config.MethodVideo
	b, err := s.Book(ctx, r, now)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := s.RescheduleMeeting(ctx, ByToken(b.RescheduleToken), call10, now, 0, &MeetingChoice{Method: config.MethodWeCall, Phone: "555 222 3333"})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Meeting.Method != config.MethodWeCall || moved.Phone != "555 222 3333" || !moved.Start.Equal(call10) {
		t.Fatalf("moved = %+v", moved)
	}
	// A plain reschedule keeps the method.
	again, err := s.RescheduleMeeting(ctx, ByID(b.ID), call930, now, 0, nil)
	if err != nil || again.Meeting.Method != config.MethodWeCall {
		t.Fatalf("again = %+v, %v", again.Meeting, err)
	}
	changed, err := s.ChangeMeeting(ctx, ByID(b.ID), MeetingChoice{Method: config.MethodOffice}, now)
	if err != nil || changed.Meeting.Address != "1 Office Rd, Town" || !changed.Start.Equal(call930) {
		t.Fatalf("changed = %+v, %v", changed, err)
	}
	if changed.ChangedBy != ChangedByOwner {
		t.Errorf("changed by %q", changed.ChangedBy)
	}
	if _, err := s.ChangeMeeting(ctx, ByID(b.ID), MeetingChoice{Method: "address"}, now); err == nil {
		t.Error("changed to a method the service does not offer")
	}
}
