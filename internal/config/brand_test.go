package config

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestContrastRatioKnownValues(t *testing.T) {
	cases := []struct {
		a, b string
		want float64
	}{
		{"#ffffff", "#000000", 21},
		{"#000000", "#ffffff", 21},
		{"#ffffff", "#ffffff", 1},
		{"#777777", "#ffffff", 4.48},
		{"#0c6b7d", "#ffffff", 6.15}, // penciled's own teal, per docs/DESIGN.md
	}
	for _, c := range cases {
		if got := ContrastRatio(c.a, c.b); math.Abs(got-c.want) > 0.01 {
			t.Errorf("ContrastRatio(%s, %s) = %.3f, want %.2f", c.a, c.b, got, c.want)
		}
	}
	if got := ContrastRatio("teal", "#ffffff"); got != 0 {
		t.Errorf("ContrastRatio of a non-hex = %v, want 0", got)
	}
}

func TestCheckAccent(t *testing.T) {
	ok := []string{"#0c6b7d", "#0C6B7D", "#000000", "#1f3a93", "#b42318", "#c2410c"}
	for _, a := range ok {
		if msg := CheckAccent(a); msg != "" {
			t.Errorf("CheckAccent(%q) = %q, want ok", a, msg)
		}
	}
	bad := map[string]string{
		"":         "hex color",
		"0c6b7d":   "hex color",
		"#0c6b7":   "hex color",
		"#0c6b7dd": "hex color",
		"#zzzzzz":  "hex color",
		"red":      "hex color",
		"#ffffff":  "too light",
		"#ffff00":  "too light",
		"#f4f6f8":  "too light",
		"#a0d8ef":  "too light",
	}
	for a, want := range bad {
		if msg := CheckAccent(a); !strings.Contains(msg, want) {
			t.Errorf("CheckAccent(%q) = %q, want it to mention %q", a, msg, want)
		}
	}
}

// Every accent CheckAccent accepts yields a palette whose pairs all meet
// WCAG AA, in both schemes.
func TestAccentPaletteMeetsWCAG(t *testing.T) {
	rng := rand.New(rand.NewSource(43))
	accepted := 0
	for i := 0; i < 20000; i++ {
		accent := fmt.Sprintf("#%06x", rng.Intn(1<<24))
		if CheckAccent(accent) != "" {
			continue
		}
		accepted++
		p := AccentPalette(accent)
		for name, sc := range map[string]struct {
			s       PaletteScheme
			surface string
		}{"light": {p.Light, surfaceLight}, "dark": {p.Dark, surfaceDark}} {
			check := func(what, a, b string, min float64) {
				if r := ContrastRatio(a, b); r < min {
					t.Fatalf("%s %s: %s on %s = %.2f, want >= %.1f (accent %s)", name, what, a, b, r, min, accent)
				}
			}
			check("button text", sc.s.OnBrand, sc.s.Brand, 4.5)
			check("hover text", sc.s.OnBrand, sc.s.BrandHover, 4.5)
			check("active text", sc.s.OnBrand, sc.s.BrandActive, 4.5)
			check("link", sc.s.BrandText, sc.surface, 4.5)
			check("link hover", sc.s.BrandTextHover, sc.surface, 4.5)
			check("fill edge", sc.s.Brand, sc.surface, 3)
			check("text on tint", inkByScheme(name), sc.s.BrandTint, 4.5)
		}
	}
	if accepted < 3000 {
		t.Fatalf("only %d of 20000 random accents accepted; the check looks too strict", accepted)
	}
}

func inkByScheme(name string) string {
	if name == "dark" {
		return "#edf0f2"
	}
	return inkDark
}

