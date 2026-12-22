-- #60: how an appointment happens (its meeting method) and what the
-- customer is told, copied from the service when it was booked or last
-- changed. Every booking made before this has none and shows what it did.
ALTER TABLE bookings ADD COLUMN meeting_method TEXT NOT NULL DEFAULT '';
ALTER TABLE bookings ADD COLUMN meeting_address TEXT NOT NULL DEFAULT '';
ALTER TABLE bookings ADD COLUMN meeting_phone TEXT NOT NULL DEFAULT '';
ALTER TABLE bookings ADD COLUMN meeting_url TEXT NOT NULL DEFAULT '';
ALTER TABLE bookings ADD COLUMN meeting_note TEXT NOT NULL DEFAULT '';
