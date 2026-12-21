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
	NeedsAddress bool
	FilePath     string
	PublicPath   string
	FileHash     string
	RulesLine    string
}

type typesListData struct {
	shellData
	Types []typesListItem
}

func (h *Handler) handleTypesList(w http.ResponseWriter, r *http.Request) {
	d := typesListData{shellData: h.newShell(r, "Event types", "types")}
	if r.URL.Query().Get("saved") == "1" {
		d.Flash = "Event type saved."
	}
	switch r.URL.Query().Get("err") {
	case "stale":
		d.Error = "That event type file changed on disk since you loaded this page. Reloaded with the latest state; try again."
	case "save_failed":
		d.Error = "Could not update that event type. Open it to check for errors."
	}
	_, types, err := config.Load(h.svc.DataDir)
	if err != nil {
		d.Error = err.Error()
		h.render(w, http.StatusOK, "types.html", d)
		return
	}
	for _, et := range types {
		fh, _ := config.EventTypeHash(h.svc.DataDir, et.Slug)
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
		d.Types = append(d.Types, typesListItem{
			Slug:         et.Slug,
			Name:         et.Name,
			Kind:         et.Kind,
			KindLabel:    kindLabel,
			LengthLabel:  config.FormatDuration(et.Length),
			Enabled:      et.Enabled,
			NeedsAddress: et.NeedsAddress,
			FilePath:     "types/" + et.Slug + ".toml",
			PublicPath:   "/" + et.Slug,
			FileHash:     fh,
			RulesLine:    strings.Join(facts, " · "),
		})
	}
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
	Length        string
	Step          string
	BufferBefore  string
	BufferAfter   string
	MinimumNotice string
	HowFarAhead   string
	CancelCutoff  string
	DailyCap      string
	TimeZone      string
	DefaultTZ     string
	Zones         []tz.Group
	Enabled       bool
	NeedsAddress  bool
	TravelBuffer  string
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
	if cfg != nil && cfg.Business.TimeZone != "" {
		defTZ = cfg.Business.TimeZone
	}
	d := typeFormData{
		shellData:     h.newShell(r, "New event type", "types"),
		IsNew:         true,
		FilePath:      "types/<slug>.toml",
		ActionURL:     "/admin/event-types",
		Kind:          "window",
		Length:        "1h",
		BufferBefore:  "0m",
		BufferAfter:   "0m",
		MinimumNotice: "24h",
		HowFarAhead:   "21",
		CancelCutoff:  "0m",
		DailyCap:      "0",
		DefaultTZ:     tz.Label(defTZ),
		Zones:         tz.Groups(defTZ),
		Enabled:       true,
		NeedsAddress:  true,
		TravelBuffer:  "30m",
		Hours:         hoursToRows(defaultWeekdayHours()),
		Windows: []windowFormRow{
			{Start: "08:00", End: "10:00", Capacity: "2"},
			{Start: "13:00", End: "15:00", Capacity: "2"},
		},
		Questions: questionRows(nil),
	}
	if cfg != nil {
		d.AllCrews = cfg.Crews
	}
	h.render(w, http.StatusOK, "type_form.html", d)
}

func (h *Handler) handleTypeEditGet(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	cfg, et, err := config.LoadType(h.svc.DataDir, slug)
	if errors.Is(err, config.ErrNotFound) {
		h.renderAuthError(w, http.StatusNotFound, "Event type not found", "No event type with that slug exists.")
		return
	}
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load event type", err.Error())
		return
	}
	fh, _ := config.EventTypeHash(h.svc.DataDir, slug)
	d := eventTypeToForm(h.newShell(r, "Edit "+et.Name, "types"), cfg, et, fh)
	if r.URL.Query().Get("saved") == "1" {
		d.Flash = "Event type saved to " + d.FilePath + "."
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
	d := parseTypeForm(r, h.newShell(r, "Event type", "types"), cfg, isNew, slug)

	// No-JS "Add another window" button: append an empty row and re-render.
	if r.FormValue("action") == "add_window" {
		d.Windows = append(d.Windows, windowFormRow{Capacity: "1"})
		h.render(w, http.StatusOK, "type_form.html", d)
		return
	}

	et, parseErr := buildEventTypeFromForm(d, cfg, isNew, h.svc.DataDir)
	if parseErr != "" {
		d.Error = parseErr
		h.render(w, http.StatusBadRequest, "type_form.html", d)
		return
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
		d.Error = "This file changed on disk since you opened the form. Review the current file below and save again to overwrite it."
		h.render(w, http.StatusConflict, "type_form.html", d)
		return
	}
	if err != nil {
		d.Error = err.Error()
		h.render(w, http.StatusBadRequest, "type_form.html", d)
		return
	}
	http.Redirect(w, r, "/admin/event-types/"+et.Slug+"?saved=1", http.StatusSeeOther)
}

