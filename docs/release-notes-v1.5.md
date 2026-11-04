# Release notes — v1.5

**Triage release.** The visual language shipped in v1.2–v1.4 is unchanged: no new token, no
second accent, no shadow. v1.5 changes what the list can *do* — how mail is found, selected,
flagged, moved and searched — and it adds one migration.

## The short version

Through v1.4 the mailbox looked settled but behaved like a reader. A folder showed rows with no
count and no local filter. Acting on mail meant opening it: there was no selection, so no bulk
action. Search was a seven-field form permanently parked in the header. "I'll deal with this
later" had nowhere to live. And the message header could not answer "what else has this person
sent me?" without retyping the address into that form.

v1.5 makes the list a triage surface: a folder header with a count and a quick filter, a density
preference and an unread divider, row selection with a contextual action bar, batch flag and
delete, IMAP `MOVE` with a destination picker, two attention folders, a dedicated search page,
sender context in the message header, and a one-line online/offline footer. Delete is still
expunge-with-confirm; there is no Trash, no undo, and no threading.

The client model is unchanged. Every interaction is a server-rendered htmx fragment or a native
control; the only new client state is the selection, in one small script
([`docs/frontend.md`](frontend.md#the-v15-boundary-fragments-native-controls-one-script),
[ADR-0017](adr/0017-v1.5-interaction-model.md)).

## What is different

**The header is the folder's control surface.** The mail pane names the current folder and shows
its total — `50 messages` — and while filtering, `N matches`. Under it sits the quick filter: one
text field plus Unread/Flagged/Attachments chips that combine and can be mixed with the text. The
filter runs **on the server** over the whole folder (not just the loaded page), resets to page 1,
and writes `q` and the chips into the URL, so a filtered view is linkable and survives a reload.
An empty folder and a filter with no matches say different things, and a Clear link appears with
the filter and leaves with it.

**Density is a preference, and unread mail is separated from read mail.** Settings gains `List
density` — `Auto` (the behaviour the app already had: a compact table on wide screens, two-line
cards under `48rem`), `Compact` or `Comfortable`, fixed at every width. On page 1 the list draws
an `Earlier` divider after the last unread row. Rows stay in date order; the divider marks a
boundary, it does not regroup anything, and it is not drawn on later pages or while filtering.

**Rows can be selected, and the action bar acts on the set.** Each row has a checkbox; the bar
appears with the count and offers Flag, Unflag, `Move to…`, Delete and Clear. It is sticky under
the header on a desktop and docked above the safe area on a phone. Flag and unflag are one `UID
STORE`; delete asks first, naming the count and the folder, then expunges; move applies
immediately and reports `Moved N to X`. A realtime refresh keeps the rows you selected and drops
the ones that have gone — selection is keyed by folder *and* UID, so a UID reused in another
folder starts unchecked.

**The keyboard map gained seven bindings, and `?` opens it as a dialog.** `/` focuses the quick
filter, `x` toggles a row, `;` jumps to the action bar, `Esc` closes the dialog or clears the
selection, `Ctrl+K` opens search; `l` and `a` move to the two attention folders. The map is a
native `<dialog>` grouped Navigation / Reading / Actions / Bulk, and `/help` renders the same
table. While the dialog is open it owns the keyboard, so page shortcuts cannot act on the list
behind it.

**Every page ends with a status line.** A footer outside every htmx target reads `Online` or
`Offline` and follows the browser's own connectivity events — no polling, no endpoint, no extra
request.

**Mail can be moved, and "later" is two folders.** A `Move to…` select in the action bar sends
one RFC 6851 `UID MOVE` for the whole selection. `Reply Later` and `Set Aside` are real top-level
IMAP folders created the first time they are used (a `LIST`-first, idempotent `CREATE` that
reuses a same-named folder), reachable from `l`/`a`, from the message actions and from the action
bar. Because they are ordinary folders, every other client sees them. A server that does not
advertise `MOVE` gets no move control and no attention actions: there is deliberately no
COPY+DELETE fallback that could duplicate a message.

**Search is a page.** `Ctrl+K` opens it; `/` stays the quick filter. Criteria are removable
chips. Subject, from, to, dates and flags search **every folder** from the envelope cache and each
result names the folder it was found in; a body term needs `This folder`, and the page says so
instead of silently ignoring it. The last scope is remembered. The seven-field form left the mail
header.

**The message header knows its sender.** `From this sender` opens the search page filtered by
that exact address across all folders, and `Add to contacts` appears when CardDAV is available
and does not already hold the address — it opens the prefilled contact form. No sender page and
no automatic contact creation.

## What an operator must do

One migration, and then nothing:

- **Postgres:** `migrations/postgres/0008_user_density.sql` adds
  `user_settings.list_density text NOT NULL DEFAULT 'auto'`.
- **SQLite:** the same column as `migrations/sqlite/0009_user_density.sql` (that set's `0008` is
  the SQLite-only FTS index). On SQLite the schema is applied at startup.
- Either way, run `webmail-migrate` as usual (the systemd unit's `ExecStartPre` does it). The
  column is additive and defaulted, so every existing settings row reads back as `auto` — the
  behaviour it already had. There is no data step, no re-sync, and no configuration change.
- **Downgrading is no longer a binary swap.** Migrations are forward-only, and v1.5 is the first
  release since v1.0 to add one. Take a dump first (`pg_dump`, or `VACUUM INTO` on SQLite) and
  keep the pre-v1.5 binaries beside it. A pre-v1.5 binary happens to read this database — the
  column is additive and its column lists do not name it — but that is luck, not a promise, and it
  does not extend to the next migration. The full procedure and wording live in
  [`docs/deployment.md`](deployment.md#v15-adds-a-migration-so-the-plain-binary-swap-ends-here);
  the contract side is in
  [`docs/compatibility.md`](compatibility.md#additions-after-v10-v15-remains-additive).
- **`webmail-migrate-store`** now migrates a pre-v1.5 SQLite source before it copies, so a v1.4
  backup migrates without a manual step. Keep making that backup with `VACUUM INTO`: the tool
  applies the additive migrations to the source it is given.

## Accepted limitations

- **Move requires RFC 6851.** Dovecot advertises it; a server that does not loses the move
  control, the attention actions and `l`/`a` together. Existing `Reply Later`/`Set Aside` folders
  stay ordinary folders. There is no COPY+DELETE fallback, because a non-atomic fallback can
  leave a duplicate.
- **No undo.** Batch delete is confirmed with a count and a folder and is then permanent; a wrong
  move is recovered by moving back; a flag is one keystroke. This is a considered trade-off, not
  an omission — see ADR-0017.
- **The app creates folders in your mailbox.** `Reply Later` and `Set Aside` appear the first time
  you use them, visible to every client. Creation is idempotent and reuses a same-named folder; if
  it fails, the message stays where it was and the error is shown.
- **Body search needs a folder.** Global search reads the envelope cache only; a body term under
  `All folders` is refused with a notice rather than fanned out over IMAP.
- **Search results can outlive a mailbox.** Search trusts the envelope cache, so a folder deleted
  in another client keeps its rows (and its links) until that folder is next selected or rebuilt —
  the same staleness the per-folder list already had.
- **The no-JavaScript delete confirmation puts the CSRF token in the URL.** That route is a `GET`
  that only renders the view; the `POST` that expunges validates its own token, so the URL cannot
  make a mutation succeed.
- **Folder unread badges are still `0`.** They have no `STATUS` source; v1.5 did not add one, so
  the two new folders show the same badge as every other folder.
- **`list_density` overwrites the viewport rule rather than nudging it.** `Compact` and
  `Comfortable` are the same shape at 390px and at 1440px; `Auto` is the way back.
- **No threading, no Trash, no focus page.** Threading is a separately specced follow-up (the
  headers are already cached); Trash semantics change what other clients see and need their own
  proposal; `Reply Later`/`Set Aside` are plain folders by design.

## Testing

- `gofmt -l .`, `CGO_ENABLED=0 go build ./...` and `go vet ./...` are clean on the merged branch.
- `go test ./... -count=1` is green, including the fake tier (MOVE, CREATE, batch flag/delete/move,
  the attention path), the Postgres and SQLite conformance suites (the new
  `ListFiltered`/`CountFiltered` and cross-mailbox `SearchAll` cases run on both drivers), the
  contrast gate, the accessibility assertions, the `DESIGN.md` drift check, and
  `tests/integration` against the dev Dovecot.
- The nested `tools/browser-smoke` module builds and vets; `chromedp` stays out of the root module.
- **Browser smoke was run at the close, for the first time on this branch.** `cmd/smoke` reported
  17 PASS / 1 SKIP / 1 FAIL: the FAIL is the `SEARCH` check reading the search page's
  pre-submit document — the page now renders its "Enter a search term." prompt before any query,
  so a probe that evaluates immediately after the click sees the old DOM. Re-running the same
  check with a 2.5s wait after the submit (a throwaway copy of the tool, not committed) reported
  `query "Fixture" rendered 50 message row(s) with 1 removable criteria chip(s); body term under
  All folders refused with "Body search needs a folder…"`. The probe's wait is a follow-up for
  the tool; the page behaves as specified.
- A throwaway geometry probe (not committed) exercised the new surfaces at **1440×900** and
  **390×844**: the quick filter, the three chips and the folder count render; `?` opens the dialog
  (544px wide at the desktop width, 358px on the phone, and it fits); selecting a row shows the
  bar with `1 selected`, a destination select and both attention controls, and Clear hides it; the
  bar is `sticky` under the header at 1440 and `fixed` at the bottom at 390 (80px tall, exactly
  `--bulk-bar-height`, flush with the viewport bottom), with the list and the footer each
  reserving 80px so the last row clears it; the search page returns 50 rows with a removable chip;
  the message view shows `From this sender` and `Add to contacts`; and no surface overflows
  horizontally at either width. The probe lives outside the repo, as tickets 02 and 03 did.

## Not in this release

Conversation threading; Trash semantics or undoable delete; undo for flag/move; IMAP keywords for
the attention folders; a `Focus & Reply` page; a command palette; `g` navigation sequences; an
in-list client-side filter; compose chips, attachment reminder, Send Later; an attachment library;
sessions/password/app-password screens; a calendar Today pane; multi-account or a unified inbox;
new design tokens, a second accent, shadows or a theme switcher.
