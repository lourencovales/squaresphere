# Changelog

All notable changes to webmail are recorded here. The release workflow extracts
the section matching the pushed tag (`## [vX.Y.Z]`) and uses it as the release
body, so each released version needs a heading in exactly that form.

## [v0.3] - 2026-10-10

Third release: the **CalDAV calendar**. An agenda view of upcoming events,
full event create/edit/delete, and timezone-aware recurrence with a
single-occurrence vs whole-series edit choice, all through CalDAV against the
existing Radicale server and the session credential.

- **CalDAV client + shared DAV discovery.** `internal/calendar` wraps
  `emersion/go-webdav/caldav` as the source of truth (no local events table);
  RFC 6764 discovery is factored into a shared `internal/dav` package the
  address book now delegates to; a default calendar is created with an Extended
  MKCOL when none exists; the agenda reads the window with a live
  `calendar-query`. New `[caldav]` config (`url`, `calendar_name`).
- **Event model, recurrence, and timezones.** iCalendar round-trip via
  `go-ical`; `RRULE` (`COUNT`/`UNTIL`), `RDATE`, and `EXDATE` expansion,
  DST-correct, via `rrule-go`; `RECURRENCE-ID` overrides; `TZID` kept as
  authored and converted to the viewer's timezone for display; per-event parse
  warnings instead of a blanked view.
- **Agenda view and event CRUD.** `/calendar` agenda grouped by day with
  per-calendar colour dots, a visibility legend, and an empty state; event
  create/edit/delete behind `requireAuth` + CSRF; multi-calendar prefs in
  migration `0007_calendar_prefs.sql`.
- **Single-occurrence vs series edits.** An occurrence edit writes a
  `RECURRENCE-ID` override and leaves the series intact; a series edit rewrites
  the master while keeping its overrides; occurrence vs series delete; the
  server honours the scope the UI asks for.
- **Verification.** A live CalDAV round-trip against real Radicale
  (`tests/integration`), hermetic calendar coverage in `tests/faketier`
  (in-process CalDAV server driving the real client), and `CI OK`.

Accepted v0.3 limitations (see
[`docs/release-notes-v0.3.md`](docs/release-notes-v0.3.md)): a **series edit
rebuilds the master from the form model**, so authored `EXDATE`/`RDATE`/
`STATUS` are not carried over and `ORGANIZER` is dropped; **"this and future"
is out** (Radicale has no `THISANDFUTURE`); the calendar is **agenda-only** (no
month/week/day views); and **invitations/RSVP, shared calendars, alarms
(`VALARM`), and offline/PWA caching are out of scope**.

## [v0.2] - 2026-10-10

Second release. Closes the v0.1 debt ledger (fast cold sync, per-mailbox
realtime, on-screen delete/star, key rotation) and adds three named features
(address book, send-as identities, ManageSieve filter editing), with Gitea CI
and a tag-triggered release job.

- **Batched cold sync + progressive first paint.** The envelope cache is
  populated one transaction per fetched page, and the newest page paints before
  the full population finishes, with an honest "still syncing" marker. A 10k
  mailbox populates in ~1.0s (down from ~19s per-row); migration `0005` adds the
  mailbox sync-state marker.
- **Per-user + per-mailbox IDLE.** The realtime watcher is keyed per user and
  mailbox (INBOX plus the currently viewed folder, cap 2, LRU eviction that
  never evicts INBOX), so changes in a watched non-selected folder push live.
- **On-screen delete and star actions.** Expunge-with-confirm delete
  (`POST /mail/message/delete`) and a `\Flagged` star toggle
  (`POST /mail/message/flag`), both behind `requireAuth` + CSRF; the `d`/`s`
  shortcuts now trigger real controls and are marked implemented in the `?`
  help surface.
- **Session key rotation.** A read-side keyring (active seals, retired
  decrypt-only) and an offline `webmail-rotate-key` CLI with idempotent resume;
  `[[session.retired_keys]]` config keeps old ciphertext readable.
