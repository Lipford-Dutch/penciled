package calendar

import (
	"encoding/json"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakegoogle"
)

func gTimeAt(s string) fakegoogle.Time { return fakegoogle.Time{DateTime: s} }

func TestConnectStoresToken(t *testing.T) {
	e := newEnv(t, googleTOML)
	if Connected(e.dir) {
		t.Fatal("connected before connect")
	}
	e.connect(t)
	if !Connected(e.dir) {
		t.Fatal("not connected after connect")
	}
	for _, s := range Scopes {
		if !strings.Contains(e.google.Scope(), s) {
			t.Errorf("scope %q not requested: %q", s, e.google.Scope())
		}
	}
	dir := filepath.Join(e.dir, "secrets")
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("secrets mode = %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Join(e.dir, TokenFile)); fi.Mode().Perm() != 0o600 {
		t.Errorf("token mode = %v", fi.Mode().Perm())
	}
	g, err := OpenGoogle(e.dir, loadCfg(t, e.dir).Calendar.Google, e.ep)
	if err != nil {
		t.Fatal(err)
	}
	cals, err := g.Calendars(ctx)
	if err != nil || len(cals) != 1 || !cals[0].Primary {
		t.Errorf("Calendars = %v, %v", cals, err)
	}
	if err := DeleteToken(e.dir); err != nil || Connected(e.dir) {
		t.Errorf("disconnect: %v", err)
	}
	if err := DeleteToken(e.dir); err != nil {
		t.Errorf("second disconnect: %v", err)
	}
}

func TestConnectRejectsBadAnswers(t *testing.T) {
	e := newEnv(t, googleTOML)
	g := loadCfg(t, e.dir).Calendar.Google
	answer := func(query func(state string) string) error {
		return Connect(ctx, e.dir, g, e.ep, &strings.Builder{}, func(authURL string) {
			u, _ := neturl.Parse(authURL)
			q := u.Query()
			resp, err := http.Get(q.Get("redirect_uri") + "?" + query(q.Get("state")))
			if err == nil {
				resp.Body.Close()
			}
		})
	}
	if err := answer(func(string) string { return "code=x&state=forged" }); err == nil || !strings.Contains(err.Error(), "state mismatch") {
		t.Errorf("forged state err = %v", err)
	}
	if err := answer(func(st string) string { return "error=access_denied&state=" + st }); err == nil || !strings.Contains(err.Error(), "access_denied") {
		t.Errorf("denied sign-in err = %v", err)
	}
	if err := answer(func(st string) string { return "code=bogus&state=" + st }); err == nil || !strings.Contains(err.Error(), "invalid_grant") {
		t.Errorf("bad code err = %v", err)
	}
	if Connected(e.dir) {
		t.Error("token stored after a failed sign-in")
	}
}

