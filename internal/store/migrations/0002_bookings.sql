-- Bookings. Times are RFC 3339 UTC text ("2027-03-12T13:00:00Z"), which sorts
-- the same as the instants it names. For a window booking start_utc and
-- end_utc are the window's edges; the job length stays in the event type.
CREATE TABLE bookings (
  id               INTEGER PRIMARY KEY,
  event_type       TEXT NOT NULL,
  kind             TEXT NOT NULL CHECK (kind IN ('exact', 'window')),
  start_utc        TEXT NOT NULL,
  end_utc          TEXT NOT NULL,
  name             TEXT NOT NULL,
  email            TEXT NOT NULL,
  time_zone        TEXT NOT NULL,
  note             TEXT NOT NULL DEFAULT '',
  status           TEXT NOT NULL CHECK (status IN ('confirmed', 'cancelled')),
  cancel_token     TEXT NOT NULL,
  reschedule_token TEXT NOT NULL,
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL
);

CREATE UNIQUE INDEX bookings_cancel_token ON bookings (cancel_token);
CREATE UNIQUE INDEX bookings_reschedule_token ON bookings (reschedule_token);
CREATE INDEX bookings_status_start ON bookings (status, start_utc);
