-- Ticket 06: the session repository tracks activity with last_seen so idle
-- sessions can be distinguished from active ones. The column could not go in
-- 0001 (already applied) so it lands here as a new migration.
--
-- Postgres backfills with DEFAULT now(). SQLite's ADD COLUMN cannot take a
-- non-constant default (neither CURRENT_TIMESTAMP nor an expression such as
-- unixepoch()), so the column defaults to 0 and the application supplies
-- last_seen on insert (see the ticket-03 session repository). That is the
-- "application-supplied" half of the type mapping in the study.
ALTER TABLE sessions ADD COLUMN last_seen INTEGER NOT NULL DEFAULT 0;
