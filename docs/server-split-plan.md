# `internal/server` decomposition — plan for review

Planning artefact only. No Go code changed.

- Base: `HEAD = c866ca7` ("fix(message): name the message in the sandboxed frame's accessible title"), two commits after `e656a18`.
- Measured at that HEAD: **43 non-test files / 16,220 non-test lines**, 142 `*_test.go` (47,773 lines), **37 `Server` fields**, **27 `With*` options**, **17 of 43 non-test files import `internal/imap`** (§7.4 fixes the counting definition; every number in this document is under it).
- Test packages: **97–100 files `package server`** (white-box), **~40 `package server_test`** (black-box), 1,105 `Test*` functions. The review's "100 of 139" is a floor/rounding difference; the ratio is right (~70% white-box).


> **Status (updated at `HEAD = 1f943eb`).** Step 0 landed as `fe5d63d`
> (`internal/mailbox` vocabulary; its own count of non-test `internal/imap`
> imports was 17 -> 9 under §7.4's definition, the one this document uses now). **Step 1 was
> attempted and rejected** - the adapter cluster is not the clean cut §1 claims.
> Read **§7 "Corrections after attempting step 1"** before acting on §3.

---

## 1. Cluster map (by call edges, not by filename)

Method: for every non-test file, resolve each `s.X` reference to the file that *declares* `X`, count file→file edges. `out` = files this one reaches into, `in` = files that reach into it.

| cluster | files | lines | `Server` fields touched | kind |
|---|---|---|---|---|
| **Routing** | `routes.go` | 366 | `mux`, `render` | (a) handler wiring — **out=61, in=1**, the only real fan-in hub |
| **HTTP plumbing / session** | `middleware.go`, `auth.go`, `login.go`, `leave.go`, `health.go`, `shortcuts.go` | ~2.1k | `auth`, `logger`, `render`, `realtime`, session/cookie consts | (a) + session domain |
| **Message read** | `messages.go`, `message.go`, `part.go`, `invitation.go`, `search.go`, `requestmemo.go`, `messages_revalidate.go` | ~3.5k | `messages`, `opener`, `parts`, `renders`, `renderStore`, `remotePolicy`, `realtime`, `hooks`, `actions`, `bulk`, `nowFunc`, `revalidateMu`, `revalidated` | (b) view models + (a) |
| **Message mutate** | `actions.go`, `bulk.go`, `attention.go`, `undo.go` | ~1.5k | `actions`, `bulk`, `undo`, `undoMove`, `attentionFolders`, `moveProbe`, `folders`, `bulk` | (a) + (e) domain outcomes |
| **Compose / send** | `compose.go`, `compose_draft.go`, `reply.go`, `send.go` | ~2.2k | `sender`, `sent`, `sendGate`, `drafts`, `maxMessageSize`, `maxAttachments`, `identities`, `hooks` | (a) + (e) |
| **Calendar** | `calendar.go` (2,534), `calendar_invite.go`, `invitation.go` | 3,638 | `calendar`, `calendarStore`, `calendarPrefs`, `calendarActions`, `sender`, `identities`, `opener`, `messagePage` | (b) lines 94–509 + 731–800, (a) handlers, (e) CalDAV/Sieve orchestration |
| **Contacts** | `contacts.go` | 926 | `contactStore`, `contacts`, `render` | (a)+(b), self-contained |
| **Settings / filters / folders / quota** | `settings.go`, `filters.go`, `identity.go`, `folders.go`, `quota.go`, `pool_filters.go` | ~2.0k | `settings`, `calendarPrefs`, `identities`, `filters`, `folders`, `hooks` | (a)+(b), tiny domain |
| **Realtime** | `realtime.go`, `realtime_lifecycle.go` | 846 | `realtime`, `messages`, `folderTree`, `logger` | (a) + lifecycle domain |
| **Adapter over `internal/imap` + `internal/cache`** | `cache_messages.go`, `cache_search.go`, `pool_drafts.go`, `pool_filters.go`, `pool_folders.go`, `pool_message.go`, `pool_part.go`, `pool_sent.go`, `syncflight.go`, `matches.go`, `snippet.go` | ~2.0k | **zero `Server` fields and zero `Server` methods** — every type here is a plain struct with its own receiver (`CachedMessageStore`, `PoolFolderSource`, …) | (c) + (d) |
| **Composition root** | `server.go` | ~600 | all 37 | constructor |

**Already-clean cut lines** (only coupling is "a handler calls a method"):
`cache_messages.go`, `cache_search.go`, `pool_*.go` (7), `syncflight.go`, `matches.go`, `snippet.go` — `out=0–1`.
`realtime_lifecycle.go` — `out=1` (`s.hooks` only).
`folders.go` (`out=0`), `messages_revalidate.go` (`out=0`), `identity.go` (`out=0`), `health.go` (`out=0`), `part.go` (`out=0`), `quota.go` (`out=0`).
`calendar.go` lines 94–509 and 731–800 — pure functions and `func (p agendaPage)` methods, **no `*Server` receiver at all**.
`contacts.go` — `out=1`, self-contained domain.

**Tangled through shared mutable state** (do not cut these apart without designing a session object first):
`requestmemo.go` (a `*requestMemo` stashed in the request context, written by `bulk.go:345`, `login.go:329-335`, `messages.go:531`) ↔ `messages.go` ↔ `bulk.go` ↔ `realtime.go`.
`messages_revalidate.go` (`s.revalidateMu` + `s.revalidated` map, read by `messages.go:580` and `realtime.go`) — one mutex on the god struct guarding a per-(user,folder) stamp.
`undo.go` (`s.undo` + `s.undoMove`, shared by `bulk.go`, `attention.go`) — and finding 19 says the stack is already mis-scoped (per-server, documented per-account).
`routes.go` (`in=61`) — every handler file names `s.handleX`; it is the package's spine, not a leaf.

---

## 2. `imap.*` leaks through the handler-facing seam — the actual list

The review cites four; the sweep finds **eleven**, in three tiers.

**Tier A — result types on a hook-facing interface (must be mapped first):**

| seam | signature | handler consumer |
|---|---|---|
| `bulk.go:74` | `BulkActions.DeleteMany(…) (imap.DeleteResult, error)` | `bulk.go:457` (`len(result.Expunged)`) |
| `bulk.go:80` | `BulkActions.MoveMany(…) (imap.MoveResult, error)` | `bulk.go:260` (`len(result.Moved)`), `:273` (log fields), `undo.go:120`, `:165` |
| `pool_folders.go:13` | `folderConn.ListFolders(ctx) ([]*imap.Folder, error)` | `folders.go:106 folderNodes`, `:243-253` |
| `pool_folders.go:15` | `folderConn.QuotaRoot(ctx, string) (imap.Quota, error)` | `pool_folders.go:90`, `quota.go:15` |
| `pool_drafts.go:14,16` | `ReplaceDraft`/`DeleteDraft` → `imap.DraftExpunge`; `:25 ForgetDrafts(imap.DraftExpunge)` | `compose_draft.go` |
| `pool_sent.go:16` | `DeleteDraft(…) (imap.DraftExpunge, error)` | `send.go` |
| `cache_messages.go:60-63` | `folderSyncer`: `imap.SyncPlan`, `imap.SyncResult`, `*imap.ColdSync`, `imap.MailboxConn` ×4 | `cache_messages.go` only (internal to the adapter) |
| `pool_message.go:16-17` | `*goimap.SelectData`, `imap.OpenOptions`, `*imap.OpenedMessage` | `message.go`, `invitation.go` via `MessageSource` |
| `pool_part.go:16-17` | `imap.PartOptions`, `*imap.DownloadedPart` | `part.go` |

**Tier B — transport concepts inline in handlers (no seam, direct import):**
`message.go:427` `imap.StartTraffic`, `:488` `imap.ErrMessageNotFound`, `:506` `imap.FlagFlagged`; `messages.go:161-164` `imap.FlagSeen`/`FlagFlagged`, `:511` `StartTraffic`; `attention.go:178` `imap.ErrMoveUnsupported`; `compose.go:292` + `send.go:277` `imap.DraftMarkerHeader`.

**Tier C — transport types inside view models / wire types:**
`folders.go:29` `FolderNode.SpecialUse imap.SpecialUse` (a *render model* carrying a transport enum; switched at `:243-253`); `cache_search.go:147-160` `imap.SearchCriteria`; `undo.go:173 moveBackUIDs([]goimap.UID)`; `realtime_lifecycle.go:69 imap.Config`/`WatcherOptions`.

**Replacement types** (all plain data, declared next to the handlers, adapters convert in `pool_*.go` / `cache_*.go`):

```go
type BulkResult struct { Moved, Expunged []uint32 }              // bulk.go:80
type MoveResult struct { DestUIDs []uint32; MessageIDs []string } // bulk.go:80 → undo.go
type Folder struct { Name string; SpecialUse SpecialUse; Unread int; Children []*Folder }
type Quota  struct { Used, Limit int64; Available bool }
type DraftExpunge struct { Folder string; UIDValidity uint32; UIDs []uint32 }
type SyncVerdict struct{ Branch Branch; Filled bool }            // cache_messages.go:60-63
```
`SpecialUse` becomes a `server`-owned string enum (it is already just `\Drafts`, `\Sent`, `\Archive`, `\Junk`, `\Trash`, `\None` — `folders.go:243-253`).
`SelectData` is only used for `UIDValidity` in `pool_message.go`/`pool_part.go`; replace with `uint32`.
`StartTraffic`/`ErrMessageNotFound`/`ErrMoveUnsupported`/flag bits: wrap once behind `mail.ErrNotFound`, `mail.ErrMoveUnsupported`, and a `Flag` type. This is the one place a small `internal/mailbox` shared package is justified (result + error + flag vocabulary only, ~120 lines, no behaviour).

**After Tier A+B:** `bulk.go`, `folders.go`, `quota.go`, `undo.go`, `attention.go`, `compose.go`, `send.go` stop importing `internal/imap` → **17 → ~10** files (same definition as §7.4: files whose import block names the path).

---

## 3. Extraction order

Ranked by (risk × churn), each step one PR, no behaviour change.

### Step 0 — map the seam result types (design-first, land first)
New `internal/mailbox` (result/error/flag vocabulary) + conversion helpers in `pool_*.go`, `cache_*.go`. Rewrite `bulk.go`, `folders.go`, `quota.go`, `undo.go`, `attention.go`, `message.go`, `messages.go` off `imap.*`.
- Files: 12 changed, ~350 lines. **Risk: low.** **Mechanical except the vocabulary** — `MoveResult`/`DeleteResult`/`Quota` need naming (this is design; ~1h, one reviewer pass).
- Churn: touches 4 of the 11 clusters but only at the boundary; no handler body changes.
- Tests: 4 existing white-box assertions rewritten (`bulk_internal_test.go`, `bulk_move_internal_test.go`, `folders`/`quota` fakes), **2 new black-box** (`bulk_result_response_test.go` — POST the action bar and read the status line; `move_undo_result_test.go`). `compatibility_contract_internal_test.go` unchanged.
- Why first: it is the review's stated prerequisite. Doing it after `mailstore` means the extraction carries `imap.*` into a second package and you map the seam twice.

### Step 1 — extract `internal/mailstore` (mechanical move)
Move `cache_messages.go`, `cache_search.go`, `pool_drafts.go`, `pool_filters.go`, `pool_folders.go`, `pool_message.go`, `pool_part.go`, `pool_sent.go`, `syncflight.go`, `matches.go`, `snippet.go` (**11 files, ~2.0k lines**) plus the seam interfaces they implement (`MessageStore`, `BulkActions`, `FolderSource`, `DraftStore`, `Sender`-adjacent, `SnippetStore`, `MessageActions`, `MoveProbe`). `mailstore` imports only `internal/imap`, `internal/cache`, `internal/mailbox` → acyclic. `server` keeps thin aliases so handler types do not churn.
- **Risk: low-medium.** **Mechanical**: `package server` → `package mailstore`, `New*` constructors already exported, `go build` finds the ~15 unexported helpers that leaked (`folderNodes`, `moveBackUIDs`, `renderCacheKey`).
- Tests moved: **11 white-box files** (`cache_*` 3, `pool_*` 7, `syncflight` 1) leave `internal/server`. Honest accounting: they stay white-box *in their new package* — **0 convert to black-box** from this step. `internal/server`'s white-box count drops **100 → 89**.
- New at the boundary: `mailstore/public_api_test.go` (`package mailstore_test`, ~8 tests) driving each constructor through `internal/mailbox` types only — that is what makes the seam real.

### Step 2 — extract the calendar view models (mechanical, highest line payoff)
Move `calendar.go:94-509` (view structs + formatting methods) and `:731-800` (URL builders) into `internal/calendarview` — **~430 lines, zero `*Server` receivers, zero I/O**. Templates stay in `internal/server/` (`base.html`, `partials/`) and are only string-keyed at runtime, so no compile coupling.
- **Risk: low.** **Mechanical.** `calendar.go` drops from 2,534 → ~2,100.
- Tests moved: **5 white-box** (`calendar_views`, `calendar_grid`, `calendar_cell_count`, `calendar_grammar`, `calendar_narrow`) → they become `package calendarview_test` (black-box) automatically, because nothing unexported is needed. **+5 black-box.**
- New: none needed beyond the move; add `calendarview` golden-format tests only if a formatting method has no coverage today.

### Step 3 — extract the calendar domain orchestration (`internal/invite`)
Move `calendar_invite.go` (461) + `invitation.go` (643) + the `sendInvitations`/`reschedule` half of `calendar.go` → ~1.1k lines. **Needs an interface designed first**: `Inviter` (event in, RSVP out), fed by `sender`, `identities`, `calendarStore`, `opener`. Risk **medium** — `invitation.go` re-enters `message.go` (`s.renderMessage`, `s.requestOrigin`) for the RSVP flow, so the seam is a return value, not a call.
- Tests moved: **2 white-box** (`calendar_invite`, `invitation`) → 1 stays white-box in the new package, 1 becomes black-box.
- **Churn high, risk medium: this is the first step that is not merely a move.** Consider deferring past the stop line.

### Step 4 (post-stop, optional) — `internal/composeflow`
Move `send.go` + `compose_draft.go` orchestration (~700 lines). Needs `Sender`, `SentFiler`, identity and attachment seams designed. Risk **medium-high** (attachments spool to temp files, `composeRequestLimit`, request-scoped). **Not needed to answer finding 21.**

**Cumulative white-box accounting**

| step | white-box files leaving `internal/server` | converted to black-box | `internal/server` white-box |
|---|---|---|---|
| today | — | — | ~100 of 139 |
| 0 | 0 | +2 | ~100 |
| 1 | 11 | +8 (new boundary tests) | **89** |
| 2 | 5 | +5 | **84** |
| 3 | 2 | +1 | **82** |

Separately, **10 existing white-box files are convertible with no extraction at all** (they use `httptest` and reference ≤3 unexported symbols): `message_frame_internal_test.go`, `message_origin_internal_test.go`, `handler_internal_test.go`, `attachment_internal_test.go`, `part_internal_test.go`, `realtime_drop_internal_test.go`, `compose_identities_internal_test.go`, `compose_attachment_internal_test.go`, `middleware_internal_test.go`, `pool_folders_internal_test.go` (the last one just moves to `mailstore`). Doing these in step 0/1 takes `internal/server` to **~74 white-box of 139 — a minority for the first time**, which is the sentence the review's complaint actually asks for.

---

## 4. What must NOT be split

1. **`routes.go` + the `handle*` files stay together.** `routes.go` has 61 out-edges; every handler family names `s.handleX`. Splitting by route family produces 7 packages that each need the same ~30-field dependency struct — the god struct, copied seven times. The HTTP layer *is* the god package's job; it is the only thing that legitimately holds all 37 fields.
2. **`middleware.go` + `auth.go` + `login.go`.** One state machine: session cookie → CSRF token → failure counter → lockout window → watcher teardown. Finding 9 (no `__Host-` prefix) and finding 30 (limiter key) both live on this seam; splitting it would mean an interface between the cookie and its own CSRF token.
3. **`requestmemo.go` + `messages_revalidate.go` + `undo.go`.** These are *per-request* and *per-account* mutable state hanging off a per-server struct — already the bug in finding 19. The fix is a request-scoped `session`/`viewCache` object, not a package boundary. Extracting them now would move the wrong scoping into a new package and make it permanent.
4. **`cache_messages.go` must not be separated from `syncflight.go` and `matches.go`.** Single-flight + the sync ladder + filter matching are one object's invariant (a second concurrent open must join the same fill).
5. **`server.go` stays the composition root.** 27 options are a real smell, but the fix is *option grouping* (`WithMailDeps`, `WithCalendarDeps`), not moving the constructor into a package that then needs all 37 fields anyway.
6. **Do not split `calendar.go` by size alone.** It is four things (view models / handlers / URL builders / CalDAV orchestration) and exactly **three** of those are separable (steps 2, 3) — the `handleCalendar*` half stays.

A 43-file → 43-package plan is not on the table. Target shape: **4 packages** (`internal/server` as HTTP + composition, `internal/mailstore`, `internal/calendarview`, `internal/mailbox`) — 43 files become 4, not 43.

---

## 5. The stop line

> **Revised at `HEAD = 1f943eb` (see §8).** The stop line is now **after step 0,
> which has landed** (`fe5d63d` for the vocabulary, `1f943eb` for the SQL-claim
> correction). Steps 1 and 2 were both checked against the code and both failed
> their premise: step 1 needs a designed seam, and step 2 converts no test file.
> The text below is the *original* stop line, kept because its accounting is what
> §8 measures — read it as the case that was not made.

**Stop after Step 2 (with Step 0 mandatory before it).** State at the stop line:

- `internal/server`: 43 → **27 non-test files**, 16,220 → **~13.8k lines**.
- 18 test files leave the package; white-box goes **~100/139 → ~84/139**, and with the 8 already-convertible handler tests, a **minority**.
- Exactly **one** `internal/imap` import remains in the handler layer (`realtime_lifecycle.go`, which genuinely wraps the watcher) plus `internal/mailbox` for the vocabulary.
- **The review's complaint is answered**: "HTTP handlers, IMAP adapters, view models and domain logic share one package" is false at that point — adapters are `mailstore`, view models are `calendarview`, and the HTTP layer is the only thing left holding `Server`.

**Why not `mailstore` alone:** it moves 11 files and converts **0** tests to black-box; the "why are 100 tests white-box" half of the finding survives untouched. **Why not through Step 3:** Step 3 is the first non-mechanical move (an `Inviter` interface, an RSVP return-value seam) and its 2 files buy 0.6k lines and 2 test files — worse ratio than stopping.

**What further splitting buys after the stop line**, honestly: handler files still reference 5–9 `Server` fields each, but the *dependency set per route family is already narrow* — `handleComposeSend` (`send.go`) touches `hooks, logger, sendGate, sender, sent`; `messageViewPolicy` touches `actions, logger, messages, opener`. The god struct's cost is the 2^27-option constructor (a finding-21 sub-point, fixable by option grouping in ~1h) and the coupling of unrelated features through one nil-check-per-field convention — **not** file placement. Step 3+ buys line counts and further test relocation; it does not buy testability, because testability is bought by the seams, which steps 0–1 already name.

---

## 6. Concrete pains today (evidence)

- **A handler reaching through unrelated fields.** `send.go:handleComposeSend` reads `s.sender`, `s.sent`, `s.sendGate`, `s.hooks`, `s.logger` and calls 7 methods that pull `s.identities`, `s.maxMessageSize`, `s.composeRequestLimit`, `s.render`, `s.renderCompose` — **10 of 37 fields to send one message**, of which `hooks` and `logger` are the only shared infrastructure. `messageViewPolicy` (`message.go`) reads `actions`, `messages`, `opener`, `logger`; `bulk.go` reads `bulk`, `logger`, `render`, plus `memoFolderTree` → `folders`/`drafts`/`hooks`/`maxMessageSize`/`maxAttachments`. No handler is small enough to test without constructing most of the struct.
- **White-box-only because of the boundary, not because of the logic.** 97–100 files in `package server`; only **10** of them need ≤3 unexported symbols, so ~87 reach into unexported *helpers* — but 46 of those already drive requests through `httptest` and `server.New(...)`. `calendar_views_internal_test.go` (562 lines) tests `agendaPage`/`gridBlock` formatting — pure functions, in-package only because the types are in-package. `calendar_grid_internal_test.go` (617), `calendar_grammar_internal_test.go`, `calendar_cell_count_internal_test.go`, `calendar_narrow_internal_test.go` are the same: **~2,000 test lines white-box for reasons of file placement alone.**
- **A render model carrying a transport enum.** `folders.go:29` puts `imap.SpecialUse` on `FolderNode`, a template-facing type; `folders.go:243-253` switches on six transport constants to produce template classes. Any consumer of the folder tree — including a test that only wants to render a sidebar — must import `internal/imap`.
- **One `s.mu`-shaped invariant on a 37-field struct.** `messages_revalidate.go:40-48` locks `s.revalidateMu` and lazily allocates `s.revalidated`. A test cannot exercise the backoff without a `*Server`; a second `*Server` for the same user (two processes) silently defeats the backoff the comment promises.

## Open questions for the operator

1. `internal/mailbox` as a fourth package (result/error/flag vocabulary) — acceptable, or would you rather handlers keep a tiny `imap` import and skip it?
2. Is **option grouping** (`WithMailDeps`/`WithCalendarDeps`) in scope for the same effort? It is the cheapest part of finding 21 and independent of every step above.
3. Existing seam interfaces (`MessageStore`, `BulkActions`, …) move into `mailstore` (server imports them) — confirm that direction over a separate `internal/mailseam` interface package.
4. Step 1 will move ~11 test files; `gopls rename` on the directory is the recommended vehicle (the audit says so, and hand-moving 47k lines of test churn is where this plan would go wrong).

---

## 7. Corrections after attempting step 1 (measured at `HEAD = 1f943eb`)

Step 1 was attempted as a literal `git mv` of the 11 files on a scratch branch and
abandoned without committing: no Go code changed. The branch is deleted and the tree
is back at `1f943eb`. What follows is what the attempt proved, so the next person
does not re-derive it.

### 7.1 Two of the 11 files are not free of `internal/server`

| file | coupling | lines |
|---|---|---|
| `snippet.go` | `func (s *Server) storeSnippet` reads `s.snippets` (nil check, `SetSnippet`) and `s.logger.WarnContext` | 124–134 (`s.snippets` 125, 130; `s.logger` 131) |
| `matches.go` | four methods on stayed view models: `(p SearchPage) MarkMatches`, `(SearchPage) matchTerms`, `(p MessagePage) MarkMatches`, `(MessagePage) matchTerms` | 136, 143, 155, 161 |

`snippet.go` is 134 lines of which 118 are pure (`snippetFromMessage`, `htmlText`,
`snippetText`, `unquoted`); its one caller is `message.go:510`. `matches.go` is
166 lines of which 121 are pure (`span`, `markMatches`, `matchPrefixFold`,
`runeMatches`, `markText`); the four methods are template helpers, so the file's
out-degree is 2, not 0–1.

### 7.2 The seam vocabulary is declared in the files that stay

After moving the 11 files and changing only the package clause,
`go build -gcflags=-e ./internal/mailstore/` reported **34 undefined identifiers**.

**13 seam interfaces**, the set the moved files assert with `var _`:

`MessageStore`, `MessageActions`, `BulkActions`, `UndoMover`, `SearchStore`,
`FilterStore`, `DraftStore`, `FolderSource`, `AttentionFolderCreator`,
`QuotaSource`, `MessageSource`, `PartSource`, `SentFiler`.

§1 of this plan named eight, of which **seven of the asserted thirteen are
missing** — `UndoMover`, `SearchStore`, `FilterStore`, `AttentionFolderCreator`,
`QuotaSource`, `MessageSource`, `PartSource` — and **two it names are not asserted
by the cluster at all**: `SnippetStore` (consumed by `Server.snippets`,
`server.go`) and `MoveProbe` (probed from `messages.go:424`, wired at
`server.go:59`). `sentConn`'s `SentFiler` was only implied by "`Sender`-adjacent".

All 13 are declared in stayed files: `messages.go` (`MessageStore`), `actions.go`
(`MessageActions`), `bulk.go` (`BulkActions`), `undo.go` (`UndoMover`),
`search.go` (`SearchStore`), `filters.go` (`FilterStore`), `server.go`
(`DraftStore`), `folders.go` (`FolderSource`), `attention.go`
(`AttentionFolderCreator`), `quota.go` (`QuotaSource`), `message.go`
(`MessageSource`), `part.go` (`PartSource`), `send.go` (`SentFiler`).

**21 DTOs and helpers**, also declared in stayed files:
`MessageQuery`, `CachedPage`, `MailMessage` (`messages.go`); `BulkQuery`
(`bulk.go`); `UndoMove` (`undo.go`); `SearchQuery`, `SearchResults`,
`SearchSource` + its two constants (`search.go`); `MessageOpenQuery`,
`OpenedMessage` (`message.go`); `PartQuery`, `PartData` (`part.go`);
`FolderNode` (`folders.go`); `FilterSnapshot` (`filters.go`);
`ErrFolderNotSynced` (`messages.go:20`); `RequestID` (`middleware.go:61`);
`defaultFolder` (`folders.go:95`); `errBodySearchNeedsAFolder`
(`search.go:46`).

**One second-order dependency** the compiler could not reach, because
type-checking stopped at the undefined `BulkQuery`: `BulkQuery.Filter` is a
`listFilter` (`messages.go:140`), whose **unexported** methods `active`,
`storeFilter` and `setValues` (`messages.go:150, 158, 176`) are called from
`bulk.go` and `messages.go`. Moving `BulkQuery` forces exporting that helper
family and updating its handler call sites.

### 7.3 Conclusion — step 1 is a seam extraction, not a move

It is not 11 files and ~2.0k lines. It is ~20 files: 13 interfaces, 21 DTOs and
helpers, one helper family exported, and two files split (`snippet.go`,
`matches.go`). `internal/server` would keep `type X = mailstore.X` aliases so
handler types did not churn — which is the tell: the alias layer exists because
the adapter package would be given ownership of the handler layer's DTOs, not
because a coherent unit moved. Per §5 of this plan, step 1 on its own also
converts **0** white-box tests and buys no testability.

If the split is pursued, step 1 must be redone as a **designed seam**: `mailstore`
declares its own query/result vocabulary, and the handlers depend on the interface
it defines, rather than relocating declarations and aliasing them back.

### 7.4 One definition for "imports `internal/imap`"

The step-1 attempt recorded two different numbers for the same fact (§7 said
13, commit `fe5d63d` said `17 -> 9`). They differ only in what was counted, and
the difference is not "wider vs narrower" in the direction §7 first claimed.

**The definition this plan uses**, and the one the `17 -> 9` in `fe5d63d` was
measured under: a file "imports `internal/imap`" iff its **import block names
the path** `git.assilvestrar.club/lourenco/webmail/internal/imap`.

```sh
for f in $(ls internal/server/*.go | grep -v _test.go); do
  grep -qE '^\s*"git\.assilvestrar\.club/lourenco/webmail/internal/imap"' "$f" && echo "$f"
done | wc -l
```

Under it: **9 non-test files at `HEAD = 1f943eb`** (17 at `c866ca7`, i.e. before
step 0 — exactly `fe5d63d`'s `17 -> 9`), **26 including tests** (9 non-test + 17
test files at this HEAD).

The larger number counts a **mention of the string `internal/imap` anywhere in
the file**, comments included: that gives **13 non-test / 30 including tests** at
the same HEAD (18 non-test at `c866ca7`). The four extra non-test files are
`actions.go:16`, `attention.go:79`, `bulk.go:65`, `undo.go:50` — each names the
package only in a doc comment describing how its seam is implemented, and each
of them already consumes the app vocabulary with no `imap` import at all. A
comment is not a dependency: **9 is the number, 13 is one grep too loose.**

Note that the literal form `grep -l '"internal/imap"'` matches **nothing** at
either HEAD, because the quoted import path is the full module path; a bare
`internal/imap` substring is what the 13/30 count above used.

Consequence for §3 step 1: of the 9 importing files, the 7 in the candidate
cluster (`cache_messages`, `cache_search`, `pool_drafts`, `pool_folders`,
`pool_message`, `pool_part`, `pool_sent`) move, leaving **9 → 2** — `message.go`
and `realtime_lifecycle.go`. Under the mention definition the same move reads
13 → 6, which is why the two counts must not be mixed.

---

## 8. Premise check: steps 1 and 2, measured (`HEAD = 1f943eb`)

Step 1 was attempted and abandoned (§7). Step 2 was checked before any file was
moved, and it also does not do what §3 claims. **Three estimates in this plan
were wrong in the same direction — each counted a file or a seam as movable
without checking what its neighbours hold.**

### 8.1 The three falsified estimates

| claim | plan said | measured | why it was wrong |
|---|---|---|---|
| how many `imap.*` seams exist | **4** (the review) / 11 (§2's sweep) | **11** in §2, and **7 more** found only by the compiler in §7.2 | §2 swept handler-facing signatures; the compiler also found result/DTO types and the `listFilter` family |
| what step 1 costs | **11 files moved, mechanical** | **34 undefined identifiers** after a package-clause rename | the seam interfaces and 21 DTOs are *declared in the files that stay*; the move needs an alias layer, which converts 0 tests |
| what step 2 converts | **5 test files → black-box, +5** | **0 of 5** | the files are server integration tests that happen to touch view types, not unit tests of them |

### 8.2 Step 2, measured — 0 of 5 test files convert

The view models themselves pass the receiver check: `calendar.go:94-509` and
`:731-800` contain **no `*Server` method**, and the only stayed type they reach
is `agendaPage.OrganizerOptions []identityOption` (plus the `calendarView`
constants, `calendarHref` and `timeLabel`). So the *move* is mechanically
possible in the narrow sense §3 claims.

The tests are the problem. Counted per file, `Test*` funcs that call a server
test helper (`calendarRequest`, `calendarViewServer`, `calendarTestServer`,
`renderTemplate`, `mustObject`, `newFakeCalendar`) — i.e. funcs that render a
page and therefore cannot exist in another package:

| test file | lines | `Test*` funcs | need server helpers |
|---|---|---|---|
| `calendar_views_internal_test.go` | 562 | 17 | **8** |
| `calendar_grid_internal_test.go` | 617 | 16 | **10** |
| `calendar_grammar_internal_test.go` | 66 | 2 | **2** |
| `calendar_cell_count_internal_test.go` | 111 | 3 | **1** |
| `calendar_narrow_internal_test.go` | 103 | 3 | **2** |
| **total** | **1,459** | **41** | **23** |

No file converts as a file. The pure subset that survives (18 of 41 funcs) could
only become `package calendarview_test` by exporting the helpers it calls —
`materializeDays`, `viewWindow`, `shiftAnchor`, `weekStart`, `windowLabel`,
`assignLanes`, `gridMarks`. Exporting an internal so a test can reach it is not
the improvement being sought: it widens the API and makes the coupling permanent,
and the next split would cite those exports as evidence the types are "used".
As white-box `package calendarview` tests they need no export — and then the
step's entire payoff (+5 black-box) is **0**.

### 8.3 The revised stop line

**The work that buys testability ends at step 0, which has landed.** What that
buys, concretely: the handler layer no longer names `internal/imap` types
(9 non-test importers, §7.4), `FolderNode` no longer drags the mail stack into
a render model, and the result/error/flag vocabulary is one package. What it
does not buy is file count: `internal/server` is still 43 non-test files.

The remaining white-box tests are white-box because they exercise **handler
behaviour through server helpers** — an `httptest` request against
`server.New(...)` that then reads a rendered body. A package move cannot change
that; only a seam at the point of consumption can. Moving `agendaPage` into
`internal/calendarview` would leave those 23 render funcs in `internal/server`
anyway, still white-box, still reaching for the same helpers.

### 8.4 The cheaper lever, named (not done here)

§3 already lists **10 white-box test files that need no extraction at all**:
they assert HTTP behaviour and reference ≤3 unexported symbols
(`message_frame_internal_test.go`, `message_origin_internal_test.go`,
`handler_internal_test.go`, `attachment_internal_test.go`,
`part_internal_test.go`, `realtime_drop_internal_test.go`,
`compose_identities_internal_test.go`, `compose_attachment_internal_test.go`,
`middleware_internal_test.go`, `pool_folders_internal_test.go`). Flipping them
to `package server_test` takes the in-package count from ~100 of 139 to **~74 —
a minority for the first time** — with **no package move and no source change**.
That is the honest next step for finding 21, and it is deliberately not part of
this run.

> **Disproven.** Measured with a per-file copy-in probe at `HEAD = 500a0e5`:
> **0 of the 10 convert**, and the "~10 already-convertible" estimate was wrong
> by an order of magnitude. The measurement, the blockers, and why a shared
> helper package cannot fix them are §8.5.

### 8.5 Why §8.4's candidates cannot be unblocked by a helper package

Measured at `HEAD = 500a0e5`, after #48 flipped `swap_census_internal_test.go`.
Test packages then: **102 white-box, 43 black-box, 1,124 `^func Test`**
(`grep -l '^package server$' internal/server/*_test.go | wc -l`, `grep -l
'^package server_test$' … `, `grep -h '^func Test' … | wc -l`).

**1. The cycle is structural, not incidental.** A package's own tests cannot
import a package that imports it: `go test` on a module where `p/p_test.go` is
`package p` and imports `cyc/p/h`, which imports `cyc/p`, fails with `imports
cyc/p from p_test.go: import cycle not allowed in test`. So **no** helper
package — `internal/server/servertest`, `internal/server/internal/testenv`, or
any future spelling — can serve both test packages at once. That single fact
kills the whole family of options before any of the trade-offs below matter.

**2. The helpers are not merely shared, they reach unexported state.**
`message_remote_internal_test.go:42` (`s.parts = parts`), `:47`
(`authUserKey{}`), `:92` (`s.handleMailMessage`); `messageViewServer`/
`messageTestServer` (`messages_internal_test.go:177`) build with `New(...)`.
`renderMessage` and `remoteServer` cannot move to any other package without
exporting a parts setter and the auth context key — a production change, and
the seam §8.3 already refused to buy.

**3. The fakes cannot be the movable half.** Their method signatures name
server types — `MessageQuery` (`messages.go:40`), `CachedPage`
(`messages.go:379`), `MessageOpenQuery` (`message.go:25`), `PartQuery`/
`PartData` (`part.go:40`, `:50`) — so the package holding them imports
`internal/server`, and point 1 applies to every white-box consumer.
`fakeMessageStore` alone has 24 white-box consumers.

**4. The copy-in probe: 0 of the 10 §8.4 candidates convert.** Method — copy one
candidate into the package directory as `package server_test`, `go vet`
`./internal/server/`, read that file's error, delete, repeat. One file at a time
deliberately: a real flip hides the per-file error behind the white-box
package's own breakage, which is how §8.4's "needs no extraction" (and #48's
"~10 convertible") was produced. First blocker per candidate:

| candidate | blocker |
|---|---|
| `message_frame_internal_test.go` | `htmlOnlySource` |
| `message_origin_internal_test.go` | `requestOrigin` (and `Server`) |
| `handler_internal_test.go` | `New` |
| `attachment_internal_test.go` | `fakePartSource` |
| `part_internal_test.go` | `fakePartSource` |
| `realtime_drop_internal_test.go` | `fakeMessageStore` |
| `compose_identities_internal_test.go` | `fakeIdentityStore` |
| `compose_attachment_internal_test.go` | `fakeSender` |
| `middleware_internal_test.go` | `responseWriter` (unexported type) |
| `pool_folders_internal_test.go` | `newFakeSessionStore` |

`swap_census_test.go` is black-box today because it reads `templates/` and
`static/` from disk and imports nothing from `internal/server` — unrelated to
this list. **The ten-file estimate has no path left that does not involve a
production change: none.**

**5. Exporting a seam to fix this was considered and rejected.** Adding
production API so tests can change package inverts the dependency: the seam
outlives the reason for it, and the next attempt cites it as evidence the seam
is needed. The gain is at most ten of 103 white-box files; the cost is
permanent.

**6. What would actually move the number — stated, not recommended.** Either a
production test seam (§8.3's refused export, one level up) or accepting a
duplicate of the fakes in both test packages (several hundred lines, drifting).
Both are worse than the status quo for a ten-file gain. If the white-box count
matters later, the honest lever is **fewer, better tests**, not relocation.

### 8.6 What the current shape still costs

Honestly: **file size, and the constructor.** `internal/server` is 43 non-test
files; `calendar.go` alone is 2,534 lines of four unrelated concerns. The
dependency *set* per route family is already narrow (§5). So what is left is
that twenty handlers cannot be found without scrolling, the `Server` struct still
has 37 fields and 27 `With*` options (option grouping is the cheapest fix, and
it is independent of every step in §3), and per-request/per-account state still
hangs off a per-server struct (finding 19 — a request-scoped object, not a
package boundary, is its fix). **Nothing measurable beyond file size and the
constructor** is blocked by `internal/server` being one package once the IMAP
vocabulary is out of its handler layer.
