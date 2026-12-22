package web

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// chrome is what every public page shares beyond its own content: the
// owner's brand and whether the page is shown chromeless inside an iframe.
// Page data types embed it; render fills it in.
type chrome struct {
	Embed        bool   // ?embed=1: no header, footer or "All services" link
	EmbedOrigins string // space-separated allowed_origins for embed.js, when Embed is true
	BrandCSS     string // URL of the accent stylesheet, or ""
	LogoURL      string // URL of the owner's logo, or ""
	LogoAlt      string // the business name
}

func (c *chrome) setChrome(v chrome) { *c = v }

type chromed interface{ setChrome(chrome) }

// isEmbed reports whether the request asks for the chromeless embed view,
// by ?embed=1 or, on a form post, a hidden embed=1 field.
func isEmbed(r *http.Request) bool {
	if r == nil {
		return false
	}
	return r.URL.Query().Get("embed") == "1" || (r.PostForm != nil && r.PostForm.Get("embed") == "1")
}

// withEmbed adds ?embed=1 (or &embed=1) to a same-site path when embed is on.
func withEmbed(path string, embed bool) string {
	if !embed {
		return path
	}
	if strings.Contains(path, "?") {
		return path + "&embed=1"
	}
	return path + "?embed=1"
}

// chromeFor builds the shared page chrome from config.toml.
func (s *Server) chromeFor(r *http.Request, cfg *config.Config) chrome {
	c := chrome{Embed: isEmbed(r)}
	if cfg == nil {
		return c
	}
	c.LogoAlt = cfg.Business.Name
	if c.Embed && len(cfg.Embed.AllowedOrigins) > 0 {
		c.EmbedOrigins = strings.Join(cfg.Embed.AllowedOrigins, " ")
	}
	if cfg.Brand.Accent != "" {
		c.BrandCSS = "/static/brand.css?v=" + shortHash([]byte(cfg.Brand.Accent))
	}
	if data, _, err := config.ReadLogo(s.svc.DataDir, cfg.Brand); err == nil {
		c.LogoURL = "/static/logo?v=" + shortHash(data)
	}
	return c
}

func shortHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}

// brandCSS renders the accent's palette as CSS custom properties. Every
// value comes from config.AccentPalette, which only ever returns "#rrggbb".
func brandCSS(accent string) string {
	p := config.AccentPalette(accent)
	var b strings.Builder
	write := func(sel string, sc config.PaletteScheme) {
		fmt.Fprintf(&b, "%s{--brand:%s;--brand-hover:%s;--brand-active:%s;--on-brand:%s;--brand-tint:%s;--brand-text:%s;--brand-text-hover:%s}\n",
			sel, sc.Brand, sc.BrandHover, sc.BrandActive, sc.OnBrand, sc.BrandTint, sc.BrandText, sc.BrandTextHover)
	}
	b.WriteString("/* The owner's accent color from config.toml [brand] accent, checked for contrast. */\n")
	write(":root", p.Light)
	b.WriteString("@media (prefers-color-scheme: dark){")
	write(":root", p.Dark)
	b.WriteString("}\n")
	return b.String()
}

// handleBrandCSS serves the accent stylesheet, or an empty one when no
// accent is set (a page cached from before the accent was removed).
func (s *Server) handleBrandCSS(w http.ResponseWriter, r *http.Request) {
	css := ""
	if cfg, err := config.LoadConfig(s.svc.DataDir); err == nil && cfg.Brand.Accent != "" {
		css = brandCSS(cfg.Brand.Accent)
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write([]byte(css))
}

// handleLogo serves the owner's logo after checking it again by its magic
// bytes. It is only ever a PNG, JPEG or WebP image, served under its own
// content type with a policy that runs nothing.
func (s *Server) handleLogo(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(s.svc.DataDir)
	if err != nil {
		s.handleNotFound(w, r)
		return
	}
	data, ct, err := config.ReadLogo(s.svc.DataDir, cfg.Brand)
	if err != nil {
		s.handleNotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "public, max-age=300")
	h.Set("Content-Disposition", "inline")
	_, _ = w.Write(data)
}

// framePath reports whether reqPath is a public booking page that the
// owner may allow in an iframe: never /admin, the API, MCP, the health
// check or the agent discovery files.
func framePath(reqPath string) bool {
	for _, p := range []string{"/admin", "/api", "/mcp", "/healthz", "/llms.txt", "/.well-known", "/static"} {
		if reqPath == p || strings.HasPrefix(reqPath, p+"/") {
			return false
		}
	}
	return true
}

// setFrameAncestors replaces frame-ancestors 'none' with the owner's
// allowed sites on a public booking page. With [embed] empty, nothing
// changes: every page refuses to be framed.
func (s *Server) setFrameAncestors(w http.ResponseWriter, reqPath string) {
	if !framePath(reqPath) {
		return
	}
	cfg, err := config.LoadConfig(s.svc.DataDir)
	if err != nil || len(cfg.Embed.AllowedOrigins) == 0 {
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors "+cfg.Embed.FrameAncestors())
}

// prefill holds the plain booking-form values a link may carry, like
// /intro-call?name=Ann&email=ann@example.com. They only fill in the form;
// nothing is booked until the visitor confirms.
type prefill struct {
	Name, Email, Phone string
}

// readPrefill takes name, email and phone from the query, trimmed. A value
// that is too long or has a control character is dropped, not cut.
func readPrefill(q url.Values) prefill {
	get := func(key string, max int) string {
		v := strings.TrimSpace(q.Get(key))
		if len(v) > max || hasControl(v) {
			return ""
		}
		return v
	}
	return prefill{
		Name:  get("name", maxNameLen),
		Email: get("email", maxEmailLen),
		Phone: get("phone", maxPhoneLen),
	}
}

// carry is the query a picker's day and month links keep: the embed flag
// and the prefilled details, so clicking a day does not lose them.
func (p prefill) carry(embed, withPhone bool) url.Values {
	v := url.Values{}
	if embed {
		v.Set("embed", "1")
	}
	if p.Name != "" {
		v.Set("name", p.Name)
	}
	if p.Email != "" {
		v.Set("email", p.Email)
	}
	if withPhone && p.Phone != "" {
		v.Set("phone", p.Phone)
	}
	return v
}

// hiddenField is one name/value pair a GET form carries as a hidden input.
type hiddenField struct{ Name, Value string }

func hiddenFields(v url.Values) []hiddenField {
	var out []hiddenField
	for _, k := range []string{"embed", "name", "email", "phone"} {
		if val := v.Get(k); val != "" {
			out = append(out, hiddenField{k, val})
		}
	}
	return out
}
