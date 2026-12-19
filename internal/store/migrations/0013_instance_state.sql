-- Instance identity and outbound delivery pause state (restore protection).
-- A single row (id = 1) holds the stable UUID for this database, the last
-- acknowledged base_url origin, and whether outbound side effects (Google
-- Calendar write-back, SMTP mail, and future webhooks) are paused.

CREATE TABLE instance_state (
	id                     INTEGER PRIMARY KEY CHECK (id = 1),
	instance_id            TEXT    NOT NULL,
	last_origin            TEXT    NOT NULL DEFAULT '',
	outbound_paused        INTEGER NOT NULL DEFAULT 0 CHECK (outbound_paused IN (0, 1)),
	outbound_paused_reason TEXT    NOT NULL DEFAULT '',
	outbound_paused_at     TEXT    NOT NULL DEFAULT '',
	created_at             TEXT    NOT NULL,
	updated_at             TEXT    NOT NULL
);
