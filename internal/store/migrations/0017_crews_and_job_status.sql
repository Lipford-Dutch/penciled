-- v1.3 (#43): multi-crew assignment and simple job-status emails ("on the way", "done").

ALTER TABLE bookings ADD COLUMN crew_slug TEXT NOT NULL DEFAULT '';
ALTER TABLE bookings ADD COLUMN on_the_way_sent_at TEXT NOT NULL DEFAULT '';
ALTER TABLE bookings ADD COLUMN on_the_way_note TEXT NOT NULL DEFAULT '';
ALTER TABLE bookings ADD COLUMN completed_at TEXT NOT NULL DEFAULT '';

-- Expand mail_outbox and mail_log CHECK constraints to allow 'on_the_way' and 'completed',
-- and add an optional note column on mail_outbox for ETA/status notes.
CREATE TABLE mail_outbox_new (
  id          INTEGER PRIMARY KEY,
  booking_id  INTEGER NOT NULL REFERENCES bookings(id),
  kind        TEXT NOT NULL CHECK (kind IN ('confirmation', 'reschedule', 'cancellation', 'on_the_way', 'completed')),
  old_start   TEXT NOT NULL DEFAULT '',
  old_end     TEXT NOT NULL DEFAULT '',
  note        TEXT NOT NULL DEFAULT '',
  status      TEXT NOT NULL CHECK (status IN ('pending', 'sent', 'failed')) DEFAULT 'pending',
  attempts    INTEGER NOT NULL DEFAULT 0,
  next_try_at TEXT NOT NULL,
  last_error  TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);
INSERT INTO mail_outbox_new (id, booking_id, kind, old_start, old_end, status, attempts, next_try_at, last_error, created_at, updated_at)
  SELECT id, booking_id, kind, old_start, old_end, status, attempts, next_try_at, last_error, created_at, updated_at FROM mail_outbox;
DROP TABLE mail_outbox;
ALTER TABLE mail_outbox_new RENAME TO mail_outbox;
CREATE INDEX mail_outbox_pending ON mail_outbox (status, next_try_at);

CREATE TABLE mail_log_new (
  id             INTEGER PRIMARY KEY,
  booking_id     INTEGER NOT NULL REFERENCES bookings(id),
  kind           TEXT NOT NULL CHECK (kind IN ('confirmation', 'reschedule', 'cancellation', 'on_the_way', 'completed')),
  recipient_role TEXT NOT NULL CHECK (recipient_role IN ('visitor', 'owner')),
  status         TEXT NOT NULL CHECK (status IN ('sent', 'failed')),
  error          TEXT NOT NULL DEFAULT '',
  at             TEXT NOT NULL
);
INSERT INTO mail_log_new (id, booking_id, kind, recipient_role, status, error, at)
  SELECT id, booking_id, kind, recipient_role, status, error, at FROM mail_log;
DROP TABLE mail_log;
ALTER TABLE mail_log_new RENAME TO mail_log;
CREATE INDEX mail_log_booking_id ON mail_log (booking_id, id);
