-- Ticket 06: the session repository tracks activity with last_seen so idle
-- sessions can be distinguished from active ones. The column could not go in
-- 0001 (already applied) so it lands here as a new migration.
--
-- DEFAULT now() backfills existing rows; new inserts that omit the column get
-- the insert time, which the repository returns to its caller.
ALTER TABLE sessions ADD COLUMN last_seen timestamptz NOT NULL DEFAULT now();
