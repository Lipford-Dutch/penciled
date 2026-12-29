package webhook

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/store"
)

func TestStandardWebhooks(t *testing.T) {
	got, err := signature("whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "msg_p5jXN8AQM9LWM0D4loKWxJek", "1614265330", `{"test": 2432232314}`)
	if err != nil || got != "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=" {
		t.Fatalf("signature %q: %v", got, err)
	}
}

func TestDestinations(t *testing.T) {
	t.Setenv("PENCILED_ALLOW_LOCAL_WEBHOOKS", "")
	for _, raw := range []string{"http://example.com", "file:///etc/passwd", "https://user@example.com", "https://127.0.0.1", "https://[::1]", "https://[::ffff:192.168.1.1]", "https://169.254.169.254", "https://100.100.100.200", "https://[fd00:ec2::254]", "https://10.0.0.1", "https://[fe80::1]"} {
		if ValidURL(raw) {
			t.Errorf("accepted %s", raw)
		}
	}
	if !ValidURL("https://example.com/events") {
		t.Fatal("public HTTPS rejected")
	}
	// Exercise the dial guard independently of literal URL validation.
	c := client()
	if _, err := c.Get("http://127.0.0.1:80"); err == nil || !strings.Contains(err.Error(), "blocked webhook") {
		t.Fatalf("dial guard: %v", err)
	}
	t.Setenv("PENCILED_ALLOW_LOCAL_WEBHOOKS", "1")
	for _, raw := range []string{"http://169.254.169.254", "http://[2001::1]", "http://[fec0::1]"} {
		if ValidURL(raw) {
			t.Errorf("local opt-in accepted %s", raw)
		}
	}
	var hits atomic.Int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer sink.Close()
	code, _ := send(t.Context(), c, store.WebhookJob{Secret: "whsec_YQ==", URL: sink.URL, Body: "{}"}, time.Now())
	if code != 307 || hits.Load() != 1 {
		t.Fatal(code, hits.Load())
	}
}

func TestFanoutPauseAndRetry(t *testing.T) {
	t.Setenv("PENCILED_ALLOW_LOCAL_WEBHOOKS", "1")
	ctx := t.Context()
	now := time.Now()
	s, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	c := client()
	attempt := func(want bool) {
		t.Helper()
		sent, err := deliver(ctx, s, c)
		must(err)
		if sent != want {
			t.Fatalf("sent=%t want %t", sent, want)
		}
	}
	must(s.QueueSyncFailure(ctx, now))
	attempt(false)
	var hits atomic.Int32
	secrets := map[string]string{}
	ready := make(chan struct{})
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body, err := io.ReadAll(r.Body)
		id := r.Header.Get("webhook-id")
		stamp := r.Header.Get("webhook-timestamp")
		<-ready
		sig, sigErr := signature(secrets[r.URL.Path], id, stamp, string(body))
		if err != nil || sigErr != nil || sig != r.Header.Get("webhook-signature") || stamp == "" || !strings.HasPrefix(id, "msg_") || !strings.Contains(string(body), id) {
			t.Error("bad signed request")
		}
		if r.URL.Path == "/bad" && hits.Load() <= 2 {
			w.WriteHeader(503)
		}
	}))
	defer sink.Close()
	for _, path := range []string{"/bad", "/good"} {
		secret, err := s.CreateWebhook(ctx, path, sink.URL+path, []string{"calendar.sync_failed"}, now)
		must(err)
		secrets[path] = secret
	}
	close(ready)
	_, err = s.PauseOutbound(ctx, "restore", now)
	must(err)
	must(s.QueueSyncFailure(ctx, now))
	attempt(false)
	if hits.Load() != 0 {
		t.Fatal("sent while paused")
	}
	_, err = s.ResumeOutbound(ctx, "", now)
	must(err)
	attempt(true)
	attempt(true)
	attempt(false)
	recent := func(id int64) store.WebhookResult {
		d, err := s.RecentDeliveries(ctx, id)
		must(err)
		if len(d) != 1 {
			t.Fatalf("expected one job: %+v", d)
		}
		return d[0]
	}
	bad, good := recent(1), recent(2)
	if bad.EventID != good.EventID || bad.Code != 503 || bad.Status != "pending" || good.Status != "delivered" || good.Attempts != 1 {
		t.Fatal(bad, good)
	}
	later := now.Add(2 * time.Minute)
	j, err := s.ClaimWebhook(ctx, later)
	must(err)
	if j.EventID != bad.EventID || j.Attempts != 1 {
		t.Fatal("unstable retry")
	}
	code, reason := send(ctx, c, j, later)
	must(s.FinishWebhook(ctx, j, code, reason, later))
	if recent(1).Status != "delivered" || recent(1).Attempts != 2 || recent(2) != good || hits.Load() != 3 {
		t.Fatal("unexpected retries")
	}
}

