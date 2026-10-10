# 16: Implement address book

**Type:** task
**Blocked by:** 15
**Status:** resolved

**What to build:** the address book from ticket 15. Drive with the `tdd` skill.

- [x] contact store + CRUD (or import) per the design
- [x] authentication/credential path per the design; nothing stored in plaintext
- [x] UI surface (list/search/edit) following the existing htmx patterns
- [x] autocomplete wiring only if ticket 15 put it in scope
- [x] unit + integration tests; no credential values committed

## Resolution (2026-10-10)

Implemented on `pi-subagents/t16-fc8a00a-7684-s0-t0` (`4692e501`), merged to `v0.2` (`5975366`); review fixes in `d75da1bc` (merged `f22f183`). `internal/addressbook` wraps `emersion/go-webdav/carddav` as the source of truth (no local table; in-memory read cache), authenticated with the session's mail credentials. Contacts page + compose `<datalist>` autocomplete; CSRF-guarded writes; `[carddav] url` config. Review: **OK with notes**; the P1 (fallback path cached after a discovery failure) is fixed. The real-Radicale smoke test passes.

**Deployment note:** go-webdav discovery against `https://dav.assilvestrar.club/radicale/` fails — it PROPFINDs `/radicale` (no trailing slash), nginx 301-redirects to `/radicale/`, and the redirected PROPFIND becomes a GET that go-webdav rejects. `List` therefore runs on the endpoint-path fallback. Fix at the edge with an exact-match `location = /radicale { … }` returning 207, or point `carddav.url` straight at the user's collection. `test1@assilvestrar.club` currently exposes no addressbook collection (0 contacts, expected).
