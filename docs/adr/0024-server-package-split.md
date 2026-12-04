# The `internal/server` split stops at step 0

**Status:** accepted (v2.1). No earlier ADR covers package layout, and this one
exists because the question was answered three times in three attempts and the
answer kept arriving as a 400-line plan rather than a decision. The measurements
below are the record; the rejected moves are not a backlog.

## Context

`internal/server` is **44 non-test files, 16,471 non-test lines** and 48,445 test
lines, on a `Server` struct of **38 fields** and **27 `With*` options** (measured
at `e07d9d0`). One file, `calendar.go`, is 2,534 lines of four unrelated
concerns. The independent review's finding 21 names the shape: HTTP handlers,
IMAP adapters, view models and domain logic share one package, so nothing in it
can be tested without constructing most of a god struct.

The obvious remedy — move the adapters and the view models into their own
packages — was planned in detail and then measured. Steps 1 and 2 both failed
their own premise, for reasons that are properties of the code, not of the
effort spent. This ADR records the decision to stop, and the four measurements
that forced it.

## Decision

**The split stops at step 0.** `internal/server` stays one package.

- **`internal/mailbox` exists** and is the handler-facing vocabulary for the
  three things a handler actually needs from the mail stack: a folder's
  well-known role, an account quota, and the outcome of a batch mutation.
  Handlers speak `mailbox.*`; the `pool_*` and `cache_*` adapters translate at
  the boundary, in one direction.
- **`internal/mailstore` is not extracted.** The eleven adapter files stay where
  they are.
- **`internal/calendarview` is not extracted.** The calendar view models stay in
  `calendar.go`.
- **No production type is exported for a test's convenience**, now or as a
  precondition of a later split. A seam that exists so a test can cross a
  package boundary inverts the dependency and outlives its reason.

## Considered Options

Each option is recorded with the measurement that rejected it. The numbers are
the value of this ADR: without them the same four moves get proposed again and
each one has to be re-derived from scratch.

### 1. Map the `imap.*` leaks onto an app vocabulary — **accepted, landed** (`fe5d63d`)

The sweep found **11 handler-facing leaks**, not the four the review cited, in
three tiers: result types on a hook-facing interface (`BulkActions.DeleteMany`
returning `imap.DeleteResult`), transport concepts inline in handlers
(`imap.StartTraffic`, `imap.ErrMessageNotFound`, flag bits), and transport enums
on wire/render types (`FolderNode.SpecialUse imap.SpecialUse`). All eleven were
mapped onto `internal/mailbox`; the handler layer now names no `internal/imap`
type.

Measured under one definition — a file imports `internal/imap` iff its import
block names the module-qualified path, not if a comment mentions it —
**importers went 17 → 9**. (Counting any mention of the string gives 13 → 9's
sibling figure, 13; the comment-only matches are `actions.go`, `attention.go`,
`bulk.go`, `undo.go`, each describing how its own seam is implemented. A comment
is not a dependency.)

This is the step that answers finding 21's *leakage* half, which is why the stop
line is after it rather than before.

### 2. Extract `internal/mailstore` as a mechanical move — **rejected: 34 undefined identifiers**

The cluster is eleven files, ~2.0k lines, with zero `Server` fields and zero
`Server` methods; it looked like a `git mv`. Changing only the package clause and
building with `-gcflags=-e` reported **34 undefined identifiers**, because the
seam vocabulary is *declared in the files that stay*: **13 seam interfaces**
(`MessageStore`, `MessageActions`, `BulkActions`, `UndoMover`, `SearchStore`,
`FilterStore`, `DraftStore`, `FolderSource`, `AttentionFolderCreator`,
`QuotaSource`, `MessageSource`, `PartSource`, `SentFiler`) and **21 DTOs and
helpers** (`MessageQuery`, `CachedPage`, `MailMessage`, `BulkQuery`, `UndoMove`,
`SearchQuery`, `FolderNode`, …), plus a second-order dependency the compiler
could not reach: `BulkQuery.Filter` is a `listFilter` whose three unexported
methods are called from the staying `messages.go`.

So step 1 is a **seam extraction, not a move** — roughly twenty files, with a
`type X = mailstore.X` alias layer so handler types do not churn. That alias
layer is the tell: the new package would own the handler layer's DTOs rather than
a coherent unit having moved. And it converts **0** white-box test files: the
eleven test files that would move stay white-box in their new package. Eleven
files of churn for no testability is not the trade finding 21 asks for.

