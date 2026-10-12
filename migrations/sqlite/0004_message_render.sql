-- Persisted render cache (blueprint 5.5): the sanitized HTML body of a
-- message, so a repeated open survives a server restart without re-sanitizing.
-- It is the second level behind the in-memory render cache
-- (internal/sanitize/cache.go).
--
-- The key mirrors the in-memory cache's dimensions, plus UIDVALIDITY which the
-- in-memory cache leaves implicit:
--   (user_id, mailbox, uidvalidity, uid, sanitize_version, images_allowed)
-- sanitize_version makes a policy bump miss every row written by the old
-- policy (the same invalidation the in-memory cache gets from its version
-- stamp); images_allowed separates the blocked body from one rendered with
-- remote images allowed; UIDVALIDITY guards against a UID being reassigned
-- after a mailbox rebuild (ADR-0002).
CREATE TABLE message_render (
    user_id          INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    mailbox          TEXT NOT NULL,
    uidvalidity      INTEGER NOT NULL,
    uid              INTEGER NOT NULL,
    sanitize_version INTEGER NOT NULL,
    images_allowed   INTEGER NOT NULL,
    body             TEXT NOT NULL,
    blocked          INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL DEFAULT (unixepoch()),
    PRIMARY KEY (user_id, mailbox, uidvalidity, uid, sanitize_version, images_allowed)
);
