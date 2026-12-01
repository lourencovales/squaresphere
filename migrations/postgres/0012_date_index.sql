-- Tickets 09 and 18 of the v1.11 quality phase: the ordered date index, and
-- the columns nothing reads. This is the set's first non-additive migration.
--
-- 09: every envelope read pages with
--   ORDER BY internaldate DESC NULLS LAST, uid DESC
-- (internal/cache/envelopes.go, internal/cache/search.go), but 0001_init.sql
-- declared the index (user_id, mailbox, uidvalidity, internaldate DESC).
-- Postgres defaults a DESC index key to NULLS FIRST, and the index carried no
-- uid tiebreak, so it was neither the query's order nor total: the planner
-- could not walk it to satisfy LIMIT and sorted the whole mailbox range
-- instead. Measured on a 60 000-row INBOX (plus 25 000 rows in two other
-- folders) with EXPLAIN (ANALYZE, BUFFERS) on the list query: a parallel seq
-- scan and a top-N heapsort over 1681 shared buffers in 22.5 ms before, an
-- index scan over 6 buffers in 0.06 ms after. The index is dropped and
-- recreated rather than added beside the old one: the old key is a prefix of
-- the new one, so it served no query the new index does not.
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
-- 0008 in the SQLite set is the SQLite-only FTS index, so the shared
-- migrations and this one are offset by one number; migrations/schema_test.go
-- keeps the two sets in lockstep.

DROP INDEX envelope_cache_date_idx;

CREATE INDEX envelope_cache_date_idx
    ON envelope_cache (user_id, mailbox, uidvalidity, internaldate DESC NULLS LAST, uid DESC);

ALTER TABLE envelope_cache DROP COLUMN decode_state;
ALTER TABLE envelope_cache DROP COLUMN decode_error;
ALTER TABLE envelope_cache DROP COLUMN decode_attempts;
ALTER TABLE envelope_cache DROP COLUMN decode_last_attempt;
ALTER TABLE mailbox_index DROP COLUMN uid_list;
ALTER TABLE mailbox_index DROP COLUMN sort_field;
ALTER TABLE mailbox_index DROP COLUMN valid;
