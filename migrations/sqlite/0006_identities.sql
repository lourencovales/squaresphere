-- Per-user send-as identities (tickets 17 and 18), SQLite. An identity is a
-- display name, a From address, and an optional Reply-To. SMTP still
-- authenticates with the session password from the vault; an identity selects
-- only the address a message is sent as, so multi-account stays out of scope
-- and nothing credential-shaped is stored here.
--
-- The unique key is (user_id, address): one address maps to at most one
-- identity per user, which is what reply/reply-all matching selects on. It also
-- indexes user_id-prefixed lookups, so no separate user index is needed.
CREATE TABLE identities (
    id           INTEGER PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    display_name TEXT NOT NULL DEFAULT '',
    address      TEXT NOT NULL,
    reply_to     TEXT NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL DEFAULT (unixepoch()),
    updated_at   INTEGER NOT NULL DEFAULT (unixepoch()),
    UNIQUE (user_id, address)
);