### 3. Extract `internal/calendarview` (the view models) — **rejected: 0 of 5 test files convert**

The view models pass the receiver check: lines 94–509 and 731–800 of
`calendar.go` contain no `*Server` method, so the *move* is possible. The tests
are the problem. Of the five candidate files (1,459 lines, 41 `Test*` functions),
**23 functions call server test helpers** — they render a page through
`server.New(...)` — and no file converts as a file. The surviving 18 pure
functions could only become `package calendarview_test` by exporting seven
helpers (`materializeDays`, `viewWindow`, `shiftAnchor`, `weekStart`,
`windowLabel`, `assignLanes`, `gridMarks`). As white-box `package calendarview`
tests they need no export, and then the step's entire payoff — the 5 converted
files it was proposed for — is **0**.

### 4. Convert the ten "already-convertible" white-box test files in place — **rejected: 0 of 10**

The cheapest lever on the table: ten files that drive HTTP behaviour and
reference at most three unexported symbols. A per-file copy-in probe (copy one
candidate in as `package server_test`, `go vet`, read the error, delete, repeat)
found **0 of the 10 convert**. First blocker per file: `htmlOnlySource`,
`requestOrigin`, `New`, `fakePartSource` (×2), `fakeMessageStore`,
`fakeIdentityStore`, `fakeSender`, `responseWriter`, `newFakeSessionStore` — a
shared test-helper graph whose fakes name server types (`MessageQuery`,
`MessageOpenQuery`, `PartQuery`), so no helper package can serve both test
packages: a white-box test cannot import a package that imports
`internal/server`, and `go test` refuses with **`import cycle not allowed in
test`**. That fact is structural, not incidental, and it kills the whole family
of helper-package options before any trade-off matters.

### 5. Export the seams so the tests can move — **rejected on principle**

Considered and declined at each of the steps above. Exporting `parts`, the auth
context key, or seven formatting helpers widens the production API permanently
to buy at most ten of 102 white-box files, and the next attempt would cite those
exports as evidence the seam is needed. Test seam at the point of consumption, or
nothing.

## Consequences

- **What the status quo costs:** a 44-file package where twenty handlers cannot
  be found without scrolling, `calendar.go` at 2,534 lines of four concerns, and
  **102 white-box test files** (`package server`) against 42 black-box — 1,119
  `Test*` functions in total, measured at `e07d9d0`. The 38-field struct and its
  27 options are a real cost, and option grouping is the cheap independent fix;
  it is not done by this ADR and does not need the split.
- **What it does not cost any more:** the handler layer names no `internal/imap`
  type. `FolderNode.SpecialUse` is `mailbox.SpecialUse` since `fe5d63d`, so
  rendering a folder tree no longer drags the mail stack into a render model.
  Finding 21's leakage half is closed; only its file-count half stands.
- **What the status quo also does not cost:** testability, beyond what a package
  move could have bought. The remaining white-box tests are white-box because
  they exercise handler behaviour through server helpers — an `httptest` request
  that then reads a rendered body. Relocating a package cannot change that.
- **What a future attempt must do differently:** seam at the point of
  consumption, not by moving packages. Concretely, the seams for a request-scoped
  session/view-cache object (finding 19's scoping bug), per-route dependency sets
  instead of one 38-field struct, and fewer, better tests. A `gopls
  rename`-driven file move is not the lever it looks like.

## Follow-ups

- **The ten `httptest`-style conversions are not available.** This bullet is
  where the plan that preceded this ADR put them; the measurement above (0 of 10)
  is why they are recorded as unavailable rather than pending.
- **If the white-box count matters later, the lever is fewer, better tests, not
  relocation.** The 102 files are the number to move; no package boundary moves
  it.
- Numbers this record inherited were measured at earlier HEADs and drifted as the
  tree changed. `e07d9d0` reads 44 non-test files (the plan said 43), 16,471
  non-test lines (16,220), 38 `Server` fields (37), 1,119 `Test*` functions
  (1,124), and 102/42 white-box/black-box test files (102/43). Re-measure before
  quoting; the shape is what the numbers establish, not any single figure.
