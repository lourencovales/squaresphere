-- v2.0: the user's chosen interface theme. '' follows the operating system's
-- colour scheme, the behaviour the sheet has always had; 'light' and 'dark' fix
-- the palette regardless of the OS setting. Defaulted and NOT NULL, so an
-- existing row reads back as the default the application ships with and needs
-- no data step.
--
-- 0008 in this set is the SQLite-only FTS index, so the shared migrations and
-- this one are offset by one number; migrations/schema_test.go keeps the two
-- sets in lockstep.
ALTER TABLE user_settings ADD COLUMN theme text NOT NULL DEFAULT '';
