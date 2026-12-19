-- v1.2 (#43): CalDAV write-back. A failed calendar write is retried with a
-- bounded backoff: attempts counts the failures since the last success or
-- booking change, and next_attempt_at ('' = at once) says when the
-- background worker tries again.
ALTER TABLE calendar_events ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE calendar_events ADD COLUMN next_attempt_at TEXT NOT NULL DEFAULT '';