- **CardDAV address book.** `emersion/go-webdav/carddav` against a Radicale
  server as the source of truth (no local contacts table); contacts list/search/
  edit plus compose autocomplete, authenticated with the session credential and
  CSRF-guarded writes. New `[carddav]` config.
- **Send-as identities.** Per-user identities (display name + From + optional
  Reply-To) in Postgres (migration `0006`); an identity drives `From`/`Reply-To`
  on draft and send, and reply/reply-all select the identity matching the
  address the message was received on. SMTP still authenticates with the session
  credential.
- **ManageSieve (RFC 5804) filter editing.** A client wrapper (TLS dial, SASL
  PLAIN/LOGIN, LISTSCRIPTS/GETSCRIPT/PUTSCRIPT/SETACTIVE/CHECKSCRIPT/DELETESCRIPT,
  reconnect handling) and a `[managesieve]` config section. The `/filters` page
  offers both a rules builder and a raw Sieve editor in one view; compile
  failures are surfaced, never silently dropped. All writes are `requireAuth` +
  CSRF. Config-gated and verified against an in-process fake; live Pigeonhole
  (port 4190) is not enabled on the reference server, so the dev-server
  integration test skips.
- **Hermetic in-process fake tier.** `tests/faketier` runs under plain
  `go test ./...` with no external services (`imapmemserver` + a `go-smtp`
  backend), covering auth, pool/IDLE, cold sync, delete, search, drafts/Sent,
  attachments, sanitization, and send. It is additive: `tests/integration`
  remains the pre-release real-stack gate for the three unfakeable paths
  (CONDSTORE `CHANGEDSINCE`, QUOTA, true SPECIAL-USE discovery).
- **Hosted Gitea CI + tag-triggered release.** The repo lives on
  `git.assilvestrar.club` with a `test -> build` CI workflow mirroring hivedav,
  and a separate, filter-free, tag-only release workflow that extracts the
  matching `## [vX.Y.Z]` CHANGELOG section, cross-builds the binary with the tag
  injected, and publishes it.

Accepted v0.2 limitations (see
[`docs/release-notes-v0.2.md`](docs/release-notes-v0.2.md)): **live QUOTA
verification is deferred** (graceful-unavailable path only), **live ManageSieve
verification is deferred** (config-gated + fake-verified only), **CardDAV
discovery needs an edge fix** on the reference nginx/Radicale deployment, and the
**compose identity picker** is an accepted extension of the send-as model, and
the **cap-2 IDLE policy** can churn watchers when two tabs view different
folders.

## [v0.1] - 2026-10-08

First tagged release. A self-hosted, single-binary IMAP/SMTP webmail in Go +
htmx, built to sit on an existing postfix + dovecot + postgres stack.

- Login verified over IMAP; server-side sessions with an AES-GCM password vault,
  failed-login rate limiting, CSRF protection, and a concurrent-session cap.
- Folder discovery and tree with unread/status badges, and a graceful quota
  footer when `QUOTA` is absent.
- Paginated message list from a Postgres envelope cache, cold and incremental
  sync (CONDSTORE `CHANGEDSINCE` with a validation ladder), deletes via
  `UID EXPUNGE`.
- Message reading: sanitized HTML in a sandboxed, opaque-origin iframe under its
  own CSP, plain-text fallback, remote-image blocking, inline `cid:` images, and
  attachment download.
- Compose, reply, reply-all, forward, draft save, SMTP send, and save-to-Sent.
- Search over cached envelopes with an IMAP fallback; realtime updates via a
  per-user IDLE watcher and long poll.
- Strict TOML + `WEBMAIL_*` configuration; migrations applied by a separate
  `webmail-migrate` binary.
- Plugin seams and a typed hook bus (no plugin loading); unit + integration test
  pyramids with `-race` and coverage; measured benchmarks.

See [`docs/release-notes-v0.1.md`](docs/release-notes-v0.1.md) for the full
notes and the accepted v0.1 limitations.
