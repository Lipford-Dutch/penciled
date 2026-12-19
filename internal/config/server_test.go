package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServerDefaultsAndValidation(t *testing.T) {
	tests := []struct {
		toml, addr, base, err string
	}{
		{"", "127.0.0.1:3003", "http://127.0.0.1:3003", ""},
		{"[server]\naddr = \":9000\"\n", ":9000", "http://localhost:9000", ""},
		{"[server]\naddr = \"0.0.0.0:80\"\nbase_url = \"https://book.example.com\"\n", "0.0.0.0:80", "https://book.example.com", ""},
		{"[server]\nbase_url = \"https://book.example.com:8443\"\n", "127.0.0.1:3003", "https://book.example.com:8443", ""},
		{"[server]\nbase_url = \"http://[::1]:3003\"\n", "127.0.0.1:3003", "http://[::1]:3003", ""},
		{"[server]\nbase_url = \"https://example.com/book\"\n", "", "", "server.base_url: must be an origin without a path"},
		{"[server]\nbase_url = \"https://example.com:8443/book\"\n", "", "", "server.base_url: must be an origin without a path"},
		{"[server]\nbase_url = \"https://example.com/%2f\"\n", "", "", "server.base_url: must be an origin without a path"},
		{"[server]\nbase_url = \"https://example.com/%2Fbook\"\n", "", "", "server.base_url: must be an origin without a path"},
		{"[server]\nbase_url = \"https://example.com/book%2fsub\"\n", "", "", "server.base_url: must be an origin without a path"},
		{"[server]\nbase_url = \"https://example.com/%20\"\n", "", "", "server.base_url: must be an origin without a path"},
		{"[server]\nbase_url = \"https://user:pass@example.com\"\n", "", "", "server.base_url: must be an absolute"},
		{"[server]\naddr = \"3003\"\n", "", "", "server.addr"},
		{"[server]\nbase_url = \"https://example.com/\"\n", "", "", "server.base_url: must not end with a slash"},
		{"[server]\nbase_url = \"example.com\"\n", "", "", "server.base_url: must be an absolute"},
		{"[server]\nbase_url = \"ftp://example.com\"\n", "", "", "server.base_url"},
		{"[server]\nbase_url = \"https://example.com?x=1\"\n", "", "", "server.base_url: must not have a query or fragment"},
		{"[server]\nbase_url = \"https://example.com#top\"\n", "", "", "server.base_url: must not have a query or fragment"},
		{"[server]\nport = 1\n", "", "", "server.port: unknown key"},
	}
	for _, tt := range tests {
		dir := t.TempDir()
		body := "[business]\nname = \"B\"\ntime_zone = \"UTC\"\n" + tt.toml
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := Load(dir)
		if tt.err != "" {
			if err == nil || !strings.Contains(err.Error(), tt.err) {
				t.Errorf("%q: err = %v, want %q", tt.toml, err, tt.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tt.toml, err)
			continue
		}
		if cfg.Server.Addr != tt.addr || cfg.Server.BaseURL != tt.base {
			t.Errorf("%q: server = %+v, want %s %s", tt.toml, cfg.Server, tt.addr, tt.base)
		}
	}
}

func TestSecret(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string, mode os.FileMode) {
		p := filepath.Join(dir, "secrets", name)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	write("smtp_password", "hunter2\n", 0o600)
	write("open", "x", 0o644)
	write("empty", "\n", 0o600)
	t.Setenv("PENCILED_TEST_SECRET", "from-env")

	got, err := Secret(dir, "smtp_password", "secrets/smtp_password", "")
	if err != nil || got != "hunter2" {
		t.Errorf("file secret = %q, %v", got, err)
	}
	got, err = Secret(dir, "smtp_password", "", "PENCILED_TEST_SECRET")
	if err != nil || got != "from-env" {
		t.Errorf("env secret = %q, %v", got, err)
	}
	bad := []struct{ file, env, want string }{
		{"secrets/smtp_password", "PENCILED_TEST_SECRET", "set only one"},
		{"", "", "one must be set"},
		{"secrets/open", "", "readable by group or others"},
		{"secrets/missing", "", "smtp_password_file"},
		{"secrets/empty", "", "is empty"},
		{"secrets", "", "not a regular file"},
		{filepath.Join(dir, "secrets", "smtp_password"), "", "must be relative"},
		{"../outside_secret", "", "must stay inside the data folder"},
		{"secrets/../../outside_secret", "", "must stay inside the data folder"},
		{"", "PENCILED_TEST_UNSET", "is not set"},
	}
	// A symlink inside secrets/ that leads out of the data folder is refused too.
	outside := filepath.Join(t.TempDir(), "outside_secret")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "secrets", "link")); err != nil {
		t.Fatal(err)
	}
	bad = append(bad, struct{ file, env, want string }{"secrets/link", "", "leads outside the data folder"})
	for _, b := range bad {
		if _, err := Secret(dir, "smtp_password", b.file, b.env); err == nil || !strings.Contains(err.Error(), b.want) {
			t.Errorf("Secret(%q, %q) err = %v, want %q", b.file, b.env, err, b.want)
		}
	}
}
