package admin

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// embedSnippet is one ready-to-paste iframe for an enabled event type.
type embedSnippet struct {
	Name    string
	URL     string
	Snippet string
}

type brandFormData struct {
	shellData
	FileHash       string
	Accent         string
	AccentPreview  *accentPreview // the checked palette, when an accent is set and valid
	HasLogo        bool
	LogoURL        string
	EmailFooter    string
	AllowedOrigins string // one origin per line
	BaseURL        string
	Snippets       []embedSnippet
}

// accentPreview describes, in words, how an accent will look: the text
// color penciled picks for buttons and the contrast it reaches.
type accentPreview struct {
	OnBrand       string // "white" or "dark"
	ButtonRatio   string // "5.31:1"
	PageRatio     string
	LinkAdjusted  bool   // links use a darker shade to stay readable
	LinkColor     string // "#rrggbb"
	DarkModeColor string
}

func (h *Handler) handleBrandGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh, _ := config.ConfigHash(h.svc.DataDir)
	d := h.brandForm(r, cfg, fh)
	d.Accent = cfg.Brand.Accent
	d.AccentPreview = previewAccent(cfg.Brand.Accent)
	d.EmailFooter = cfg.Brand.EmailFooter
	d.AllowedOrigins = strings.Join(cfg.Embed.AllowedOrigins, "\n")
	switch r.URL.Query().Get("saved") {
	case "1":
		d.Flash = "Brand and embed settings saved."
	case "logo-removed":
		d.Flash = "Logo removed."
	}
	h.render(w, http.StatusOK, "brand.html", d)
}

func (h *Handler) brandForm(r *http.Request, cfg *config.Config, hash string) brandFormData {
	d := brandFormData{
		shellData: h.newShell(r, "Brand and embed", "settings/brand"),
		FileHash:  hash,
		BaseURL:   cfg.Server.BaseURL,
	}
	if data, _, err := config.ReadLogo(h.svc.DataDir, cfg.Brand); err == nil {
		d.HasLogo = true
		sum := sha256.Sum256(data)
		d.LogoURL = "/static/logo?v=" + hex.EncodeToString(sum[:6])
	}
	base := strings.TrimRight(cfg.Server.BaseURL, "/")
	origin := baseOrigin(cfg.Server.BaseURL)
	if types, _ := config.LoadValidTypes(h.svc.DataDir, cfg); len(types) > 0 {
		var enabled []*config.EventType
		for _, et := range types {
			if !et.Enabled || et.Archived {
				continue
			}
			enabled = append(enabled, et)
		}
		if len(enabled) > 0 {
			indexURL := base + "/?embed=1"
			d.Snippets = append(d.Snippets, embedSnippet{
				Name:    "All services",
				URL:     indexURL,
				Snippet: buildEmbedSnippet(origin, indexURL, "Book with "+cfg.Business.Name),
			})
			for _, et := range enabled {
				u := base + "/" + et.Slug + "?embed=1"
				d.Snippets = append(d.Snippets, embedSnippet{
					Name:    et.Name,
					URL:     u,
					Snippet: buildEmbedSnippet(origin, u, "Book "+et.Name+" with "+cfg.Business.Name),
				})
			}
		}
	}
	return d
}

