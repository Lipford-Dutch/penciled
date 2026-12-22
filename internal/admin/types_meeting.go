package admin

import (
	"net/http"
	"slices"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// meetingFormData is the "How you meet" part of the service form.
type meetingFormData struct {
	Methods                []string // checked method keys
	OfficeAddress          string   // office: overrides the business office address
	YouCallPhone           string   // you_call: overrides the business phone
	VideoURL               string
	VideoInstructions      string
	GoogleMeetInstructions string
	GoogleMeetReady        bool   // true only while Google Calendar is connected and write-back is on
	GoogleMeetHint         string // why Google Meet is disabled when !GoogleMeetReady
	WeCallInstructions     string
	OtherText              string
	BizOffice              string // the business defaults, for hints
	BizPhone               string
	Problem                string // why a checked method cannot be offered yet
}

// googleMeetReady reports whether a service can use Google Meet right now,
// and a plain reason when it cannot.
func googleMeetReady(dataDir string, cfg *config.Config) (bool, string) {
	if cfg == nil || cfg.Calendar.Google == nil || !calendar.Connected(dataDir) {
		return false, "Connect Google Calendar and turn on calendar write-back in Calendars & email before using Google Meet."
	}
	if cfg.Calendar.Google.Write == "" {
		return false, "Choose a Google calendar to write appointments to in Calendars & email before using Google Meet."
	}
	return true, ""
}

// Has reports whether method is checked.
func (m meetingFormData) Has(method string) bool { return slices.Contains(m.Methods, method) }

// meetingFormFrom fills the form part from a service.
func meetingFormFrom(cfg *config.Config, et *config.EventType) meetingFormData {
	m := meetingFormData{BizOffice: cfg.Business.Office, BizPhone: cfg.Business.Phone, Problem: et.MeetingProblem(cfg.Business)}
	if et.NeedsAddress {
		m.Methods = []string{config.MethodAddress}
	}
	for _, mt := range et.Meetings {
		if mt.Method != config.MethodAddress {
			m.Methods = append(m.Methods, mt.Method)
		}
		switch mt.Method {
		case config.MethodOffice:
			m.OfficeAddress = mt.Address
		case config.MethodYouCall:
			m.YouCallPhone = mt.Phone
		case config.MethodVideo:
			m.VideoURL, m.VideoInstructions = mt.URL, mt.Instructions
		case config.MethodGoogleMeet:
			m.GoogleMeetInstructions = mt.Instructions
		case config.MethodWeCall:
			m.WeCallInstructions = mt.Instructions
		case config.MethodOther:
			m.OtherText = mt.Text
		}
	}
	return m
}

// parseMeetingForm reads the "How you meet" fields of a posted service form.
func parseMeetingForm(r *http.Request, cfg *config.Config) meetingFormData {
	var methods []string
	for _, v := range r.Form["meeting"] {
		if config.MethodLabel(v) != "" && !slices.Contains(methods, v) {
			methods = append(methods, v)
		}
	}
	return meetingFormData{
		Methods:                methods,
		OfficeAddress:          strings.TrimSpace(r.FormValue("meeting_office_address")),
		YouCallPhone:           strings.TrimSpace(r.FormValue("meeting_you_call_phone")),
		VideoURL:               strings.TrimSpace(r.FormValue("meeting_video_url")),
		VideoInstructions:      strings.TrimSpace(r.FormValue("meeting_video_instructions")),
		GoogleMeetInstructions: strings.TrimSpace(r.FormValue("meeting_google_meet_instructions")),
		WeCallInstructions:     strings.TrimSpace(r.FormValue("meeting_we_call_instructions")),
		OtherText:              strings.TrimSpace(r.FormValue("meeting_other_text")),
		BizOffice:              cfg.Business.Office,
		BizPhone:               cfg.Business.Phone,
	}
}

// buildMeetings checks the form part and returns the service's methods,
// adding a field error for each fault.
func buildMeetings(d *typeFormData) []config.Meeting {
	m := d.Meeting
	if m.Has(config.MethodAddress) && len(m.Methods) > 1 {
		addFieldError(&d.shellData, "meeting_methods", "How you meet", "“At your address” cannot be combined with other ways; make a separate service for visits")
	}
	if m.Has(config.MethodOffice) && m.OfficeAddress == "" && m.BizOffice == "" {
		addFieldError(&d.shellData, "meeting_office_address", "Office address", "enter the address, or add one in Settings › Business")
	}
	if m.Has(config.MethodYouCall) {
		switch {
		case m.YouCallPhone == "" && m.BizPhone == "":
			addFieldError(&d.shellData, "meeting_you_call_phone", "Number to call", "enter a phone number, or add one in Settings › Business")
		case m.YouCallPhone != "" && !config.ValidPhone(m.YouCallPhone):
			addFieldError(&d.shellData, "meeting_you_call_phone", "Number to call", "enter a phone number like 555 123 4567")
		}
	}
	if m.Has(config.MethodVideo) && !config.ValidVideoURL(m.VideoURL) {
		addFieldError(&d.shellData, "meeting_video_url", "Video link", "enter a link starting with https://")
	}
	if m.Has(config.MethodGoogleMeet) && !m.GoogleMeetReady {
		msg := m.GoogleMeetHint
		if msg == "" {
			msg = "Connect Google Calendar and turn on calendar write-back in Calendars & email before using Google Meet."
		}
		addFieldError(&d.shellData, "meeting_google_meet", "Google Meet", msg)
	}
	if m.Has(config.MethodOther) && m.OtherText == "" {
		addFieldError(&d.shellData, "meeting_other_text", "Other", "say how you meet")
	}
	for _, f := range []struct{ id, v string }{
		{"meeting_office_address", m.OfficeAddress}, {"meeting_video_instructions", m.VideoInstructions},
		{"meeting_google_meet_instructions", m.GoogleMeetInstructions},
		{"meeting_we_call_instructions", m.WeCallInstructions}, {"meeting_other_text", m.OtherText},
	} {
		if len(f.v) > 500 {
			addFieldError(&d.shellData, f.id, "How you meet", "keep this under 500 characters")
		}
	}
	var out []config.Meeting
	for _, method := range config.Methods() {
		if !m.Has(method) {
			continue
		}
		mt := config.Meeting{Method: method}
		switch method {
		case config.MethodOffice:
			mt.Address = m.OfficeAddress
		case config.MethodYouCall:
			mt.Phone = m.YouCallPhone
		case config.MethodVideo:
			mt.URL, mt.Instructions = m.VideoURL, m.VideoInstructions
		case config.MethodGoogleMeet:
			mt.Instructions = m.GoogleMeetInstructions
		case config.MethodWeCall:
			mt.Instructions = m.WeCallInstructions
		case config.MethodOther:
			mt.Text = m.OtherText
		}
		out = append(out, mt)
	}
	return out
}
