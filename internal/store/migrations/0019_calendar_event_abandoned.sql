-- Allow calendar_events.state = 'abandoned' for pending writes whose calendar
-- was removed or renamed before the write succeeded.
CREATE TABLE calendar_events_new (
  booking_id      INTEGER NOT NULL REFERENCES bookings (id),
  provider        TEXT NOT NULL,
  calendar_id     TEXT NOT NULL,
  event_id        TEXT NOT NULL,
  state           TEXT NOT NULL CHECK (state IN ('pending', 'done', 'abandoned')),
  last_error      TEXT NOT NULL DEFAULT '',
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (booking_id, provider)
);
INSERT INTO calendar_events_new (booking_id, provider, calendar_id, event_id, state, last_error, attempts, next_attempt_at)
  SELECT booking_id, provider, calendar_id, event_id, state, last_error, attempts, next_attempt_at FROM calendar_events;
DROP TABLE calendar_events;
ALTER TABLE calendar_events_new RENAME TO calendar_events;
CREATE INDEX calendar_events_state ON calendar_events (state);
