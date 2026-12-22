package admin

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/tz"
)

type typesListItem struct {
	Slug         string
	Name         string
	Kind         string
	KindLabel    string
	LengthLabel  string
	Enabled      bool
	Archived     bool
	BookingCount int
	NeedsAddress bool
	FilePath     string
	PublicPath   string
	FileHash     string
	RulesLine    string
}

type typesListData struct {
	shellData
	Types             []typesListItem
	Archived          []typesListItem
	ShowArchived      bool
	ArchivedCount     int
	ConfirmDeleteSlug string
	ConfirmDeleteName string
}

func (h *Handler) handleTypesList(w http.ResponseWriter, r *http.Request) {
	d := typesListData{
		shellData:    h.newShell(r, "Services", "services"),
		ShowArchived: r.URL.Query().Get("archived") == "1",
	}
	if r.URL.Query().Get("saved") == "1" {
		d.Flash = "Service saved."
	}
	switch r.URL.Query().Get("flash") {
	case "archived":
		d.Flash = "Service archived. Existing appointments are kept, and its booking link now says it is no longer available."
	case "restored":
		d.Flash = "Service restored."
	case "deleted":
		d.Flash = "Service deleted."
	}
	switch r.URL.Query().Get("err") {
	case "stale":
		d.Error = "That service changed since you loaded this page. Reloaded with the latest state; try again."
	case "save_failed":
		d.Error = "Could not update that service. Open it to check for errors."
	}
	_, types, err := config.Load(h.svc.DataDir)
	if err != nil {
		h.setConfigError(&d.shellData, err)
		h.render(w, http.StatusOK, "types.html", d)
		return
	}
	confirmDelete := strings.TrimSpace(r.URL.Query().Get("delete"))
	for _, et := range types {
		fh, _ := config.EventTypeHash(h.svc.DataDir, et.Slug)
		bCount := 0
		if h.svc != nil && h.svc.Store != nil {
			bCount, _ = h.svc.Store.BookingCountForType(r.Context(), et.Slug)
		}
		kindLabel := "Exact times"
		if et.Kind == "window" {
			kindLabel = fmt.Sprintf("Arrival windows (%d)", len(et.Windows))
		}
		facts := []string{
			kindLabel,
			config.FormatDuration(et.Length),
			fmt.Sprintf("%dd ahead", et.HowFarAhead),
		}
		if et.NeedsAddress {
			facts = append(facts, "Visit (address)")
		}
		if et.DailyCap > 0 {
			facts = append(facts, fmt.Sprintf("Cap %d/day", et.DailyCap))
		}
		item := typesListItem{
			Slug:         et.Slug,
			Name:         et.Name,
			Kind:         et.Kind,
			KindLabel:    kindLabel,
			LengthLabel:  config.FormatDuration(et.Length),
			Enabled:      et.Enabled,
			Archived:     et.Archived,
			BookingCount: bCount,
			NeedsAddress: et.NeedsAddress,
			FilePath:     "types/" + et.Slug + ".toml",
			PublicPath:   "/" + et.Slug,
			FileHash:     fh,
			RulesLine:    strings.Join(facts, " · "),
		}
		if et.Slug == confirmDelete && bCount == 0 {
			d.ConfirmDeleteSlug = et.Slug
			d.ConfirmDeleteName = et.Name
		}
		if et.Archived {
			d.Archived = append(d.Archived, item)
		} else {
			d.Types = append(d.Types, item)
		}
	}
	d.ArchivedCount = len(d.Archived)
	h.render(w, http.StatusOK, "types.html", d)
}

type dayHoursRow struct {
	Key   string
	Label string
	Value string
}

type windowFormRow struct {
	Start    string
	End      string
	Capacity string
	Days     string
}

// questionFormRow is one intake question row on the event-type form. The
// form always shows config.MaxQuestions rows; a row without a label is no
// question.
type questionFormRow struct {
	Index    int
	ID       string
	Label    string
	Kind     string
	Required bool
	Options  string // one per line
}

// questionRows pads qs to config.MaxQuestions rows for the form.
func questionRows(qs []config.Question) []questionFormRow {
	rows := make([]questionFormRow, config.MaxQuestions)
	for i := range rows {
		rows[i] = questionFormRow{Index: i, Kind: config.QuestionText}
		if i < len(qs) {
			q := qs[i]
			rows[i] = questionFormRow{Index: i, ID: q.ID, Label: q.Label, Kind: q.Kind, Required: q.Required, Options: strings.Join(q.Options, "\n")}
		}
	}
	return rows
}

