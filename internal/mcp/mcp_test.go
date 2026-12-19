package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/ops"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

var fixedNow = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

const (
	at9  = "2027-03-12T14:00:00Z"
	at10 = "2027-03-12T15:00:00Z"
)

type testEnv struct {
	t   *testing.T
	svc *booking.Service
	srv *Server
	now time.Time
}

func newTestEnv(t *testing.T, fixture string) *testEnv {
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
	e := &testEnv{t: t, now: fixedNow}
	e.svc = &booking.Service{DataDir: dir, Store: st, Logf: t.Logf}
	e.srv = New(e.svc, Options{Now: func() time.Time { return e.now }, Logf: t.Logf, Version: "v1.1.0-test"})
	return e
}

func (e *testEnv) token(scopes ...string) string {
	e.t.Helper()
	raw, _, err := ops.CreateToken(context.Background(), e.svc.Store, "mcp-test", scopes, e.now)
	if err != nil {
		e.t.Fatal(err)
	}
	return raw
}

func (e *testEnv) postRPC(token string, payload any) *httptest.ResponseRecorder {
	e.t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		e.t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) callTool(token, name string, args map[string]any) (callToolResult, string) {
	e.t.Helper()
	rec := e.postRPC(token, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      name,
			"arguments": args,
		},
	})
	if rec.Code != http.StatusOK {
		e.t.Fatalf("tools/call %s HTTP %d: %s", name, rec.Code, rec.Body.String())
	}
	var resp struct {
		Result callToolResult `json:"result"`
		Error  *rpcError      `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		e.t.Fatalf("unmarshal tools/call %s: %v", name, err)
	}
	if resp.Error != nil {
		e.t.Fatalf("tools/call %s RPC error: %+v", name, resp.Error)
	}
	return resp.Result, rec.Body.String()
}

func TestToolParityWithOpsAll(t *testing.T) {
	e := newTestEnv(t, "data")
	defs := e.srv.toolDefs()
	seen := map[string]bool{}
	for _, d := range defs {
		seen[d.op.Name] = true
		ann := d.tool.Annotations
		if ann.ReadOnlyHint == nil || ann.DestructiveHint == nil || ann.IdempotentHint == nil || ann.OpenWorldHint == nil {
			t.Errorf("tool %s missing explicit MCP annotations: %+v", d.tool.Name, ann)
		} else if *ann.OpenWorldHint {
			t.Errorf("tool %s has openWorldHint=true, want false", d.tool.Name)
		}
	}
	for _, op := range ops.All() {
		if !seen[op.Name] {
			t.Errorf("ops.%s has no MCP tool", op.Name)
		}
	}
}

func TestHTTPAuthAndRevocation(t *testing.T) {
	e := newTestEnv(t, "data")

	// Missing bearer token -> 401.
	rec := e.postRPC("", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: got %d, want 401", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}

	// Cookie without bearer -> 401.
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "penciled_admin", Value: "fake"})
	rec = httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("cookie only: got %d, want 401", rec.Code)
	}

	tok := e.token(ops.ScopeRead)

	// GET /mcp -> 405 Method Not Allowed.
	req = httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
		t.Fatalf("GET /mcp: %d Allow=%q", rec.Code, rec.Header().Get("Allow"))
	}

	// Notification -> 202 Accepted with empty body.
	rec = e.postRPC(tok, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("notification: got %d, want 202", rec.Code)
	}

	// Revoke token -> immediate 401.
	stored, err := e.svc.Store.APITokenByHash(context.Background(), ops.HashToken(tok))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Store.RevokeAPIToken(context.Background(), stored.ID, e.now); err != nil {
		t.Fatal(err)
	}
	rec = e.postRPC(tok, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "ping"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token: got %d, want 401", rec.Code)
	}
}

func TestMCPHTTPParityWithAPI(t *testing.T) {
	e := newTestEnv(t, "data")
	readTok := e.token(ops.ScopeRead)
	bookTok := e.token(ops.ScopeBook)
	bothTok := e.token(ops.ScopeRead, ops.ScopeBook)

	// initialize
	rec := e.postRPC(readTok, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": "2025-03-26"},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"protocolVersion":"2025-03-26"`) {
		t.Fatalf("initialize: %d %s", rec.Code, rec.Body.String())
	}

	// Scope checks: read cannot create_booking; book cannot list_slots.
	res, _ := e.callTool(readTok, "create_booking", map[string]any{
		"event_type": "intro-call", "start": at9, "name": "Ann", "email": "ann@example.com",
	})
	if !res.IsError || !strings.Contains(res.Content[0].Text, `"insufficient_scope"`) {
		t.Fatalf("read token create_booking: %+v", res)
	}
	res, _ = e.callTool(bookTok, "list_slots", map[string]any{"event_type": "intro-call"})
	if !res.IsError || !strings.Contains(res.Content[0].Text, `"insufficient_scope"`) {
		t.Fatalf("book token list_slots: %+v", res)
	}

	// Unknown argument rejected.
	res, _ = e.callTool(readTok, "list_event_types", map[string]any{"bogus": 1})
	if !res.IsError || !strings.Contains(res.Content[0].Text, `"bad_request"`) {
		t.Fatalf("unknown arg: %+v", res)
	}

	// list_event_types & list_slots
	res, _ = e.callTool(bothTok, "list_event_types", nil)
	if res.IsError || !strings.Contains(res.Content[0].Text, "intro-call") {
		t.Fatalf("list_event_types: %+v", res)
	}
	res, _ = e.callTool(bothTok, "list_slots", map[string]any{
		"event_type": "intro-call", "from": "2027-03-12", "to": "2027-03-12",
	})
	if res.IsError || !strings.Contains(res.Content[0].Text, at9) {
		t.Fatalf("list_slots: %+v", res)
	}

	// create_booking with idempotency_key
	res1, raw1 := e.callTool(bothTok, "create_booking", map[string]any{
		"event_type":      "intro-call",
		"start":           at9,
		"name":            "Ann Avery",
		"email":           "ann@example.com",
		"idempotency_key": "req-1",
	})
	if res1.IsError {
		t.Fatalf("create_booking: %+v", res1)
	}
	var b1 bookingJSON
	if err := json.Unmarshal([]byte(res1.Content[0].Text), &b1); err != nil {
		t.Fatal(err)
	}
	// Retry with same key and same token returns identical booking ID.
	res2, _ := e.callTool(bothTok, "create_booking", map[string]any{
		"event_type":      "intro-call",
		"start":           at9,
		"name":            "Ann Avery",
		"email":           "ann@example.com",
		"idempotency_key": "req-1",
	})
	if res2.IsError {
		t.Fatalf("idempotent retry: %+v", res2)
	}
	var b2 bookingJSON
	_ = json.Unmarshal([]byte(res2.Content[0].Text), &b2)
	if b2.ID != b1.ID {
		t.Fatalf("idempotent retry ID=%d, want %d", b2.ID, b1.ID)
	}

	// Different token with same key gets slot_taken, not b1.
	resConflict, _ := e.callTool(bookTok, "create_booking", map[string]any{
		"event_type":      "intro-call",
		"start":           at9,
		"name":            "Bob",
		"email":           "bob@example.com",
		"idempotency_key": "req-1",
	})
	if !resConflict.IsError || !strings.Contains(resConflict.Content[0].Text, `"slot_taken"`) {
		t.Fatalf("cross-token conflict: %+v", resConflict)
	}

	// Zero visitor secrets in booking responses!
	storedBooking, err := e.svc.Get(context.Background(), booking.ByID(b1.ID))
	if err != nil {
		t.Fatal(err)
	}
	if storedBooking.CancelToken == "" {
		t.Fatal("expected stored booking to have a cancel token")
	}
	if strings.Contains(raw1, storedBooking.CancelToken) {
		t.Fatal("create_booking leaked visitor cancel token")
	}
	_, rawGet := e.callTool(bothTok, "get_booking", map[string]any{"id": b1.ID})
	if strings.Contains(rawGet, storedBooking.CancelToken) {
		t.Fatal("get_booking leaked visitor cancel token")
	}
	_, rawList := e.callTool(bothTok, "list_bookings", map[string]any{"status": "upcoming"})
	if strings.Contains(rawList, storedBooking.CancelToken) {
		t.Fatal("list_bookings leaked visitor cancel token")
	}

	// reschedule_booking
	resMove, _ := e.callTool(bothTok, "reschedule_booking", map[string]any{"id": b1.ID, "start": at10})
	if resMove.IsError || !strings.Contains(resMove.Content[0].Text, at10) {
		t.Fatalf("reschedule_booking: %+v", resMove)
	}

	// get_day_sheet
	resDay, _ := e.callTool(bothTok, "get_day_sheet", map[string]any{"date": "2027-03-12"})
	if resDay.IsError || !strings.Contains(resDay.Content[0].Text, "Ann Avery") {
		t.Fatalf("get_day_sheet: %+v", resDay)
	}

	// cancel_booking (and idempotent second cancel)
	resCancel, _ := e.callTool(bothTok, "cancel_booking", map[string]any{"id": b1.ID})
	if resCancel.IsError || !strings.Contains(resCancel.Content[0].Text, `"cancelled"`) {
		t.Fatalf("cancel_booking: %+v", resCancel)
	}
	resCancel2, _ := e.callTool(bothTok, "cancel_booking", map[string]any{"id": b1.ID})
	if resCancel2.IsError || !strings.Contains(resCancel2.Content[0].Text, `"cancelled"`) {
		t.Fatalf("second cancel_booking: %+v", resCancel2)
	}
}

