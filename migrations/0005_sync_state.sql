-- Progressive-sync state for a mailbox. A cold sync now writes the newest page
-- of a folder and records the mailbox as syncing before it fills older pages in
-- the background. This makes a partially populated folder "syncing" rather than
-- "unsynced": ListMessages serves the partial cache with an honest progress
-- signal instead of returning the not-yet-synced sentinel mid-sync, and a
-- crashed partial sync is detectable (syncing still true) and restartable.
--
-- Existing rows predate progressive sync and are complete, so the default is
-- false.
ALTER TABLE mailbox_index
    ADD COLUMN syncing boolean NOT NULL DEFAULT false;