// parseQuestionRows reads the question rows of a submitted form.
func parseQuestionRows(r *http.Request) []questionFormRow {
	required := map[string]bool{}
	for _, v := range r.Form["q_required"] {
		required[v] = true
	}
	rows := make([]questionFormRow, config.MaxQuestions)
	for i := range rows {
		idx := strconv.Itoa(i)
		rows[i] = questionFormRow{
			Index:    i,
			ID:       strings.TrimSpace(sliceAt(r.Form["q_id"], i)),
			Label:    strings.Join(strings.Fields(sliceAt(r.Form["q_label"], i)), " "),
			Kind:     strings.TrimSpace(sliceAt(r.Form["q_kind"], i)),
			Required: required[idx],
			Options:  strings.TrimSpace(sliceAt(r.Form["q_options"], i)),
		}
		if rows[i].Kind == "" {
			rows[i].Kind = config.QuestionText
		}
	}
	return rows
}

// buildQuestions turns the form rows into questions. Rows with no label are
// dropped; a new question gets an id made from its label.
func buildQuestions(rows []questionFormRow) ([]config.Question, string) {
	taken := map[string]bool{}
	for _, row := range rows {
		if row.Label != "" && row.ID != "" {
			taken[row.ID] = true
		}
	}
	var out []config.Question
	for i, row := range rows {
		if row.Label == "" {
			continue
		}
		q := config.Question{ID: row.ID, Label: row.Label, Kind: row.Kind, Required: row.Required}
		if q.ID == "" {
			q.ID = config.QuestionID(row.Label, taken)
			taken[q.ID] = true
		}
		if !config.ValidQuestionID(q.ID) {
			return nil, fmt.Sprintf("question %d: the key may use a-z, 0-9, - and _ and be at most %d characters", i+1, config.MaxQuestionID)
		}
		switch q.Kind {
		case config.QuestionText, config.QuestionCheckbox:
		case config.QuestionChoice:
			for _, line := range strings.Split(row.Options, "\n") {
				if o := strings.TrimSpace(line); o != "" {
					q.Options = append(q.Options, o)
				}
			}
			if len(q.Options) < config.MinChoiceOptions || len(q.Options) > config.MaxChoiceOptions {
				return nil, fmt.Sprintf("question %d: a choice needs %d to %d options, one per line", i+1, config.MinChoiceOptions, config.MaxChoiceOptions)
			}
		default:
			return nil, fmt.Sprintf("question %d: choose text, choice or checkbox", i+1)
		}
		out = append(out, q)
	}
	return out, ""
}

type durationField struct {
	Val  string
	Unit string // "m", "h", "d"
}

func durationFieldFrom(d time.Duration) durationField {
	n, u := config.SplitDuration(d)
	return durationField{Val: strconv.Itoa(n), Unit: u}
}

type typeFormData struct {
	shellData
	IsNew         bool
	Slug          string
	FilePath      string
	FileHash      string
	ActionURL     string
	Name          string
	Description   string
	Kind          string
	Length        durationField
	Step          durationField
	BufferBefore  durationField
	BufferAfter   durationField
	MinimumNotice durationField
	HowFarAhead   string
	CancelCutoff  durationField
	DailyCap      string
	TimeZone      string
	TimeFormat    string
	DefaultTZ     string
	Zones         []tz.Group
	Enabled       bool
	Archived      bool
	BookingCount  int
	ConfirmDelete bool
	NeedsAddress  bool // "At your address" is checked
	Meeting       meetingFormData
	TravelBuffer  durationField
	Hours         []dayHoursRow
	Windows       []windowFormRow
	Reminders     string // lead times, comma separated: "24h, 2h"
	Questions     []questionFormRow
	AllCrews      []config.Crew
	SelectedCrews []string
	StaleConflict bool
	CurrentOnDisk string
}

var adminWeekdays = []struct {
	key   string
	label string
	wd    time.Weekday
}{
	{"mon", "Monday", time.Monday},
	{"tue", "Tuesday", time.Tuesday},
	{"wed", "Wednesday", time.Wednesday},
	{"thu", "Thursday", time.Thursday},
	{"fri", "Friday", time.Friday},
	{"sat", "Saturday", time.Saturday},
	{"sun", "Sunday", time.Sunday},
}