func TestRetryDuringSend(t *testing.T) {
	t.Setenv("PENCILED_ALLOW_LOCAL_WEBHOOKS", "1")
	for _, mode := range []string{"retry", "retry all", "double retry", "clock back five seconds"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			s, err := store.Open(ctx, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var hits atomic.Int32
			// Keep the response open until a second worker has checked for work.
			sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if hits.Add(1) != 1 {
					return
				}
				retryAt := time.Now()
				if mode == "clock back five seconds" {
					retryAt = retryAt.Add(-5 * time.Second)
				}
				if mode == "retry all" {
					if n, err := s.RetryAllFailedDeliveries(ctx, retryAt); err != nil || n != 0 {
						t.Errorf("retry all changed %d rows: %v", n, err)
					}
				} else if changed, err := s.RetryDeliveryItem(ctx, store.DeliveryKindWebhook, 1, "", retryAt); err != nil || changed {
					t.Errorf("retry changed active delivery: %t, %v", changed, err)
				}
				if sent, err := deliver(ctx, s, client()); err != nil || sent {
					t.Errorf("second worker sent=%t: %v", sent, err)
				}
			}))
			defer sink.Close()
			now := time.Now()
			if _, err := s.CreateWebhook(ctx, "local", sink.URL, nil, now); err != nil {
				t.Fatal(err)
			}
			if err := s.QueueWebhookTest(ctx, 1, now); err != nil {
				t.Fatal(err)
			}
			// Make an automatic retry due, or bring it forward with the first press.
			failedAt := now.Add(-time.Minute)
			wantAttempts := 2
			if mode == "double retry" {
				failedAt = now
				wantAttempts = 1
			}
			job, err := s.ClaimWebhook(ctx, failedAt)
			if err != nil || job.ID == 0 {
				t.Fatal("initial claim", err)
			}
			if err := s.FinishWebhook(ctx, job, 503, "", failedAt); err != nil {
				t.Fatal(err)
			}
			if mode == "double retry" {
				if changed, err := s.RetryDeliveryItem(ctx, store.DeliveryKindWebhook, job.ID, "", now); err != nil || !changed {
					t.Fatal("first retry", err)
				}
			}
			if sent, err := deliver(ctx, s, client()); err != nil || !sent {
				t.Fatal("expected delivery", err)
			}
			h, err := s.RecentDeliveries(ctx, 1)
			if err != nil || len(h) != 1 || h[0].Status != "delivered" || h[0].Attempts != wantAttempts || hits.Load() != 1 {
				t.Fatalf("got %d requests, history %+v, %v", hits.Load(), h, err)
			}
		})
	}
}

func TestRestartBeforeRecordingWebhookResult(t *testing.T) {
	t.Setenv("PENCILED_ALLOW_LOCAL_WEBHOOKS", "1")
	ctx := t.Context()
	dir := t.TempDir()
	now := time.Now()
	ids := make(chan string, 2)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids <- r.Header.Get("webhook-id")
	}))
	defer sink.Close()
	s, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateWebhook(ctx, "local", sink.URL, nil, now); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueWebhookTest(ctx, 1, now); err != nil {
		t.Fatal(err)
	}
	first, err := s.ClaimWebhook(ctx, now)
	if err != nil || first.ID == 0 {
		t.Fatal("initial claim", err)
	}
	if code, reason := send(ctx, client(), first, now); code != 200 {
		t.Fatal(code, reason)
	}
	// The receiver got the request, but the process died before FinishWebhook.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if j, err := s.ClaimWebhook(ctx, now.Add(59*time.Second)); err != nil || j.ID != 0 {
		t.Fatal("reclaimed before expiry", err)
	}
	later := now.Add(time.Minute)
	next, err := s.ClaimWebhook(ctx, later)
	if err != nil || next.ID != first.ID {
		t.Fatal("lease did not expire", err)
	}
	// A delayed result from the old worker cannot supersede its replacement.
	if err := s.FinishWebhook(ctx, first, 503, "", later); err != nil {
		t.Fatal(err)
	}
	code, reason := send(ctx, client(), next, later)
	if code != 200 || <-ids != first.EventID || <-ids != first.EventID || first.EventID == "" {
		t.Fatal("redelivery must carry the original webhook-id", code, reason)
	}
	if err := s.FinishWebhook(ctx, next, code, reason, later); err != nil {
		t.Fatal(err)
	}
	h, err := s.RecentDeliveries(ctx, 1)
	if err != nil || len(h) != 1 || h[0].Status != "delivered" || h[0].Attempts != 1 {
		t.Fatal(h, err)
	}
}

func TestWorkerRestartAndDisabledEndpoint(t *testing.T) {
	t.Setenv("PENCILED_ALLOW_LOCAL_WEBHOOKS", "1")
	ctx := t.Context()
	dir := t.TempDir()
	received := make(chan string, 4)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Get("webhook-id")
	}))
	defer sink.Close()
	s, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := s.CreateWebhook(ctx, "local", sink.URL, []string{"calendar.sync_failed"}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueWebhookTest(ctx, 1, now); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWebhookEnabled(ctx, 1, false, now); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueSyncFailure(ctx, now); err != nil {
		t.Fatal(err)
	}
	if sent, err := deliver(ctx, s, client()); err != nil || sent {
		t.Fatal("disabled endpoint delivered", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	history, err := s.RecentDeliveries(ctx, 1)
	if err != nil || len(history) != 1 || history[0].Type != "webhook.test" {
		t.Fatal(history, err)
	}
	if err := s.SetWebhookEnabled(ctx, 1, true, now); err != nil {
		t.Fatal(err)
	}
	stop := Start(ctx, s)
	defer stop()
	select {
	case got := <-received:
		if got != history[0].EventID {
			t.Fatal("event changed across restart")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no delivery after restart")
	}
}
