-- Who last moved or cancelled the booking: 'visitor' (by a secret link),
-- 'owner' (in the admin or the CLI) or '' when it is not known. The owner's
-- mail says who; before this it always said the visitor.
ALTER TABLE bookings ADD COLUMN changed_by TEXT NOT NULL DEFAULT '';
