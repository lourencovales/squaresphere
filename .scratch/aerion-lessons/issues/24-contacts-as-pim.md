# 24: Contacts are a PIM, not an address autocomplete source

**Status:** resolved
**Type:** task
**Blocked by:** (none)

## Problem

The maintainer's finding: the contacts surface shows only the two fields an
autocomplete needs. A contact is `DisplayName`, `Emails[]`, `Organization`
(`internal/addressbook/addressbook.go:44-51`); the form offers exactly those
three rows (`templates/partials/contacts.html:14-33`); the list row renders
name, the joined emails and organization (`templates/partials/contacts.html:43-47`,
`static/app.css:1797-1827`). Editing *is* the detail view — there is no other
one (`internal/server/contacts.go:163-197`).

That is the right shape for a recipient lookup and the wrong shape for a
contact. Contacts sit in this app beside mail and calendar, so the surface is a
personal information manager: the point of including contacts is to keep a
person's information in one place, not to feed the To: line. The full research,
with all evidence and the comparison against aerion's contact UI, is
`.scratch/aerion-lessons/contacts-pim-research.md`.

Three facts fix the shape of the work:

1. **Storage is not the gap — the UI is.** Contacts are vCard blobs on the
   CardDAV server; there is no local contacts table (ADR-0011,
   `docs/adr/0011-carddav-address-book.md`; no contacts references in
   `internal/storage` or `internal/store`). The list path already requests
   `AllProp` (`internal/addressbook/addressbook.go:162-164`), so every card's
   full vCard is fetched and then discarded by `contactFromObject`
   (`:329-345`), which reads FN, EMAIL, ORG and nothing else. **No migration, no
   backfill, no second store** — widen the model, widen the write, widen the
   form.
2. **The write path cannot preserve what it does not model.** `cardFromContact`
   builds an empty `vcard.Card` and sets five properties
   (`internal/addressbook/addressbook.go:305-326`); `Update` PUTs that card over
   the whole resource (`:213-241`), and `go-webdav`'s `PutAddressObject` is a
   whole-resource PUT with no read-modify-write and no `If-Match`
   (`carddav/client.go:382-384`). Today that means an edit through our form
   loses `TEL`, `ADR`, `NOTE`, `BDAY`, `URL`, `CATEGORIES`, `PHOTO` and any
   `X-` property the card carried; `N` is never written either, so a vCard 3.0
   client reading our card gets no structured name. This project is research
   only and nothing is deployed, so this is not an incident — it is the
   constraint that decides the implementation: **adding tier-1 fields without a
   read-modify-write would widen a narrow loss into a wide one.** The fix ships
   with the fields.
3. **The parser already carries everything.** `go-vcard` (RFC 6350) names the
   whole property set and offers typed helpers the code never uses —
   `Card.Addresses()/AddAddress()` (`card.go:268-300`), `Card.Names()/Name()`
   (`:218-250`), `Card.Categories()` (`:302-310`), the `Name` and `Address`
   structs (`:427-462`, `:476-517`), and `Params.Types()/HasType()`
   (`:358-376`) for `TEL;TYPE=cell`.

Scope note: this is a PIM-completeness improvement, not a data-recovery task.
The round-trip preservation work below is included because it is the same edit
to the same function, and because a field set written over a destructive PUT is
not actually an improvement.

## Proposed scope, in tiers

Tier 1 is this ticket. Tier 2 is a follow-on ticket. Tier 3 is out, and the
read-modify-write is what makes writing "out" safe — unmodeled stays preserved.

### Tier 1 — core (this ticket)

