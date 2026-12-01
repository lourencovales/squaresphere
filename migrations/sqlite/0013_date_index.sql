-- Tickets 09 and 18 of the v1.11 quality phase: the ordered date index, and
-- the columns nothing reads. This is the set's first non-additive migration.
--
-- 09: every envelope read pages with
--   ORDER BY internaldate DESC NULLS LAST, uid DESC
-- (internal/cache/envelopes.go, internal/cache/search.go), but 0001_init.sql
-- declared the index (user_id, mailbox, uidvalidity, internaldate DESC).
-- SQLite already sorts NULLs last under DESC, so its index ordered the rows
-- correctly; what it lacked was the uid tiebreak, without which the key was
-- not the query's total order. The index is dropped and recreated with the
-- tiebreak so both dialects declare one index, and so the row order either
-- dialect returns is the same one. It is a drop-and-recreate of one index, not
-- a table rewrite.
--
-- 18: three columns of per-message decode bookkeeping and four columns of sync
-- bookkeeping had no reader. decode_state, decode_error, decode_attempts and
-- decode_last_attempt were written by two adapters and read by nothing, and
-- the first three recorded a wrong value twice over — an empty header section
-- read as a clean decode, and a failure mark the upsert kept forever while the
-- attempt count could only ever read 1. mailbox_index.uid_list, sort_field and
-- valid were never written at all; 0010's own comment admitted no writer set
-- decode_last_attempt.
--
-- Rollback: this migration is not reversible in place. The two index
-- statements could be replayed backwards, but the seven DROP COLUMN statements
-- cannot: their data is gone, and no down-migration can reconstruct the decode
-- marks of rows that were never fully parsed. An operator who needs the
-- previous schema restores the database backup taken before the upgrade, which
-- is the same path ErrSchemaTooNew names. Migrations stay forward-only.
--
-- 0008 in this set is the SQLite-only FTS index, so the shared migrations and
-- this one are offset by one number; migrations/schema_test.go keeps the two
-- sets in lockstep.

DROP INDEX envelope_cache_date_idx;

CREATE INDEX envelope_cache_date_idx
    ON envelope_cache (user_id, mailbox, uidvalidity, internaldate DESC, uid DESC);

ALTER TABLE envelope_cache DROP COLUMN decode_state;
ALTER TABLE envelope_cache DROP COLUMN decode_error;
ALTER TABLE envelope_cache DROP COLUMN decode_attempts;
ALTER TABLE envelope_cache DROP COLUMN decode_last_attempt;
ALTER TABLE mailbox_index DROP COLUMN uid_list;
ALTER TABLE mailbox_index DROP COLUMN sort_field;
ALTER TABLE mailbox_index DROP COLUMN valid;
