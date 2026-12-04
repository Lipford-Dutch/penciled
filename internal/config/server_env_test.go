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
		{"env addr, no file", "", "0.0.0.0:8080", "", "0.0.0.0:8080", "http://localhost:8080"},
		{"env beats file", "[server]\naddr = \"127.0.0.1:9000\"\nbase_url = \"https://a.example.com\"\n",
			"0.0.0.0:8080", "https://b.example.com", "0.0.0.0:8080", "https://b.example.com"},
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
	t.Setenv(EnvAddr, "8080")
	_, err := LoadConfig(writeConfig(t, ""))
	if err == nil || !strings.Contains(err.Error(), "environment: PENCILED_ADDR: must be host:port") {
		t.Fatalf("err = %v", err)
	}
	t.Setenv(EnvAddr, "")
	t.Setenv(EnvBaseURL, "https://example.com/")
	_, err = LoadConfig(writeConfig(t, ""))
	if err == nil || !strings.Contains(err.Error(), "environment: PENCILED_BASE_URL: must not end with a slash") {
		t.Fatalf("err = %v", err)
	}
}

// Saving a config loaded with env overrides writes the file's values back,
// never the environment's.
func TestServerEnvNotWrittenBack(t *testing.T) {
	t.Setenv(EnvAddr, "0.0.0.0:8080")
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
