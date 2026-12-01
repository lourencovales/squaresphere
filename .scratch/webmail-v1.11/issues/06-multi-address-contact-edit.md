# 06: Editing a contact deletes every address but the first

**Status:** resolved
**Type:** task
**Lane:** C — audit lane 3 (mail-security) finding 5.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 6 (must fix)
**Blocked by:** (none)

## Brief

`writeAddress` builds one address and calls `card.SetAddress(next)`
(`internal/addressbook/addressbook.go:412-430`, call at 417), and in go-vcard
v0.1.0 `SetAddress` replaces **every** `ADR` property on the card. The lane
verified it against the library: a card with `ADR;TYPE=home` and
`ADR;TYPE=work` comes back with one ADR after an edit — including an edit that
only adds a note — and the write is a whole-resource `PUT`, so the server copy
loses the other address too. That contradicts the contract stated at
`internal/addressbook/addressbook.go:66-72` ("an edit must neither show nor drop
them"). The read path is already lossy in the same way: `contactFromObject` maps
the *preferred* ADR into a single `Contact.Address`.

**Decided:** model **multiple addresses properly, end to end**. A contact
carries a list; the UI can add, edit and remove each one; the templates, the
form, the model, the CardDAV write and the tests are all in scope. The report's
alternative — "edit the preferred ADR in place and preserve the rest verbatim" —
is **rejected**: it keeps a data shape the UI can neither show nor correct.
Related defects the report notes in passing are in scope only where they fall
out of the same model change: an all-blank address row must be removable (today
there is no way to delete an address), and two `TEL` entries with the same
number must not collapse onto the first one's `TYPE`
(`internal/addressbook/addressbook.go:455-470`).

## Reproduce first

`TestContactRoundTripKeepsEveryAddress` in
`internal/addressbook/addressbook_test.go`: a card with two `ADR`s and distinct
`TYPE` parameters, through `contactFromObject` and `cardFromContact` back to a
card, asserting both addresses survive with their parameters intact. At HEAD the
second is gone before the round trip even starts, because the model holds one.
A second case edits only the note field and asserts both addresses still
survive.

## Acceptance

- `addressbook.Contact` (and the form model in `internal/server/contacts.go`)
  carries an ordered list of addresses rather than one. The list preserves each
  ADR's parameters and its order; the first entry keeps the card's preferred
  position, which is what `card.Address()` returns today.
- The CardDAV write (`cardFromContact` → `writeAddress`) adds, updates and
  removes per-ADR rather than replacing the property: array-element replacement
  for an edited entry, append for an added one, removal for a deleted one, and
  no `SetAddress` call that can drop a sibling. The technique already used for
  `ATTENDEE` in `internal/calendar/reply.go:18` is the precedent.
- The contacts template gains one row group per address with add and remove
  controls, and the form parsing accepts repeated fields. A contact with zero
  addresses renders no address row and writes no `ADR`; an all-blank row is
  dropped rather than written as an empty ADR.
- The required field set is unchanged: adding an address does not make a blank
  new row an error the user cannot clear.
- Equal-number `TEL` entries keep their own `TYPE`s: two phones with the same
  number but different types stay two `TEL`s with different parameters,
  asserted as a case in the same test file.
- `TestContactRoundTripKeepsEveryAddress` fails at HEAD and passes after; the
  existing addressbook and contacts tests pass, with only the assertions that
  named the single-address model co-edited.
- No CSS beyond what the existing `.field`/`.panel` primitives provide, and no
  new route: the form posts to the handler it posts to today.

## Files likely touched

`internal/addressbook/addressbook.go`, `internal/addressbook/addressbook_test.go`,
`internal/server/contacts.go`, `internal/server/contacts_internal_test.go`,
`templates/partials/contacts.html`, `static/app.css` only if a new address row
group needs one rule.

## Resolution

**Merged:** `fdfb1ed` (`merge v1.11-lane-c`); `ba84847` (model, form, template,
write path) and `26bf556` (the address rows numbered from one).

**Pinning test:** `TestContactRoundTripKeepsEveryAddress`
(`internal/addressbook/addressbook_test.go`) — red at HEAD with
`Contact has no field Addresses`; `TestEqualNumbersKeepTheirOwnPhoneTypes` pins
the per-position TEL types, and `TestContactSaveStoresEveryAddressRow`,
`TestContactAddressRowAddAndRemove` and
`TestContactEditRendersOneRowGroupPerAddress` pin the server half.

**Review:** lane C verdict **OK with notes**; the multi-address work passed with
no P0/P1, and the address-row accessibility fix that landed in the same merge was
verified separately (`TestContactAddressRowLabelledOneSubmitsIndexZero`).

**Decided rule held:** "preserve the extra ADRs verbatim and edit only the
first" was not chosen; every address is modelled, added, edited and removed end
to end.
