# Map: Webmail v0.3

**Label:** wayfinder:map

## Destination

v0.3 adds a **calendar**: an **agenda/upcoming** view of events, full **create/edit/delete**, and **timezone-aware recurrence** with single-occurrence vs whole-series edits — all through **CalDAV** against the existing Radicale server, reusing the address book's discovery (ticket 25) and the session credentials. It ships as tag `v0.3`.

## Notes

- **Domain:** self-hosted IMAP/SMTP webmail in Go + htmx on postfix + dovecot + postgres, with DAV served by Radicale (`dav.assilvestrar.club`). Read `GLOSSARY.md` and `docs/adr/`.
- **Skills every session consults:** `use-modern-go` (Go 1.27), `tdd`; plus by ticket type — `research`, `grilling` + `domain-modeling`, or `prototype`.
- **Reference APIs:** `github.com/emersion/go-webdav` v0.7.0 **`caldav`** package (client + server) and `github.com/emersion/go-ical` — already in the module graph via go-webdav.
- **Work branch:** `v0.3`, forked from `v0.2`. CI/release run through the v0.2 Gitea workflow (`ci.yaml` + tag-only `release.yaml`); add `v0.3` to the CI branch filters.
- **Standing:** every implemented ticket gets an independent `reviewer` pass (different model, fresh context) before it counts done; findings fixed by a `worker` pass and re-verified.
- **Effort override:** design tickets are grilled in one batch; implementation fans out as isolated lanes (one writer per managed worktree, sequential merges, a `reviewer` per lane).
- **Parallel lanes vs the shared dev stack:** lane workers run `go test -short ./...`; integration runs once, serially, after merges.
- **Before launching worktree lanes, confirm `git status --porcelain` is empty.** Never issue an edit and the commit that captures it in the same tool batch — the commit can run before the edit lands and leave the tree dirty, which fails worktree admission.
- **Secrets never enter the repo.** Dev credentials live in `/home/claude/webmail-dev/dev.env`; `[caldav]` reuses the session mail password.
- **Plan of record:** `docs/blueprint.json`, rendered to `docs/BLUEPRINT.md`.

## Decisions so far

- [go-webdav caldav + go-ical API](issues/01-gowebdav-caldav-ical-research.md): `caldav.Client` gives the six methods + `RemoveAll`/`Copy`/`Move`; `go-ical` + transitive `rrule-go` v1.8.2 expand `RRULE`/`RDATE`/`EXDATE` in a window with **no new dependency**, but `RECURRENCE-ID` overrides, `THISANDFUTURE`, and `TZID` resolution are ours to implement.
- [Radicale calendar semantics](issues/02-radicale-calendar-semantics.md): Extended MKCOL creates calendars like the address-book flow; `calendar-query` time-range is honoured server-side (incl. recurrence); component-set is not enforced; items are re-serialised (not byte-verbatim); **`THISANDFUTURE` is unsupported**.
- [Event read strategy](issues/03-event-read-strategy.md): **live** CalDAV `calendar-query` per agenda render — no local mirror.
- [Recurrence and timezone model](issues/04-recurrence-timezone-model.md): edit a single occurrence (`RECURRENCE-ID`) or the whole series; "this and future" is out. Keep `TZID` as authored and convert on display; new events default to the user's timezone.
- [Calendar discovery and multiplicity](issues/05-calendar-discovery-multiplicity.md): **multiple calendars** with names/colours/visibility; discovery reuses ticket 25's wrapper; create a default via Extended MKCOL when none exist.
- [Agenda prototype](issues/06-agenda-prototype.md): agenda grouped by day with colour dots, a visibility legend, empty state, and an event form with the this-occurrence/whole-series prompt — accepted by the operator.
- [CalDAV client and `[caldav]` config](issues/07-caldav-client-impl.md): `internal/calendar` client + shared `internal/dav` discovery (address book now delegates to it); Extended MKCOL create-if-missing; `calendar-query` window; get/put/delete; reviewed OK.
- [Event model and recurrence](issues/08-event-model-recurrence-impl.md): iCalendar round-trip, RRULE/RDATE/EXDATE expansion (DST-correct), `RECURRENCE-ID` overrides, `TZID` kept as authored; reviewed OK.
- [Agenda UI and event CRUD](issues/09-agenda-ui-crud-impl.md): live agenda with day grouping, legend/empty state, event CRUD (CSRF), multi-calendar prefs (migration `0007`), parse-warning contract; reviewed OK (stale-list P1 fixed, `repeats` validated).
- [Single-occurrence vs series edits](issues/10-recurrence-edits-impl.md): `RECURRENCE-ID` override vs master rewrite, occurrence/series delete, server-honoured scope prompt, authored-rule survival, all-day fix; reviewed OK (P2s folded into 11).
- [Verification and docs](issues/11-verification-docs.md): live CalDAV round-trip, hermetic faketier calendar coverage, GLOSSARY/config/deployment docs, folded 10 P2s; `CI OK`; reviewed OK.
- [v0.3 closeout — docs, blueprint, tag](issues/12-v0.3-closeout.md): release notes + CHANGELOG + README + GLOSSARY + blueprint; whole-release review OK (one P1 README pointer fixed); `CI OK`; **tag `v0.3` pushed and released** (run 620, asset `webmail-linux-amd64`).

## Not yet specified

- Whether month/week/day views follow the agenda view (deferred; the user chose agenda only for v0.3).
- How a new event's `VTIMEZONE` is generated and stored for a non-UTC local time.
- Whether multiple calendars get per-calendar colours and a visibility toggle, or one default calendar.
- Whether a local Postgres mirror of events is worth it, or every view is a live CalDAV query (ticket 03 decides).
- Whether reminders can piggyback on the existing realtime/IDLE plumbing later.

## Out of scope

- **Event invitations / RSVP (iTIP/iMIP)** — its own effort; roughly a release by itself.
- **Shared calendars / permissions** — per-calendar ACLs across users.
- **Alarms / notifications (VALARM)** — reminders and push.
- **Offline / PWA** — calendar data caching.
