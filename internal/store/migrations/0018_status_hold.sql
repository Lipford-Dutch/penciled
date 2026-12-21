-- #63: job-status emails and webhooks are held for a short undo window and
-- checked again when sent. Each held row names the booking start it was
-- queued for; one for a start the booking no longer has is skipped.

-- mail_outbox: add booking_start and allow status 'skipped'.
CREATE TABLE mail_outbox_new (
  id            INTEGER PRIMARY KEY,
  booking_id    INTEGER NOT NULL REFERENCES bookings(id),
  kind          TEXT NOT NULL CHECK (kind IN ('confirmation', 'reschedule', 'cancellation', 'on_the_way', 'completed')),
  old_start     TEXT NOT NULL DEFAULT '',
  old_end       TEXT NOT NULL DEFAULT '',
  note          TEXT NOT NULL DEFAULT '',
  booking_start TEXT NOT NULL DEFAULT '',
  status        TEXT NOT NULL CHECK (status IN ('pending', 'sent', 'failed', 'skipped')) DEFAULT 'pending',
  attempts      INTEGER NOT NULL DEFAULT 0,
  next_try_at   TEXT NOT NULL,
  last_error    TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);
INSERT INTO mail_outbox_new (id, booking_id, kind, old_start, old_end, note, status, attempts, next_try_at, last_error, created_at, updated_at)
  SELECT id, booking_id, kind, old_start, old_end, note, status, attempts, next_try_at, last_error, created_at, updated_at FROM mail_outbox;
DROP TABLE mail_outbox;
ALTER TABLE mail_outbox_new RENAME TO mail_outbox;
CREATE INDEX mail_outbox_pending ON mail_outbox (status, next_try_at);
CREATE INDEX mail_outbox_booking ON mail_outbox (booking_id, kind, status);

-- webhook_deliveries: the booking a status event is about, and its start.
-- booking_id 0 means the row is not checked at send time.
ALTER TABLE webhook_deliveries ADD COLUMN booking_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE webhook_deliveries ADD COLUMN booking_start TEXT NOT NULL DEFAULT '';
