-- Web Push subscriptions (ADR-0031, ticket 6). A subscription is one browser's
-- push endpoint plus the keys the RFC 8291 encryptor needs; the endpoint is the
-- subscription's identity, so it carries the unique key. user_agent is kept for
-- the settings page's subscription list and pruned on 404/410, the push
-- service's answer for an expired endpoint. Nothing here is read on any request
-- path: only the reminder sweep and the subscribe/unsubscribe endpoints touch
-- the table.
CREATE TABLE push_subscriptions (
	id          INTEGER PRIMARY KEY,
	user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	endpoint    TEXT NOT NULL UNIQUE,
	p256dh      TEXT NOT NULL,
	auth        TEXT NOT NULL,
	user_agent  TEXT NOT NULL DEFAULT '',
	created_at  INTEGER NOT NULL DEFAULT (unixepoch()),
	last_used   INTEGER NOT NULL DEFAULT (unixepoch())
);
