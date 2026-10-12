-- Initial webmail schema (SQLite): the mirror of postgres/0001_init.sql.
--
-- Type mapping (see docs/research/sqlite-backend-study.md): bigint
-- GENERATED ALWAYS AS IDENTITY -> INTEGER PRIMARY KEY (the rowid alias);
-- timestamptz -> INTEGER unix seconds; bytea -> BLOB; jsonb -> TEXT (the Go
-- code marshals/unmarshals it itself); inet -> TEXT; boolean -> INTEGER (0/1).
-- now() defaults become unixepoch(), the integer-seconds equivalent.
--
-- Cache correctness rests on composite keys, never on IMAP sequence numbers:
-- the envelope cache is keyed by (user_id, mailbox, uidvalidity, uid) and the
-- mailbox index by (user_id, mailbox). See ADR-0002.

CREATE TABLE users (
    id         INTEGER PRIMARY KEY,
    username   TEXT NOT NULL UNIQUE,
    created_at INTEGER NOT NULL DEFAULT (unixepoch())
);

-- Server-side sessions. The session row is the password vault: the user's
-- IMAP/SMTP password is stored AES-GCM-encrypted in encrypted_password, with
-- key_id naming the vault key so rotation does not require a blind re-encrypt.
-- See ADR-0003.
CREATE TABLE sessions (
    id                 TEXT PRIMARY KEY,
    user_id            INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    encrypted_password BLOB NOT NULL,
    key_id             TEXT NOT NULL,
    csrf_token         TEXT NOT NULL,
    ip                 TEXT,
    user_agent         TEXT NOT NULL DEFAULT '',
    created_at         INTEGER NOT NULL DEFAULT (unixepoch()),
    expires_at         INTEGER NOT NULL
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

-- Per-mailbox sync bookkeeping. The sync validation ladder compares these
-- values against a fresh STATUS to decide whether the envelope cache is valid.
CREATE TABLE mailbox_index (
    user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    mailbox       TEXT NOT NULL,
    uidvalidity   INTEGER NOT NULL,
    uidnext       INTEGER NOT NULL,
    highestmodseq INTEGER NOT NULL DEFAULT 0,
    exists_count  INTEGER NOT NULL,
    uid_list      TEXT NOT NULL DEFAULT '[]',
    sort_field    TEXT NOT NULL DEFAULT '',
    valid         INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (user_id, mailbox)
);

-- Per-message list metadata so a message list renders without contacting IMAP.
-- flags is a bitmask so a flag change is an UPDATE.
CREATE TABLE envelope_cache (
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    mailbox      TEXT NOT NULL,
    uidvalidity  INTEGER NOT NULL,
    uid          INTEGER NOT NULL,
    flags        INTEGER NOT NULL DEFAULT 0,
    envelope     TEXT NOT NULL,
    modseq       INTEGER NOT NULL DEFAULT 0,
    size         INTEGER NOT NULL,
    internaldate INTEGER,
    PRIMARY KEY (user_id, mailbox, uidvalidity, uid)
);

CREATE INDEX envelope_cache_date_idx
    ON envelope_cache (user_id, mailbox, uidvalidity, internaldate DESC);

-- Fixed-window counter for login rate limiting. Each row is one key's counter
-- for one window; keys are caller-defined (e.g. "login:ip:1.2.3.4").
CREATE TABLE rate_limit (
    key          TEXT NOT NULL,
    window_start INTEGER NOT NULL,
    count        INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (key, window_start)
);

CREATE INDEX rate_limit_window_idx ON rate_limit (window_start);
