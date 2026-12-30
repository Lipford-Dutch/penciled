package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/ops"
	"github.com/Lipford-Dutch/penciled/internal/slots"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

var fixedNow = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

// Friday 2027-03-12, 09:00 and 10:00 in New York: open intro-call slots.
const (
	at9  = "2027-03-12T14:00:00Z"
	at10 = "2027-03-12T15:00:00Z"
)

type env struct {
	t   *testing.T
	svc *booking.Service
	h   *Handler
	now time.Time
}

func newEnv(t *testing.T, fixture string) *env {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", fixture))); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{t: t, now: fixedNow}
	e.svc = &booking.Service{DataDir: dir, Store: st, Logf: t.Logf}
	e.h = New(e.svc, Options{Now: func() time.Time { return e.now }, Logf: t.Logf})
	return e
}

func (e *env) token(scopes ...string) string {
	e.t.Helper()
	tok, _, err := ops.CreateToken(context.Background(), e.svc.Store, "test", scopes, e.now)
	if err != nil {
		e.t.Fatal(err)
	}
	return tok
}

func (e *env) do(method, path, token, body string, hdr ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func decodeAs[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func wantProblem(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) Problem {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type %q", ct)
	}
	p := decodeAs[Problem](t, rec)
	if p.Code != code || p.Status != status || p.Type == "" || p.Title == "" {
		t.Fatalf("problem %+v, want code %s", p, code)
	}
	return p
}

func TestTokenFormatAndScopes(t *testing.T) {
	e := newEnv(t, "data")
	tok := e.token(ops.ScopeRead)
	if !strings.HasPrefix(tok, ops.TokenPrefix) || !ops.WellFormed(tok) {
		t.Fatalf("token %q", tok)
	}
	if tok2 := e.token(ops.ScopeRead); tok2 == tok {
		t.Fatal("two tokens are equal")
	}
	stored, err := e.svc.Store.APITokenByHash(context.Background(), ops.HashToken(tok))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored.Hash, tok) || strings.Contains(stored.Hint, tok[len(ops.TokenPrefix)+6:]) {
		t.Fatal("the token is stored in a recoverable form")
	}

	for in, want := range map[string][]string{
		"read":            {"read"},
		"book, read,read": {"read", "book"},
		"ADMIN":           {"admin"},
	} {
		got, err := ops.ParseScopes(in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ParseScopes(%q) = %v, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", " , ", "write", "read,owner"} {
		if _, err := ops.ParseScopes(bad); err == nil {
			t.Errorf("ParseScopes(%q) accepted", bad)
		}
	}
	if !ops.HasScope([]string{"admin"}, ops.ScopeBook) || ops.HasScope([]string{"read"}, ops.ScopeBook) || ops.HasScope([]string{"book"}, ops.ScopeRead) {
		t.Error("HasScope")
	}
}

func TestAuthentication(t *testing.T) {
	e := newEnv(t, "data")
	good := e.token(ops.ScopeRead)

	for name, auth := range map[string]string{
		"none":      "",
		"basic":     "Basic dXNlcjpwYXNz",
		"malformed": "Bearer pen_v1_short",
		"unknown":   "Bearer " + ops.TokenPrefix + strings.Repeat("a", len(good)-len(ops.TokenPrefix)),
		"no prefix": "Bearer " + strings.TrimPrefix(good, ops.TokenPrefix),
	} {
		r := httptest.NewRequest("GET", "/api/v1/types", nil)
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, r)
		wantProblem(t, rec, http.StatusUnauthorized, CodeUnauthorized)
		if !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Bearer") {
			t.Errorf("%s: no WWW-Authenticate", name)
		}
	}

	// An admin session cookie is no key to the API.
	r := httptest.NewRequest("GET", "/api/v1/types", nil)
	r.AddCookie(&http.Cookie{Name: "penciled_admin", Value: "anything"})
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	wantProblem(t, rec, http.StatusUnauthorized, CodeUnauthorized)

	// Even the OpenAPI document and unknown paths need a token.
	wantProblem(t, e.do("GET", "/api/v1/openapi.json", "", ""), http.StatusUnauthorized, CodeUnauthorized)
	wantProblem(t, e.do("GET", "/api/v1/nope", "", ""), http.StatusUnauthorized, CodeUnauthorized)

	// The scheme is case-insensitive.
	r = httptest.NewRequest("GET", "/api/v1/token", nil)
	r.Header.Set("Authorization", "bearer "+good)
	rec = httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("lower-case bearer: %d", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}
	info := decodeAs[tokenJSON](t, rec)
	if info.Name != "test" || !slices.Equal(info.Scopes, []string{"read"}) || strings.Contains(rec.Body.String(), good) {
		t.Errorf("token info %s", rec.Body.String())
	}

	// A revoked token stops working at once.
	st, _ := e.svc.Store.APITokenByHash(context.Background(), ops.HashToken(good))
	if _, err := e.svc.Store.RevokeAPIToken(context.Background(), st.ID, e.now); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, e.do("GET", "/api/v1/token", good, ""), http.StatusUnauthorized, CodeUnauthorized)
}

