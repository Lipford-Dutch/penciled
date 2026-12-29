package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// DefaultDataDir is used when neither --data nor PENCILED_DATA is set.
const DefaultDataDir = "./data"

// DataDir resolves the data folder with precedence: flag > env > default.
func DataDir(flagVal string) string {
	if flagVal != "" {
		return flagVal
	}
	if env := os.Getenv("PENCILED_DATA"); env != "" {
		return env
	}
	return DefaultDataDir
}

// Config holds the parsed business configuration from config.toml.
type Config struct {
	Overrides []DateOverride
	Crews     []Crew
	Business  Business
	Server    Server
	Calendar  Calendar
	Mail      *Mail // nil when [mail] is not configured
	Service   ServiceArea
	Brand     Brand
	Embed     Embed
}

// Server holds the [server] table from config.toml. Both fields always hold
// a value after Load: the environment's (PENCILED_ADDR, PENCILED_BASE_URL),
// the file's or the default, in that order.
type Server struct {
	Addr                     string   // listen address, host:port
	BaseURL                  string   // absolute http(s) URL without a trailing slash
	TrustedProxies           []string // optional CIDRs/IPs trusted to send X-Forwarded-For
	MaxBookingsPerIP         int      // public bookings per IP per hour (default 5; 0 disables)
	MaxUpcomingPerEmail      int      // upcoming confirmed bookings per email (default 3; 0 disables)
	MaxReschedulesPerBooking int      // visitor reschedules per booking (default 5; 0 disables)
	AgentDiscovery           bool     // serve public zero-PII /llms.txt and /.well-known/penciled.json (default true)

	// What the file and the environment said, so that saving the config
	// writes back the file's values and never the environment's.
	fileAddr, fileBaseURL    string
	envAddr, envBaseURL      string
	derivedBase              string // BaseURL when it was derived from Addr
	fileAgentDiscovery       *bool
	envAgentDiscovery        bool
	hasAgentDiscovery        bool
	hasMaxBookingsPerIP      bool
	hasMaxUpcomingPerEmail   bool
	hasMaxReschedulesPerBook bool
}

// Clock format values for [business] time_format.
const (
	TimeFormat24h = "24h"
	TimeFormat12h = "12h"
)

// National holiday presets for [business] holidays.
const (
	HolidaysUS = "us"
)

// Business modes for [business] mode: how the owner meets customers.
// The mode only changes what the owner UI shows; config and the API work the same in every mode.
const (
	ModeMeetings = "meetings" // video, phone or the owner's office
	ModeVisits   = "visits"   // at the customer's address
	ModeBoth     = "both"     // the default when the key is missing
)

// Business holds the [business] table from config.toml.
type Business struct {
	Name       string
	Phone      string // optional; shown when a visitor needs another way to reach the owner
	Email      string // optional; likewise
	TimeZone   string
	TimeFormat string // "12h" (default) or "24h"
	Holidays   string // "" (none) or "us"
	Mode       string // "meetings", "visits" or "both" (default)
	Office     string // optional office address, one line; the "At our office" method's default
	Location   *time.Location
}

// ShowsVisits reports whether the owner UI shows on-site features
// (service area, travel, crews, visit types, On the way and Done).
func (b Business) ShowsVisits() bool { return b.Mode != ModeMeetings }

// FormatClock formats t's wall-clock time according to timeFormat ("12h" or "24h").
// Unknown or empty values default to the 12-hour clock ("8:00 AM", "1:30 PM").
func FormatClock(t time.Time, timeFormat string) string {
	if timeFormat == TimeFormat24h {
		return fmt.Sprintf("%d:%02d", t.Hour(), t.Minute())
	}
	return t.Format("3:04 PM")
}

// TimeOfDay is a local wall-clock time as minutes since midnight (0..1440).
// 1440 represents 24:00 (end of day).
type TimeOfDay int

// TimeRange is a local half-open wall-clock range [Start, End).
type TimeRange struct {
	Start TimeOfDay
	End   TimeOfDay
}

// Window is one arrival window rule on a window-kind event type.
type Window struct {
	Start    TimeOfDay
	End      TimeOfDay
	Capacity int
	Days     []time.Weekday // nil or empty means every day that has hours
}

// EventType holds a validated event type loaded from types/<slug>.toml.
type EventType struct {
	Slug          string
	Name          string
	Description   string // optional sentence or two shown to visitors
	Kind          string // "exact" or "window"
	Length        time.Duration
	Step          time.Duration // exact only; defaults to Length
	BufferBefore  time.Duration
	BufferAfter   time.Duration
	MinimumNotice time.Duration
	HowFarAhead   int           // whole days
	CancelCutoff  time.Duration // visitors cannot cancel or reschedule this close to the start; 0 = until it ends
	DailyCap      int           // 0 = no cap
	TimeZone      string
	Location      *time.Location
	Enabled       bool
	Archived      bool
	Hours         [7][]TimeRange // indexed by time.Weekday (Sunday=0..Saturday=6)
	Windows       []Window
	NeedsAddress  bool            // a visit to the customer's address: Meetings is exactly [address]
	Meetings      []Meeting       // allowed meeting methods in display order; empty for an older meeting type
	TravelBuffer  time.Duration   // travel kept around a visit when the zone table has no answer
	Reminders     []time.Duration // reminder email lead times before the start, longest first; at most MaxReminders
	Questions     []Question      // custom intake questions, in form order; at most MaxQuestions
	Crews         []string        // optional crew slugs eligible for this type; empty means all active crews
}

// FieldError records one validation or parse fault with its file and key.
type FieldError struct {
	File string
	Key  string
	Msg  string
}

func (e FieldError) Error() string {
	return fmt.Sprintf("%s: %s: %s", e.File, e.Key, e.Msg)
}

