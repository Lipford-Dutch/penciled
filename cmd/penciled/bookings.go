package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// jsonBooking is a booking in --json output. Tokens are filled in only by
// book, the one time they are shown.
type jsonBooking struct {
	ID              int64        `json:"id"`
	EventType       string       `json:"event_type"`
	Kind            string       `json:"kind"`
	Start           string       `json:"start"`
	End             string       `json:"end"`
	Name            string       `json:"name"`
	Email           string       `json:"email"`
	Phone           string       `json:"phone,omitempty"`
	TimeZone        string       `json:"time_zone"`
	Note            string       `json:"note"`
	Status          string       `json:"status"`
	Street          string       `json:"street,omitempty"`
	City            string       `json:"city,omitempty"`
	PostalCode      string       `json:"postal_code,omitempty"`
	Zone            string       `json:"zone,omitempty"`
	CrewSlug        string       `json:"crew_slug,omitempty"`
	Mail            string       `json:"mail,omitempty"`
	CreatedAt       string       `json:"created_at"`
	UpdatedAt       string       `json:"updated_at"`
	CancelToken     string       `json:"cancel_token,omitempty"`
	RescheduleToken string       `json:"reschedule_token,omitempty"`
	Answers         []jsonAnswer `json:"answers,omitempty"`
	Meeting         *jsonMeeting `json:"meeting,omitempty"`
}

// jsonMeeting is a booking's meeting method in --json output.
type jsonMeeting struct {
	Method  string `json:"method"`
	URL     string `json:"url,omitempty"`
	Phone   string `json:"phone,omitempty"`
	Address string `json:"address,omitempty"`
	Note    string `json:"note,omitempty"`
}

func meetingJSON(m booking.Meeting) *jsonMeeting {
	if m.Method == "" {
		return nil
	}
	return &jsonMeeting{Method: m.Method, URL: m.URL, Phone: m.Phone, Address: m.Address, Note: m.Note}
}

// jsonAnswer is one intake answer in --json output.
type jsonAnswer struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

func answersJSON(as []booking.Answer) []jsonAnswer {
	if len(as) == 0 {
		return nil
	}
	out := make([]jsonAnswer, len(as))
	for i, a := range as {
		out[i] = jsonAnswer{ID: a.QuestionID, Label: a.Label, Kind: a.Kind, Value: a.Value}
	}
	return out
}

// answerFlags collects repeated --answer id=value flags.
type answerFlags map[string]string

func (a answerFlags) String() string { return "" }

func (a answerFlags) Set(v string) error {
	id, val, ok := strings.Cut(v, "=")
	id = strings.TrimSpace(id)
	if !ok || id == "" {
		return errors.New(`want id=value, like --answer gate-code=1234`)
	}
	if _, dup := a[id]; dup {
		return fmt.Errorf("question %q is answered twice", id)
	}
	a[id] = val
	return nil
}

func toJSON(b booking.Booking) jsonBooking {
	f := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	return jsonBooking{
		ID: b.ID, EventType: b.EventType, Kind: b.Kind, Start: f(b.Start), End: f(b.End),
		Name: b.Name, Email: b.Email, Phone: b.Phone, TimeZone: b.TimeZone, Note: b.Note, Status: b.Status,
		CreatedAt: f(b.CreatedAt), UpdatedAt: f(b.UpdatedAt),
		Street: b.Street, City: b.City, PostalCode: b.PostalCode, Zone: b.Zone, CrewSlug: b.CrewSlug,
		Answers: answersJSON(b.Answers), Meeting: meetingJSON(b.Meeting),
	}
}

func cmdBook(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	var r booking.Request
	fs := newFlagSet("book", &gf, stderr)
	fs.BoolVar(&gf.asJSON, "json", gf.asJSON, "JSON output")
	fs.StringVar(&r.Name, "name", "", "visitor name")
	fs.StringVar(&r.Email, "email", "", "visitor email")
	fs.StringVar(&r.Phone, "phone", "", "visitor phone number (visit types)")
	fs.StringVar(&r.TimeZone, "zone", "", "visitor IANA time zone (default: the event type's)")
	fs.StringVar(&r.Note, "note", "", "note")
	fs.StringVar(&r.Street, "street", "", "street address (visit types)")
	fs.StringVar(&r.City, "city", "", "city or town (visit types)")
	fs.StringVar(&r.PostalCode, "postal", "", "postal code (visit types)")
	fs.StringVar(&r.CrewSlug, "crew", "", "crew slug (multi-crew setups)")
	fs.StringVar(&r.Meeting, "meeting", "", "meeting method when the type offers several (video, we_call, you_call, office, other)")
	answers := answerFlags{}
	fs.Var(answers, "answer", "answer to an intake question as id=value (repeatable)")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 2 {
		fmt.Fprintln(stderr, "usage: penciled book <type> <start> --name <n> --email <e> [--zone <iana>] [--note <t>]\n"+
			"                     [--phone <p> --street <s> --city <c> --postal <code>] [--meeting <method>]\n"+
			"                     [--answer <id>=<value>]... [--json]")
		return exitUsage
	}
	r.Type = pos[0]
	if len(answers) > 0 {
		r.Answers = answers
	}
	if r.Start, err = time.Parse(time.RFC3339, pos[1]); err != nil {
		fmt.Fprintf(stderr, "penciled: book: invalid start %q (want RFC 3339, like 2027-03-12T14:00:00Z)\n", pos[1])
		return exitUsage
	}
	return withService(gf, "book", stderr, func(ctx context.Context, svc *booking.Service, now time.Time) int {
		b, err := svc.Book(ctx, r, now)
		if err != nil {
			return fail(stderr, "book", err)
		}
		if gf.asJSON {
			out := toJSON(b)
			out.CancelToken, out.RescheduleToken = b.CancelToken, b.RescheduleToken
			return writeJSON(stdout, stderr, out)
		}
		fmt.Fprintf(stdout, "booked %s\ncancel token:     %s\nreschedule token: %s\n",
			describe(b, zones(gf)), b.CancelToken, b.RescheduleToken)
		return exitOK
	})
}

