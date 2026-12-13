-- The customer's phone number: required for a visit, empty for a meeting
-- and for every booking made before this column existed.
ALTER TABLE bookings ADD COLUMN phone TEXT NOT NULL DEFAULT '';
