package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	// ErrStale is returned by SaveConfig and SaveEventType when the file on
	// disk has changed since the caller loaded it.
	ErrStale = errors.New("file changed on disk since it was loaded")
	// ErrExists is returned by SaveEventType when creating a new event type
	// whose slug already has a file on disk.
	ErrExists = errors.New("event type already exists")
)

// FileHash returns the hex SHA-256 of path, or "" if the file does not exist.
func FileHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return hashBytes(data), nil
}

// ConfigHash returns the hash of <dir>/config.toml.
func ConfigHash(dir string) (string, error) {
	return FileHash(filepath.Join(dir, "config.toml"))
}

// EventTypeHash returns the hash of <dir>/types/<slug>.toml.
func EventTypeHash(dir, slug string) (string, error) {
	return FileHash(filepath.Join(dir, "types", slug+".toml"))
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ValidateConfig checks cfg (including cross-file checks against existing
// event types in dir) without writing any file.
func ValidateConfig(dir string, cfg *Config) error {
	if _, baseURL := cfg.Server.fileValues(); baseURL != "" {
		if msg := checkBaseURL(baseURL); msg != "" {
			return Errors{{File: "config.toml", Key: "server.base_url", Msg: msg}}
		}
	}
	content := FormatConfig(cfg)
	parsed, errs := parseConfigBytes(content, "config.toml")
	if len(errs) > 0 {
		return Errors(errs)
	}
	if crossErrs := validateExistingTypes(dir, parsed.Business.TimeZone, parsed.Business.Location, parsed.Crews); len(crossErrs) > 0 {
		return Errors(crossErrs)
	}
	return nil
}

// ValidateEventType checks et against cfg without writing any file.
func ValidateEventType(cfg *Config, et *EventType) error {
	rel := "types/" + et.Slug + ".toml"
	if !validSlug(et.Slug) {
		return Errors{{File: rel, Key: "slug", Msg: "must match [a-z0-9][a-z0-9-]*"}}
	}
	if isReservedSlug(et.Slug) {
		return Errors{{File: rel, Key: "slug", Msg: "is reserved"}}
	}
	loc := cfg.Business.Location
	if loc == nil {
		var msg string
		loc, msg = parseLocation(cfg.Business.TimeZone)
		if msg != "" {
			return Errors{{File: "config.toml", Key: "business.time_zone", Msg: msg}}
		}
	}
	content := FormatEventType(et, cfg.Business.TimeZone)
	parsedET, errs := parseEventTypeBytes(content, rel, et.Slug, cfg.Business.TimeZone, loc)
	if len(errs) > 0 {
		return Errors(errs)
	}
	if crewErrs := validateEventTypeCrews(rel, parsedET, cfg.Crews); len(crewErrs) > 0 {
		return Errors(crewErrs)
	}
	return nil
}

// SaveConfig validates cfg (including cross-file rules with existing event
// types) and atomically writes <dir>/config.toml. If expectedHash is non-empty
// and does not match the current file on disk, ErrStale is returned without
// modifying the file. Returns the new file hash.
func SaveConfig(dir string, cfg *Config, expectedHash string) (string, error) {
	// One save at a time: the hash check and the write must not interleave
	// with another save's, or two forms opened on the same file both succeed
	// and the second silently undoes the first.
	saveMu.Lock()
	defer saveMu.Unlock()
	path := filepath.Join(dir, "config.toml")
	curHash, err := FileHash(path)
	if err != nil {
		return "", err
	}
	if expectedHash != "" && curHash != expectedHash {
		return "", ErrStale
	}
	if _, baseURL := cfg.Server.fileValues(); baseURL != "" {
		if msg := checkBaseURL(baseURL); msg != "" {
			return "", Errors{{File: "config.toml", Key: "server.base_url", Msg: msg}}
		}
	}

	content := FormatConfig(cfg)
	parsed, errs := parseConfigBytes(content, "config.toml")
	if len(errs) > 0 {
		return "", Errors(errs)
	}
	// Cross-file check: every existing event type must still validate with the
	// new business default time zone and crew list.
	if crossErrs := validateExistingTypes(dir, parsed.Business.TimeZone, parsed.Business.Location, parsed.Crews); len(crossErrs) > 0 {
		return "", Errors(crossErrs)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := atomicWriteFile(path, content, 0o600); err != nil {
		return "", err
	}
	return hashBytes(content), nil
}

func validateExistingTypes(dir, defaultTZ string, defaultLoc *time.Location, crews []Crew) []FieldError {
	typesDir := filepath.Join(dir, "types")
	entries, err := os.ReadDir(typesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return []FieldError{{File: "types", Key: "dir", Msg: err.Error()}}
	}
	var all []FieldError
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".toml") {
			continue
		}
		slug := strings.TrimSuffix(entry.Name(), ".toml")
		rel := "types/" + entry.Name()
		et, errs := loadEventTypeFile(filepath.Join(typesDir, entry.Name()), rel, slug, defaultTZ, defaultLoc)
		all = append(all, errs...)
		if et != nil {
			all = append(all, validateEventTypeCrews(rel, et, crews)...)
		}
	}
	return all
}

// SaveEventType validates et against config.toml and atomically writes
// <dir>/types/<slug>.toml. When expectedHash is empty, it creates a new file
// and returns ErrExists if one is already present. When expectedHash is set,
// it updates the existing file and returns ErrStale if the file changed.
// Returns the new file hash.
func SaveEventType(dir string, et *EventType, expectedHash string) (string, error) {
	saveMu.Lock()
	defer saveMu.Unlock()
	rel := "types/" + et.Slug + ".toml"
	if !validSlug(et.Slug) {
		return "", Errors{{File: rel, Key: "slug", Msg: "must match [a-z0-9][a-z0-9-]*"}}
	}
	if isReservedSlug(et.Slug) {
		return "", Errors{{File: rel, Key: "slug", Msg: "is reserved"}}
	}

	cfg, err := LoadConfig(dir)
	if err != nil {
		return "", err
	}

	typesDir := filepath.Join(dir, "types")
	path := filepath.Join(typesDir, et.Slug+".toml")
	curHash, err := FileHash(path)
	if err != nil {
		return "", err
	}
	if expectedHash == "" {
		if curHash != "" {
			return "", ErrExists
		}
	} else if curHash != expectedHash {
		return "", ErrStale
	}

	content := FormatEventType(et, cfg.Business.TimeZone)
	parsedET, errs := parseEventTypeBytes(content, rel, et.Slug, cfg.Business.TimeZone, cfg.Business.Location)
	if len(errs) > 0 {
		return "", Errors(errs)
	}
	if crewErrs := validateEventTypeCrews(rel, parsedET, cfg.Crews); len(crewErrs) > 0 {
		return "", Errors(crewErrs)
	}

	if err := os.MkdirAll(typesDir, 0o755); err != nil {
		return "", err
	}
	if err := atomicWriteFile(path, content, 0o600); err != nil {
		return "", err
	}
	return hashBytes(content), nil
}

// WriteSecret atomically stores value in <dir>/secrets/<name> with mode 0600
// (and directory mode 0700) and returns the relative path "secrets/<name>".
func WriteSecret(dir, name, value string) (string, error) {
	if !validSecretName(name) {
		return "", fmt.Errorf("invalid secret name %q", name)
	}
	secDir := filepath.Join(dir, "secrets")
	if err := os.MkdirAll(secDir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(secDir, 0o700); err != nil {
		return "", err
	}
	rel := filepath.Join("secrets", name)
	data := []byte(strings.TrimRight(value, "\r\n") + "\n")
	if err := atomicWriteFile(filepath.Join(dir, rel), data, 0o600); err != nil {
		return "", err
	}
	return "secrets/" + name, nil
}

func validSecretName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if i == 0 && (c == '-' || c == '_') {
			return false
		}
		if !ok {
			return false
		}
	}
	return true
}

