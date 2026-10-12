-- Ticket 37: per-user UI preferences. One row per user, created lazily on the
-- first settings save. Absent values fall back to the application defaults in
-- internal/store (page size 50, plain body, whatever the server-wide remote
-- policy is), so a user with no row still gets sensible behaviour.
CREATE TABLE user_settings (
    user_id         bigint PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    page_size       integer NOT NULL DEFAULT 50,
    body_preference text NOT NULL DEFAULT 'plain',
    remote_policy   text NOT NULL DEFAULT '',
    timezone        text NOT NULL DEFAULT '',
    updated_at      timestamptz NOT NULL DEFAULT now()
);
