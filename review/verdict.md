# Review — LANE C (b449993..26bf556, tickets 01/06/12/13/14 + a11y label fix)

## Per-ticket verdicts
- **13 shared classifier: PASS.** `mailparse.Classify` is the single predicate;
  `walkLeaf` (walk.go:148), `bodyPart` (open.go:264) and `attachmentMetadata`
  (open.go:315) all call it. One surviving second implementation found:
  `hasAttachmentPart` (internal/imap/envelope.go:175–201) — the folder-list
  paperclip flag keeps its own media-type/disposition rule and **disagrees with
  Classify on ticket-01's shapes** (a named text/plain part: Classify says
  Attachment, hasAttachmentPart says no paperclip). Pre-existing, not on an open
  path, outside ticket 13's three named seams → P2.
- **01 named text part: PASS.** `Body: text && !explicitAttachment` and
  `Attachment: !text || explicitAttachment || h.Filename != ""` (walk.go:266–271):
  a named text part is BOTH body and attachment. walkLeaf reads it as body AND
  lists it; the "first plain part" table row asserts both. Not attachment-only.
- **06 multi-address: PASS.** `Contact.Addresses []Address` end to end:
  `contactFromObject` reads every ADR, `writeAddresses` writes add/edit/remove
  per entry (no `SetAddress` sibling-dropper), template renders one group per
  address with add/remove controls, repeated fields parsed, blank row dropped.
  "Preserve untouched verbatim" was correctly NOT chosen.
- **12 open-path work: PASS with note.** `RenderEntry.SelfDark` set only via
  `NewRenderEntry` on a miss; `message.go` reads it — no surviving per-open
  `SelfDarkStyling` call (grep: only sanitize-internal). Frame cached under
  `FrameKey(bodyKey, darkFilter, back)`; LRU/version stamping untouched; store
  failure still a miss; detector regexes untouched (no semantics change).
  The counter (`TestRenderCacheScansForDarkStylingOnce`: 1 scan/miss, 0 across
  five hits, 1 for a second message) **proves the mechanism, not the 79%** —
  the magnitude is self-reported. Supervisor must run:
  `go test ./internal/server -run '^$' -bench 'BenchmarkMessageOpenAtThePartCap' -count=5 -benchmem`
- **14 embedded CR/LF/NUL: PASS.** `checkScriptName` (`ContainsAny "\r\n\x00"`)
  at the top of PutScript/SetActive/DeleteScript, before the lock and any byte
  written; handler surfaces a user-actionable sentence and keeps content;
  spaces/tabs not rejected; the follow-up save + ListScripts pins an
  und desynchronised connection.
- **a11y label fix: PASS, no P0.** Template: `aria-label="Address {{.Number}}"`
  (1-based) with `value="{{.Index}}"` (0-based) on the same button.
  `TestContactAddressRowLabelledOneSubmitsIndexZero` extracts the value from the
  rendered button markup (not a constant), asserts "0", and POSTs it, asserting
  the first row is the one dropped — the pin is real, not decorative.

## Findings
- P2 — envelope.go:175 `hasAttachmentPart` disagrees with `Classify` on named
  text parts (paperclip missing for a message whose only attachment is a named
  text part). Pre-existing, not caused by this diff. Smallest fix: derive the
  leaf decision in `hasAttachmentPart` from `mailparse.Classify`.
- P2 — ticket 12's 96ms→20ms is unverifiable here (no shell); mechanism proven
  by the counter, magnitude needs the bench command above. Re-run before release.
- No P0. No P1. Every acceptance criterion checked is met; none satisfied by a
  nearby substitute.

## Merge verdict
OK with notes.
