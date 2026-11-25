# Ticket 07 — follow-up pass: closing the two review findings

Scope: `review-ticket-07-css.md` (Angle B, CHANGES REQUESTED: 1 P1 + 2 P2) and
`review-ticket-07-templates.md` (Angle A, Finding 1: the unverified "the footer
does not move" claim). Ticket status left `open` for the reviewer; no commit.

## Findings and where they landed

### 1. P1 — the reserved status track was defeated by paragraph margins

Both reviews found the same defect. Angle B, Finding 1: `#compose-status` sets
`min-height: var(--control-height); margin: 0`, but htmx innerHTML-swaps
`<p class="error">` / `<p class="saved">` into it (`templates/partials/compose.html:91`)
and no rule reset those paragraphs' UA margins — only `.page > p`
(`app.css:1587`) and `.login .error` (`app.css:332`) cancel paragraph margins
anywhere in the sheet. Angle A, Finding 1 is the same defect stated as an
unverified claim in the ticket's own Design sentence ("the actions row and the
footer do not move").

**Landed** in `static/app.css`, immediately under the `#compose-status` rule:

```css
/* The slot is reserved only if everything that can land inside it is margin-free.
 * htmx swaps `<p class="error">`/`<p class="saved">` into #compose-status, and a
 * paragraph's UA margins (1em, 15px here) collapse through the borderless slot:
 * measured, they push the slot down 15px and grow the page by as much — enough
 * to move what sits below it, which is the shift the reserved track exists to
 * prevent. Nothing is swapped into #compose-uploading (it is the indicator line
 * itself, whose `.htmx-indicator` rule already states `margin: 0`). */
#compose-status > * {
  margin: 0;
}
```

The `#compose-status` rule's own comment now also says why its `margin: 0` is
not sufficient on its own (no border, no padding → child margins collapse
through it).

**The other slot, checked:** nothing can land inside `#compose-uploading`. It is
the indicator paragraph itself (`compose.html:74`), carries `class="htmx-indicator"`
and no `hx-target` points at it (both form submissions target `#compose-status`),
and ticket 06's `.htmx-indicator` rule (`app.css:1394`) already states
`margin: 0`. So it needed no reset; no dead rule was added for it. `#compose-draft`
is swapped whole and sits above the form (`app.css` composition comment), so it
was never a reserved slot and is out of scope.

### 2. P1 pin — the reset cannot be silently undone

New test `TestAppCSSComposeReservedSlotsPinTheirChildren` in
`internal/server/compose_css_test.go`, plus a small helper
`composeSectionRules` that returns the compose section's rules as
selector → declarations (comments stripped, the width query's inner rules
unwrapped):

- the `#compose-status > *` reset must exist and state `margin: 0`;
- any rule in the compose section whose selector reaches into `#compose-status`
  or `#compose-uploading` must state `margin: 0` — a future
  `#compose-status > p { margin-top: … }` fails;
- `.htmx-indicator` must still state `margin: 0` (the uploading line's own
  paragraph margin comes off that idiom).

`TestAppCSSComposeFileControlIsAControl` was **not** weakened: its `border: 0`,
`background: none`, `padding: 0`, `color: var(--text)` assertions and the two
48rem rules are byte-identical to the reviewed version.

**Red probes** (CSS reverted / a probe rule added, test run, tree restored from
a copy; `go test ./internal/server/ -run TestAppCSSComposeReservedSlotsPinTheirChildren`):

| Probe | Output |
| --- | --- |
| reset rule removed | `compose_css_test.go:178: app.css has no "#compose-status > *" rule; a swapped-in paragraph would grow the reserved status track` — FAIL |
| `#compose-status > .saved { margin-top: var(--space-1); margin-bottom: var(--space-1) }` added next to the reset | `compose_css_test.go:188: "#compose-status > .saved" gives a child of a reserved slot a margin, which grows the slot` — FAIL |
| restored | `ok git.assilvestrar.club/lourenco/webmail/internal/server 0.297s` |

### 3. P2 — phone calc resolves to 46px; kept, comment corrected

`calc(var(--control-height-touch) - 2 * var(--space-1))` stays as it is. The
comment above the `.compose-file-control` 48rem rule now reads:

> The row resolves to 46px, not 44px: the chip's `calc(44px - 2 * 4px)` = 36px
> rides on the input's own 8px padding and 2px border, so the calc subtracts the
> padding but not the border. It stays 46px — token-derived, and above the 44px
> touch floor — rather than gaining a literal 2px to force the scale step.

No literal `2px` was introduced and no declaration changed. Tokens involved:
`--control-height-touch` 44px, `--space-1` 4px, the control's own
`padding: var(--space-1)` (8px vertical) and `border: 1px solid` (2px).

### 4. P2 — stale comment corrected to match the declaration

The outer comment (`app.css:3104`) said the cancellations "leave it as the
accent-coloured action text that opens the picker", while the rule sets
`color: var(--text)` and the inner comment explicitly refuses the accent.
**Choice: fix the comment, keep the declaration** — body ink is forced by the
palette (the accent on this field's `--surface-muted` fill measures 4.15:1,
under AA for body-sized text) and the inner comment already records it. The
outer comment now says "body-ink action text". No colour declaration changed.

## Re-measured: "Save draft"/"Send" y with and without the status text

Method: the current tree built to `/tmp/webmail-t07fix` and served on `:8082`
(`WEBMAIL_CONFIG=/tmp/webmail-8082.toml`, credentials sourced from
`/home/claude/webmail-dev/dev.env`), driven by a throwaway chromedp probe at
`/tmp/t07probe` (outside the repo, nested-module deps copied from
`tools/browser-smoke`; **the repo's `tools/browser-smoke/**` was not edited**).
The probe logs in through the real login form, opens `/compose`, and reads
`getBoundingClientRect()` for the two buttons, `#compose-status` and the
document, in three states. 1440×900, light scheme, `1920`-wide window emulated
to 1440×900.

**The trigger is synthesised.** A real in-flight htmx request cannot be forced
from this harness. Each "present" state is the real served `/compose` page with
`class="htmx-request"` added to the form (which makes the existing
`.htmx-indicator` "Sending…" line visible, visible in the captures) and one
paragraph injected into `#compose-status` — `<p class="saved">Draft saved.</p>`
or `<p class="error" role="alert">That draft could not be saved.</p>`. Real CSS,
real DOM, fabricated trigger. No scaffold is left in the tree: no forced class
in any template (`grep -rn htmx-request templates/` → no match), no debug hook,
`static/compose.js` untouched, probe source outside the repo.

| State | Save draft y | Send y | `#compose-status` | Child margins | Document height | Image (`/tmp/t07fix/`) |
| --- | --- | --- | --- | --- | --- | --- |
| idle (`htmx-indicator` hidden) | 1083.73 | 1083.73 | top 1119.73, h 36 | — | 1262 | `compose-1440-idle.png` |
| `<p class="saved">` + `htmx-request` | 1083.73 | 1083.73 | top 1119.73, h 36 | 0px / 0px | 1262 | `compose-1440-saved.png` |
| `<p class="error">` + `htmx-request` | 1083.73 | 1083.73 | top 1119.73, h 36 | 0px / 0px | 1262 | `compose-1440-error.png` |

**Delta: 0.00px on "Save draft", 0.00px on "Send"; the slot's box and the
document height are identical in all three states.** Both buttons' boxes are
36px tall (top 1083.73, bottom 1119.73), the status slot is the reserved 36px
(top 1119.73, bottom 1155.73), and the injected paragraph reports
`marginTop: 0px / marginBottom: 0px` — the reset is what makes that true.

Note on the footer: `.app-footer` is a fixed bottom bar (`top` 823.03 in every
state), so its `top` cannot move whatever the flow does. Document height is the
honest measure of the shift the ticket's Design sentence is about, and it is
1262 in all three states.

### Control: the same probe against the pre-fix build

To show the claim is not vacuous, the identical probe ran against a build of the
same tree with only the new reset removed (`/tmp/webmail-t07pre`, served on
`:8083`):

| State | Save draft / Send y | `#compose-status` top | Child margins | Document height | Image (`/tmp/t07prefix/`) |
| --- | --- | --- | --- | --- | --- |
| idle | 1083.73 / 1083.73 | 1119.73 | — | 1262 | `prefix-1440-idle.png` |
| `<p class="saved">` + `htmx-request` | 1083.73 / 1083.73 | **1134.73** | 15px / 15px | **1277** | `prefix-1440-saved.png` |
| `<p class="error">` + `htmx-request` | 1083.73 / 1083.73 | **1134.73** | 15px / 15px | **1277** | `prefix-1440-error.png` |

So without the reset the paragraph pushes the slot down 15px and grows the page
by 15px, and with it nothing moves. Angle B's "~68px footprint" estimate is
directionally right but the measured shift is **15px, not ~32px**: margin
collapsing moves one of the two 15px margins into the slot's parent instead of
adding both inside the box. Reported as measured, not adjusted. (This also
qualifies the pass-1 actions-row measurement: the buttons sit above the slot, so
their Δ 0px was already true pre-fix; the shift showed up below the form.)

## Gate

Order as instructed (root `go test ./...` expunges test1's INBOX):

| Step | Exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | **0** |
| `gofmt -l .` (no output) | **0** |
| `CGO_ENABLED=0 go build ./...` | **0** |
| `go vet ./...` | **0** |
| `go test -count=1 ./...` (incl. `tests/integration`, 48.9s) | **0** |

Immediately after: `scripts/seed-mail.sh test1` → "test1: appended 50 fixture
messages"; IMAP `SELECT INBOX` → **MESSAGES 50**.

## NOT MEASURED

- The real in-flight htmx request and a real server-produced saved/error
  response; only the synthesised state pair above (real CSS, real DOM,
  fabricated trigger).
- Hover and focus states.
- Phone-width re-measure of the status slot (the fix is selector-level and
  applies at every width; only 1440×900 was re-measured).
- The attachment row's 46px at 390px was re-derived from the tokens, not
  re-captured in this pass; pass 1's measurement stands.

## Left alone on purpose

- Angle B's Finding 4 (the `.compose > .section-back` rule restating the
  calendar rule's body instead of extending its selector list) is not one of the
  two P2s this pass was scoped to; it is untouched.
- Angle A's Finding 2 (the placement override is unpinned by a CSS test) is
  likewise out of scope here.

## Files changed by this pass

- `static/app.css` — `#compose-status > *` reset + comment corrections (status
  slot, attachment-control comment, phone 46px comment).
- `internal/server/compose_css_test.go` — `TestAppCSSComposeReservedSlotsPinTheirChildren`
  and the `composeSectionRules` helper.
- `.scratch/webmail-v1.10/issues/07-compose-completion.md` — Pass 2 comment.
