-- v1.9 (ticket 03): the list row's preview line. A message's body is not part
-- of the envelope, so the snippet is backfilled opportunistically by the
-- message-open path once it has decoded a body, and NULL means "no body seen
-- yet": the row renders its subject alone. Additive and nullable, so an
-- existing row needs no data step.
--
-- 0008 in this set is the SQLite-only FTS index, so the shared migrations and
-- this one are offset by one number; migrations/schema_test.go keeps the two
-- sets in lockstep.
ALTER TABLE envelope_cache ADD COLUMN snippet TEXT;
