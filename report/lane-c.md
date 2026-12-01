# Lane C report — v1.11 tickets 01, 06, 12, 13, 14

Branch `v1.11-lane-c`. One commit per ticket, ticket number in the subject.
Validation for every landed ticket: `go build ./...`, `go vet ./...`,
`go test ./...` green in this worktree.

| Ticket | Status | Commit |
|---|---|---|
| 13 one part classifier | done | `mailparse: one part classifier for both open paths (ticket 13)` |
| 01 named text part is an attachment | done | `mailparse: a named text part is an attachment too (ticket 01)` |
| 14 Sieve name with an embedded break | done | `managesieve: reject an embedded break in a script name (ticket 14)` |
| 12 dark answer + frame document cached | done (79% ≥ the 20% threshold) | `message: cache the dark answer and the frame document (ticket 12)` |
| 06 multi-address contacts | **blocked** — parked complete on branch `v1.11-lane-c-ticket06-wip` | `wip(06): …` (2 commits) |

## 13 — one part classifier (done)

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

## 01 — a named text part is an attachment too (done)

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

## 14 — Sieve script name with an embedded break (done)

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

## 12 — per-open work the render cache misses (done)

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

## 06 — multi-address contacts (BLOCKED, work parked)

**Reproduction (written first).** `TestContactRoundTripKeepsEveryAddress` and
`TestEqualNumbersKeepTheirOwnPhoneTypes` in
`internal/addressbook/addressbook_test.go`. Red at HEAD: `Contact has no field
Addresses` (the model holds one address), and the equal-number phone case
returned the first TEL's TYPE twice.

**Implemented so far (all on branch `v1.11-lane-c-ticket06-wip`).**
`Contact.Addresses []Address` with `Address.Types`; `writeAddresses` writes one
ADR per modelled address, keeping each position's parameters, group, PO box and
extended address, appending an added entry and dropping a removed one, writing no
ADR when the list is empty and no `SetAddress` anywhere; `contactFromObject` reads
every ADR in order; `phoneParams` consumes TEL fields in order so equal numbers
keep their own TYPE; the form model is `[]contactAddressForm` with repeated
`street/city/region/postal_code/country` fields; the template renders one
`<div class="address-row" role="group">` of `.field` rows per address with a
`remove_address` button each and one `add_address` button (both submit the
existing `/contacts/save` route — no new route, no script, CSP-safe), and the
handler applies the row edit to the echoed form and re-renders without writing.
Tests added there: `TestContactSaveStoresEveryAddressRow`,
`TestContactAddressRowAddAndRemove`, `TestContactEditRendersOneRowGroupPerAddress`.
**Verified green** in a throwaway worktree once the two blocked struct literals
below are updated: `go build ./...`, `go vet ./...`, `go test ./...`.

**Why it is blocked.** Renaming the field breaks two *ungranted* server test
files, each a single struct literal:
`internal/server/contacts_internal_test.go` (`pimContact()`'s `Address:` and the
`created.Address` assertion — this file is in ticket 06's ownership row but not
in this lane's brief file list) and
`internal/server/contacts_errors_internal_test.go:252` (`TestContactMatchesFindsAPhoneANoteAndAnAddress` —
not in the spec's ownership table at all). Without them `./internal/server/`
does not compile. `contact_supervisor` reported the parent is blocked in an
async:false workflow and cannot answer, so no permission was granted and the work
was parked rather than committed outside the grant.

**Resume with:** permission for those two literal edits, then `git switch
v1.11-lane-c-ticket06-wip`, apply them, run the suite, and rebase the two `wip(06)`
commits onto `v1.11-lane-c` as one commit titled
`contacts: model every address (ticket 06)`.

## Files needed but not granted
- `internal/server/contacts_errors_internal_test.go` — one struct literal (ticket 06).
- `internal/server/contacts_internal_test.go` — granted by ticket 06's ownership row,
  absent from this lane's brief list; needed for the same reason (two literals).
  The row tests themselves were added there.