func cmdBookings(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	var all bool
	fs := newFlagSet("bookings", &gf, stderr)
	fs.BoolVar(&gf.asJSON, "json", gf.asJSON, "JSON output")
	fs.BoolVar(&all, "all", false, "include past and cancelled bookings")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 0 {
		fmt.Fprintln(stderr, "usage: penciled bookings [--all] [--json]")
		return exitUsage
	}
	return withService(gf, "bookings", stderr, func(ctx context.Context, svc *booking.Service, now time.Time) int {
		f := booking.Filter{EndAfter: now}
		if all {
			f = booking.Filter{IncludeCancelled: true}
		}
		list, err := svc.List(ctx, f)
		if err != nil {
			return fail(stderr, "bookings", err)
		}
		ids := make([]int64, len(list))
		for i, b := range list {
			ids[i] = b.ID
		}
		mailMap, err := svc.Store.LatestMailStatus(ctx, ids)
		if err != nil {
			return fail(stderr, "bookings", err)
		}
		mailFor := func(id int64) store.MailSummary {
			if ms, ok := mailMap[id]; ok {
				return ms
			}
			return store.MailSummary{Status: store.MailStatusOff}
		}
		if gf.asJSON {
			out := make([]jsonBooking, len(list))
			for i, b := range list {
				jb := toJSON(b)
				jb.Mail = mailFor(b.ID).Status
				out[i] = jb
			}
			return writeJSON(stdout, stderr, out)
		}
		if len(list) == 0 {
			fmt.Fprintln(stdout, "(no bookings)")
			return exitOK
		}
		z := zones(gf)
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		for _, b := range list {
			ms := mailFor(b.ID)
			mailCol := ms.Status
			if ms.Status == store.MailStatusFailed && ms.Error != "" {
				mailCol = fmt.Sprintf("failed (%s)", ms.Error)
			}
			line := fmt.Sprintf("%d\t%s\t%s\t%s\t%s <%s>\t%s", b.ID, b.Status, b.EventType,
				localSpan(b.Start, b.End, z(b.EventType)), b.Name, b.Email, mailCol)
			if b.Phone != "" {
				line += "\t" + b.Phone
			}
			if b.HasAddress() {
				line += "\t" + b.Address()
			}
			fmt.Fprintln(tw, line)
		}
		_ = tw.Flush()
		return exitOK
	})
}

func cmdCancel(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("cancel", &gf, stderr)
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	id, ok := parseID(pos, 1)
	if !ok {
		fmt.Fprintln(stderr, "usage: penciled cancel <id>")
		return exitUsage
	}
	return withService(gf, "cancel", stderr, func(ctx context.Context, svc *booking.Service, now time.Time) int {
		_, err := svc.Cancel(ctx, booking.ByID(id), now)
		switch {
		case errors.Is(err, booking.ErrAlreadyCancelled):
			fmt.Fprintf(stdout, "booking %d was already cancelled\n", id)
		case err != nil:
			return fail(stderr, "cancel", err)
		default:
			fmt.Fprintf(stdout, "cancelled booking %d\n", id)
		}
		return exitOK
	})
}

func cmdReschedule(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("reschedule", &gf, stderr)
	fs.BoolVar(&gf.asJSON, "json", gf.asJSON, "JSON output")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	id, ok := parseID(pos, 2)
	var start time.Time
	if ok {
		start, err = time.Parse(time.RFC3339, pos[1])
	}
	if !ok || err != nil {
		fmt.Fprintln(stderr, "usage: penciled reschedule <id> <start> [--json]   (<start> is RFC 3339)")
		return exitUsage
	}
	return withService(gf, "reschedule", stderr, func(ctx context.Context, svc *booking.Service, now time.Time) int {
		b, err := svc.RescheduleMeeting(ctx, booking.ByID(id), start, now, 0, nil)
		if err != nil {
			return fail(stderr, "reschedule", err)
		}
		if gf.asJSON {
			return writeJSON(stdout, stderr, toJSON(b))
		}
		fmt.Fprintf(stdout, "rescheduled %s\n", describe(b, zones(gf)))
		return exitOK
	})
}
