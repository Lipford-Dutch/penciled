-- Owner web admin sessions. Only the SHA-256 hash of each session token is stored.
CREATE TABLE admin_sessions (
    token_hash   TEXT PRIMARY KEY,
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    expires_at   TEXT NOT NULL
);

CREATE INDEX idx_admin_sessions_expires ON admin_sessions (expires_at);
