# Webmail v0.2 release notes

Second tagged release. v0.2 pays down the v0.1 debt ledger — cold sync, the IDLE
watcher, on-screen delete/star, and session-key rotation — and adds three named
features: a **CardDAV address book**, **send-as identities**, and
**ManageSieve filter editing**. It also moves the client's protocol paths into a
hermetic in-process test tier so the hosted CI can prove them without the shared
dev stack.

Deployment is documented end to end in [`docs/deployment.md`](deployment.md);
the plan of record is [`docs/BLUEPRINT.md`](BLUEPRINT.md). The v0.1 baseline is
in [`docs/release-notes-v0.1.md`](release-notes-v0.1.md).

## What shipped

### Cold sync and the envelope cache
- The cache is populated **one transaction per fetched page** (an additive
  `UpsertBatch` write path) instead of one `Upsert` per message; a 10k-message
  mailbox now populates in about **1.0s**, down from ~19s.
- **Progressive first paint:** the newest page renders from a partial cache with
  an honest `syncing` marker, while a detached background pass
  (`context.WithoutCancel`) fills the rest. A cold page never shows a false
  empty state.
- Migration `0005_sync_state.sql` adds the per-mailbox sync-state marker and a
  per-user+mailbox single-flight coordinator keeps a mailbox from being synced
  twice concurrently.

### Realtime updates
- The IDLE watcher is now keyed **per user + mailbox**: INBOX plus the currently
  viewed folder, capped at 2 watchers per user with LRU eviction that never
  evicts INBOX. Changes in a watched non-selected folder are pushed live
  (previously only the most-recently selected folder was watched). One update
  bus per user is retained.

### Mail actions
- **Delete** (`POST /mail/message/delete`) expunges with a confirm dialog via
  the existing `imap.Deleter` (`MarkDeleted` + `UID EXPUNGE`) and drops the row
  from the cache and list.
- **Star** (`POST /mail/message/flag`) toggles `\Flagged` with an IMAP `STORE`
  and reflects it in the cache and list.
- Both routes sit behind `requireAuth` + CSRF. The `d`/`s` shortcuts now trigger
  these real controls (suppressed while a text field is focused), and the `?`
  help surface marks them implemented.

### Session key rotation
- A read-side **keyring**: the active key seals, retired keys decrypt only, so
  the vault never writes under a retired key.
- An offline **`webmail-rotate-key`** CLI re-encrypts every vault row under the
  active key, is idempotent (already-rotated rows are skipped), and exits
  non-zero on failure — an interrupted run can simply be repeated.
- `[[session.retired_keys]]` keeps previous keys readable during a rotation.

### Address book (CardDAV)
- `internal/addressbook` wraps `emersion/go-webdav/carddav` as the **source of
  truth** — there is no local contacts table; a small in-memory read cache
  backs autocomplete.
- Contacts list/search/edit on a `/contacts` page, plus compose `<datalist>`
  autocomplete, authenticated with the signed-in user's mail credentials from
  the session vault; all writes are CSRF-guarded.
- New `[carddav] url` configuration (see the deployment caveat below).

### Identities and aliases
- Migration `0006_identities.sql` adds a Postgres identity store; each identity
  is a display name + `From` address + optional `Reply-To`.
- An identity drives `From` and `Reply-To` on both draft and send; reply and
  reply-all select the identity matching the address the message was received
  on. `save-to-Sent` is unchanged, and SMTP still authenticates with the session
  credential — no second credential is stored.
- The compose **From picker** is an accepted, consistent extension of the
  send-as model.

### ManageSieve filter editing
- `internal/managesieve` is an RFC 5804 client (implicit TLS / STARTTLS, SASL
  PLAIN with a LOGIN fallback gated on `SASL-IR`, correct literal/quoted framing,
  bounded reads, reconnect handling) behind a narrow interface.
- New `[managesieve]` config mirrors `[imap]`; the `/filters` page has CSRF-
  guarded routes and offers **both** a rules builder and a raw Sieve editor in
  one view, the builder handing generated Sieve to the editor. Compile failures
  are surfaced, never silently dropped.
- Ships **config-gated and fake-verified**; live Pigeonhole is deferred (below).

### Operations, CI, and engineering
- The repo is hosted on `git.assilvestrar.club` (`lourenco/webmail`) with a
  Gitea Actions CI workflow mirroring hivedav's `test → build` shape:
  gofmt / build / vet / `-race` tests with coverage. The runner is **host mode,
  no Docker**, so `services:` is unavailable and the real-stack integration
  suite is not run there.
- A separate, filter-free, **tag-only release workflow** cross-builds the binary
  with the tag injected and publishes it with the matching `## [vX.Y.Z]`
  CHANGELOG section as the body.
- `tests/faketier` is a **hermetic in-process fake tier** (an `imapmemserver`
  IMAP server + a small `go-smtp` submission backend) that runs under plain
  `go test ./...` with no external services.

