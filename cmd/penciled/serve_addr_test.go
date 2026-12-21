package main

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// Bug 6 of #61: with no base_url, the public address follows the address
// serve listens on (here --addr), not the config default :3003.
func TestServeDerivesBaseURLFromListenAddr(t *testing.T) {
	t.Setenv(config.EnvBaseURL, "")
	t.Setenv(config.EnvAddr, "")
	dir := fixtureCopy(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stderr bytes.Buffer
	ready := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- serve(ctx, "127.0.0.1:0", dir, nil, &stderr, func(addr string) { ready <- addr })
	}()
	var addr string
	select {
	case addr = <-ready:
	case err := <-errCh:
		t.Fatalf("serve exited early: %v\n%s", err, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not become ready")
	}

	cfg, err := config.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := "http://" + addr; cfg.Server.BaseURL != want {
		t.Fatalf("BaseURL while serving = %q, want %q", cfg.Server.BaseURL, want)
	}
	// Saving the config must not write the derived address into the file.
	if got := string(config.FormatConfig(cfg)); bytes.Contains([]byte(got), []byte("base_url")) {
		t.Fatalf("derived base_url would be written to config.toml:\n%s", got)
	}

	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("serve shutdown: %v", err)
	}
	cfg, err = config.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.BaseURL != "http://"+config.DefaultAddr {
		t.Fatalf("BaseURL after serve stopped = %q, want the config default", cfg.Server.BaseURL)
	}
}
