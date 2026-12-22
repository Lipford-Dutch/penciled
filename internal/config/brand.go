package config

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Brand holds the [brand] table: the owner's accent color, logo and custom
// email footer. All are optional; empty keeps penciled's defaults.
type Brand struct {
	Accent      string // "#rrggbb" (lowercase) or ""
	Logo        string // one of LogoFiles, relative to the data folder, or ""
	EmailFooter string // plain text shown at the bottom of customer emails, <= 500 chars
}

// Embed holds the [embed] table: the sites that may show the booking pages
// in an iframe. Empty (the default) means no site may.
type Embed struct {
	AllowedOrigins []string // canonical origins like "https://www.example.com"
}

type rawBrand struct {
	Accent      string `toml:"accent"`
	Logo        string `toml:"logo"`
	EmailFooter string `toml:"email_footer"`
}

type rawEmbed struct {
	AllowedOrigins []string `toml:"allowed_origins"`
}

// MaxLogoBytes is the largest logo file penciled accepts (256 KiB).
const MaxLogoBytes = 256 << 10

// maxLogoSide is the largest width or height, in pixels, of a PNG or JPEG logo.
const maxLogoSide = 4096

// MaxEmbedOrigins caps [embed] allowed_origins.
const MaxEmbedOrigins = 20

// MaxEmailFooterRunes caps [brand] email_footer.
const MaxEmailFooterRunes = 500

// Logo file names, relative to the data folder, by content type. A logo is
// always stored under one of these names, so config.toml can never point
// the server at any other file.
var LogoFiles = map[string]string{
	"image/png":  "brand/logo.png",
	"image/jpeg": "brand/logo.jpg",
	"image/webp": "brand/logo.webp",
}

// The light and dark page surfaces an accent is checked against (the
// canvas tokens in docs/DESIGN.md), and the dark ink used for text on a
// light accent.
const (
	surfaceLight = "#f4f6f8"
	surfaceDark  = "#0f1113"
	raisedDark   = "#171a1d"
	inkDark      = "#14181c"
	inkWhite     = "#ffffff"
)

// Contrast thresholds from WCAG 2.2: 4.5:1 for text (1.4.3) and 3:1 for
// the edges of controls such as a button or the chosen day (1.4.11).
const (
	minTextContrast = 4.5
	minFillContrast = 3.0
)

func parseBrand(rel string, raw rawBrand) (Brand, []FieldError) {
	var errs []FieldError
	var b Brand
	if a := strings.TrimSpace(raw.Accent); a != "" {
		if msg := CheckAccent(a); msg != "" {
			errs = append(errs, FieldError{File: rel, Key: "brand.accent", Msg: msg})
		} else {
			b.Accent = strings.ToLower(a)
		}
	}
	if l := strings.TrimSpace(raw.Logo); l != "" {
		if !validLogoFile(l) {
			errs = append(errs, FieldError{File: rel, Key: "brand.logo", Msg: `must be "brand/logo.png", "brand/logo.jpg" or "brand/logo.webp"`})
		} else {
			b.Logo = l
		}
	}
	if f := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw.EmailFooter, "\r\n", "\n"), "\r", "\n")); f != "" {
		if hasNonNewlineControl(f) || utf8.RuneCountInString(f) > MaxEmailFooterRunes {
			errs = append(errs, FieldError{File: rel, Key: "brand.email_footer", Msg: fmt.Sprintf("must be at most %d characters with no control characters", MaxEmailFooterRunes)})
		} else {
			b.EmailFooter = f
		}
	}
	return b, errs
}

func validLogoFile(s string) bool {
	for _, f := range LogoFiles {
		if s == f {
			return true
		}
	}
	return false
}

func parseEmbed(rel string, raw rawEmbed) (Embed, []FieldError) {
	var errs []FieldError
	var e Embed
	if len(raw.AllowedOrigins) > MaxEmbedOrigins {
		return e, []FieldError{{File: rel, Key: "embed.allowed_origins", Msg: fmt.Sprintf("must list at most %d sites", MaxEmbedOrigins)}}
	}
	seen := map[string]bool{}
	for i, o := range raw.AllowedOrigins {
		canon, msg := CanonicalOrigin(o)
		if msg != "" {
			errs = append(errs, FieldError{File: rel, Key: fmt.Sprintf("embed.allowed_origins[%d]", i), Msg: msg})
			continue
		}
		if seen[canon] {
			continue
		}
		seen[canon] = true
		e.AllowedOrigins = append(e.AllowedOrigins, canon)
	}
	return e, errs
}

// CanonicalOrigin checks that s is an origin-only http or https URL (the
// same rule as [server] base_url) whose host is a plain DNS name or IP
// address, and returns it lowercased without a default port. The result
// is safe to put in a Content-Security-Policy header as it is.
func CanonicalOrigin(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "must not be empty"
	}
	if msg := checkBaseURL(s); msg != "" {
		return "", msg
	}
	u, _ := url.Parse(s)
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if !validOriginHost(host) {
		return "", `must name a host with letters, digits, dots and dashes, like "https://www.example.com"`
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", "must have a port between 1 and 65535"
		}
		if (scheme == "http" && n == 80) || (scheme == "https" && n == 443) {
			port = ""
		} else {
			port = strconv.Itoa(n)
		}
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		return scheme + "://" + host + ":" + port, ""
	}
	return scheme + "://" + host, ""
}

func validOriginHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	if strings.Contains(h, ":") { // IPv6 literal
		for _, c := range h {
			if !(c == ':' || c == '.' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				return false
			}
		}
		return true
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
				return false
			}
		}
	}
	return true
}

// FrameAncestors is the Content-Security-Policy frame-ancestors value for
// the public booking pages: 'none' unless sites are allowed.
func (e Embed) FrameAncestors() string {
	if len(e.AllowedOrigins) == 0 {
		return "'none'"
	}
	return "'self' " + strings.Join(e.AllowedOrigins, " ")
}

// rgb is a color with channels in 0..255.
type rgb struct{ r, g, b float64 }

func parseHex(s string) (rgb, bool) {
	if len(s) != 7 || s[0] != '#' {
		return rgb{}, false
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return rgb{}, false
	}
	return rgb{float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)}, true
}

func (c rgb) hex() string {
	clamp := func(v float64) int { return int(math.Max(0, math.Min(255, math.Round(v)))) }
	return fmt.Sprintf("#%02x%02x%02x", clamp(c.r), clamp(c.g), clamp(c.b))
}

// luminance is the WCAG relative luminance of c.
func (c rgb) luminance() float64 {
	lin := func(v float64) float64 {
		v /= 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.r) + 0.7152*lin(c.g) + 0.0722*lin(c.b)
}

// mix returns c moved toward o by t (0 keeps c, 1 gives o), rounded to
// whole channels so that every contrast is checked on the color written.
func (c rgb) mix(o rgb, t float64) rgb {
	return rgb{math.Round(c.r + (o.r-c.r)*t), math.Round(c.g + (o.g-c.g)*t), math.Round(c.b + (o.b-c.b)*t)}
}