func TestLastUsedIsRecorded(t *testing.T) {
	e := newEnv(t, "data")
	tok := e.token(ops.ScopeRead)
	if rec := e.do("GET", "/api/v1/token", tok, ""); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	st, _ := e.svc.Store.APITokenByHash(context.Background(), ops.HashToken(tok))
	if !st.LastUsed.Equal(fixedNow) {
		t.Fatalf("last used %v", st.LastUsed)
	}
}

func TestScopes(t *testing.T) {
	e := newEnv(t, "data")
	read, book, admin := e.token(ops.ScopeRead), e.token(ops.ScopeBook), e.token(ops.ScopeAdmin)
	body := `{"event_type":"intro-call","start":"` + at9 + `","name":"Ann Avery","email":"ann@example.com"}`

	p := wantProblem(t, e.do("POST", "/api/v1/bookings", read, body), http.StatusForbidden, CodeInsufficientScope)
	if !strings.Contains(p.Detail, "book") {
		t.Errorf("detail %q", p.Detail)
	}
	wantProblem(t, e.do("GET", "/api/v1/bookings", book, ""), http.StatusForbidden, CodeInsufficientScope)
	if rec := e.do("POST", "/api/v1/bookings", book, body); rec.Code != http.StatusCreated {
		t.Fatalf("book scope: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do("GET", "/api/v1/bookings", admin, ""); rec.Code != http.StatusOK {
		t.Fatalf("admin scope reads: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/v1/openapi.json", book, ""); rec.Code != http.StatusOK {
		t.Fatalf("openapi with any scope: %d", rec.Code)
	}
}

func TestRoutingProblems(t *testing.T) {
	e := newEnv(t, "data")
	tok := e.token(ops.ScopeAdmin)
	wantProblem(t, e.do("GET", "/api/v1/nope", tok, ""), http.StatusNotFound, CodeNotFound)
	rec := e.do("DELETE", "/api/v1/bookings", tok, "")
	wantProblem(t, rec, http.StatusMethodNotAllowed, CodeMethodNotAllowed)
	if allow := rec.Header().Get("Allow"); allow != "GET, POST" {
		t.Errorf("Allow %q", allow)
	}
	wantProblem(t, e.do("GET", "/api/v1/bookings/abc", tok, ""), http.StatusNotFound, CodeNotFound)
	wantProblem(t, e.do("GET", "/api/v1/bookings/99", tok, ""), http.StatusNotFound, CodeNotFound)
	wantProblem(t, e.do("GET", "/api/v1/types/nope", tok, ""), http.StatusNotFound, CodeNotFound)
	wantProblem(t, e.do("GET", "/api/v1/types/nope/slots", tok, ""), http.StatusNotFound, CodeNotFound)
}

func TestTypesAndSlots(t *testing.T) {
	e := newEnv(t, "data")
	tok := e.token(ops.ScopeRead)

	rec := e.do("GET", "/api/v1/types", tok, "")
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body.String())
	}
	types := decodeAs[struct{ Types []eventTypeJSON }](t, rec).Types
	if len(types) != 2 {
		t.Fatalf("types %+v", types)
	}
	rec = e.do("GET", "/api/v1/types/intro-call", tok, "")
	et := decodeAs[eventTypeJSON](t, rec)
	if et.Slug != "intro-call" || et.LengthMinutes != 30 || et.TimeZone != "America/New_York" || et.NeedsAddress {
		t.Fatalf("type %+v", et)
	}

	rec = e.do("GET", "/api/v1/types/intro-call/slots?from=2027-03-12&to=2027-03-12", tok, "")
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body.String())
	}
	got := decodeAs[slotsJSON](t, rec)
	if got.From != "2027-03-12" || got.To != "2027-03-12" || len(got.Slots) == 0 || got.Slots[0].Start != at9 {
		t.Fatalf("slots %+v", got)
	}
	for _, s := range got.Slots {
		if s.Kind != string(slots.KindExact) {
			t.Errorf("slot %+v", s)
		}
	}

	// Default range: today to a week later, in the type's zone.
	rec = e.do("GET", "/api/v1/types/intro-call/slots", tok, "")
	got = decodeAs[slotsJSON](t, rec)
	if got.From != "2027-03-01" || got.To != "2027-03-08" {
		t.Fatalf("default range %s..%s", got.From, got.To)
	}

	for _, q := range []string{"from=12-03-2027", "to=x", "from=2027-03-12&to=2027-03-11", "from=2027-03-01&to=2027-06-01"} {
		p := wantProblem(t, e.do("GET", "/api/v1/types/intro-call/slots?"+q, tok, ""), http.StatusUnprocessableEntity, CodeInvalidField)
		if p.Field == "" {
			t.Errorf("%s: no field", q)
		}
	}
}

