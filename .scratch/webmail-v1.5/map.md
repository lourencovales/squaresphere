# Map: v1.5 — triage & attention

**Status:** resolved — closed with the version. Every decision below stands as
taken, tickets 01–10 are merged and reviewed, ticket 11 records the close, and
the `v1.5-1` tasks are shipped in `docs/blueprint.json`. Tagging is the
maintainer's call.
**Source:** [`docs/research/06-external-mail-client-ui-patterns.md`](../../docs/research/06-external-mail-client-ui-patterns.md)
**Started:** 2026-10-28 · **Last updated:** 2026-10-28 (closed)
**Record:** the design tree and D1–D31 below are the settled record, not a plan;
where the code departed from a decision it is recorded as a correction in
[`docs/adr/0017-v1.5-interaction-model.md`](../../docs/adr/0017-v1.5-interaction-model.md#corrections-from-implementation), never by rewriting the decision here.

## Why this effort exists

The external-patterns scan found that this webmail's visual language is already
coherent; its weaknesses are interaction: the list does not help triage, search
is a permanently open form, threads do not exist, and "later" has no state.
v1.5 turns the scan into a small number of shippable list-interaction decisions
rather than a wish list.

## Decisions so far

### D1 — Version-scoped release (Round 1)

v1.5 is a version-scoped release at `.scratch/webmail-v1.5/`, with a phase in
`docs/blueprint.json`. Done means tickets shipped, release notes written, and
blueprint statuses updated; tagging stays the maintainer's call.

### D2 — Keyboard-first daily desktop (Round 1)

When trade-offs conflict, the keyboard-heavy daily desktop user wins. The
success test: **a 20-message batch can be selected, flagged, moved, and deleted
from the list without opening a message and without touching the pointer.**
Mobile must not regress but is not the driver.

### D3 — Threading is a separate follow-up (Round 1)

Do not thread the list in v1.5 and do not half-thread it. `Message-ID`,
`In-Reply-To`, and `References` are already cached, so a thread spec is cheap to
write after the triage work ships. Threading gets its own effort with
schema/index work, aggregation rules, and pagination tests.

### D4 — Additive-only (Round 1)

No changed semantics in v1.5. Delete stays expunge-with-confirm. Undo was part
of the original recommendation, but D16 later removes it; the compatibility
half of this decision stands. Trash semantics and undoable delete remain a
separate v2 proposal. New nullable columns/indexes and additive routes are
allowed.

### D5 — v1.5 ships all four clusters (Round 2)

Triage core, Move + undo, Attention states, and Search rework are all in v1.5.
The release is large (roughly 18 tickets); a cut line and dependency order are
still open (Q7).

### D6 — ADR-0017 now (Round 2)

The interaction model gets its own ADR alongside ADR-0016, recording
keyboard-first priority, ephemeral selection, quick-filter scope, the
per-message list unit, and additive-only posture. Draft it once the scope
details settle; it is not a substitute for the blueprint phase.

### D7 — Core + Move is the spine (Round 3)

Cluster order: Core → Move → Attention → Search. Attention depends on Move;
Search is independent. If the release runs long after Move, Core + Move ship and
Attention and Search move wholesale to the next release. No half-shipped
attention state.

### D8 — Attention is two reserved folders (Round 3)

`Reply Later` and `Set Aside` are top-level folders created with IMAP CREATE on
first use, moved into with MOVE. Visible to every other client; no schema
change. Layout and lifecycle are still open (Q13).

### D9 — Quick filter is server-side and folder-wide (Round 3)

Debounced htmx GET against the current folder, page reset to 1, state chips
combine, scope in the URL. Works beyond the loaded page and agrees with
pagination and the envelope cache.

### D10 — Move requires MOVE (Round 3)

Use UID MOVE only. If the server does not advertise RFC 6851, move is
unavailable; there is no COPY+DELETE fallback. The degradation path is D11.

### D11 — No MOVE means no Move and no Attention (Round 4)

When MOVE is not advertised, bulk move and Reply Later/Set Aside disappear
together; the controls are hidden and the page explains why. One atomic path,
accepting that old Dovecot loses attention as well as move.

### D12 — Global search is cache-first; body stays per-folder (Round 4)

The global entry searches every mailbox for subject/from/to/date/flags from the
envelope cache. A body term requires a folder and says so; there is no IMAP
fan-out across folders.

### D13 — Attention folders auto-create on first use (Round 4)

CREATE the top-level folder idempotently the first time the action is used;
reuse an existing same-named folder; if CREATE fails, show an error and leave
the message in place. No setup step.

### D14 — Selection is checkbox + `x`, preserved by UID (Round 4)

Selection is keyed by folder + UID. A realtime OOB re-render restores checks for
UIDs still present and drops vanished ones; the live region announces the
count. Esc clears.

### D15 — Auto density and an unread divider (Round 5)

Default is today's viewport behaviour: compact table on wide screens,
comfortable two-line cards under 48rem, with a server-side preference to
override. "Earlier" sits after the last unread row on page 1, date order
unchanged; hidden when there is no unread or on later pages.

### D16 — No undo (Round 5)

Flag and move have no undo affordance. This supersedes the undo clause in D4;
the release is Core + Move, not "Move + undo". Batch safety is now Q19.

### D17 — Attention has sidebar entries and a focus page (Round 5)

Reply Later and Set Aside appear in the folder tree with counts. A `Focus &
Reply` page lists Reply Later messages as cards with a reply form each; Set
Aside is a normal list. The focus page's exact shape is Q20.

### D18 — Search is a dedicated page (Round 5)

`/` or Ctrl+K opens a search page: one input, removable chips for
from/to/subject/body/date/flags, `All folders` default with a `This folder`
toggle. The mail header keeps only the quick filter.

### D19 — Batch safety: delete confirms, move reports (Round 6)

Batch delete names the count and folder in the existing confirm view. Batch move
applies immediately and reports `Moved N to X`; flags are immediate. Delete gets
the friction because it is irreversible; a wrong move is recoverable by moving
back.

### D20 — No focus page (Round 6)

Reply Later and Set Aside are plain folders: selecting one shows the normal list,
and opening a message uses the normal message view. This supersedes the focus
page in D17; the attention cluster is now two auto-created folders plus move.

### D21 — Action bar placement (Round 6)

Sticky under the list header on desktop; fixed at the viewport bottom on mobile
above the safe area. The count and actions stay visible while scrolling.

### D22 — Keyboard additions (Round 6)

Add `/` (focus quick filter), `x` (toggle selection), `;` (focus action bar), and
Esc (clear selection or close dialog). No `g` sequences. `?` opens a dialog with
the grouped map.

### D23 — Minimal status footer (Round 7)

A slim footer with online/offline only, driven by existing connectivity state.
Last-sync time and pending sends are deferred to v1.6.

### D24 — Sender context is a filtered-search link (Round 7)

The message header gets `From this sender`, opening the search page pre-filtered
by that address, plus `Add to contacts` when the address is not in CardDAV. No
dedicated sender page.

### D25 — Batch move uses a native folder select (Round 7)

An indented `<select>` of folders in the action bar. No new JavaScript, keyboard
accessible, works on mobile; long trees scroll rather than search.

### D26 — Quick-filter chips are Unread, Flagged, Attachments (Round 7)

Chips AND with the text query. The header shows the folder total and `N matches`
while filtering. A Today chip is out of scope.

### D27 — Density lives in Settings (Round 8)

One server-side `list_density` preference (`auto` / `compact` / `comfortable`)
next to page size and body preference. No header toggle.

### D28 — `l` and `a` move to the attention folders (Round 8)

`l` moves the selected message to Reply Later; `a` moves it to Set Aside. They
appear in the `?` dialog and the help page. No other new sequences.

### D29 — Build the artifacts (Round 8)

Write the spec, ADR-0017, one issue per ticket, and the `v1.5-1` blueprint phase;
regenerate `docs/BLUEPRINT.md`.

### D30 — `/` is the quick filter; Ctrl+K is global search (Round 9)

This resolves the D18/D22 clash in favour of the later D22 decision: `/` focuses
the list quick filter, `Ctrl+K` opens the dedicated search page. `Ctrl+Shift+K`
is not bound.

### D31 — htmx 4, minimal JS

Every interaction is a server-rendered fragment, a native control, or an htmx
attribute. New client JavaScript only where HTML/htmx cannot express the state:
additions to `static/keyboard.js` and `static/ui.js`, plus one small
`static/selection.js` for the count, `x`, and OOB preservation. If a ticket
cannot be done this way, it returns to the plan.

## Artifacts

| Artifact | Path |
| --- | --- |
| Spec | [`spec.md`](../webmail-v1.5/spec.md) |
| Direction | [`docs/adr/0017-v1.5-interaction-model.md`](../../docs/adr/0017-v1.5-interaction-model.md) |
| Plan of record | `docs/blueprint.json` phase `v1.5-1` |
| Tickets | [`issues/`](issues/) |
| Evidence | [`docs/research/06-external-mail-client-ui-patterns.md`](../../docs/research/06-external-mail-client-ui-patterns.md) |

## Settled facts (no need to ask)

| Fact | Evidence |
| --- | --- |
| One IMAP account per session; identities are send-as only | `internal/session`, `internal/store` |
| The list is per-message; a message replaces the list in `#mail-pane` | `templates/partials/mail.html` |
| `Message-ID`, `In-Reply-To`, `References` are fetched and stored in `envelope_cache.envelope` JSON | `internal/imap/envelope.go`, `listHeaderFields` |
| Unknown IMAP keywords are dropped from the flag bitmask | `flagsBitmask`, same file |
| Delete is `UID EXPUNGE`; no move-to-Trash path and no `Move` client | `internal/imap/delete.go`, `internal/imap` |
| Flag is a single-message `UID STORE` | `internal/imap/flag.go` |
| `\Trash` special-use is already discovered | `internal/imap/folders.go` |
| No bulk endpoints, selection state, or Move/Archive | `internal/server/actions.go` |
| New UI must fit the existing tokens and one-accent rule | `DESIGN.md`, ADR-0016 |
| The v1.0 compatibility policy is frozen; new work is post-v1.4 | `docs/compatibility.md` |

## Design tree

```text
Root: how does v1.5 make the list a triage surface without
      losing the IMAP / server-rendered identity?
├─ 1. Effort framing ........................ D1 settled
├─ 2. Product priority ....................... D2 settled
│   └─ success test: 20-message batch, no opens, no pointer
├─ 3. Unit of the list ....................... D3 settled (per-message)
│   └─ threading follow-up: cache-side grouping, later
├─ 4. Compatibility envelope ................. D4 settled (additive)
├─ 5. v1.5 scope ............................. D5 settled (all four)
│   ├─ triage core
│   ├─ move
│   ├─ attention states
│   └─ search rework
├─ 6. Decision record ........................ D6 settled (ADR-0017)
├─ 7. Triage core detail ..................... D15/D19/D21/D22/D23/D24/D26
│   ├─ list header: folder, count, quick filter, chips ... D26
│   ├─ quick filter: D9 server-side folder
│   ├─ density + "Earlier" divider ........... D15
│   ├─ selection model + realtime survival .... D14
│   ├─ batch flag/delete/move ................. D19
│   ├─ action bar placement ................... D21
│   ├─ keyboard map dialog + `/` .............. D22
│   ├─ status footer .......................... D23
│   └─ sender context ......................... D24
├─ 8. Move detail ............................ D10/D11/D16/D19/D25
│   ├─ MOVE only; no fallback; no undo
│   └─ native folder select
├─ 9. Attention detail ....................... D8/D13/D20
│   ├─ folders, top-level, auto-created
│   └─ plain list, no focus page
├─ 10. Search detail ......................... D12/D18/D26
│   ├─ dedicated page + chips
│   └─ remembered scope
└─ 11. Process and quality ................... later
    ├─ tests (fake tier + browser smoke)
    ├─ a11y announcements for selection/action bar
    ├─ DESIGN.md / release notes / compatibility
    └─ blueprint phase + statuses
```

## Frontier — none

All design decisions are settled, the artifacts are written, and the clusters
shipped in order: Core (01–05), Move (06–07), Attention (08), Search (09–10),
Close (11). Nothing here is open work; the follow-ups that survived the release
are listed in ADR-0017 and in [`docs/release-notes-v1.5.md`](../../docs/release-notes-v1.5.md).

## Implementation constraint — htmx 4, minimal JS

Every interaction in this release must be a server-rendered htmx fragment first.
New client JavaScript is allowed only where HTML and htmx cannot express the
state; the expected additions are:

- `static/keyboard.js`: the new keys, the help dialog, and `l`/`a`.
- `static/ui.js` (or a tiny `static/selection.js`): the selection count, `x`,
  preserving selection across an OOB swap, and the online/offline footer.

No framework, no client router, no client-side store. Chips, density, move
destination, and the search page are plain links/forms/selects. If a ticket
cannot be done this way, it comes back to the plan rather than growing a script.

## Non-goals for v1.5 (explicit)

Threading; Trash/undoable delete; compose chips/reminder; attachment library;
security/session screens; calendar Today pane/free-busy; multi-account;
Screener-style gating; new visual tokens or theme work.

## Fog after v1.5

- Implementation corrections to ADR-0017, if any; record them beside the
  original decision.
- Threading spec: cache-side grouping, unread aggregation, pagination, and the
  message view's thread strip.
- Trash semantics / undoable delete as a v2 proposal.
- Fake-tier MOVE and CREATE coverage details; browser-smoke coverage for the new
  surfaces.
- Partial-failure handling for batch move (the IMAP command is atomic; cache
  cleanup is the only non-atomic part).