func baseOrigin(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return strings.TrimRight(baseURL, "/")
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

func buildEmbedSnippet(origin, iframeURL, title string) string {
	return fmt.Sprintf(
		`<iframe src="%s" title="%s" style="width:100%%;height:600px;border:0;max-width:100%%" loading="lazy"></iframe>`+"\n"+
			`<script>(function(){var o="%s";window.addEventListener("message",function(e){if(e.origin!==o||!e.data||e.data.type!=="penciled:resize"||!(e.data.height>0))return;var fs=document.querySelectorAll('iframe[src^="'+o+'/"]');for(var i=0;i<fs.length;i++)if(fs[i].contentWindow===e.source)fs[i].style.height=Math.ceil(e.data.height)+"px";});})();</script>`,
		attrText(iframeURL), attrText(title), attrText(origin),
	)
}

// attrText makes s safe inside a double-quoted HTML attribute of the
// snippet the owner copies (the page itself escapes it again for display).
func attrText(s string) string {
	return strings.NewReplacer(`&`, "&amp;", `"`, "&quot;", `<`, "&lt;", `>`, "&gt;").Replace(s)
}

func previewAccent(accent string) *accentPreview {
	if accent == "" || config.CheckAccent(accent) != "" {
		return nil
	}
	p := config.AccentPalette(accent)
	on := "white"
	if p.Light.OnBrand != "#ffffff" {
		on = "dark"
	}
	return &accentPreview{
		OnBrand:       on,
		ButtonRatio:   fmt.Sprintf("%.2f:1", config.ContrastRatio(p.Light.Brand, p.Light.OnBrand)),
		PageRatio:     fmt.Sprintf("%.2f:1", config.ContrastRatio(p.Light.Brand, "#f4f6f8")),
		LinkAdjusted:  p.Light.BrandText != p.Light.Brand,
		LinkColor:     p.Light.BrandText,
		DarkModeColor: p.Dark.Brand,
	}
}

func (h *Handler) handleBrandPost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fileHash := r.FormValue("file_hash")
	d := h.brandForm(r, cfg, fileHash)
	d.Accent = strings.TrimSpace(r.FormValue("accent"))
	d.EmailFooter = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(r.FormValue("email_footer"), "\r\n", "\n"), "\r", "\n"))
	d.AllowedOrigins = strings.TrimSpace(r.FormValue("allowed_origins"))
	fail := func(status int, msg string) {
		d.Error = msg
		d.AccentPreview = previewAccent(d.Accent)
		h.render(w, status, "brand.html", d)
	}

	next := *cfg
	if r.FormValue("action") == "remove_logo" {
		next.Brand.Logo = ""
		if !h.saveBrandConfig(w, r, &next, fileHash, fail) {
			return
		}
		config.RemoveLogo(h.svc.DataDir)
		http.Redirect(w, r, "/admin/brand?saved=logo-removed", http.StatusSeeOther)
		return
	}

	if d.Accent != "" {
		accent := strings.ToLower(d.Accent)
		if !strings.HasPrefix(accent, "#") {
			accent = "#" + accent
		}
		if msg := config.CheckAccent(accent); msg != "" {
			fail(http.StatusBadRequest, "brand.accent: "+msg)
			return
		}
		d.Accent = accent
	}
	next.Brand.Accent = d.Accent
	if utf8.RuneCountInString(d.EmailFooter) > config.MaxEmailFooterRunes {
		fail(http.StatusBadRequest, fmt.Sprintf("brand.email_footer: must be at most %d characters", config.MaxEmailFooterRunes))
		return
	}
	next.Brand.EmailFooter = d.EmailFooter

	var origins []string
	for _, line := range strings.FieldsFunc(d.AllowedOrigins, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' || r == ' ' }) {
		if line = strings.TrimSpace(line); line != "" {
			origins = append(origins, line)
		}
	}
	if len(origins) > config.MaxEmbedOrigins {
		fail(http.StatusBadRequest, fmt.Sprintf("embed.allowed_origins: list at most %d sites", config.MaxEmbedOrigins))
		return
	}
	next.Embed.AllowedOrigins = nil
	for _, o := range origins {
		canon, msg := config.CanonicalOrigin(o)
		if msg != "" {
			fail(http.StatusBadRequest, fmt.Sprintf("embed.allowed_origins: %q %s", o, msg))
			return
		}
		if canon == "" {
			continue
		}
		next.Embed.AllowedOrigins = append(next.Embed.AllowedOrigins, canon)
	}

	// A new logo is checked by its bytes before anything is written.
	var logo []byte
	if r.MultipartForm != nil {
		if fhs := r.MultipartForm.File["logo"]; len(fhs) > 0 && fhs[0].Size > 0 {
			f, err := fhs[0].Open()
			if err != nil {
				fail(http.StatusBadRequest, "logo: could not read the file. Try again.")
				return
			}
			logo, err = io.ReadAll(io.LimitReader(f, config.MaxLogoBytes+1))
			_ = f.Close()
			if err != nil {
				fail(http.StatusBadRequest, "logo: could not read the file. Try again.")
				return
			}
			ct, err := config.SniffLogo(logo)
			if err != nil {
				fail(http.StatusBadRequest, "logo: choose a PNG, JPEG or WebP image of at most 256 KB (SVG is not accepted).")
				return
			}
			next.Brand.Logo = config.LogoFiles[ct]
		}
	}
	if logo != nil {
		if cur, _ := config.ConfigHash(h.svc.DataDir); fileHash != "" && cur != fileHash {
			fail(http.StatusConflict, "These settings changed since you opened this page. Reload the page and save again.")
			return
		}
		// Validate the whole config before the file lands, so a bad accent
		// or origin never leaves a logo behind that config.toml does not name.
		if err := config.ValidateConfig(h.svc.DataDir, &next); err != nil {
			fail(http.StatusBadRequest, err.Error())
			return
		}
		if _, err := config.WriteLogo(h.svc.DataDir, logo); err != nil {
			h.logf("admin: write logo: %v", err)
			fail(http.StatusInternalServerError, "logo: could not save the file.")
			return
		}
	}
	if !h.saveBrandConfig(w, r, &next, fileHash, fail) {
		return
	}
	http.Redirect(w, r, "/admin/brand?saved=1", http.StatusSeeOther)
}

func (h *Handler) saveBrandConfig(w http.ResponseWriter, r *http.Request, next *config.Config, fileHash string, fail func(int, string)) bool {
	_, err := config.SaveConfig(h.svc.DataDir, next, fileHash)
	if errors.Is(err, config.ErrStale) {
		fail(http.StatusConflict, "These settings changed since you opened this page. Reload the page and save again.")
		return false
	}
	if err != nil {
		fail(http.StatusBadRequest, err.Error())
		return false
	}
	return true
}
