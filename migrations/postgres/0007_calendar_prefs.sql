-- Per-user calendar preferences (ticket 09): the agenda's legend remembers which
-- calendars a user hides and the colour each calendar is drawn in. One row per
-- (user, calendar collection), keyed by the CalDAV collection path because that
-- is a calendar's stable identity across renames. A calendar with no row is
-- visible and takes its deterministic palette colour.
CREATE TABLE calendar_prefs (
    user_id       bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    calendar_path text NOT NULL,
    color         text NOT NULL DEFAULT '',
    visible       boolean NOT NULL DEFAULT true,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, calendar_path)
);
