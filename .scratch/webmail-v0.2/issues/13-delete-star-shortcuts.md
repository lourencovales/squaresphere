# 13: On-screen delete + star actions (expunge-with-confirm) and their shortcuts

**Type:** task
**Blocked by:** none
**Status:** claimed

**What to build:** the on-screen delete and star actions that the v0.1 notes claimed already existed, plus the `d`/`s` shortcuts that trigger them. Verified 2026-10-10: there are **no** delete/star routes, handlers, or controls; `static/keyboard.js` binds `d`/`s` to `[data-shortcut-action="delete"|"flag"]` controls that do not exist, so the shortcuts are currently no-ops. `docs/release-notes-v0.1.md` line ~83 wrongly claims both actions are reachable.

Design decision (operator, 2026-10-10): **delete = expunge with a confirm dialog** (irreversible; reuses the existing `imap.Deleter` — `MarkDeleted` + `UID EXPUNGE`). **star = `STORE \Flagged` toggle.** No trash-first / undo.

- [ ] on-screen delete control (`data-shortcut-action="delete"`) that confirms, then deletes via the existing Deleter and updates the cache + list
- [ ] on-screen star control (`data-shortcut-action="flag"`) toggling `\Flagged` via IMAP STORE, reflected in the cache and list
- [ ] server routes + handlers for both, with the same auth + CSRF as the other actions
- [ ] `d`/`s` shortcuts trigger those controls; suppressed while a text input/textarea is focused
- [ ] `?` help surface marks them implemented, not planned
- [ ] wiring/unit/integration tests for delete (confirm honored) and star
- [ ] correct the inaccurate `docs/release-notes-v0.1.md` claim
