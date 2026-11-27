# Dependency audit — beyond the x/net and go-smtp security bumps

**Date:** 2026-11-27
**Scope:** the whole module graph of `git.assilvestrar.club/lourenco/webmail` (Go 1.27.1) plus the
nested `tools/browser-smoke` module.
**Starting point:** `golang.org/x/net v0.63.0` and `github.com/emersion/go-smtp v0.25.1` are already
landed (tickets 21 and 25). Question asked: *is anything else worth bumping?*

## How this was verified (and the one caveat)

Everything below was checked twice: once by reading the version list and the upstream changelog,
and once by **bumping it in a throwaway copy and running the gate**.

- `go list -m -versions <mod>` / `go list -m <mod>@latest` for every direct dependency, plus
  `https://proxy.golang.org/<mod>/@latest` for the pseudo-versioned modules (a pseudo-version never
  appears in `-versions` output, so `go-ical`, `go-vcard`, `go-sasl` and `html2text` had to be
  resolved through the proxy's `@latest` document).
- Upstream change lists via the GitHub compare API (`vX...vY` commit subjects) and, for
  `modernc.org/sqlite`, its `CHANGELOG.md`.
- Exported-API diff: fetched the candidate module zip from the proxy, extracted it under `/tmp/dl`,
  and diffed the exported declarations (`func`/`type`/`const`/`var`, non-test files) against the
  copy in `$GOMODCACHE` for the packages we actually import.
- Compile/test gate: `git archive HEAD` snapshotted into `/tmp/bumpclean`, `/tmp/c_webdav`,
  `/tmp/c_ical`, `/tmp/c_imap`, `/tmp/c_sql` and `/tmp/c_smoke`; `go get` in each copy, then
  `go build ./...`, `go vet ./...`, `go test ./... -count=1`.

**Caveat — the tree was mid-flight when this ran.** The dark-reader worker held uncommitted edits in
`internal/sanitize/render.go` plus new `internal/sanitize/selfdark.go` / `selfdark_test.go`, and in
that state the *working tree* does not compile (`internal/server/message.go:582` still passes a
`string` where the new `sanitize.FrameOptions` is wanted). `HEAD` (`1378438`) builds clean. Every
build/test result quoted here therefore comes from a **clean `HEAD` snapshot in `/tmp`**, never from
the working tree, and nothing in the repo was modified. Re-run the gate after the dark-reader work
lands before writing anything into `go.mod`.

## Inventory — every direct dependency

`Latest` = the newest version the proxy/registry reports on 2026-11-27. Classification is about the
gap between current and latest, not about whether we should take it.

| # | Dependency | Current | Latest | Gap | Risk of taking it | Usage sites |
|---|------------|---------|--------|-----|-------------------|-------------|
| 1 | `github.com/emersion/go-ical` | `v0.0.0-20240127095438-fc1c9d8fb2b6` | `v0.0.0-20261112170022-46c5b53a1723` | **22 months behind** (pseudo) | API identical, **behaviour changes** on malformed input | `internal/calendar/event.go:182,213-320`, `internal/calendar/itip.go`, `internal/calendar/calendar.go` |
| 2 | `github.com/emersion/go-imap/v2` | `v2.0.0-beta.8` | `v2.0.0-beta.9` | 1 beta behind (**beta train**) | compiles + `internal/imap` tests pass; sync core is delicate | `internal/imap/client.go:57,62,74`, whole `internal/imap` sync engine |
| 3 | `github.com/emersion/go-message` | `v0.18.2` | `v0.18.2` | none | — | `internal/imap/client.go`, `internal/mailparse/charset.go` |
| 4 | `github.com/emersion/go-sasl` | `v0.0.0-20241020182733-b788ff22d5a6` | same | none (upstream quiet since 2024-10) | — | `internal/smtp/client.go:266-270`, `internal/managesieve/client.go` |
| 5 | `github.com/emersion/go-smtp` | `v0.25.1` | `v0.26.0` | **1 minor** | no exported removals; client-side fixes; **verified green** | `internal/smtp/client.go:185-232,259-284` |
| 6 | `github.com/emersion/go-vcard` | `v0.0.0-20241024213814-c9703dde27ff` | `v0.1.0` | pinned pseudo → **first tag** | exported decls **byte-identical**; one DoS fix; **verified green** | `internal/addressbook/addressbook.go:310-337` |
| 7 | `github.com/emersion/go-webdav` | `v0.7.0` | `v0.8.0` | **1 minor, breaking** | 5 call sites need new `opts` args + behaviour changes | `internal/calendar/calendar.go:265,286`, `internal/addressbook/addressbook.go:205,228,244`, `internal/dav/discovery.go` |
| 8 | `github.com/jackc/pgx/v5` | `v5.11.0` | `v5.13.0` | **2 minors** | one unused signature changed (`Conn.SendBatch`); **verified green** | `internal/store/store.go:163-240`, `internal/store/ratelimit.go`, `internal/storage/uniq.go` |
| 9 | `github.com/jaytaylor/html2text` | `v0.0.0-20260303211410-1a4bdc82ecec` | same | none | — | `internal/compose/reply.go:255` |
| 10 | `github.com/microcosm-cc/bluemonday` | `v1.0.27` | `v1.0.27` | none | — | `internal/sanitize/policy.go:36,50`, `render.go`, `css.go`, `quote.go` |
| 11 | `github.com/migadu/go-managesieve` | `v0.1.3` | `v0.1.7` | **4 patches** | **test-only** dep; all changes in `managesieveserver`; **verified green** | `internal/managesieve/client_test.go:23-24` only |
| 12 | `github.com/pelletier/go-toml/v2` | `v2.2.3` | `v2.4.3` | **2 minors** | decoder/parser **rewritten** in 2.4.x; error strings move to `DecodeError`; **verified green** | `internal/config/config.go:297` |
| 13 | `github.com/teambition/rrule-go` | `v1.8.2` | `v1.8.2` | none | — | `internal/calendar/recurrence.go:207-217` |
| 14 | `golang.org/x/net` | `v0.63.0` | `v0.63.0` | none (ticket 21 landed it) | — | `internal/sanitize/render.go:11-12`, `remote.go:11-12`, `quote.go`, `internal/server/snippet.go` |
| 15 | `modernc.org/sqlite` | `v1.60.1` | `v1.63.0` | **3 minors** (SQLite 3.53.x → 3.54.1) | **behaviour changes** + a hard `libc` pin; data-integrity fixes | `internal/storage/sqlite/sqlite.go:86,151-166`, `internal/storage/uniq.go:18-27` |

### Indirect dependencies worth naming

| Dependency | Current | Latest | Verdict |
|---|---|---|---|
| `golang.org/x/crypto` | `v0.59.0` | `v0.59.0` | **latest** — nothing stale (`release`-relevant: it is the crypto x-family root the last audit worried about) |
| `golang.org/x/sys` | `v0.50.0` | `v0.50.0` | latest |
| `golang.org/x/text` | `v0.44.0` | `v0.44.0` | latest (note: pgx v5.13.0 requires ≥ v0.41.0, so no churn) |
| `golang.org/x/sync` | `v0.25.0` | `v0.25.0` | latest |
| `github.com/jackc/puddle/v2` | `v2.2.2` | `v2.2.3` | comes along with pgx v5.13.0 |
| `modernc.org/libc` | `v1.77.1` | `v1.82.14` | **do not chase "latest"** — must equal the pin `modernc.org/sqlite`'s own `go.mod` names (upstream issue #177) |
| `modernc.org/memory` / `mathutil` | `v1.12.1` / `v1.7.1` | `v1.13.1` / `v1.7.1` | pulled by libc; follow the libc pin, don't bump by hand |

**Answer to "is anything else in the x/ family stale?"** No. All five x/ modules are at their latest
release, including `x/crypto` which is the one that always looks suspicious after a `x/net` advisory.
The post-ticket-21 `govulncheck` baseline is still the right baseline; there is no second stale x/
module hiding behind it.

### Nested module `tools/browser-smoke`

| Dependency | Current | Latest | Gap | Risk |
|---|---|---|---|---|
| `github.com/chromedp/chromedp` | `v0.21.0` | `v0.24.0` | 3 minors | generics API (`chromedp.Action[chromedp.Void]`, `chromedp.Do`) unchanged; **builds + vets clean** |
| `github.com/chromedp/cdproto` | `v0.157.8` | `v0.160.12` | 3 minors | must move with chromedp; no direct call sites in our code |
| `github.com/go-json-experiment/json` | `v0.0.0-20260213210345-...` | `v1.27.2` | pseudo → **first stable tag** | indirect, via cdproto; moves with it |

This module is deliberately outside `go test`/CI (`docs/dev-environment.md`,
`tools/browser-smoke/README.md`), so its bump is gated by a manual `go run ./cmd/smoke` against a
running `make dev`, not by the CI gate.

## What the upstream gaps actually contain

Only the entries that carry a reason to move.

- **go-vcard → v0.1.0** (4 commits, 1 real): *"Avoid quadratic time when unfolding long logical
  lines"*. Our vCard parsing is fed attacker-controlled CardDAV objects, so a quadratic unfold is a
  cheap CPU burn on a hostile address book. Exported declarations are identical, so this is a
  one-line `go.mod` change.
- **go-smtp → v0.26.0** (10 commits): defer a large SASL initial response instead of inlining it in
  the `AUTH` line (matters the day we add `XOAUTH2`/`OAUTHBEARER`), clear the recipient list when a
  new transaction starts, validate `DeliverBy.Time`, and move `DELIVERBY`/`MT-PRIORITY` from `RCPT`
  to `MAIL` (client-side wire change we don't exercise — `internal/smtp/client.go:185` sends only
  `MAIL ... SIZE=`). No exported symbol removed. The ticket-25 security bump is preserved.
- **go-managesieve → v0.1.7** (28 commits): all of it is RFC 5804 hardening in
  `managesieveserver` — ASCII case folding of keywords, strict SASL base64 and quoted-string
  escapes, bounded line reads, `BYE` on fatal refusal. It is a **test-only** dependency
  (`client_test.go:23-24` uses `managesieveserver`/`managesievem` to fake a Sieve server), so the
  production binary is untouched and the fake simply becomes stricter, which is a fidelity win.
- **go-toml/v2 → v2.4.3** (69 commits): the header item is *"Reimplementation of the parser, decoder
  and encoder (#1067)"*, plus `omitzero` support, leap-second rejection, and every decode error now
  wrapped as `*toml.DecodeError` with a position. Our use is exactly one call —
  `toml.NewDecoder(...).Decode(&cfg)` at `internal/config/config.go:297` — and exported
  declarations show no removal, so it compiles; the risk is a changed *error string* or a stricter
  parse of an operator's `config.toml`. Gate on the existing config tests plus one malformed-file
  case.
- **pgx v5.11.0 → v5.13.0** (105 commits): pool lifecycle fixes that map onto the things this repo
  has already been bitten by — *keep the pinged connection when `Acquire` is cancelled during the
  ping*, *keep the caller's deadline on the acquire ping*, *bound background pool replenishment with
  a 60-second timeout*, *fix a double close when `OnPgError` closes the connection*, plus SCRAM
  SASLprep handling and timeout-error normalization. The only exported signature that changed is
  `Conn.SendBatch`, which we never call (we use `pgxpool.Pool` + `Query`/`Exec`). Note
  `internal/store/store.go` has an acquire-ping/ready-check path worth re-reading once this lands.
- **modernc.org/sqlite v1.60.1 → v1.63.0** — the one big item; see the dedicated section below.
- **go-ical, go-webdav, go-imap** — see the ranked list; they are in WORTHWHILE or LEAVE-ALONE.

## `modernc.org/sqlite`: is there a data-integrity fix worth taking?

Yes, and two are exactly the class of bug this repo cares about (we have a schema-newer gate, a
migration test, and a WAL-mode pool).

Between our `v1.60.1` and `v1.63.0`:

- **SQLite 3.54.1** replaces the 3.53.x engine (`v1.61.0`). Everything from `v1.58.0`/`v1.56.0` —
  upstream's own journal-rollback corruption fix and the super-journal patch that preceded it — is
  already inside our 3.53.4 baseline, so we are not exposed to *that* bug today.
- **`Tx.Commit` and `Rows.Next`/`Rows.Close` now stop waiting once the context is done** instead of
  burning the full `busy_timeout` (`v1.61.1`). We set `busy_timeout` explicitly
  (`internal/storage/sqlite/sqlite.go:161`) and drive `_txlock=immediate` migrations
  (`internal/store/migrate.go:247`), so a contended writer currently holds a request for the full
  timeout; this is the fix for that.
- **With a shared cache, `BeginTx` now waits for another connection's lock** instead of failing
  immediately with `SQLITE_LOCKED_SHAREDCACHE` (262) (`v1.61.0`) — directly relevant to the
  `cache=shared` DSNs our tests use.
- **A fault reading the WAL `-shm` file no longer crashes the process** (`v1.60.0`, already in our
  baseline).
- **Behaviour changes we must handle deliberately** (`v1.63.0`):
  - connections open with `SQLITE_OPEN_NOMUTEX` instead of `FULLMUTEX` — safe for `database/sql`
    (it serializes per connection) and we never take the raw handle, but it is a concurrency-contract
    change worth stating in the ticket; `internal/storage/sqlite/sqlite.go:86` already sets
    `StrictPragmas(true)` and we never call `sql.Conn.Raw`, so nothing in-tree breaks.
  - a **zero-length BLOB now reads as an empty `[]byte` instead of `nil`**. If any of our scans
    distinguishes "no blob" from "empty blob" it changes meaning; the `Snippets`/`BODY`-shaped
    columns need an explicit read-through.
  - a TEXT argument containing a NUL now reaches Go whole rather than truncating at the NUL.
- **Constraint this creates:** `modernc.org/sqlite` pins `modernc.org/libc` exactly and downstream
  modules must pin the same version (upstream issue #177). Taking v1.63.0 forces
  `modernc.org/libc v1.77.1 → v1.80.1` in our `go.mod`. That is not optional and not a separate
  decision; do not "helpfully" take libc v1.82.14.
- Upstream's changelog also documents **v1.64.0** (2026-11-23: opt-in `vfs/xts` encryption and
  `vfs.LockOpener`) — it is not on the proxy yet, and both items are opt-in and unused by us. Ignore
  it until it is tagged.

Verified: bumping to `v1.63.0` (+ `libc v1.80.1`) compiles clean and
`go test ./internal/store/... ./internal/storage/... ./internal/session/... ./internal/cache/...`
passes on a `HEAD` snapshot. That is *not* sufficient acceptance for this one — it needs a
deliberate data-integrity gate (below).

## Ranked recommendation

### SAFE — one ticket, one PR, bump + gate (ticket 26)

Verified together in `/tmp/bumpclean`: `go build ./...` clean, `go vet ./...` clean,
`go test ./... -count=1` fully green.

| Dependency | From → To | Why it is safe |
|---|---|---|
| `github.com/emersion/go-vcard` | `v0.0.0-20241024213814-c9703dde27ff` → `v0.1.0` | exported decls byte-identical; one DoS fix |
| `github.com/emersion/go-smtp` | `v0.25.1` → `v0.26.0` | no exported removals; client-side fixes only |
| `github.com/migadu/go-managesieve` | `v0.1.3` → `v0.1.7` | test-only dependency improves its own fake |
| `github.com/pelletier/go-toml/v2` | `v2.2.3` → `v2.4.3` | exported API unchanged for `NewDecoder`/`Decode`; parser rewrite gated by config tests |
| `github.com/jackc/pgx/v5` | `v5.11.0` → `v5.13.0` | only unused `Conn.SendBatch` signature moved; brings `puddle v2.2.3` |
| `tools/browser-smoke`: `chromedp` / `cdproto` / `go-json-experiment/json` | `v0.21.0` / `v0.157.8` / pseudo → `v0.24.0` / `v0.160.12` / `v1.27.2` | builds + vets clean; gated by one manual smoke run |

### WORTHWHILE-BUT-CAREFUL — fixes we want, API/behaviour surface touched (future tickets, not scoped)

1. **go-ical refresh** (`v0.0.0-20240127...` → `v0.0.0-20261112170022-46c5b53a1723`).
   Exported API is unchanged and it compiles + `internal/calendar`/`internal/server` tests pass, but
   three of its eight commits change behaviour on input we do not control: *decoder: return error
   instead of panicking on malformed param* (a hostile `.ics` from a CalDAV server currently
   panics the request goroutine), *refuse CR and LF in param values when encoding* (our generated
   iTIP replies and `.ics` exports currently cannot fail, and now can), and *fix recurrence dates
   ignored in the recurrence set function* (`RDATE`-only events expand wrong today — `internal/calendar/recurrence.go`
   builds `rrule.Set` by hand, so verify the interaction). Needs a dedicated ticket with tests for
   a malformed-param `.ics`, an attendee/CN value containing CRLF, and an `RDATE`-only event.
2. **go-webdav v0.7.0 → v0.8.0.** A genuine minor with a breaking client surface: `PutCalendarObject`,
   `PutAddressObject` and `RemoveAll` all gain an `opts` argument (5 call sites in 3 files), so it is
   not a "just bump". It also changes behaviour we depend on: multistatus and malformed calendar/
   address data become **non-fatal** in the client (today a single bad object fails the batch — that
   is a product decision, not a mechanical bump), the client now derives `ReadOnly` from
   `current-user-privilege-set` (our write paths would start refusing earlier), it preserves trailing
   slashes in `baseURL`/principal paths (touches `internal/dav/discovery.go`), and it adds
   `If-Match`/`If-None-Match` on client `PUT` plus `sync-collection`. Deserves its own ticket with
   the fake CalDAV/CardDAV tier extended for multistatus-with-errors and read-only calendars.
3. **modernc.org/sqlite v1.60.1 → v1.63.0 (+ `modernc.org/libc v1.80.1`).** The useful half is the
   context-aware lock waits and the shared-cache `BeginTx`, i.e. exactly the pool/contention paths
   this repo has already been burned by; the risky half is `SQLITE_OPEN_NOMUTEX` and the
   zero-length-BLOB `nil → []byte` change. Needs a ticket that bumps both modules together, states
   the libc pin rule, re-reads every `[]byte` scan for empty-vs-nil meaning, and proves data
   integrity with `PRAGMA integrity_check`, the migration test, and the SQLite-backed test suite
   under `-race`.

### LEAVE-ALONE — with the reason recorded so nobody re-audits blindly

| Dependency | Why we are not chasing it |
|---|---|
| `github.com/emersion/go-imap/v2` (`beta.8` → `beta.9`) | **Beta train.** `beta.9` is drop-in here (no exported removals in `imap`/`imapclient`; compiles and `internal/imap` tests pass), but the interesting items — don't tear the connection down on a dynamic `COPYUID`, don't drop a non-zero `Smaller` when combining criteria, unsolicited `LIST` handling, `NOTIFY`, read-only `SELECT` — all land in the sync/IDLE engine, which is the most delicate code we have. Chasing each beta buys churn. Take `beta.9` in one dedicated ticket **when one of those bugs actually bites us**, naming which one. |
| `github.com/emersion/go-sasl` (pseudo, 2024-10-20) | Already `@latest`; upstream has had no commit since 2024-10. There is nothing to bump. |
| `github.com/microcosm-cc/bluemonday` `v1.0.27` | Already `@latest`. Sanitizer progress this cycle came from *our* policy and CSS work (tickets 20/22), not from a library release; do not mistake "no bump available" for "no work needed". |
| `github.com/teambition/rrule-go` `v1.8.2`, `github.com/jaytaylor/html2text` (2026-03-03), `github.com/emersion/go-message` `v0.18.2` | All `@latest`. |
| `golang.org/x/net v0.63.0`, `x/crypto v0.59.0`, `x/sys v0.50.0`, `x/text v0.44.0`, `x/sync v0.25.0` | All `@latest`. The x/ family holds no second stale module behind the ticket-21 advisory. |
| `modernc.org/libc` (say, `v1.77.1` → `v1.82.14`) | Follows `modernc.org/sqlite`'s own pin **exactly** (upstream issue #177). Bumping libc on its own is how you get an unexplained SIGSEGV in the transpiled SQLite. It moves only with item 3 above. |
| `modernc.org/sqlite v1.64.0` | Documented upstream but **not yet on the proxy**; both carry-overs (`vfs/xts` encryption, `vfs.LockOpener`) are opt-in and unused here. Not a candidate. |

## Per-bump acceptance sketches

**Ticket 26 (SAFE list, root module).**
- `go get github.com/emersion/go-vcard@v0.1.0 github.com/emersion/go-smtp@v0.26.0
  github.com/migadu/go-managesieve@v0.1.7 github.com/pelletier/go-toml/v2@v2.4.3
  github.com/jackc/pgx/v5@v5.13.0`; `go mod tidy`; `go mod verify` clean.
- The `go.mod`/`go.sum` diff contains **only** those modules plus `jackc/puddle/v2 v2.2.2 → v2.2.3`.
  No toolchain line change, no unrelated churn. If a transitive pin holds one back, bump the holder
  and say so in the closing note.
- Gate: `scripts/ci.sh` green (`gofmt -l .` empty, `go build ./...`, `go vet ./...`,
  `govulncheck ./...`, `go test ./... -count=1`). Verified today on a `HEAD` snapshot; re-verify
  after the dark-reader work lands.
- One new test: a config test that a malformed `config.toml` still fails with a message naming the
  field/line (pins the go-toml `DecodeError` change), and — if `internal/addressbook` has a vCard
  fixture — one long-folded-line vCard that parses without quadratic blowup.
- `govulncheck ./...` output quoted verbatim in the closing note; expected to stay at zero findings.
- Nested module, same PR or its own commit: `cd tools/browser-smoke && go get
  github.com/chromedp/chromedp@v0.24.0 github.com/chromedp/cdproto@v0.160.12
  github.com/go-json-experiment/json@v1.27.2`, `go build ./...`, `go vet ./...`, then **one** manual
  `cmd/smoke` run against `make dev` recorded in the closing note. The root `go.mod` must not gain a
  chromedp line.

**Future ticket — go-ical refresh.** Bump to `v0.0.0-20261112170022-46c5b53a1723`; tests: malformed
param `.ics` returns an error instead of panicking (assert `parseEvent`/`ParseCalendar` error, no
recovered panic); `SetText`/`SetParam` with CRLF refused before anything is written to a CalDAV
`PUT`; `RDATE`-only event expands to the right occurrence set; full `internal/calendar` +
`internal/server` suites green.

**Future ticket — go-webdav v0.8.0.** Add `nil` opts at the 5 call sites and thread real options
where the new capability is wanted (`If-Match` on `PUT`, `RemoveAllOptions`); tests: fake
CalDAV/CardDAV backend that returns a multistatus with **mixed** successes and errors (assert the
successes survive and the failure is surfaced per object, not fatally); a read-only calendar
(assert the write path refuses with our own message, not a raw 403); discovery against a principal
URL with a trailing slash; `internal/dav/discovery_test.go` still green.

**Future ticket — modernc.org/sqlite v1.63.0 + libc v1.80.1.** Bump **both** in one commit and
assert `go list -m modernc.org/libc` equals the version named in the sqlite module's `go.mod`;
tests: `PRAGMA integrity_check` on a freshly migrated database, the migration test on both backends,
an explicit empty-BLOB vs NULL round-trip test on the column(s) that store binary payloads (the
`nil → []byte` change is the one that can silently alter meaning), the SQLite-backed suite under
`-race`, and a contended-writer test proving `busy_timeout` no longer outlives a cancelled context.

## Bottom line

Five root dependencies plus the smoke module's three are a **bump-and-gate**: `go-vcard`,
`go-smtp`, `go-managesieve`, `go-toml/v2`, `pgx/v5` — all verified green together on a `HEAD`
snapshot. Three are real work and belong in their own tickets: **go-ical** (security-relevant
panic/CRLF fixes, behaviour changes), **go-webdav v0.8.0** (breaking client signatures plus
non-fatal multistatus and `ReadOnly`), and **modernc.org/sqlite v1.63.0 + libc v1.80.1** (lock-wait
and shared-cache fixes, against `NOMUTEX` and the empty-BLOB change). `go-imap/v2` stays on
`beta.8` until a named beta-9 bug bites. Nothing else in the graph is stale — not one module in the
x/ family.