func TestGoogleBusyPagingAndSkips(t *testing.T) {
	e := newEnv(t, googleTOML)
	e.connect(t)
	f := e.google
	f.Put("primary", fakegoogle.Event{ID: "a", Start: gTimeAt("2027-03-12T14:00:00Z"), End: gTimeAt("2027-03-12T14:30:00Z")})
	f.Put("primary", fakegoogle.Event{ID: "b", Start: gTimeAt("2027-03-12T09:00:00-05:00"), End: gTimeAt("2027-03-12T09:30:00-05:00")})
	f.Put("primary", fakegoogle.Event{ID: "free", Transparency: "transparent", Start: gTimeAt("2027-03-12T16:00:00Z"), End: gTimeAt("2027-03-12T17:00:00Z")})
	f.Put("primary", fakegoogle.Event{ID: "no", Attendees: []fakegoogle.Attendee{{Self: true, ResponseStatus: "declined"}},
		Start: gTimeAt("2027-03-12T18:00:00Z"), End: gTimeAt("2027-03-12T19:00:00Z")})
	f.Put("primary", fakegoogle.Event{ID: "day", Start: fakegoogle.Time{Date: "2027-03-15"}, End: fakegoogle.Time{Date: "2027-03-16"}})
	f.Put("primary", fakegoogle.Event{ID: "late", Start: gTimeAt("2027-03-20T14:00:00Z"), End: gTimeAt("2027-03-20T15:00:00Z")})
	f.Put("primary", fakegoogle.Event{ID: "gone", Status: "cancelled", Start: gTimeAt("2027-03-12T20:00:00Z"), End: gTimeAt("2027-03-12T21:00:00Z")})
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	ivs, err := NewBusy(e.dir, e.st).Busy(ctx, now, now.Add(30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	// "a" and "b" are the same half hour; the all-day event is the whole
	// New York day (EDT after 03-14).
	if got := spans(ivs); got != "03-12T14:00/03-12T14:30 03-12T14:00/03-12T14:30 03-15T04:00/03-16T04:00 03-20T14:00/03-20T15:00" {
		t.Errorf("busy = %s", got)
	}
	lists := 0
	for _, r := range f.Requests() {
		if strings.HasPrefix(r, "GET /calendar/v3/calendars/primary/events") {
			lists++
		}
	}
	if lists != 3 { // 5 live events at 2 a page
		t.Errorf("list requests = %d, want 3 pages", lists)
	}
}

func TestGoogleTokenRefreshAndRevoke(t *testing.T) {
	e := newEnv(t, googleTOML)
	e.connect(t)
	// Age the stored access token so the next call must refresh it.
	path := filepath.Join(e.dir, TokenFile)
	var tok oauth2.Token
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &tok); err != nil {
		t.Fatal(err)
	}
	old := tok.AccessToken
	tok.Expiry = time.Now().Add(-time.Hour)
	if err := SaveToken(e.dir, &tok); err != nil {
		t.Fatal(err)
	}
	if err := e.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	_ = json.Unmarshal(data, &tok)
	if tok.AccessToken == old || tok.RefreshToken == "" || !tok.Expiry.After(time.Now()) {
		t.Errorf("refreshed token not saved: %+v", tok)
	}

	// A revoked sign-in fails plainly, keeps the data and shows in the state.
	e.google.Revoke()
	tok.Expiry = time.Now().Add(-time.Hour)
	_ = SaveToken(e.dir, &tok)
	err := e.syncer().SyncOnce(ctx)
	if err == nil || !strings.Contains(err.Error(), "Google sign-in has expired; run `penciled connect google`") {
		t.Fatalf("revoked sync err = %v", err)
	}
	states, _ := States(ctx, loadCfg(t, e.dir), e.st)
	if states[0].Status != StatusFailing || states[0].Error != string(ErrSignInExpired) {
		t.Errorf("state = %+v", states[0])
	}
	// Without any token the source cannot sync at all.
	if err := DeleteToken(e.dir); err != nil {
		t.Fatal(err)
	}
	if err := e.syncer().SyncOnce(ctx); err == nil || !strings.Contains(err.Error(), string(ErrNotConnected)) {
		t.Errorf("sync after disconnect: %v, want not connected", err)
	}

	// Access removed while the stored access token has not run out yet, as
	// when the owner removes penciled at myaccount.google.com: Google answers
	// 401 to the API call itself. That is the same plain message, not a raw
	// "HTTP 401".
	e3 := newEnv(t, googleTOML)
	e3.connect(t)
	if err := e3.syncer().SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	e3.google.Revoke()
	err = e3.syncer().SyncOnce(ctx)
	if err == nil || !strings.Contains(err.Error(), string(ErrSignInExpired)) || strings.Contains(err.Error(), "401") {
		t.Fatalf("revoked with a live access token: sync err = %v", err)
	}
	if states, _ := States(ctx, loadCfg(t, e3.dir), e3.st); states[0].Status != StatusFailing || states[0].Error != string(ErrSignInExpired) {
		t.Errorf("state = %+v", states[0])
	}

	e2 := newEnv(t, googleTOML)
	if err := e2.syncer().SyncOnce(ctx); err == nil || !strings.Contains(err.Error(), string(ErrNotConnected)) {
		t.Errorf("unconnected sync err = %v", err)
	}
}
