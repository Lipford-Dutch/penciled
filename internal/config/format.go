package config

import (
	"fmt"
	"net"
	"net/mail"
	"strings"
	"time"
)

// FormatConfig renders cfg in the canonical config.toml layout.
func FormatConfig(cfg *Config) []byte {
	var b strings.Builder
	b.WriteString("# Managed by penciled. Edits made by hand are kept; comments in this file are not.\n\n")
	b.WriteString("[business]\n")
	fmt.Fprintf(&b, "name = %s\n", tomlString(cfg.Business.Name))
	if cfg.Business.Phone != "" {
		fmt.Fprintf(&b, "phone = %s\n", tomlString(cfg.Business.Phone))
	}
	if cfg.Business.Email != "" {
		fmt.Fprintf(&b, "email = %s\n", tomlString(cfg.Business.Email))
	}
	fmt.Fprintf(&b, "time_zone = %s\n", tomlString(cfg.Business.TimeZone))
	if cfg.Business.TimeFormat != "" && cfg.Business.TimeFormat != TimeFormat12h {
		fmt.Fprintf(&b, "time_format = %s\n", tomlString(cfg.Business.TimeFormat))
	}
	if cfg.Business.Office != "" {
		fmt.Fprintf(&b, "office_address = %s\n", tomlString(cfg.Business.Office))
	}
	if cfg.Business.Mode != "" && cfg.Business.Mode != ModeBoth {
		fmt.Fprintf(&b, "mode = %s\n", tomlString(cfg.Business.Mode))
	}
	if cfg.Business.Holidays != "" {
		fmt.Fprintf(&b, "holidays = %s\n", tomlString(cfg.Business.Holidays))
	}

	for _, o := range cfg.Overrides {
		fmt.Fprintf(&b, "\n[[override]]\ndate = %s\n", tomlString(o.Date))
		if o.Label != "" {
			fmt.Fprintf(&b, "label = %s\n", tomlString(o.Label))
		}
		if o.Closed {
			b.WriteString("closed = true\n")
		}
		if len(o.Hours) > 0 {
			fmt.Fprintf(&b, "hours = %s\n", tomlStringSlice(o.Hours))
		}
	}
	writeServerTOML(&b, cfg.Server)
	writeCalendarTOML(&b, cfg.Calendar)
	writeCrewsTOML(&b, cfg.Crews)
	writeMailTOML(&b, cfg.Mail)
	writeServiceAreaTOML(&b, cfg.Service)
	writeBrandTOML(&b, cfg.Brand)
	writeEmbedTOML(&b, cfg.Embed)
	return []byte(b.String())
}

