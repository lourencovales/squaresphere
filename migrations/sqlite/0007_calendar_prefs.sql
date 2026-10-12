-- Per-user calendar preferences (ticket 09), SQLite: the agenda's legend
-- remembers which calendars a user hides and the colour each calendar is drawn
-- in. One row per (user, calendar collection), keyed by the CalDAV collection
-- path because that is a calendar's stable identity across renames. A calendar
-- with no row is visible and takes its deterministic palette colour.
CREATE TABLE calendar_prefs (
    user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    calendar_path TEXT NOT NULL,
    color         TEXT NOT NULL DEFAULT '',
    visible       INTEGER NOT NULL DEFAULT 1,
    updated_at    INTEGER NOT NULL DEFAULT (unixepoch()),
    PRIMARY KEY (user_id, calendar_path)
);