| Field | vCard | Form shape | Why |
| --- | --- | --- | --- |
| Organization | `ORG` (exists) | text (exists) | already modeled; keep |
| Job title | `TITLE` | text | one input from "who is this person"; the natural companion to ORG |
| Telephones | `TEL` × n | `<textarea>`, one per line; an existing value's `TYPE` is preserved on read and rewrite | the most-missed PIM field — the reason you open a contact away from mail. New numbers are written without a TYPE (`voice` is the RFC default), so no per-row UI is needed and no read value loses its type |
| Postal address | `ADR` (PO box, extended, street, locality, region, postal code, country) | five `.field` rows: Street, City, Region, Postal code, Country; PO box and extended are preserved untouched | turns the surface into a directory. `go-vcard`'s `Address` struct maps 1:1, and semi-colon escaping is the library's job |
| Note | `NOTE` | `<textarea>` | free-text context — the field that most makes the card personal |

Four properties in one screen at `--measure-form`, no JS, each mapping to a
`go-vcard` helper or a plain string. Search should include the new fields:
`contactMatches` (`internal/server/contacts.go:497-509`) today searches name,
organization and email only.

### Tier 2 — likely worthwhile (separate ticket, not this one)

`NICKNAME` (comma list), `BDAY` (`type="date"`), `URL`, `IMPP`, `CATEGORIES`
(chips, read-only in the row), writing `N` from the display name so vCard 3.0
clients see a structured name, `TEL`/`EMAIL` `TYPE` editing via
`Params.Types()`, and surfacing a phone and a note excerpt in the list row.

### Tier 3 — explicitly out

- **`PHOTO` / `LOGO`.** There is no avatar or image infrastructure anywhere
  (`grep -i avatar\|photo` over `internal/`, `templates/`, `static/` is empty),
  the row has no image slot, and CSP would only permit a data-URI
  (`internal/server/middleware.go:178` `img-src 'self' data:`), so base64 photos
  would ride on every CardDAV write and every list render. Aerion carries the
  whole photo apparatus (`PhotoData`/`PhotoMediaType`/`PhotoURL` plus a
  `PhotoField` component) and it is the largest single piece of its contact UI.
  Attachments cannot serve a contact photo: they are per-message IMAP parts
  fetched on demand, not a general file store with stable URLs.
- `KEY`, `SOUND`, `GENDER`, `LANG`, `TZ`, `GEO`, `MEMBER`, `RELATED`, `KIND`,
  `XML`, `REV`/`PRODID`, and the calendar-only `FBURL`/`CALURI`/`CALADRURI`: no
  use at one-person scope.

### Calendar interplay (motivation, not scope)

The calendar does not read contacts: the event form's attendee control is
free text with no datalist (`templates/partials/calendar.html:230-231`).
Aerion's calendar proxies its attendee picker to contact search
(`/tmp/aerion/extensions/calendar/backend/bridge.go:838-861`). Our event model
already carries the parameter a picker would fill — `Attendee.CN`
(`internal/calendar/event.go:92-110`, parsed `:288-296`, emitted `:657-663`) —
so a contact-backed attendee picker would put a name on the invitation instead
of a bare address. That is a calendar ticket; it is why richer contacts are
worth having, not part of this one.

## Implementation shape

1. **`internal/addressbook`** — extend `Contact` with `Title`, `Phones`
   (value + preserved TYPE), `Address` (the ADR components) and `Note`, plus an
   unexported `raw vcard.Card` holding the card as parsed (aerion's
   `Record.VCardRaw`, "preserved for round-trip", is the precedent). `Get`/`List`
   fill it; `Update` reads the resource first when it has no `raw` (e.g. a
   caller-built contact) and builds the written card from a clone of `raw`,
   deleting then re-adding only the properties the model owns. Delete-before-add
   per property is the discipline `internal/calendar/event.go:589-607` already
   applies to ATTENDEE.
2. **`internal/server/contacts.go`** — `contactForm`
   (`:120-126`), `formFromRequest` (`:418-427`), `formFromContact` (`:429-439`),
   `contactFromForm` (`:441-458`) gain the new fields; a phone-list parser
   mirrors `parseContactEmails` (`:460-479`) with its own cap and error
   messages; field-level errors use the existing `ErrorAttr` (`:76-83`);
   `contactMatches` (`:497-509`) widens; `contactRow` (`:44-50`) and
   `contactRows` (`:511-525`) optionally gain a phone.