func TestAccentPalettePicksButtonText(t *testing.T) {
	if got := AccentPalette("#0c6b7d").Light.OnBrand; got != "#ffffff" {
		t.Errorf("teal button text = %s, want white", got)
	}
	// A mid orange: white text is under 4.5:1, so dark ink is picked, and
	// links use a darker shade than the fill.
	const orange = "#d9730d"
	if msg := CheckAccent(orange); msg != "" {
		t.Fatalf("%s should be accepted: %s", orange, msg)
	}
	p := AccentPalette(orange)
	if p.Light.OnBrand != inkDark {
		t.Errorf("orange button text = %s, want %s", p.Light.OnBrand, inkDark)
	}
	if p.Light.BrandText == p.Light.Brand {
		t.Errorf("orange links use the fill %s; want a darker readable shade", p.Light.BrandText)
	}
}

func TestCanonicalOrigin(t *testing.T) {
	good := map[string]string{
		"https://www.example.com":         "https://www.example.com",
		"HTTPS://WWW.Example.COM":         "https://www.example.com",
		"https://example.com:443":         "https://example.com",
		"http://example.com:80":           "http://example.com",
		"http://localhost:8080":           "http://localhost:8080",
		"https://shop.example.co.uk:8443": "https://shop.example.co.uk:8443",
		"  https://example.com  ":         "https://example.com",
		"http://[::1]:3000":               "http://[::1]:3000",
		"http://192.168.1.4":              "http://192.168.1.4",
	}
	for in, want := range good {
		got, msg := CanonicalOrigin(in)
		if msg != "" || got != want {
			t.Errorf("CanonicalOrigin(%q) = %q, %q; want %q", in, got, msg, want)
		}
	}
	bad := []string{
		"", "*", "example.com", "ftp://example.com", "https://example.com/",
		"https://example.com/book", "https://example.com?x=1", "https://example.com#top",
		"https://user:pw@example.com", "https://*.example.com", "https://exa mple.com",
		"https://example.com;script-src", "https://-bad.example.com", "javascript:alert(1)",
		"https://example.com:99999", "'self'", "https://exa'mple.com",
	}
	for _, in := range bad {
		if got, msg := CanonicalOrigin(in); msg == "" {
			t.Errorf("CanonicalOrigin(%q) = %q, want an error", in, got)
		}
	}
}

func TestFrameAncestors(t *testing.T) {
	if got := (Embed{}).FrameAncestors(); got != "'none'" {
		t.Errorf("empty FrameAncestors = %q", got)
	}
	e := Embed{AllowedOrigins: []string{"https://a.example", "http://localhost:8080"}}
	if got := e.FrameAncestors(); got != "'self' https://a.example http://localhost:8080" {
		t.Errorf("FrameAncestors = %q", got)
	}
}

func TestBrandAndEmbedConfigRoundTrip(t *testing.T) {
	src := `[business]
name = "Shop"
time_zone = "America/New_York"

[brand]
accent = "#1F3A93"
logo = "brand/logo.png"

[embed]
allowed_origins = ["https://WWW.example.com", "https://www.example.com:443", "http://localhost:8080"]
`
	cfg, errs := parseConfigBytes([]byte(src), "config.toml")
	if len(errs) > 0 {
		t.Fatalf("parse: %v", Errors(errs))
	}
	if cfg.Brand.Accent != "#1f3a93" || cfg.Brand.Logo != "brand/logo.png" {
		t.Errorf("brand = %+v", cfg.Brand)
	}
	if got := strings.Join(cfg.Embed.AllowedOrigins, ","); got != "https://www.example.com,http://localhost:8080" {
		t.Errorf("origins = %q (want canonical, de-duplicated)", got)
	}
	out := string(FormatConfig(cfg))
	for _, want := range []string{"[brand]", `accent = "#1f3a93"`, `logo = "brand/logo.png"`, "[embed]", `allowed_origins = ["https://www.example.com", "http://localhost:8080"]`} {
		if !strings.Contains(out, want) {
			t.Errorf("formatted config missing %q:\n%s", want, out)
		}
	}
	again, errs := parseConfigBytes([]byte(out), "config.toml")
	if len(errs) > 0 || again.Brand != cfg.Brand || len(again.Embed.AllowedOrigins) != 2 {
		t.Errorf("round trip: %+v %v", again, errs)
	}

	// Nothing set writes neither table.
	plain, _ := parseConfigBytes([]byte("[business]\nname = \"Shop\"\ntime_zone = \"UTC\"\n"), "config.toml")
	if out := string(FormatConfig(plain)); strings.Contains(out, "[brand]") || strings.Contains(out, "[embed]") {
		t.Errorf("empty brand/embed written:\n%s", out)
	}
}