func TestMCPServiceAreaAndTravel(t *testing.T) {
	e := newTestEnv(t, "service")
	tok := e.token(ops.ScopeRead, ops.ScopeBook)

	// Outside service area -> outside_area.
	res, _ := e.callTool(tok, "list_slots", map[string]any{
		"event_type":  "service-visit",
		"from":        "2027-03-12",
		"to":          "2027-03-12",
		"postal_code": "99999",
	})
	if !res.IsError || !strings.Contains(res.Content[0].Text, `"outside_area"`) {
		t.Fatalf("outside postal code: %+v", res)
	}

	// Inside service area returns slots.
	res, _ = e.callTool(tok, "list_slots", map[string]any{
		"event_type":  "service-visit",
		"from":        "2027-03-12",
		"to":          "2027-03-12",
		"postal_code": "32101",
	})
	if res.IsError {
		t.Fatalf("inside postal code: %+v", res)
	}
	var sl slotsJSON
	if err := json.Unmarshal([]byte(res.Content[0].Text), &sl); err != nil || len(sl.Slots) == 0 {
		t.Fatalf("expected open service-visit slots, got %+v (%v)", sl, err)
	}

	// Visit booking without address fails with invalid_field.
	res, _ = e.callTool(tok, "create_booking", map[string]any{
		"event_type": "service-visit",
		"start":      sl.Slots[0].Start,
		"name":       "Sam",
		"email":      "sam@example.com",
	})
	if !res.IsError || !strings.Contains(res.Content[0].Text, `"invalid_field"`) {
		t.Fatalf("visit missing address: %+v", res)
	}

	// Visit booking with full phone and address succeeds.
	res, _ = e.callTool(tok, "create_booking", map[string]any{
		"event_type":  "service-visit",
		"start":       sl.Slots[0].Start,
		"name":        "Sam",
		"email":       "sam@example.com",
		"phone":       "555 123 4567",
		"street":      "1 Main St",
		"city":        "Northtown",
		"postal_code": "32101",
	})
	if res.IsError {
		t.Fatalf("visit booking failed: %+v", res)
	}
}

