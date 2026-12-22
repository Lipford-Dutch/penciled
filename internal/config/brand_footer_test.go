package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrandEmailFooterRoundTripAndValidation(t *testing.T) {
	dir := t.TempDir()
	base := `
[business]
name = "Acme"
time_zone = "UTC"

[brand]
accent = "#1f3a93"
email_footer = "Line one.\nLine two."
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	want := "Line one.\nLine two."
	if cfg.Brand.EmailFooter != want {
		t.Fatalf("EmailFooter = %q, want %q", cfg.Brand.EmailFooter, want)
	}
	formatted := string(FormatConfig(cfg))
	if !strings.Contains(formatted, "email_footer = ") {
		t.Errorf("FormatConfig omitted email_footer:\n%s", formatted)
	}
	fh, _ := ConfigHash(dir)
	if _, err := SaveConfig(dir, cfg, fh); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	reloaded, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("reloaded: %v", err)
	}
	if reloaded.Brand.EmailFooter != want {
		t.Errorf("reloaded EmailFooter = %q, want %q", reloaded.Brand.EmailFooter, want)
	}

	// Exactly 500 runes is accepted.
	fh, _ = ConfigHash(dir)
	cfg.Brand.EmailFooter = strings.Repeat("é", MaxEmailFooterRunes)
	if _, err := SaveConfig(dir, cfg, fh); err != nil {
		t.Fatalf("500 runes rejected: %v", err)
	}

	// 501 runes is rejected.
	fh, _ = ConfigHash(dir)
	cfg.Brand.EmailFooter = strings.Repeat("a", MaxEmailFooterRunes+1)
	if _, err := SaveConfig(dir, cfg, fh); err == nil || !strings.Contains(err.Error(), "brand.email_footer") {
		t.Errorf("501 runes err = %v, want brand.email_footer error", err)
	}

	// Control characters other than newline are rejected.
	cfg.Brand.EmailFooter = "hello\x07world"
	if _, err := SaveConfig(dir, cfg, fh); err == nil || !strings.Contains(err.Error(), "brand.email_footer") {
		t.Errorf("control char err = %v, want brand.email_footer error", err)
	}
}
