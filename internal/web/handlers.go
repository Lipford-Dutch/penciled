package web

import (
	"bytes"
	"errors"
	"html/template"
	"net/http"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

const (
	maxFormBody = 64 << 10 // 64 KB
	maxNameLen  = 200
	maxEmailLen = 254
	maxNoteLen  = 2000
	maxPhoneLen = 40
)

type indexItem struct {
	Href        string
	Slug        string
	Name        string
	IsWindow    bool
	WindowLabel string
	LengthLabel string
	Description string
}

type indexData struct {
	chrome
	Title        string
	BusinessName string
	Items        []indexItem
	Phone        string
	PhoneURI     template.URL
	Email        string
}

type errorPageData struct {
	chrome
	Title        string
	BusinessName string
	Heading      string
	Message      string

	// The owner's own phone and email, when config.toml has them.
	Phone    string
	PhoneURI template.URL
	Email    string
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	cfg, types, err := config.Load(s.svc.DataDir)
	if err != nil {
		s.logf("web: load config: %v", err)
		s.renderError(w, r, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}
	items := make([]indexItem, 0, len(types))
	for _, et := range types {
		if !et.Enabled || et.Archived {
			continue
		}
		items = append(items, indexItem{
			Href:        withEmbed("/"+et.Slug, isEmbed(r)),
			Slug:        et.Slug,
			Name:        et.Name,
			IsWindow:    et.Kind == "window",
			WindowLabel: windowLabel(et),
			LengthLabel: formatDuration(et.Length),
			Description: et.Description,
		})
	}
	s.render(w, r, http.StatusOK, "index.html", &indexData{
		Title:        cfg.Business.Name,
		BusinessName: cfg.Business.Name,
		Items:        items,
		Phone:        cfg.Business.Phone,
		PhoneURI:     template.URL(config.PhoneURI(cfg.Business.Phone)), // digits only
		Email:        cfg.Business.Email,
	})
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	biz := ""
	if cfg, _, err := config.Load(s.svc.DataDir); err == nil {
		biz = cfg.Business.Name
	}
	s.renderError(w, r, http.StatusNotFound, biz, "Page not found", "Check the link or go back to the booking list.")
}

func (s *Server) parseBody(w http.ResponseWriter, r *http.Request, biz string) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBody)
	if err := r.ParseForm(); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			s.renderError(w, r, http.StatusRequestEntityTooLarge, biz, "Request too large", "Shorten your note and try again.")
			return false
		}
		s.renderError(w, r, http.StatusBadRequest, biz, "Could not read form", "Please go back and try again.")
		return false
	}
	return true
}

func takenMessage(kind string) string {
	if kind == "window" {
		return "That window was just taken. Pick another one below."
	}
	return "That slot was just taken. Pick another one below."
}

// render writes a public page. Data that embeds chrome gets the owner's
// brand and, when r asks for it, the chromeless embed view; r may be nil.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, name string, data any) {
	if cd, ok := data.(chromed); ok {
		cfg, _ := config.LoadConfig(s.svc.DataDir)
		cd.setChrome(s.chromeFor(r, cfg))
	}
	tmpl := s.assets.templates[name]
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout.html", data); err != nil {
		s.logf("web: render %s: %v", name, err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, status int, biz, heading, message string) {
	title := heading
	if biz != "" {
		title = heading + " — " + biz
	}
	data := errorPageData{
		Title:        title,
		BusinessName: biz,
		Heading:      heading,
		Message:      message,
	}
	if cfg, err := config.LoadConfig(s.svc.DataDir); err == nil {
		data.Email = cfg.Business.Email
		data.Phone = cfg.Business.Phone
		data.PhoneURI = template.URL(config.PhoneURI(cfg.Business.Phone)) // digits only
	}
	s.render(w, r, status, "error.html", &data)
}
