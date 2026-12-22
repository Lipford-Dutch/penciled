package config

import (
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
)

// maxDescription is the longest event-type description, in characters.
const maxDescription = 500

// MaxCancelCutoff is the longest cancel_cutoff an event type may have.
const MaxCancelCutoff = 30 * 24 * time.Hour

type rawConfig struct {
	Overrides []DateOverride `toml:"override"`
	Crews     []rawCrew      `toml:"crews"`
	Business  rawBusiness    `toml:"business"`
	Server    rawServer      `toml:"server"`
	Calendar  rawCalendar    `toml:"calendar"`
	Mail      *rawMail       `toml:"mail"`
	Service   rawServiceArea `toml:"service_area"`
	Brand     rawBrand       `toml:"brand"`
	Embed     rawEmbed       `toml:"embed"`
}

type rawServer struct {
	Addr                     string   `toml:"addr"`
	BaseURL                  string   `toml:"base_url"`
	TrustedProxies           []string `toml:"trusted_proxies"`
	MaxBookingsPerIP         *int     `toml:"max_bookings_per_ip"`
	MaxUpcomingPerEmail      *int     `toml:"max_upcoming_per_email"`
	MaxReschedulesPerBooking *int     `toml:"max_reschedules_per_booking"`
	AgentDiscovery           *bool    `toml:"agent_discovery"`
}

type rawBusiness struct {
	Name       string `toml:"name"`
	Phone      string `toml:"phone"`
	Email      string `toml:"email"`
	TimeZone   string `toml:"time_zone"`
	TimeFormat string `toml:"time_format"`
	Holidays   string `toml:"holidays"`
	Mode       string `toml:"mode"`
	Office     string `toml:"office_address"`
}

type rawEventType struct {
	Name          string        `toml:"name"`
	Description   string        `toml:"description"`
	Kind          string        `toml:"kind"`
	Length        string        `toml:"length"`
	Step          string        `toml:"step"`
	BufferBefore  string        `toml:"buffer_before"`
	BufferAfter   string        `toml:"buffer_after"`
	MinimumNotice string        `toml:"minimum_notice"`
	HowFarAhead   string        `toml:"how_far_ahead"`
	CancelCutoff  string        `toml:"cancel_cutoff"`
	DailyCap      int           `toml:"daily_cap"`
	TimeZone      string        `toml:"time_zone"`
	Enabled       *bool         `toml:"enabled"`
	Archived      bool          `toml:"archived"`
	Hours         rawHours      `toml:"hours"`
	Windows       []rawWindow   `toml:"windows"`
	NeedsAddress  bool          `toml:"needs_address"`
	TravelBuffer  string        `toml:"travel_buffer"`
	Reminders     []string      `toml:"reminders"`
	Questions     []rawQuestion `toml:"question"`
	Crews         []string      `toml:"crews"`
	Meetings      []rawMeeting  `toml:"meeting"`
}

type rawHours struct {
	Mon []string `toml:"mon"`
	Tue []string `toml:"tue"`
	Wed []string `toml:"wed"`
	Thu []string `toml:"thu"`
	Fri []string `toml:"fri"`
	Sat []string `toml:"sat"`
	Sun []string `toml:"sun"`
}

type rawWindow struct {
	Start    string   `toml:"start"`
	End      string   `toml:"end"`
	Capacity int      `toml:"capacity"`
	Days     []string `toml:"days"`
}

func loadConfigFile(path, rel string) (*Config, []FieldError) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []FieldError{{File: rel, Key: "file", Msg: err.Error()}}
	}
	cfg, errs := parseConfigBytes(data, rel)
	if cfg != nil {
		cfg.Server.applyListenAddr(filepath.Dir(path))
	}
	return cfg, errs
}