func (h *Handler) handleTypeNewGet(w http.ResponseWriter, r *http.Request) {
	cfg, _ := config.LoadConfig(h.svc.DataDir)
	defTZ := "America/New_York"
	tf := config.TimeFormat12h
	if cfg != nil {
		if cfg.Business.TimeZone != "" {
			defTZ = cfg.Business.TimeZone
		}
		if cfg.Business.TimeFormat != "" {
			tf = cfg.Business.TimeFormat
		}
	}
	d := typeFormData{
		shellData:     h.newShell(r, "New service", "services"),
		IsNew:         true,
		FilePath:      "types/<slug>.toml",
		ActionURL:     "/admin/event-types",
		Kind:          "window",
		Length:        durationField{Val: "1", Unit: config.UnitHours},
		Step:          durationField{Val: "", Unit: config.UnitMinutes},
		BufferBefore:  durationField{Val: "0", Unit: config.UnitMinutes},
		BufferAfter:   durationField{Val: "0", Unit: config.UnitMinutes},
		MinimumNotice: durationField{Val: "24", Unit: config.UnitHours},
		HowFarAhead:   "21",
		CancelCutoff:  durationField{Val: "0", Unit: config.UnitMinutes},
		DailyCap:      "0",
		TimeFormat:    tf,
		DefaultTZ:     tz.Label(defTZ),
		Zones:         tz.Groups(defTZ),
		Enabled:       true,
		TravelBuffer:  durationField{Val: "30", Unit: config.UnitMinutes},
		Hours:         hoursToRowsForFormat(defaultWeekdayHours(), tf),
		Windows: []windowFormRow{
			{Start: config.FormatTimeOfDayClock(8*60, tf), End: config.FormatTimeOfDayClock(10*60, tf), Capacity: "2"},
			{Start: config.FormatTimeOfDayClock(13*60, tf), End: config.FormatTimeOfDayClock(15*60, tf), Capacity: "2"},
		},
		Questions: questionRows(nil),
	}
	// A new service is a visit where visits are offered, otherwise a call.
	d.Meeting.Methods = []string{config.MethodWeCall}
	if cfg != nil {
		d.AllCrews = cfg.Crews
		d.Meeting.BizOffice, d.Meeting.BizPhone = cfg.Business.Office, cfg.Business.Phone
	}
	if cfg == nil || cfg.Business.ShowsVisits() {
		d.Meeting.Methods, d.NeedsAddress = []string{config.MethodAddress}, true
	}
	d.Meeting.GoogleMeetReady, d.Meeting.GoogleMeetHint = googleMeetReady(h.svc.DataDir, cfg)
	h.render(w, http.StatusOK, "type_form.html", d)
}

