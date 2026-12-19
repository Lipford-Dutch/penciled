package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	body = "[business]\nname = \"B\"\ntime_zone = \"UTC\"\n" + body
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestServerEnvOverridesFile(t *testing.T) {
	tests := []struct {
		name, toml, envAddr, envBase, addr, base string
	}{
		{"env addr, no file", "", "0.0.0.0:3003", "", "0.0.0.0:3003", "http://localhost:3003"},
		{"env beats file", "[server]\naddr = \"127.0.0.1:9000\"\nbase_url = \"https://a.example.com\"\n",
			"0.0.0.0:3003", "https://b.example.com", "0.0.0.0:3003", "https://b.example.com"},
		{"env base only", "[server]\naddr = \"127.0.0.1:9000\"\n", "", "https://b.example.com", "127.0.0.1:9000", "https://b.example.com"},
		{"no env", "[server]\naddr = \"127.0.0.1:9000\"\n", "", "", "127.0.0.1:9000", "http://127.0.0.1:9000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(EnvAddr, tt.envAddr)
			t.Setenv(EnvBaseURL, tt.envBase)
			cfg, err := LoadConfig(writeConfig(t, tt.toml))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Server.Addr != tt.addr || cfg.Server.BaseURL != tt.base {
				t.Errorf("server = %s %s, want %s %s", cfg.Server.Addr, cfg.Server.BaseURL, tt.addr, tt.base)
			}
		})
	}
}

func TestServerEnvInvalid(t *testing.T) {
	t.Setenv(EnvAddr, "3003")
	_, err := LoadConfig(writeConfig(t, ""))
	if err == nil || !strings.Contains(err.Error(), "environment: PENCILED_ADDR: must be host:port") {
		t.Fatalf("err = %v", err)
	}
	t.Setenv(EnvAddr, "")

	badBases := []struct {
		val, want string
	}{
		{"https://example.com/", "environment: PENCILED_BASE_URL: must not end with a slash"},
		{"https://example.com/book", "environment: PENCILED_BASE_URL: must be an origin without a path"},
		{"https://example.com:8443/book", "environment: PENCILED_BASE_URL: must be an origin without a path"},
		{"https://example.com/%2f", "environment: PENCILED_BASE_URL: must be an origin without a path"},
		{"https://example.com/book%2fsub", "environment: PENCILED_BASE_URL: must be an origin without a path"},
		{"https://user:pass@example.com", "environment: PENCILED_BASE_URL: must be an absolute"},
		{"https://example.com#frag", "environment: PENCILED_BASE_URL: must not have a query or fragment"},
	}
	for _, tt := range badBases {
		t.Run(tt.val, func(t *testing.T) {
			t.Setenv(EnvBaseURL, tt.val)
			_, err := LoadConfig(writeConfig(t, ""))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("PENCILED_BASE_URL=%q: err = %v, want %q", tt.val, err, tt.want)
			}
		})
	}
}

func TestSaveConfigRejectsInvalidBaseURLWithEnvSet(t *testing.T) {
	t.Setenv(EnvBaseURL, "https://env.example.com")
	dir := writeConfig(t, "")
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Server.BaseURL = "https://example.com/book"
	if err := ValidateConfig(dir, cfg); err == nil || !strings.Contains(err.Error(), "server.base_url: must be an origin without a path") {
		t.Fatalf("ValidateConfig err = %v, want origin-without-path error", err)
	}
	if _, err := SaveConfig(dir, cfg, ""); err == nil || !strings.Contains(err.Error(), "server.base_url: must be an origin without a path") {
		t.Fatalf("SaveConfig err = %v, want origin-without-path error", err)
	}
}

// Saving a config loaded with env overrides writes the file's values back,
// never the environment's.
func TestServerEnvNotWrittenBack(t *testing.T) {
	t.Setenv(EnvAddr, "0.0.0.0:3003")
	t.Setenv(EnvBaseURL, "https://env.example.com")
	for _, toml := range []string{"", "[server]\naddr = \"127.0.0.1:9000\"\nbase_url = \"https://file.example.com\"\n"} {
		dir := writeConfig(t, toml)
		cfg, err := LoadConfig(dir)
		if err != nil {
			t.Fatal(err)
		}
		out := string(FormatConfig(cfg))
		if strings.Contains(out, "env.example.com") || strings.Contains(out, "0.0.0.0") || strings.Contains(out, "localhost") {
			t.Errorf("env value written back:\n%s", out)
		}
		if toml != "" && (!strings.Contains(out, `addr = "127.0.0.1:9000"`) || !strings.Contains(out, `base_url = "https://file.example.com"`)) {
			t.Errorf("file values lost:\n%s", out)
		}
	}
	// A base URL the owner changes in the admin is written even with env set.
	cfg, err := LoadConfig(writeConfig(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Server.BaseURL = "https://new.example.com"
	if out := string(FormatConfig(cfg)); !strings.Contains(out, `base_url = "https://new.example.com"`) {
		t.Errorf("changed base_url not written:\n%s", out)
	}
}
