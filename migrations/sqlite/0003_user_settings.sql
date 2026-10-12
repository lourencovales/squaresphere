-- Ticket 37: per-user UI preferences (SQLite). One row per user, created lazily
-- on the first settings save. Absent values fall back to the application
-- defaults in internal/store (page size 50, plain body, whatever the
-- server-wide remote policy is), so a user with no row still gets sensible
-- behaviour.
CREATE TABLE user_settings (
    user_id         INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    page_size       INTEGER NOT NULL DEFAULT 50,
    body_preference TEXT NOT NULL DEFAULT 'plain',
    remote_policy   TEXT NOT NULL DEFAULT '',
    timezone        TEXT NOT NULL DEFAULT '',
    updated_at      INTEGER NOT NULL DEFAULT (unixepoch())
);
