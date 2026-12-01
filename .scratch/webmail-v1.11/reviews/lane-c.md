# Review — lane C (tickets 01, 06, 12, 13, 14 + the address-row a11y fix)

Lane worktree `/home/claude/webmail-v1.11-lane-c`, branch `v1.11-lane-c`, based on
`b449993`. Landed on `ponytail-audit` as merge `fdfb1ed` — the first of the four
merges, so the per-ticket commits survive for review. Review verdict: **OK with
notes** (two P2s, both pre-existing or measurement-only; neither blocks the
merge).

Consolidated from the lane's own `report/lane-c.md` and its committed
`review/verdict.md`; the transient `review/inputs.md` patch dump is not kept.

## Lane report

## Lane C report — v1.11 tickets 01, 06, 12, 13, 14

Branch `v1.11-lane-c`. One commit per ticket, ticket number in the subject.
Validation for every landed ticket: `go build ./...`, `go vet ./...`,
`go test ./...` green in this worktree.

| Ticket | Status | Commit |
|---|---|---|
| 13 one part classifier | done | `mailparse: one part classifier for both open paths (ticket 13)` |
| 01 named text part is an attachment | done | `mailparse: a named text part is an attachment too (ticket 01)` |
| 14 Sieve name with an embedded break | done | `managesieve: reject an embedded break in a script name (ticket 14)` |
| 12 dark answer + frame document cached | done (79% ≥ the 20% threshold) | `message: cache the dark answer and the frame document (ticket 12)` |
| 06 multi-address contacts | done | `contacts: model every address (ticket 06)` |

### 13 — one part classifier (done)

**Reproduction (written first, red at HEAD).**
`TestClassifyAgreesAcrossBothOpenPaths` in `internal/imap/part_test.go` drives one
table of eight MIME shapes through `mailparse.Parse` and through
`imap.OpenMessage` (fake IMAP server) and requires both to report the same plain
body, the same HTML body, the same attachment set (filename/content-type/disposition/inline)
and the same calendar count. At HEAD it failed on exactly the two probe cases:

```
Attachments = [pixel.png|image/png||inline=true] on the IMAP path, [...]inline=false on the parse path
HTML = "<p>FIRST</p>" on the IMAP path, "<p>SECOND</p>" on the parse path
```

