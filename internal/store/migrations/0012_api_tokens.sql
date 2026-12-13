-- Personal and agent API tokens (pen_v1_...) for /api/v1. Only the SHA-256
-- hash of each token is stored; the token itself is shown once, when made.
-- scopes is a space-separated list of read, book and admin.
CREATE TABLE api_tokens (
    id           INTEGER PRIMARY KEY,
    name         TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    hint         TEXT NOT NULL,
    scopes       TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    last_used_at TEXT NOT NULL DEFAULT '',
    revoked_at   TEXT NOT NULL DEFAULT ''
);
