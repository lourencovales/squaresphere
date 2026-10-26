# Phase B — everforest light + the accessibility mechanism

Two tickets, **serial**: `03` first, then `04`. They overlap in `static/app.css` — ticket
`03` moves the control rules out of the dark media query, ticket `04` adds announcer styles —
so running them in parallel would guarantee a conflict for no time saved.

## Decisions (grill, 2026-10-26)

1. **Delete confirmation is a server-rendered fragment**, not a `<dialog>` and not `hx-confirm`:
   a `GET …/delete/confirm` swapped into the pane, with the plain link still working with JS
   off. Applied to **all three** destructive actions: message, contact, send-as identity.
2. **Announcements use two persistent regions** in `base.html` (polite + assertive) and a new
   `static/ui.js` that mirrors the text of any `role="status"`/`role="alert"` arriving in a
   swapped fragment into them. No server handler changes, no `HX-Trigger` machinery. Note the
   review was wrong here: 24 `role=status`/`alert` nodes already exist — what is missing is a
   region that exists *before* the content changes.
3. **Field-level error association only where a field is identifiable** (identities, compose
   recipients, search dates, contact fields). Login stays a single generic alert: per-field
   `aria-invalid` there would undo the anti-enumeration design.
4. **No `aria-busy`.** Swaps are fast, the existing "Loading messages…" status already says
   what is happening, and a busy region makes some screen readers suppress the announcements
   this ticket adds. Recorded so it is not re-litigated.
5. **Light controls join the palette** in ticket `03`, so control styling lives in shared rules
   rather than a dark-only block, and the contrast gate starts asserting light's boundary
   token automatically.
6. **The duplicate "Keyboard shortcuts" block goes**; the app-bar link to `/help` stays.
7. **ADR-0016 gains a "Corrections from implementation" section** (B5 retracted, B1 restated,
   B2 narrowed) rather than the review being rewritten — what the review got wrong is the most
   instructive part of it.

## Gates

Both tickets: `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...`
(Postgres via `docs/dev-environment.md`; the suite empties INBOX, so reseed with
`scripts/seed-mail.sh test1` before any screenshot pass). Independent review per ticket, then
a bounded re-verify of findings.
