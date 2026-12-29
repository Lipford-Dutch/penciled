package main

import (
	"bytes"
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
		"0.0.0.0:3003":   "127.0.0.1:3003",
		":3003":          "127.0.0.1:3003",
		"[::]:3003":      "[::1]:3003",
		"10.0.0.5:9000":  "10.0.0.5:9000",
		"127.0.0.1:3003": "127.0.0.1:3003",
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
	base, stderr, stop := runTestServer(t, dir, false, nil, 5*time.Second, 0)
	var out, errOut bytes.Buffer
	if got := run([]string{"healthcheck", "--url", base + "/healthz"}, &out, &errOut); got != exitOK {
		t.Fatalf("healthcheck exit %d: %s", got, errOut.String())
	}
	_ = stop()
	body, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `time_zone = "UTC"`) || !strings.Contains(stderr.String(), "wrote a starter one") {
		t.Errorf("starter config:\n%s\nstderr:\n%s", body, stderr.String())
	}
}