// Errors is a non-empty list of FieldErrors collected during Load/Check.
type Errors []FieldError

func (e Errors) Error() string {
	var b strings.Builder
	for i, fe := range e {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(fe.Error())
	}
	return b.String()
}

// ErrNotFound is returned by LoadType when the requested slug does not exist.
var ErrNotFound = errors.New("event type not found")

// Load reads and validates config.toml and every types/*.toml under dir.
// It returns all validation faults together as an Errors value.
func Load(dir string) (*Config, []*EventType, error) {
	cfg, cfgErrs := loadConfigFile(filepath.Join(dir, "config.toml"), "config.toml")
	var allErrs Errors
	allErrs = append(allErrs, cfgErrs...)

	var defaultTZ string
	var defaultLoc *time.Location
	var crews []Crew
	if cfg != nil {
		defaultTZ = cfg.Business.TimeZone
		defaultLoc = cfg.Business.Location
		crews = cfg.Crews
	}

	typesDir := filepath.Join(dir, "types")
	entries, err := os.ReadDir(typesDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			allErrs = append(allErrs, FieldError{File: "types", Key: "dir", Msg: err.Error()})
		}
		if len(allErrs) > 0 {
			return nil, nil, allErrs
		}
		return cfg, []*EventType{}, nil
	}

	var names []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".toml") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	types := make([]*EventType, 0, len(names))
	for _, name := range names {
		slug := strings.TrimSuffix(name, ".toml")
		rel := "types/" + name
		et, errs := loadEventTypeFile(filepath.Join(typesDir, name), rel, slug, defaultTZ, defaultLoc)
		if len(errs) > 0 {
			allErrs = append(allErrs, errs...)
			continue
		}
		if crewErrs := validateEventTypeCrews(rel, et, crews); len(crewErrs) > 0 {
			allErrs = append(allErrs, crewErrs...)
			continue
		}
		types = append(types, et)
	}

	if len(allErrs) > 0 {
		return nil, nil, allErrs
	}
	return cfg, types, nil
}

// LoadType loads config.toml and a single event type by slug.
// Returns ErrNotFound if the slug is invalid or its file does not exist.
func LoadType(dir, slug string) (*Config, *EventType, error) {
	if !validSlug(slug) || isReservedSlug(slug) {
		return nil, nil, fmt.Errorf("%w: %s", ErrNotFound, slug)
	}
	cfg, cfgErrs := loadConfigFile(filepath.Join(dir, "config.toml"), "config.toml")
	if len(cfgErrs) > 0 {
		return nil, nil, Errors(cfgErrs)
	}
	rel := "types/" + slug + ".toml"
	path := filepath.Join(dir, "types", slug+".toml")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil, fmt.Errorf("%w: %s", ErrNotFound, slug)
	}
	et, errs := loadEventTypeFile(path, rel, slug, cfg.Business.TimeZone, cfg.Business.Location)
	if len(errs) > 0 {
		return nil, nil, Errors(errs)
	}
	if crewErrs := validateEventTypeCrews(rel, et, cfg.Crews); len(crewErrs) > 0 {
		return nil, nil, Errors(crewErrs)
	}
	return cfg, et, nil
}

// LoadCancelCutoff reads only cancel_cutoff from an event type's file, so an
// error elsewhere in it, or in config.toml, does not hide the cutoff. It
// returns ErrNotFound as LoadType does.
func LoadCancelCutoff(dir, slug string) (time.Duration, error) {
	if !validSlug(slug) || isReservedSlug(slug) {
		return 0, fmt.Errorf("%w: %s", ErrNotFound, slug)
	}
	data, err := os.ReadFile(filepath.Join(dir, "types", slug+".toml"))
	if errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("%w: %s", ErrNotFound, slug)
	}
	if err != nil {
		return 0, err
	}
	rel := "types/" + slug + ".toml"
	var raw struct {
		CancelCutoff string `toml:"cancel_cutoff"`
	}
	if _, err := toml.Decode(string(data), &raw); err != nil {
		return 0, Errors{{File: rel, Key: "toml", Msg: err.Error()}}
	}
	d, msg := parseCancelCutoff(raw.CancelCutoff)
	if msg != "" {
		return 0, Errors{{File: rel, Key: "cancel_cutoff", Msg: msg}}
	}
	return d, nil
}

// LoadConfig reads and validates config.toml alone, without the event types.
func LoadConfig(dir string) (*Config, error) {
	cfg, errs := loadConfigFile(filepath.Join(dir, "config.toml"), "config.toml")
	if len(errs) > 0 {
		return nil, Errors(errs)
	}
	return cfg, nil
}

// LoadValidTypes reads every types/*.toml under dir against cfg, returning
// whichever event types are valid alongside any per-file errors. One invalid
// event-type file does not prevent the valid ones from loading.
func LoadValidTypes(dir string, cfg *Config) ([]*EventType, []error) {
	typesDir := filepath.Join(dir, "types")
	entries, err := os.ReadDir(typesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []error{err}
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".toml") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	var types []*EventType
	var errs []error
	for _, name := range names {
		slug := strings.TrimSuffix(name, ".toml")
		rel := "types/" + name
		et, fErrs := loadEventTypeFile(filepath.Join(typesDir, name), rel, slug, cfg.Business.TimeZone, cfg.Business.Location)
		if len(fErrs) > 0 {
			errs = append(errs, Errors(fErrs))
			continue
		}
		if crewErrs := validateEventTypeCrews(rel, et, cfg.Crews); len(crewErrs) > 0 {
			errs = append(errs, Errors(crewErrs))
			continue
		}
		types = append(types, et)
	}
	return types, errs
}