func (h *Handler) handleTypeEditGet(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	cfg, et, err := config.LoadType(h.svc.DataDir, slug)
	if errors.Is(err, config.ErrNotFound) {
		h.renderAuthError(w, http.StatusNotFound, "Service not found", "No service with that link name exists.")
		return
	}
	if err != nil {
		h.logf("admin: load type %q: %v", slug, err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load service", "Please try again.")
		return
	}
	fh, _ := config.EventTypeHash(h.svc.DataDir, slug)
	d := eventTypeToForm(h.newShell(r, "Edit "+et.Name, "services"), cfg, et, fh)
	d.Meeting.GoogleMeetReady, d.Meeting.GoogleMeetHint = googleMeetReady(h.svc.DataDir, cfg)
	if d.Meeting.Has(config.MethodGoogleMeet) && !d.Meeting.GoogleMeetReady && d.Meeting.Problem == "" {
		d.Meeting.Problem = d.Meeting.GoogleMeetHint
	}
	if h.svc != nil && h.svc.Store != nil {
		d.BookingCount, _ = h.svc.Store.BookingCountForType(r.Context(), slug)
	}
	if d.BookingCount == 0 && r.URL.Query().Get("action") == "delete" {
		d.ConfirmDelete = true
	}
	if r.URL.Query().Get("saved") == "1" {
		d.Flash = "Service saved."
	}
	if r.URL.Query().Get("err") == "has_bookings" {
		d.Error = "This service has existing appointments and cannot be deleted. Archive it instead."
	}
	h.render(w, http.StatusOK, "type_form.html", d)
}

func (h *Handler) handleTypeCreatePost(w http.ResponseWriter, r *http.Request) {
	h.saveTypePost(w, r, true, "")
}

func (h *Handler) handleTypeEditPost(w http.ResponseWriter, r *http.Request) {
	h.saveTypePost(w, r, false, r.PathValue("slug"))
}

func (h *Handler) saveTypePost(w http.ResponseWriter, r *http.Request, isNew bool, slug string) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	d := parseTypeForm(r, h.newShell(r, "Service", "services"), cfg, isNew, slug)
	d.Meeting.GoogleMeetReady, d.Meeting.GoogleMeetHint = googleMeetReady(h.svc.DataDir, cfg)

	// No-JS "Add another window" button: append an empty row and re-render.
	if r.FormValue("action") == "add_window" {
		d.Windows = append(d.Windows, windowFormRow{Capacity: "1"})
		h.render(w, http.StatusOK, "type_form.html", d)
		return
	}

	et := buildEventTypeFromForm(&d, cfg, isNew, h.svc.DataDir)
	if et == nil {
		if !isNew && h.svc != nil && h.svc.Store != nil {
			d.BookingCount, _ = h.svc.Store.BookingCountForType(r.Context(), slug)
		}
		h.render(w, http.StatusBadRequest, "type_form.html", d)
		return
	}
	if !isNew {
		if _, curET, lerr := config.LoadType(h.svc.DataDir, slug); lerr == nil {
			et.Archived = curET.Archived
		}
	}

	expectedHash := d.FileHash
	if isNew {
		expectedHash = ""
	}
	_, err = config.SaveEventType(h.svc.DataDir, et, expectedHash)
	if errors.Is(err, config.ErrStale) {
		freshHash, _ := config.EventTypeHash(h.svc.DataDir, et.Slug)
		d.FileHash = freshHash
		d.StaleConflict = true
		if _, curET, lerr := config.LoadType(h.svc.DataDir, et.Slug); lerr == nil {
			d.CurrentOnDisk = string(config.FormatEventType(curET, cfg.Business.TimeZone))
		}
		d.Error = "This service changed since you opened the form. Review the current settings below and save again to overwrite them."
		h.render(w, http.StatusConflict, "type_form.html", d)
		return
	}
	if err != nil {
		h.setConfigError(&d.shellData, err)
		if !isNew && h.svc != nil && h.svc.Store != nil {
			d.BookingCount, _ = h.svc.Store.BookingCountForType(r.Context(), slug)
		}
		h.render(w, http.StatusBadRequest, "type_form.html", d)
		return
	}
	http.Redirect(w, r, "/admin/event-types/"+et.Slug+"?saved=1", http.StatusSeeOther)
}