## Health and verification

- `gofmt -l .` is empty; `go build ./...`, `go vet ./...`, and
  `go test ./... -race` are green, including the hermetic `tests/faketier`
  suite.
- The real-stack `tests/integration` suite remains the **pre-release gate** and
  runs serially against the shared dev mail stack. It covers the three paths the
  fakes cannot: CONDSTORE `CHANGEDSINCE`, QUOTA, and true `SPECIAL-USE`
  discovery.
- Every v0.2 implementation ticket received an independent `reviewer` pass (a
  different model, fresh context); findings were fixed by a `worker` pass and
  re-verified.
- Measured cold-sync numbers are recorded in [`docs/benchmarks.md`](benchmarks.md);
  coverage is in [`docs/coverage.md`](coverage.md).

## Known limitations

Recorded in the documents that own them; none is a silent omission.

- **Live QUOTA verification is deferred.** The reference Dovecot does not load
  the quota plugin, so the quota footer is still exercised only through its
  graceful-unavailable path — it renders no bar and no numbers there. Enabling
  QUOTA on the server is an operator decision deferred past v0.2 (the
  provisioning checklist is in `.scratch/webmail-v0.2/issues/09-dev-quota-server.md`).
- **Live ManageSieve verification is deferred.** `mail.assilvestrar.club:4190`
  is connection-refused, so the feature is config-gated and fake-verified only;
  the integration test skips when 4190 does not answer. The Pigeonhole
  provisioning checklist is in `.scratch/webmail-v0.2/issues/21-managesieve-impl.md`.
- **CardDAV discovery needs an edge fix.** Against the reference deployment,
  go-webdav's PROPFIND on `/radicale` (no trailing slash) is 301-redirected by
  nginx to `/radicale/`, and the redirected PROPFIND becomes a GET that
  go-webdav rejects. The address book therefore runs on its endpoint-path
  fallback; fix the edge with an exact-match `location = /radicale { … }`
  returning 207, or point `carddav.url` straight at the user's collection.
- **Compose identity picker.** The picker is an accepted extension of the
  send-as model rather than a separate design; it is noted here rather than as a
  gap.
- **Multi-tab IDLE ping-pong.** With the cap of two watchers per user
  (INBOX + viewed folder), two open tabs viewing different folders can cause the
  second watcher to move between them; this is inherent to the chosen cap.

## Upgrade notes

### Migrations
Apply the new migrations with `webmail-migrate` before starting the new binary
(its `ExecStartPre` does this in the provided systemd unit):

- `0005_sync_state.sql` — per-mailbox sync-state marker for progressive first
  paint.
- `0006_identities.sql` — the send-as identity store.

Both are additive and idempotent; the runner records applied versions and skips
them on later runs.

### Configuration
Two new, optional sections (both have working development defaults):

- `[carddav]` — `url` (env `WEBMAIL_CARDDAV_URL`) is the address book endpoint;
  contacts live on the CardDAV server, not in Postgres.
- `[managesieve]` — `host`/`port`/`tls_mode` (env `WEBMAIL_MANAGESIEVE_*`),
  mirroring `[imap]`. When unset, the deployment default applies; the feature is
  only useful when a ManageSieve listener answers.

`[[session.retired_keys]]` (env `WEBMAIL_SESSION_RETIRED_KEYS`) is new and used
only during a key rotation. See [`docs/configuration.md`](configuration.md) for
the full reference and per-key validation.

### Rotating the session encryption key
`webmail-rotate-key` is a new binary. To rotate: generate a new key, stop the
server, set the new `session.key_id`/`session.encryption_key` and move the old
pair into `[[session.retired_keys]]`, run `webmail-rotate-key`, then start the
server and (once rotation succeeds) drop the retired entry. It reads the same
`WEBMAIL_CONFIG` as the server; the full procedure is in
[`docs/configuration.md`](configuration.md).

### v0.1 debt ledger
Every line from the v0.1 notes is closed or consciously re-scoped:

| v0.1 item | v0.2 status |
| --- | --- |
| `QUOTA` absent on the reference server | Re-scoped: live verification deferred; graceful-unavailable path unchanged. |
| Non-hermetic integration suite | Closed: `tests/faketier` runs hermetically under `go test ./...`; the real-stack suite stays the pre-release gate. |
| Cold sync expensive (~18–20s / 10k) | Closed: batched upsert + progressive first paint (~1.0s / 10k). |
| IDLE watcher per user, not per mailbox | Closed: watcher keyed per user+mailbox (cap 2). |
| Delete and star not implemented | Closed: on-screen controls + `d`/`s` shortcuts. |
| No key rotation | Closed: keyring + `webmail-rotate-key`. |
| No address book / identities / ManageSieve | Closed: CardDAV address book, send-as identities, ManageSieve filter editing (config-gated). |
| i18n, structured metrics, plugin loader | Still deferred — unchanged, out of v0.2 scope. |
