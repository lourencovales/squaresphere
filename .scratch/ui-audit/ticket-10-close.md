# Ticket 10 — close-out of the three one-loop fixes, resolution and checkpoint commit

Scope: the three fixes both closure reviews prescribed and nothing else. Every item either closure
review marked CLOSED was left as reviewed: the route table and its pinned count, the `/help` and
`.error` title rules, the per-route field scan, the `:root` inventory, the reverse loops, the honesty
comment. Files read: `review-ticket-10-closure-rigor.md`,
`review-ticket-10-closure-adversarial.md`, `internal/server/page_shell_css_test.go`,
`internal/server/compose_css_test.go`, `static/app.css` (compose section, `.htmx-indicator`),
`templates/partials/error.html`.

## The three fixes

**1. Fail-open: a combined spelling evaded the reserved-slot pin** — `compose_css_test.go`.
`declaredVerticalMargin` returned the first spelling it found in candidate order, so a child rule
stating `margin: 0; margin-top: var(--space-1)` resolved to `("margin", "0")` and passed while CSS
gave the element a top margin. Replaced by `declaredVerticalMargins`, which collects every vertical
margin the block states (over the new `declaredValues` in `page_shell_css_test.go`, so a property the
block states twice is read twice too), and `nonzeroVerticalMargins`, which the child loop and its
failure message now read. Probe: the child below added to the compose section —

```
#compose-status .error {
  margin: 0;
  margin-top: var(--space-1);
}
```

— printed

```
--- FAIL: TestAppCSSComposeReservedSlotsPinTheirChildren (0.00s)
    compose_css_test.go:196: "#compose-status .error" gives a child of a reserved slot the vertical margin margin-top: "var(--space-1)", which grows the slot:
        margin: 0;
          margin-top: var(--space-1);
```

Restored; the sheet reads as before.

**2. Fail-closed: `margin: 0 auto` false-failed** — `compose_css_test.go`. The check demanded the
value be the bare `"0"`. `verticalMargin.verticalSides` now expands the shorthand as CSS does (one
value is all four sides, two are vertical then horizontal, three put the second on the inline axis,
four run top/right/bottom/left) and reports the top and bottom values with whether the declaration
states each; the reset keeps its narrower question in `zeroesWholeVerticalMargin` (every stated
vertical margin covers both sides with zero — a lone `margin-top: 0` is still not a reset). Probes,
each added to the compose section and run on its own:

- `#compose-status .saved { margin: 0 auto }` and `#compose-status .notice { margin: 0 auto 0 auto }`
  → **pass**: `ok git.assilvestrar.club/lourenco/webmail/internal/server 0.010s`.
- `margin: 0 0 var(--space-1)` and `margin: auto` → **fail**:

```
--- FAIL: TestAppCSSComposeReservedSlotsPinTheirChildren (0.00s)
    compose_css_test.go:196: "#compose-status .notice" gives a child of a reserved slot the vertical margin margin: "auto", which grows the slot:
        margin: auto;
    compose_css_test.go:196: "#compose-status .saved" gives a child of a reserved slot the vertical margin margin: "0 0 var(--space-1)", which grows the slot:
        margin: 0 0 var(--space-1);
```

Restored. `margin: auto` still fails, so the loosening stops exactly where the brief said it must. A
value whose own parts hold spaces (a `calc`) is read as its space-separated parts and therefore fails
closed; that is stated in `verticalSides`'s comment rather than left for a reader to discover.

**3. The second-`<h1>` guard was skipped for the `error` row** — `page_shell_css_test.go`.
`strings.Cut(r.heading, " ")` on `<h1>Something went wrong</h1>` yields `<h1>Something`, so the
element-count check did nothing for that route. The level is now read by `headingTag`, a prefix test
for `<h1 ` / `<h1>`. Probe: a second `<h1>Or maybe not</h1>` injected into `error.html` —

```
--- FAIL: TestEveryRouteRendersTheShellPrimitives (0.01s)
    --- FAIL: TestEveryRouteRendersTheShellPrimitives/error (0.00s)
        page_shell_css_test.go:911: error renders 2 <h1> elements, want exactly one: a page has one top-level heading, and a second one titles the page twice without appearing in the table
```

Restored. The guard now runs for **every `<h1>` row**: injecting the same second `<h1>` into each of
`login`, `mail`, `search-page`, `calendar`, `settings`, `contacts`, `filters`, `help` and `error` in
turn fired the identical message once per template, all nine. The tenth row, `compose`, declares
`<h2 id="compose-title">` — a sub-view of the mailbox — and is excluded by the documented design, not
by accident; `TestHeadingTagReadsEveryDeclaredHeading` pins that split (nine rows `<h1`, compose `""`)
and is the standing regression guard for the fix, since the red probe needed a template edit.

**Kept as tests, not only as probes.** `TestDeclaredVerticalMarginsReadEverySpelling`
(`compose_css_test.go`) runs nine cases in both directions — bare zero, `0 auto`, `0 auto 0 auto`,
`margin-block: 0`, non-zero bottom, `auto`, the combined spelling, a one-sided reset, no margin — so
the fail-open and the false-fail are both pinned without a stylesheet edit.
`TestHeadingTagReadsEveryDeclaredHeading` (`page_shell_css_test.go`) pins the error row's
attributeless heading against the route table.

## Journey

| Artifact | Verdict |
|---|---|
| `ticket-10-pass.md` | CHANGES REQUESTED |
| `ticket-10-followup.md` | the fix pass |
| `review-ticket-10-rigor.md` | CHANGES REQUESTED |
| `review-ticket-10-adversarial.md` | CHANGES REQUESTED |
| `review-ticket-10-closure-rigor.md` | **APPROVE WITH FIXES** |
| `review-ticket-10-closure-adversarial.md` | **APPROVE WITH FIXES** |
| this artifact | the three fixes above landed, ticket resolved, one commit |

## Gate (in the prescribed order; the root run expunges test1's INBOX, so it is followed by a re-seed)

| Command | Exit |
|---|---|
| `go test -count=1 ./internal/server/` | 0 |
| `gofmt -l .` | 0 (no files listed) |
| `CGO_ENABLED=0 go build ./...` | 0 |
| `go vet ./...` | 0 |
| `go test -count=1 ./...` (includes `tests/integration`, 48.7s) | 0 |

Immediately after: `scripts/seed-mail.sh test1` → `test1: appended 50 fixture messages`; IMAP
implicit-TLS `SELECT INBOX` → `OK MESSAGES 50` (non-zero). `/mail` was not curled.

## Commit

Staged by explicit pathspec: the two test files, `static/app.css`, the ticket file and the ticket-10
review/pass artifacts. Not staged: every `.png`, `tools/browser-smoke/shots`, `shots/`, and this
artifact. No push, tag, amend, rebase, reset or stash; `:8080` untouched.

## Known defect in the committed record

The close-out block in `.scratch/webmail-v1.10/issues/10-positive-structural-gate.md` is dated
"2026-10-06"; the host clock reads **2026-11-19** (`date -u +%F`). The date was written before the
clock was checked, and the commit was made with it. Amending is outside this run's remit (no amend,
no rebase, one commit), so it is recorded here rather than silently corrected: a follow-up may
amend the date in the ticket comment, or a later commit may. Nothing else in the block is affected —
the exit codes, the IMAP count and the artifacts named are the ones measured in this run.