func TestVisitSlotsOutsideArea(t *testing.T) {
	e := newEnv(t, "service")
	tok := e.token(ops.ScopeRead)
	p := wantProblem(t, e.do("GET", "/api/v1/types/service-visit/slots?postal_code=90210", tok, ""), http.StatusUnprocessableEntity, CodeOutsideArea)
	if !strings.Contains(p.Detail, "We do not travel to that area yet") {
		t.Errorf("detail %q", p.Detail)
	}
	rec := e.do("GET", "/api/v1/types/service-visit/slots?postal_code=32101&from=2027-03-12&to=2027-03-12", tok, "")
	got := decodeAs[slotsJSON](t, rec)
	if rec.Code != http.StatusOK || got.Postal != "32101" || len(got.Slots) == 0 || got.Slots[0].Kind != "window" || got.Slots[0].CapacityLeft == 0 {
		t.Fatalf("inside area: %d %s", rec.Code, rec.Body.String())
	}
}

func TestBookingLifecycle(t *testing.T) {
	e := newEnv(t, "data")
	tok := e.token(ops.ScopeRead, ops.ScopeBook)
	body := `{"event_type":"intro-call","start":"` + at9 + `","name":"Ann Avery","email":"ann@example.com","note":"hi"}`

	rec := e.do("POST", "/api/v1/bookings", tok, body)
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Code, rec.Body.String())
	}
	b := decodeAs[bookingJSON](t, rec)
	if b.ID == 0 || b.Status != "confirmed" || b.Start != at9 || b.TimeZone != "America/New_York" || b.Note != "hi" {
		t.Fatalf("booking %+v", b)
	}
	if loc := rec.Header().Get("Location"); loc != "/api/v1/bookings/1" {
		t.Errorf("Location %q", loc)
	}
	// The visitor's secret links never come back.
	stored, _ := e.svc.Get(context.Background(), booking.ByID(b.ID))
	for _, secret := range []string{stored.CancelToken, stored.RescheduleToken} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatal("response carries a visitor token")
		}
	}

	// The same slot again is taken.
	wantProblem(t, e.do("POST", "/api/v1/bookings", tok, body), http.StatusConflict, CodeSlotTaken)

	rec = e.do("GET", "/api/v1/bookings/1", tok, "")
	if decodeAs[bookingJSON](t, rec).Name != "Ann Avery" {
		t.Fatal(rec.Body.String())
	}
	rec = e.do("GET", "/api/v1/bookings", tok, "")
	if list := decodeAs[struct{ Bookings []bookingJSON }](t, rec).Bookings; len(list) != 1 {
		t.Fatalf("list %+v", list)
	}

	rec = e.do("POST", "/api/v1/bookings/1/reschedule", tok, `{"start":"`+at10+`"}`)
	if rec.Code != http.StatusOK || decodeAs[bookingJSON](t, rec).Start != at10 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	moved, _ := e.svc.Get(context.Background(), booking.ByID(1))
	if moved.ChangedBy != booking.ChangedByOwner {
		t.Errorf("changed by %q", moved.ChangedBy)
	}
	wantProblem(t, e.do("POST", "/api/v1/bookings/1/reschedule", tok, `{"start":"2027-03-12T03:00:00Z"}`), http.StatusConflict, CodeSlotTaken)

	rec = e.do("POST", "/api/v1/bookings/1/cancel", tok, "")
	if rec.Code != http.StatusOK || decodeAs[bookingJSON](t, rec).Status != "cancelled" {
		t.Fatal(rec.Code, rec.Body.String())
	}
	// A retried cancel answers the same.
	if rec := e.do("POST", "/api/v1/bookings/1/cancel", tok, ""); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	if list := decodeAs[struct{ Bookings []bookingJSON }](t, e.do("GET", "/api/v1/bookings", tok, "")).Bookings; len(list) != 0 {
		t.Fatalf("upcoming after cancel %+v", list)
	}
	if list := decodeAs[struct{ Bookings []bookingJSON }](t, e.do("GET", "/api/v1/bookings?status=all", tok, "")).Bookings; len(list) != 1 {
		t.Fatalf("all after cancel %+v", list)
	}
	wantProblem(t, e.do("GET", "/api/v1/bookings?status=gone", tok, ""), http.StatusUnprocessableEntity, CodeInvalidField)
	wantProblem(t, e.do("POST", "/api/v1/bookings/1/reschedule", tok, `{"start":"`+at9+`"}`), http.StatusUnprocessableEntity, CodeInvalidField)
}

