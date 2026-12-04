# Beta dependency upgrades: a bump is a reviewed commit, not a `tidy`

**Status:** accepted. It does not amend
[ADR-0001](0001-mail-library-stack.md); ADR-0001 stays the record of *why* the
beta stack, and this record is the procedure for *moving* it. ADR-0001 permits
"at or above v2.0.0-beta.8", so any later beta is already licensed — the
question this closes is what has to be true before the pin moves.

## Context

`github.com/emersion/go-imap/v2` is pinned to a pre-release. A beta carries no
compatibility promise, and this has already bitten the review trail once: the
injection audit verified the `imapwire` literal fallback against **beta.8**
specifically and recorded that a bump must re-check it
(`review/audit-injection-xss.md:176-178`). Nothing in the tree enforced that
note, so the next person to run `go get -u` would have silently invalidated the
audit's evidence. Review finding 23 named the gap: a beta dependency with no
upgrade procedure and no automated update path.

The risk shape is not uniform. Diffing beta.8 against beta.9 showed a
**patch-shaped** code diff (mostly `%v` → `%w` error wrapping) carrying an
**API-shaped** additive change (the NOTIFY whole feature, RFC 5465/9979 constants,
a `ReadOnly` select field, a `UnilateralDataHandler.NotificationOverflow` field)
and, more quietly, **behaviour changes** inside the server: partial-body clamping
rewritten to avoid `int64` overflow, `COPYUID` containing `*` accepted after MOVE
instead of erroring, `Number64` instead of a truncated `Number` for large partial
offsets, and empty lines tolerated between commands. "It compiled and the tests
passed" does not distinguish any of those from a silent regression.

## Decision

A beta bump of the mail stack is a **separate, reviewed commit** whose message
quotes the evidence, never a side effect of `go mod tidy` or an unattended
updater.

Order of work, all of it in the commit message or its body:

1. **Resolve and diff the module**, not just the version const. `go list -m
   -versions` to confirm the version resolves, then diff the two module trees
   from the module cache (`$(go env GOMODCACHE)/cache/download/...`, unzipped)
   and classify the diff as patch-shaped or API-shaped. Read the release
   notes/changelog if reachable. If the module cannot be resolved or is not
   cached and there is no network, **stop** — do not substitute a different
   version to make progress.
2. **Re-check the behaviours this repo depends on**, named explicitly because
   each is load-bearing and none is visible from the build:
   - `imapwire`'s literal fallback for values containing **CR/LF/NUL**
     (`internal/imapwire/encoder.go`; `Encoder.validQuoted` must reject those
     three bytes so the value goes out length-framed). Guarded by
     `internal/imap/wire_literal_test.go`, which asserts a search value
     containing CR/LF/NUL is sent as an `{N}` literal and that a mailbox name
     carrying them is neutralised by modified UTF-7 — two different guards, both
     to be re-checked.
   - the **fetch/streaming** API used by `internal/imap/open.go`, and
     **BODYSTRUCTURE** handling on a zero-length buffer.
   - **CONDSTORE** (`MODSEQ` propagation for the envelope cache) and
     **MOVE/UIDPLUS** (the `COPYUID` handling above is an example of a change
     that lands here).
   - `UnilateralDataHandler`'s callback shape and the **IDLE** re-issue path
     (`internal/imap/watcher.go`, `internal/imap/client.go`). Struct fields may be
     added; our literals are keyed so additions are safe, but a changed
     *callback signature* is a design decision, not a fix.
   - **SORT** if used.
3. **Gate**: `gofmt -l .` prints nothing, `go build ./...`, `go vet ./...`,
   `go test ./...`, `go test -race ./internal/server/`, and the faketier tests
   (`go test ./tests/faketier/`) — faketier runs a real `go-imap/v2`
   `imapserver`, so it is the best compatibility signal in the tree.
4. **Fix forward or revert.** Call sites the bump forces may be fixed, each one
   named in the commit. A bump that needs more than a handful of such fixes is
   reverted and reported to the operator with the diff — a beta bump that
   balloons is a project, not a task, and the operator decides.

**Sign-off.** The implementer produces the diff shape and the behaviour
evidence; the `reviewer` subagent (a different model, fresh context) checks the
change against this record before it counts as done, per the working agreement.
A bump touching sync correctness — CONDSTORE/MODSEQ, IDLE, MOVE — also needs the
operator's acknowledgement in the commit or the issue, because those failures
are silent and the tests can pass while the cache drifts.

## Alternatives considered

- **Pin `beta.8` and never move.** Rejected: ADR-0001 chose a beta precisely
  because v1 lacks the APIs this product needs, and the beta is where the
  upstream fixes land — the `COPYUID`/partial-offset fixes above are examples.
  Freezing would also leave the audit's finding permanently true without a
  procedure to re-verify it.
- **Automate updates with Renovate/Dependabot.** Deferred, not rejected. The
  repo has no such config and no home for one (`CI` is `.gitea/workflows`), and
  inventing update infrastructure in a bump commit is the wrong place to add it.
  See Follow-ups.
- **Record the ritual as a `docs/` page instead of an ADR.** Rejected: the
  decision (a bump is reviewed and evidence-bearing, not routine) is exactly what
  an ADR is for, and it must sit next to ADR-0001's "at or above" clause to read
  correctly. Precedent for adding rather than amending is ADR-0021 against
  ADR-0018.

## Consequences

- A bump is visible in history with its evidence, so the audit's finding has a
  living re-verification instead of a stale note.
- Each beta bump costs a diff read and a behaviour sweep. That is the deliberate
  price of depending on a pre-release.
- The behaviour list will drift as the code changes; it is a checklist to extend,
  not a ceiling.
- `internal/imap/wire_literal_test.go` fails if the literal fallback regresses
  to quoting, which is the one failure mode in this set that is a security bug
  rather than a correctness bug.

## Follow-ups

- **Dependency updates are still manual: this bullet records the gap, it does
  not close it.** What was checked, and why no config was added. The repo has
  never carried a `renovate.json`, a `.github/dependabot.yml` or any equivalent
  (`git log --all --diff-filter=A` over all three paths is empty), so there is
  no existing convention to extend. The host (Gitea 28.4.0) also serves no
  reusable action a scheduled workflow could call: only `lourenco/actions`
  (`checkout`, `release`) resolves, and `actions/cache`, `actions/setup-go` and
  `golangci/golangci-lint` all 404. Gitea is a Renovate *platform*, not a runner
  — Renovate has to run from somewhere that holds its own API token, outside
  this repo, like the other dev credentials in `/home/claude/webmail-dev/`. A
  `.gitea/workflows/` job added here would therefore call nothing on a schedule
  and fail silently, which is exactly the failure mode this ADR exists to
  prevent; none was added. The actual follow-up: stand up Renovate outside the
  repo against Gitea, pointed at this one, configured to **open a PR and never
  auto-merge** for `go-imap/v2` and the other beta dependencies, so this
  procedure runs on a prompt rather than on memory. Until then a bump is a human
  reading `go list -m -versions`.
- When upstream ships a `v2.0.0` stable, re-read ADR-0001 and this record
  together; the pre-release caveats here stop applying.
