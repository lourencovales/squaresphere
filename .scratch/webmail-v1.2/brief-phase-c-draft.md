# Phase C — draft questions (not yet grilled)

Written while ticket `04` is in flight, so the next grill starts with facts already gathered.
Only questions whose prerequisites are settled appear here; nothing is decided.

## What phase C covers

`T3` message view · `T4` compose · `T5` settings · `T6` calendar, plus `T9` branding and `T10`
login/prose polish. Four surface tickets can run in parallel **only** if each appends its CSS
under its own banner (the rule in `plan.md`) — the merge conflicts otherwise land in
`static/app.css` at the same place.

## Facts gathered

- `message.html` renders headers as a label stack; the body is an iframe (`srcdoc`) or a `<pre>`.
  Quoted replies carry their own inline styles, so a `72ch` measure on the container does not
  reach inside the sandboxed iframe's document.
- `compose.html` has `hx-trigger="submit, input delay:3s"` autosave already wired
  (`compose.js`, `/compose/draft`), and a plain `<input type="file" multiple>`.
- `settings.html` has two form idioms and a `formaction`-per-row identity delete (now behind a
  confirm page from ticket `04`).
- `calendar.html` has the colour checkbox, a view switcher, and a reminder opt-in button; the
  agenda is already a view, not the default.
- `static/icons/` are flat `#2b6cb0` tiles with a white glyph; `manifest.webmanifest` and
  `base.html` both hardcode `#2b6cb0`.

## Questions to put to the user

1. **Message measure.** Fix it at `72ch` on the plain-text path only, or also inject a measure
   into the sandboxed iframe (needs CSS inside the `srcdoc`, which is a security-reviewed
   surface), or accept `72ch` for `<pre>` and leave HTML mail alone? *Recommend: `<pre>` and the
   iframe's default document both get a container rule; no injection into `srcdoc`.*
2. **Compose attachments.** Style the existing `<input type="file">` (cheap, accessible) or
   build a drop zone with drag-and-drop JS (needs `dragover`/`drop` handling plus a file list)?
   *Recommend: styled input first; drop zone only if the user asks for it.*
3. **Settings save model.** One save per section with the button inside its `fieldset`, or one
   page-level Save? *Recommend: per-section, because the identities form already posts
   separately and mixing the two is what makes the page feel broken.*
4. **Calendar default.** Make the agenda the default view, or keep month as the default and fix
   only the toolbar alignment? *Recommend: agenda default on narrow widths, month on wide —
   but that needs the viewport, so it may have to be a stored preference or a `prefers-`-style
   CSS-only trick. Flag the constraint rather than guessing.*
5. **Reminders.** Move the per-calendar reminder opt-in into settings, or keep it on the calendar
   surface and only restyle it? *Recommend: keep it where the calendar is; moving it separates a
   setting from the thing it affects.*
6. **CalDAV event colours.** Leave as the user chose them upstream, or map them onto the
   everforest accents by name? *Recommend: leave them, and document that the calendar is the one
   surface with third-party colour.*
7. **Branding.** Recolour the three PNG icons to everforest, or leave the blue mark until a real
   brand decision? *Recommend: `theme-color` + manifest only; the glyph is a design task, not a
   token swap.*

## Constraints to carry into the tickets

- Phase C **must not** reopen the palette or the control rules (tickets `03`/`04` own them).
- Anything that adds a script goes in `static/` and is registered in `base.html`, never inline.
- The harness `/tmp/shots` now has only the eight working pages; `-first-only` remains the fast
  path. Reseed INBOX after any `go test ./...`.
