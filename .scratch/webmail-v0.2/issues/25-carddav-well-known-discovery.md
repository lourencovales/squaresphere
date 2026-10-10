# 25: CardDAV discovery via RFC 6764 .well-known, Radicale-compatible

**Type:** task
**Blocked by:** none
**Status:** resolved

**What to build:** make the address book discover its CardDAV context per RFC 6764 instead of depending on a configured collection path plus a server-side redirect. This is a post-v0.2 fix.

Verified against `dav.assilvestrar.club` (Radicale behind nginx), 2026-10-10:

- `.well-known/carddav` → `302` → `/radicale/`; the slashless `/radicale` was `301`, now `308` at the edge (method-preserving).
- `go-webdav` v0.7 does **not** implement RFC 6764, and `ResolveHref` `path.Join`s the configured URL, so it PROPFINDs `/radicale` (no slash). A `301`/`302` makes Go's client downgrade `PROPFIND`→`GET`, and go-webdav rejects the `200`. So discovery fails.
- Radicale does **not** expose `addressbook-home-set` at the principal (`404`); address books are collections under `/radicale/<user>/`.
- `test1@assilvestrar.club` currently has no addressbook collection (Depth:1 on the principal returns only the principal).

Requirements:

- Try `/.well-known/carddav` on the configured host with a redirect handler that **preserves `PROPFIND`** (capture `Location`, re-issue the request), falling back to the configured URL.
- Discover the principal (`current-user-principal`), then `addressbook-home-set`; **if that property is absent/`404`** (Radicale), enumerate the principal's children (`Depth: 1`) and select a collection whose `resourcetype` includes `addressbook`.
- Use the discovered collection path; only fall back to the configured path if discovery yields nothing (and say so — do not silently return an empty address book).
- Keep authenticating with the session mail credentials from the vault; no second credential.
- Config: `carddav.url` may be a host/base URL as well as a collection URL.
- **Create-if-missing:** when discovery finds no addressbook collection, create one with **Extended MKCOL** (RFC 5689) under the principal — `resourcetype` = `collection` + `card:addressbook`, a `displayname`, path `<principal>/<name>/` (name configurable, default `contacts`). Handle already-exists (`405`/`301`) idempotently by re-discovering, and surface any other failure rather than silently serving empty.

Verified 2026-10-10: Radicale returns `201 Created` for this Extended MKCOL on `test1@assilvestrar.club`, and the created collection reports `resourcetype` `addressbook` + `collection`.

- [x] `.well-known` discovery with method-preserving redirects
- [x] Radicale-compatible fallback when `addressbook-home-set` is absent
- [x] create-if-missing via Extended MKCOL, idempotent on already-exists
- [x] tests: a standard server (home-set present), a Radicale-like server (home-set `404`, collection under the principal), a redirect that must not downgrade `PROPFIND`, and the create-if-missing path
- [x] docs + `config.example.toml` updated

## Resolution (2026-10-10)

Implemented on `pi-subagents/worker-…` (`f7a0b6c`), merged to `v0.2` (`e3a6193`). `internal/addressbook/discovery.go` does RFC 6764 `.well-known` probing with a hand-rolled redirect loop that preserves `PROPFIND`, resolves the principal and `addressbook-home-set`, falls back to `Depth: 1` principal enumeration for Radicale, and creates a missing collection with Extended MKCOL (RFC 5689). Config gains `carddav.address_book_name` (default `contacts`); the configured-path fallback is logged, never silent.

**Live proof (2026-10-10):** the smoke created `/radicale/test1@assilvestrar.club/contacts/` with `resourcetype` `addressbook` against real Radicale, so the app no longer depends on the edge redirect.

Independent review: **OK with notes** (no blockers); its two P2s are fixed — `propFind` refuses cross-origin redirects so basic auth is never replayed off-origin, and `address_book_name` rejects `.`/`..` segments (both with tests).
