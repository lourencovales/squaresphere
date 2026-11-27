# Aerion lessons — effort spec

**Status:** open
**Kind:** research → tickets (no code changed by this effort)

## Scope

The maintainer asked what to take from [hkdb/aerion](https://github.com/hkdb/aerion) — a
keyboard-first, three-pane desktop mail client written in Go + Svelte — into this
self-hosted htmx webmail. The effort is two passes of research and one reconciliation:

1. **Draft** — `.scratch/aerion-analysis.md`, written from HTTP reads of `main` with no
   shell. Contains known errors.
2. **Verification** — `.scratch/aerion-ui-verification.md` and
   `.scratch/aerion-go-verification.md`, claim-by-claim against full clones at
   `/tmp/aerion` and `/tmp/aerion-go`, HEAD `7f50a62`. These are the evidence files and
   are **not to be edited**; the clones may not persist past this session.
3. **Reconciliation** — [`report.md`](report.md), which supersedes the draft where the
   verifications disagree, keeps the draft's defensible findings, and yields the tickets
   below.

The three input files stay where they are as evidence. `report.md` is the one document
to read; §e is the audit trail of every correction.

**Out of scope, explicitly:** named pane focus (needs an ADR under `DESIGN.md:315-318`'s
motion ban), density (already shipped), remote-image keyboard paths, app-UI i18n, the
extension capability model (phase 8.4), adding golangci-lint, and splitting either
project's god files. TNEF decoding was assessed and declined by the maintainer.

## Ticket index

Priority order. Every ticket's acceptance includes
`go build ./... && go vet ./... && go test ./...`; the extra test each one implies is
named in its own file.

| # | Title | Type | Why now |
| --- | --- | --- | --- |
| [01](issues/01-escape-ladder-completion.md) | Escape-ladder completion and destructive-key guard | task | `static/keyboard.js:286-299` already has half the ladder and a guard narrower than the keys it protects; the rest is one rung and one shared check |
| [02](issues/02-action-target-precedence.md) | Action-target precedence contract | task | three candidate targets for every mail action and no written rule; aerion's three-rule hierarchy is verified and cheap to adopt |
| [03](issues/03-shortcuts-coverage-test.md) | Shortcut coverage test | task | our one-table design beats aerion's three copies, but the table and `keyboard.js` are still compared by a hand-kept substring list |
| [04](issues/04-typed-error-taxonomy.md) | Typed user-facing error taxonomy | task | `internal/server/compose.go:242-261` renders `err.Error()` into the page; aerion's `Message string // safe to display` is the shape |
| [05](issues/05-toast-with-undo.md) | Toast-with-undo for trash, spam and move | task | the one "we don't have it" the verification confirmed; parameters and toast shape are borrowed, not invented |
| [06](issues/06-dialog-guard-primitive.md) | Dialog guard primitive | task | we gate keys with `isTyping()` only; an open-dialog counter gates keys *and* background reloads |
| [07](issues/07-responsive-pane-degradation.md) | Responsive pane degradation | research → likely task | aerion's overlay + scrim + back is the biggest transferable idea and the only one that is CSS-only; our narrow behaviour is unexamined |
| [08](issues/08-per-message-sync-failures.md) | Per-message sync failure bookkeeping | research | one bad message must not stall a mailbox; aerion's `header_recovery.go` / `body_failed` / `UnsafeContent` is a durability decision our coordinator does not cover |
| [09](issues/09-schema-newer-gate.md) | Schema-newer-than-binary gate | task | our migration runner has no upper bound, so a rolled-back binary runs against a newer schema; aerion refuses to start |
| [10](issues/10-pool-and-log-level-policies.md) | Pool tuning by account count, and a written log-level policy | task | our pgx pool is a boot-time constant and our `slog` levels are ad hoc; both are decisions aerion wrote down |

## Status convention

Each ticket carries `**Status:** open` and moves to `**Status:** resolved` when its
acceptance criteria and the Go gate pass under an independent `reviewer` pass, per
`AGENTS.md`'s working agreements. `**Type:** research` tickets resolve with a written
finding plus, where the finding warrants it, a follow-up task ticket; they are not
expected to land production code. Findings are recorded in the ticket's `## Comments`
(existing house style — see `.scratch/webmail-v1.10/issues/01-page-shell-grammar.md`),
not in a separate file, unless a ticket says otherwise.

## Provenance of the numbers

Aerion figures are `stat` bytes / `wc -l` from the clones at HEAD `7f50a62`; nothing on
either side was built or executed (a fresh aerion clone cannot typecheck here — no
GTK/WebKit dev libs, no `frontend/dist`). Our figures were re-read in this working tree
and are reproducible today. Where a claim needs the clone, `report.md` §"Residual
unknowns" says so and names the commit to re-clone.