func defaultBaseURLFor(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func writeServerTOML(b *strings.Builder, s Server) {
	addr, baseURL := s.fileValues()
	if addr == "" {
		addr = DefaultAddr
	}
	hasAddr := addr != DefaultAddr
	hasBase := baseURL != "" && baseURL != defaultBaseURLFor(addr)
	hasProxies := len(s.TrustedProxies) > 0
	hasMaxIP := s.hasMaxBookingsPerIP || (s.MaxBookingsPerIP != 0 && s.MaxBookingsPerIP != DefaultMaxBookingsPerIP)
	hasMaxEmail := s.hasMaxUpcomingPerEmail || (s.MaxUpcomingPerEmail != 0 && s.MaxUpcomingPerEmail != DefaultMaxUpcomingPerEmail)
	hasMaxResched := s.hasMaxReschedulesPerBook || (s.MaxReschedulesPerBooking != 0 && s.MaxReschedulesPerBooking != DefaultMaxReschedulesPerBooking)
	var writeDiscovery *bool
	if s.envAgentDiscovery {
		writeDiscovery = s.fileAgentDiscovery
	} else if s.hasAgentDiscovery {
		v := s.AgentDiscovery
		writeDiscovery = &v
	}
	if !hasAddr && !hasBase && !hasProxies && !hasMaxIP && !hasMaxEmail && !hasMaxResched && writeDiscovery == nil {
		return
	}
	b.WriteString("\n[server]\n")
	if hasAddr {
		fmt.Fprintf(b, "addr = %s\n", tomlString(addr))
	}
	if hasBase {
		fmt.Fprintf(b, "base_url = %s\n", tomlString(baseURL))
	}
	if hasProxies {
		fmt.Fprintf(b, "trusted_proxies = %s\n", tomlStringSlice(s.TrustedProxies))
	}
	if hasMaxIP {
		fmt.Fprintf(b, "max_bookings_per_ip = %d\n", s.MaxBookingsPerIP)
	}
	if hasMaxEmail {
		fmt.Fprintf(b, "max_upcoming_per_email = %d\n", s.MaxUpcomingPerEmail)
	}
	if hasMaxResched {
		fmt.Fprintf(b, "max_reschedules_per_booking = %d\n", s.MaxReschedulesPerBooking)
	}
	if writeDiscovery != nil {
		fmt.Fprintf(b, "agent_discovery = %t\n", *writeDiscovery)
	}
}

func writeCalendarTOML(b *strings.Builder, c Calendar) {
	hasRefresh := c.Refresh != 0 && c.Refresh != DefaultRefresh
	if !hasRefresh && len(c.ICS) == 0 && len(c.CalDAV) == 0 && c.Google == nil {
		return
	}
	if hasRefresh {
		b.WriteString("\n[calendar]\n")
		fmt.Fprintf(b, "refresh = %s\n", tomlString(formatDuration(c.Refresh)))
	}
	for _, f := range c.ICS {
		b.WriteString("\n[[calendar.ics]]\n")
		fmt.Fprintf(b, "name = %s\n", tomlString(f.Name))
		fmt.Fprintf(b, "url = %s\n", tomlString(f.URL))
	}
	for _, d := range c.CalDAV {
		b.WriteString("\n[[calendar.caldav]]\n")
		fmt.Fprintf(b, "name = %s\n", tomlString(d.Name))
		fmt.Fprintf(b, "url = %s\n", tomlString(d.URL))
		fmt.Fprintf(b, "username = %s\n", tomlString(d.Username))
		if d.PasswordFile != "" {
			fmt.Fprintf(b, "password_file = %s\n", tomlString(d.PasswordFile))
		}
		if d.PasswordEnv != "" {
			fmt.Fprintf(b, "password_env = %s\n", tomlString(d.PasswordEnv))
		}
		fmt.Fprintf(b, "busy = %t\n", d.Busy)
		fmt.Fprintf(b, "write = %t\n", d.Write)
	}
	if g := c.Google; g != nil {
		b.WriteString("\n[calendar.google]\n")
		fmt.Fprintf(b, "client_id = %s\n", tomlString(g.ClientID))
		if g.ClientSecretFile != "" {
			fmt.Fprintf(b, "client_secret_file = %s\n", tomlString(g.ClientSecretFile))
		}
		if g.ClientSecretEnv != "" {
			fmt.Fprintf(b, "client_secret_env = %s\n", tomlString(g.ClientSecretEnv))
		}
		fmt.Fprintf(b, "busy = %s\n", tomlStringSlice(g.Busy))
		fmt.Fprintf(b, "write = %s\n", tomlString(g.Write))
	}
}

func writeMailTOML(b *strings.Builder, m *Mail) {
	if m == nil {
		return
	}
	b.WriteString("\n[mail]\n")
	fmt.Fprintf(b, "host = %s\n", tomlString(m.Host))
	fmt.Fprintf(b, "port = %d\n", m.Port)
	if m.Security != "" {
		fmt.Fprintf(b, "security = %s\n", tomlString(m.Security))
	}
	if m.Username != "" {
		fmt.Fprintf(b, "username = %s\n", tomlString(m.Username))
	}
	if m.PasswordFile != "" {
		fmt.Fprintf(b, "password_file = %s\n", tomlString(m.PasswordFile))
	}
	if m.PasswordEnv != "" {
		fmt.Fprintf(b, "password_env = %s\n", tomlString(m.PasswordEnv))
	}
	fmt.Fprintf(b, "from = %s\n", tomlString(formatMailAddress(m.From)))
	if m.OwnerTo.Address != "" && (m.OwnerTo.Address != m.From.Address || m.OwnerTo.Name != m.From.Name) {
		fmt.Fprintf(b, "owner_to = %s\n", tomlString(formatMailAddress(m.OwnerTo)))
	}
}

func writeServiceAreaTOML(b *strings.Builder, a ServiceArea) {
	hasOutside := a.OutsideMessage != "" && a.OutsideMessage != DefaultOutsideMessage
	if len(a.PostalCodes) == 0 && !hasOutside && len(a.Zones) == 0 && len(a.Travel) == 0 {
		return
	}
	b.WriteString("\n[service_area]\n")
	if len(a.PostalCodes) > 0 {
		fmt.Fprintf(b, "postal_codes = %s\n", tomlStringSlice(a.PostalCodes))
	}
	if hasOutside {
		fmt.Fprintf(b, "outside_message = %s\n", tomlString(a.OutsideMessage))
	}
	for _, z := range a.Zones {
		b.WriteString("\n[[service_area.zones]]\n")
		fmt.Fprintf(b, "name = %s\n", tomlString(z.Name))
		fmt.Fprintf(b, "postal_codes = %s\n", tomlStringSlice(z.PostalCodes))
	}
	for _, tr := range a.Travel {
		b.WriteString("\n[[service_area.travel]]\n")
		fmt.Fprintf(b, "from = %s\n", tomlString(tr.From))
		fmt.Fprintf(b, "to = %s\n", tomlString(tr.To))
		fmt.Fprintf(b, "minutes = %d\n", tr.Minutes)
	}
}

// FormatEventType renders et in the canonical types/<slug>.toml layout.
// defaultTZ is the business time zone; time_zone is omitted when equal to it.
func FormatEventType(et *EventType, defaultTZ string) []byte {
	var b strings.Builder
	b.WriteString("# Managed by penciled. Edits made by hand are kept; comments in this file are not.\n\n")
	fmt.Fprintf(&b, "name = %s\n", tomlString(et.Name))
	if et.Description != "" {
		fmt.Fprintf(&b, "description = %s\n", tomlString(et.Description))
	}
	fmt.Fprintf(&b, "kind = %s\n", tomlString(et.Kind))
	fmt.Fprintf(&b, "length = %s\n", tomlString(formatDuration(et.Length)))
	if et.Step != 0 && (et.Kind != "exact" || et.Step != et.Length) {
		fmt.Fprintf(&b, "step = %s\n", tomlString(formatDuration(et.Step)))
	}
	fmt.Fprintf(&b, "buffer_before = %s\n", tomlString(formatDuration(et.BufferBefore)))
	fmt.Fprintf(&b, "buffer_after = %s\n", tomlString(formatDuration(et.BufferAfter)))
	fmt.Fprintf(&b, "minimum_notice = %s\n", tomlString(formatDuration(et.MinimumNotice)))
	fmt.Fprintf(&b, "how_far_ahead = %s\n", tomlString(fmt.Sprintf("%dd", et.HowFarAhead)))
	if et.CancelCutoff != 0 {
		fmt.Fprintf(&b, "cancel_cutoff = %s\n", tomlString(formatDuration(et.CancelCutoff)))
	}
	if et.DailyCap != 0 {
		fmt.Fprintf(&b, "daily_cap = %d\n", et.DailyCap)
	}
	if et.TimeZone != "" && et.TimeZone != defaultTZ {
		fmt.Fprintf(&b, "time_zone = %s\n", tomlString(et.TimeZone))
	}
	if !et.Enabled {
		b.WriteString("enabled = false\n")
	}
	if et.Archived {
		b.WriteString("archived = true\n")
	}
	if et.NeedsAddress {
		b.WriteString("needs_address = true\n")
	}
	if et.TravelBuffer != 0 {
		fmt.Fprintf(&b, "travel_buffer = %s\n", tomlString(formatDuration(et.TravelBuffer)))
	}
	if len(et.Reminders) > 0 {
		fmt.Fprintf(&b, "reminders = %s\n", tomlStringSlice(FormatReminders(et.Reminders)))
	}
	if len(et.Crews) > 0 {
		fmt.Fprintf(&b, "crews = %s\n", tomlStringSlice(et.Crews))
	}

	for _, w := range et.Windows {
		b.WriteString("\n[[windows]]\n")
		fmt.Fprintf(&b, "start = %s\n", tomlString(formatTimeOfDay(w.Start)))
		fmt.Fprintf(&b, "end = %s\n", tomlString(formatTimeOfDay(w.End)))
		fmt.Fprintf(&b, "capacity = %d\n", w.Capacity)
		if len(w.Days) > 0 {
			ds := make([]string, len(w.Days))
			for i, wd := range w.Days {
				ds[i] = weekdayKey(wd)
			}
			fmt.Fprintf(&b, "days = %s\n", tomlStringSlice(ds))
		}
	}

	writeMeetingsTOML(&b, et)

	for _, q := range et.Questions {
		b.WriteString("\n[[question]]\n")
		fmt.Fprintf(&b, "id = %s\n", tomlString(q.ID))
		fmt.Fprintf(&b, "label = %s\n", tomlString(q.Label))
		fmt.Fprintf(&b, "kind = %s\n", tomlString(q.Kind))
		if q.Required {
			b.WriteString("required = true\n")
		}
		if len(q.Options) > 0 {
			fmt.Fprintf(&b, "options = %s\n", tomlStringSlice(q.Options))
		}
	}

	b.WriteString("\n[hours]\n")
	for _, wd := range weekdayOrder {
		ranges := et.Hours[wd]
		if len(ranges) == 0 {
			continue
		}
		vals := make([]string, len(ranges))
		for i, r := range ranges {
			vals[i] = formatTimeOfDay(r.Start) + "-" + formatTimeOfDay(r.End)
		}
		fmt.Fprintf(&b, "%s = %s\n", weekdayKey(wd), tomlStringSlice(vals))
	}
	return []byte(b.String())
}

var weekdayOrder = []time.Weekday{
	time.Monday, time.Tuesday, time.Wednesday, time.Thursday,
	time.Friday, time.Saturday, time.Sunday,
}

func weekdayKey(wd time.Weekday) string {
	switch wd {
	case time.Monday:
		return "mon"
	case time.Tuesday:
		return "tue"
	case time.Wednesday:
		return "wed"
	case time.Thursday:
		return "thu"
	case time.Friday:
		return "fri"
	case time.Saturday:
		return "sat"
	case time.Sunday:
		return "sun"
	default:
		return ""
	}
}

func formatTimeOfDay(t TimeOfDay) string {
	return fmt.Sprintf("%02d:%02d", int(t)/60, int(t)%60)
}

func formatDuration(d time.Duration) string {
	if d == 0 {
		return "0m"
	}
	if d < 0 || d%time.Minute != 0 {
		return d.String()
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	return fmt.Sprintf("%dm", d/time.Minute)
}

func formatMailAddress(a mail.Address) string {
	if a.Address == "" {
		return ""
	}
	if a.Name == "" {
		return a.Address
	}
	return a.String()
}

// tomlString formats s as a TOML basic string using only escapes TOML accepts.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func tomlStringSlice(xs []string) string {
	if len(xs) == 0 {
		return "[]"
	}
	parts := make([]string, len(xs))
	for i, s := range xs {
		parts[i] = tomlString(s)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func writeBrandTOML(b *strings.Builder, br Brand) {
	if br.Accent == "" && br.Logo == "" && br.EmailFooter == "" {
		return
	}
	b.WriteString("\n[brand]\n")
	if br.Accent != "" {
		fmt.Fprintf(b, "accent = %s\n", tomlString(br.Accent))
	}
	if br.Logo != "" {
		fmt.Fprintf(b, "logo = %s\n", tomlString(br.Logo))
	}
	if br.EmailFooter != "" {
		fmt.Fprintf(b, "email_footer = %s\n", tomlString(br.EmailFooter))
	}
}

func writeEmbedTOML(b *strings.Builder, e Embed) {
	if len(e.AllowedOrigins) == 0 {
		return
	}
	b.WriteString("\n[embed]\n")
	fmt.Fprintf(b, "allowed_origins = %s\n", tomlStringSlice(e.AllowedOrigins))
}