func TestCreateBookingValidation(t *testing.T) {
	e := newEnv(t, "data")
	tok := e.token(ops.ScopeBook)
	for name, tc := range map[string]struct {
		body   string
		status int
		code   string
		field  string
	}{
		"not json":      {`{`, 400, CodeBadRequest, ""},
		"unknown field": {`{"event_type":"intro-call","start":"` + at9 + `","name":"A","email":"a@example.com","emial":"x"}`, 400, CodeBadRequest, ""},
		"two values":    {`{} {}`, 400, CodeBadRequest, ""},
		"no type":       {`{"start":"` + at9 + `"}`, 422, CodeInvalidField, "event_type"},
		"bad start":     {`{"event_type":"intro-call","start":"tomorrow"}`, 422, CodeInvalidField, "start"},
		"bad email":     {`{"event_type":"intro-call","start":"` + at9 + `","name":"A","email":"nope"}`, 422, CodeInvalidField, "email"},
		"unknown type":  {`{"event_type":"nope","start":"` + at9 + `","name":"A","email":"a@example.com"}`, 404, CodeNotFound, ""},
		"closed slot":   {`{"event_type":"intro-call","start":"2027-03-12T03:00:00Z","name":"A","email":"a@example.com"}`, 409, CodeSlotTaken, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p := wantProblem(t, e.do("POST", "/api/v1/bookings", tok, tc.body), tc.status, tc.code)
			if p.Field != tc.field {
				t.Errorf("field %q, want %q", p.Field, tc.field)
			}
		})
	}

	r := httptest.NewRequest("POST", "/api/v1/bookings", strings.NewReader("event_type=intro-call"))
	r.Header.Set("Authorization", "Bearer "+tok)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	wantProblem(t, rec, http.StatusUnsupportedMediaType, CodeBadRequest)

	big := `{"event_type":"intro-call","note":"` + strings.Repeat("x", maxBody) + `"}`
	wantProblem(t, e.do("POST", "/api/v1/bookings", tok, big), http.StatusBadRequest, CodeBadRequest)
}

