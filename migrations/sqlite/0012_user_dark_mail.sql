-- v1.12 (aerion ticket 18): the reader's dark-mail setting. A light email that
-- hard-codes its own white background is inverted inside the message frame when
-- the browser reports a dark colour scheme; this column is where a reader turns
-- that off. Defaulted and NOT NULL, so an existing row reads back as the default
-- the application ships with and needs no data step.
--
-- 0008 in this set is the SQLite-only FTS index, so the shared migrations and
-- this one are offset by one number; migrations/schema_test.go keeps the two
-- sets in lockstep.
ALTER TABLE user_settings ADD COLUMN dark_mail integer NOT NULL DEFAULT 1;
