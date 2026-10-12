-- Full-text search index for cached envelopes (SQLite only; see the note on
-- parity at the bottom).
--
-- envelope_fts is an FTS5 index over the same envelope fields
-- internal/storage/sqlite/cache.go's Search filtered on: the subject, and the
-- display name and mailbox@host of every from/to address. It replaces the scan
-- that ran json_extract/instr over envelope_cache on every search.
--
-- Tokenizer: trigram, not the default unicode61. unicode61 indexes whole
-- tokens, so MATCH would stop being a substring match (a search for "exam"
-- would no longer find "example.test"). The trigram tokenizer indexes
-- overlapping three-character windows, so MATCH is a case-insensitive substring
-- match for terms of three or more characters — the same semantics the scan
-- computed with instr(lower(...), lower(...)). A term shorter than three
-- characters has no trigram to look up, so Search falls back to the JSON scan
-- for that criterion; see ftsPhrase in cache.go. The trigram tokenizer folds
-- case across Unicode, while the fallback scan's lower() folds ASCII only, so a
-- non-ASCII case-insensitive term of three or more characters now matches on
-- SQLite too (closer to Postgres); a shorter term keeps the ASCII-only
-- fallback that ADR-0015 documents.
--
-- Maintenance: triggers. The three triggers below keep the index in step with
-- envelope_cache on every write, including the UpsertBatch transaction and the
-- Delete/DeleteMailbox paths, so nothing in the Go code has to remember to
-- update it. envelope_cache_fts_au fires only on UPDATE OF envelope, so a
-- flags-only write (SetFlag) does not churn the index.
--
-- Keying: the FTS row shares envelope_cache's rowid, and Search joins the two
-- on it. An in-place VACUUM can renumber a rowid table's rows and would leave
-- the index pointing at the wrong envelope; the documented backup path
-- (VACUUM INTO) does not rewrite the source, but EnvelopeRepository
-- .RebuildSearchIndex repairs the index if it is ever needed. SQLite is
-- single-writer, so this is the only writer.
CREATE VIRTUAL TABLE envelope_fts USING fts5(
    subject,
    from_names,
    from_addrs,
    to_names,
    to_addrs,
    tokenize = 'trigram'
);

-- One index row per envelope_cache row. The from/to columns hold the display
-- names and the mailbox@host addresses of the envelope's address arrays, joined
-- with char(31), the ASCII unit separator. No realistic search term contains
-- that byte, so a multi-word term does not span two addresses through the join:
-- a term matches a substring of exactly one name or mailbox@host, the same
-- address-at-a-time semantics the scan and Postgres use. A crafted term (an IMAP
-- literal or a %1F URL) could embed the separator, but the residual is
-- adversarial-only and false-positive-only — it can match across two addresses,
-- never hide a real match. A scalar (legacy) address array is skipped exactly as
-- the scan skips it, so the index and the fallback agree.
CREATE TRIGGER envelope_cache_fts_ai AFTER INSERT ON envelope_cache BEGIN
    INSERT INTO envelope_fts(rowid, subject, from_names, from_addrs, to_names, to_addrs) VALUES (
        new.rowid,
        json_extract(new.envelope, '$.subject'),
        (SELECT group_concat(coalesce(json_extract(a.value, '$.name'), ''), char(31))
           FROM json_each(CASE WHEN json_type(new.envelope, '$.from') = 'array' THEN json_extract(new.envelope, '$.from') ELSE '[]' END) AS a),
        (SELECT group_concat(coalesce(json_extract(a.value, '$.mailbox'), '') || '@' || coalesce(json_extract(a.value, '$.host'), ''), char(31))
           FROM json_each(CASE WHEN json_type(new.envelope, '$.from') = 'array' THEN json_extract(new.envelope, '$.from') ELSE '[]' END) AS a),
        (SELECT group_concat(coalesce(json_extract(a.value, '$.name'), ''), char(31))
           FROM json_each(CASE WHEN json_type(new.envelope, '$.to') = 'array' THEN json_extract(new.envelope, '$.to') ELSE '[]' END) AS a),
        (SELECT group_concat(coalesce(json_extract(a.value, '$.mailbox'), '') || '@' || coalesce(json_extract(a.value, '$.host'), ''), char(31))
           FROM json_each(CASE WHEN json_type(new.envelope, '$.to') = 'array' THEN json_extract(new.envelope, '$.to') ELSE '[]' END) AS a)
    );
END;

CREATE TRIGGER envelope_cache_fts_ad AFTER DELETE ON envelope_cache BEGIN
    DELETE FROM envelope_fts WHERE rowid = old.rowid;
END;

CREATE TRIGGER envelope_cache_fts_au AFTER UPDATE OF envelope ON envelope_cache BEGIN
    DELETE FROM envelope_fts WHERE rowid = old.rowid;
    INSERT INTO envelope_fts(rowid, subject, from_names, from_addrs, to_names, to_addrs) VALUES (
        new.rowid,
        json_extract(new.envelope, '$.subject'),
        (SELECT group_concat(coalesce(json_extract(a.value, '$.name'), ''), char(31))
           FROM json_each(CASE WHEN json_type(new.envelope, '$.from') = 'array' THEN json_extract(new.envelope, '$.from') ELSE '[]' END) AS a),
        (SELECT group_concat(coalesce(json_extract(a.value, '$.mailbox'), '') || '@' || coalesce(json_extract(a.value, '$.host'), ''), char(31))
           FROM json_each(CASE WHEN json_type(new.envelope, '$.from') = 'array' THEN json_extract(new.envelope, '$.from') ELSE '[]' END) AS a),
        (SELECT group_concat(coalesce(json_extract(a.value, '$.name'), ''), char(31))
           FROM json_each(CASE WHEN json_type(new.envelope, '$.to') = 'array' THEN json_extract(new.envelope, '$.to') ELSE '[]' END) AS a),
        (SELECT group_concat(coalesce(json_extract(a.value, '$.mailbox'), '') || '@' || coalesce(json_extract(a.value, '$.host'), ''), char(31))
           FROM json_each(CASE WHEN json_type(new.envelope, '$.to') = 'array' THEN json_extract(new.envelope, '$.to') ELSE '[]' END) AS a)
    );
END;

-- Backfill every envelope cached before this migration. The self-update fires
-- the trigger above once per row, so the extraction above is the single
-- definition of what the index holds; there is nothing to duplicate here. On a
-- fresh database envelope_cache is empty and this is a no-op.
UPDATE envelope_cache SET envelope = envelope;

-- Parity: this migration exists only in the SQLite set. Postgres keeps the
-- scan in internal/cache/search.go; it is not given an FTS index, so there is
-- no postgres/0008 and migrations/schema_test.go lists this file as the one
-- documented SQLite-only migration.
