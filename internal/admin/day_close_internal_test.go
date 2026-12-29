package admin

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

func TestTravelTextUsesSettingsLabels(t *testing.T) {
	if got := travelText(booking.DayJob{TravelSource: booking.TravelBuffer}); got != "0 min · Fallback travel time" {
		t.Errorf("fallback travel: %q", got)
	}
	if got := travelText(booking.DayJob{TravelSource: booking.TravelTable, Travel: 45 * time.Minute}); got != "45 min · Travel table" {
		t.Errorf("travel table: %q", got)
	}
}

// With a crew filter the confirm step reads the whole day again. When that
// read fails it must not say the day is empty.
func TestCloseDayConfirmAfterFailedLookup(t *testing.T) {
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC) }
	logf := func(string, ...any) {}
	svc := &booking.Service{DataDir: dir, Store: st, Logf: logf}
	ws, err := web.New(svc, web.Options{Now: now, Logf: logf})
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(svc, Options{Now: now, Logf: logf, Assets: ws})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := svc.Day(context.Background(), "2027-03-08", now())
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/admin/day?date=2027-03-08&crew=truck-1&action=close", nil)
	confirm := func() string {
		rec := httptest.NewRecorder()
		h.render(rec, 200, "day.html", daySheetData{Close: h.closeDay(r, cfg, sheet, "truck-1", "tok")})
		return rec.Body.String()
	}
	const empty, unknown = "No confirmed appointments are on it.", "We could not check for appointments already on it."
	if body := confirm(); !strings.Contains(body, empty) || strings.Contains(body, unknown) {
		t.Errorf("readable empty day:\n%s", body)
	}
	st.Close()
	if body := confirm(); strings.Contains(body, empty) || !strings.Contains(body, unknown) {
		t.Errorf("failed lookup:\n%s", body)
	}
}
