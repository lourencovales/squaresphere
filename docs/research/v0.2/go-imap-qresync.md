# Research: does go-imap/v2 support QRESYNC/VANISHED client-side? (Ticket 04)

> **Offline brief.** This run had no network tools. Every claim about code outside
> this repo is tagged **[UNVERIFIED — no web access]**; claims about this repo are
> backed by the exact file paths cited. See "Needs verification" for the external
> questions the parent must confirm before this is recorded as the answer.

## Question

Does `github.com/emersion/go-imap/v2` now support QRESYNC / VANISHED **client-side**?
Give the exact version or PR. Should the sync rewrite consume it?

## Bottom line

- **Answer: No** — not in the upstream line this repo verifies. As of the last
  state I can inspect (the pinned `v2.0.0-beta.8` plus this repo's own research),
  client-side QRESYNC/VANISHED is not present in a released go-imap/v2. The
  `VANISHED` client work is recorded in-repo as an **unmerged PR (#757)**. The
  "now" part of the question is **[UNVERIFIED — no web access]**.
- **Exact version/PR:** none merged that I can verify. The only concrete marker is
  PR **#757** ("client `VANISHED` handling in review"), taken from this repo's
  research brief — not from a freshly fetched source. A **third-party fork**
  (`mailnite/go-imap/v2`) advertising `QResyncOptions` indicates QRESYNC was
  implemented out-of-tree rather than merged upstream **[UNVERIFIED — no web access]**.
- **Should the sync rewrite consume it? No.** Keep the CONDSTORE
  `CHANGEDSINCE` patch path and keep the `MailboxConn` seam so a QRESYNC-capable
  SELECT can slot in if/when upstream merges it. The ADR 0007 deferral still holds.

## In-repo evidence (verifiable offline)

1. **The pin is old enough to predate any client QRESYNC.** `go.mod` pins
   `github.com/emersion/go-imap/v2 v2.0.0-beta.8` (hash in `go.sum`); the module
   cache contains only that version
   (`.../cache/download/github.com/emersion/go-imap/v2/@v/list` → `v2.0.0-beta.8`).
2. **The pinned source rejects QRESYNC client-side.** In the cached
   `v2.0.0-beta.8` tree, `imapclient.Enable` explicitly returns
   `cannot enable %q: not supported` for anything other than
   `IMAP4rev2 / UTF8=ACCEPT / METADATA` (so `ENABLE QRESYNC` is rejected), and
   `imap.SelectOptions` carries only `ReadOnly` and `CondStore` — there is no
   QRESYNC option and no known-UID/modseq SELECT form. `imap.FetchOptions` exposes
   `ChangedSince` (CONDSTORE) but no `VANISHED` fetch mode. Sources:
   `.../go-imap/v2@v2.0.0-beta.8/imapclient/enable.go`,
   `.../imapclient/select.go`, `.../select.go`, `.../fetch.go`.
3. **This repo's own brief says it is unmerged.** `docs/research/00-go-mail-libraries.md`
   marks QRESYNC client support "✗ (partial)" / `VANISHED` handling "in review
   PR #757", and its Gaps section says: "treat QRESYNC as unsupported in
   production v2 for now", "Check current merge state before relying on
   server-side CONDSTORE".
4. **The blueprint already assumes it is deferred.** `docs/BLUEPRINT.md` Phase 2:
   "full QRESYNC (VANISHED) is still in-review upstream - baseline sync uses UID
   ranges + CHANGEDSINCE"; Phase 3.4: use "VANISHED when QRESYNC available (monitor
   go-imap PR #757; else UID SEARCH 1:last and diff)".
5. **The shipped sync does not consume it.** `internal/imap/sync.go` implements the
   patch branch with `FetchChangedListMetadata` (CONDSTORE `CHANGEDSINCE`) and does
   not handle `VANISHED`; its `BranchPatch` doc admits the branch is taken only
   when "no message had been expunged", so expunges force a rebuild. There is no
   `VANISHED` type or response handler wired anywhere in `internal/imap/`.
6. **ADR 0007 (as stated in the ticket)** deferred QRESYNC/VANISHED because upstream
   support was unmerged. *(I could not open an `docs/adr/0007*.md` file with the
   read tool from this run; the characterization above is taken from the ticket
   text. Confirm the exact ADR slug and re-read it.)*

*Note:* this file did not exist before this brief, so no prior v0.2 note was
overwritten.

## What client "support" would actually require (spec basis)

These are the protocol pieces a client must implement for QRESYNC; listed so the
parent can test an upstream claim against them. RFC references are external and
**[UNVERIFIED — no web access]**:

- `ENABLE QRESYNC` after login (RFC 5161 / RFC 7162).
- A SELECT form carrying `(QRESYNC (lastUIDVALIDITY lastMODSEQ [knownUIDs] [seqRanges]))`.
- Parsing of the `VANISHED (EARLIER ...)` response and distinguishing the
  non-`EARLIER` form (RFC 5162/7162).
- `UID FETCH ... (CHANGEDSINCE n VANISHED)`.

A fork advertising `QResyncOptions` suggests at least some of these exist
out-of-tree **[UNVERIFIED — no web access]**.

## Recommendation for the sync rewrite

- **Do not consume QRESYNC now.** Treat upstream as unsupported until verified.
  The current CONDSTORE-only patch path is the correct floor; expunge handling
  via rebuild is acceptable while QRESYNC is unavailable.
- **Keep the deferral honest:** the `MailboxConn` interface in
  `internal/imap/sync.go` is already the seam — add a QRESYNC-capable SELECT +
  `VANISHED` drain behind it only once upstream ships it.
- **If it *is* needed before upstream merges,** the options are: wait for PR #757
  merge; adopt a maintained fork (`mailnite/go-imap/v2`) with a supply-chain
  review; or hand-roll `VANISHED` parsing — which is not clean against beta.8's
  API. Prefer waiting.

## Needs verification (searchable questions for the parent)

1. Has go-imap PR **#757** merged, and into which milestone/release?
2. Does any tagged `go-imap/v2` release newer than `v2.0.0-beta.8`
   (e.g. `beta.9`) expose client QRESYNC — a `SelectOptions.QResync` field, an
   `imapclient.Enable(imap.CapQresync)` path, or a `VANISHED` response type?
3. On the `v2` master branch, is there an `imap.RespVanished` / `handleVanished`
   and does `UnilateralDataHandler` surface `VANISHED`?
4. What is the **current latest** `go-imap/v2` version and do its release notes /
   CHANGELOG mention QRESYNC or VANISHED?
5. Is `mailnite/go-imap/v2` actively maintained, which upstream commit does it
   fork from, does it expose `QResyncOptions`, and is it a stopgap or intent to
   merge?
6. Search pkg.go.dev for `SelectOptions` and `EnableOptions` in
   `github.com/emersion/go-imap/v2` to confirm the exact API surface of client
   QRESYNC.
7. Confirm the exact slug/content of **ADR 0007** ("deferred because unmerged") and
   whether the deferral's stated merge condition has since been met.

## Sources

**In-repo (primary, read this run):**

- `go.mod`, `go.sum` — pin `v2.0.0-beta.8` + hash.
- `.../go-imap/v2@v2.0.0-beta.8/imapclient/enable.go`, `.../imapclient/select.go`,
  `.../select.go`, `.../fetch.go` — QRESYNC absent; only CONDSTORE.
- `docs/research/00-go-mail-libraries.md` — QRESYNC matrix row + Gaps (PR #757).
- `docs/research/03-imap-caching-performance.md` — QRESYNC resync value / Dovecot
  support (background).
- `docs/BLUEPRINT.md` (Phase 2, Phase 3.4) — "in-review upstream … monitor PR #757".
- `internal/imap/sync.go`, `internal/imap/client.go` — no `VANISHED` consumption.
- `docs/research/README.md` — naming/convention for research briefs.

**External (referenced, not fetched this run) [UNVERIFIED — no web access]:**

- RFC 7162 (CONDSTORE + QRESYNC) — <https://www.rfc-editor.org/rfc/rfc7162.html>
- RFC 5162 (QRESYNC original) — <https://www.rfc-editor.org/rfc/rfc5162.html>
- RFC 5161 (ENABLE) — <https://www.rfc-editor.org/rfc/rfc5161.html>
- `github.com/emersion/go-imap` (PR #757 / releases / v2 branch) — to be confirmed.
- `github.com/mailnite/go-imap/v2` (fork) — to be confirmed.
