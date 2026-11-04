# webmail v1.5 — triage & attention

**Status:** resolved — tickets 01–10 merged and reviewed, the close ticket
(11) is resolved, and the version is closed; tagging is the maintainer's call
(sign-off: [`issues/11-close.md`](issues/11-close.md))
**Outcome:** every cluster shipped — Core (01–05), Move (06–07), Attention (08),
Search (09–10). No cluster was cut, so there is no half-shipped lane; the
implementation corrections are recorded in
[`docs/adr/0017-v1.5-interaction-model.md`](../../docs/adr/0017-v1.5-interaction-model.md#corrections-from-implementation)
and the accepted limitations in
[`docs/release-notes-v1.5.md`](../../docs/release-notes-v1.5.md)
**Plan of record:** `docs/blueprint.json` phase `v1.5-1`;
`docs/BLUEPRINT.md` is generated from it
**Direction:** [`docs/adr/0017-v1.5-interaction-model.md`](../../docs/adr/0017-v1.5-interaction-model.md)
**Evidence:** [`docs/research/06-external-mail-client-ui-patterns.md`](../../docs/research/06-external-mail-client-ui-patterns.md)
**Design language:** `DESIGN.md` and ADR-0016 are unchanged; this release adds no
tokens, no second accent, and no shadows
**Tickets:** [`issues/01-list-header-and-quick-filter.md`](issues/01-list-header-and-quick-filter.md),
[`02-density-and-earlier-divider.md`](issues/02-density-and-earlier-divider.md),
[`03-selection-and-action-bar.md`](issues/03-selection-and-action-bar.md),
[`04-keyboard-and-help.md`](issues/04-keyboard-and-help.md),
[`05-status-footer.md`](issues/05-status-footer.md),
[`06-imap-move.md`](issues/06-imap-move.md),
[`07-batch-move.md`](issues/07-batch-move.md),
[`08-attention-folders.md`](issues/08-attention-folders.md),
[`09-search-page.md`](issues/09-search-page.md),
[`10-sender-context.md`](issues/10-sender-context.md),
[`11-close.md`](issues/11-close.md)

## Why

The v1.4 UI is visually coherent and structurally honest, but it is a reader,
not a triage tool. A folder shows rows with no count and no local filter; every
batch action needs open → act → confirm; search is a seven-field form that is
always in the way; "I will deal with this later" has no state; and the message
header cannot answer "what else has this person sent me?" without leaving the
message.

The external survey found the same four gaps in different clients and showed
which fixes are interaction patterns rather than server-owned data models. v1.5
adopts the transferable ones — list header, quick filter, selection, MOVE,
reserved folders, a dedicated search page — and deliberately leaves threading,
Trash semantics, and undo out.

## Decisions (grill, 2026-10-28)

| # | Decision |
| --- | --- |
| D1 | v1.5 is a version-scoped release at `.scratch/webmail-v1.5/` with a `v1.5-1` blueprint phase. Done means tickets shipped, release notes written, blueprint statuses updated; tagging is the maintainer's call. |
| D2 | Keyboard-first daily desktop wins trade-offs. Success test: a 20-message batch can be selected, flagged, moved, and deleted from the list without opening a message and without the pointer. Mobile must not regress. |
| D3 | Conversation threading is a separate follow-up. `Message-ID`/`In-Reply-To`/`References` are already cached, so the spec can be written later; v1.5 does not half-thread the list. |
| D4 | Additive-only. Delete stays expunge-with-confirm; no changed semantics; new nullable columns/indexes and additive routes allowed. |
| D5 | v1.5 ships four clusters: triage core, Move, Attention, Search. |
| D6 | Write ADR-0017 now, recording the interaction model and the rejected alternatives. |
| D7 | Cluster order is Core → Move → Attention → Search. Core + Move must ship; Attention and Search move wholesale to the next release if time runs out. |
| D8 | Reply Later and Set Aside are two top-level folders, not keywords. |
| D9 | Quick filter is a server-side, whole-folder query; page resets to 1; chips combine; scope is in the URL. |
| D10 | Move uses `UID MOVE` only; no COPY+DELETE fallback. |
| D11 | Without MOVE, bulk move and the attention actions disappear together. Existing attention folders remain ordinary folders. |
| D12 | Global search is cache-first across all mailboxes for subject/from/to/date/flags; a body term requires a folder and says so. No IMAP fan-out. |
| D13 | Attention folders auto-create on first use, idempotently; reuse a same-named folder; a failed CREATE shows an error and leaves the message in place. |
| D14 | Selection is a checkbox plus `x`, keyed by folder + UID. A realtime OOB swap preserves checks for present UIDs and drops vanished ones; the live region announces the count; Esc clears. |
| D15 | Density defaults to today's viewport behaviour (compact wide, comfortable under `48rem`) with a server-side preference. "Earlier" sits after the last unread on page 1, date order unchanged; hidden when there is no unread or on later pages. |
| D16 | No undo. Flag and move have no undo affordance; this supersedes the undo clause in D4. |
| D17 | Attention has sidebar entries; a focus page was the first choice but D20 removes it. |
| D18 | Search is a dedicated page with removable chips, `All folders` by default, and a `This folder` toggle. The mail header keeps only the quick filter. |
| D19 | Batch delete confirms and names the count/folder; batch move applies immediately and reports `Moved N to X`; flags are immediate. |
| D20 | No focus page. Reply Later and Set Aside are plain folders using the normal list and message view. |
| D21 | Action bar is sticky under the list header on desktop and fixed at the viewport bottom on mobile. |
| D22 | Keyboard adds `/` (quick filter), `x` (toggle selection), `;` (focus action bar), Esc (clear/close); no `g` sequences; `?` opens a grouped dialog. |
| D23 | Minimal status footer: online/offline only. Last sync and pending sends are v1.6. |
| D24 | Sender context is a `From this sender` link to the search page plus `Add to contacts` when CardDAV lacks the address. No dedicated sender page. |
| D25 | Batch move destination is a native, indented `<select>` of folders. |
| D26 | Quick-filter chips are Unread, Flagged, Attachments; they AND with the text query; the header shows the folder total and `N matches` while filtering. |
| D27 | Density preference lives in Settings next to page size and body preference; no header toggle. |
| D28 | `l` moves to Reply Later; `a` moves to Set Aside. They appear in the `?` dialog and the help page. |
| D29 | Build the spec, ADR-0017, tickets, and blueprint phase. |
| D30 | `/` focuses the quick filter; `Ctrl+K` opens global search. `Ctrl+Shift+K` is not bound. |
| D31 | htmx 4 and the existing server-rendered model constrain implementation. New JS only where HTML/htmx cannot express the state: `keyboard.js` additions and one small selection/status script. |

## What v1.5 does

| Ticket | Cluster | Content |
| --- | --- | --- |
| `01` | Core | List header: folder name, total count, quick filter text + Unread/Flagged/Attachments chips, `N matches`, URL state, debounced folder-wide query |
| `02` | Core | `list_density` preference (`auto`/`compact`/`comfortable`); "Earlier" divider after the last unread on page 1 |
| `03` | Core | Checkbox + `x` selection, action bar (top desktop / bottom mobile), batch flag and batch delete with confirm, live-region count, realtime preservation |
| `04` | Core | `/`, `x`, `;`, Esc; `?` native dialog with grouped map; help page updated |
| `05` | Core | Minimal online/offline footer |
| `06` | Move | IMAP `MOVE` client, capability detection, fake-tier support, `ErrMoveUnsupported` |
| `07` | Move | Batch move UI with native folder select, immediate apply, result status, partial-failure reporting, hidden without MOVE |
| `08` | Attention | `Reply Later`/`Set Aside` folders, auto-create via IMAP CREATE, sidebar entries, `l`/`a`, hidden without MOVE |
| `09` | Search | Dedicated search page, cache-first across all mailboxes, chips, body-per-folder rule, remembered scope, `/`/Ctrl+K entry, header form removed |
| `10` | Search | `From this sender` + `Add to contacts` in the message header |
| `11` | Close | ADR/DESIGN/CHANGELOG/release notes/blueprint statuses; regenerate `BLUEPRINT.md`; final gate |

## Cut line

1. **Core (01–05)** — the base; must ship.
2. **Move (06–07)** — must ship with Core.
3. **Attention (08)** — ships if Move is green and the CREATE/MOVE path is tested.
4. **Search (09–10)** — last; if the release runs long, moves wholesale to v1.6.

No half-shipped cluster. A cluster that cannot meet its acceptance criteria moves
as a whole.

## Interaction summary

### List header and quick filter

The folder name replaces the generic `Webmail` title. Beside it: the total
message count (`N messages`, from the mailbox index) and, while filtering,
`N matches`. The quick filter is one text input and three chip toggle buttons
(Unread, Flagged, Attachments) that AND with the text. It submits a debounced
htmx GET against the current folder, resets the page to 1, and writes `q` and the
chips to the URL so the state is linkable and survives a reload.

The advanced search form leaves the header when ticket `09` lands; until then the
header keeps both, with the quick filter visually primary.

### Selection and action bar

Each row gains a leading checkbox. `x` toggles the focused row; Shift-click and
Shift-`x` extend a range only if it costs no extra state; otherwise selection is
per-row. The action bar appears when the count is above zero: `Flag`, `Unflag`,
`Move to…` (a native select, once ticket `07` lands), `Delete`, `Clear`. It is
sticky under the list header on desktop and fixed above the safe area on mobile.
Batch flag and batch delete act on all selected UIDs; delete renders one confirm
naming the count and folder. Batch move applies immediately and reports
`Moved N to X`. The live region announces the selection count and every result.

Selection survives a realtime OOB swap by UID; a row that vanished from the
mailbox leaves the set silently. A swap that replaces the list must not steal
focus or clear a selection the user is still building.

### Move and attention

Move is `UID MOVE` only. The pool exposes whether the connection advertises
RFC 6851; when it does not, the move control and the attention actions are not
rendered. Reply Later and Set Aside are top-level folders created with IMAP
CREATE the first time they are used. They appear in the folder tree like any
other folder, with the normal unread badge, and selecting one shows the ordinary
list. `l` and `a` move the current selection, or the open message when nothing is
selected. There is no focus page.

### Search

`Ctrl+K` opens a dedicated search page. The default scope is all folders; a
`This folder` toggle narrows it. Header fields (from, to, subject), dates, and
flags are answered from the envelope cache across mailboxes. A body term is
allowed only with `This folder`; the page says so rather than silently ignoring
it. Criteria appear as removable chips; the last scope is remembered across visits
with a small server-set cookie. Results keep the folder name visible and link back to the message in
its folder.

### Keyboard

Existing: `j k o/Enter r f d s ?`. Added: `/` quick filter, `x` toggle
selection, `;` focus action bar, `Esc` clear selection or close dialog, `l` Reply
Later, `a` Set Aside, `Ctrl+K` search. `?` opens a native `<dialog>` grouped into
Navigation, Reading, Actions, and Bulk; the same table is on `/help`.

## Not in v1.5

| Item | Position |
| --- | --- |
| Conversation threading | Separate effort (D3); cache has the headers |
| Trash semantics / undoable delete | Separate v2 proposal; delete stays expunge + confirm |
| Undo of flag/move | Rejected (D16); confirmations and result messages carry the safety |
| IMAP keywords | Rejected for attention; unknown keywords are dropped by the cache |
| Focus & Reply page | Rejected (D20) |
| Client-side quick filter | Rejected (D9); server-side keeps pagination honest |
| Command palette | Rejected; needs client state and a new model |
| `g` navigation sequences | Rejected (D22) |
| Compose chips, attachment reminder, Send Later | Deferred |
| Attachment library | Deferred |
| Sessions/password/app-password screens | Deferred |
| Calendar Today pane/free-busy | Deferred |
| Multi-account, unified inbox | Out of scope |
| New tokens, second accent, shadows, theme switcher | Out of scope; DESIGN.md unchanged |

## Constraints

- **htmx 4 first.** Every new interaction is a server-rendered fragment, a
  native control, or an htmx attribute. New JavaScript is limited to the
  keyboard additions and a small selection/status helper; no framework, no
  client router, no client-side store.
- **Additive only.** No route changes an existing meaning; no delete semantics
  move; no compatibility promise is broken.
- **Accessibility is part of the component.** New bars and dialogs need names,
  keyboard operation, focus handling, and announcements through the persistent
  regions in `base.html`. Selection state is never colour-only.
- **Existing design language.** Tokens only; borders not shadows; at most one
  accent per view; `selected` never carries state alone.
- **Every ticket ships tests.** Fake-tier coverage for MOVE/CREATE and batch
  actions; handler/render assertions; browser smoke for the list, selection,
  dialog, and mobile action bar.
- **Independent review.** Each ticket gets a bounded `reviewer` pass against its
  acceptance criteria and named files before it counts as done.

## Verification gates

- `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`.
- `go test ./...`, including the fake tier, the accessibility tests, the contrast
  gate, and the `DESIGN.md` drift check.
- Browser smoke at 1440×900 and 390×844: quick filter, chips, selection, action
  bar, move, help dialog, search page, sender link, offline footer.
- No new dependency in the root module; browser tooling stays in
  `tools/browser-smoke/`.

## Risks

| Risk | Mitigation |
| --- | --- |
| MOVE-only hides the feature on older servers | Target is Dovecot, which advertises MOVE; the unavailable state is explicit, and the fake tier advertises it |
| No undo makes a wrongly clicked batch delete permanent | Delete confirms with count and folder; move is recoverable by moving back; flag is one keystroke |
| Quick filter adds a JSONB query per keystroke | Debounce; reuse the cache index; measure against the 10k-message fixture |
| Global search across mailboxes scans more rows | Cache-first only; body search stays folder-scoped; add indexes if the plan regresses |
| Auto-created folders mutate the mailbox | Idempotent CREATE, same-name reuse, failure leaves the message in place, documented in the release notes |
| Selection survives OOB swaps only with new JS | One small script keyed by UID; if it cannot be made reliable, clear selection on swap and say so rather than shipping a half-state |
| Scope is four clusters | Cut line: Core + Move must ship; Attention/Search move wholesale |
