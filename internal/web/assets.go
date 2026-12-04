package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strings"
)

//go:embed static templates
var embeddedFS embed.FS

type assets struct {
	hash      string
	staticFS  fs.FS
	icons     map[string]template.HTML
	templates map[string]*template.Template
}

func loadAssets() (*assets, error) {
	staticFS, err := fs.Sub(embeddedFS, "static")
	if err != nil {
		return nil, fmt.Errorf("sub static: %w", err)
	}
	hash, err := hashFS(staticFS)
	if err != nil {
		return nil, fmt.Errorf("hash static: %w", err)
	}
	icons, err := loadIcons(staticFS)
	if err != nil {
		return nil, fmt.Errorf("load icons: %w", err)
	}
	a := &assets{
		hash:      hash,
		staticFS:  staticFS,
		icons:     icons,
		templates: make(map[string]*template.Template),
	}
	funcs := template.FuncMap{
		"icon": func(name string) template.HTML {
			return a.icons[name]
		},
		"iconSm": func(name string) template.HTML {
			raw := string(a.icons[name])
			return template.HTML(strings.Replace(raw, `class="icon"`, `class="icon icon--sm"`, 1))
		},
		"asset": func(p string) string {
			return "/static/" + a.hash + "/" + strings.TrimPrefix(p, "/")
		},
	}
	// Public pages share layout.html; the owner's day sheet is a page of its
	// own that defines "layout.html" itself.
	pages := map[string][]string{
		"index.html":   {"templates/layout.html", "templates/index.html"},
		"picker.html":  {"templates/layout.html", "templates/picker.html"},
		"booking.html": {"templates/layout.html", "templates/booking.html"},
		"error.html":   {"templates/layout.html", "templates/error.html"},
		"day.html":     {"templates/day.html"},
	}
	for page, files := range pages {
		tmpl, err := template.New("layout.html").Funcs(funcs).ParseFS(embeddedFS, files...)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", page, err)
		}
		a.templates[page] = tmpl
	}
	return a, nil
}

// hashFS computes a short deterministic content hash over every file in fsys.
func hashFS(fsys fs.FS) (string, error) {
	var paths []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return "", err
		}
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// loadIcons reads embedded Lucide SVGs and injects class="icon" aria-hidden="true".
// Only trusted embedded assets are converted to template.HTML; visitor input never is.
func loadIcons(staticFS fs.FS) (map[string]template.HTML, error) {
	entries, err := fs.ReadDir(staticFS, "icons")
	if err != nil {
		return nil, err
	}
	out := make(map[string]template.HTML, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".svg") {
			continue
		}
		data, err := fs.ReadFile(staticFS, path.Join("icons", e.Name()))
		if err != nil {
			return nil, err
		}
		svg := strings.TrimSpace(string(data))
		svg = strings.Replace(svg, "<svg ", `<svg class="icon" aria-hidden="true" `, 1)
		name := strings.TrimSuffix(e.Name(), ".svg")
		out[name] = template.HTML(svg)
	}
	return out, nil
}

// staticHandler serves embedded files under /static/<hash>/... with long cache headers.
func (s *Server) staticHandler() http.Handler {
	prefix := "/static/" + s.assets.hash + "/"
	fileServer := http.FileServer(http.FS(s.assets.staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, prefix) {
			s.handleNotFound(w, r)
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, prefix)
		if rel == "" || strings.HasSuffix(rel, "/") {
			s.handleNotFound(w, r)
			return
		}
		info, err := fs.Stat(s.assets.staticFS, path.Clean(rel))
		if err != nil || info.IsDir() {
			s.handleNotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		http.StripPrefix(prefix, fileServer).ServeHTTP(w, r)
	})
}