3. **`templates/partials/contacts.html`** — four to eight more
   `<p class="field">` rows in the form (`:14-33`), nothing new invented; the
   row (`:43-47`) may gain a muted phone in tier 2.
4. **`static/app.css`** — expected to need nothing but the stale comment at
   `:1793` ("The contact form's three rows…") plus possibly a `rows`/`resize`
   choice for the textareas. **`static/app.css` is held by ticket 17's lane** —
   sequence this ticket after 17 rather than editing the same rules
   concurrently.

## Acceptance criteria

- `go build ./...`, `go vet ./...`, `go test ./...` pass.
- **Round-trip preservation test** (the gate for the write path):
  `TestUpdatePreservesPropertiesTheModelDoesNotOwn` in
  `internal/addressbook/addressbook_test.go`, using the existing fake backend:
  seed a card carrying `N`, `TEL;TYPE=cell`, `ADR` (carrying a PO box, an
  extended address and its own `TYPE`), `NOTE`, `BDAY`, `URL`, `IMPP`,
  `CATEGORIES` and an `X-` property; `Update` it changing only the display name;
  assert the display name changed, the UID is unchanged, and every property the
  model does not own is still present with the same value and parameters. The
  two properties the model does own are asserted against the edit rather than
  against the seed, which is the modeled/unmodeled split: `TEL` keeps the TYPE
  of an unchanged number, and `ADR` keeps the two components the form has no row
  for — the PO box and the extended address — plus the field's parameters, while
  the five components the form does show are the form's to replace. Assert the
  same for a card the model has no `raw` for (the read-back path).
- **Model round-trip test**: `TestContactRoundTripsTheModelledProperties` —
  Create a contact with title, two phones (one typed), an address and a note,
  `Get` it back, and assert each field returns what was written.
- **Handler tests** (`internal/server/contacts_internal_test.go`,
  `contacts_errors_internal_test.go`): saving a full form puts every field on
  the stored contact; editing prefills every row; a malformed phone list is
  rejected with a field-level error and the typed values echo back; the phone
  cap is enforced; search finds a contact by phone and by note.
- **Template/CSS tests**: the new rows use the `.field` primitive
  (`TestTemplateFieldClassesAreThePrimitive`, `TestAppCSSFieldIsOnePrimitive`
  stay green); `TestAppCSSContactsComposesFormBesideTheBook`
  (`internal/server/account_pages_css_test.go:67-114`) passes unchanged — the
  page is still one form-measure column beside the book, and the form stays one
  column below `48rem`; no new per-surface field class.
- No new dependency; no schema or migration; `DESIGN.md` unchanged except
  possibly the field list on the contacts page if the surface's description
  needs it.

## Files likely touched

- `internal/addressbook/addressbook.go` — `Contact` (`:44-51`),
  `cardFromContact` (`:305-326`), `contactFromObject` (`:329-345`),
  `Update` (`:213-241`), phone/address parsing helpers
- `internal/addressbook/addressbook_test.go`
- `internal/server/contacts.go` — `contactForm`, the form mapping functions,
  `parseContactEmails`' sibling, `contactMatches`, `contactRow`/`contactRows`
- `internal/server/contacts_internal_test.go`,
  `internal/server/contacts_errors_internal_test.go`,
  `internal/server/account_pages_css_test.go`
