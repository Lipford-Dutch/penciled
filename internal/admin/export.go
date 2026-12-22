package admin

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
)

// exportFilter describes the slice of appointments requested for CSV export.
// A Query exports the search results: every tab, newest first.
type exportFilter struct {
	Tab      string
	CrewSlug string
	FromRaw  string
	ToRaw    string
	From     time.Time
	To       time.Time
	HasRange bool
	Query    string
}

func (h *Handler) handleBookingsExport(w http.ResponseWriter, r *http.Request) {
	cfg, types, err := config.Load(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	loc := cfg.Business.Location
	if loc == nil {
		loc = time.UTC
	}

	f, errMsg := parseExportFilter(r, cfg, loc)
	if errMsg != "" {
		h.renderAuthError(w, http.StatusBadRequest, "Invalid export filter", errMsg)
		return
	}

	var all []booking.Booking
	if f.Query != "" {
		all, err = h.svc.Store.Search(r.Context(), f.Query)
		all = keepCrew(all, f.CrewSlug)
	} else {
		all, err = h.svc.List(r.Context(), booking.Filter{IncludeCancelled: true, CrewSlug: f.CrewSlug})
	}
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load appointments", err.Error())
		return
	}

	rows := filterBookingsForExport(all, f, h.now())

	typeNames := make(map[string]string, len(types))
	for _, et := range types {
		typeNames[et.Slug] = et.Name
	}

	data, err := encodeBookingsCSV(rows, cfg, loc, typeNames)
	if err != nil {
		h.logf("admin: csv export: %v", err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not build CSV", "Please try again in a moment.")
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, exportFilename(f)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func parseExportFilter(r *http.Request, cfg *config.Config, loc *time.Location) (exportFilter, string) {
	q := r.URL.Query()
	tab := q.Get("tab")
	if tab != "past" {
		tab = "upcoming"
	}
	crew := strings.TrimSpace(q.Get("crew"))
	if crew != "" && cfg.CrewBySlug(crew) == nil {
		crew = ""
	}
	f := exportFilter{
		Tab:      tab,
		CrewSlug: crew,
		FromRaw:  strings.TrimSpace(q.Get("from")),
		ToRaw:    strings.TrimSpace(q.Get("to")),
		Query:    searchQuery(r),
	}
	if f.FromRaw != "" {
		d, err := time.ParseInLocation(time.DateOnly, f.FromRaw, loc)
		if err != nil {
			return exportFilter{}, "Start date must be a date like 2027-03-01."
		}
		f.From = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
		f.HasRange = true
	}
	if f.ToRaw != "" {
		d, err := time.ParseInLocation(time.DateOnly, f.ToRaw, loc)
		if err != nil {
			return exportFilter{}, "End date must be a date like 2027-03-31."
		}
		f.To = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
		f.HasRange = true
	}
	if !f.From.IsZero() && !f.To.IsZero() && f.To.Before(f.From) {
		return exportFilter{}, "End date must be on or after the start date."
	}
	return f, ""
}

func filterBookingsForExport(all []booking.Booking, f exportFilter, now time.Time) []booking.Booking {
	var out []booking.Booking
	var toEnd time.Time
	if !f.To.IsZero() {
		toEnd = f.To.AddDate(0, 0, 1)
	}
	for _, b := range all {
		if f.HasRange {
			if !f.From.IsZero() && b.Start.Before(f.From) {
				continue
			}
			if !toEnd.IsZero() && !b.Start.Before(toEnd) {
				continue
			}
			out = append(out, b)
			continue
		}
		if f.Query != "" {
			out = append(out, b) // search results are not split by tab
			continue
		}
		if f.Tab == "past" {
			if !b.End.After(now) {
				out = append(out, b)
			}
		} else {
			if b.End.After(now) {
				out = append(out, b)
			}
		}
	}
	if !f.HasRange && f.Tab == "past" && f.Query == "" {
		sort.Slice(out, func(i, j int) bool {
			if !out[i].Start.Equal(out[j].Start) {
				return out[i].Start.After(out[j].Start)
			}
			return out[i].ID > out[j].ID
		})
	}
	return out
}

func encodeBookingsCSV(rows []booking.Booking, cfg *config.Config, loc *time.Location, typeNames map[string]string) ([]byte, error) {
	// Collect distinct intake question labels in order of first appearance.
	var qLabels []string
	qIndex := map[string]int{}
	for _, b := range rows {
		for _, a := range b.Answers {
			if a.Label == "" {
				continue
			}
			if _, ok := qIndex[a.Label]; !ok {
				qIndex[a.Label] = len(qLabels)
				qLabels = append(qLabels, a.Label)
			}
		}
	}

	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	cw.UseCRLF = true

	header := make([]string, 0, 19+len(qLabels))
	header = append(header,
		"id", "date", "start", "end", "time zone", "status", "service", "crew",
		"customer name", "email", "phone", "street", "city", "postal code", "customer note",
		"meeting method", "meeting details",
	)
	for _, lbl := range qLabels {
		header = append(header, csvSafeCell(lbl))
	}
	header = append(header, "created", "changed by")
	if err := cw.Write(header); err != nil {
		return nil, err
	}

	tf := cfg.Business.TimeFormat
	tzName := loc.String()
	for _, b := range rows {
		st, en := b.Start.In(loc), b.End.In(loc)
		evName := typeNames[b.EventType]
		if evName == "" {
			evName = b.EventType
		}
		answers := make([]string, len(qLabels))
		for _, a := range b.Answers {
			idx, ok := qIndex[a.Label]
			if !ok {
				continue
			}
			val := a.Value
			if a.Kind == "checkbox" {
				if val == "yes" {
					val = "Yes"
				} else {
					val = "No"
				}
			}
			answers[idx] = val
		}

		rec := make([]string, 0, 19+len(qLabels))
		rec = append(rec,
			strconv.FormatInt(b.ID, 10),
			st.Format(time.DateOnly),
			config.FormatClock(st, tf),
			config.FormatClock(en, tf),
			tzName,
			b.Status,
			evName,
			crewNameFor(cfg, b.CrewSlug),
			b.Name,
			b.Email,
			b.Phone,
			b.Street,
			b.City,
			b.PostalCode,
			b.Note,
			meetingLabel(b),
			meetingDetails(b),
		)
		rec = append(rec, answers...)
		rec = append(rec, b.CreatedAt.In(loc).Format(time.RFC3339), b.ChangedBy)
		for i, cell := range rec {
			rec[i] = csvSafeCell(cell)
		}
		if err := cw.Write(rec); err != nil {
			return nil, err
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// csvSafeCell prefixes cells that spreadsheets may evaluate as formulas with a
// leading single quote.
func csvSafeCell(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	if trimmed := strings.TrimLeft(s, " \t\r\n"); len(trimmed) > 0 {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + s
		}
	}
	return s
}

func exportFilename(f exportFilter) string {
	if f.HasRange {
		switch {
		case f.FromRaw != "" && f.ToRaw != "":
			return fmt.Sprintf("appointments-%s-to-%s.csv", f.FromRaw, f.ToRaw)
		case f.FromRaw != "":
			return fmt.Sprintf("appointments-from-%s.csv", f.FromRaw)
		default:
			return fmt.Sprintf("appointments-through-%s.csv", f.ToRaw)
		}
	}
	if f.Query != "" {
		return "appointments-search.csv"
	}
	return fmt.Sprintf("appointments-%s.csv", f.Tab)
}
