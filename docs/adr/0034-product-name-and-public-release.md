# The product is named squaresphere, and the repository becomes public

**Status:** accepted (v2.0).

## Context

The repository was built under the working name `webmail`, which is the name
of the product category, not of a product: self-hosted "webmail" is a genre
(Roundcube, SnappyMail, Mailpile) and a search term that buries any project
carrying it. Going public under that name would make the project both
unfindable and unattributable, so the public release needed a name first.

The chosen name is **squaresphere** — a play on Roundcube, the category's
oldest well-known resident: a sphere squared, the same joke with the opposite
shape. The rename is announced in one decision rather than diffed through the
historical record: ADRs and CHANGELOG entries that say "webmail" were true
when written and stay as they are ([ADR-0027] documentation doctrine); every
forward-looking surface — module path, binaries, configuration, deployment,
docs — carries the new name from this commit on.

## Decision

**The product name is squaresphere** (lowercase in code and paths,
`Squaresphere` in prose). Concretely:

- The Go module path is `git.assilvestrar.club/lourenco/squaresphere`, in the
  root module and the nested `tools/browser-smoke` module alike.
- The binaries are `squaresphere` (the server), `squaresphere-migrate-store`
  and `squaresphere-rotate-key`. `cmd/migrate` stays a development runner and
  keeps its name.
- The environment prefix is `SQUARESPHERE_`. The `WEBMAIL_` prefix keeps
  working for one release: the configuration helper reads the new name first
  and falls back to the old one, so an existing deployment keeps booting
  across the rename, and `docs/configuration.md` documents only the new
  prefix. The fallback is removed at v2.1 — an alias carried forever is two
  names to document forever.
- The deployment surfaces rename with the binary: the unit is
  `squaresphere.service` running as `User=squaresphere`, with state under
  `/var/lib/squaresphere` and configuration under `/etc/squaresphere`. A
  deployment that is renaming moves its existing state directory and env file
  in the same maintenance window as the new binary; there is no automatic
  migration of host paths, because a path is the operator's, not the binary's.
- The script namespace is `window.squaresphere`, and the service worker's
  cache names carry the new prefix — a one-off cache miss that makes every
  client re-fetch its assets once.

**The repository becomes public.** The audit this decision rests on scanned
all 964 commits for credentials, keys, tokens, and personal identifiers and
found none: test fixtures use fictional accounts (`alice@example.org`,
`dev@webmail.local`), the dev credentials live outside the repository, and
`.scratch/` was never committed ([ADR-0028]). Two known blemishes are accepted:
`dav.assilvestrar.club` appears in v0.2-era CardDAV commits as a bare hostname
with no credentials (purged from the tree since), and ~22 MB of compiled test
binaries sit in history only — purging either would rewrite history and break
tags, which costs more than the blemishes are worth.

## Consequences

- A deployment upgrading across the rename reconfigures once: new unit file,
  renamed paths, and — until v2.1 — env vars may keep either prefix. The
  `WEBMAIL_` fallback is the reason that window is safe; removing it is a
  scheduled v2.1 break, not an accident.
- The session and CSRF cookie names rename with the product
  (`squaresphere_session`, `__Host-squaresphere_csrf`), so every signed-in
  browser is logged out exactly once at upgrade; a deliberate, one-time
  invalidation rather than a compatibility surface.
- The old name survives where it is history: CHANGELOG entries, the ADRs, and
  the git history itself. Search engines and `go get` see only the new one.
- The public release checklist is this decision plus the screenshots:
  `docs/img/` renders fixture mail (verified in the audit), but the headers
  name the real dev account (`test1@assilvestrar.club`), so they are
  re-captured on a renamed build before the repository goes public.

[ADR-0027]: 0027-documentation-is-generated-or-pruned.md
[ADR-0028]: 0028-local-scratch-is-not-a-record.md