func TestIdempotencyKey(t *testing.T) {
	e := newEnv(t, "data")
	tok, other := e.token(ops.ScopeBook), e.token(ops.ScopeBook)
	body := `{"event_type":"intro-call","start":"` + at9 + `","name":"Ann Avery","email":"ann@example.com"}`

	first := e.do("POST", "/api/v1/bookings", tok, body, "Idempotency-Key", "k1")
	again := e.do("POST", "/api/v1/bookings", tok, body, "Idempotency-Key", "k1")
	if first.Code != http.StatusCreated || again.Code != http.StatusCreated ||
		decodeAs[bookingJSON](t, first).ID != decodeAs[bookingJSON](t, again).ID {
		t.Fatalf("replay: %d %s / %d %s", first.Code, first.Body, again.Code, again.Body)
	}
	// The same key from another token is a different request: the slot is gone.
	wantProblem(t, e.do("POST", "/api/v1/bookings", other, body, "Idempotency-Key", "k1"), http.StatusConflict, CodeSlotTaken)
	p := wantProblem(t, e.do("POST", "/api/v1/bookings", tok, body, "Idempotency-Key", strings.Repeat("k", 256)), http.StatusUnprocessableEntity, CodeInvalidField)
	if p.Field != "Idempotency-Key" || p.Detail != "Idempotency-Key: is longer than 255 characters" {
		t.Errorf("long key problem %+v", p)
	}
	list, _ := e.svc.List(context.Background(), booking.Filter{IncludeCancelled: true})
	if len(list) != 1 {
		t.Fatalf("%d bookings", len(list))
	}
}

func TestVisitBooking(t *testing.T) {
	e := newEnv(t, "service")
	tok := e.token(ops.ScopeRead, ops.ScopeBook)
	base := `"event_type":"service-visit","start":"2027-03-12T13:00:00Z","name":"Vic","email":"vic@example.com"`
	wantProblem(t, e.do("POST", "/api/v1/bookings", tok, `{`+base+`}`), http.StatusUnprocessableEntity, CodeInvalidField)
	wantProblem(t, e.do("POST", "/api/v1/bookings", tok,
		`{`+base+`,"phone":"555 123 4567","street":"1 Main St","city":"Town","postal_code":"90210"}`),
		http.StatusUnprocessableEntity, CodeOutsideArea)
	rec := e.do("POST", "/api/v1/bookings", tok, `{`+base+`,"phone":"555 123 4567","street":"1 Main St","city":"Town","postal_code":"32101"}`)
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if b := decodeAs[bookingJSON](t, rec); b.Zone != "north" || b.Phone == "" || b.Kind != "window" {
		t.Fatalf("visit %+v", b)
	}

	rec = e.do("GET", "/api/v1/day?date=2027-03-12", tok, "")
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body.String())
	}
	day := decodeAs[dayJSON](t, rec)
	if day.Date != "2027-03-12" || len(day.Jobs) != 1 || day.Jobs[0].Street != "1 Main St" || day.Jobs[0].TravelSource != booking.TravelNone {
		t.Fatalf("day %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"event_name"`) {
		t.Error("day job lacks event_name")
	}
	wantProblem(t, e.do("GET", "/api/v1/day?date=tomorrow", tok, ""), http.StatusUnprocessableEntity, CodeInvalidField)
	rec = e.do("GET", "/api/v1/day", tok, "")
	if rec.Code != http.StatusOK || decodeAs[dayJSON](t, rec).Date != "2027-03-01" {
		t.Fatalf("today: %d %s", rec.Code, rec.Body.String())
	}
	if err := os.Remove(filepath.Join(e.svc.DataDir, "types", "service-visit.toml")); err != nil {
		t.Fatal(err)
	}
	rec = e.do("GET", "/api/v1/day?date=2027-03-12", tok, "")
	if jobs := decodeAs[dayJSON](t, rec).Jobs; len(jobs) != 1 || jobs[0].EventName != "service-visit" {
		t.Fatalf("missing service must keep its slug in the day API: %s", rec.Body.String())
	}
}

