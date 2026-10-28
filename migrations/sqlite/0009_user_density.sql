-- v1.5 (ticket 02): the user's chosen list shape. 'auto' keeps the viewport
-- rule the app has always had (a compact table above 48rem, two-line cards
-- below it); 'compact' and 'comfortable' fix the shape at every width. A
-- defaulted, NOT NULL column is additive: a row written before this migration
-- reads back as 'auto', the behaviour it already had.
--
-- 0008 in this set is the SQLite-only FTS index, so the shared migrations and
-- this one are offset by one number; migrations/schema_test.go keeps the two
-- sets in lockstep.
ALTER TABLE user_settings ADD COLUMN list_density text NOT NULL DEFAULT 'auto';
