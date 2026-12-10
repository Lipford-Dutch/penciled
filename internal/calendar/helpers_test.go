package calendar

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakegoogle"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakeics"
)

var ctx = context.Background()

// now is the fixed clock of the tests (2027-03-01 07:00 EST).
var now = mustTime("2027-03-01T12:00:00Z")

// Fixture slots on Friday 2027-03-12 (EST, UTC-5).
var (
	call9  = mustTime("2027-03-12T14:00:00Z") // intro-call 09:00
	call10 = mustTime("2027-03-12T15:00:00Z") // intro-call 10:00
	visit8 = mustTime("2027-03-12T13:00:00Z") // estimate-visit 08:00-10:00, capacity 2
)

// env is a data folder wired to a fake ICS server and a fake Google.
type env struct {
	dir    string
	feeds  string // folder served by the ICS fake
	icsURL string
	st     *store.Store
	google *fakegoogle.Fake
	ep     Endpoints
}

// newEnv copies testdata/data, appends extra to config.toml (with %ICS%
// replaced by the ICS fake's address) and opens the store.
func newEnv(t *testing.T, extra string) *env {
	t.Helper()
	e := &env{dir: t.TempDir(), feeds: t.TempDir(), google: fakegoogle.New("client-1", "secret-1")}
	if err := os.CopyFS(e.dir, os.DirFS(filepath.Join("..", "..", "testdata", "data"))); err != nil {
		t.Fatal(err)
	}
	ics := httptest.NewServer(fakeics.Handler(e.feeds))
	t.Cleanup(ics.Close)
	e.icsURL = ics.URL
	gs := httptest.NewServer(e.google.Handler())
	t.Cleanup(gs.Close)
	e.ep = Endpoints{AuthURL: gs.URL + "/o/oauth2/auth", TokenURL: gs.URL + "/token", APIBase: gs.URL + "/calendar/v3"}

	cfg := filepath.Join(e.dir, "config.toml")
	body, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	extra = strings.ReplaceAll(extra, "%ICS%", ics.URL)
	if err := os.WriteFile(cfg, append(body, []byte("\n"+extra)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.dir, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.dir, "secrets", "google_client_secret"), []byte("secret-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if e.st, err = store.Open(ctx, e.dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.st.Close() })
	return e
}

const googleTOML = `[calendar.google]
client_id = "client-1"
client_secret_file = "secrets/google_client_secret"
`

const icsTOML = `[[calendar.ics]]
name = "work"
url = "%ICS%/work.ics"
`

func (e *env) writeFeed(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.feeds, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// connect signs in to the fake through the real loopback flow, with the
// browser step done by an HTTP client.
func (e *env) connect(t *testing.T) {
	t.Helper()
	cfg := loadCfg(t, e.dir)
	err := Connect(ctx, e.dir, cfg.Calendar.Google, e.ep, io.Discard, func(u string) {
		resp, err := http.Get(u)
		if err == nil {
			resp.Body.Close()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (e *env) syncer() *Syncer {
	return &Syncer{
		DataDir:   e.dir,
		Store:     e.st,
		Endpoints: e.ep,
		Feeds:     NewFeedClientWithOptions(feedTimeout, true),
		Now:       func() time.Time { return now },
		Logf:      func(string, ...any) {},
	}
}

func (e *env) service(t *testing.T) *booking.Service {
	return &booking.Service{
		DataDir: e.dir, Store: e.st, Logf: t.Logf,
		Busy:      []booking.BusySource{NewBusy(e.dir, e.st)},
		Notifiers: []booking.Notifier{NewWriter(e.dir, e.st, e.ep)},
	}
}

// openAt lists the open slot starts of slug on Friday 2027-03-12.
func openAt(t *testing.T, s *booking.Service, slug string) (map[time.Time]int, error) {
	t.Helper()
	from := mustTime("2027-03-12T05:00:00Z")
	list, err := s.Open(ctx, slug, from, from.Add(24*time.Hour), now)
	out := map[time.Time]int{}
	for _, sl := range list {
		out[sl.Start] = sl.CapacityLeft
	}
	return out, err
}

func req(slug string, start time.Time, name string) booking.Request {
	return booking.Request{Type: slug, Start: start, Name: name, Email: name + "@example.com"}
}

func loadCfg(t *testing.T, dir string) *config.Config {
	t.Helper()
	cfg, err := config.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}
