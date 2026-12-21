package admin

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"net/netip"
	"os"
	"strings"
)

// EnvSetupPrefill is set to "1" by the desktop app only. With it, the
// first-run page may arrive with the setup code already filled in.
const EnvSetupPrefill = "PENCILED_SETUP_PREFILL"

// prefillSetupCode returns the setup code to fill in on /admin/setup, or "".
// It fills one in only when every one of these holds:
//   - PENCILED_SETUP_PREFILL=1, which only the desktop app sets;
//   - the setup code came from the environment (PENCILED_SETUP_CODE), not
//     the one penciled made and printed in its log;
//   - the request comes straight from a loopback address, with no
//     forwarding headers (so not through a reverse proxy);
//   - the URL's ?code= is that exact code, so the page only repeats a code
//     the caller already has and never reveals one;
//   - the attempt is within the same sign-in rate limit as the form.
func (h *Handler) prefillSetupCode(r *http.Request) string {
	got := strings.TrimSpace(r.URL.Query().Get("code"))
	if got == "" || strings.TrimSpace(os.Getenv(EnvSetupPrefill)) != "1" {
		return ""
	}
	want := strings.TrimSpace(h.ownerCode())
	if want == "" || !directLoopback(r) {
		return ""
	}
	allowed, _, refund := h.limiter.Reserve(h.clientKey(r), h.now())
	if !allowed {
		return ""
	}
	gotSum, wantSum := sha256.Sum256([]byte(got)), sha256.Sum256([]byte(want))
	if subtle.ConstantTimeCompare(gotSum[:], wantSum[:]) != 1 {
		return ""
	}
	refund()
	return want
}

// directLoopback reports whether r came from this machine without passing
// through a proxy that says it forwarded someone else's request.
func directLoopback(r *http.Request) bool {
	for _, hdr := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Cf-Connecting-Ip"} {
		if r.Header.Get(hdr) != "" {
			return false
		}
	}
	addr, err := netip.ParseAddr(clientAddr(r.RemoteAddr))
	return err == nil && addr.Unmap().IsLoopback()
}
