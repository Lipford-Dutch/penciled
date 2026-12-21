package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeListenConfig(t *testing.T, server string) string {
	t.Helper()
	dir := t.TempDir()
	body := "[business]\nname = \"Shop\"\ntime_zone = \"America/New_York\"\n" + server
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSetListenAddrDerivesBaseURL(t *testing.T) {
	t.Setenv(EnvBaseURL, "")
	t.Setenv(EnvAddr, "")
	dir := writeListenConfig(t, "")
	undo := SetListenAddr(dir, "127.0.0.1:3791")
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.BaseURL != "http://127.0.0.1:3791" {
		t.Fatalf("BaseURL = %q, want http://127.0.0.1:3791", cfg.Server.BaseURL)
	}
	if _, base := cfg.Server.fileValues(); base != "" {
		t.Fatalf("derived base would be written: %q", base)
	}
	undo()
	cfg, err = LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.BaseURL != "http://127.0.0.1:3003" {
		t.Fatalf("BaseURL after undo = %q", cfg.Server.BaseURL)
	}

	// Wildcard listen addresses become localhost.
	defer SetListenAddr(dir, "[::]:4000")()
	if cfg, _ = LoadConfig(dir); cfg.Server.BaseURL != "http://localhost:4000" {
		t.Fatalf("BaseURL for [::]:4000 = %q", cfg.Server.BaseURL)
	}
}

func TestSetListenAddrKeepsExplicitBaseURL(t *testing.T) {
	t.Setenv(EnvAddr, "")
	t.Setenv(EnvBaseURL, "")
	dir := writeListenConfig(t, "\n[server]\nbase_url = \"https://book.example.com\"\n")
	defer SetListenAddr(dir, "127.0.0.1:3791")()
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.BaseURL != "https://book.example.com" {
		t.Fatalf("file base_url replaced: %q", cfg.Server.BaseURL)
	}
	t.Setenv(EnvBaseURL, "https://env.example.com")
	if cfg, _ = LoadConfig(dir); cfg.Server.BaseURL != "https://env.example.com" {
		t.Fatalf("env base_url replaced: %q", cfg.Server.BaseURL)
	}
}