func TestBrandAndEmbedConfigErrors(t *testing.T) {
	cases := map[string]string{
		"[brand]\naccent = \"#ffff00\"\n":                       "brand.accent",
		"[brand]\naccent = \"blue\"\n":                          "brand.accent",
		"[brand]\nlogo = \"../secrets/admin-password\"\n":       "brand.logo",
		"[brand]\nlogo = \"brand/logo.svg\"\n":                  "brand.logo",
		"[embed]\nallowed_origins = [\"*\"]\n":                  "embed.allowed_origins[0]",
		"[embed]\nallowed_origins = [\"https://a.com/path\"]\n": "embed.allowed_origins[0]",
		"[embed]\nallowed_origins = [\"https://a.com; x\"]\n":   "embed.allowed_origins[0]",
		"[brand]\ncolour = \"#000000\"\n":                       "brand.colour",
	}
	for body, key := range cases {
		src := "[business]\nname = \"Shop\"\ntime_zone = \"UTC\"\n\n" + body
		_, errs := parseConfigBytes([]byte(src), "config.toml")
		found := false
		for _, e := range errs {
			if e.Key == key {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: errors %v, want key %s", body, errs, key)
		}
	}
	var many []string
	for i := 0; i <= MaxEmbedOrigins; i++ {
		many = append(many, fmt.Sprintf("%q", fmt.Sprintf("https://s%d.example.com", i)))
	}
	src := "[business]\nname = \"Shop\"\ntime_zone = \"UTC\"\n[embed]\nallowed_origins = [" + strings.Join(many, ",") + "]\n"
	if _, errs := parseConfigBytes([]byte(src), "config.toml"); len(errs) == 0 {
		t.Errorf("%d origins accepted, want at most %d", MaxEmbedOrigins+1, MaxEmbedOrigins)
	}
}

func encodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{12, 107, 125, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSniffLogo(t *testing.T) {
	pngData := encodePNG(t, 4, 2)
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 3, 3)), nil); err != nil {
		t.Fatal(err)
	}
	webp := append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 24)...)

	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"png":  {pngData, "image/png"},
		"jpeg": {jpg.Bytes(), "image/jpeg"},
		"webp": {webp, "image/webp"},
	} {
		got, err := SniffLogo(c.data)
		if err != nil || got != c.want {
			t.Errorf("%s: SniffLogo = %q, %v; want %q", name, got, err, c.want)
		}
	}

	bad := map[string][]byte{
		"empty":            nil,
		"svg":              []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"svg after bom":    []byte("\xef\xbb\xbf<svg onload=alert(1)>"),
		"html":             []byte("<!DOCTYPE html><script>alert(1)</script>"),
		"gif":              []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"png header only":  []byte("\x89PNG\r\n\x1a\n<script>"),
		"jpeg header only": {0xff, 0xd8, 0xff, 0xe0, '<', 's'},
		"riff not webp":    append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 24)...),
		"too big":          append(append([]byte{}, pngData...), make([]byte, MaxLogoBytes)...),
		"too wide":         encodePNG(t, maxLogoSide+1, 1),
	}
	for name, data := range bad {
		if ct, err := SniffLogo(data); err == nil {
			t.Errorf("%s: SniffLogo = %q, want an error", name, ct)
		}
	}
}

