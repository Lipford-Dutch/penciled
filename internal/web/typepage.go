package web

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

type formValues struct {
	Start          string
	Name           string
	Email          string
	Phone          string
	Meeting        string // the chosen meeting method, when several are offered
	Note           string
	Street         string
	City           string
	PostalCode     string
	IdempotencyKey string
	Answers        map[string]string // intake answers by question id
}

func newIdempotencyKey() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

// webIdempotencyKey namespaces a booking form's idempotency key. The form
// field is visitor-controlled and the keys share one table with the API's
// ("api:..."), so without the prefix a visitor who could compute an API key
// would replay that booking and be redirected to its secret /b/<token> page.
func webIdempotencyKey(key string) string {
	if key == "" {
		return ""
	}
	return "web:" + key
}

type pickerPageData struct {
	chrome
	Title        string
	BusinessName string
	EventType    *config.EventType
	IsWindow     bool
	WindowLabel  string
	LengthLabel  string
	Picker       pickerView
	ShowZone     bool // offer the time zone switcher (meetings only)
	DetectZone   bool // include tz.js when no ?tz= was given on GET
	Form         formValues
	FieldErrors  map[string]string
	BannerError  string
	ErrorLinks   []errorLink
	Questions    []questionView
	Carry        []hiddenField // embed flag and prefilled details kept by GET forms
	CutoffNote   string        // when online changes close, "" without a cutoff
	Meeting      meetingForm   // how the customer would like to meet
	Phone        string
	PhoneURI     template.URL
	Email        string

	// A visit asks for the postal code first; the picker shows once it is
	// in the service area.
	NeedsAddress bool
	Postal       string // the checked postal code
	PostalError  string
	Outside      string // the owner's message for a code outside the area
	ShowPicker   bool
	Day          string // the day shown, carried while the postal code is checked
	Typed        bool   // the visitor has filled in some of the form already
	CheckedCode  string // what the postal code field was when the times were worked out
}

// loadEnabledType loads an enabled event type, or answers the request with
// a not-found or error page and returns false.
func (s *Server) loadEnabledType(w http.ResponseWriter, r *http.Request) (*config.Config, *config.EventType, bool) {
	slug := r.PathValue("slug")
	cfg, et, err := config.LoadType(s.svc.DataDir, slug)
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			s.handleNotFound(w, r)
			return nil, nil, false
		}
		s.logf("web: load type %q: %v", slug, err)
		s.renderError(w, r, http.StatusInternalServerError, "", "Something went wrong", "Please try again in a moment.")
		return nil, nil, false
	}
	if et.Archived {
		s.renderError(w, r, http.StatusGone, cfg.Business.Name, "Service no longer available", "This service is no longer available for booking.")
		return nil, nil, false
	}
	if !et.Enabled {
		s.handleNotFound(w, r)
		return nil, nil, false
	}
	return cfg, et, true
}