func contrast(a, b rgb) float64 {
	la, lb := a.luminance(), b.luminance()
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// ContrastRatio returns the WCAG contrast ratio of two "#rrggbb" colors, or
// 0 when either is not one.
func ContrastRatio(a, b string) float64 {
	ca, ok1 := parseHex(strings.ToLower(a))
	cb, ok2 := parseHex(strings.ToLower(b))
	if !ok1 || !ok2 {
		return 0
	}
	return contrast(ca, cb)
}

// CheckAccent returns why s cannot be the accent color, or "" when it can.
// The accent fills the primary button and the chosen day and slot, so it
// must stand out from the light page by 3:1 (WCAG 1.4.11), and white or
// dark text on it must reach 4.5:1 (WCAG 1.4.3).
func CheckAccent(s string) string {
	c, ok := parseHex(strings.ToLower(strings.TrimSpace(s)))
	if !ok {
		return `must be a hex color like "#0c6b7d"`
	}
	if r := contrast(c, mustHex(surfaceLight)); r < minFillContrast {
		return fmt.Sprintf("is too light to stand out on the page (%.2f:1 against the background; it needs at least 3:1). Choose a darker color", r)
	}
	if _, r := onColor(c); r < minTextContrast {
		return fmt.Sprintf("leaves button text unreadable (%.2f:1; it needs at least 4.5:1). Choose a darker or lighter color", r)
	}
	return ""
}

func mustHex(s string) rgb {
	c, _ := parseHex(s)
	return c
}

// onColor picks white or dark ink for text on c, whichever reads better,
// and returns it with its contrast ratio.
func onColor(c rgb) (rgb, float64) {
	white, ink := mustHex(inkWhite), mustHex(inkDark)
	cw, ci := contrast(c, white), contrast(c, ink)
	if cw >= ci {
		return white, cw
	}
	return ink, ci
}

// towardContrast moves c toward target in small steps until it reaches
// ratio against bg, and returns the first color that does.
func towardContrast(c, target, bg rgb, ratio float64) rgb {
	for i := 0; i <= 50; i++ {
		m := c.mix(target, float64(i)/50)
		if contrast(m, bg) >= ratio {
			return m
		}
	}
	return target
}

// Palette is the set of CSS custom properties an accent color sets, for the
// light and the dark color scheme. Every pair has been checked: text on a
// fill reads at 4.5:1 or better, and the text color does on the page.
type Palette struct {
	Light, Dark PaletteScheme
}

// PaletteScheme holds one color scheme's brand tokens as "#rrggbb".
type PaletteScheme struct {
	Brand, BrandHover, BrandActive, OnBrand, BrandTint, BrandText, BrandTextHover string
}

// AccentPalette derives the brand tokens from a valid accent (CheckAccent
// returned ""). In the dark scheme the accent is lightened until it reads
// on the dark page, the way penciled's own teal is.
func AccentPalette(accent string) Palette {
	c := mustHex(strings.ToLower(accent))
	white, black := mustHex("#ffffff"), mustHex("#000000")
	light := scheme(c, mustHex(surfaceLight), mustHex("#ffffff"), black)
	// Lighten until the fill reads on the dark page and its button text,
	// white or dark, reads on it: between the two there can be a middle
	// tone where neither text color reaches 4.5:1.
	darkBase := c
	for i := 0; i <= 100; i++ {
		darkBase = c.mix(white, float64(i)/100)
		_, onRatio := onColor(darkBase)
		if contrast(darkBase, mustHex(surfaceDark)) >= minTextContrast && onRatio >= minTextContrast {
			break
		}
	}
	dark := scheme(darkBase, mustHex(surfaceDark), mustHex(raisedDark), white)
	return Palette{Light: light, Dark: dark}
}

// scheme builds one scheme's tokens for fill color c on page bg; raised is
// the card surface a tint is mixed into, and away is the direction text
// color moves to read on the page (black on light, white on dark).
func scheme(c, bg, raised, away rgb) PaletteScheme {
	on, _ := onColor(c)
	// Hover and active move the fill away from its text, so text keeps
	// reading at least as well as on the plain fill.
	step := mustHex("#000000")
	if on == mustHex(inkDark) {
		step = mustHex("#ffffff")
	}
	text := towardContrast(c, away, bg, minTextContrast)
	return PaletteScheme{
		Brand:          c.hex(),
		BrandHover:     c.mix(step, 0.14).hex(),
		BrandActive:    c.mix(step, 0.26).hex(),
		OnBrand:        on.hex(),
		BrandTint:      raised.mix(c, 0.14).hex(),
		BrandText:      text.hex(),
		BrandTextHover: text.mix(away, 0.18).hex(),
	}
}

// ErrBadLogo is returned by SniffLogo and WriteLogo for a file that is not
// a small PNG, JPEG or WebP image.
var ErrBadLogo = errors.New("logo must be a PNG, JPEG or WebP image of at most 256 KB")

// SniffLogo returns the content type of a logo by its magic bytes, checking
// the size cap and, for PNG and JPEG, that the image header decodes to a
// sensible size. SVG and every other format are refused: an SVG can carry
// script, and penciled never serves owner-uploaded markup.
func SniffLogo(data []byte) (string, error) {
	if len(data) == 0 || len(data) > MaxLogoBytes {
		return "", ErrBadLogo
	}
	var ct string
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		ct = "image/png"
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || !sensibleSize(cfg) {
			return "", ErrBadLogo
		}
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		ct = "image/jpeg"
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || !sensibleSize(cfg) {
			return "", ErrBadLogo
		}
	case len(data) >= 16 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" &&
		(string(data[12:16]) == "VP8 " || string(data[12:16]) == "VP8L" || string(data[12:16]) == "VP8X"):
		ct = "image/webp"
	default:
		return "", ErrBadLogo
	}
	return ct, nil
}

func sensibleSize(c image.Config) bool {
	return c.Width > 0 && c.Height > 0 && c.Width <= maxLogoSide && c.Height <= maxLogoSide
}

// WriteLogo checks data with SniffLogo and stores it atomically in the data
// folder under the name for its type, removing a logo of another type. It
// returns the relative name to put in [brand] logo.
func WriteLogo(dir string, data []byte) (string, error) {
	ct, err := SniffLogo(data)
	if err != nil {
		return "", err
	}
	rel := LogoFiles[ct]
	if err := os.MkdirAll(filepath.Join(dir, "brand"), 0o755); err != nil {
		return "", err
	}
	if err := atomicWriteFile(filepath.Join(dir, filepath.FromSlash(rel)), data, 0o644); err != nil {
		return "", err
	}
	for _, other := range LogoFiles {
		if other != rel {
			_ = os.Remove(filepath.Join(dir, filepath.FromSlash(other)))
		}
	}
	return rel, nil
}

// RemoveLogo deletes every stored logo file.
func RemoveLogo(dir string) {
	for _, f := range LogoFiles {
		_ = os.Remove(filepath.Join(dir, filepath.FromSlash(f)))
	}
}

// ReadLogo reads the logo named by b, checks it again, and returns its
// bytes and content type. It fails when there is no logo or the file is not
// a valid one, so a file swapped by hand is never served.
func ReadLogo(dir string, b Brand) ([]byte, string, error) {
	if b.Logo == "" || !validLogoFile(b.Logo) {
		return nil, "", os.ErrNotExist
	}
	f, err := os.Open(filepath.Join(dir, filepath.FromSlash(b.Logo)))
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxLogoBytes+1))
	if err != nil {
		return nil, "", err
	}
	ct, err := SniffLogo(data)
	if err != nil {
		return nil, "", err
	}
	if LogoFiles[ct] != b.Logo {
		return nil, "", ErrBadLogo
	}
	return data, ct, nil
}
