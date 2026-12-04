-- Calendar sync (M4). Times are RFC 3339 UTC text like the bookings table.

-- Busy time read from each source ("ics:<name>", "google:<calendar id>"). A
-- cache: replaced per source in one transaction on each successful sync.
CREATE TABLE busy_intervals (
  source    TEXT NOT NULL,
  start_utc TEXT NOT NULL,
  end_utc   TEXT NOT NULL
);
CREATE INDEX busy_intervals_source_start ON busy_intervals (source, start_utc);

-- The last sync of each source. last_ok_at is NULL until a sync has worked;
-- last_error is '' while the source is healthy.
CREATE TABLE calendar_sources (
  source      TEXT PRIMARY KEY,
  last_ok_at  TEXT,
  last_try_at TEXT NOT NULL,
  last_error  TEXT NOT NULL DEFAULT ''
);

-- The calendar event written for a booking. state is 'pending' until the
-- calendar matches the booking (event present while confirmed, gone once
-- cancelled), then 'done'.
CREATE TABLE calendar_events (
  booking_id  INTEGER NOT NULL REFERENCES bookings (id),
  provider    TEXT NOT NULL,
  calendar_id TEXT NOT NULL,
  event_id    TEXT NOT NULL,
  state       TEXT NOT NULL CHECK (state IN ('pending', 'done')),
  last_error  TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (booking_id, provider)
);
CREATE INDEX calendar_events_state ON calendar_events (state);