func (s *Server) handleEventTypeGet(w http.ResponseWriter, r *http.Request) {
	cfg, et, ok := s.loadEnabledType(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	postal := strings.TrimSpace(q.Get("postal"))
	if len(postal) > maxPostalLen || hasControl(postal) {
		postal = ""
	}
	// Plain prefill from the link (?name=&email=&phone=): it fills in the
	// form and is never booked without the visitor confirming.
	pf := readPrefill(q)
	fv := formValues{Name: pf.Name, Email: pf.Email}
	if et.NeedsAddress || offersWeCall(et.MeetingsFor(cfg.Business)) {
		fv.Phone = pf.Phone
	}
	carry := pf.carry(isEmbed(r), et.NeedsAddress)
	s.renderPicker(w, r, http.StatusOK, cfg, et, q.Get("tz"), q.Get("day"), q.Get("month"), postal, fv, nil, "", carry)
}

func (s *Server) handleEventTypePost(w http.ResponseWriter, r *http.Request) {
	cfg, et, ok := s.loadEnabledType(w, r)
	if !ok {
		return
	}
	if !s.parseBody(w, r, cfg.Business.Name) {
		return
	}

	tz, loc := pickerZone(et, strings.TrimSpace(r.FormValue("tz")))
	fv := formValues{
		Start:          strings.TrimSpace(r.FormValue("start")),
		Name:           strings.TrimSpace(r.FormValue("name")),
		Email:          strings.TrimSpace(r.FormValue("email")),
		Note:           strings.TrimSpace(r.FormValue("note")),
		IdempotencyKey: strings.TrimSpace(r.FormValue("idempotency_key")),
		Answers:        readAnswers(r, et.Questions),
	}
	offered := et.MeetingsFor(cfg.Business)
	if len(offered) > 1 {
		fv.Meeting = strings.TrimSpace(r.FormValue("meeting"))
	}
	if offersWeCall(offered) {
		fv.Phone = strings.TrimSpace(r.FormValue("phone"))
	}
	if et.NeedsAddress {
		fv.Phone = strings.TrimSpace(r.FormValue("phone"))
		fv.Street = strings.TrimSpace(r.FormValue("street"))
		fv.City = strings.TrimSpace(r.FormValue("city"))
		fv.PostalCode = strings.TrimSpace(r.FormValue("postal_code"))
	}
	dayParam := strings.TrimSpace(r.FormValue("day"))
	retry := func(status int, errs map[string]string, banner string) {
		s.renderPicker(w, r, status, cfg, et, tz, dayParam, "", fv.PostalCode, fv, errs, banner, prefill{}.carry(isEmbed(r), false))
	}

	// Honeypot field: real visitors never fill this hidden input.
	if strings.TrimSpace(r.FormValue("website")) != "" {
		retry(http.StatusBadRequest, nil, "We could not process your booking. Please try again.")
		return
	}

	startTime, fieldErrs := validateBookingForm(fv, et.NeedsAddress, et.Questions)
	checkMeetingForm(offered, fv, fieldErrs)
	if !startTime.IsZero() {
		dayParam = startTime.In(loc).Format("2006-01-02")
	}
	// The postal code decides which times are open, so a new one means
	// showing the times again, with everything typed so far, not booking.
	if et.NeedsAddress {
		checked, sent := r.PostForm["checked_postal"]
		changed := sent && config.NormalizePostal(checked[0]) != config.NormalizePostal(fv.PostalCode)
		if r.PostForm.Get("action") == "check_postal" {
			retry(http.StatusOK, nil, "")
			return
		}
		if changed {
			retry(http.StatusOK, nil, "You changed your postal code. Check the time below, then confirm again.")
			return
		}
	}

	if len(fieldErrs) > 0 {
		retry(http.StatusBadRequest, fieldErrs, "Check these fields and try again.")
		return
	}

	now := s.now()
	allowed, retryAfter, refund := s.limiter.Reserve(r, cfg.Server.TrustedProxies, cfg.Server.MaxBookingsPerIP, now)
	if !allowed {
		secs := int(math.Ceil(retryAfter.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		retry(http.StatusTooManyRequests, nil, "Too many booking requests from your address. Please wait a while and try again.")
		return
	}

	b, err := s.svc.Book(r.Context(), booking.Request{
		Type:                et.Slug,
		Start:               startTime,
		Name:                fv.Name,
		Email:               fv.Email,
		Phone:               fv.Phone,
		Meeting:             fv.Meeting,
		TimeZone:            tz,
		Note:                fv.Note,
		Street:              fv.Street,
		City:                fv.City,
		PostalCode:          fv.PostalCode,
		Answers:             fv.Answers,
		IdempotencyKey:      webIdempotencyKey(fv.IdempotencyKey),
		MaxUpcomingPerEmail: cfg.Server.MaxUpcomingPerEmail,
	}, now)
	if err != nil {
		paused := s.paused(w, r, cfg.Business.Name, "book "+et.Slug, err)
		refund()
		if paused {
			return
		}
		var ve *booking.ValidationError
		switch {
		case errors.Is(err, booking.ErrOutsideArea):
			retry(http.StatusOK, nil, "") // the page shows the owner's message
		case errors.Is(err, booking.ErrSlotTaken):
			retry(http.StatusConflict, nil, takenMessage(et.Kind))
		case errors.Is(err, booking.ErrTooManyBookings):
			retry(http.StatusTooManyRequests, nil, "You already have the maximum number of upcoming bookings for this email address.")
		case errors.As(err, &ve):
			retry(http.StatusBadRequest, map[string]string{ve.Field: ve.Msg}, "Check these fields and try again.")
		default:
			s.logf("web: book %q: %v", et.Slug, err)
			s.renderError(w, r, http.StatusInternalServerError, cfg.Business.Name, "Something went wrong", "We could not save your booking. Please try again.")
		}
		return
	}

	http.Redirect(w, r, withEmbed("/b/"+b.RescheduleToken, isEmbed(r)), http.StatusSeeOther)
}

func (s *Server) renderPicker(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	cfg *config.Config,
	et *config.EventType,
	reqTZ, dayParam, monthParam, postal string,
	fv formValues,
	fieldErrs map[string]string,
	bannerErr string,
	carry url.Values,
) {
	if fv.IdempotencyKey == "" {
		fv.IdempotencyKey = newIdempotencyKey()
	}
	now := s.now()
	tz, loc := pickerZone(et, reqTZ)
	data := pickerPageData{
		Title:        et.Name + " — " + cfg.Business.Name,
		BusinessName: cfg.Business.Name,
		EventType:    et,
		IsWindow:     et.Kind == "window",
		WindowLabel:  windowLabel(et),
		LengthLabel:  formatDuration(et.Length),
		Form:         fv,
		FieldErrors:  fieldErrs,
		BannerError:  bannerErr,
		NeedsAddress: et.NeedsAddress,
		Postal:       postal,
		ShowZone:     !et.NeedsAddress,
		DetectZone:   !et.NeedsAddress && reqTZ == "" && r.Method == http.MethodGet,
		ErrorLinks:   errorLinks(fieldErrs, et.Questions),
		Questions:    questionViews(et.Questions, fv.Answers, fieldErrs),
		Typed:        fv.Name+fv.Email+fv.Phone+fv.Street+fv.City+fv.Note != "" || typedAnswers(fv.Answers),
		Carry:        hiddenFields(carry),
		CutoffNote:   cutoffNote(et),
		Meeting:      newMeetingForm(et.MeetingsFor(cfg.Business), fv.Meeting),
		Phone:        cfg.Business.Phone,
		PhoneURI:     template.URL(config.PhoneURI(cfg.Business.Phone)),
		Email:        cfg.Business.Email,
		Day:          dayParam,
		CheckedCode:  postal,
		ShowPicker:   !et.NeedsAddress || postal != "",
	}
	if len(data.ErrorLinks) == 1 && data.ErrorLinks[0].Href == "" {
		data.BannerError = data.ErrorLinks[0].Msg
		data.ErrorLinks = nil
	}
	if bannerErr != "" {
		data.Title = "Error: " + data.Title
	}
	if !et.NeedsAddress {
		postal = ""
	}
	if data.ShowPicker {
		to := now.Add(time.Duration(et.HowFarAhead+2) * 24 * time.Hour)
		open, err := s.svc.OpenFor(r.Context(), et.Slug, postal, now, to, now)
		var oa *booking.OutsideAreaError
		var ve *booking.ValidationError
		switch {
		case s.paused(w, r, cfg.Business.Name, "open slots "+et.Slug, err):
			return
		case errors.As(err, &oa):
			data.Outside, data.ShowPicker = oa.Message, false
		case errors.As(err, &ve):
			if len(fieldErrs) == 0 {
				data.Title = "Error: " + et.Name + " — " + cfg.Business.Name
			}
			data.PostalError, data.ShowPicker = "Enter a postal code (letters and digits).", false
		case err != nil:
			s.logf("web: open slots %q: %v", et.Slug, err)
			s.renderError(w, r, http.StatusInternalServerError, cfg.Business.Name, "Something went wrong", "Please try again in a moment.")
			return
		}
		data.Picker = buildPicker(et, open, pickerParams{
			BasePath:      "/" + et.Slug,
			DayParam:      dayParam,
			MonthParam:    monthParam,
			SelectedStart: fv.Start,
			Postal:        postal,
			Extra:         carry,
			Zone:          tz,
			Loc:           loc,
			TimeFormat:    cfg.Business.TimeFormat,
			Now:           now,
		})
	}
	if data.Outside != "" || data.PostalError != "" {
		// The page is only about the postal code now.
		if bannerErr != "" && data.Outside != "" {
			data.Title = et.Name + " — " + cfg.Business.Name
		}
		data.BannerError, data.ErrorLinks = "", nil
	} else if !data.ShowPicker {
		data.ErrorLinks = errorLinks(map[string]string{"postal_code": fieldErrs["postal_code"]}, nil)
	}
	if data.Form.PostalCode == "" {
		data.Form.PostalCode = postal
	}
	s.render(w, r, status, "picker.html", &data)
}

// typedAnswers reports whether any intake question has been answered (a
// ticked box counts; an unticked one is the default).
func typedAnswers(answers map[string]string) bool {
	for _, v := range answers {
		if v != "" && v != booking.AnswerNo {
			return true
		}
	}
	return false
}