func (h *Handler) handleTypeTogglePost(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	_, et, err := config.LoadType(h.svc.DataDir, slug)
	if errors.Is(err, config.ErrNotFound) {
		h.renderAuthError(w, http.StatusNotFound, "Event type not found", "No event type with that slug exists.")
		return
	}
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load event type", err.Error())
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
	step := ""
	if et.Kind == "exact" && et.Step > 0 && et.Step != et.Length {
		step = config.FormatDuration(et.Step)
	}
	wins := make([]windowFormRow, 0, len(et.Windows))
	for _, w := range et.Windows {
		ds := make([]string, len(w.Days))
		for i, wd := range w.Days {
			ds[i] = weekdayShort(wd)
		}
		wins = append(wins, windowFormRow{
			Start:    config.FormatTimeOfDay(w.Start),
			End:      config.FormatTimeOfDay(w.End),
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
		Length:        config.FormatDuration(et.Length),
		Step:          step,
		BufferBefore:  config.FormatDuration(et.BufferBefore),
		BufferAfter:   config.FormatDuration(et.BufferAfter),
		MinimumNotice: config.FormatDuration(et.MinimumNotice),
		HowFarAhead:   strconv.Itoa(et.HowFarAhead),
		CancelCutoff:  config.FormatDuration(et.CancelCutoff),
		DailyCap:      strconv.Itoa(et.DailyCap),
		TimeZone:      zone,
		DefaultTZ:     tz.Label(cfg.Business.TimeZone),
		Zones:         tz.Groups(cfg.Business.TimeZone, zone),
		Enabled:       et.Enabled,
		NeedsAddress:  et.NeedsAddress,
		TravelBuffer:  config.FormatDuration(et.TravelBuffer),
		Hours:         hoursToRows(et.Hours),
		Windows:       wins,
		Reminders:     strings.Join(config.FormatReminders(et.Reminders), ", "),
		Questions:     questionRows(et.Questions),
		AllCrews:      cfg.Crews,
		SelectedCrews: et.Crews,
	}
}

func parseTypeForm(r *http.Request, sh shellData, cfg *config.Config, isNew bool, slug string) typeFormData {
	actionURL := "/admin/event-types"
	filePath := "types/<slug>.toml"
	if !isNew {
		actionURL = "/admin/event-types/" + slug
		filePath = "types/" + slug + ".toml"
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
	return typeFormData{
		shellData:     sh,
		IsNew:         isNew,
		Slug:          slug,
		FilePath:      filePath,
		FileHash:      r.FormValue("file_hash"),
		ActionURL:     actionURL,
		Name:          strings.TrimSpace(r.FormValue("name")),
		Description:   strings.Join(strings.Fields(r.FormValue("description")), " "),
		Kind:          strings.TrimSpace(r.FormValue("kind")),
		Length:        strings.TrimSpace(r.FormValue("length")),
		Step:          strings.TrimSpace(r.FormValue("step")),
		BufferBefore:  strings.TrimSpace(r.FormValue("buffer_before")),
		BufferAfter:   strings.TrimSpace(r.FormValue("buffer_after")),
		MinimumNotice: strings.TrimSpace(r.FormValue("minimum_notice")),
		HowFarAhead:   strings.TrimSpace(r.FormValue("how_far_ahead")),
		CancelCutoff:  strings.TrimSpace(r.FormValue("cancel_cutoff")),
		DailyCap:      strings.TrimSpace(r.FormValue("daily_cap")),
		TimeZone:      zone,
		DefaultTZ:     tz.Label(cfg.Business.TimeZone),
		Zones:         tz.Groups(cfg.Business.TimeZone, zone),
		Enabled:       r.FormValue("enabled") == "1",
		NeedsAddress:  r.FormValue("needs_address") == "1",
		TravelBuffer:  strings.TrimSpace(r.FormValue("travel_buffer")),
		Hours:         hrs,
		Windows:       wins,
		Reminders:     strings.TrimSpace(r.FormValue("reminders")),
		Questions:     parseQuestionRows(r),
		AllCrews:      cfg.Crews,
		SelectedCrews: cleanCalendarSelections(r.Form["crews"]),
	}
}

func buildEventTypeFromForm(d typeFormData, cfg *config.Config, isNew bool, dataDir string) (*config.EventType, string) {
	if d.Name == "" {
		return nil, "name: must not be empty"
	}
	slug := d.Slug
	if isNew {
		slug = config.UniqueSlug(dataDir, d.Name)
	}
	length, msg := config.ParseDurationMinutes(d.Length, true)
	if msg != "" {
		return nil, "length: enter a whole number of minutes or hours, like 30m, 1h or 1h30m"
	}
	bufBefore, msg := config.ParseDurationMinutes(d.BufferBefore, false)
	if msg != "" {
		return nil, "buffer_before: enter 0m or a whole number of minutes or hours, like 15m"
	}
	bufAfter, msg := config.ParseDurationMinutes(d.BufferAfter, false)
	if msg != "" {
		return nil, "buffer_after: enter 0m or a whole number of minutes or hours, like 15m"
	}
	minNotice, msg := config.ParseDurationMinutes(d.MinimumNotice, false)
	if msg != "" {
		return nil, "minimum_notice: enter 0m or a whole number of hours or minutes, like 4h or 24h"
	}
	horizon, err := strconv.Atoi(strings.TrimSuffix(d.HowFarAhead, "d"))
	if err != nil || horizon <= 0 {
		return nil, "how_far_ahead: enter a whole number of days greater than 0, like 21"
	}
	cancelCutoff, msg := config.ParseDurationMinutes(d.CancelCutoff, false)
	if msg != "" || cancelCutoff > config.MaxCancelCutoff {
		return nil, "cancel_cutoff: enter 0m for no cutoff, or a whole number of hours or minutes up to 720h, like 24h"
	}
	dailyCap := 0
	if d.DailyCap != "" {
		v, err := strconv.Atoi(d.DailyCap)
		if err != nil || v < 0 {
			return nil, "daily_cap: enter 0 for no cap, or a whole number of bookings per day"
		}
		dailyCap = v
	}
	var travelBuf time.Duration
	if d.NeedsAddress && d.TravelBuffer != "" {
		travelBuf, msg = config.ParseDurationMinutes(d.TravelBuffer, false)
		if msg != "" {
			return nil, "travel_buffer: enter 0m or a whole number of minutes, like 30m"
		}
	}
	var step time.Duration
	if d.Kind == "exact" && d.Step != "" {
		step, msg = config.ParseDurationMinutes(d.Step, true)
		if msg != "" {
			return nil, "step: enter a whole number of minutes, like 15m or 30m"
		}
	}

	var hours [7][]config.TimeRange
	for i, row := range d.Hours {
		if row.Value == "" {
			continue
		}
		wd := adminWeekdays[i].wd
		for _, part := range strings.Split(row.Value, ",") {
			item := strings.TrimSpace(part)
			if item == "" {
				continue
			}
			ps := strings.Split(item, "-")
			if len(ps) != 2 {
				return nil, fmt.Sprintf("hours.%s: invalid range %q (want HH:MM-HH:MM)", row.Key, item)
			}
			st, m1 := config.ParseTimeOfDay(strings.TrimSpace(ps[0]), false)
			if m1 != "" {
				return nil, fmt.Sprintf("hours.%s: %s", row.Key, m1)
			}
			en, m2 := config.ParseTimeOfDay(strings.TrimSpace(ps[1]), true)
			if m2 != "" {
				return nil, fmt.Sprintf("hours.%s: %s", row.Key, m2)
			}
			if en <= st {
				return nil, fmt.Sprintf("hours.%s: end must be after start in %q", row.Key, item)
			}
			hours[wd] = append(hours[wd], config.TimeRange{Start: st, End: en})
		}
	}

	var windows []config.Window
	if d.Kind == "window" {
		for i, wr := range d.Windows {
			if wr.Start == "" && wr.End == "" {
				continue
			}
			st, m1 := config.ParseTimeOfDay(wr.Start, false)
			if m1 != "" {
				return nil, fmt.Sprintf("windows[%d].start: %s", i, m1)
			}
			en, m2 := config.ParseTimeOfDay(wr.End, true)
			if m2 != "" {
				return nil, fmt.Sprintf("windows[%d].end: %s", i, m2)
			}
			capVal, err := strconv.Atoi(wr.Capacity)
			if err != nil || capVal <= 0 {
				return nil, fmt.Sprintf("windows[%d].capacity: must be greater than 0", i)
			}
			var wdays []time.Weekday
			if wr.Days != "" {
				for _, tok := range strings.Split(wr.Days, ",") {
					wd, ok := parseWeekdayShort(strings.TrimSpace(tok))
					if !ok {
						return nil, fmt.Sprintf("windows[%d].days: unknown day %q", i, tok)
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
			return nil, "reminders: " + msg + `. Enter up to 3 times before the booking, like 24h, 2h`
		}
	}
	questions, qmsg := buildQuestions(d.Questions)
	if qmsg != "" {
		return nil, qmsg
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
		TravelBuffer:  travelBuf,
		Reminders:     reminders,
		Questions:     questions,
		Crews:         d.SelectedCrews,
	}, ""
}

func hoursToRows(h [7][]config.TimeRange) []dayHoursRow {
	rows := make([]dayHoursRow, len(adminWeekdays))
	for i, d := range adminWeekdays {
		parts := make([]string, len(h[d.wd]))
		for j, r := range h[d.wd] {
			parts[j] = config.FormatTimeOfDay(r.Start) + "-" + config.FormatTimeOfDay(r.End)
		}
		rows[i] = dayHoursRow{Key: d.key, Label: d.label, Value: strings.Join(parts, ", ")}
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
