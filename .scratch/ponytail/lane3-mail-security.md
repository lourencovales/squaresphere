# Lane 3 — mail/sanitize/compose/calendar/addressbook: correctness, load, speed, lean

Read-only audit of `internal/mailparse`, `internal/sanitize`, `internal/compose`,
`internal/smtp`, `internal/managesieve`, `internal/addressbook`,
`internal/calendar`, plus the parts of `internal/imap` and `internal/server` that
call them. Started from `.scratch/aerion-lessons/sanitization-security-review.md`
(its P1s are fixed in HEAD: x/net is v0.63.0, `QuoteBody` sanitizes quotes,
`data:` is gone from the frame CSP). Everything below is what that review did not
cover, or a hole it missed.

Numbers in this report were measured on this VM by copying `internal/sanitize`
plus `rrule-go`/`go-vcard` into `/tmp` scratch programs (`go 1.27.1`, no repo
file was modified). Package tests all pass at HEAD:
`go test ./internal/mailparse ./internal/sanitize ./internal/compose ./internal/calendar ./internal/addressbook ./internal/smtp ./internal/managesieve` → ok (7/7).

Ranked by severity: correct → safe → tested → fast → lean.

---

## 1. A text attachment with a filename is silently dropped — neither body nor attachment — and the reader cannot download it

**What.** `internal/mailparse/walk.go:146`

```go
inline := disposition == "inline" || (disposition != "attachment" && strings.HasPrefix(mediaType, "text/"))
```

A `text/plain` (or `text/html`) part is called "inline" whenever its
`Content-Disposition` is absent or `inline` — even when it carries
`name=`/`filename=`. An inline text part becomes the *body*, and only the first
`text/plain` and first `text/html` survive (`walkResult.merge`, walk.go:68-86).
So a second named text part is thrown away: it is not the body (first-wins) and
not an attachment (it took the body branch). `internal/imap/open.go:256` has the
same rule (`if (mediaType == "text/plain" || mediaType == "text/html") && !disp=="attachment" { return true // inline body text`), so the production open path drops it too.

Verified with a probe (`mailparse.Parse` on the raw message):

| message | result |
| --- | --- |
| `multipart/mixed`: `text/plain` body + `text/plain; name="log.txt"` (no disposition) | `plain="body here"`, `Attachments=[]` |
| `multipart/mixed`: `text/plain` body + `text/plain; name=… Content-Disposition: inline; filename="log.txt"` | `plain="body here"`, `Attachments=[]` |
| same but `Content-Disposition: attachment; filename="log.txt"` | `Attachments=[[2]/"log.txt"/text/plain]` ✓ |

**Problem.** The file vanishes from the UI: no attachment row, no download link,
no "truncated/omitted" marker. `text/plain; name="x.txt"` with no disposition is
a common shape (older Outlook and several list mailers do exactly this), and a
`.txt`/`.log`/`.csv` attachment is exactly the kind of thing the reader sends
themselves. Data loss on open, unrecoverable from the webmail.

**Fix (small).** Treat a *named* text part as an attachment: `named := params["filename"] != "" || params["name"] != ""` (from the parsed dispositions) and require `!named` for the inline body branch. Mirror the same predicate in `imap/open.go:256`. e.g.

```go
named := filenameOf(header) != ""
inline := !named && (disposition == "inline" || (disposition != "attachment" && strings.HasPrefix(mediaType, "text/")))
```

Add the two probe cases above as table tests in `mailparse/mime_test.go` and
`imap/part_test.go`. (Fixing #8 first, one shared classifier, gets both sides in
one edit.)

**If we skip.** Messages that carry a text file as a second plain part show an
empty attachment list forever; the user's only workaround is a different mail
client. Nothing is logged, so it looks like the sender forgot to attach.

---

## 2. `SelfDarkStyling` runs three regular expressions over the whole raw HTML on **every** open, including render-cache hits: 45 ms per 715 KB, ~140 ms per 2 MB

**What.** `internal/sanitize/selfdark.go:20,24,27` (three `regexp.MustCompile`
patterns), called at `internal/server/message.go:660` —
`selfDark := sanitize.SelfDarkStyling(args.HTML)` — which sits *after*
`s.renderCached(...)`, i.e. outside the cache, on every single message open.
`args.HTML` is the raw part, capped only by `DefaultMaxPartBytes` = 1 MiB.

Measured here (single core, `time.Now()` around the call):

