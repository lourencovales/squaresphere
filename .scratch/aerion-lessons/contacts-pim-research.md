# Contacts as a PIM: what the model holds, what the UI shows, what it would take

Research-only. Line numbers are as of this tree (2026-02, `static/app.css` under
ticket 17's edit — CSS line numbers must be re-checked before coding).

The maintainer's finding: the contacts surface presents only the two fields an
address autocomplete needs — a display name and an address. Contacts live in
this app beside mail and calendar, so the surface should be a personal
information manager (PIM) rather than a lookup table for the To: line.

---

## 1. Current state

### The model — six fields, three of them the contact

`internal/addressbook/addressbook.go:44-51`:

```go
type Contact struct {
	Path         string   // CardDAV resource path — identity
	ETag         string
	UID          string
	DisplayName  string   // vCard FN
	Emails       []string // vCard EMAIL, all instances
	Organization string   // vCard ORG, first instance
}
```

Two of those six are address-book bookkeeping, so the *content* model is FN,
EMAIL×n, ORG — three properties out of the ~40 the RFC defines and the ~28 the
vendored parser names.

Reading (`internal/addressbook/addressbook.go:329-345`) maps FN, EMAIL, ORG and
falls back to `N` given+family when FN is absent; nothing else is read. Writing
(`:310-326`) sets `VERSION:4.0`, `UID`, `FN`, every `EMAIL`, `ORG` and *nothing
else*. The `List` path asks for `AllProp` (`:162-164`), so the server's full card is
already in memory on every list and read — the data arrives and is dropped one
function later.

### The form — three rows

`templates/partials/contacts.html:14-33`: a `.panel` form with `class="field"`
rows for Name (`display_name`), Emails (one comma-separated text input) and
Organization. Echo/parse/validate live at `internal/server/contacts.go:120-126`
(`contactForm`), `:418-427` (`formFromRequest`), `:429-439`
(`formFromContact`), `:441-458` (`contactFromForm`). Email parsing validates
each address and caps at ten (`:460-479`, `maxContactEmails` `:38`).

### The detail view — there is none; the form is it, and the row is a one-liner

Editing *is* the detail view: `Edit` loads the contact into the same three-row
form (`contacts.go:163-197`, `formFromContact`). The list row
(`templates/partials/contacts.html:43-47`) renders name, the joined emails and
organization, styled at `static/app.css:1797-1828`. So "the detail view renders
name, address(es), organization" and nothing else, by construction.

### Supported by the parser/writer, never surfaced

`github.com/emersion/go-vcard` (RFC 6350, vCard 4) names every property the UI
ignores — `card.go:33-87` at
`/home/claude/go/pkg/mod/github.com/emersion/go-vcard@v0.0.0-20241024213814-c9703dde27ff`:

| Named by the parser | UI |
| --- | --- |
| `FN`, `EMAIL`, `ORG` | surfaced |
| `N` (5 structured components), `NICKNAME`, `TITLE`, `ROLE`, `CATEGORIES`, `NOTE` | read only as an FN fallback, else ignored |
| `TEL`, `ADR` (7 components), `IMPP`, `URL`, `BDAY`, `ANNIVERSARY` | ignored |
| `PHOTO`, `LOGO`, `SOUND`, `KEY`, `GENDER`, `LANG`, `TZ`, `GEO`, `MEMBER`, `RELATED`, `KIND`, `XML`, `REV`, `PRODID`, `SOURCE`, `FBURL`, `CALADRURI`, `CALURI`, `CLIENTPIDMAP` | ignored |

Typed helpers exist for the ones worth using — `Card.Addresses()/AddAddress()`
(`card.go:268-300`) for the ADR components, `Card.Names()/Name()`
(`card.go:218-250`) for the N components, `Card.Categories()/SetCategories()`
(`card.go:302-310`), `Name` (`card.go:427-462`) and `Address` (`card.go:476-517`)
structs, and `Params.Types()/HasType()` (`card.go:358-376`) for
`TEL;TYPE=cell` / `EMAIL;TYPE=work`. None of these is used anywhere in
`internal/addressbook`.

---

## 2. Storage: full-fidelity vCard blobs; the UI is the only gap

There is **no local contacts table**. ADR
`docs/adr/0011-carddav-address-book.md` makes the address book a CardDAV client
("There is no local source-of-truth table; only a small in-memory read cache
fronts compose autocomplete"). Verified: `grep -rn contacts internal/storage
internal/store` returns nothing; the only local state is the in-memory read cache
(`internal/addressbook/cache.go`, TTL + invalidation on write,
`addressbook.go:207,229,252`).

So the bytes on the server are the whole vCard, and Radicale holds it as an
object (the v0.3 research note at
`.scratch/webmail-v0.3/issues/02-radicale-calendar-semantics.md:20` records that
Radicale re-serialises through `vobject` rather than storing verbatim — it does
not narrow the card, but it does mean "what we PUT" is what the server keeps).

**Cheapest fix: widen the model and widen the write.** No migration, no schema,
no second store, no backfill. The gap is exactly `cardFromContact`
(`addressbook.go:310-326`) and `contactFromObject` (`:329-345`) plus the form
that feeds them.

### Does saving through the UI destroy properties we do not model? Yes.

`internal/addressbook/addressbook.go:213-241`:

```go
uid := contact.UID
if uid == "" {  // only when the caller carried no UID
	existing, err := c.Get(ctx, contact.Path)  // reads the card back…
	uid = existing.UID                          // …and keeps the UID alone
}
object, err := c.dav.PutAddressObject(ctx, contact.Path, cardFromContact(contact, uid))
```

- `cardFromContact` starts from an **empty** `vcard.Card{}` (`:311`) and sets
  five properties; `Update` PUTs that card to the existing resource path
  (`:228`). `Create` does the same for a new path (`:205`).
- `go-webdav`'s `PutAddressObject` is a whole-resource PUT with no
  read-modify-write and no `If-Match` (`carddav/client.go:382-384`: "TODO: add
  support for If-None-Match and If-Match").
- The comment above the builder claims the opposite of what the code does:
  "Only the fields the UI exposes are written; unrelated properties are left
  alone on update because the webmail owns the whole resource"
  (`addressbook.go:305-309`). They are not left alone; owning the whole resource
  is precisely why they are dropped.

Consequence, stated plainly: edit a contact's name in our form and a card that
carried `TEL`, `ADR`, `NOTE`, `BDAY`, `URL`, `CATEGORIES`, `PHOTO`, `X-ABLabel`
or any other unmodeled property comes back with only `VERSION`, `UID`, `FN`,
`EMAIL`, `ORG`. `N` is never written either (the model derives a display name
*from* N but never writes N), so a vCard-3-era client reading our card gets no
structured name at all. The existing test that touches this path,
`TestUpdateWithoutUIDPreservesTheStoredUID`
(`internal/addressbook/addressbook_test.go:328-352`), asserts UID preservation
only — nothing guards the other properties.

**Framing (corrected by the maintainer mid-research):** this is research-only
work with no deployments, so this is not a live data-loss incident and must not
headline the ticket as an emergency. It is, however, the fact that determines
the implementation shape: the same ticket that adds phone/address/note fields
must make the write path read-modify-write, or adding tier-1 fields turns a
narrow loss into a wide one. Design target:

1. `GET` the resource, keep the parsed `vcard.Card` alongside the model
   (e.g. an unexported `raw` field on `Contact`, aerion's `Record.VCardRaw`
   does exactly this — "preserved for round-trip", `/tmp/aerion/internal/contact/model.go:68`).
2. `cardFromContact` starts from a clone of that card and replaces only the
   properties the form owns, deleting instances of a modeled property before
   re-adding them (the same discipline `internal/calendar/event.go:589-607`
   already applies to ATTENDEE, with ADR-0013 recording what a model rebuild
   drops).
3. A round-trip test seeds a card with unmodeled properties, edits one modeled
   field, and asserts the rest survive — that test is the acceptance gate for
   the "does not destroy" claim.

---

## 3. A reasonable PIM field set for this app

Constraints that shape it: one-person mail+calendar+contacts scope; vCard 4.0
on the wire (`addressbook.go:312`), parsed by an RFC 6350 library that also
accepts the common 3.0 cards Radicale users keep; server-rendered htmx with no
build step and no per-row JS (`DESIGN.md:715-724`); every row is the `.field`
primitive (`DESIGN.md:390-399`); the contacts page is a page column with the
form at `--measure-form` beside the book (`DESIGN.md:257-270`,
`static/app.css:1752-1758`). A form of ten-plus rows in that column is a
*longer* form, not a wider one — acceptable, but it argues for tiering.

### Tier 1 — core (proposed scope)

| Field | vCard | Shape in this UI | Why |
| --- | --- | --- | --- |
| Organization | `ORG` (+`TITLE`) | text (exists) + text | "Who is this person" is the first PIM question after the name; ORG is already modeled and its job title is one input away |
| Telephones | `TEL` × n | one per line in a `.field` textarea, `TYPE` preserved when read | The single most-missed PIM field; phone is what you look a contact up for away from mail. Preserve `TYPE` on existing values, write new ones without a TYPE (RFC default `voice`) so the edit is lossless without per-row UI |
| Postal address | `ADR` (street, locality, region, postal code, country) | five `.field` rows, PO box/extended preserved untouched | Makes the surface a directory rather than a contact card; `go-vcard`'s `Address` struct maps 1:1 (`card.go:476-517`) |
| Note | `NOTE` | `<textarea>` in a `.field` | Free-text context (how you know them, gate codes, kids' names) — the field that most makes it "personal information" |

Tier 1 is deliberately four properties: it fits one screen at
`--measure-form`, needs no JS, and each maps to a `go-vcard` helper or a plain
string.

### Tier 2 — likely worthwhile, separate ticket

`NICKNAME` (comma list — autocomplete-adjacent), `BDAY` (`type="date"`,
one input), `URL`, `IMPP`, `TITLE`, `CATEGORIES` (chips read-only in the list),
and writing `N` from the display name so 3.0 clients see a structured name.
Also worth doing with tier 2: `TEL`/`EMAIL` `TYPE` editing (the
`Params.Types()` helper is already there), and surfacing phone/note in the list
row and in search (`contactMatches`, `contacts.go:497-509`, currently searches
name/ORG/email only).

### Explicitly out

- **`PHOTO` / `LOGO`.** No avatar or image infrastructure exists anywhere in the
  app (`grep -i avatar\|photo` over `internal/`, `templates/`, `static/` is
  empty), the row layout has no image slot, and CSP would allow a data-URI
  (`internal/server/middleware.go:178` `img-src 'self' data:`) but base64 photos
  would ride on every CardDAV write and every list render. Aerion carries the
  whole photo apparatus (`PhotoData`/`PhotoMediaType`/`PhotoURL`,
  `/tmp/aerion/internal/contact/model.go:60-68` plus `PhotoField.svelte`) and it
  is the single largest piece of its contact UI — out of scope here.
- Attachments infrastructure cannot serve a contact photo: attachments are
  fetched per-message from IMAP on demand as mail parts, not a general file
  store, and a photo would need a URL stable across sessions.
- `KEY`, `SOUND`, `GENDER`, `LANG`, `TZ`, `GEO`, `MEMBER`, `RELATED`, `KIND`,
  `XML`, `REV`/`PRODID`, and the calendar-only `FBURL`/`CALURI`/`CALADRURI`:
  no one-person-scope use. Every one of them stays preserved by the
  read-modify-write fix, which is what makes "out" safe.

---

## 4. The UI surface

- **Form**: `templates/partials/contacts.html:14-33`. Each new row is one
  `<p class="field">` with label + control, exactly the existing three
  (`static/app.css:296-321`). The only structural additions are a textarea for
  Note/Phones and the five address rows. Validation gains a phone-list parser
  and field-level errors via the existing `ErrorAttr`
  (`contacts.go:76-83`) and `uerr` messages.
- **Layout**: the page is `grid-template-columns: minmax(0, var(--measure-form))
  minmax(0, 1fr)` (`static/app.css:1754-1757`) — form left, book right, one
  column below `48rem` (`:2082-2084`). A taller form simply grows the left
  column; no new container, no new breakpoint. Guarded today by
  `TestAppCSSContactsComposesFormBesideTheBook`
  (`internal/server/account_pages_css_test.go:67-114`).
- **List row**: keep name-led; optionally append a muted phone and a note
  excerpt later (tier 2). Row CSS `static/app.css:1803-1827` wraps already.
- **DESIGN.md constraints that apply**: `.field` is the one field primitive and
  a form may not restate a row (`DESIGN.md:390-399`, tests
  `TestAppCSSFieldIsOnePrimitive`, `TestTemplateFieldClassesAreThePrimitive`);
  the account pages are one measured page column (`DESIGN.md:257-270`,
  `TestAppCSSAccountPagesAreOneMeasuredColumn`); controls take the shared control
  scale (`DESIGN.md:273-…`); "compose a new surface from `.panel`, `.field` and
  `.empty-state`; don't invent a per-surface container, form row, empty state or
  control size" (`DESIGN.md:715-724`). One stale comment to update with the work:
  "The contact form's three rows are the shared .field primitive"
  (`static/app.css:1793`).
- **Coordination**: `static/app.css` is held by ticket 17's lane; the CSS touch
  here is a comment plus at most a `max-width`/`rows` tweak, so sequence it after
  17 rather than editing the same rules concurrently.

---

## 5. CalDAV / calendar interplay

Contacts today reach exactly two places: compose's recipient datalist
(`internal/server/compose.go:384`, `templates/partials/compose.html:44`,
`contactSuggestions` at `contacts.go:544-569`) and the message header's
`Add to contacts` link, shown only when the address is absent
(`internal/server/message.go:420-429`, `contacts.go:336-354`). Nothing else.

The calendar does **not** consult contacts: the event form's attendee control is
a free-text, comma-separated input with no datalist
(`templates/partials/calendar.html:230-231`). Aerion's does — its calendar
bridge proxies attendee-picker queries to contact search
(`/tmp/aerion/extensions/calendar/backend/bridge.go:838-861`,
`Calendar_SearchContacts` → `coreapi.Contacts().SearchContacts`).

Richer contacts would improve the invitation flow directly, because our event
model already carries the parameter an attendee picker would fill:
`Attendee.CN` (`internal/calendar/event.go:92-110`, parsed at `:286-296`) is
emitted as `CN=` on the `ATTENDEE` line (`:657-663`). Today the only way a CN
appears is if the user types one; with a contact-backed picker, the name, and
later the phone/organization, come from the address book — an invitee's mail
client then shows a person, not a bare address. This is a *motivation* for the
ticket, not its scope: the attendee picker is a calendar ticket.

---

## Bottom line for ticket 24

- Blobs, not a projection: no migration; the fix is the model, the form and one
  read-modify-write in `cardFromContact`.
- The current save path does destroy unmodeled properties (evidence above) —
  recorded as a design constraint to fix alongside the field work, not as an
  incident.
- Tier 1 fields: `ORG`+`TITLE`, `TEL`×n, `ADR` (5 components), `NOTE`.
- Tier 2 later: `NICKNAME`, `BDAY`, `URL`, `IMPP`, `CATEGORIES`, `N`, TYPE
  editing. Out: `PHOTO`/`LOGO`/`KEY`/`SOUND`/GEO-TZ and the rest.