- `templates/partials/contacts.html`
- `static/app.css` (comment only; blocked behind ticket 17's lane)

## Implementation

The contacts surface is a PIM at `--measure-form`: `TITLE`, `TEL`×n, the five `ADR`
components and `NOTE` join `ORG` on the model, the save path and the form, and the
write path became read-modify-write so widening the form does not widen what an
edit loses.

**Design constraint, not an incident.** Storage was never the gap: the CardDAV
blob is the contact, `List` already requested `AllProp`, and the only thing
throwing properties away was our own writer. `cardFromContact` built an empty
`vcard.Card` and set five properties, and `PutAddressObject` is a whole-resource
PUT — so an edit through the form replaced a card carrying `TEL`, `ADR`, `NOTE`,
`BDAY`, `URL`, `IMPP`, `CATEGORIES`, `N` or any `X-*` with those five. Nothing is
deployed, so nothing was lost; the constraint is that a field set added over a
destructive PUT is not an improvement, which is why the two ship together.

- `internal/addressbook/addressbook.go` — `Contact` gains `Title`, `Phones
  ([]Phone{Number, Types})`, `Address (Address{POBox, Extended, Street, Locality,
  Region, PostalCode, Country})` and `Note`, plus an unexported `raw vcard.Card`
  holding the card exactly as the server returned it. `contactFromObject` fills
  every field through the library's own helpers (`Card.Addresses`, `Params.Types`)
  and keeps the card; `Update` reads the resource when it has neither a UID nor a
  card (a form-built contact has neither) and `cardFromContact(contact, base, uid)`
  starts from a deep clone of that card, deletes only the properties the model
  owns — `FN`, `EMAIL`, `ORG`, `TITLE`, `TEL`, `NOTE` — and re-adds them. Delete
  before add is the discipline `internal/calendar/event.go` applies to `ATTENDEE`.
- **`TEL` TYPE is preserved without per-number UI.** A number the card already
  held inherits its parameters by value match (`phoneParams`); a number the form
  added is written with no TYPE, which is RFC 6350's `voice` default. The form
  shows numbers only, so the read/modify cycle is lossless for what it shows.
- **`ADR` keeps the two components the form has no row for.** `writeAddress`
  replaces the five modelled components on the preferred address and carries the
  PO box, the extended address and the field's parameters through from the
  existing field; a card with no address and five blank rows gets no `ADR`.
- `internal/server/contacts.go` — `contactForm`, `formFromRequest`,
  `formFromContact` and `contactFromForm` gain the fields; `parseContactPhones`
  mirrors `parseContactEmails` (own cap, own message, rejects a line that could
  not be dialled); the phones row's error pair is `PhonesInvalid`/
  `PhonesDescribedBy` because a textarea is a paired element and cannot carry
  `ErrorAttr`'s bare attribute string. `contactMatches` searches the phones, the
  address, the job title and the note alongside name, organization and emails.
- `templates/partials/contacts.html` — eight new rows, every one `<p class="field">`:
  Job title, Phones (textarea, one per line), Street, City, Region, Postal code,
  Country and Note (textarea). A ten-row form at the form measure is a longer
  form, not a wider one; the page stays one measured column beside the book and
  the list row is unchanged (a phone in the row is tier 2).
- `static/app.css` — the stale "three rows" comment now states what the rows are.
  No new rule: the rows are the primitive and the textareas take the shared
  control scale.

Tests: `TestContactRoundTripsTheModelledProperties`,
`TestUpdatePreservesPropertiesTheModelDoesNotOwn` (caller-built and
read-from-server paths), `TestUpdateKeepsThePhoneTypeOfAnUnchangedNumber`,
`TestContactSaveStoresThePimFields`, `TestContactEditPrefillsEveryRow`,
`TestContactSaveRejectsAnInvalidPhone`, `TestParseContactPhonesEnforcesTheCap`,
`TestContactMatchesFindsAPhoneANoteAndAnAddress`.

Gate: `go build ./...`, `go vet ./...`,
`go test ./internal/addressbook/ ./internal/server/ -count=1` all pass, with
`TestAppCSSFieldIsOnePrimitive`, `TestTemplateFieldClassesAreThePrimitive` and
`TestAppCSSContactsComposesFormBesideTheBook` unchanged and green. Visual check
(browser smoke) deferred to the closing pass: no dev server or headless Chrome in
this environment, and the harness's `CONTACTS` check only asserts the page
renders its search box and list, which the handler tests already cover.

Deferred to tier 2, as the research proposes: `NICKNAME`, `BDAY`, `URL`, `IMPP`,
`CATEGORIES`, writing `N` from the display name, per-number TYPE editing, and a
phone/note excerpt in the list row. All of them stay preserved on the card until
then, which is what the read-modify-write buys.
