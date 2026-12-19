package ops

import (
	"context"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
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
	ops *Service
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
	e.ops = New(e.svc, Options{Now: func() time.Time { return e.now }, Logf: t.Logf})
	return e
}

// caller makes a token with scopes and authenticates it.
func (e *env) caller(scopes ...string) (Caller, string) {
	e.t.Helper()
	raw, _, err := CreateToken(context.Background(), e.svc.Store, "test", scopes, e.now)
	if err != nil {
		e.t.Fatal(err)
	}
	c, err := e.ops.Authenticate(context.Background(), raw)
	if err != nil {
		e.t.Fatal(err)
	}
	return c, raw
}

func wantField(t *testing.T, err error, field string) {
	t.Helper()
	var ve *booking.ValidationError
	if !errors.As(err, &ve) || ve.Field != field {
		t.Fatalf("err %v, want a validation error on %q", err, field)
	}
}

// calls runs every operation once for c, so scope checks can be tested
// over the whole contract.
func (e *env) calls() map[string]func(Caller) error {
	ctx := context.Background()
	return map[string]func(Caller) error{
		OpGetToken.Name:       func(c Caller) error { _, err := e.ops.GetToken(ctx, c); return err },
		OpListEventTypes.Name: func(c Caller) error { _, err := e.ops.ListEventTypes(ctx, c); return err },
		OpGetEventType.Name:   func(c Caller) error { _, err := e.ops.GetEventType(ctx, c, "intro-call"); return err },
		OpListSlots.Name: func(c Caller) error {
			_, err := e.ops.ListSlots(ctx, c, SlotsQuery{EventType: "intro-call", From: "2027-03-12", To: "2027-03-12"})
			return err
		},
		OpListBookings.Name: func(c Caller) error { _, err := e.ops.ListBookings(ctx, c, ""); return err },
		OpCreateBooking.Name: func(c Caller) error {
			_, err := e.ops.CreateBooking(ctx, c, NewBooking{EventType: "intro-call", Start: at9, Name: "Ann", Email: "ann@example.com", IdempotencyKey: "scope"})
			return err
		},
		OpGetBooking.Name:    func(c Caller) error { _, err := e.ops.GetBooking(ctx, c, 1); return err },
		OpCancelBooking.Name: func(c Caller) error { _, err := e.ops.CancelBooking(ctx, c, 1); return err },
		OpRescheduleBooking.Name: func(c Caller) error {
			_, err := e.ops.RescheduleBooking(ctx, c, 1, at10)
			return err
		},
		OpGetDaySheet.Name: func(c Caller) error { _, err := e.ops.GetDaySheet(ctx, c, "2027-03-12"); return err },
	}
}

func TestEveryOperationChecksItsScope(t *testing.T) {
	e := newEnv(t, "data")
	calls := e.calls()
	var names []string
	for _, op := range All() {
		names = append(names, op.Name)
		if _, ok := calls[op.Name]; !ok {
			t.Errorf("%s is not exercised", op.Name)
		}
		if op.Scope != "" && !slices.Contains(Scopes, op.Scope) {
			t.Errorf("%s: unknown scope %q", op.Name, op.Scope)
		}
	}
	for name := range calls {
		if !slices.Contains(names, name) {
			t.Errorf("%s is not in All()", name)
		}
	}

	read, _ := e.caller(ScopeRead)
	book, _ := e.caller(ScopeBook)
	admin, _ := e.caller(ScopeAdmin)
	for _, op := range All() {
		call := calls[op.Name]
		var se *ScopeError
		if err := call(Caller{}); !errors.As(err, &se) {
			t.Errorf("%s: zero caller: %v", op.Name, err)
		}
		for _, c := range []Caller{read, book} {
			err := call(c)
			if c.Can(op) == errors.As(err, &se) {
				t.Errorf("%s with %v: can=%v err=%v", op.Name, c.token.Scopes, c.Can(op), err)
			}
			if se != nil && (se.Scope != op.Scope || !strings.Contains(se.Error(), op.Scope)) {
				t.Errorf("%s: scope error %+v", op.Name, se)
			}
		}
		if err := call(admin); errors.As(err, &se) {
			t.Errorf("%s: admin refused: %v", op.Name, err)
		}
	}
	if read.Can(OpCreateBooking) || !book.Can(OpCreateBooking) || book.Can(OpListBookings) || !read.Can(OpGetToken) || !book.Can(OpGetToken) {
		t.Error("Can")
	}
}

