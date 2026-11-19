# Ticket 05 — review-findings follow-up (worker pass 2)

Scope: Angle A's P1 + three P2s, Angle B's two P2s. Records, comments, and one
added assertion. No track list, glyph mechanism, separator, desktop rule, template,
or JS was changed. Ticket `**Status:**` left `open`. No commit, no stash.

## What landed

| item | finding | where it landed |
| --- | --- | --- |
| 1 | **P1 (A)** — `title`-on-touch claim false | `.scratch/ui-audit/ticket-05-pass.md` (appended "Correction — worker follow-up", the pass-1 line left standing as the record of what we believed) and `.scratch/webmail-v1.10/issues/05-row-legibility-phone.md` `## Comments` → Pass 2 item 1 |
| 2 | **P2 (A)** — 88px both-glyph lane unasserted | `internal/server/messages_row_phone_css_test.go`: `minSubjectBoth: 88` on `.message-rows[data-bulk] .message-row`, `t.Errorf` in the same style as `minSubject` |
| 3 | **P2 (A+B)** — raggedness magnitude | ticket `## Comments` ADR-consequence paragraph now reads 16px flag-only / **36px (2.25rem) worst case**, drift 0 / 16 / 36px; backlog line added in Pass 2 |
| 4 | **P2 (A)** — stale doc comment | `internal/server/messages_row_internal_test.go`, `TestMessageListRowsRenderFlagAndAttachmentAsGlyphs` |
| 5 | **P2 (B)** — CSS comment inaccuracy | `static/app.css` — the 48rem `.message-row` comment block (~line 2011) and the `.message-row .message-glyphs` phone comment (~line 2040) |
| 6 | **P2 (B)** — report only | no action; covered by the backlog line |

Corrected record for item 1, verbatim:

> recovery is hover-only; on touch the sender is recoverable by opening the row —
> the row link opens the reader, where the full sender shows.

Backlog line, verbatim (ticket `## Comments`, Pass 2):

> Row glyphs cost the subject its fixed origin at phone width (0 / 16 / 36px
> drift) and the selection column spends 28px on every row. Two levers, either of
> which buys back the space: (a) hide the always-on 28px selection column at phone
> width, which would pay for a fixed glyph lane; (b) move the glyphs to a trailing
> position (after the time lane) so they stop affecting the subject's origin.

## Red probe for the new floor — actually run

The bulk sender track was temporarily widened `minmax(0, 5.5rem)` →
`minmax(0, 6rem)` in `static/app.css` (16px taken off the subject lane), then:

```
--- FAIL: TestAppCSSPhoneRowGivesTheSubjectTheWidestLane (0.00s)
    messages_row_phone_css_test.go:207: .message-rows[data-bulk] .message-row tracks at ≤48rem = "1.75rem 1rem minmax(0, 6rem) auto minmax(0, 1fr) 4.5rem", want "1.75rem 1rem minmax(0, 5.5rem) auto minmax(0, 1fr) 4.5rem"
    messages_row_phone_css_test.go:254: .message-rows[data-bulk] .message-row at 348px: subject 116px with no glyph, 80px with both
    messages_row_phone_css_test.go:256: .message-rows[data-bulk] .message-row at 348px leaves the subject 116px on a row with no state glyph, under the 120px the phone row owes it
    messages_row_phone_css_test.go:260: .message-rows[data-bulk] .message-row at 348px leaves the subject 80px on a row carrying both a flag and an attachment, under the 88px it holds today; the glyph cell may not grow at the subject's expense
FAIL	git.assilvestrar.club/lourenco/webmail/internal/server	0.010s
exit 1
```

Line 260 is the new assertion and it is the only check that covers the shrunken
both-glyph lane specifically. The sheet was restored from a byte copy
(`cp` backup), line 2027 re-verified as `minmax(0, 5.5rem)`, and the test re-ran
green. Green value logged on the restored sheet:

```
.message-row at 348px: subject 156px with no glyph, 120px with both
.message-rows[data-bulk] .message-row at 348px: subject 124px with no glyph, 88px with both
.search-results .message-row at 348px: subject 148px with no glyph, 112px with both
```

## Gate — exit codes, each run separately, after all edits

| command | exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | **0** |
| `gofmt -l .` | **0** (no files listed) |
| `CGO_ENABLED=0 go build ./...` | **0** |
| `go vet ./...` | **0** |
| `go test -count=1 ./...` (incl. `tests/integration`, 48.8s) | **0** |

Immediately after: `scripts/seed-mail.sh test1` → "test1: appended 50 fixture
messages"; IMAP `SELECT INBOX` → **50** messages (non-zero; `curl /mail` not used).

## Not done / residual

- The 88px floor pins today's truth; it does not fix the fact that 88px is below
  the 96px lane the audit called unreadable. That is the backlog item.
- The raggedness was not mitigated (no `min-width` on the glyph cell) — per
  instruction, that would re-spend the width this ticket won.
- The `## Design` bullet "a row with no glyphs spends nothing on them" carries the
  same imprecision as the CSS comments; left unedited because it is the approved
  contract text, and flagged in the ticket's Pass 2 comment instead.