**Fix.** `mailparse.Classify(PartHeader) PartClass` (`Body`, `Attachment`,
`Inline`) is exported with the one-rule/two-call-sites constraint in its doc
comment; `walkLeaf`, `selectTextParts` and `attachmentMetadata` all call it and
keep no predicate of their own. The IMAP selection was rewritten to mirror the
walk's merge rule, so the HTML winner is the last renderable part of a
`multipart/alternative` (RFC 2046, ADR-0008's fallback) and the first elsewhere,
and a Content-ID part is inline on both paths.

**HTML-winner choice and reason.** Last-renderable inside an alternative, as
`mailparse.Parse` already did and `TestParseAlternativeLastRenderableHTML` pins;
ADR-0008 records that fallback, so the IMAP path moved rather than the walk.

**Tests added/updated.** `TestClassify` (its own table, all acceptance rows),
`TestClassifyAgreesAcrossBothOpenPaths` (shared table, both paths, `wantAttachments`
per row). No existing test was deleted; none pinned the old per-path behaviour
apart from the disagreement itself.

### 01 — a named text part is an attachment too (done)

**Reproduction.** `TestParseKeepsNamedTextPartsAsAttachments` in
`internal/mailparse/mime_test.go`, five rows. Red at HEAD:

```
named_with_no_disposition:            attachment filenames = [], want [log.txt]
named_with_an_inline_disposition:     attachment filenames = [], want [log.txt]
named_part_that_is_the_first_plain_part: attachment filenames = [], want [log.txt]
```
(the `attachment; filename=` row and the unnamed row already passed.)

**Fix.** One line in the single classifier: `Attachment: !text || explicitAttachment || h.Filename != ""`.
`Body` is unchanged, so a named text part is *both* a body candidate and an
attachment; `walkLeaf` reads it as body and lists it, `attachmentMetadata` lists
it. The IMAP agreement table gained `wantAttachments`, and one row
("named plain with no disposition") asserts `log.txt` reaches the production
open path's attachment list.

### 14 — Sieve script name with an embedded break (done)

**Reproduction.** `TestScriptNameWithAnEmbeddedLineBreakIsRejected` in
`internal/managesieve/client_test.go` against the in-process ManageSieve server:
`a\r\nb`, `a\rb`, `a\nb`, `a\x00b` through `PutScript`, `SetActive`,
`DeleteScript`, then a successful save on the same connection and a script list
that holds no extra script. At HEAD the sentinel did not exist and the two-line
command desynchronised the session, so the following save read the previous
command's reply.

**Fix.** `checkScriptName` rejects CR/LF/NUL at the top of the three mutating
methods, before any byte is written, and reports `ErrScriptName`; the filters
handler turns it into "A script name cannot contain a line break or a NUL
character." while keeping the submitted script. Leading/trailing whitespace is
still trimmed by the handler and is asserted in the same test
(`TestFilterSaveRejectsAnEmbeddedLineBreakInTheName` covers the handler half).

### 12 — per-open work the render cache misses (done)

**Measurement first.** `BenchmarkMessageOpenAtThePartCap` in
`internal/server/bench_internal_test.go` opens a 1 MiB-part message in two
shapes (cache hit / cache miss) for a reader whose body preference is HTML.
Command: `go test ./internal/server -run '^$' -bench 'BenchmarkMessageOpen' -count=5 -benchmem`.

HEAD medians of `-count=5`, AMD Ryzen 5 3600, same session:

| shape | HEAD |
|---|---|
| `cache_hit` at the cap | 96,167,000 ns/op, 41.86 MB/op, 95,687 allocs/op |
| `cache_miss` at the cap | 177,700,000 ns/op |
| `BenchmarkMessageOpen` (1.6 KB) | 264,280 ns/op |

**Fix.** `sanitize.RenderEntry` carries `SelfDark`, decided once by
`sanitize.NewRenderEntry` (one `selfDarkScan` call on the miss that builds the
entry, zero on a hit); `message.go` reads it instead of calling
`SelfDarkStyling` per open. The frame document is cached in the same bounded LRU
under `sanitize.FrameKey(bodyKey, darkFilter, back)`, so a hit does no parse and
an evicted frame is rebuilt, never served wrong. The persisted L2 entry is
unchanged (it carries body+blocked only), so an L2 hit pays the scan once while
it warms L1. The detector's matching semantics are **not** changed — the
regexes stay and `selfdark_test.go`'s pinned match set still holds.

After, same command and machine:

| shape | after | change |
|---|---|---|
| `cache_hit` at the cap | 20,446,000 ns/op, 32.06 MB/op, 48,296 allocs/op | **−79%** |
| `cache_miss` at the cap | 175,700,000 ns/op | −1% (noise) |
| `BenchmarkMessageOpen` (1.6 KB) | 264,040 ns/op | — |

79% clears the ≥20% threshold, so the ticket lands as a win, not as no-change.

**Tests.** `TestRenderCacheScansForDarkStylingOnce` (sanitize, in-package call
counter: exactly 1 scan for a miss, 0 across five hits, 2 for a second message),
`TestNewRenderEntryRecordsTheDarkAnswer`, `TestFrameDocumentComesFromTheRenderCache`
(a seeded frame entry is what the view renders; the other dark answer misses), and
`TestCachedAndUncachedOpensRenderTheSameDocument` (cached and uncached opens
render the same bytes and the same dark outcome, for a self-dark and an ordinary
body). `docs/benchmarks.md` gains the cap-sized section and corrects the
"removes essentially the entire sanitize cost" sentence, which is true for
`BenchmarkRenderCacheHit` and not for a repeated open at the cap.

### 06 — multi-address contacts (done)

**Reproduced first.** `TestContactRoundTripKeepsEveryAddress` and
`TestEqualNumbersKeepTheirOwnPhoneTypes` in
`internal/addressbook/addressbook_test.go`. Red at HEAD: `Contact has no field
Addresses` (the model held one address), and the equal-number phone case returned
the first TEL's TYPE twice.

**Implemented.** `Contact.Addresses []Address` with `Address.Types`;
`writeAddresses` writes one ADR per modelled address, keeping each position's
parameters, group, PO box and extended address, appending an added entry and
dropping a removed one, writing no ADR when the list is empty and no `SetAddress`
anywhere; `contactFromObject` reads every ADR in order; `phoneParams` consumes
TEL fields in order so equal numbers keep their own TYPE; the form model is
`[]contactAddressForm` over the repeated
`street/city/region/postal_code/country` fields, capped at ten; the template
renders one `<div class="address-row" role="group">` of `.field` rows per address
with a `remove_address` button each and one `add_address` button (both submit the
existing `/contacts/save` route — no new route, no script, CSP-safe), and the
handler applies the row edit to the echoed form and re-renders without writing.
`static/app.css` groups the rows with the sheet's border and radius tokens.

Multiple addresses are modelled end to end: a card with two ADRs renders two
editable rows, edit and remove each write, and a blank row is dropped on save
rather than written as an empty ADR. (The "preserve verbatim" alternative was
rejected; this is the decided rule.)

Tests: `TestContactRoundTripKeepsEveryAddress`,
`TestEqualNumbersKeepTheirOwnPhoneTypes` (addressbook);
`TestContactSaveStoresEveryAddressRow`, `TestContactAddressRowAddAndRemove`,
`TestContactEditRendersOneRowGroupPerAddress` (server). Two single-address
struct literals in the server's contact tests followed the field rename
(`pimContact()` and the `created.Address` assertion in
`contacts_internal_test.go`, and the match test's literal in
`contacts_errors_internal_test.go`) — the grant for those two files was extended
for this landing.

`go build ./...`, `go vet ./...`, `go test ./...` green in this worktree;
`gofmt -l` clean.

## Review verdict

## Review — LANE C (b449993..26bf556, tickets 01/06/12/13/14 + a11y label fix)

### Per-ticket verdicts
- **13 shared classifier: PASS.** `mailparse.Classify` is the single predicate;
  `walkLeaf` (walk.go:148), `bodyPart` (open.go:264) and `attachmentMetadata`
  (open.go:315) all call it. One surviving second implementation found:
  `hasAttachmentPart` (internal/imap/envelope.go:175–201) — the folder-list
  paperclip flag keeps its own media-type/disposition rule and **disagrees with
  Classify on ticket-01's shapes** (a named text/plain part: Classify says
  Attachment, hasAttachmentPart says no paperclip). Pre-existing, not on an open
  path, outside ticket 13's three named seams → P2.
