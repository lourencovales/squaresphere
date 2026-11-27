-- v1.11 (ticket 11): per-message sync failure bookkeeping. A message whose
-- header block will not parse is no longer dropped from the FETCH batch: its
-- page is still written, carrying these columns, and the row renders with
-- whatever its salvageable headers gave.
--
-- The columns sit on envelope_cache rather than a failure table because the
-- envelope cache is already keyed exactly the way the failure is
-- (user_id, mailbox, uidvalidity, uid), a skipped message would make a
-- complete folder look short to the list's cached count, and both read paths
-- already tolerate a document with no fields.
--
-- Additive with defaults, so an existing row needs no data step:
--   decode_state        0 = parsed as it stood, 1 = salvaged (degraded)
--   decode_error        what the salvage dropped; '' for a clean decode
--   decode_attempts     0 = no failed decode recorded, 1 = the row is the
--                       product of one, kept across a later write carrying none
--   decode_last_attempt when a failed decode was last recorded. Nullable: no
--                       writer sets it yet, so NULL means nothing has stamped
--                       it.
ALTER TABLE envelope_cache ADD COLUMN decode_state smallint NOT NULL DEFAULT 0;
ALTER TABLE envelope_cache ADD COLUMN decode_error text NOT NULL DEFAULT '';
ALTER TABLE envelope_cache ADD COLUMN decode_attempts integer NOT NULL DEFAULT 0;
ALTER TABLE envelope_cache ADD COLUMN decode_last_attempt timestamptz;
