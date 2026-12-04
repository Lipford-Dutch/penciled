package web

import (
	"bytes"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

const (
	maxFormBody = 64 << 10 // 64 KB
	maxNameLen  = 200
	maxEmailLen = 254
	maxNoteLen  = 2000
)

type indexItem struct {
	Slug        string
	Name        string
	IsWindow    bool
	WindowLabel string
	LengthLabel string
}

type indexData struct {
	Title        string
	BusinessName string
	Items        []indexItem
}

type formValues struct {
	Start string
	Name  string
	Email string
	Note  string
}

type pickerPageData struct {
	Title        string
	BusinessName string
	EventType    *config.EventType
	IsWindow     bool
	WindowLabel  string
	LengthLabel  string
	Picker       pickerView
	Form         formValues
	FieldErrors  map[string]string
	BannerError  string
}

type errorPageData struct {
	Title        string
	BusinessName string
	Heading      string
	Message      string
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	cfg, types, err := config.Load(s.svc.DataDir)
	if err != nil {
		s.logf("web: load config: %v", err)
		s.renderError(w, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}
	items := make([]indexItem, 0, len(types))
	for _, et := range types {
		if !et.Enabled {
			continue
		}
		items = append(items, indexItem{
			Slug:        et.Slug,
			Name:        et.Name,
			IsWindow:    et.Kind == "window",
			WindowLabel: windowLabel(et),
			LengthLabel: formatDuration(et.Length),
		})
	}
	s.render(w, http.StatusOK, "index.html", indexData{
		Title:        cfg.Business.Name,
		BusinessName: cfg.Business.Name,
		Items:        items,
	})
}

func (s *Server) handleEventTypeGet(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	cfg, et, err := config.LoadType(s.svc.DataDir, slug)
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			s.handleNotFound(w, r)
			return
		}
		s.logf("web: load type %q: %v", slug, err)
		s.renderError(w, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}
	if !et.Enabled {
		s.handleNotFound(w, r)
		return
	}
	q := r.URL.Query()
	s.renderPicker(w, r, http.StatusOK, cfg, et, q.Get("tz"), q.Get("day"), q.Get("month"), formValues{}, nil, "")
}

func (s *Server) handleEventTypePost(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	cfg, et, err := config.LoadType(s.svc.DataDir, slug)
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			s.handleNotFound(w, r)
			return
		}
		s.logf("web: load type %q: %v", slug, err)
		s.renderError(w, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return
	}
	if !et.Enabled {
		s.handleNotFound(w, r)
		return
	}

	if !s.parseBody(w, r, cfg.Business.Name) {
		return
	}

	tz, loc := resolveZone(strings.TrimSpace(r.FormValue("tz")), et.TimeZone)
	fv := formValues{
		Start: strings.TrimSpace(r.FormValue("start")),
		Name:  strings.TrimSpace(r.FormValue("name")),
		Email: strings.TrimSpace(r.FormValue("email")),
		Note:  strings.TrimSpace(r.FormValue("note")),
	}
	dayParam := strings.TrimSpace(r.FormValue("day"))

	startTime, fieldErrs := validateBookingForm(fv)
	if !startTime.IsZero() {
		dayParam = startTime.In(loc).Format("2006-01-02")
	}
	if len(fieldErrs) > 0 {
		s.renderPicker(w, r, http.StatusBadRequest, cfg, et, tz, dayParam, "", fv, fieldErrs, "Check the fields marked below and try again.")
		return
	}

	b, err := s.svc.Book(r.Context(), booking.Request{
		Type:     et.Slug,
		Start:    startTime,
		Name:     fv.Name,
		Email:    fv.Email,
		TimeZone: tz,
		Note:     fv.Note,
	}, s.now())
	if err != nil {
		if s.paused(w, cfg.Business.Name, "book "+slug, err) {
			return
		}
		if errors.Is(err, booking.ErrSlotTaken) {
			s.renderPicker(w, r, http.StatusConflict, cfg, et, tz, dayParam, "", fv, nil, takenMessage(et.Kind))
			return
		}
		var ve *booking.ValidationError
		if errors.As(err, &ve) {
			s.renderPicker(w, r, http.StatusBadRequest, cfg, et, tz, dayParam, "", fv, map[string]string{ve.Field: ve.Msg}, "Check the fields marked below and try again.")
			return
		}
		s.logf("web: book %q: %v", slug, err)
		s.renderError(w, http.StatusInternalServerError, cfg.Business.Name, "Something went wrong", "We could not save your booking. Please try again.")
		return
	}

	http.Redirect(w, r, "/b/"+b.RescheduleToken, http.StatusSeeOther)
}

