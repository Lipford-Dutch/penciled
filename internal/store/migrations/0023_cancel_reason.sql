-- Store the optional reason given when a booking is cancelled.
ALTER TABLE bookings ADD COLUMN cancel_reason TEXT NOT NULL DEFAULT '';