| body | `SelfDarkStyling` | `strings.ToLower` + `strings.Contains` scan |
| --- | --- | --- |
| 715 KB | **45 ms** | 1.5 ms |
| 2.1 MB | **138 ms** | 4.7 ms |

Scaling is linear (3× bytes → 3× time), so it is not catastrophic
backtracking — Go's `regexp` is RE2 — it is simply ~30× more expensive per byte
than a lowercased substring scan, and it is paid again on every open of the same
message. Combined with finding #3, a 715 KB mail costs ~70 ms of CPU per open
even when the sanitized body is fully cached; the cached case is supposed to be
"~20ns and allocates nothing" (`docs/benchmarks.md:35`).

**Problem.** The message-open path has a per-open cost proportional to the raw
body size that the cache does not cover, and it is dominated by a *hint
detector*.

**Fix (smallest, prefer deletion of the work, not the code).** The answer is a
function of the body alone, so store it in the render cache entry: add
`SelfDark bool` to `sanitize.RenderEntry` (`sanitize/cache.go:20`) and set it in
`Render`/`renderCached` on the miss path; the server then reads it from the
entry instead of calling `SelfDarkStyling` per open. If you would rather not
touch the cache type, replace the three regexes with one pass:
`lower := strings.ToLower(doc)` then `strings.Contains` on the (case-folded)
tokens plus a whitespace-tolerant scan — measured 30× faster, and it deletes a
`regexp` dependency from a hot path.

**If we skip.** Every open of a large HTML message burns 45–140 ms of one core
before the first byte; a 100-message folder browsed quickly will queue. On a
shared host this is the difference between noticeable and not.

---

## 3. `MessageDocument` re-parses and re-renders the entire body on every open, outside the render cache: 23 ms per 715 KB

**What.** `internal/server/message.go:663` calls `sanitize.MessageDocument(body, …)`
on the already-cached `body`. `MessageDocument` (`internal/sanitize/render.go:96-117`)
then runs `xhtml.Parse` over the whole body, three full-tree walks
(`rewriteExternalLinks`, `markDarkMail`, and two `frameHead` walks), and
`html.Render`. Nothing about the result is cached, although its inputs are
`body` (cached) + `origin` + `policy` + `DarkFilter` + `Back`.

Measured: 715 KB → **23 ms**; 2.1 MB → **68 ms**. (Same order as the sanitize
pass itself at these sizes.)

**Problem.** Two of the three per-open costs on the message path are outside the
cache; only the most expensive one (the bluemonday pass) is inside it. The
recorded benchmark `BenchmarkMessageOpen` (`docs/benchmarks.md:237`, 0.28 ms)
cannot see this because it opens a ~1.6 KB message.

**Fix (small).** Cache the frame document: extend the render cache key with
`\x00dark=<bool>\x00back=<path>` (both already known at that point, both cheap
and bounded) and store the finished `SRCDoc` string as a second entry, or widen
`RenderEntry` with a `Frame string` field. The `LeavePath` rewrite already lives
in `MessageDocument`, and `Back` is the message's own URL, so the key space is
per-message and bounded — the LRU eviction story does not change.

**If we skip.** Every open pays a full parse+serialize of up to 1 MiB of HTML
for a document that changed at most when the dark toggle flipped.

---

## 4. ManageSieve script name is quoted into a protocol command without a CR/LF check — line injection into the cached per-account connection

**What.** `internal/managesieve/client.go:833`

```go
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
```

and its use at `client.go:416` `PutScript` (`"PUTSCRIPT "+quote(name)`), plus
`SetActive`/`DeleteScript`. `name` is the free-form form field
`r.FormValue("name")` (`internal/server/filters.go:163`). A CR/LF in it is *not*
stripped, so `PUTSCRIPT "x\r\nDELETE \"y" {12+}` emits an extra command line. The
same package already guards this class for generated rules:
`internal/managesieve/build.go:76-83` rejects CR/LF in every builder value.

**Problem.** A name with a line break desynchronises the ManageSieve protocol
stream. The connection is cached per account in `Manager` (`manager.go:74-97`)
and reused after `NOOP`, so the desync can poison a *later* request in the same
session, not just the current one. Only the authenticated user can trigger it,
so it is self-inflicted — but it is the same "value reaches a line protocol
unfiltered" bug the rest of the tree deliberately closes, and the two places
that quote values disagree.

**Fix (smallest).** Reject CR/LF/NUL in `quote`'s input (return `""`/error) or at
the top of `PutScript`/`SetActive`/`DeleteScript`, mirroring `build.go`. Add one
table test with `name = "a\r\nb"`.

