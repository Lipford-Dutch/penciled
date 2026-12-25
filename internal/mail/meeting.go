package mail

import (
	"fmt"
	"html/template"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/booking"
)

// meetingBlock is the "How you meet" block of an email.
type meetingBlock struct {
	Label    string
	Lines    []string
	Phone    string
	PhoneURI template.URL // tel: digits only, from config.PhoneURI
	JoinURL  string       // https:// only; html/template escapes it in the href
	MapURL   string
	Note     string
}

// newMeetingBlock describes b's meeting for role, or returns nil when the
// booking has none to show (a visit, or a booking made before methods).
func newMeetingBlock(b booking.Booking, role Role, businessName string) *meetingBlock {
	side := booking.SideCustomer
	if role == RoleOwner {
		side = booking.SideOwner
	}
	v := booking.ViewMeetingFor(b, businessName, side)
	if !v.Shown() {
		return nil
	}
	m := &meetingBlock{Label: v.Label, Phone: v.Phone, PhoneURI: template.URL(v.PhoneURI), JoinURL: v.URL, MapURL: v.MapURL, Note: v.Note}
	if role == RoleOwner {
		lines := v.OwnerLines()
		m.Lines = lines[1:]
		if v.Note != "" {
			m.Lines = m.Lines[:len(m.Lines)-1]
		}
	} else {
		m.Lines = []string{v.Line}
	}
	return m
}

// plain writes the block for the text/plain part.
func (m *meetingBlock) plain(b *strings.Builder) {
	fmt.Fprintf(b, "\nHow you meet: %s\n", m.Label)
	for _, l := range m.Lines {
		b.WriteString(l + "\n")
	}
	if m.JoinURL != "" && !strings.Contains(strings.Join(m.Lines, "\n"), m.JoinURL) {
		fmt.Fprintf(b, "Join: %s\n", m.JoinURL)
	}
	if m.MapURL != "" {
		fmt.Fprintf(b, "Map: %s\n", m.MapURL)
	}
	if m.Note != "" {
		b.WriteString(m.Note + "\n")
	}
}

// meetingHTML is the block in the HTML part; it is parsed into the mail
// template as "meeting".
const meetingHTML = `{{define "meeting"}}
    <div class="details meeting">
      <div class="row"><span class="label">How you meet:</span> <strong>{{.Label}}</strong></div>
      {{- range .Lines}}
      <div class="row">{{.}}</div>
      {{- end}}
      {{- if .JoinURL}}
      <p class="cta"><a class="button" href="{{.JoinURL}}">Join the call</a></p>
      {{- end}}
      {{- if .PhoneURI}}
      <p class="cta"><a class="button" href="{{.PhoneURI}}">Call {{.Phone}}</a></p>
      {{- end}}
      {{- if .MapURL}}
      <div class="row"><a href="{{.MapURL}}">Open in a map</a></div>
      {{- end}}
      {{- if .Note}}
      <div class="row">{{.Note}}</div>
      {{- end}}
    </div>
{{- end}}`
