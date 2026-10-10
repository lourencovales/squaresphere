# 15: Address book design

**Type:** grilling
**Blocked by:** 14
**Status:** resolved

## Question

Given ticket 14's recommendation, decide the address book's shape: the store, the contact model and fields, whether it is per-user or shared, read-only import vs full CRUD, and whether it feeds compose autocomplete now or later. Decide how it authenticates (vault vs its own config). Feeds ticket 16; surfaces fog about autocomplete.

## Answer (2026-10-10)

**CardDAV is the source of truth; the address book is a CardDAV client, not a local store.** Verified endpoint: `https://dav.assilvestrar.club/radicale/` (Radicale behind nginx; `/.well-known/carddav` redirects there). Auth reuses the session's mail username/password — the vault already holds it, so no second credential. Client: `github.com/emersion/go-webdav/carddav` (read+write, MIT, maintained — verified in ticket 14). No local source-of-truth contacts table; an optional small read cache may front compose autocomplete so a keystroke is not a WebDAV request. Calendar is out of v0.2 scope.
