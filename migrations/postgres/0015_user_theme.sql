-- v2.0: the user's chosen interface theme. '' follows the operating system's
-- colour scheme, the behaviour the sheet has always had; 'light' and 'dark' fix
-- the palette regardless of the OS setting. A defaulted, NOT NULL column is
-- additive: a row written before this migration reads back as '', the behaviour
-- it already had.
ALTER TABLE user_settings ADD COLUMN theme text NOT NULL DEFAULT '';
