package admin_test

import (
	"bytes"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// postMultipart posts fields and, when fileData is not nil, a "logo" file.
func (e *testEnv) postMultipart(t *testing.T, path string, fields map[string]string, fileName string, fileData []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if fileData != nil {
		fw, err := mw.CreateFormFile("logo", fileName)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(fileData)
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return e.do(req)
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func brandFields(t *testing.T, env *testEnv, csrf string, extra map[string]string) map[string]string {
	t.Helper()
	rec := env.get("/admin/brand")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/brand: %d", rec.Code)
	}
	f := map[string]string{"csrf_token": csrf, "file_hash": extractFileHash(t, rec.Body.String()), "accent": "", "allowed_origins": ""}
	for k, v := range extra {
		f[k] = v
	}
	return f
}

func TestBrandPageSavesAccentOriginsAndLogo(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")

	rec := env.get("/admin/brand")
	body := rec.Body.String()
	for _, want := range []string{"Brand and embed", `enctype="multipart/form-data"`, `id="accent"`, `id="allowed_origins"`, "Add your website above first", "?embed=1"} {
		if !strings.Contains(body, want) {
			t.Errorf("brand page lacks %q", want)
		}
	}
	if fa := rec.Header().Get("Content-Security-Policy"); !strings.Contains(fa, "frame-ancestors 'none'") {
		t.Errorf("admin CSP = %q", fa)
	}
	if !strings.Contains(env.get("/admin/business").Body.String(), `href="/admin/brand"`) {
		t.Error("business settings do not link to brand and embed")
	}

	rec = env.postMultipart(t, "/admin/brand", brandFields(t, env, csrf, map[string]string{
		"accent":          "1F3A93",
		"allowed_origins": "https://WWW.example.com\nhttp://localhost:8080\n",
	}), "logo.png", testPNG(t))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /admin/brand: %d\n%s", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadConfig(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Brand.Accent != "#1f3a93" || cfg.Brand.Logo != "brand/logo.png" {
		t.Errorf("brand = %+v", cfg.Brand)
	}
	if got := strings.Join(cfg.Embed.AllowedOrigins, " "); got != "https://www.example.com http://localhost:8080" {
		t.Errorf("origins = %q", got)
	}
	if _, err := os.Stat(filepath.Join(env.dir, "brand", "logo.png")); err != nil {
		t.Errorf("logo not stored: %v", err)
	}

	rec = env.get("/admin/brand?saved=1")
	body = rec.Body.String()
	for _, want := range []string{"Brand and embed settings saved.", "Buttons use white text", `src="/static/logo?v=`, "Remove logo", `&lt;iframe src=&#34;`, "Add your website above first"} {
		if want == "Add your website above first" {
			if strings.Contains(body, want) {
				t.Error("snippet still warns with sites set")
			}
			continue
		}
		if !strings.Contains(body, want) {
			t.Errorf("saved brand page lacks %q", want)
		}
	}

	// The public page frames for the allowed sites and wears the brand.
	pub := env.get("/")
	if csp := pub.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'self' https://www.example.com http://localhost:8080") {
		t.Errorf("public CSP = %q", csp)
	}
	if !strings.Contains(pub.Body.String(), "/static/brand.css?v=") {
		t.Error("public page lacks brand.css")
	}
	// The admin never frames.
	if csp := env.get("/admin/brand").Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("admin CSP after embed set = %q", csp)
	}

	// Remove the logo.
	rec = env.get("/admin/brand")
	fh := extractFileHash(t, rec.Body.String())
	rec = env.postForm("/admin/brand", url.Values{"csrf_token": {csrf}, "file_hash": {fh}, "action": {"remove_logo"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("remove logo: %d\n%s", rec.Code, rec.Body.String())
	}
	cfg, _ = config.LoadConfig(env.dir)
	if cfg.Brand.Logo != "" || cfg.Brand.Accent != "#1f3a93" {
		t.Errorf("after remove: %+v", cfg.Brand)
	}
	if _, err := os.Stat(filepath.Join(env.dir, "brand", "logo.png")); !os.IsNotExist(err) {
		t.Errorf("logo file kept: %v", err)
	}
}

func TestBrandPageRejectsBadInput(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	before, _ := os.ReadFile(filepath.Join(env.dir, "config.toml"))

	cases := []struct {
		name   string
		fields map[string]string
		file   []byte
		want   string
	}{
		{"light accent", map[string]string{"accent": "#ffff00"}, nil, "too light to stand out"},
		{"bad accent", map[string]string{"accent": "teal"}, nil, "hex color"},
		{"wildcard origin", map[string]string{"allowed_origins": "*"}, nil, "embed.allowed_origins"},
		{"origin with path", map[string]string{"allowed_origins": "https://example.com/book"}, nil, "origin without a path"},
		{"csp injection", map[string]string{"allowed_origins": "https://example.com;script-src"}, nil, "embed.allowed_origins"},
		{"svg logo", nil, []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), "SVG is not accepted"},
		{"text logo", nil, []byte("not an image"), "PNG, JPEG or WebP"},
	}
	for _, c := range cases {
		rec := env.postMultipart(t, "/admin/brand", brandFields(t, env, csrf, c.fields), "logo.svg", c.file)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d, want 400 with %q\n%s", c.name, rec.Code, c.want, rec.Body.String())
		}
	}
	// A bad accent with a good logo stores neither.
	rec := env.postMultipart(t, "/admin/brand", brandFields(t, env, csrf, map[string]string{"accent": "#fafafa"}), "logo.png", testPNG(t))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad accent + logo: %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(env.dir, "brand", "logo.png")); !os.IsNotExist(err) {
		t.Errorf("logo stored although the form failed: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(env.dir, "config.toml"))
	if !bytes.Equal(before, after) {
		t.Errorf("config.toml changed by rejected forms:\n%s", after)
	}

	// The error links to its field.
	rec = env.postMultipart(t, "/admin/brand", brandFields(t, env, csrf, map[string]string{"allowed_origins": "*"}), "", nil)
	if !strings.Contains(rec.Body.String(), `href="#allowed_origins"`) {
		t.Error("origin error does not link to the field")
	}
	// An upload over the admin's body cap is refused as too large.
	rec = env.postMultipart(t, "/admin/brand", brandFields(t, env, csrf, nil), "big.png", make([]byte, 2<<20))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized upload: %d, want 413", rec.Code)
	}
	// No CSRF token, no change.
	f := brandFields(t, env, csrf, map[string]string{"accent": "#000000"})
	delete(f, "csrf_token")
	if rec := env.postMultipart(t, "/admin/brand", f, "", nil); rec.Code != http.StatusForbidden {
		t.Errorf("brand post without CSRF: %d", rec.Code)
	}
}

