-- v1.1 (#43): answers to an event type's custom intake questions, and
-- reminder emails queued for a time before a booking starts.

-- One row per answered question. The label and kind are copied from the
-- event type when the booking is made, so later edits to the questions do
-- not change what the customer was asked.
CREATE TABLE booking_answers (
  booking_id  INTEGER NOT NULL REFERENCES bookings(id),
  position    INTEGER NOT NULL,
  question_id TEXT NOT NULL,
  label       TEXT NOT NULL,
  kind        TEXT NOT NULL CHECK (kind IN ('text', 'choice', 'checkbox')),
  answer      TEXT NOT NULL,
  PRIMARY KEY (booking_id, question_id)
);

-- Reminder emails. A row names the booking start it was made for, so one
-- for a time the booking no longer has is never sent; (booking, lead, start)
-- is unique, so a reminder is queued once however often it is scheduled.
-- status: pending (waiting for due_at or a retry), sending (claimed by the
-- worker), sent, failed, cancelled (the booking was cancelled or moved) or
-- skipped (too late: the booking had started, or a nearer reminder was due).
CREATE TABLE mail_reminders (
  id            INTEGER PRIMARY KEY,
  booking_id    INTEGER NOT NULL REFERENCES bookings(id),
  lead_minutes  INTEGER NOT NULL CHECK (lead_minutes > 0),
  booking_start TEXT NOT NULL,
  due_at        TEXT NOT NULL,
  status        TEXT NOT NULL DEFAULT 'pending'
                CHECK (status IN ('pending', 'sending', 'sent', 'failed', 'cancelled', 'skipped')),
  attempts      INTEGER NOT NULL DEFAULT 0,
  next_try_at   TEXT NOT NULL,
  last_error    TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL,
  UNIQUE (booking_id, lead_minutes, booking_start)
);
CREATE INDEX mail_reminders_due ON mail_reminders (status, next_try_at);
CREATE INDEX mail_reminders_booking ON mail_reminders (booking_id, id);
