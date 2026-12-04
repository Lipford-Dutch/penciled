package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHealthcheck(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer ok.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"unavailable"}`))
	}))
	defer down.Close()
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()

	tests := []struct {
		url  string
		want int
	}{
		{ok.URL + "/healthz", exitOK},
		{down.URL + "/healthz", exitError},
		{deadURL + "/healthz", exitError},
	}
	for _, tt := range tests {
		var stdout, stderr bytes.Buffer
		if got := run([]string{"healthcheck", "--url", tt.url}, &stdout, &stderr); got != tt.want {
			t.Errorf("%s: exit %d, want %d (%s)", tt.url, got, tt.want, stderr.String())
		}
	}
	var stdout, stderr bytes.Buffer
	if got := run([]string{"healthcheck", "extra"}, &stdout, &stderr); got != exitUsage {
		t.Errorf("extra argument: exit %d, want %d", got, exitUsage)
	}
}

func TestLocalAddr(t *testing.T) {
	for in, want := range map[string]string{
		"0.0.0.0:8080":   "127.0.0.1:8080",
		":8080":          "127.0.0.1:8080",
		"[::]:8080":      "[::1]:8080",
		"10.0.0.5:9000":  "10.0.0.5:9000",
		"127.0.0.1:8080": "127.0.0.1:8080",
	} {
		if got := localAddr(in); got != want {
			t.Errorf("localAddr(%q) = %q, want %q", in, got, want)
		}
	}
}

// serve on a missing data folder writes a starter config.toml and answers
// /healthz, which is what a container with an empty volume does.
func TestServeStarterConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addrCh := make(chan string, 1)
	errCh := make(chan error, 1)
	var stderr bytes.Buffer
	go func() {
		errCh <- serve(ctx, "127.0.0.1:0", dir, nil, &stderr, func(addr string) { addrCh <- addr })
	}()
	var addr string
	select {
	case addr = <-addrCh:
	case err := <-errCh:
		t.Fatalf("serve exited early: %v\n%s", err, stderr.String())
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server to listen")
	}
	var out, errOut bytes.Buffer
	if got := run([]string{"healthcheck", "--url", "http://" + addr + "/healthz"}, &out, &errOut); got != exitOK {
		t.Fatalf("healthcheck exit %d: %s", got, errOut.String())
	}
	cancel()
	<-errCh
	body, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `time_zone = "UTC"`) || !strings.Contains(stderr.String(), "wrote a starter one") {
		t.Errorf("starter config:\n%s\nstderr:\n%s", body, stderr.String())
	}
}
