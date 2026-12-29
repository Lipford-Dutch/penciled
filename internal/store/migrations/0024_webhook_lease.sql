-- A nonempty lease owns the delivery until next_attempt_at.
ALTER TABLE webhook_deliveries ADD COLUMN lease_id TEXT NOT NULL DEFAULT '';