func (s *Server) renderPicker(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	cfg *config.Config,
	et *config.EventType,
	reqTZ, dayParam, monthParam string,
	fv formValues,
	fieldErrs map[string]string,
	bannerErr string,
) {
	now := s.now()
	tz, loc := resolveZone(reqTZ, et.TimeZone)
	to := now.Add(time.Duration(et.HowFarAhead+2) * 24 * time.Hour)
	open, err := s.svc.Open(r.Context(), et.Slug, now, to, now)
	if s.paused(w, cfg.Business.Name, "open slots "+et.Slug, err) {
		return
	}
	if err != nil {
		s.logf("web: open slots %q: %v", et.Slug, err)
		s.renderError(w, http.StatusInternalServerError, cfg.Business.Name, "Something went wrong", "Please try again in a moment.")
		return
	}
	pv := buildPicker(et, open, pickerParams{
		BasePath:      "/" + et.Slug,
		DayParam:      dayParam,
		MonthParam:    monthParam,
		SelectedStart: fv.Start,
		Zone:          tz,
		Loc:           loc,
		Now:           now,
	})
	s.render(w, status, "picker.html", pickerPageData{
		Title:        et.Name + " — " + cfg.Business.Name,
		BusinessName: cfg.Business.Name,
		EventType:    et,
		IsWindow:     et.Kind == "window",
		WindowLabel:  windowLabel(et),
		LengthLabel:  formatDuration(et.Length),
		Picker:       pv,
		Form:         fv,
		FieldErrors:  fieldErrs,
		BannerError:  bannerErr,
	})
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	biz := ""
	if cfg, _, err := config.Load(s.svc.DataDir); err == nil {
		biz = cfg.Business.Name
	}
	s.renderError(w, http.StatusNotFound, biz, "Page not found", "Check the link or go back to the booking list.")
}

func (s *Server) parseBody(w http.ResponseWriter, r *http.Request, biz string) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBody)
	if err := r.ParseForm(); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			s.renderError(w, http.StatusRequestEntityTooLarge, biz, "Request too large", "Shorten your note and try again.")
			return false
		}
		s.renderError(w, http.StatusBadRequest, biz, "Could not read form", "Please go back and try again.")
		return false
	}
	return true
}

func validateBookingForm(fv formValues) (time.Time, map[string]string) {
	errs := make(map[string]string)
	var startTime time.Time
	if fv.Start == "" {
		errs["start"] = "Pick a time before confirming."
	} else {
		t, err := time.Parse(time.RFC3339, fv.Start)
		if err != nil {
			errs["start"] = "Pick a valid time from the list."
		} else {
			startTime = t.UTC()
		}
	}
	if fv.Name == "" {
		errs["name"] = "Enter your name."
	} else if len(fv.Name) > maxNameLen {
		errs["name"] = "Name must be 200 characters or fewer."
	} else if strings.IndexFunc(fv.Name, unicode.IsControl) >= 0 {
		errs["name"] = "Name must be a single line of text."
	}
	if fv.Email == "" {
		errs["email"] = "Enter your email address."
	} else if len(fv.Email) > maxEmailLen {
		errs["email"] = "Email address is too long."
	} else if a, err := mail.ParseAddress(fv.Email); err != nil || a.Address != fv.Email {
		errs["email"] = "Enter a plain email address like name@example.com."
	}
	if len(fv.Note) > maxNoteLen {
		errs["note"] = "Note must be 2000 characters or fewer."
	}
	if len(errs) == 0 {
		return startTime, nil
	}
	return startTime, errs
}

func takenMessage(kind string) string {
	if kind == "window" {
		return "That window was just taken. Pick another one below."
	}
	return "That slot was just taken. Pick another one below."
}

func (s *Server) render(w http.ResponseWriter, status int, name string, data any) {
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

func (s *Server) renderError(w http.ResponseWriter, status int, biz, heading, message string) {
	title := heading
	if biz != "" {
		title = heading + " — " + biz
	}
	s.render(w, status, "error.html", errorPageData{
		Title:        title,
		BusinessName: biz,
		Heading:      heading,
		Message:      message,
	})
}