func TestEventTypeFormCancelCutoff(t *testing.T) {
	env := newTestEnv(t, true)
	csrf := env.signIn(t, "owner-secret-pass-123")
	rec := env.get("/admin/event-types/intro-call")
	if !strings.Contains(rec.Body.String(), `id="cancel_cutoff"`) {
		t.Fatal("event type form lacks cancel_cutoff")
	}
	post := func(cutoff string) *httptest.ResponseRecorder {
		rec := env.get("/admin/event-types/intro-call")
		return env.postForm("/admin/event-types/intro-call", url.Values{
			"csrf_token": {csrf}, "file_hash": {extractFileHash(t, rec.Body.String())},
			"name": {"Intro call"}, "kind": {"exact"}, "length": {"30m"},
			"buffer_before": {"0m"}, "buffer_after": {"0m"}, "minimum_notice": {"4h"},
			"how_far_ahead": {"30"}, "cancel_cutoff": {cutoff}, "daily_cap": {"0"},
			"enabled": {"1"}, "hours_mon": {"09:00-17:00"},
		})
	}
	if rec := post("24h"); rec.Code != http.StatusSeeOther {
		t.Fatalf("save cancel_cutoff 24h: %d\n%s", rec.Code, rec.Body.String())
	}
	_, et, err := config.LoadType(env.dir, "intro-call")
	if err != nil || et.CancelCutoff != 24*time.Hour {
		t.Fatalf("saved cutoff = %v, %v", et, err)
	}
	body := env.get("/admin/event-types/intro-call").Body.String()
	if !strings.Contains(body, `id="cancel_cutoff" name="cancel_cutoff" type="number" min="0" value="1"`) || !strings.Contains(body, `<option value="d" selected>days</option>`) {
		t.Error("form does not show the saved cutoff")
	}
	for _, bad := range []string{"soon", "-2h", "800h"} {
		if rec := post(bad); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "cancel_cutoff") {
			t.Errorf("cutoff %q: %d", bad, rec.Code)
		}
	}
}
