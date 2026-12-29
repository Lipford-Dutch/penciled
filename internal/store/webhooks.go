package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type Webhook struct {
	ID                int64
	Name, URL, Events string
	Enabled           bool
}

type WebhookResult struct {
	EventID, Type, Status, Error string
	Attempts, Code               int
}

func (s *Store) CreateWebhook(ctx context.Context, name, url string, events []string, now time.Time) (string, error) {
	var key [32]byte
	rand.Read(key[:])
	secret := "whsec_" + base64.StdEncoding.EncodeToString(key[:])
	ts := formatTime(now)
	err := s.exec(ctx, `INSERT INTO webhooks(name,url,events,secret,created_at,updated_at) VALUES(?,?,?,?,?,?)`, name, url, strings.Join(events, ","), secret, ts, ts)
	if err != nil {
		return "", err
	}
	return secret, nil
}

func (s *Store) Webhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,url,events,enabled FROM webhooks ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Webhook
	for rows.Next() {
		var w Webhook
		if err := rows.Scan(&w.ID, &w.Name, &w.URL, &w.Events, &w.Enabled); err != nil {
			return nil, err
		}
		list = append(list, w)
	}
	return list, rows.Err()
}

func (s *Store) RecentDeliveries(ctx context.Context, id int64) ([]WebhookResult, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT event_id,event_type,status,attempts,last_status_code,last_error FROM webhook_deliveries WHERE webhook_id=? ORDER BY id DESC LIMIT 10`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []WebhookResult
	for rows.Next() {
		var d WebhookResult
		if err := rows.Scan(&d.EventID, &d.Type, &d.Status, &d.Attempts, &d.Code, &d.Error); err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

func (s *Store) SetWebhookEnabled(ctx context.Context, id int64, enabled bool, now time.Time) error {
	return s.exec(ctx, "UPDATE webhooks SET enabled=?,updated_at=? WHERE id=?", enabled, formatTime(now), id)
}

func (s *Store) DeleteWebhook(ctx context.Context, id int64) error {
	return s.exec(ctx, "DELETE FROM webhooks WHERE id=?", id)
}

// EnqueueBooking snapshots only fields intended for receivers in the booking transaction.
func (tx *Tx) EnqueueBooking(ctx context.Context, kind string, b Booking) error {
	return tx.enqueue(ctx, kind, b.UpdatedAt, bookingData(kind, b), enqueueOpts{})
}

// EnqueueBookingHeld is EnqueueBooking for a job-status event: it is not
// sent before until, and is skipped at send time unless the booking is still
// confirmed, still starts at b.Start and still carries the status.
func (tx *Tx) EnqueueBookingHeld(ctx context.Context, kind string, b Booking, until time.Time) error {
	return tx.enqueue(ctx, kind, b.UpdatedAt, bookingData(kind, b), enqueueOpts{
		notBefore: until.Unix(), bookingID: b.ID, bookingStart: formatTime(b.Start),
	})
}

func bookingData(kind string, b Booking) map[string]any {
	data := map[string]any{
		"booking_id":       b.ID,
		"event_type":       b.EventType,
		"start":            b.Start,
		"end":              b.End,
		"reschedule_count": b.RescheduleCount,
	}
	if b.CrewSlug != "" {
		data["crew_slug"] = b.CrewSlug
	}
	if m := meetingData(b.Meeting); m != nil {
		data["meeting"] = m
	}
	if kind == "booking.on_the_way" {
		if !b.OnTheWaySent.IsZero() {
			data["on_the_way_sent_at"] = b.OnTheWaySent.UTC()
		}
		if b.OnTheWayNote != "" {
			data["note"] = b.OnTheWayNote
		}
	}
	if kind == "booking.completed" && !b.CompletedAt.IsZero() {
		data["completed_at"] = b.CompletedAt.UTC()
	}
	if kind == "booking.canceled" && b.CancelReason != "" {
		data["reason"] = b.CancelReason
	}
	return data
}

// meetingData is a booking's meeting for a webhook: the method and the
// owner's own details (office, number to call, join link), never the
// customer's phone. nil for a booking with no method.
func meetingData(m Meeting) map[string]any {
	if m.Method == "" {
		return nil
	}
	out := map[string]any{"method": m.Method}
	for k, v := range map[string]string{"address": m.Address, "phone": m.Phone, "url": m.URL} {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

func (s *Store) QueueSyncFailure(ctx context.Context, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		return tx.enqueue(ctx, "calendar.sync_failed", now, map[string]any{"status": "failed"}, enqueueOpts{})
	})
}

func (s *Store) QueueWebhookTest(ctx context.Context, id int64, now time.Time) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		return tx.enqueue(ctx, "webhook.test", now, map[string]any{}, enqueueOpts{target: id})
	})
}

// enqueueOpts are the optional parts of a webhook event: one subscriber
// only (target), a time before which it is not sent (Unix seconds), and the
// booking and start a held status event is checked against.
type enqueueOpts struct {
	target, notBefore, bookingID int64
	bookingStart                 string
}

// One ID and identical bytes across subscribers, with independent retry state.
func (tx *Tx) enqueue(ctx context.Context, kind string, now time.Time, data map[string]any, o enqueueOpts) error {
	target := o.target
	id := "msg_" + rand.Text()
	body, err := json.Marshal(map[string]any{"id": id, "type": kind, "timestamp": now.UTC(), "data": data})
	if err != nil {
		return err
	}
	result, err := tx.q.ExecContext(ctx, `INSERT INTO webhook_deliveries(event_id,webhook_id,event_type,payload,next_attempt_at,booking_id,booking_start)
 SELECT ?,id,?,?,?,?,? FROM webhooks WHERE enabled AND
 ((?=0 AND instr(','||events||',', ','||?||',')>0) OR id=?)`,
		id, kind, string(body), o.notBefore, o.bookingID, o.bookingStart, target, kind, target)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); target != 0 && n == 0 && err == nil {
		return sql.ErrNoRows
	}
	return nil
}

type WebhookJob struct {
	ID                         int64
	EventID, URL, Secret, Body string
	Attempts                   int
	leaseID                    string
}

const webhookLease = time.Minute

// ClaimWebhook leases one row for longer than the HTTP timeout. A crashed
// process leaves it eligible for another attempt after a minute.
func (s *Store) ClaimWebhook(ctx context.Context, now time.Time) (WebhookJob, error) {
	var j WebhookJob
	err := s.WithTx(ctx, func(tx *Tx) error {
		if err := skipStaleStatusWebhooks(ctx, tx, now); err != nil {
			return err
		}
		err := tx.q.QueryRowContext(ctx, `SELECT d.id,d.event_id,w.url,w.secret,d.payload,d.attempts
 FROM webhook_deliveries d JOIN webhooks w ON w.id=d.webhook_id
 WHERE w.enabled AND d.status='pending' AND d.next_attempt_at<=?
 AND (SELECT outbound_paused FROM instance_state WHERE id=1)=0
 ORDER BY d.next_attempt_at,d.id LIMIT 1`, now.Unix()).Scan(&j.ID, &j.EventID, &j.URL, &j.Secret, &j.Body, &j.Attempts)
		if err != nil {
			return err
		}
		j.leaseID = rand.Text()
		_, err = tx.q.ExecContext(ctx, "UPDATE webhook_deliveries SET lease_id=?,next_attempt_at=? WHERE id=?", j.leaseID, now.Add(webhookLease).Unix(), j.ID)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return WebhookJob{}, nil
	}
	return j, err
}

func (s *Store) FinishWebhook(ctx context.Context, j WebhookJob, code int, reason string, now time.Time) error {
	status := "pending"
	var delivered any
	if code >= 200 && code < 300 {
		status = "delivered"
		delivered = formatTime(now)
	} else if j.Attempts >= 7 {
		status = "failed"
	}
	next := now.Add(time.Minute << j.Attempts)
	// A worker that reclaimed an expired lease may have the same attempt count.
	return s.exec(ctx, `UPDATE webhook_deliveries SET lease_id='',status=?,attempts=attempts+1,next_attempt_at=?,last_status_code=?,last_error=?,delivered_at=?
 WHERE id=? AND event_id=? AND status='pending' AND lease_id<>'' AND lease_id=?`, status, next.Unix(), code, reason, delivered, j.ID, j.EventID, j.leaseID)
}