func parseConfigBytes(data []byte, rel string) (*Config, []FieldError) {
	var raw rawConfig
	md, err := toml.Decode(string(data), &raw)
	if err != nil {
		return nil, []FieldError{{File: rel, Key: "toml", Msg: err.Error()}}
	}
	var errs []FieldError
	errs = append(errs, undecodedErrors(rel, md)...)

	name := strings.TrimSpace(raw.Business.Name)
	if name == "" {
		errs = append(errs, FieldError{File: rel, Key: "business.name", Msg: "must not be empty"})
	} else if hasControl(name) {
		errs = append(errs, FieldError{File: rel, Key: "business.name", Msg: "must be a single line of text"})
	}
	bizPhone, bizEmail := strings.TrimSpace(raw.Business.Phone), strings.TrimSpace(raw.Business.Email)
	if bizPhone != "" && !ValidPhone(bizPhone) {
		errs = append(errs, FieldError{File: rel, Key: "business.phone", Msg: `must be a phone number like "555 123 4567"`})
	}
	if bizEmail != "" {
		if a, err := mail.ParseAddress(bizEmail); err != nil || a.Address != bizEmail {
			errs = append(errs, FieldError{File: rel, Key: "business.email", Msg: "must be a plain address like name@example.com"})
		}
	}
	loc, msg := parseLocation(raw.Business.TimeZone)
	if msg != "" {
		errs = append(errs, FieldError{File: rel, Key: "business.time_zone", Msg: msg})
	}
	tf := strings.TrimSpace(raw.Business.TimeFormat)
	if tf == "" {
		tf = TimeFormat12h
	} else if tf != TimeFormat24h && tf != TimeFormat12h {
		errs = append(errs, FieldError{File: rel, Key: "business.time_format", Msg: `must be "12h" or "24h"`})
	}
	holidays := strings.TrimSpace(raw.Business.Holidays)
	if holidays != "" && holidays != HolidaysUS {
		errs = append(errs, FieldError{File: rel, Key: "business.holidays", Msg: `must be "" or "us"`})
	}
	office := strings.TrimSpace(raw.Business.Office)
	if len(office) > maxMeetingText {
		errs = append(errs, FieldError{File: rel, Key: "business.office_address", Msg: "is too long"})
	} else if hasControl(office) {
		errs = append(errs, FieldError{File: rel, Key: "business.office_address", Msg: "must be a single line of text"})
	}
	mode := strings.TrimSpace(raw.Business.Mode)
	if mode == "" {
		mode = ModeBoth
	} else if mode != ModeMeetings && mode != ModeVisits && mode != ModeBoth {
		errs = append(errs, FieldError{File: rel, Key: "business.mode", Msg: `must be "meetings", "visits" or "both"`})
	}
	server, serverErrs := parseServer(rel, raw.Server)
	errs = append(errs, serverErrs...)
	cal, calErrs := parseCalendar(rel, raw.Calendar)
	errs = append(errs, calErrs...)
	crews, crewErrs := parseCrews(rel, raw.Crews, cal)
	errs = append(errs, crewErrs...)
	mailCfg, mailErrs := parseMail(rel, raw.Mail)
	errs = append(errs, mailErrs...)
	errs = append(errs, validateOverrides(rel, raw.Overrides)...)
	area, areaErrs := parseServiceArea(rel, raw.Service)
	errs = append(errs, areaErrs...)
	brand, brandErrs := parseBrand(rel, raw.Brand)
	errs = append(errs, brandErrs...)
	embed, embedErrs := parseEmbed(rel, raw.Embed)
	errs = append(errs, embedErrs...)
	if len(errs) > 0 {
		return nil, errs
	}
	return &Config{
		Overrides: raw.Overrides,
		Crews:     crews,
		Business: Business{
			Name:       name,
			Phone:      bizPhone,
			Email:      bizEmail,
			TimeZone:   raw.Business.TimeZone,
			TimeFormat: tf,
			Holidays:   holidays,
			Mode:       mode,
			Office:     office,
			Location:   loc,
		},
		Server:   server,
		Calendar: cal,
		Mail:     mailCfg,
		Service:  area,
		Brand:    brand,
		Embed:    embed,
	}, nil
}