func (h *Handler) handleTypeTogglePost(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	_, et, err := config.LoadType(h.svc.DataDir, slug)
	if errors.Is(err, config.ErrNotFound) {
		h.renderAuthError(w, http.StatusNotFound, "Service not found", "No service with that link name exists.")
		return
	}
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load service", err.Error())
		return
	}
	fh := r.FormValue("file_hash")
	et.Enabled = !et.Enabled
	if _, err := config.SaveEventType(h.svc.DataDir, et, fh); err != nil {
		if errors.Is(err, config.ErrStale) {
			http.Redirect(w, r, "/admin/event-types?err=stale", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/admin/event-types?err=save_failed", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/event-types?saved=1", http.StatusSeeOther)
}

func eventTypeToForm(sh shellData, cfg *config.Config, et *config.EventType, hash string) typeFormData {
	zone := ""
	if et.TimeZone != cfg.Business.TimeZone {
		zone = et.TimeZone
	}
	tf := cfg.Business.TimeFormat
	if tf == "" {
		tf = config.TimeFormat12h
	}
	step := durationField{Val: "", Unit: config.UnitMinutes}
	if et.Kind == "exact" && et.Step > 0 && et.Step != et.Length {
		step = durationFieldFrom(et.Step)
	}
	wins := make([]windowFormRow, 0, len(et.Windows))
	for _, w := range et.Windows {
		ds := make([]string, len(w.Days))
		for i, wd := range w.Days {
			ds[i] = weekdayShort(wd)
		}
		wins = append(wins, windowFormRow{
			Start:    config.FormatTimeOfDayClock(w.Start, tf),
			End:      config.FormatTimeOfDayClock(w.End, tf),
			Capacity: strconv.Itoa(w.Capacity),
			Days:     strings.Join(ds, ","),
		})
	}
	if len(wins) == 0 && et.Kind == "window" {
		wins = append(wins, windowFormRow{Capacity: "1"})
	}
	return typeFormData{
		shellData:     sh,
		IsNew:         false,
		Slug:          et.Slug,
		FilePath:      "types/" + et.Slug + ".toml",
		FileHash:      hash,
		ActionURL:     "/admin/event-types/" + et.Slug,
		Name:          et.Name,
		Description:   et.Description,
		Kind:          et.Kind,
		Length:        durationFieldFrom(et.Length),
		Step:          step,
		BufferBefore:  durationFieldFrom(et.BufferBefore),
		BufferAfter:   durationFieldFrom(et.BufferAfter),
		MinimumNotice: durationFieldFrom(et.MinimumNotice),
		HowFarAhead:   strconv.Itoa(et.HowFarAhead),
		CancelCutoff:  durationFieldFrom(et.CancelCutoff),
		DailyCap:      strconv.Itoa(et.DailyCap),
		TimeZone:      zone,
		TimeFormat:    tf,
		DefaultTZ:     tz.Label(cfg.Business.TimeZone),
		Zones:         tz.Groups(cfg.Business.TimeZone, zone),
		Enabled:       et.Enabled,
		Archived:      et.Archived,
		NeedsAddress:  et.NeedsAddress,
		Meeting:       meetingFormFrom(cfg, et),
		TravelBuffer:  durationFieldFrom(et.TravelBuffer),
		Hours:         hoursToRowsForFormat(et.Hours, tf),
		Windows:       wins,
		Reminders:     strings.Join(config.FormatReminders(et.Reminders), ", "),
		Questions:     questionRows(et.Questions),
		AllCrews:      cfg.Crews,
		SelectedCrews: et.Crews,
	}
}

func parseDurationInput(r *http.Request, name string) durationField {
	return durationField{
		Val:  strings.TrimSpace(r.FormValue(name)),
		Unit: strings.TrimSpace(r.FormValue(name + "_unit")),
	}
}

func parseTypeForm(r *http.Request, sh shellData, cfg *config.Config, isNew bool, slug string) typeFormData {
	actionURL := "/admin/event-types"
	filePath := "types/<slug>.toml"
	if !isNew {
		actionURL = "/admin/event-types/" + slug
		filePath = "types/" + slug + ".toml"
	}
	tf := cfg.Business.TimeFormat
	if tf == "" {
		tf = config.TimeFormat12h
	}
	hrs := make([]dayHoursRow, len(adminWeekdays))
	for i, d := range adminWeekdays {
		hrs[i] = dayHoursRow{Key: d.key, Label: d.label, Value: strings.TrimSpace(r.FormValue("hours_" + d.key))}
	}
	starts := r.Form["win_start"]
	ends := r.Form["win_end"]
	caps := r.Form["win_capacity"]
	days := r.Form["win_days"]
	n := len(starts)
	if len(ends) > n {
		n = len(ends)
	}
	wins := make([]windowFormRow, 0, n)
	for i := 0; i < n; i++ {
		row := windowFormRow{
			Start:    strings.TrimSpace(sliceAt(starts, i)),
			End:      strings.TrimSpace(sliceAt(ends, i)),
			Capacity: strings.TrimSpace(sliceAt(caps, i)),
			Days:     strings.TrimSpace(sliceAt(days, i)),
		}
		if row.Start != "" || row.End != "" || row.Capacity != "" || row.Days != "" {
			wins = append(wins, row)
		}
	}
	zone := strings.TrimSpace(r.FormValue("time_zone"))
	desc := strings.ReplaceAll(r.FormValue("description"), "\r\n", "\n")
	desc = strings.ReplaceAll(desc, "\r", "\n")
	desc = strings.TrimSpace(desc)
	meeting := parseMeetingForm(r, cfg)
	return typeFormData{
		shellData:     sh,
		IsNew:         isNew,
		Slug:          slug,
		FilePath:      filePath,
		FileHash:      r.FormValue("file_hash"),
		ActionURL:     actionURL,
		Name:          strings.TrimSpace(r.FormValue("name")),
		Description:   desc,
		Kind:          strings.TrimSpace(r.FormValue("kind")),
		Length:        parseDurationInput(r, "length"),
		Step:          parseDurationInput(r, "step"),
		BufferBefore:  parseDurationInput(r, "buffer_before"),
		BufferAfter:   parseDurationInput(r, "buffer_after"),
		MinimumNotice: parseDurationInput(r, "minimum_notice"),
		HowFarAhead:   strings.TrimSpace(r.FormValue("how_far_ahead")),
		CancelCutoff:  parseDurationInput(r, "cancel_cutoff"),
		DailyCap:      strings.TrimSpace(r.FormValue("daily_cap")),
		TimeZone:      zone,
		TimeFormat:    tf,
		DefaultTZ:     tz.Label(cfg.Business.TimeZone),
		Zones:         tz.Groups(cfg.Business.TimeZone, zone),
		Enabled:       r.FormValue("enabled") == "1",
		Meeting:       meeting,
		NeedsAddress:  meeting.Has(config.MethodAddress),
		TravelBuffer:  parseDurationInput(r, "travel_buffer"),
		Hours:         hrs,
		Windows:       wins,
		Reminders:     strings.TrimSpace(r.FormValue("reminders")),
		Questions:     parseQuestionRows(r),
		AllCrews:      cfg.Crews,
		SelectedCrews: cleanCalendarSelections(r.Form["crews"]),
	}
}

func buildEventTypeFromForm(d *typeFormData, cfg *config.Config, isNew bool, dataDir string) *config.EventType {
	if d.Name == "" {
		addFieldError(&d.shellData, "name", "Name", "must not be empty")
	}
	slug := d.Slug
	if isNew {
		slug = config.UniqueSlug(dataDir, d.Name)
	}
	length, msg := config.ParseDurationParts(d.Length.Val, d.Length.Unit, true)
	if msg != "" {
		addFieldError(&d.shellData, "length", "Appointment length", msg)
	}
	bufBefore, msg := config.ParseDurationParts(d.BufferBefore.Val, d.BufferBefore.Unit, false)
	if msg != "" {
		addFieldError(&d.shellData, "buffer_before", "Prep time before", msg)
	}
	bufAfter, msg := config.ParseDurationParts(d.BufferAfter.Val, d.BufferAfter.Unit, false)
	if msg != "" {
		addFieldError(&d.shellData, "buffer_after", "Buffer after", msg)
	}
	minNotice, msg := config.ParseDurationParts(d.MinimumNotice.Val, d.MinimumNotice.Unit, false)
	if msg != "" {
		addFieldError(&d.shellData, "minimum_notice", "Minimum notice", msg)
	}
	horizon, err := strconv.Atoi(strings.TrimSuffix(d.HowFarAhead, "d"))
	if err != nil || horizon <= 0 {
		addFieldError(&d.shellData, "how_far_ahead", "How far ahead", "enter a whole number of days greater than 0, like 21")
	}
	cancelCutoff, msg := config.ParseDurationParts(d.CancelCutoff.Val, d.CancelCutoff.Unit, false)
	if msg != "" {
		addFieldError(&d.shellData, "cancel_cutoff", "Online changes close", msg)
	} else if cancelCutoff > config.MaxCancelCutoff {
		addFieldError(&d.shellData, "cancel_cutoff", "Online changes close", "must be at most 30 days")
	}
	dailyCap := 0
	if d.DailyCap != "" {
		v, err := strconv.Atoi(d.DailyCap)
		if err != nil || v < 0 {
			addFieldError(&d.shellData, "daily_cap", "Daily cap", "enter 0 for no cap, or a whole number of appointments per day")
		} else {
			dailyCap = v
		}
	}
	var travelBuf time.Duration
	if d.NeedsAddress && d.TravelBuffer.Val != "" {
		travelBuf, msg = config.ParseDurationParts(d.TravelBuffer.Val, d.TravelBuffer.Unit, false)
		if msg != "" {
			addFieldError(&d.shellData, "travel_buffer", "Fallback travel time", msg)
		}
	}
	var step time.Duration
	if d.Kind == "exact" && d.Step.Val != "" {
		step, msg = config.ParseDurationParts(d.Step.Val, d.Step.Unit, true)
		if msg != "" {
			addFieldError(&d.shellData, "step", "Spacing between start times", msg)
		}
	}

	var hours [7][]config.TimeRange
	for i, row := range d.Hours {
		if row.Value == "" {
			continue
		}
		wd := adminWeekdays[i].wd
		ranges, hmsg := config.ParseTimeRanges(row.Value)
		if hmsg != "" {
			addFieldError(&d.shellData, "hours_"+row.Key, row.Label+" hours", hmsg)
			continue
		}
		hours[wd] = ranges
	}

	var windows []config.Window
	if d.Kind == "window" {
		for i, wr := range d.Windows {
			if wr.Start == "" && wr.End == "" {
				continue
			}
			st, m1 := config.ParseFlexibleTimeOfDay(wr.Start, false)
			if m1 != "" {
				addFieldError(&d.shellData, fmt.Sprintf("win_start_%d", i), fmt.Sprintf("Window %d start", i+1), m1)
			}
			en, m2 := config.ParseFlexibleTimeOfDay(wr.End, true)
			if m2 != "" {
				addFieldError(&d.shellData, fmt.Sprintf("win_end_%d", i), fmt.Sprintf("Window %d end", i+1), m2)
			}
			if m1 == "" && m2 == "" && en <= st {
				addFieldError(&d.shellData, fmt.Sprintf("win_end_%d", i), fmt.Sprintf("Window %d end", i+1), "must be after start")
			}
			capVal, err := strconv.Atoi(wr.Capacity)
			if err != nil || capVal <= 0 {
				addFieldError(&d.shellData, fmt.Sprintf("win_capacity_%d", i), fmt.Sprintf("Window %d appointments", i+1), "must be greater than 0")
			}
			var wdays []time.Weekday
			if wr.Days != "" {
				for _, tok := range strings.Split(wr.Days, ",") {
					wd, ok := parseWeekdayShort(strings.TrimSpace(tok))
					if !ok {
						addFieldError(&d.shellData, fmt.Sprintf("win_days_%d", i), fmt.Sprintf("Window %d days", i+1), fmt.Sprintf("unknown day %q", tok))
						break
					}
					wdays = append(wdays, wd)
				}
			}
			windows = append(windows, config.Window{Start: st, End: en, Capacity: capVal, Days: wdays})
		}
	}

	var reminders []time.Duration
	if d.Reminders != "" {
		var parts []string
		for _, p := range strings.Split(d.Reminders, ",") {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, p)
			}
		}
		reminders, msg = config.ParseReminders(parts)
		if msg != "" {
			addFieldError(&d.shellData, "reminders", "Reminder emails", msg+". Enter up to 3 times before the appointment, like 24h, 2h")
		}
	}
	questions, qmsg := buildQuestions(d.Questions)
	if qmsg != "" {
		addFieldError(&d.shellData, "", "", qmsg)
	}
	meetings := buildMeetings(d)

	if len(d.ErrorItems) > 0 || d.Error != "" {
		return nil
	}

	tz := d.TimeZone
	if tz == "" {
		tz = cfg.Business.TimeZone
	}
	return &config.EventType{
		Slug:          slug,
		Name:          d.Name,
		Description:   d.Description,
		Kind:          d.Kind,
		Length:        length,
		Step:          step,
		BufferBefore:  bufBefore,
		BufferAfter:   bufAfter,
		MinimumNotice: minNotice,
		HowFarAhead:   horizon,
		CancelCutoff:  cancelCutoff,
		DailyCap:      dailyCap,
		TimeZone:      tz,
		Enabled:       d.Enabled,
		Hours:         hours,
		Windows:       windows,
		NeedsAddress:  d.NeedsAddress,
		Meetings:      meetings,
		TravelBuffer:  travelBuf,
		Reminders:     reminders,
		Questions:     questions,
		Crews:         d.SelectedCrews,
	}
}

func hoursToRows(h [7][]config.TimeRange) []dayHoursRow {
	return hoursToRowsForFormat(h, config.TimeFormat24h)
}

func hoursToRowsForFormat(h [7][]config.TimeRange, tf string) []dayHoursRow {
	rows := make([]dayHoursRow, len(adminWeekdays))
	for i, d := range adminWeekdays {
		rows[i] = dayHoursRow{Key: d.key, Label: d.label, Value: config.FormatTimeRanges(h[d.wd], tf)}
	}
	return rows
}

func sliceAt(xs []string, i int) string {
	if i >= 0 && i < len(xs) {
		return xs[i]
	}
	return ""
}

func weekdayShort(wd time.Weekday) string {
	for _, d := range adminWeekdays {
		if d.wd == wd {
			return d.key
		}
	}
	return ""
}

func parseWeekdayShort(s string) (time.Weekday, bool) {
	s = strings.ToLower(s)
	for _, d := range adminWeekdays {
		if d.key == s {
			return d.wd, true
		}
	}
	return 0, false
}
