package web

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{15 * time.Minute, "15 min"},
		{30 * time.Minute, "30 min"},
		{45 * time.Minute, "45 min"},
		{60 * time.Minute, "1 hr"},
		{90 * time.Minute, "1 hr 30 min"},
		{120 * time.Minute, "2 hr"},
		{135 * time.Minute, "2 hr 15 min"},
		{480 * time.Minute, "8 hr"},
	}
	for _, tc := range cases {
		if got := formatDuration(tc.d); got != tc.want {
			t.Errorf("formatDuration(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestIndexEmptyState(t *testing.T) {
	env := newTestEnv(t)
	// Disable all event types.
	typesDir := filepath.Join(env.dataDir, "types")
	entries, err := os.ReadDir(typesDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".toml") {
			continue
		}
		p := filepath.Join(typesDir, e.Name())
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if strings.Contains(text, "enabled = true") {
			text = strings.Replace(text, "enabled = true", "enabled = false", 1)
		} else {
			text = "enabled = false\n" + text
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Set business phone and email so the empty state shows contact info.
	cfgPath := filepath.Join(env.dataDir, "config.toml")
	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	withContact := strings.Replace(string(rawCfg),
		"time_zone = \"America/New_York\"",
		"time_zone = \"America/New_York\"\nphone = \"555-0199\"\nemail = \"help@example.com\"",
		1,
	)
	if err := os.WriteFile(cfgPath, []byte(withContact), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := env.get("/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "Choose a service to see open times.") {
		t.Error("empty index should not show 'Choose a service to see open times.'")
	}
	for _, want := range []string{
		"No services are open for booking right now.",
		"555-0199",
		"tel:5550199",
		"mailto:help@example.com",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("empty index missing %q", want)
		}
	}
}

func TestNoInlineStylesInTemplates(t *testing.T) {
	dirs := []string{
		"templates",
		filepath.Join("..", "admin", "templates"),
	}
	checked := 0
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(p, ".html") {
				return nil
			}
			checked++
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if strings.Contains(strings.ToLower(string(data)), "style=") {
				t.Errorf("template %s contains an inline style attribute (blocked by CSP)", p)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	if checked == 0 {
		t.Fatal("checked 0 templates")
	}
}

func TestEmbeddedErrorPagesKeepEmbedMode(t *testing.T) {
	env := newTestEnv(t)
	rel, err := config.WriteLogo(env.dataDir, onePNG(t))
	if err != nil {
		t.Fatal(err)
	}
	env.appendConfig(t, "[brand]\nlogo = \""+rel+"\"\n")

	// Normal 404 has the brand header, footer, and "See all services" link.
	plain := env.get("/does-not-exist")
	if plain.Code != http.StatusNotFound {
		t.Fatalf("GET /does-not-exist status = %d, want 404", plain.Code)
	}
	plainBody := plain.Body.String()
	for _, want := range []string{"brand-bar", "Scheduled with penciled", "See all services"} {
		if !strings.Contains(plainBody, want) {
			t.Errorf("non-embed 404 missing %q", want)
		}
	}

	// Embedded 404 keeps embed mode: no header, no footer, no link out of frame.
	emb := env.get("/does-not-exist?embed=1")
	if emb.Code != http.StatusNotFound {
		t.Fatalf("GET /does-not-exist?embed=1 status = %d, want 404", emb.Code)
	}
	embBody := emb.Body.String()
	if !strings.Contains(embBody, `<body class="embed">`) {
		t.Error("embedded 404 missing <body class=\"embed\">")
	}
	for _, gone := range []string{"<header", "brand-bar", "Scheduled with penciled", "See all services"} {
		if strings.Contains(embBody, gone) {
			t.Errorf("embedded 404 should not contain %q", gone)
		}
	}
}

func TestVisitorTimeZoneScriptAndSelect(t *testing.T) {
	env := newTestEnv(t)

	// Meeting picker without ?tz= includes tz.js served from /static/<hash>/tz.js.
	rec := env.get("/intro-call")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /intro-call status = %d", rec.Code)
	}
	body := rec.Body.String()
	tzScriptPath := env.srv.AssetPath("tz.js")
	if !strings.Contains(body, `src="`+tzScriptPath+`"`) {
		t.Errorf("meeting picker without ?tz= missing script %q", tzScriptPath)
	}
	if !strings.Contains(body, `data-tz="America/New_York"`) {
		t.Error("meeting picker missing data-tz attribute")
	}
	if !strings.Contains(body, `<optgroup label="Common time zones">`) {
		t.Error("picker time zone select missing Common time zones optgroup")
	}
	if !strings.Contains(body, `<option value="America/New_York" selected>Eastern Time (New York)</option>`) {
		t.Error("picker time zone select missing friendly label with IANA value")
	}

	// Serving tz.js works under CSP.
	jsRec := env.get(tzScriptPath)
	if jsRec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d", tzScriptPath, jsRec.Code)
	}
	if !strings.Contains(jsRec.Body.String(), "Intl.DateTimeFormat") {
		t.Error("tz.js missing Intl.DateTimeFormat detection")
	}

	// With ?tz= already set, tz.js is omitted.
	withTZ := env.get("/intro-call?tz=Europe/London").Body.String()
	if strings.Contains(withTZ, "tz.js") {
		t.Error("meeting picker with ?tz= should not emit tz.js")
	}

	// Visits do not emit tz.js.
	visitEnv := newEnvFrom(t, "service")
	visitBody := visitEnv.get("/service-visit?postal=32101").Body.String()
	if strings.Contains(visitBody, "tz.js") {
		t.Error("visit picker should not emit tz.js")
	}
}

func TestCSSPolishRulesPresent(t *testing.T) {
	penciledCSS, err := os.ReadFile(filepath.Join("static", "penciled.css"))
	if err != nil {
		t.Fatal(err)
	}
	adminCSS, err := os.ReadFile(filepath.Join("static", "admin.css"))
	if err != nil {
		t.Fatal(err)
	}
	p := string(penciledCSS)
	a := string(adminCSS)

	for _, want := range []string{
		"min-width: 0;",
		"border-color: var(--brand);",
		"@media (pointer: coarse)",
		".button--small,",
		".month__nav .button",
		"min-height: 44px;",
		".notice,",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("penciled.css missing %q", want)
		}
	}
	for _, want := range []string{
		".crew-filter",
		".crew-group",
		".crew-group__head",
		"@media (pointer: coarse)",
	} {
		if !strings.Contains(a, want) {
			t.Errorf("admin.css missing %q", want)
		}
	}
}