func TestAuthenticate(t *testing.T) {
	e := newEnv(t, "data")
	c, raw := e.caller(ScopeRead)
	if !strings.HasPrefix(raw, TokenPrefix) || !WellFormed(raw) || c.TokenID() == 0 {
		t.Fatalf("token %q caller %+v", raw, c)
	}
	ctx := context.Background()
	for name, bad := range map[string]string{
		"empty":     "",
		"short":     "pen_v1_short",
		"unknown":   TokenPrefix + strings.Repeat("a", len(raw)-len(TokenPrefix)),
		"no prefix": strings.TrimPrefix(raw, TokenPrefix),
		"upper":     strings.ToUpper(raw),
	} {
		if _, err := e.ops.Authenticate(ctx, bad); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("%s: %v", name, err)
		}
	}
	st, _ := e.svc.Store.APITokenByHash(ctx, HashToken(raw))
	if !st.LastUsed.Equal(fixedNow) {
		t.Errorf("last used %v", st.LastUsed)
	}
	info, err := e.ops.GetToken(ctx, c)
	if err != nil || info.Name != "test" || !slices.Equal(info.Scopes, []string{"read"}) || !info.CreatedAt.Equal(fixedNow) {
		t.Fatalf("info %+v %v", info, err)
	}
	if strings.Contains(fmt.Sprintf("%+v", info), raw) || strings.Contains(fmt.Sprintf("%+v", info), st.Hash) {
		t.Error("token info carries the token or its hash")
	}
	if _, err := e.svc.Store.RevokeAPIToken(ctx, st.ID, e.now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ops.Authenticate(ctx, raw); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("revoked: %v", err)
	}
}

func TestIdempotentCreate(t *testing.T) {
	e := newEnv(t, "data")
	ctx := context.Background()
	c, _ := e.caller(ScopeBook)
	other, _ := e.caller(ScopeBook)
	in := NewBooking{EventType: "intro-call", Start: at9, Name: "Ann Avery", Email: "ann@example.com", IdempotencyKey: "k1"}

	first, err := e.ops.CreateBooking(ctx, c, in)
	if err != nil {
		t.Fatal(err)
	}
	in.IdempotencyKey = "  k1 " // trimmed: the same key
	again, err := e.ops.CreateBooking(ctx, c, in)
	if err != nil || again.ID != first.ID {
		t.Fatalf("replay: %+v %v", again, err)
	}
	// The same key from another token is another request: the slot is gone.
	if _, err := e.ops.CreateBooking(ctx, other, in); !errors.Is(err, booking.ErrSlotTaken) {
		t.Fatalf("other token: %v", err)
	}
	in.IdempotencyKey = strings.Repeat("k", MaxIdempotencyKey+1)
	_, err = e.ops.CreateBooking(ctx, c, in)
	wantField(t, err, FieldIdempotencyKey)

	if got := idempotencyKey("h", "k1"); got == "k1" || !strings.HasPrefix(got, "api:") || got == idempotencyKey("h2", "k1") {
		t.Errorf("idempotencyKey = %q", got)
	}
	if idempotencyKey("h", "") != "" {
		t.Error("an empty key is no key")
	}
	if list, _ := e.svc.List(ctx, booking.Filter{IncludeCancelled: true}); len(list) != 1 {
		t.Fatalf("%d bookings", len(list))
	}
}

