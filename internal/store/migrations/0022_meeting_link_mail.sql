-- #68: allow 'meeting_link' follow-up emails in mail_outbox and mail_log.
CREATE TABLE mail_outbox_new (
  id            INTEGER PRIMARY KEY,
  booking_id    INTEGER NOT NULL REFERENCES bookings(id),
  kind          TEXT NOT NULL CHECK (kind IN ('confirmation', 'reschedule', 'cancellation', 'on_the_way', 'completed', 'meeting_link')),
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
INSERT INTO mail_outbox_new (id, booking_id, kind, old_start, old_end, note, booking_start, status, attempts, next_try_at, last_error, created_at, updated_at)
  SELECT id, booking_id, kind, old_start, old_end, note, booking_start, status, attempts, next_try_at, last_error, created_at, updated_at FROM mail_outbox;
DROP TABLE mail_outbox;
ALTER TABLE mail_outbox_new RENAME TO mail_outbox;
CREATE INDEX mail_outbox_pending ON mail_outbox (status, next_try_at);
CREATE INDEX mail_outbox_booking ON mail_outbox (booking_id, kind, status);

CREATE TABLE mail_log_new (
  id             INTEGER PRIMARY KEY,
  booking_id     INTEGER NOT NULL REFERENCES bookings(id),
  kind           TEXT NOT NULL CHECK (kind IN ('confirmation', 'reschedule', 'cancellation', 'on_the_way', 'completed', 'meeting_link')),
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
