package mail

import (
	"bytes"
	"cmp"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

// Kind identifies the booking lifecycle email.
type Kind string

const (
	KindConfirmation Kind = "confirmation"
	KindReschedule   Kind = "reschedule"
	KindCancellation Kind = "cancellation"
	KindReminder     Kind = "reminder"     // sent to the visitor only, a set time before the start
	KindOnTheWay     Kind = "on_the_way"   // sent to the visitor only when the owner/crew heads out
	KindCompleted    Kind = "completed"    // sent to the customer only when the owner marks the visit done
	KindMeetingLink  Kind = "meeting_link" // sent to the customer only when a Google Meet link arrives after confirmation
)

// Role identifies whether the recipient is the visitor or the owner.
type Role string

const (
	RoleVisitor Role = "visitor"
	RoleOwner   Role = "owner"
)

// RenderInput holds everything needed to render the subject, plain-text, and HTML
// parts of a booking email.
type RenderInput struct {
	Kind          Kind
	Role          Role
	Booking       booking.Booking
	OldBooking    *booking.Booking // set for KindReschedule
	Details       bool             // KindReschedule only: the owner edited the customer's details
	StatusNote    string           // optional short note/ETA for KindOnTheWay
	EventName     string           // empty when the service is gone
	BusinessName  string
	BusinessPhone string // shown in customer email footer and when Locked
	BusinessEmail string // shown in customer email footer and when Locked
	BusinessZone  string
	TimeFormat    string // "24h" (default) or "12h"
	BaseURL       string
	Locked        bool   // true inside cancel_cutoff; omits cancel/reschedule links
	Accent        string // optional #rrggbb from [brand] accent; customer emails only
	LogoCID       string // optional inline CID for [brand] logo; customer emails only
	FooterText    string // optional plain-text [brand] email_footer; customer emails only
}

// Rendered is the output of Render: subject plus text/plain and text/html bodies.
type Rendered struct {
	Subject string
	Text    string
	HTML    string
}

type tmplData struct {
	BusinessName     string
	BusinessPhone    string
	BusinessPhoneURI template.URL
	BusinessEmail    string
	LogoSrc          template.URL // "cid:..." when customer email has a brand logo
	FooterText       string
	Accent           template.CSS
	AccentDk         template.CSS
	OnAccent         template.CSS
	OnAccentDk       template.CSS
	AccentText       template.CSS
	AccentTextDk     template.CSS
	Heading          string
	StatusWord       string
	StatusColor      template.CSS // light mode accent
	StatusColorDk    template.CSS // dark mode accent
	Lead             string
	EventName        string
	TimeLine         string
	OldTimeLine      string
	VisitorName      string
	VisitorEmail     string
	Phone            string
	Address          string
	Note             string
	StatusNote       string
	CancelReason     string
	Answers          []booking.Answer // the intake answers; owner mail only
	Meeting          *meetingBlock    // how the appointment happens; nil when it has no method
	CancelURL        string
	RescheduleURL    string
	BookAgainURL     string
	Locked           bool
	IsOwner          bool
	IsCancelled      bool
}

// FormatDate formats t in loc as an absolute spelled-out date ("Thursday, December 10, 2026").
func FormatDate(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("Monday, January 2, 2006")
}

// formatClock formats t in loc according to timeFormat ("12h" or "24h").
func formatClock(t time.Time, loc *time.Location, timeFormat string) string {
	return config.FormatClock(t.In(loc), timeFormat)
}

func formatBookingTime(b booking.Booking, zoneName string, loc *time.Location, timeFormat string) string {
	startStr := formatClock(b.Start, loc, timeFormat)
	endStr := formatClock(b.End, loc, timeFormat)
	dateStr := FormatDate(b.Start, loc)
	label := tz.Label(zoneName)
	if b.Kind == "window" {
		return fmt.Sprintf("between %s and %s on %s (%s)", startStr, endStr, dateStr, label)
	}
	return fmt.Sprintf("%s to %s on %s (%s)", startStr, endStr, dateStr, label)
}

func resolveZone(name, fallback string) (string, *time.Location) {
	if name != "" {
		if loc, err := time.LoadLocation(name); err == nil {
			return name, loc
		}
	}
	if fallback != "" {
		if loc, err := time.LoadLocation(fallback); err == nil {
			return fallback, loc
		}
	}
	return "UTC", time.UTC
}

// Render builds the subject, plain-text body, and HTML body for a booking email.
func Render(in RenderInput) (Rendered, error) {
	zoneName := in.Booking.TimeZone
	if in.Role == RoleOwner {
		zoneName = in.BusinessZone
	}
	zoneName, loc := resolveZone(zoneName, in.BusinessZone)

	dateStr := FormatDate(in.Booking.Start, loc)
	span := formatBookingTime(in.Booking, zoneName, loc, in.TimeFormat)

	var timeLine string
	if in.Booking.Kind == "window" {
		if in.Role == RoleVisitor {
			timeLine = "We will arrive " + span + "."
		} else {
			timeLine = "Arrival window: " + span + "."
		}
	} else {
		timeLine = span
	}

	var oldTimeLine string
	if in.Kind == KindReschedule && in.OldBooking != nil {
		oldTimeLine = formatBookingTime(*in.OldBooking, zoneName, loc, in.TimeFormat)
	}

	d := tmplData{
		BusinessName: in.BusinessName,
		Accent:       "#0c6b7d",
		AccentDk:     "#5cc8dc",
		OnAccent:     "#ffffff",
		OnAccentDk:   "#0f1113",
		AccentText:   "#0c6b7d",
		AccentTextDk: "#5cc8dc",
		EventName:    cmp.Or(in.EventName, "Appointment"),
		TimeLine:     timeLine,
		OldTimeLine:  oldTimeLine,
		VisitorName:  in.Booking.Name,
		VisitorEmail: in.Booking.Email,
		Phone:        in.Booking.Phone,
		Address:      in.Booking.Address(),
		Note:         in.Booking.Note,
		StatusNote:   strings.TrimSpace(in.StatusNote),
		IsOwner:      in.Role == RoleOwner,
		IsCancelled:  in.Kind == KindCancellation,
	}
	if in.Role == RoleVisitor {
		d.BusinessPhone = strings.TrimSpace(in.BusinessPhone)
		d.BusinessEmail = strings.TrimSpace(in.BusinessEmail)
		if d.BusinessPhone != "" {
			d.BusinessPhoneURI = template.URL(config.PhoneURI(d.BusinessPhone))
		}
		d.FooterText = strings.TrimSpace(in.FooterText)
		if in.LogoCID != "" {
			d.LogoSrc = template.URL("cid:" + sanitizeLine(in.LogoCID))
		}
		if a := strings.TrimSpace(in.Accent); a != "" && config.CheckAccent(a) == "" {
			p := config.AccentPalette(a)
			d.Accent = template.CSS(p.Light.Brand)
			d.OnAccent = template.CSS(p.Light.OnBrand)
			d.AccentText = template.CSS(p.Light.BrandText)
			d.AccentDk = template.CSS(p.Dark.Brand)
			d.OnAccentDk = template.CSS(p.Dark.OnBrand)
			d.AccentTextDk = template.CSS(p.Dark.BrandText)
		}
	}
	if in.Role == RoleOwner {
		d.Answers = in.Booking.Answers
	}
	if in.Kind == KindCancellation {
		if r := strings.TrimSpace(in.Booking.CancelReason); r != "" {
			if in.Role == RoleOwner || (in.Role == RoleVisitor && in.Booking.ChangedBy == booking.ChangedByOwner) {
				d.CancelReason = r
			}
		}
	}
	if in.Kind != KindCancellation && in.Kind != KindCompleted {
		d.Meeting = newMeetingBlock(in.Booking, in.Role, in.BusinessName)
	}
	// The owner changed how they meet, not when: no "new time" wording.
	sameTime := in.OldBooking != nil && in.OldBooking.Start.Equal(in.Booking.Start) && in.OldBooking.End.Equal(in.Booking.End)
	if sameTime {
		d.OldTimeLine = ""
	}

	var subject string
	switch in.Kind {
	case KindConfirmation:
		d.StatusWord = "Confirmed"
		d.StatusColor = "#2a6936"
		d.StatusColorDk = "#6fcf87"
		if in.Role == RoleVisitor {
			subject = fmt.Sprintf("Booking confirmed: %s on %s", d.EventName, dateStr)
			d.Heading = "You are booked"
			d.Lead = fmt.Sprintf("Your booking with %s is confirmed.", in.BusinessName)
		} else {
			subject = fmt.Sprintf("New appointment: %s — %s on %s", in.Booking.Name, d.EventName, dateStr)
			d.Heading = "New appointment"
			d.Lead = fmt.Sprintf("%s (%s) booked %s.", in.Booking.Name, in.Booking.Email, cmp.Or(in.EventName, "an appointment"))
		}
	case KindReschedule:
		d.StatusWord = "Confirmed"
		d.StatusColor = "#2a6936"
		d.StatusColorDk = "#6fcf87"
		if in.Details {
			subject, d.Heading, d.Lead = detailsWording(in, dateStr)
		} else if in.Role == RoleVisitor && sameTime {
			subject = fmt.Sprintf("Booking updated: %s on %s", d.EventName, dateStr)
			d.Heading = "Your booking was updated"
			d.Lead = fmt.Sprintf("%s changed how you will meet. The time is the same.", in.BusinessName)
		} else if in.Role == RoleVisitor {
			subject = fmt.Sprintf("Booking rescheduled: %s on %s", d.EventName, dateStr)
			d.Heading = "Your booking was rescheduled"
			d.Lead = fmt.Sprintf("Your booking with %s has a new time.", in.BusinessName)
		} else if sameTime {
			subject = fmt.Sprintf("Appointment updated: %s — %s on %s", in.Booking.Name, d.EventName, dateStr)
			d.Heading = "Appointment updated"
			d.Lead = fmt.Sprintf("How you meet %s (%s) for %s changed. The time is the same.", in.Booking.Name, in.Booking.Email, cmp.Or(in.EventName, "this appointment"))
		} else {
			subject = fmt.Sprintf("Appointment rescheduled: %s — %s on %s", in.Booking.Name, d.EventName, dateStr)
			d.Heading = "Appointment rescheduled"
			d.Lead = ownerLead(in, "rescheduled")
		}
	case KindReminder:
		d.StatusWord = "Confirmed"
		d.StatusColor = "#2a6936"
		d.StatusColorDk = "#6fcf87"
		subject = fmt.Sprintf("Reminder: %s on %s", d.EventName, dateStr)
		d.Heading = "Your booking is coming up"
		d.Lead = fmt.Sprintf("A reminder of your booking with %s. Nothing to do if the time still suits you.", in.BusinessName)
		if in.Role == RoleOwner {
			subject = fmt.Sprintf("Reminder: %s — %s on %s", in.Booking.Name, d.EventName, dateStr)
			d.Heading = "Appointment coming up"
			d.Lead = fmt.Sprintf("%s (%s) is booked for %s.", in.Booking.Name, in.Booking.Email, cmp.Or(in.EventName, "an appointment"))
		}
	case KindCancellation:
		d.StatusWord = "Cancelled"
		d.StatusColor = "#525b66"
		d.StatusColorDk = "#9ba4ae"
		if in.Role == RoleVisitor {
			subject = fmt.Sprintf("Booking cancelled: %s on %s", d.EventName, dateStr)
			d.Heading = "Your booking is cancelled"
			d.Lead = fmt.Sprintf("Your booking with %s has been cancelled.", in.BusinessName)
		} else {
			subject = fmt.Sprintf("Appointment cancelled: %s — %s on %s", in.Booking.Name, d.EventName, dateStr)
			d.Heading = "Appointment cancelled"
			d.Lead = ownerLead(in, "cancelled")
		}
	case KindOnTheWay:
		d.StatusWord = "On the way"
		d.StatusColor = "#0c6b7d"
		d.StatusColorDk = "#5cc8dc"
		subject = fmt.Sprintf("On the way: %s (%s)", d.EventName, in.BusinessName)
		d.Heading = "We are on the way"
		d.Lead = fmt.Sprintf("%s is on the way for your %s.", in.BusinessName, cmp.Or(in.EventName, "appointment"))
	case KindCompleted:
		d.StatusWord = "Done"
		d.StatusColor = "#2a6936"
		d.StatusColorDk = "#6fcf87"
		subject = fmt.Sprintf("Appointment complete: %s — %s", d.EventName, in.BusinessName)
		d.Heading = "Your appointment is complete"
		d.Lead = fmt.Sprintf("Thank you for choosing %s. Your %s on %s is complete.", in.BusinessName, cmp.Or(in.EventName, "appointment"), dateStr)
	case KindMeetingLink:
		d.StatusWord = "Confirmed"
		d.StatusColor = "#2a6936"
		d.StatusColorDk = "#6fcf87"
		subject = fmt.Sprintf("Your meeting link: %s on %s", d.EventName, dateStr)
		d.Heading = "Your meeting link"
		d.Lead = fmt.Sprintf("Here is your link to join %s with %s.", cmp.Or(in.EventName, "your appointment"), in.BusinessName)
	}

	if in.Role == RoleVisitor && in.Kind == KindCancellation && in.EventName != "" && in.BaseURL != "" && in.Booking.EventType != "" {
		d.BookAgainURL = strings.TrimRight(in.BaseURL, "/") + "/" + in.Booking.EventType
	}
	if in.Role == RoleVisitor && in.Kind != KindCancellation && in.Kind != KindOnTheWay && in.Kind != KindCompleted {
		if in.Locked {
			d.Locked = true
		} else if in.BaseURL != "" {
			base := strings.TrimRight(in.BaseURL, "/")
			d.RescheduleURL = base + "/b/" + in.Booking.RescheduleToken
			d.CancelURL = base + "/b/" + in.Booking.CancelToken
		}
	}

	text := renderPlain(d)
	var htmlBuf bytes.Buffer
	if err := emailHTMLTmpl.Execute(&htmlBuf, d); err != nil {
		return Rendered{}, fmt.Errorf("render html: %w", err)
	}
	return Rendered{
		Subject: sanitizeLine(subject),
		Text:    text,
		HTML:    htmlBuf.String(),
	}, nil
}

// ownerLead tells the owner who did what ("cancelled", "rescheduled") to a
// booking. It names the customer only when the customer did it.
func ownerLead(in RenderInput, did string) string {
	who := fmt.Sprintf("%s (%s)", in.Booking.Name, in.Booking.Email)
	switch in.Booking.ChangedBy {
	case booking.ChangedByVisitor:
		return fmt.Sprintf("%s %s %s.", who, did, cmp.Or(in.EventName, "their appointment"))
	case booking.ChangedByOwner:
		return fmt.Sprintf("You %s %s for %s.", did, cmp.Or(in.EventName, "the appointment"), who)
	}
	return fmt.Sprintf("%s for %s was %s.", cmp.Or(in.EventName, "The appointment"), who, did)
}

func renderPlain(d tmplData) string {
	var b strings.Builder
	b.WriteString(d.Heading + "\n\n")
	b.WriteString(d.Lead + "\n\n")
	if d.StatusNote != "" {
		fmt.Fprintf(&b, "Update: %s\n\n", d.StatusNote)
	}
	if d.IsOwner {
		fmt.Fprintf(&b, "Customer: %s <%s>\n", d.VisitorName, d.VisitorEmail)
	}
	fmt.Fprintf(&b, "Event: %s\n", d.EventName)
	fmt.Fprintf(&b, "Status: %s\n", d.StatusWord)
	if d.IsCancelled {
		fmt.Fprintf(&b, "Was scheduled: %s\n", d.TimeLine)
	} else {
		fmt.Fprintf(&b, "When: %s\n", d.TimeLine)
	}
	if d.OldTimeLine != "" {
		fmt.Fprintf(&b, "Previous time: %s\n", d.OldTimeLine)
	}
	if d.Phone != "" {
		fmt.Fprintf(&b, "Phone: %s\n", d.Phone)
	}
	if d.Address != "" {
		fmt.Fprintf(&b, "Address: %s\n", d.Address)
	}
	if d.Meeting != nil {
		d.Meeting.plain(&b)
	}
	if d.CancelReason != "" {
		fmt.Fprintf(&b, "\nReason:\n%s\n", d.CancelReason)
	}
	if d.Note != "" {
		fmt.Fprintf(&b, "\nNote:\n%s\n", d.Note)
	}
	if len(d.Answers) > 0 {
		b.WriteString("\nAnswers:\n")
		for _, a := range d.Answers {
			fmt.Fprintf(&b, "%s: %s\n", a.Label, a.Value)
		}
	}
	if d.BookAgainURL != "" {
		fmt.Fprintf(&b, "\nBook again: %s\n", d.BookAgainURL)
	}
	if d.RescheduleURL != "" || d.CancelURL != "" {
		b.WriteString("\nNeed to make a change?\n")
		if d.RescheduleURL != "" {
			fmt.Fprintf(&b, "Reschedule: %s\n", d.RescheduleURL)
		}
		if d.CancelURL != "" {
			fmt.Fprintf(&b, "Cancel: %s\n", d.CancelURL)
		}
	} else if d.Locked {
		who := d.BusinessName
		if who == "" {
			who = "us"
		}
		fmt.Fprintf(&b, "\nNeed to make a change? Contact %s directly.\n", who)
		if d.BusinessPhone != "" {
			fmt.Fprintf(&b, "Phone: %s\n", d.BusinessPhone)
		}
		if d.BusinessEmail != "" {
			fmt.Fprintf(&b, "Email: %s\n", d.BusinessEmail)
		}
	}
	fmt.Fprintf(&b, "\n— %s\n", d.BusinessName)
	if !d.IsOwner {
		if d.BusinessPhone != "" {
			fmt.Fprintf(&b, "Phone: %s\n", d.BusinessPhone)
		}
		if d.BusinessEmail != "" {
			fmt.Fprintf(&b, "Email: %s\n", d.BusinessEmail)
		}
		if d.FooterText != "" {
			fmt.Fprintf(&b, "\n%s\n", d.FooterText)
		}
	}
	return b.String()
}

var emailHTMLTmpl = template.Must(template.Must(template.New("mail").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="color-scheme" content="light dark">
<meta name="supported-color-schemes" content="light dark">
<style>
  body { margin: 0; padding: 24px 16px; background-color: #f4f6f8; color: #14181c; font-family: system-ui, -apple-system, sans-serif; font-size: 16px; line-height: 1.5; }
  .sheet { max-width: 580px; margin: 0 auto; background-color: #ffffff; border: 1px solid #d8dde3; border-radius: 12px; padding: 24px; }
  .logo-wrap { margin: 0 0 12px 0; }
  .logo { display: block; max-width: 180px; max-height: 48px; width: auto; height: auto; }
  .biz { font-size: 14px; color: #525b66; margin: 0 0 8px 0; }
  h1 { font-size: 22px; line-height: 1.25; margin: 0 0 12px 0; padding-bottom: 10px; border-bottom: 2px solid {{.Accent}}; color: #14181c; }
  .lead { margin: 0 0 16px 0; }
  .details { border-top: 1px solid #d8dde3; border-bottom: 1px solid #d8dde3; padding: 12px 0; margin: 16px 0; }
  .row { margin: 6px 0; }
  .label { color: #525b66; font-size: 14px; }
  .status { color: {{.StatusColor}}; }
  .note { background-color: #edf0f3; border-left: 3px solid #7d8690; padding: 12px; margin: 16px 0; white-space: pre-wrap; }
  .links { margin: 16px 0 0 0; font-size: 14px; }
  .links a, .meeting a, .foot a { color: {{.AccentText}}; }
  .cta { margin: 12px 0; }
  .cta a.button, .meeting a.button { display: inline-block; padding: 10px 18px; border-radius: 8px; background-color: {{.Accent}}; color: {{.OnAccent}}; text-decoration: none; font-weight: 600; }
  .foot { max-width: 580px; margin: 12px auto 0 auto; font-size: 13px; color: #525b66; }
  .foot p { margin: 4px 0; }
  .foot-custom { white-space: pre-wrap; }
  @media (prefers-color-scheme: dark) {
    body { background-color: #0f1113 !important; color: #edf0f2 !important; }
    .sheet { background-color: #171a1d !important; border-color: #2b3137 !important; }
    .biz, .label, .foot { color: #9ba4ae !important; }
    .status { color: {{.StatusColorDk}} !important; }
    h1 { color: #edf0f2 !important; border-bottom-color: {{.AccentDk}} !important; }
    .details { border-color: #2b3137 !important; }
    .note { background-color: #1e2226 !important; border-left-color: #6c757f !important; }
    .links a, .meeting a, .foot a { color: {{.AccentTextDk}} !important; }
    .cta a.button, .meeting a.button { background-color: {{.AccentDk}} !important; color: {{.OnAccentDk}} !important; }
  }
</style>
</head>
<body>
  <div class="sheet">
    {{- if .LogoSrc}}
    <p class="logo-wrap"><img class="logo" src="{{.LogoSrc}}" alt="{{.BusinessName}}"></p>
    {{- end}}
    <p class="biz">{{.BusinessName}}</p>
    <h1>{{.Heading}}</h1>
    <p class="lead">{{.Lead}}</p>
    {{- if .StatusNote}}
    <div class="note"><span class="label">Update</span><br>{{.StatusNote}}</div>
    {{- end}}
    <div class="details">
      {{- if .IsOwner}}
      <div class="row"><span class="label">Customer:</span> {{.VisitorName}} ({{.VisitorEmail}})</div>
      {{- end}}
      <div class="row"><span class="label">Event:</span> {{.EventName}}</div>
      <div class="row"><span class="label">Status:</span> <strong class="status">{{.StatusWord}}</strong></div>
      {{- if .IsCancelled}}
      <div class="row"><span class="label">Was scheduled:</span> {{.TimeLine}}</div>
      {{- else}}
      <div class="row"><span class="label">When:</span> {{.TimeLine}}</div>
      {{- end}}
      {{- if .OldTimeLine}}
      <div class="row"><span class="label">Previous time:</span> {{.OldTimeLine}}</div>
      {{- end}}
      {{- if .Phone}}
      <div class="row"><span class="label">Phone:</span> {{.Phone}}</div>
      {{- end}}
      {{- if .Address}}
      <div class="row"><span class="label">Address:</span> {{.Address}}</div>
      {{- end}}
    </div>
    {{- with .Meeting}}{{template "meeting" .}}{{end}}
    {{- if .CancelReason}}
    <div class="note"><span class="label">Reason</span><br>{{.CancelReason}}</div>
    {{- end}}
    {{- if .Note}}
    <div class="note"><span class="label">Note</span><br>{{.Note}}</div>
    {{- end}}
    {{- if .Answers}}
    <div class="details">
      {{- range .Answers}}
      <div class="row"><span class="label">{{.Label}}:</span> {{.Value}}</div>
      {{- end}}
    </div>
    {{- end}}
    {{- if .BookAgainURL}}
    <p class="cta"><a class="button" href="{{.BookAgainURL}}">Book again</a></p>
    {{- end}}
    {{- if or .RescheduleURL .CancelURL}}
    <div class="links">
      {{- if .RescheduleURL}}<p><a href="{{.RescheduleURL}}">Reschedule booking</a></p>{{end}}
      {{- if .CancelURL}}<p><a href="{{.CancelURL}}">Cancel booking</a></p>{{end}}
    </div>
    {{- else if .Locked}}
    <div class="links">
      <p>Need to make a change? Contact {{if .BusinessName}}{{.BusinessName}}{{else}}us{{end}} directly.</p>
      {{- if .BusinessPhone}}<p>Phone: {{if .BusinessPhoneURI}}<a href="{{.BusinessPhoneURI}}">{{.BusinessPhone}}</a>{{else}}{{.BusinessPhone}}{{end}}</p>{{end}}
      {{- if .BusinessEmail}}<p>Email: <a href="mailto:{{.BusinessEmail}}">{{.BusinessEmail}}</a></p>{{end}}
    </div>
    {{- end}}
  </div>
  {{- if not .IsOwner}}
  <div class="foot">
    <p>{{.BusinessName}}{{if .BusinessPhone}} · {{if .BusinessPhoneURI}}<a href="{{.BusinessPhoneURI}}">{{.BusinessPhone}}</a>{{else}}{{.BusinessPhone}}{{end}}{{end}}{{if .BusinessEmail}} · <a href="mailto:{{.BusinessEmail}}">{{.BusinessEmail}}</a>{{end}}</p>
    {{- if .FooterText}}
    <p class="foot-custom">{{.FooterText}}</p>
    {{- end}}
  </div>
  {{- else}}
  <p class="foot">{{.BusinessName}}</p>
  {{- end}}
</body>
</html>
`)).Parse(meetingHTML))