func TestBookingConflictsAndRetries(t *testing.T) {
	e := newEnv(t, "data")
	ctx := context.Background()
	c, _ := e.caller(ScopeRead, ScopeBook)
	in := NewBooking{EventType: "intro-call", Start: at9, Name: "Ann Avery", Email: "ann@example.com"}

	b, err := e.ops.CreateBooking(ctx, c, in)
	if err != nil || b.Status != "confirmed" || b.TimeZone != "America/New_York" {
		t.Fatalf("%+v %v", b, err)
	}
	if _, err := e.ops.CreateBooking(ctx, c, in); !errors.Is(err, booking.ErrSlotTaken) {
		t.Fatalf("double book: %v", err)
	}
	if _, err := e.ops.RescheduleBooking(ctx, c, b.ID, "2027-03-12T03:00:00Z"); !errors.Is(err, booking.ErrSlotTaken) {
		t.Fatalf("closed slot: %v", err)
	}
	moved, err := e.ops.RescheduleBooking(ctx, c, b.ID, at10)
	if err != nil || !moved.Start.Equal(time.Date(2027, 3, 12, 15, 0, 0, 0, time.UTC)) || moved.ChangedBy != booking.ChangedByOwner {
		t.Fatalf("moved %+v %v", moved, err)
	}
	for range 2 { // a retried cancel answers the same
		got, err := e.ops.CancelBooking(ctx, c, b.ID)
		if err != nil || got.Status != "cancelled" {
			t.Fatalf("cancel %+v %v", got, err)
		}
	}
	if list, err := e.ops.ListBookings(ctx, c, "upcoming"); err != nil || len(list) != 0 {
		t.Fatalf("upcoming %+v %v", list, err)
	}
	if list, err := e.ops.ListBookings(ctx, c, "all"); err != nil || len(list) != 1 {
		t.Fatalf("all %+v %v", list, err)
	}
}

func TestValidationAndNotFound(t *testing.T) {
	e := newEnv(t, "data")
	ctx := context.Background()
	c, _ := e.caller(ScopeAdmin)

	for _, id := range []int64{0, -1, 99} {
		if _, err := e.ops.GetBooking(ctx, c, id); !errors.Is(err, booking.ErrNotFound) {
			t.Errorf("get %d: %v", id, err)
		}
		if _, err := e.ops.CancelBooking(ctx, c, id); !errors.Is(err, booking.ErrNotFound) {
			t.Errorf("cancel %d: %v", id, err)
		}
		if _, err := e.ops.RescheduleBooking(ctx, c, id, at9); !errors.Is(err, booking.ErrNotFound) {
			t.Errorf("reschedule %d: %v", id, err)
		}
	}
	_, err := e.ops.GetEventType(ctx, c, "nope")
	var nf *NotFoundError
	if !errors.As(err, &nf) || !errors.Is(err, booking.ErrNotFound) || err.Error() != `no event type "nope"` {
		t.Errorf("type: %v", err)
	}
	if _, err := e.ops.ListSlots(ctx, c, SlotsQuery{EventType: "nope", From: "bad"}); !errors.Is(err, booking.ErrNotFound) {
		t.Errorf("slots of unknown type before field checks: %v", err)
	}
	for q, field := range map[SlotsQuery]string{
		{EventType: "intro-call", From: "12-03-2027"}:                   "from",
		{EventType: "intro-call", To: "x"}:                              "to",
		{EventType: "intro-call", From: "2027-03-12", To: "2027-03-11"}: "to",
		{EventType: "intro-call", From: "2027-03-01", To: "2027-06-01"}: "to",
	} {
		_, err := e.ops.ListSlots(ctx, c, q)
		wantField(t, err, field)
	}
	_, err = e.ops.ListBookings(ctx, c, "gone")
	wantField(t, err, "status")
	_, err = e.ops.GetDaySheet(ctx, c, "tomorrow")
	wantField(t, err, "date")
	for _, tc := range []struct {
		in    NewBooking
		field string
	}{
		{NewBooking{Start: at9}, "event_type"},
		{NewBooking{EventType: " ", Start: at9}, "event_type"},
		{NewBooking{EventType: "intro-call", Start: "tomorrow"}, "start"},
		{NewBooking{EventType: "intro-call", Start: at9, Name: "A", Email: "nope"}, "email"},
		{NewBooking{EventType: "intro-call", Start: at9, Name: "A", Email: "a@example.com", Answers: map[string]string{"nope": "x"}}, "answers.nope"},
	} {
		_, err := e.ops.CreateBooking(ctx, c, tc.in)
		wantField(t, err, tc.field)
	}
	// As over HTTP, the new start is checked before the booking is looked up.
	_, err = e.ops.RescheduleBooking(ctx, c, 1, "soon")
	wantField(t, err, "start")

	// Default range: today to a week later, in the type's zone.
	got, err := e.ops.ListSlots(ctx, c, SlotsQuery{EventType: "intro-call"})
	if err != nil || got.From.Format("2006-01-02") != "2027-03-01" || got.To.Format("2006-01-02") != "2027-03-08" || got.PostalCode != "" {
		t.Fatalf("default %+v %v", got, err)
	}
	// A meeting ignores a postal code.
	got, err = e.ops.ListSlots(ctx, c, SlotsQuery{EventType: "intro-call", From: "2027-03-12", To: "2027-03-12", PostalCode: "90210"})
	if err != nil || got.PostalCode != "" || len(got.Slots) == 0 || got.Slots[0].Kind != slots.KindExact {
		t.Fatalf("meeting %+v %v", got, err)
	}
}