func loadEventTypeFile(path, rel, slug, defaultTZ string, defaultLoc *time.Location) (*EventType, []FieldError) {
	data, err := os.ReadFile(path)
	if err != nil {
		var errs []FieldError
		if !validSlug(slug) {
			errs = append(errs, FieldError{File: rel, Key: "slug", Msg: "must match [a-z0-9][a-z0-9-]*"})
		} else if isReservedSlug(slug) {
			errs = append(errs, FieldError{File: rel, Key: "slug", Msg: "is reserved"})
		}
		return nil, append(errs, FieldError{File: rel, Key: "file", Msg: err.Error()})
	}
	return parseEventTypeBytes(data, rel, slug, defaultTZ, defaultLoc)
}

func parseEventTypeBytes(data []byte, rel, slug, defaultTZ string, defaultLoc *time.Location) (*EventType, []FieldError) {
	var errs []FieldError
	if !validSlug(slug) {
		errs = append(errs, FieldError{File: rel, Key: "slug", Msg: "must match [a-z0-9][a-z0-9-]*"})
	} else if isReservedSlug(slug) {
		errs = append(errs, FieldError{File: rel, Key: "slug", Msg: "is reserved"})
	}
	var raw rawEventType
	md, err := toml.Decode(string(data), &raw)
	if err != nil {
		return nil, append(errs, FieldError{File: rel, Key: "toml", Msg: err.Error()})
	}
	errs = append(errs, undecodedErrors(rel, md)...)

	name := strings.TrimSpace(raw.Name)
	if name == "" {
		errs = append(errs, FieldError{File: rel, Key: "name", Msg: "must not be empty"})
	} else if hasControl(name) {
		errs = append(errs, FieldError{File: rel, Key: "name", Msg: "must be a single line of text"})
	}
	description := strings.ReplaceAll(raw.Description, "\r\n", "\n")
	description = strings.ReplaceAll(description, "\r", "\n")
	description = strings.TrimSpace(description)
	if utf8.RuneCountInString(description) > maxDescription {
		errs = append(errs, FieldError{File: rel, Key: "description", Msg: fmt.Sprintf("must be at most %d characters", maxDescription)})
	} else if hasNonNewlineControl(description) {
		errs = append(errs, FieldError{File: rel, Key: "description", Msg: "must not contain control characters"})
	}
	if raw.Kind != "exact" && raw.Kind != "window" {
		errs = append(errs, FieldError{File: rel, Key: "kind", Msg: `must be "exact" or "window"`})
	}

	length, msg := parseDurationMinutes(raw.Length, true)
	if msg != "" {
		errs = append(errs, FieldError{File: rel, Key: "length", Msg: msg})
	}
	bufBefore, msg := parseDurationMinutes(raw.BufferBefore, false)
	if msg != "" {
		errs = append(errs, FieldError{File: rel, Key: "buffer_before", Msg: msg})
	}
	bufAfter, msg := parseDurationMinutes(raw.BufferAfter, false)
	if msg != "" {
		errs = append(errs, FieldError{File: rel, Key: "buffer_after", Msg: msg})
	}
	minNotice, msg := parseDurationMinutes(raw.MinimumNotice, false)
	if msg != "" {
		errs = append(errs, FieldError{File: rel, Key: "minimum_notice", Msg: msg})
	}
	horizonDays, msg := parseDays(raw.HowFarAhead)
	if msg != "" {
		errs = append(errs, FieldError{File: rel, Key: "how_far_ahead", Msg: msg})
	}
	cancelCutoff, msg := parseDurationMinutes(raw.CancelCutoff, false)
	if msg != "" {
		errs = append(errs, FieldError{File: rel, Key: "cancel_cutoff", Msg: msg})
	} else if cancelCutoff > MaxCancelCutoff {
		errs = append(errs, FieldError{File: rel, Key: "cancel_cutoff", Msg: "must be at most 720h (30 days)"})
	}
	meetings, meetErrs := parseMeetings(rel, raw.Meetings, raw.NeedsAddress)
	errs = append(errs, meetErrs...)
	needsAddress := len(meetings) > 0 && meetings[0].Method == MethodAddress
	travelBuf, msg := parseDurationMinutes(raw.TravelBuffer, false)
	if msg != "" {
		errs = append(errs, FieldError{File: rel, Key: "travel_buffer", Msg: msg})
	} else if travelBuf > 0 && !needsAddress {
		errs = append(errs, FieldError{File: rel, Key: "travel_buffer", Msg: "only applies with needs_address = true"})
	}
	if raw.DailyCap < 0 {
		errs = append(errs, FieldError{File: rel, Key: "daily_cap", Msg: "must be 0 or greater"})
	}

	tz := raw.TimeZone
	loc := defaultLoc
	if tz == "" {
		tz = defaultTZ
	} else {
		loc, msg = parseLocation(tz)
		if msg != "" {
			errs = append(errs, FieldError{File: rel, Key: "time_zone", Msg: msg})
		}
	}

	enabled := true
	if raw.Enabled != nil {
		enabled = *raw.Enabled
	}

	hours, hourErrs := parseHours(rel, raw.Hours)
	errs = append(errs, hourErrs...)

	var step time.Duration
	var windows []Window
	switch raw.Kind {
	case "exact":
		if raw.Step == "" {
			step = length
		} else {
			step, msg = parseDurationMinutes(raw.Step, true)
			if msg != "" {
				errs = append(errs, FieldError{File: rel, Key: "step", Msg: msg})
			}
		}
		if len(raw.Windows) > 0 {
			errs = append(errs, FieldError{File: rel, Key: "windows", Msg: "not allowed for exact event types"})
		}
	case "window":
		if raw.Step != "" {
			errs = append(errs, FieldError{File: rel, Key: "step", Msg: "not allowed for window event types"})
		}
		if len(raw.Windows) == 0 {
			errs = append(errs, FieldError{File: rel, Key: "windows", Msg: "must define at least one window"})
		} else {
			var winErrs []FieldError
			windows, winErrs = parseWindows(rel, raw.Windows)
			errs = append(errs, winErrs...)
		}
	}

	reminders, remErrs := parseReminders(rel, raw.Reminders)
	errs = append(errs, remErrs...)
	questions, qErrs := parseQuestions(rel, raw.Questions)
	errs = append(errs, qErrs...)
	var etCrews []string
	seenCrew := map[string]bool{}
	for _, s := range raw.Crews {
		s = strings.TrimSpace(s)
		switch {
		case !validSlug(s):
			errs = append(errs, FieldError{File: rel, Key: "crews", Msg: fmt.Sprintf("invalid crew slug %q", s)})
		case seenCrew[s]:
			errs = append(errs, FieldError{File: rel, Key: "crews", Msg: fmt.Sprintf("crew %q is listed twice", s)})
		default:
			seenCrew[s] = true
			etCrews = append(etCrews, s)
		}
	}

	if len(errs) > 0 {
		return nil, errs
	}
	return &EventType{
		Slug:          slug,
		Name:          name,
		Description:   description,
		Kind:          raw.Kind,
		Length:        length,
		Step:          step,
		BufferBefore:  bufBefore,
		BufferAfter:   bufAfter,
		MinimumNotice: minNotice,
		HowFarAhead:   horizonDays,
		CancelCutoff:  cancelCutoff,
		DailyCap:      raw.DailyCap,
		TimeZone:      tz,
		Location:      loc,
		Enabled:       enabled,
		Archived:      raw.Archived,
		Hours:         hours,
		Windows:       windows,
		NeedsAddress:  needsAddress,
		Meetings:      meetings,
		TravelBuffer:  travelBuf,
		Reminders:     reminders,
		Questions:     questions,
		Crews:         etCrews,
	}, nil
}
