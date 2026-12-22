-- #69: the owner's private note on an appointment. It is kept apart from
-- the bookings table so nothing that sends or shows a booking (emails,
-- calendar events, webhooks, the API) can carry it by accident.
CREATE TABLE booking_private_notes (
  booking_id INTEGER PRIMARY KEY REFERENCES bookings(id),
  note       TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