// atomicWriteFile writes data to a temp file in the same directory, fsyncs it,
// sets perm, closes it, and renames it into place.
func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".penciled-tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// Slugify derives a URL-safe slug from a display name.
func Slugify(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// saveMu serialises SaveConfig and SaveEventType within this process.
var saveMu sync.Mutex

// maxSlugLen keeps a derived slug well inside a file name and a URL.
const maxSlugLen = 64

// UniqueSlug derives an unused, non-reserved slug from name inside dir. The
// slug is at most maxSlugLen bytes before any "-N" suffix. It always
// returns: if a candidate cannot be checked (the types folder is unreadable,
// say) it is returned as it is, and saving the file reports what is wrong.
func UniqueSlug(dir, name string) string {
	base := Slugify(name)
	if len(base) > maxSlugLen {
		base = strings.Trim(base[:maxSlugLen], "-")
	}
	if base == "" {
		base = "service"
	}
	if isReservedSlug(base) {
		base += "-type"
	}
	candidate := base
	for n := 2; n < 10000; n++ {
		if _, err := os.Stat(filepath.Join(dir, "types", candidate+".toml")); err != nil {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d", base, n)
	}
	return candidate
}

// ParseTimeOfDay parses "HH:MM" (allowing "24:00" when allow24 is true).
func ParseTimeOfDay(s string, allow24 bool) (TimeOfDay, string) {
	return parseTimeOfDay(s, allow24)
}

// FormatTimeOfDay formats a TimeOfDay as "HH:MM".
func FormatTimeOfDay(t TimeOfDay) string {
	return formatTimeOfDay(t)
}

// FormatDuration formats a whole-minute duration for TOML/UI display.
func FormatDuration(d time.Duration) string {
	return formatDuration(d)
}

// ParseDurationMinutes parses a whole-minute Go duration string.
func ParseDurationMinutes(s string, requiredPositive bool) (time.Duration, string) {
	return parseDurationMinutes(s, requiredPositive)
}

// ValidSlug reports whether s is a valid slug ([a-z0-9][a-z0-9-]*).
func ValidSlug(s string) bool { return validSlug(s) }

// IsReservedSlug reports whether s is reserved by penciled's HTTP routes.
func IsReservedSlug(s string) bool { return isReservedSlug(s) }

// DeleteEventType removes <dir>/types/<slug>.toml. Returns ErrNotFound when
// the slug is invalid or the file does not exist.
func DeleteEventType(dir, slug string) error {
	if !validSlug(slug) || isReservedSlug(slug) {
		return fmt.Errorf("%w: %s", ErrNotFound, slug)
	}
	saveMu.Lock()
	defer saveMu.Unlock()
	path := filepath.Join(dir, "types", slug+".toml")
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrNotFound, slug)
		}
		return err
	}
	return nil
}