func TestPostalZoneAndTravel(t *testing.T) {
	e := newEnv(t, "service")
	ctx := context.Background()
	c, _ := e.caller(ScopeRead, ScopeBook)

	_, err := e.ops.ListSlots(ctx, c, SlotsQuery{EventType: "service-visit", PostalCode: "90210"})
	var oa *booking.OutsideAreaError
	if !errors.As(err, &oa) || !strings.Contains(oa.Message, "We do not travel to that area yet") {
		t.Fatalf("outside: %v", err)
	}
	got, err := e.ops.ListSlots(ctx, c, SlotsQuery{EventType: "service-visit", PostalCode: " 32101 ", From: "2027-03-12", To: "2027-03-12"})
	if err != nil || got.PostalCode != "32101" || len(got.Slots) == 0 || got.Slots[0].Kind != slots.KindWindow || got.Slots[0].CapacityLeft == 0 {
		t.Fatalf("inside %+v %v", got, err)
	}

	visit := NewBooking{EventType: "service-visit", Start: "2027-03-12T13:00:00Z", Name: "Vic", Email: "vic@example.com"}
	_, err = e.ops.CreateBooking(ctx, c, visit)
	var ve *booking.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("visit without phone/address: %v", err)
	}
	visit.Phone, visit.Street, visit.City, visit.PostalCode = "555 123 4567", "1 Main St", "Town", "90210"
	if _, err := e.ops.CreateBooking(ctx, c, visit); !errors.As(err, &oa) {
		t.Fatalf("visit outside: %v", err)
	}
	visit.PostalCode = "32101"
	b, err := e.ops.CreateBooking(ctx, c, visit)
	if err != nil || b.Zone != "north" || b.Kind != "window" || b.Phone == "" {
		t.Fatalf("visit %+v %v", b, err)
	}

	sheet, err := e.ops.GetDaySheet(ctx, c, "2027-03-12")
	if err != nil || sheet.Date.Format("2006-01-02") != "2027-03-12" || len(sheet.Jobs) != 1 {
		t.Fatalf("day %+v %v", sheet, err)
	}
	if j := sheet.Jobs[0]; j.Street != "1 Main St" || j.TravelSource != booking.TravelNone || j.EventName == "" || j.Length == 0 {
		t.Fatalf("job %+v", j)
	}
	sheet, err = e.ops.GetDaySheet(ctx, c, "")
	if err != nil || sheet.Date.Format("2006-01-02") != "2027-03-01" || sheet.Jobs == nil {
		t.Fatalf("today %+v %v", sheet, err)
	}
}

type failingBusy struct{}

func (failingBusy) Busy(context.Context, time.Time, time.Time) ([]slots.Interval, error) {
	return nil, booking.ErrUnavailable
}

func TestUnreadableCalendarBlocks(t *testing.T) {
	e := newEnv(t, "data")
	e.svc.Busy = []booking.BusySource{failingBusy{}}
	ctx := context.Background()
	c, _ := e.caller(ScopeAdmin)
	if _, err := e.ops.ListSlots(ctx, c, SlotsQuery{EventType: "intro-call"}); !errors.Is(err, booking.ErrUnavailable) {
		t.Errorf("slots: %v", err)
	}
	if _, err := e.ops.CreateBooking(ctx, c, NewBooking{EventType: "intro-call", Start: at9, Name: "A", Email: "a@example.com"}); !errors.Is(err, booking.ErrUnavailable) {
		t.Errorf("book: %v", err)
	}
}

