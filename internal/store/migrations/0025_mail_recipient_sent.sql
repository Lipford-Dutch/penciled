-- #150: one job is an email to the customer and a copy to the owner. Which of
-- them has gone out, so that a new try sends only the other one.
ALTER TABLE mail_outbox ADD COLUMN visitor_sent INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail_outbox ADD COLUMN owner_sent INTEGER NOT NULL DEFAULT 0;
