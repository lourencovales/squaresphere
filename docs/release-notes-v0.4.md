# Webmail v0.4 release notes

Fourth tagged release: the **frontend runtime moves to htmx 4.0.0**. v0.4 is a
behaviour-preserving port of the vendored htmx bundle plus the two 4.0
behaviours this app must adopt — explicit attribute inheritance and swap-all
error responses. No user-visible feature is added and no schema or configuration
changes.

Deployment is documented end to end in [`docs/deployment.md`](deployment.md);
the plan of record is [`docs/BLUEPRINT.md`](BLUEPRINT.md). The v0.3 baseline is
in [`docs/release-notes-v0.3.md`](release-notes-v0.3.md); the decision is
[ADR-0012](adr/0012-htmx-4-runtime.md).

## What shipped

### htmx 4.0.0 vendored

- `static/htmx.min.js` is htmx **4.0.0**, verified byte-identical to the
  published `htmx.org@4.0.0` artifact (sha256
  `e484d9171a9db30a39c8f16e3d709d4137f3211c659f8e6125816635033d593f`; SRI
  `sha384-BvJpBiO8Kh31EqtJe5DRIeWrHWnCGkwytKs9NKFi86Hhw96dEqdEMzZDeK9iEGTc`),
  recorded in [`docs/frontend.md`](frontend.md).
- Still self-hosted with no CDN, no frontend build step, and no npm dependency
  ([ADR-0006](adr/0006-htmx-server-rendered.md)).

### Mechanical 4.0 port

- `hx-disabled-elt` → `hx-disable` on the compose form and Send button.
- Event listeners renamed to the `htmx:phase:action` scheme — `htmx:config:request`,
  `htmx:before:request`, `htmx:after:request`, `htmx:after:swap` — with detail
  read from `evt.detail.ctx.*` (request action, request headers, response
  status).
- The htmx **upgrade checker** found the one place that relied on 2.x implicit
  attribute inheritance: `templates/partials/filters.html`'s `.filters-form`,
  whose builder/check submit buttons carried their own `hx-post` but no target.
  Fixed with `hx-target:inherited="#filters"` / `hx-swap:inherited="outerHTML"`,
  pinned by a regression test. The remaining checker findings are the
  intentional `hx-disable` rename and confirmed false positives (descendants
  that already own their target/swap).

### Error responses are now swap content

- Dropped the transitional `noSwap` override; htmx 4 swaps every response except
  204/304, so an error body must be valid swap content.
- htmx-reachable `http.Error` plain-text bodies were converted to rendered
  fragments: a `renderError` floor (`error.html` gained an optional message),
  `renderComposeStatus` for compose draft/send, and `renderMessageStatus` for
  the remote-images never-policy. Browser resource fetches (`part.go`) stay
  plain text — they are never issued by htmx.
- This also repairs the **login-error path**: `loginError` renders the login
  fragment with a 4xx status, which htmx 2's default response handling did not
  swap; htmx 4 swaps it.
- `hx-status` was deliberately not added — no error path needs a target
  different from its success target.

### Compose upload progress

- `htmx:xhr:progress` is removed by the fetch port, so the granular progress bar
  is replaced by an indeterminate `htmx-indicator` on the compose form, shown
  for both the autosave/Save-draft request and the Send button (via
  `hx-indicator:inherited`).

## Health and verification

- `gofmt -l .` empty; `go build ./...`, `go vet ./...` green; full
  `go test ./...` green including the hermetic `tests/faketier` suite and the
  real-stack `tests/integration` suite against the dev cluster.
- `npx htmx.org@4.0.0 upgrade-check -- .` run and classified; no unclassified
  finding remains.
- Acceptance greps: no `hx-disabled-elt`, no `upload-progress`, and no `noSwap`
  override in `templates/`.
- Every v0.4 ticket received an independent `reviewer` pass (a different model,
  fresh context); findings were fixed by a `worker` pass and re-verified. The
  ticket-04 follow-up review returned **OK**.

## Known limitations

Recorded in the documents that own them; none is a silent omission.

- **Granular upload progress is dropped.** The compose form shows an
  indeterminate in-flight indicator rather than a byte-percentage bar, because
  htmx 4 (and `fetch`) expose no upload-progress event.
- **Browser smoke checklist deferred.** The interactive checks (login failure,
  CSRF failure, compose indicator, realtime OOB refresh, message-frame rebind)
  were not run in the build environment; they are covered by automated
  fragment/status tests and listed as an operator checklist in
  [`.scratch/webmail-v0.4/issues/05-verification-docs-release.md`](../.scratch/webmail-v0.4/issues/05-verification-docs-release.md).
- **htmx 4.x is upstream npm `next` until early 2027.** Vendored at a pinned
  version, so this does not affect the build, but upstream 4.x should still be
  treated as the newer line.

## Upgrade notes

### Migrations

None. v0.4 has no schema change.

### Configuration

None. v0.4 adds no configuration key. The `[htmx]`-style config is not used;
the runtime reads no `htmx-config` meta.

### Rollback

The change is confined to the vendored asset, templates, and static JS plus the
error-response Go paths. Reverting the release commit restores htmx 2.0.4
behaviour; there is no data migration to reverse.
