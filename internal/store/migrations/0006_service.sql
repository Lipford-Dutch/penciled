-- Service-business mode (M6): the customer's address on a visit booking,
-- with the service-area zone its postal code was in when it was booked. A
-- booking without a row here has no address (a meeting).
CREATE TABLE booking_addresses (
  booking_id  INTEGER PRIMARY KEY REFERENCES bookings (id),
  street      TEXT NOT NULL,
  city        TEXT NOT NULL,
  postal_code TEXT NOT NULL,
  zone        TEXT NOT NULL DEFAULT ''
);
