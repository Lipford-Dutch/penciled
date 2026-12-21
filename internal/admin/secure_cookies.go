package admin

import (
	"net/http"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// secureCookies reports whether cookies set in answer to r get the Secure
// flag. It follows how the request actually arrived, not base_url: TLS on
// this connection, or "X-Forwarded-Proto: https" from a trusted proxy
// (loopback, such as Caddy or cloudflared on the same host, or one listed in
// trusted_proxies / PENCILED_TRUSTED_PROXIES). A plain-http request, such
// as the desktop app's on 127.0.0.1, gets cookies the browser will keep.
func (h *Handler) secureCookies(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		return false
	}
	// The proxy nearest to penciled appends last; trust only that hop.
	hops := strings.Split(proto, ",")
	if !strings.EqualFold(strings.TrimSpace(hops[len(hops)-1]), "https") {
		return false
	}
	var trusted []string
	if cfg, err := config.LoadConfig(h.svc.DataDir); err == nil {
		trusted = cfg.Server.TrustedProxies
	}
	return config.IsTrustedProxy(clientAddr(r.RemoteAddr), trusted)
}