func TestWriteReadRemoveLogo(t *testing.T) {
	dir := t.TempDir()
	if _, err := WriteLogo(dir, []byte("<svg/>")); err == nil {
		t.Fatal("WriteLogo accepted an SVG")
	}
	rel, err := WriteLogo(dir, encodePNG(t, 2, 2))
	if err != nil || rel != "brand/logo.png" {
		t.Fatalf("WriteLogo = %q, %v", rel, err)
	}
	data, ct, err := ReadLogo(dir, Brand{Logo: rel})
	if err != nil || ct != "image/png" || len(data) == 0 {
		t.Fatalf("ReadLogo = %d bytes, %q, %v", len(data), ct, err)
	}

	// A JPEG replaces the PNG.
	var jpg bytes.Buffer
	_ = jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil)
	rel2, err := WriteLogo(dir, jpg.Bytes())
	if err != nil || rel2 != "brand/logo.jpg" {
		t.Fatalf("WriteLogo jpeg = %q, %v", rel2, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "brand", "logo.png")); !os.IsNotExist(err) {
		t.Errorf("old PNG kept after a JPEG upload: %v", err)
	}
	if _, _, err := ReadLogo(dir, Brand{Logo: rel}); err == nil {
		t.Error("ReadLogo served a logo that is gone")
	}

	// A file swapped by hand for markup is never served.
	if err := os.WriteFile(filepath.Join(dir, "brand", "logo.jpg"), []byte("<svg onload=alert(1)>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadLogo(dir, Brand{Logo: rel2}); err == nil {
		t.Error("ReadLogo served a swapped SVG")
	}
	// A PNG stored under the JPEG name is refused too.
	_ = os.WriteFile(filepath.Join(dir, "brand", "logo.jpg"), encodePNG(t, 2, 2), 0o644)
	if _, _, err := ReadLogo(dir, Brand{Logo: rel2}); err == nil {
		t.Error("ReadLogo served a PNG under the JPEG name")
	}
	if _, _, err := ReadLogo(dir, Brand{Logo: "../config.toml"}); err == nil {
		t.Error("ReadLogo read outside the logo names")
	}

	RemoveLogo(dir)
	if _, err := os.Stat(filepath.Join(dir, "brand", "logo.jpg")); !os.IsNotExist(err) {
		t.Errorf("RemoveLogo left the file: %v", err)
	}
}

func TestEventTypeCancelCutoff(t *testing.T) {
	base := "name = \"Call\"\nkind = \"exact\"\nlength = \"30m\"\nhow_far_ahead = \"14d\"\n"
	et, errs := parseEventTypeBytes([]byte(base+"cancel_cutoff = \"24h\"\n"), "types/call.toml", "call", "UTC", time.UTC)
	if len(errs) > 0 || et.CancelCutoff != 24*time.Hour {
		t.Fatalf("cancel_cutoff 24h: %+v %v", et, errs)
	}
	if out := string(FormatEventType(et, "UTC")); !strings.Contains(out, `cancel_cutoff = "24h"`) {
		t.Errorf("formatted type lacks cancel_cutoff:\n%s", out)
	}
	et, errs = parseEventTypeBytes([]byte(base), "types/call.toml", "call", "UTC", time.UTC)
	if len(errs) > 0 || et.CancelCutoff != 0 {
		t.Fatalf("no cancel_cutoff: %+v %v", et, errs)
	}
	if out := string(FormatEventType(et, "UTC")); strings.Contains(out, "cancel_cutoff") {
		t.Errorf("zero cancel_cutoff written:\n%s", out)
	}
	for _, v := range []string{"-1h", "90s", "soon", "721h"} {
		_, errs := parseEventTypeBytes([]byte(base+"cancel_cutoff = \""+v+"\"\n"), "types/call.toml", "call", "UTC", time.UTC)
		if len(errs) == 0 || errs[0].Key != "cancel_cutoff" {
			t.Errorf("cancel_cutoff %q: errors %v, want cancel_cutoff", v, errs)
		}
	}
}
