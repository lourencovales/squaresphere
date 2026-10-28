# Research: UI/UX patterns from HEY, Thunderbird, and Stalwart

**Status:** research note, 2026-10-28. Not a blueprint change. Any work this
proposes needs a ticket under `.scratch/` and a phase in
`docs/blueprint.json` before it is scheduled.

## Summary

The three products sit at different distances from this project, and that
distance decides which of their patterns transfer:

- **HEY** owns the mail service. It can redesign the data model, and it does:
  mail is not exposed over IMAP or POP ([HEY FAQ](https://www.hey.com/faqs/)),
  so "The Imbox", "The Feed", and "The Paper Trail" are real stores, not views.
  Copy its **interaction patterns**, not its storage model.
- **Thunderbird** is a desktop client over IMAP/JMAP with local state and two
  decades of user-configurable chrome. Its best ideas are **information
  architecture at the point of scanning** — the message list header, cards vs
  table, quick filter vs global search.
- **Stalwart** is a mail server whose browser UI is an **admin/self-service
  console** (`/admin`, `/account`), not a reading client. Its transferable
  pattern is **forms that mirror objects and permissions**. The actual
  Stalwart webmail is a separate JMAP client — [Bulwark](https://bulwarkmail.org/)
  — which is the closer analogue for mail reading and is included below.

The biggest gaps this scan exposes in the current webmail are not visual. They
are: **the list does not help you triage** (no count, no local filter, no bulk
selection), **search is a form rather than a question**, **threads do not
exist**, and **"later" has no state**. The design language itself (everforest,
one accent, borders not shadows, server-rendered fragments, live regions) is
already closer to the house style than any of the three.

## The constraints that decide fit

| Constraint | Consequence |
| --- | --- |
| IMAP is the source of truth, on someone else's Dovecot | A "box" must be a folder or a search, not a new store. Anything created only in this app is invisible to every other client. |
| Server-rendered htmx, no client state (ADR-0006) | A pattern that assumes instant local mutation must become a request plus an OOB swap, or be explicitly scoped to the loaded page. |
| One account, multiple send-as identities | Unified inbox, account switcher, and per-account colour coding are out of scope. |
| One accent per view, `selected` never carries state alone (DESIGN.md) | HEY's colour-coded boxes and Thunderbird's tag colours cannot be copied literally; state needs weight, dot, border, or text. |
| Accessibility mechanism already shipped (v1.2-1.4) | Every new bar, dialog, and selection state must feed `static/ui.js` announcements and the focus-after-swap contract. |
| v1.0 compatibility freeze | New routes/columns are a post-v1.x feature, not a patch; deleting semantics (expunge) cannot change silently. |

## Patterns worth copying

Each pattern below names where it was seen, why it works, what exists here now,
and the smallest honest adaptation.

### 1. Put the list header to work

**Seen in:** Thunderbird 115's Message List Header — current folder name,
message count, Quick Filter, and display options, all in one strip
([Thunderbird main window](https://blog.thunderbird.net/2023/07/getting-started-with-the-main-window-of-thunderbird-115-supernova/)).

**Why it works:** it answers "where am I, how much is here, and how do I narrow
it" at the exact place the user is looking. The current page instead has a
global title (`Webmail`), a nav row, and a seven-field search form permanently
open above the list, while the list itself has no count and no local filter.

**Smallest adaptation:**

- `h1` becomes the current folder name, with `N messages` beside it.
- A one-field quick filter scoped to the current folder, plus chips for
  `Unread`, `Flagged`, `Attachments` (all three are already on `MailMessage`).
- Advanced search moves behind a disclosure or a keyboard entry point, not the
  permanent header.

Touches `templates/partials/mail.html`, `message-list.html`,
`internal/server/messages.go`, `static/app.css`.

### 2. Two densities, one list

**Seen in:** Thunderbird's Table vs Cards view. Cards are a two-line,
mobile-shaped row (sender + time, then subject), explicitly meant to lower
cognitive load for webmail users ([What's New in 115](https://www.thunderbird.net/thunderbird/115.0/whatsnew/)).

**Why it works:** people scan mail differently. A table is best for comparing
dates and senders; cards are best for reading a stream. The current app makes
that choice for the user by viewport: table on desktop, two-line cards under
`48rem`. On a wide screen there is no comfortable option.

**Smallest adaptation:** a server-side `list_density` preference in Settings
(`compact` / `comfortable`), rendered as one class on the existing shared row
partial. Do not add a client-side toggle: the preference belongs with
`page_size` and `body_preference`, and it should survive across devices.

### 3. Separate "new" from "seen" without reordering

**Seen in:** HEY's "New For You" and "Previously Seen" sections — new messages
grouped at the top, previously seen always at the bottom
([HEY features](https://www.hey.com/features/)).

**Why it works:** the list stops reshuffling under the cursor, and attention is
a visible property of the page rather than a per-row dot. HEY can reorder
freely because it owns the mailbox; an IMAP client cannot promise a stable
global order across pages if it sorts unread first.

**Smallest adaptation:** keep date order, but insert an `Earlier` divider after
the last unread row on the first page. That is honest, cheap, and does not
falsify the sort. It also gives the unread count somewhere to point.

### 4. Keyboard-first, with a map

**Seen in:** HEY (`j`/`k`, `x` select, `;` bulk menu, `1`–`9` boxes, `s` or `/`
search, contextual action sets) and Thunderbird (single-key message actions and
a documented shortcut set).

**Why it works:** mail is a repeated scanning task; pointer travel is the tax.
A help map makes the bindings discoverable without a manual.

**What exists:** `j k o/Enter r f d s ?` in `static/keyboard.js`, activating
existing htmx controls rather than issuing requests — a good design worth
keeping. `?` currently toggles a `<details>` holding a table.

**Smallest adaptation:**

- `?` opens a native `<dialog>` with shortcuts grouped by context (navigation,
  reading, compose, bulk). Native dialog gives focus trapping and Esc for free.
- `/` (and `s`, matching HEY) focuses the quick filter.
- Add `g`-prefixed navigation only if it can be taught in the same map
  (`g i` inbox, `g t` trash, `g c` calendar); otherwise skip it.
- Once bulk selection exists, `x` toggles selection and the action bar is
  reachable with `;`.

### 5. Bulk selection with a contextual action bar

**Seen in:** HEY's bulk shortcuts and row selection; Thunderbird's multi-select
message list.

**Why it works:** it turns a repetitive sequence of open → act → confirm into
one decision. It is the single largest efficiency gain available to a mail
client.

**What exists:** one message at a time (`handleMailFlag`, `handleMailDelete`),
no selection state, no `Move`/`Archive`.

**Smallest adaptation:**

- A checkbox/selection affordance per row, `data-selected`, and a sticky bar
  that appears only while a selection exists: `Flag`, `Unflag`, `Move to…`,
  `Delete`, `Clear`.
- Endpoints accept `uids[]`; IMAP `UID STORE` and `UID MOVE` are batched, so the
  server work is smaller than the UI work.
- Keep the existing confirm view for expunge, but one confirmation for the
  whole batch, naming the count.
- Esc clears; the live region announces "3 selected" (and "0 selected" on
  clear) so keyboard and screen-reader users get the same state.

### 6. Undo where the action is reversible, confirm where it is not

**Seen in:** Gmail/Thunderbird-style undo toasts; HEY's immediate actions with
a recovery path. The current app confirms every delete with a server-rendered
interstitial (message, contact, identity) and performs flags instantly.

**Why it works:** a confirmation taxes every action to protect the few that are
mistakes; an undo taxes only the mistakes. The right split is by reversibility,
not by how destructive the button looks.

**Smallest adaptation, in order:**

1. Flag/unflag and move-to-folder get an undo affordance. These are reversible
   with the inverse IMAP operation; no Trash model is needed.
2. Delete stays confirmed while it is an expunge. If Trash semantics are added
   later, "Delete" becomes "Move to Trash" with undo, and expunge moves to
   "Empty Trash" — a deliberate semantic change that needs its own ticket and
   release note.

Do not fake undo in the browser by re-posting optimistically: the inverse
operation belongs on the server so a refresh cannot resurrect a deleted row.

### 7. Split quick filter from global search

**Seen in:** Thunderbird (Quick Filter narrows the current list; Global Search
queries every folder and account — two different tools) and Stalwart's WebUI
(one settings search field that finds objects by name, rather than making the
user walk the tree).

**Why it works:** "where is it in this list" and "find it anywhere" are
different questions with different costs. Conflating them produces a form with
seven fields that is always in the way.

**What exists:** one form, always open, posting `subject`, `from`, `to`, `text`,
`since`, `before`, `unread`, `flagged` to `/mail/search`.

**Smallest adaptation:**

- Quick filter above the list: one text input plus state chips, scoped to the
  current folder. Server-side with a debounce keeps it consistent with htmx and
  works beyond the loaded page; if it is client-side, label it "Filter this
  page" so it does not lie.
- Global search behind `/` or `Ctrl+K`, keeping the field set but presenting it
  as a search page with removable chips and result counts, not a permanent
  header form.
- Remember the last scope (folder vs all) in the session.

### 8. Threads are the unit, not messages

**Seen in:** Thunderbird's conversation view and Bulwark's "Mail opens as
threads" (`RFC 5322` `References`/`In-Reply-To`, server-side threading under
JMAP). HEY goes further with merge, rename-subject, ignore-thread, and bubbles.

**Why it works:** most mail is replies. A flat list makes the user reconstruct
the conversation from subjects and dates, and makes "unread" ambiguous when one
reply in five is unread.

**What exists:** a flat message list, no thread grouping, no thread view. The
message view has previous/next and back-to-list navigation.

**Smallest adaptation:** group envelopes in the **cache**, not at render time,
using normalized subject plus `References`/`In-Reply-To` (JWZ-style). Render a
thread row with sender stack, subject, count, latest date, and aggregate
unread/flag; expanding it shows the messages or opens the latest with a thread
strip. This is the largest item in this report and the one most likely to be
got wrong; it needs its own spec, schema/index work, and tests against the
fake tier.

**Do not** start with HEY's merge/rename/ignore. Those assume the app owns the
thread identity; in IMAP they are local annotations that other clients will
never see.

### 9. Sender context in the message header

**Seen in:** Thunderbird's header pane (one-line summary plus "More" for full
headers) and HEY's contact notes / sender history.

**Why it works:** the most common follow-up question after reading a message is
"what else has this person sent me?" and "who is this?".

**What exists:** a good one-line `From` + date row with `To`/`Cc` behind a
native `<details>` (v1.3). No avatar, no history link, no add-to-contacts.

**Smallest adaptation:** initials avatar drawn from tokens; a `From this sender`
link that opens a filtered search; `Add to contacts` when the address is not in
the CardDAV address book. Keep the existing disclosure and the 72ch measure.

### 10. Reply Later and Set Aside as explicit states

**Seen in:** HEY — `Reply Later` and `Set Aside` are piles outside the Imbox,
with `Focus & Reply` showing only the reply pile, each item with its own reply
box.

**Why it works:** "I need to deal with this later" is a real state that
`unread` and `flagged` cannot express, and using unread as a todo list corrupts
the unread count.

**What exists:** flags and folders only.

**Smallest adaptation:** two dedicated folders (`Reply Later`, `Set Aside`) and
virtual sidebar entries, with `l` / `a` moving the selected message. Folders
are visible to every other IMAP client and need no schema change. A focus view
can render the reply pile as message cards with compose forms beneath; that is
server-rendered HTML, not a client-mode switch.

IMAP keywords (`$ReplyLater`) are the more elegant model, but they need cache
columns, keyword sync, and a story for clients that drop unknown keywords.
Folders first; keywords if labels are ever built.

### 11. Attachments as a library

**Seen in:** HEY's All Files — every attachment in one siftable place, because
"find the email first" is backwards.

**Why it works:** attachments are documents with their own retrieval task. The
message is provenance, not the index.

**What exists:** attachment metadata and download links inside a message only.
`BODYSTRUCTURE` is already cached for the list's attachment marker, so the raw
material for an index is present.

**Smallest adaptation:** an `Attachments` view over cached envelope attachment
metadata (filename, content type, size, message UID/folder/date), with a link
back to the message and a type/date filter. No new IMAP fetch if the cached
bodystructure carries part metadata; otherwise schedule it as a batch fetch.

### 12. Compose: chips, attachment reminder, and honesty about Send Later

**Seen in:** Thunderbird's recipient pills and "forgot the attachment?"
reminder; HEY's snippets, note-to-self, and reply-to-everyone.

**Why it works:** addressing errors and missing attachments are the two most
common compose mistakes, and both are cheap to catch before send.

**What exists:** `datalist` contact suggestions, plain text inputs, autosave
draft every 3s, Save draft first in DOM so Enter cannot send (v1.3).

**Smallest adaptation:**

- Recipient chips as a progressive enhancement over the existing
  comma-separated input; with JavaScript off, the input behaves as today.
- Attachment reminder is a server-side check before send: if the body/subject
  mentions attach/enclosed/adjunto and there are no attachments, render the
  existing status region with a "Send anyway / Add attachment" choice. Do not
  block send in the browser.
- Send Later, undo-send, and snippets need a queue or a store; leave them out
  until there is a scheduling seam. Do not fake "undo send" by delaying the
  SMTP call in a browser timer.

### 13. Account and security screens shaped by what is possible

**Seen in:** Stalwart's Account Manager: screens appear only when the account
may read the object behind them; app passwords and API keys are shown once;
connected applications list authorization, scope, and last use; a password
change signs out every OAuth application; 2FA enrolment is a three-step flow
([Stalwart Account Manager](https://stalw.art/docs/management/webui/account-manager)).

**Why it works:** a self-service screen that offers an operation the backend
cannot perform is worse than no screen. Hiding by permission rather than
disabling by guesswork is the honest pattern.

**What exists:** preferences, send-as identities, reminder consent. No password
change, no session list, no app passwords.

**Smallest adaptation:** a Security section with (a) active sessions and "sign
out other sessions" (the session store already has the rows), (b) sign out
everywhere, and (c) vault/key status for the operator. Password change depends
on the mail server: IMAP has no standard password-change command (Dovecot has
no portable one), so do not invent a field that cannot work — show the operator
documentation instead.

The deeper Stalwart pattern — one form per object, one save per object, and the
same API behind the form — is already how Settings works here. Keep it.

### 14. A persistent status area

**Seen in:** Thunderbird's status bar (online/offline, sync activity, Today
Pane toggle) and Stalwart's queue/task screens for long-running operations.

**Why it works:** sync and send are asynchronous; a per-pane "Loading…" label
disappears with the pane and leaves no answer to "is it working?".

**What exists:** per-list `Loading…`/`Syncing…`, compose send status, remote
image notices. No global connectivity or pending-send state.

**Smallest adaptation:** a slim footer in `base.html` showing online/offline,
last successful sync, and pending sends; reuse the polite live region for
changes, but keep a visible indicator too. Do not turn it into a notification
centre.

### 15. Mobile actions belong at the thumb

**Seen in:** HEY's bottom "Reply Later" stack and mobile action menus;
Thunderbird's cards view, which is explicitly a mobile-shaped list.

**Why it works:** the current mobile shell already does the hard part (one-row
app bar, folder chips, two-line cards). What is missing is what happens after
selection: actions live in the row or in the top bar.

**Smallest adaptation:** a contextual bottom bar when one or more rows are
selected (`Flag`, `Move`, `Delete`, `Clear`), with 44px targets and labels, not
icon-only buttons. Swipe is optional and must have visible equivalents. Keep
the native `<details>` menu for navigation; do not bury primary actions in it.

## Patterns to skip

| Pattern | Why not |
| --- | --- |
| HEY's Screener as a hard gate | Delivery already happened on an IMAP server; the honest version is a "first contact" view plus a Sieve rule, not a gate. |
| HEY's Imbox/Feed/Paper Trail as new stores | Would diverge from the mailbox every other client sees. Map the intent to folders or saved searches. |
| Thunderbird's Spaces toolbar and toolbar customisation | Desktop chrome for a multi-purpose application; this is one dense web app with one accent. |
| Stalwart's schema-driven SPA forms | Right for an admin console with hundreds of object types; here it would add a client runtime and a schema layer for a dozen forms. |
| Endless column pickers and density builders | One density preference is a choice; a builder is a maintenance surface. |
| Per-sender colour tags | Colour is not available as a second accent (DESIGN.md); use text, dot, or weight. |

## Fit matrix

| Pattern | Source | Value | Fit | Cost | Verdict |
| --- | --- | --- | --- | --- | --- |
| List header (folder, count, quick filter) | Thunderbird | High | High | S | Do first |
| Density preference | Thunderbird | Medium | High | S | Do |
| "Earlier" divider | HEY | Medium | High | S | Do |
| Keyboard map dialog + `/` | HEY, Thunderbird | High | High | S | Do |
| Bulk selection + action bar | HEY, Thunderbird | High | High | M | Do next |
| Undo for flags/moves | Thunderbird/Gmail | High | High | S/M | Do next |
| Quick filter vs global search | Thunderbird, Stalwart | High | High | M | Do next |
| Conversation threading | Thunderbird, Bulwark | Very high | Medium | L | Spec it |
| Sender context | Thunderbird, HEY | Medium | High | S/M | Do |
| Reply Later / Set Aside | HEY | High | Medium | M | Folders first |
| Attachment library | HEY | Medium | Medium | M | Later |
| Recipient chips + attachment reminder | Thunderbird | Medium | High | S | Do |
| Account/security screens | Stalwart | Medium | Medium | M | Scope carefully |
| Status footer | Thunderbird, Stalwart | Medium | High | S | Do |
| Mobile contextual bottom bar | HEY | High | High | S/M | With bulk |
| Screener-style gate | HEY | Low | Low | L | Skip; use Sieve |

## Recommended sequence

### Now — small, render-and-query work

1. List header: folder name, count, quick filter, state chips.
2. Keyboard map as a `<dialog>`; `/` focuses search.
3. Density preference in Settings.
4. "Earlier" divider on page one.
5. Sender context link and add-to-contacts.
6. Status footer (online, last sync, sending).

### Next — needs endpoints or a small schema

1. Bulk selection and batch flag/move/delete, with the sticky action bar.
2. Quick filter vs global search split, with chips and remembered scope.
3. Reply Later / Set Aside folders plus a focus view.
4. Undo for flag and move.
5. Attachment library from cached bodystructure.
6. Recipient chips and the attachment reminder.

### Later — structural

1. Conversation threading in the cache (spec first).
2. Trash semantics and undoable delete (changes the expunge promise).
3. Sessions and security settings, limited to what IMAP allows.
4. Calendar Today strip / free-busy.
5. First-contact triage backed by Sieve, not by a gate.

## Design-language notes for any of this

- **Borders, not shadows.** The new bars (selection, status, quick filter)
  should use `surface`, `surface-muted`, and a one-pixel `border`; no elevation.
- **One accent per view.** The selection bar may carry one accent-bearing
  primary; the rest are secondary controls. `selected` is a fill, not emphasis.
- **State is never colour alone.** Unread already pairs the dot with weight;
  selection must pair the fill with a checkmark and `aria-selected`.
- **Live regions are part of the component.** Every action bar and dialog needs
  a name, focus management, and an announcement routed through
  `#announce-polite` / `#announce-assertive` (or the existing `data-focus-after-swap`
  path). Do not insert a new status region inside a swapped fragment.
- **No hidden client state.** Quick filter, density, and search scope belong in
  the URL or the session; selection is the one ephemeral exception and should
  be a hidden field on the form that acts on it.
- **Motion stays out of the way.** An undo affordance is a timed removal, not an
  animation; respect `prefers-reduced-motion` for anything that moves.

## Open questions

1. **Threading** is the largest UX gap and the largest correctness risk. Does the
   project want it enough to justify cache/index work, or is a per-message list
   with a thread strip on the message view the better trade?
2. **Delete** is expunge-with-confirm. Is changing to "move to Trash + undo"
   acceptable under the v1.0 compatibility promise, or is it a v2 change?
3. **Quick filter semantics:** server-side (works beyond the page, costs a
   request) or client-side (instant, only the loaded page)? The report
   recommends server-side with a debounce and an explicit "this folder" label.
4. **IMAP keywords:** does the target Dovecot preserve `$ReplyLater`/`$SetAside`
   and do the user's other clients leave them alone? If not, folders are the
   only safe model.
5. **Multi-account** is out of scope now. If it arrives, HEY's account markers
   and Bulwark's unified inbox become relevant; until then they are noise.

## Sources

- HEY FAQ, "HEY doesn't support IMAP or POP": <https://www.hey.com/faqs/>
- HEY, How HEY works (Screener, Imbox, Feed, Paper Trail, Reply Later, Focus &
  Reply, All Files, rename/ignore/merge): <https://www.hey.com/how-it-works/>
- HEY, Features index (Read Together, Set Aside, Bubble Up, bundles, clips,
  notifications, New For You/Previously Seen): <https://www.hey.com/features/>
- HEY, Keyboard shortcuts (navigation, bulk, calendar, pop-up menus):
  <https://www.hey.com/keyboard-shortcuts/>
- Thunderbird, "Getting Started With The Main Window Of Thunderbird 115
  Supernova" (Spaces, unified toolbar, message list header, folder pane, quick
  filter, cards view, Today Pane, status bar):
  <https://blog.thunderbird.net/2023/07/getting-started-with-the-main-window-of-thunderbird-115-supernova/>
- Thunderbird, "What's New in Thunderbird 115" (cards view):
  <https://www.thunderbird.net/thunderbird/115.0/whatsnew/>
- Thunderbird Help, Quick Filter Toolbar:
  <https://support.mozilla.org/en-US/kb/quick-filter-toolbar>
- Thunderbird Help, Global Search:
  <https://support.mozilla.org/en-US/kb/global-search>
- Stalwart, WebUI overview (admin/account split, schema-driven bundle,
  settings search, OAuth sign-in): <https://stalw.art/docs/management/webui/>
- Stalwart, Account Manager (permission-shaped screens, password/2FA, app
  passwords shown once, connected applications):
  <https://stalw.art/docs/management/webui/account-manager>
- Bulwark, webmail for Stalwart (threads, unified inbox, one search across
  mail/calendar/contacts/files): <https://bulwarkmail.org/>
- Repo evidence read for the current state: `DESIGN.md`, `docs/adr/0016`,
  `docs/release-notes-v1.2.md`–`v1.4.md`, `templates/partials/mail.html`,
  `message-list.html`, `message.html`, `compose.html`, `settings.html`,
  `static/keyboard.js`, `static/ui.js`, `internal/server/messages.go`,
  `internal/server/actions.go`.