- **01 named text part: PASS.** `Body: text && !explicitAttachment` and
  `Attachment: !text || explicitAttachment || h.Filename != ""` (walk.go:266–271):
  a named text part is BOTH body and attachment. walkLeaf reads it as body AND
  lists it; the "first plain part" table row asserts both. Not attachment-only.
- **06 multi-address: PASS.** `Contact.Addresses []Address` end to end:
  `contactFromObject` reads every ADR, `writeAddresses` writes add/edit/remove
  per entry (no `SetAddress` sibling-dropper), template renders one group per
  address with add/remove controls, repeated fields parsed, blank row dropped.
  "Preserve untouched verbatim" was correctly NOT chosen.
- **12 open-path work: PASS with note.** `RenderEntry.SelfDark` set only via
  `NewRenderEntry` on a miss; `message.go` reads it — no surviving per-open
  `SelfDarkStyling` call (grep: only sanitize-internal). Frame cached under
  `FrameKey(bodyKey, darkFilter, back)`; LRU/version stamping untouched; store
  failure still a miss; detector regexes untouched (no semantics change).
  The counter (`TestRenderCacheScansForDarkStylingOnce`: 1 scan/miss, 0 across
  five hits, 1 for a second message) **proves the mechanism, not the 79%** —
  the magnitude is self-reported. Supervisor must run:
  `go test ./internal/server -run '^$' -bench 'BenchmarkMessageOpenAtThePartCap' -count=5 -benchmem`
- **14 embedded CR/LF/NUL: PASS.** `checkScriptName` (`ContainsAny "\r\n\x00"`)
  at the top of PutScript/SetActive/DeleteScript, before the lock and any byte
  written; handler surfaces a user-actionable sentence and keeps content;
  spaces/tabs not rejected; the follow-up save + ListScripts pins an
  und desynchronised connection.
- **a11y label fix: PASS, no P0.** Template: `aria-label="Address {{.Number}}"`
  (1-based) with `value="{{.Index}}"` (0-based) on the same button.
  `TestContactAddressRowLabelledOneSubmitsIndexZero` extracts the value from the
  rendered button markup (not a constant), asserts "0", and POSTs it, asserting
  the first row is the one dropped — the pin is real, not decorative.

### Findings
- P2 — envelope.go:175 `hasAttachmentPart` disagrees with `Classify` on named
  text parts (paperclip missing for a message whose only attachment is a named
  text part). Pre-existing, not caused by this diff. Smallest fix: derive the
  leaf decision in `hasAttachmentPart` from `mailparse.Classify`.
- P2 — ticket 12's 96ms→20ms is unverifiable here (no shell); mechanism proven
  by the counter, magnitude needs the bench command above. Re-run before release.
- No P0. No P1. Every acceptance criterion checked is met; none satisfied by a
  nearby substitute.

### Merge verdict
OK with notes.
