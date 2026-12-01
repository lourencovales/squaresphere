# 14: A Sieve script name reaches a protocol line with an embedded line break

**Status:** resolved
**Type:** task
**Lane:** C — audit lane 3 (mail-security) finding 4.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 14 (should fix)
**Blocked by:** (none)

## Brief

`quote` (`internal/managesieve/client.go:833`) escapes only backslash and double
quote, and `PutScript`, `SetActive` and `DeleteScript` (`client.go:416`) pass it
a script name taken from the form. A name holding a line break therefore emits
extra command lines and desynchronises the Sieve stream. The connection is
cached per account and reused (`internal/managesieve/manager.go:74-97`), so the
desync can poison a later request, not only the current one. The same package
already rejects CR/LF for generated rules (`internal/managesieve/build.go:76-83`),
so the two quoting paths disagree.

**The problem is narrower than the report states.** `internal/server/filters.go:163`
already applies `strings.TrimSpace` to the submitted name, so a **leading or
trailing** line break is stripped before the client ever sees it. What survives
is an **embedded** CR/LF (or NUL) — `"a\r\nb"` — which `TrimSpace` leaves intact
and which is the only shape that breaks framing. The ticket fixes that shape;
it does not claim the client receives untrimmed names from this handler.

## Reproduce first

`TestScriptNameWithAnEmbeddedLineBreakIsRejected` in
`internal/managesieve/client_test.go`: a fake connection is given
`name = "a\r\nb"` through `PutScript`, `SetActive` and `DeleteScript`, and the
test asserts the command is refused and nothing is written to the stream. A
companion case in `internal/server/filters_internal_test.go` posts the same name
through the handler. At HEAD the client emits a two-line command.

## Acceptance

- CR, LF and NUL in a script name are rejected before the command line is built,
  at the top of `PutScript`, `SetActive` and `DeleteScript` — one check, in one
  place, mirroring `internal/managesieve/build.go`'s existing rejection. The
  rejection returns an error the caller can surface; it does not silently
  rewrite the name.
- The handler turns that refusal into the filters page's normal error branch
  with a sentence a user can act on, and the submitted content is kept, as the
  handler already does for other failures.
- Leading and trailing whitespace keeps behaving as it does today (trimmed by
  the handler), asserted in the same table so the narrower rule is visible in
  the test, not only in the ticket.
- A shared connection is not left desynced after a refusal: the test asserts the
  cached manager connection is either untouched or discarded, and a following
  successful save on the same account works.
- `go test ./internal/managesieve/ ./internal/server/` green.

## Files likely touched

`internal/managesieve/client.go`, `internal/managesieve/client_test.go`,
`internal/server/filters.go`, `internal/server/filters_internal_test.go`.

## Resolution

**Merged:** `fdfb1ed` (`merge v1.11-lane-c`); `89c90a1`.

**Pinning test:** `TestScriptNameWithAnEmbeddedLineBreakIsRejected`
(`internal/managesieve/client_test.go`) — `a\r\nb`, `a\rb`, `a\nb` and
`a\x00b` through `PutScript`, `SetActive` and `DeleteScript`, followed by a save
on the same connection that must still work, which is what proves the framing was
not desynchronised. `TestFilterSaveRejectsAnEmbeddedLineBreakInTheName`
(`internal/server/filters_internal_test.go`) pins the handler half.

**Review:** lane C verdict **OK with notes**; no finding against this ticket.

**Scope as narrowed:** an embedded break is rejected (`checkScriptName`, before
any byte is written); leading and trailing whitespace is still trimmed by the
handler, and the ticket never claimed otherwise.
