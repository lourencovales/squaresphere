-- Initial webmail schema: users, server-side sessions, the mailbox index, the
-- envelope cache, and login rate limiting.
--
-- Cache correctness rests on composite keys, never on IMAP sequence numbers:
-- the envelope cache is keyed by (user_id, mailbox, uidvalidity, uid) and the
-- mailbox index by (user_id, mailbox). See ADR-0002.

CREATE TABLE users (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    username   text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Server-side sessions. The session row is the password vault: the user's
-- IMAP/SMTP password is stored AES-GCM-encrypted in encrypted_password, with
-- key_id naming the vault key so rotation does not require a blind re-encrypt.
-- See ADR-0003.
CREATE TABLE sessions (
    id                 text PRIMARY KEY,
    user_id            bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    encrypted_password bytea NOT NULL,
    key_id             text NOT NULL,
    csrf_token         text NOT NULL,
    ip                 inet,
    user_agent         text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    expires_at         timestamptz NOT NULL
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

-- Per-mailbox sync bookkeeping. The sync validation ladder compares these
-- values against a fresh STATUS to decide whether the envelope cache is valid.
CREATE TABLE mailbox_index (
    user_id       bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    mailbox       text NOT NULL,
    uidvalidity   bigint NOT NULL,
    uidnext       bigint NOT NULL,
    highestmodseq bigint NOT NULL DEFAULT 0,
    exists_count  bigint NOT NULL,
    uid_list      jsonb NOT NULL DEFAULT '[]'::jsonb,
    sort_field    text NOT NULL DEFAULT '',
    valid         boolean NOT NULL DEFAULT true,
    PRIMARY KEY (user_id, mailbox)
);

-- Per-message list metadata so a message list renders without contacting IMAP.
-- flags is a bitmask so a flag change is an UPDATE.
CREATE TABLE envelope_cache (
    user_id      bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    mailbox      text NOT NULL,
    uidvalidity  bigint NOT NULL,
    uid          bigint NOT NULL,
    flags        integer NOT NULL DEFAULT 0,
    envelope     jsonb NOT NULL,
    modseq       bigint NOT NULL DEFAULT 0,
    size         bigint NOT NULL,
    internaldate timestamptz,
    PRIMARY KEY (user_id, mailbox, uidvalidity, uid)
);

CREATE INDEX envelope_cache_date_idx
    ON envelope_cache (user_id, mailbox, uidvalidity, internaldate DESC);

-- Fixed-window counter for login rate limiting. Each row is one key's counter
-- for one window; keys are caller-defined (e.g. "login:ip:1.2.3.4").
CREATE TABLE rate_limit (
    key          text NOT NULL,
    window_start timestamptz NOT NULL,
    count        integer NOT NULL DEFAULT 0,
    PRIMARY KEY (key, window_start)
);

CREATE INDEX rate_limit_window_idx ON rate_limit (window_start);
