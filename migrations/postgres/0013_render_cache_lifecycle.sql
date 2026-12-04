-- The persisted render cache (0004) had no lifecycle: rows were written on
-- every message open and never removed, so the table grew with every message
-- ever opened and kept up to a mebibyte per row. Deleting a render with its
-- envelope needs a lookup by (user_id, mailbox, uid) that the composite primary
-- key cannot answer without knowing the sanitize version, the images_allowed
-- answer and the UIDVALIDITY; the maintenance sweep's age bound needs the
-- timestamp. Both indexes are additive: they change no column and no row, so a
-- rollback to the previous binary still reads and writes the table.
CREATE INDEX message_render_mailbox_uid_idx ON message_render (user_id, mailbox, uid);
CREATE INDEX message_render_updated_at_idx ON message_render (updated_at);