**If we skip.** A stray paste into the script-name box leaves the account's
shared Sieve connection desynced until the next reconnect; the next filter save
fails with a confusing server error.

---

## 5. vCard: any contact edit destroys every ADR but the first (`SetAddress` replaces the whole property)

**What.** `internal/addressbook/addressbook.go:417` `writeAddress` builds one
`*vcard.Address` from the form (+ preserved PO box/extended from
`card.Address()`, which is the *preferred*, i.e. first, ADR) and calls
`card.SetAddress(next)`. go-vcard v0.1.0 implements `SetAddress` as
`c.Set(FieldAddress, …)` → `Set` **replaces all instances** of the field.
Verified against the library:

```
before: ADR{TYPE=home}, ADR{TYPE=work}   (Address() → "1 Home St")
after SetAddress(edited): 1 ADR   →  ADR: ;;9 Edited;Town;;11111;US   map[TYPE:[home]]
```

**Problem.** A contact with a home and a work address loses one of them on the
first edit made in this webmail — including an edit that only adds a note. That
contradicts the stated contract at `addressbook.go:66-72` ("an edit must neither
show nor drop them") and it is silent: the PUT is a whole-resource replacement,
so the server copy is gone. Related, smaller: a card whose five form fields are
all blanked keeps an ADR with empty components (there is no way to delete an
address), and two TEL entries with the same number both inherit the *first*
matching entry's TYPE (`phoneParams`, `addressbook.go:458`), collapsing
`TEL;TYPE=cell` + `TEL;TYPE=work` onto one type when the numbers are equal.

**Fix (small).** Edit the preferred ADR in place instead of replacing the
property — the same technique `calendar/reply.go:18` `ApplyAttendeePartStat`
already uses for ATTENDEE:

```go
if fields := card[vcard.FieldAddress]; len(fields) > 0 {
    fields[0] = next.field()  // keep Params from the existing field
} else if !address.IsEmpty() || next.PostOfficeBox != "" || next.ExtendedAddress != "" {
    card.SetAddress(next)
}
```

…and delete the field when the form and the preserved parts are all empty. Test:
round-trip a card with two ADRs through `contactFromObject` → `cardFromContact`
and assert both survive.

**If we skip.** Contacts silently lose data on edit; the user blames Radicale.

---

## 6. `SelfDarkStyling` matches `color-scheme: dark` in prose and comments, so a message that merely *mentions* dark mode loses the dark transform

**What.** `internal/sanitize/selfdark.go:24`
`(?i)color-scheme\s*:\s*dark` is matched against the whole raw body with no
regard for HTML structure. A newsletter whose text says "add `color-scheme: dark`
to your stylesheet", or whose comment says it, matches.

**Problem.** False positive → `view.DarkFilter` is false → the message renders
without the reader's dark styling, in a light frame, with no way to tell why
(the per-message toggle exists, but the user sees a light message and a toggle
that says "dark"). The detector's own doc calls the answer "a hint", which is
fair for *misses*; a false positive silently overrides the user's setting, which
is the worse direction. `prefers-color-scheme: dark` (line 20) is safe — that
token is CSS-only — so the loose one is `color-scheme`.

**Fix (small).** Only accept the decorator in a CSS position: match inside
`<style>` element text, `<meta name=color-scheme>`, or a `style="…"` attribute
value — i.e. reuse the tokenizer as `stripImgElements` (`quote.go:48`) already
does instead of three regexes over the raw stream. That also fixes #2's cost in
the same edit.

**If we skip.** Mail *about* dark mode, and any mail quoting it, comes out light.

---

## 7. `quotePolicy` is a byte-identical third copy of `emailPolicy`

**What.** `internal/sanitize/quote.go:16` `var quotePolicy = buildEmailPolicy()`
— no arguments. That is exactly `emailPolicy` (`policy.go:24`). Package init
therefore builds `bluemonday.UGCPolicy()` three times
(`emailPolicy`, `cidPolicy`, `quotePolicy`; policy.go:24,32 and quote.go:16),
each with the full attribute + per-property style registration.

**Problem.** Three objects for two distinct rule sets, and a third place to keep
in sync when a rule changes — a future edit to `buildEmailPolicy` will silently
propagate to the quote path, which is a *different* trust boundary (outgoing
mail). Whole-tree grep: `quotePolicy` has exactly one non-test use
(`QuoteBody`, quote.go:38).

**Fix (prefer deletion).** `QuoteBody` can use `Policy()` directly, or
`var quotePolicy = emailPolicy` if the name is wanted for readability; either
way one `buildEmailPolicy()` call goes away. ~7 lines deleted.

**If we skip.** No bug today. A rule change lands in the quote path without
anyone deciding it should.

---

## 8. Two independent implementations of "is this part an attachment / which HTML wins", already disagreeing

**What.**

- `internal/mailparse/walk.go:130-215` `walkLeaf` + `walkResult.merge`: the HTML
  body is the **last** renderable sibling inside a `multipart/alternative`
  (walk.go:74-80), attachment rule at walk.go:146, `Inline` at walk.go:146.
- `internal/imap/open.go:169` `selectTextParts` + `:240` `attachmentMetadata`:
  the HTML body is the **first** `text/html` leaf found in the whole tree
  (open.go:187-201), attachment rule at open.go:256, `Inline` at open.go:274
  (`contentID != "" && !attachment`).

Probe-confirmed disagreements:
- `multipart/alternative` = `[text/plain, text/html A, text/html B]` →
  `mailparse.Parse` returns **B** (last wins), `selectTextParts` produces
  **A** (first wins).
- `image/png` with a `Content-ID` and no disposition: `walkLeaf.Inline = false`,
  `attachmentMetadata.Inline = true` — and `Inline` is rendered
  (`templates/partials/attachment-list.html:7`).

**Problem.** The two paths are both live (`imap.OpenMessage` → `mailparse.Open`
is production; `mailparse.Parse` is used by tests, the calendar/invite readers
and any future full-message path), and they must be kept in agreement by hand.
They already are not. Finding #1 has to be fixed in both.

**Fix (lean).** Export one predicate from `mailparse` —
`func Classify(mediaType, disposition string, params map[string]string) Kind` —
and call it from `walkLeaf`, `selectTextParts` and `attachmentMetadata`. One
rule, one test table.

**If we skip.** Every future MIME policy change needs two edits in two packages,
and the divergence shows up as "the attachment list differs depending on which
path built the model".

---

## 9. Missing tests for branches that would break silently

None of these exist today (grepped `internal/compose/reply_test.go`,
`internal/mailparse/*_test.go`, `internal/sanitize/*_test.go`):

1. **Reply/forward to a message with no `Message-ID`** — `threadingHeaders`
   (`compose/reply.go:145`) early-returns `nil`, so the reply carries no
   `In-Reply-To`/`References`. Nothing pins it; a regression here would silently
   break threading on every reply to a mail with a broken header.
2. **Reply/forward of a message with no body at all** — `quotedBody`
   (`compose/reply.go:200`) with `Text == "" && HTML == ""` produces the
   attribution alone and an empty `HTML`. Untested branch.
3. **A text attachment carrying a filename** (finding #1's three cases) — no
   test, which is why the loss went unnoticed.
4. **A part at the size cap.** Every benchmark uses a ~1.6 KB message
   (`bench_test.go:12`, `docs/benchmarks.md:237`); `DefaultMaxPartBytes` is
   1 MiB. There is no test or benchmark at the cap, so neither cost of finding
   #2/#3 nor the correctness of truncation at exactly 1 MiB is measured.
5. **Sieve script name with a line break** (finding #4).
6. **Multi-ADR vCard round-trip** (finding #5).

**Fix.** Six small table tests, each ~10 lines; 1, 2 and 6 are the ones that
would catch a real regression.

---

## 10. Scale note: at the 1 MiB part cap the whole open path is ~300 ms of CPU, and `docs/benchmarks.md` reads as if it were ~0.3 ms

**What.** Measured on a 715 KB and a 2.1 MB body (table layout, inline styles,
links — the `marketingEmail` shape repeated):

| stage | 715 KB | 2.1 MB |
| --- | ---: | ---: |
| `Policy().Sanitize` (bluemonday) | 75–169 ms | 222–232 ms |
| `RenderBody` total (uncached) | 96–116 ms | 285–294 ms |
| `MessageDocument` (every open) | 22–25 ms | 68–109 ms |
| `SelfDarkStyling` (every open) | 43–46 ms | 133–140 ms |
| `html2text.FromString` (reply path) | 34 ms | — |

`docs/benchmarks.md:35` says a cache hit "removes essentially the entire
sanitize cost"; at these sizes the *uncached* part of an open is 65–175 ms.

**Problem.** Not a bug — the cap bounds memory and the cache bounds repeats —
but the recorded numbers are from a 1.6 KB message while the cap is 1 MiB, so
"~0.28 ms per open" is only true for small mail. A hostile 1 MiB HTML part (well
inside `DefaultMaxPartBytes`) costs ~135 ms of sanitize on first open per
(policy, allow-images) combination, and a cache-evicting folder browse
(256-entry LRU) pays it repeatedly.

**Fix.** Either (a) fix #2/#3, which drops the per-open uncached cost to ~1.5 ms
(selfdark) + a cached frame, which is the cheap 90% of the win; or (b) if you
want a hard per-open bound, render only a prefix of the HTML part (e.g. 256 KiB)
and mark the body truncated, as `ReadText` already does at 1 MiB. Either way,
record a benchmark at the cap so the next reader sees the real curve.

**If we skip.** Nothing breaks; the documented performance claim overstates what
the cache covers by 2–3 orders of magnitude for large mail.

---

## Checked and found safe / correct (with the case I used)

- **`repairUTF8` / `decodeCharset`** (`mailparse/charset.go:26-95`): invalid
  UTF-8 bytes repair individually through windows-1252 while valid sequences are
  preserved; declared-first is documented and deliberate. Only note: a valid
  UTF-8 body mislabelled `iso-8859-1` decodes to mojibake — inherent ambiguity,
  matches the comment, not reported as a finding.
- **Quoted-printable and base64 decoders** (`transfer.go`): one pass, output
  sized from input, no quadratic path; overlong lines, trailing `=`, bad hex and
  stray characters all degrade locally.
- **Recurrence across DST** (`calendar/recurrence.go`, rrule-go v1.8.2):
  verified directly — daily 09:00 `America/New_York` gives 09:00 EST/EDT either
  side of both the March and November transitions; weekly 09:00 likewise;
  `UNTIL=20240310T090000` (local, no `Z`) parses in DTSTART's location.
- **`expandGroup` duration** (`recurrence.go:99-101`): one absolute duration
  (`End.Sub(Start)`) applied to every instance is the correct behaviour for a
  meeting that keeps its length; a wall-clock end is not what RFC 5545 means.
- **Header injection on compose/send**: `compose/message.go:280-320`
  (`sanitizeAddresses`, `sanitizeHeaderValue`, `attachmentHeader` sanitizing
  media-type params too); `Bcc` is written by `compose.Write` but **stripped on
  the send path** (`server/send.go:269-272`, `sent.Bcc = nil` before writing), so
  blind recipients do not leak into `DATA`; drafts keep `Bcc` on purpose.
- **`leaveTarget` / `leaveBack`** (`server/leave.go:26-62`): no scheme-relative,
  userinfo, backslash or control-byte escape; the page is a warning, not a 302.
- **Deep HTML nesting**: x/net/html caps the open-element stack at 512
  (`html: open stack of elements exceeds 512 nodes`), so the recursive `walk` in
  `sanitize/remote.go` and `render.go` cannot be driven to a stack overflow by a
  1 MiB body. Verified by building a 200 000-deep `<div>` document.
- **Render cache**: `SanitizeVersion` stamping, LRU bound, origin in the key,
  `renderCached` treating store errors as misses — all correct; the only gap is
  what is *not* cached (#2, #3).

## Not checked

- `internal/imap` beyond `open.go` (fetch, sync, part serving), `internal/store`,
  the IMAP pool and IDLE bus.
- `internal/server/calendar*.go` invite flows beyond the iTIP address plumbing;
  `calendar/event.go` beyond lines 320-470; `calendar/reply.go` beyond the
  CANCEL ledger's parameter sanitization.
- `managesieve/client.go` protocol state machine beyond `quote`/`putOrCheck`/
  `Manager`; no live Pigeonhole server was available, so #4's wire effect is
  from reading the command builder, not from a capture.
- `addressbook/discovery.go` and `cache.go`.
- SMTP submission against a real relay (unit tests only; `client_test.go` fakes
  the connection).
- No network/vulnerability advisory lookup: dependency versions were read from
  `go.mod` (`x/net v0.63.0`, `bluemonday v1.0.27`, `go-message v0.18.2`,
  `go-vcard v0.1.0`, `rrule-go v1.8.2`) but `govulncheck` was not run.
- All timings are one VM, one core, single run, `time.Now()` deltas — good to
  an order of magnitude, not to 5%.