type failingBusy struct{}

func (failingBusy) Busy(context.Context, time.Time, time.Time) ([]slots.Interval, error) {
	return nil, booking.ErrUnavailable
}

func TestUnavailableCalendar(t *testing.T) {
	e := newEnv(t, "data")
	e.svc.Busy = []booking.BusySource{failingBusy{}}
	tok := e.token(ops.ScopeAdmin)
	wantProblem(t, e.do("GET", "/api/v1/types/intro-call/slots", tok, ""), http.StatusServiceUnavailable, CodeUnavailable)
	wantProblem(t, e.do("POST", "/api/v1/bookings", tok,
		`{"event_type":"intro-call","start":"`+at9+`","name":"A","email":"a@example.com"}`), http.StatusServiceUnavailable, CodeUnavailable)
}

// TestOpenAPIMatchesRoutes keeps the document honest: every route is in it
// with the method and scope it really has, and it lists nothing more.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	e := newEnv(t, "data")
	rec := e.do("GET", "/api/v1/openapi.json", e.token(ops.ScopeRead), "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatal(rec.Code)
	}
	var doc struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]json.RawMessage
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Errorf("openapi %q", doc.OpenAPI)
	}
	type documentedOp struct {
		Scope string `json:"x-penciled-scope"`
		ID    string `json:"operationId"`
	}
	documented := map[string]documentedOp{}
	for path, pathOps := range doc.Paths {
		for method, raw := range pathOps {
			if method == "parameters" {
				continue
			}
			var op documentedOp
			if err := json.Unmarshal(raw, &op); err != nil {
				t.Fatal(err)
			}
			documented[strings.ToUpper(method)+" "+path] = op
		}
	}
	served := map[string]bool{}
	for _, rt := range e.h.table() {
		key := rt.method + " " + rt.path
		want := rt.op.Scope
		if want == "" {
			want = "any"
		}
		got, ok := documented[key]
		if !ok {
			t.Errorf("%s is not documented", key)
			continue
		}
		if got.Scope != want {
			t.Errorf("%s: documented scope %q, route needs %q", key, got.Scope, want)
		}
		if got.ID != rt.op.Name {
			t.Errorf("%s: operationId %q, route serves ops %q", key, got.ID, rt.op.Name)
		}
		served[rt.op.Name] = true
		delete(documented, key)
	}
	// Every operation of the shared contract is served, with its own scope.
	for _, op := range ops.All() {
		if !served[op.Name] {
			t.Errorf("ops %s has no route", op.Name)
		}
	}
	for key := range documented {
		t.Errorf("%s is documented but not served", key)
	}
}

// TestOpenAPIDeclaresBodyResponses: endpoints that read a JSON body declare
// 415, and createBooking's 201 declares the Location header it sends.
func TestOpenAPIDeclaresBodyResponses(t *testing.T) {
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(openAPIDoc, &doc); err != nil {
		t.Fatal(err)
	}
	type operation struct {
		Responses map[string]struct {
			Headers map[string]json.RawMessage `json:"headers"`
		} `json:"responses"`
	}
	post := func(path string) operation {
		t.Helper()
		var op operation
		if err := json.Unmarshal(doc.Paths[path]["post"], &op); err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		return op
	}
	for _, path := range []string{"/api/v1/bookings", "/api/v1/bookings/{id}/reschedule"} {
		if _, ok := post(path).Responses["415"]; !ok {
			t.Errorf("POST %s does not declare 415", path)
		}
	}
	if _, ok := post("/api/v1/bookings").Responses["201"].Headers["Location"]; !ok {
		t.Error("createBooking 201 does not declare the Location header")
	}
}