// TestNoVisitorSecrets: nothing ops returns has a field for a visitor's
// cancel or reschedule token, the invite UID or a token hash, and a
// returned booking never carries the stored secrets.
func TestNoVisitorSecrets(t *testing.T) {
	var check func(reflect.Type, string)
	seen := map[reflect.Type]bool{}
	check = func(typ reflect.Type, path string) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || seen[typ] || typ.PkgPath() != reflect.TypeFor[Booking]().PkgPath() {
			return
		}
		seen[typ] = true
		for f := range typ.Fields() {
			name := strings.ToLower(f.Name)
			for _, bad := range []string{"token", "hash", "secret", "uid"} {
				if strings.Contains(name, bad) {
					t.Errorf("%s.%s may carry a secret", path, f.Name)
				}
			}
			check(f.Type, path+"."+f.Name)
		}
	}
	for _, v := range []any{Booking{}, DaySheet{}, DayJob{}, TokenInfo{}, Slots{}} {
		check(reflect.TypeOf(v), reflect.TypeOf(v).Name())
	}

	e := newEnv(t, "data")
	ctx := context.Background()
	c, _ := e.caller(ScopeAdmin)
	b, err := e.ops.CreateBooking(ctx, c, NewBooking{EventType: "intro-call", Start: at9, Name: "Ann", Email: "ann@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := e.svc.Get(ctx, booking.ByID(b.ID))
	list, _ := e.ops.ListBookings(ctx, c, "all")
	sheet, _ := e.ops.GetDaySheet(ctx, c, "2027-03-12")
	all := fmt.Sprintf("%+v %+v %+v", b, list, sheet)
	for _, secret := range []string{stored.CancelToken, stored.RescheduleToken, stored.InviteUID} {
		if secret == "" || strings.Contains(all, secret) {
			t.Fatalf("a visitor secret is shown (or missing from the store): %q", secret)
		}
	}
}

// TestNoTransport: ops knows nothing of HTTP, so it cannot read a cookie or
// a header; transports hand it only the bearer token.
func TestNoTransport(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasPrefix(path, "net/http") || strings.HasSuffix(path, "/internal/api") ||
				strings.HasSuffix(path, "/internal/admin") || strings.HasSuffix(path, "/internal/web") {
				t.Errorf("%s imports %s", name, path)
			}
		}
	}
}

func TestParseScopes(t *testing.T) {
	for in, want := range map[string][]string{
		"read":            {"read"},
		"book, read,read": {"read", "book"},
		"ADMIN":           {"admin"},
	} {
		got, err := ParseScopes(in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ParseScopes(%q) = %v, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", " , ", "write", "read,owner"} {
		if _, err := ParseScopes(bad); err == nil {
			t.Errorf("ParseScopes(%q) accepted", bad)
		}
	}
	if !HasScope([]string{"admin"}, ScopeBook) || HasScope([]string{"read"}, ScopeBook) || HasScope([]string{"book"}, ScopeRead) || HasScope([]string{"read"}, "") {
		t.Error("HasScope")
	}
}

func TestDateOverridesListAndBook(t *testing.T) {
	e := newEnv(t, "data")
	c, _ := e.caller(ScopeRead, ScopeBook)
	f, err := os.OpenFile(filepath.Join(e.svc.DataDir, "config.toml"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`
[[override]]
date="2027-03-12"
hours=["10:00-10:30","15:00-15:30"]
[[override]]
date="2027-03-13"
hours=["10:00-10:30"]
[[override]]
date="2027-03-15"
closed=true
`)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := e.ops.ListSlots(t.Context(), c, SlotsQuery{EventType: "intro-call", From: "2027-03-12", To: "2027-03-15"})
	if err != nil || len(got.Slots) != 3 || got.Slots[0].Start.Format(time.RFC3339) != at10 || got.Slots[2].Start.Day() != 13 {
		t.Fatalf("slots: %v %v", got.Slots, err)
	}
	in := NewBooking{EventType: "intro-call", Name: "Ann", Email: "ann@example.com", Start: at9, IdempotencyKey: "weekday"}
	if _, err := e.ops.CreateBooking(t.Context(), c, in); !errors.Is(err, booking.ErrSlotTaken) {
		t.Fatalf("replaced hours: %v", err)
	}
	in.Start = "2027-03-13T15:00:00Z"
	if _, err := e.ops.CreateBooking(t.Context(), c, in); err != nil {
		t.Fatal(err)
	}
}
