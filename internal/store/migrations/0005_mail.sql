-- Mail delivery log and per-booking iCalendar sequence numbers.
CREATE TABLE mail_log (
  id             INTEGER PRIMARY KEY,
  booking_id     INTEGER NOT NULL REFERENCES bookings(id),
  kind           TEXT NOT NULL CHECK (kind IN ('confirmation', 'reschedule', 'cancellation')),
  recipient_role TEXT NOT NULL CHECK (recipient_role IN ('visitor', 'owner')),
  status         TEXT NOT NULL CHECK (status IN ('sent', 'failed')),
  error          TEXT NOT NULL DEFAULT '',
  at             TEXT NOT NULL
);

CREATE INDEX mail_log_booking_id ON mail_log (booking_id, id);

CREATE TABLE booking_ics (
  booking_id INTEGER PRIMARY KEY REFERENCES bookings(id),
  sequence   INTEGER NOT NULL
);
