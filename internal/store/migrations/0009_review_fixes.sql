-- Pre-release P0 review fixes:
-- 1. covered_until per calendar source (fail closed outside last-read sync window).
-- 2. invite_uid and reschedule_count on bookings (own ICS invite UID exclusion & reschedule cap).
-- 3. mail_outbox for durable async mail delivery with retries.
-- 4. booking_idempotency for one-use public booking form idempotency keys.

ALTER TABLE calendar_sources ADD COLUMN covered_until TEXT NOT NULL DEFAULT '';

ALTER TABLE bookings ADD COLUMN invite_uid TEXT NOT NULL DEFAULT '';
ALTER TABLE bookings ADD COLUMN reschedule_count INTEGER NOT NULL DEFAULT 0;

CREATE TABLE mail_outbox (
  id          INTEGER PRIMARY KEY,
  booking_id  INTEGER NOT NULL REFERENCES bookings(id),
  kind        TEXT NOT NULL CHECK (kind IN ('confirmation', 'reschedule', 'cancellation')),
  old_start   TEXT NOT NULL DEFAULT '',
  old_end     TEXT NOT NULL DEFAULT '',
  status      TEXT NOT NULL CHECK (status IN ('pending', 'sent', 'failed')) DEFAULT 'pending',
  attempts    INTEGER NOT NULL DEFAULT 0,
  next_try_at TEXT NOT NULL,
  last_error  TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);
CREATE INDEX mail_outbox_pending ON mail_outbox (status, next_try_at);

CREATE TABLE booking_idempotency (
  key        TEXT PRIMARY KEY,
  booking_id INTEGER NOT NULL REFERENCES bookings(id),
  created_at TEXT NOT NULL
);
