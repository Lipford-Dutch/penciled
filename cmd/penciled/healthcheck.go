package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// cmdHealthcheck GETs /healthz of a running server and exits 0 on HTTP 200
// (ok or degraded) and 1 otherwise. It needs no shell or curl, so a
// container's HEALTHCHECK can run it.
func cmdHealthcheck(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&gf.dataDir, "data", gf.dataDir, "data folder")
	var url string
	fs.StringVar(&url, "url", "", "health address (default: /healthz on the serve address)")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 0 {
		fmt.Fprintln(stderr, "usage: penciled healthcheck [--url <url>]")
		return exitUsage
	}
	if url == "" {
		url = "http://" + localAddr(healthAddr(gf.dataDir)) + "/healthz"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: healthcheck: %v\n", err)
		return exitUsage
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: healthcheck: %v\n", err)
		return exitError
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(stderr, "penciled: healthcheck: %s: %s\n", resp.Status, body)
		return exitError
	}
	fmt.Fprintf(stdout, "%s", body)
	if len(body) == 0 || body[len(body)-1] != '\n' {
		fmt.Fprintln(stdout)
	}
	return exitOK
}

// healthAddr is the address serve listens on: PENCILED_ADDR, then
// config.toml, then the default.
func healthAddr(dataDir string) string {
	if cfg, err := config.LoadConfig(config.DataDir(dataDir)); err == nil {
		return cfg.Server.Addr
	}
	if env := os.Getenv(config.EnvAddr); env != "" {
		return env
	}
	return config.DefaultAddr
}

// localAddr turns a listen address into one to dial on this machine: an
// unspecified host (":8080", "0.0.0.0:8080", "[::]:8080") becomes loopback.
func localAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	} else if host == "::" {
		host = "::1"
	}
	return net.JoinHostPort(host, port)
}