func TestMCPResourcesAndPrompts(t *testing.T) {
	e := newTestEnv(t, "data")
	readTok := e.token(ops.ScopeRead)
	bookTok := e.token(ops.ScopeBook)

	// Create a booking so upcoming & day resources have data.
	b, err := e.svc.Book(context.Background(), booking.Request{
		Type: "intro-call", Start: time.Date(2027, 3, 12, 14, 0, 0, 0, time.UTC),
		Name: "Ann Avery", Email: "ann@example.com",
	}, e.now)
	if err != nil {
		t.Fatal(err)
	}

	// resources/list
	rec := e.postRPC(readTok, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "resources/list"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "penciled://day/today") {
		t.Fatalf("resources/list: %d %s", rec.Code, rec.Body.String())
	}

	// resources/read with read token succeeds and never leaks cancel token.
	for _, uri := range []string{
		"penciled://types",
		"penciled://day/today",
		"penciled://day",
		"penciled://day/2027-03-12",
		"penciled://bookings/upcoming",
		"penciled://upcoming",
	} {
		rec := e.postRPC(readTok, map[string]any{
			"jsonrpc": "2.0", "id": 2, "method": "resources/read",
			"params": map[string]any{"uri": uri},
		})
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"error"`) {
			t.Fatalf("resources/read %s: %d %s", uri, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), b.CancelToken) {
			t.Fatalf("resources/read %s leaked cancel token", uri)
		}
	}

	// book-only token cannot read resources.
	rec = e.postRPC(bookTok, map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "resources/read",
		"params": map[string]any{"uri": "penciled://bookings/upcoming"},
	})
	if !strings.Contains(rec.Body.String(), `"insufficient_scope"`) {
		t.Fatalf("book-only resources/read: %s", rec.Body.String())
	}

	// prompts/list and prompts/get
	rec = e.postRPC(readTok, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "prompts/list"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "daily_briefing") {
		t.Fatalf("prompts/list: %s", rec.Body.String())
	}
	rec = e.postRPC(readTok, map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "prompts/get",
		"params": map[string]any{"name": "daily_briefing", "arguments": map[string]string{"date": "2027-03-12"}},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2027-03-12") {
		t.Fatalf("prompts/get: %s", rec.Body.String())
	}
}

func TestMCPStdioTransport(t *testing.T) {
	e := newTestEnv(t, "data")
	caller := ops.LocalCaller("stdio-test", []string{ops.ScopeRead, ops.ScopeBook})

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_event_types","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"create_booking","arguments":{"event_type":"intro-call","start":"` + at9 + `","name":"Stdio User","email":"stdio@example.com","idempotency_key":"stdio-1"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"penciled://day/2027-03-12"}}`,
		"",
	}, "\n")

	var out bytes.Buffer
	if err := e.srv.ServeStdio(context.Background(), caller, strings.NewReader(input), &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	// 4 requests, 1 notification -> exactly 4 output lines.
	if len(lines) != 4 {
		t.Fatalf("got %d response lines, want 4:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"protocolVersion":"2025-03-26"`) {
		t.Errorf("line 0 initialize: %s", lines[0])
	}
	if !strings.Contains(lines[1], "intro-call") {
		t.Errorf("line 1 list_event_types: %s", lines[1])
	}
	if !strings.Contains(lines[2], "Stdio User") {
		t.Errorf("line 2 create_booking: %s", lines[2])
	}
	if !strings.Contains(lines[3], "Stdio User") {
		t.Errorf("line 3 day sheet resource: %s", lines[3])
	}

	// Read-only local caller cannot book over stdio.
	roCaller := ops.LocalCaller("ro-stdio", []string{ops.ScopeRead})
	var roOut bytes.Buffer
	roIn := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_booking","arguments":{"event_type":"intro-call","start":"` + at10 + `","name":"Denied","email":"d@example.com"}}}` + "\n"
	if err := e.srv.ServeStdio(context.Background(), roCaller, strings.NewReader(roIn), &roOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(roOut.String(), `"insufficient_scope"`) {
		t.Fatalf("read-only stdio create_booking: %s", roOut.String())
	}
}
