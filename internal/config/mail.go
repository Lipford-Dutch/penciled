package config

import (
	"net"
	"net/mail"
	"path/filepath"
	"strings"
	"unicode"
)

// Mail holds the optional [mail] table from config.toml.
// When Config.Mail is nil, mail sending is disabled.
type Mail struct {
	Host         string
	Port         int
	Security     string // "starttls" (default), "tls", or "none" (loopback only)
	Username     string
	PasswordFile string
	PasswordEnv  string
	From         mail.Address
	OwnerTo      mail.Address
}

// HasAuth reports whether SMTP authentication is configured.
func (m *Mail) HasAuth() bool { return m.Username != "" }

// Password resolves the SMTP password from password_file or password_env.
// Returns "", nil when authentication is not configured (username is empty).
func (m *Mail) Password(dataDir string) (string, error) {
	if !m.HasAuth() {
		return "", nil
	}
	return Secret(dataDir, "password", m.PasswordFile, m.PasswordEnv)
}

type rawMail struct {
	Host         string `toml:"host"`
	Port         int    `toml:"port"`
	Security     string `toml:"security"`
	Username     string `toml:"username"`
	PasswordFile string `toml:"password_file"`
	PasswordEnv  string `toml:"password_env"`
	From         string `toml:"from"`
	OwnerTo      string `toml:"owner_to"`
}

// parseMail validates the [mail] table. Returns nil, nil when raw is nil.
func parseMail(rel string, raw *rawMail) (*Mail, []FieldError) {
	if raw == nil {
		return nil, nil
	}
	var errs []FieldError
	addErr := func(key, msg string) {
		errs = append(errs, FieldError{File: rel, Key: "mail." + key, Msg: msg})
	}

	host := strings.TrimSpace(raw.Host)
	if host == "" {
		addErr("host", "must not be empty")
	} else if strings.IndexFunc(host, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		addErr("host", "must not contain spaces or control characters")
	}

	if raw.Port < 1 || raw.Port > 65535 {
		addErr("port", "must be between 1 and 65535")
	}

	sec := strings.TrimSpace(raw.Security)
	if sec == "" {
		sec = "starttls"
	}
	switch sec {
	case "starttls", "tls":
	case "none":
		if host != "" && !IsLoopbackHost(host) {
			addErr("security", `"none" is only allowed for a loopback host (localhost, 127.0.0.1, ::1)`)
		}
	default:
		addErr("security", `must be "starttls", "tls", or "none"`)
	}

	user := strings.TrimSpace(raw.Username)
	if hasControl(user) {
		addErr("username", "must be a single line of text")
	}

	pFile := strings.TrimSpace(raw.PasswordFile)
	pEnv := strings.TrimSpace(raw.PasswordEnv)
	switch {
	case pFile != "" && pEnv != "":
		addErr("password_file", "set only one of password_file and password_env")
	case user != "" && pFile == "" && pEnv == "":
		addErr("password_file", "one of password_file or password_env must be set when username is set")
	case user == "" && (pFile != "" || pEnv != ""):
		addErr("username", "must be set when password_file or password_env is set")
	case pFile != "" && filepath.IsAbs(pFile):
		addErr("password_file", `must be relative to the data folder, like "secrets/smtp_password"`)
	}

	fromAddr, msg := parseMailAddress(raw.From)
	if msg != "" {
		addErr("from", msg)
	}

	var ownerAddr mail.Address
	if strings.TrimSpace(raw.OwnerTo) == "" {
		ownerAddr = fromAddr
	} else {
		ownerAddr, msg = parseMailAddress(raw.OwnerTo)
		if msg != "" {
			addErr("owner_to", msg)
		}
	}

	if len(errs) > 0 {
		return nil, errs
	}
	return &Mail{
		Host:         host,
		Port:         raw.Port,
		Security:     sec,
		Username:     user,
		PasswordFile: pFile,
		PasswordEnv:  pEnv,
		From:         fromAddr,
		OwnerTo:      ownerAddr,
	}, nil
}

// IsLoopbackHost reports whether host is localhost or a loopback IP address.
func IsLoopbackHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "localhost" {
		return true
	}
	// Strip IPv6 brackets if present.
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func parseMailAddress(raw string) (mail.Address, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return mail.Address{}, "must not be empty"
	}
	if hasControl(s) {
		return mail.Address{}, "must be a single line of text"
	}
	a, err := mail.ParseAddress(s)
	if err != nil {
		return mail.Address{}, `must be a valid email address, like "Shop <bookings@example.com>"`
	}
	if hasControl(a.Name) || hasControl(a.Address) {
		return mail.Address{}, "must not contain control characters"
	}
	return *a, ""
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

func hasNonNewlineControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r'
	}) >= 0
}
