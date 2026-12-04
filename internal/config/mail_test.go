package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMailConfig(t *testing.T) {
	base := "[business]\nname = \"Shop\"\ntime_zone = \"UTC\"\n"

	// No [mail] table -> Mail is nil.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(dir)
	if err != nil {
		t.Fatalf("Load without mail: %v", err)
	}
	if cfg.Mail != nil {
		t.Fatalf("expected nil Mail, got %+v", cfg.Mail)
	}

	// Valid full config with defaults.
	valid := base + `
[mail]
host = "smtp.example.com"
port = 587
username = "shop@example.com"
password_env = "SMTP_PASS"
from = "Shop <bookings@example.com>"
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(valid), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err = Load(dir)
	if err != nil {
		t.Fatalf("Load valid mail: %v", err)
	}
	if cfg.Mail == nil {
		t.Fatal("expected non-nil Mail")
	}
	if cfg.Mail.Security != "starttls" {
		t.Errorf("security = %q, want starttls", cfg.Mail.Security)
	}
	if cfg.Mail.From.Name != "Shop" || cfg.Mail.From.Address != "bookings@example.com" {
		t.Errorf("from = %+v", cfg.Mail.From)
	}
	if cfg.Mail.OwnerTo != cfg.Mail.From {
		t.Errorf("owner_to = %+v, want default to from", cfg.Mail.OwnerTo)
	}

	// Loopback with security = "none" is accepted.
	for _, host := range []string{"localhost", "127.0.0.1", "::1"} {
		body := base + "[mail]\nhost = \"" + host + "\"\nport = 1025\nsecurity = \"none\"\nusername = \"u\"\npassword_file = \"secrets/p\"\nfrom = \"a@example.com\"\nowner_to = \"b@example.com\"\n"
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := Load(dir)
		if err != nil {
			t.Errorf("loopback %s failed: %v", host, err)
			continue
		}
		if cfg.Mail.OwnerTo.Address != "b@example.com" {
			t.Errorf("owner_to = %+v", cfg.Mail.OwnerTo)
		}
	}

	// Validation error cases.
	bad := []struct {
		toml string
		want string
	}{
		{"[mail]\n", "mail.host"},
		{"[mail]\nhost = \"smtp.example.com\"\nport = 0\nusername = \"u\"\npassword_env = \"P\"\nfrom = \"a@example.com\"\n", "mail.port"},
		{"[mail]\nhost = \"smtp.example.com\"\nport = 587\nsecurity = \"none\"\nusername = \"u\"\npassword_env = \"P\"\nfrom = \"a@example.com\"\n", "mail.security"},
		{"[mail]\nhost = \"smtp.example.com\"\nport = 587\nsecurity = \"bogus\"\nusername = \"u\"\npassword_env = \"P\"\nfrom = \"a@example.com\"\n", "mail.security"},
		{"[mail]\nhost = \"smtp.example.com\"\nport = 587\nusername = \"\"\npassword_env = \"P\"\nfrom = \"a@example.com\"\n", "mail.username"},
		{"[mail]\nhost = \"smtp.example.com\"\nport = 587\nusername = \"u\"\npassword_file = \"a\"\npassword_env = \"P\"\nfrom = \"a@example.com\"\n", "set only one"},
		{"[mail]\nhost = \"smtp.example.com\"\nport = 587\nusername = \"u\"\nfrom = \"a@example.com\"\n", "one of password_file or password_env"},
		{"[mail]\nhost = \"smtp.example.com\"\nport = 587\nusername = \"u\"\npassword_file = \"/etc/passwd\"\nfrom = \"a@example.com\"\n", "must be relative"},
		{"[mail]\nhost = \"smtp.example.com\"\nport = 587\nusername = \"u\"\npassword_env = \"P\"\nfrom = \"not-an-email\"\n", "mail.from"},
		{"[mail]\nhost = \"smtp.example.com\"\nport = 587\nusername = \"u\"\npassword_env = \"P\"\nfrom = \"a@example.com\"\nowner_to = \"nope\"\n", "mail.owner_to"},
		{"[mail]\nhost = \"smtp.example.com\"\nport = 587\nusername = \"u\"\npassword_env = \"P\"\nfrom = \"a@example.com\"\nextra = 1\n", "mail.extra: unknown key"},
	}
	for _, tt := range bad {
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(base+tt.toml), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, err := Load(dir)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: err = %v, want %q", tt.toml, err, tt.want)
		}
	}
}
