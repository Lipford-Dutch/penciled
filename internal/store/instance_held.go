package store

import "context"

// HeldOutbound counts what a pause is holding back: emails waiting in the
// outbox, calendar writes waiting per provider, and webhook deliveries
// waiting for an enabled webhook.
type HeldOutbound struct {
	Emails       int
	GoogleWrites int
	CalDAVWrites int
	Webhooks     int
}

// Total is the number of held items of every kind.
func (h HeldOutbound) Total() int {
	return h.Emails + h.GoogleWrites + h.CalDAVWrites + h.Webhooks
}

// HeldOutbound returns the counts of outbound work waiting to be sent.
func (s *Store) HeldOutbound(ctx context.Context) (HeldOutbound, error) {
	var h HeldOutbound
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM mail_outbox WHERE status = ?),
		(SELECT COUNT(*) FROM calendar_events WHERE state = ? AND provider = 'google'),
		(SELECT COUNT(*) FROM calendar_events WHERE state = ? AND provider = 'caldav'),
		(SELECT COUNT(*) FROM webhook_deliveries d JOIN webhooks w ON w.id = d.webhook_id
			WHERE w.enabled AND d.status = 'pending')`,
		MailStatusPending, EventPending, EventPending).
		Scan(&h.Emails, &h.GoogleWrites, &h.CalDAVWrites, &h.Webhooks)
	return h, err
}
