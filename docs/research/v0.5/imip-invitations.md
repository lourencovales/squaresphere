# iMIP invitations design (v0.5)

**Status:** design (ticket 05). Fixes the model, MIME, identity, sequencing,
and receive/RSVP rules so tickets 06–08 implement one coherent design.

**Scope:** client-side, email-based invitations (iMIP, [RFC 6047]). The
reference CalDAV server advertises no `schedule-outbox`, so there is no
server-side scheduling ([`radicale-calendar-capabilities.md`](./radicale-calendar-capabilities.md)).
Everything here is the webmail acting as a minimal CUA: it writes
`text/calendar` parts into outgoing mail via `internal/compose`, sends with
`internal/smtp`, and parses incoming parts via `internal/mailparse`.

Sources are cited to the RFC text at rfc-editor.org. Direct-source claims say
which section; any researcher inference is labelled **[inference]**.

---

## Decisions taken

Approved before implementation (2026-10-11):

- **Implementation order:** model (`06`) → send (`07`) → receive/RSVP (`08`).
- **Incoming `REQUEST` (user is attendee):** do not write anything to the
  calendar on arrival — present an Accept / Tentative / Decline prompt and act
  only on the user's choice.
- **Organizer-side `REPLY`:** never mutate the stored event automatically; show
  the proposed `PARTSTAT` change and require the organizer to confirm, because
  without S/MIME the sender cannot be cryptographically verified.

---

## 0. Background the rules rest on

- iTIP is transport-independent scheduling ([RFC 5546]); iMIP is its email
  binding ([RFC 6047]). Methods in scope: `REQUEST`, `CANCEL` (organizer →
  attendees) and `REPLY` (attendee → organizer) ([RFC 5546] §1.4, §3.2.2,
  §3.2.3, §3.2.5).
- In an iMIP message the `ORGANIZER`/`ATTENDEE` values **MUST be `mailto:`
  URIs**, and the organizer/attendee **MUST NOT** be inferred from the RFC 5322
  `From`/`Sender`/`Reply-To` headers — the relevant address is only in the
  `text/calendar` part ([RFC 6047] §2.3).
- A `text/calendar` MIME part **MUST** carry the `method` parameter, and its
  value **MUST** equal the `METHOD` property inside the VCALENDAR; a
  `text/calendar` part without `method` is **not** an iMIP part ([RFC 6047]
  §2.4; [RFC 5545] §3.7.2).

---

## 1. Calendar model

Today `calendar.Event` ([`internal/calendar/event.go`](../../../internal/calendar/event.go))
retains the raw `VEVENT` (`e.raw`) and `Encode`/`component()` clone it, so
`ORGANIZER`, `ATTENDEE` and `SEQUENCE` already survive a parse/encode round-trip
**as unmodelled properties**. But they are invisible to the app, and a
group-scheduled event needs first-class state. Model them explicitly.

### 1.1 New types and fields

```go
// Organizer is the VEVENT ORGANIZER (RFC 5545 §3.8.4.3). Address is a bare
// mailbox; it is encoded as a mailto: cal-address.
type Organizer struct {
    Address string // e.g. "alice@example.com"
    CN      string // display name, optional
}

// Attendee is one VEVENT ATTENDEE (RFC 5545 §3.8.4.1) with the parameters we
// surface. Zero values mean "use the RFC default"; see the encode rule below.
type Attendee struct {
    Address  string   // bare mailbox; encoded as mailto:
    CN       string   // CN, optional
    Role     string   // ROLE: CHAIR, REQ-PARTICIPANT (default), OPT-PARTICIPANT, NON-PARTICIPANT
    PartStat string   // PARTSTAT: NEEDS-ACTION (default), ACCEPTED, DECLINED, TENTATIVE, DELEGATED
    RSVP     bool     // RSVP: default FALSE
    CUTYPE   string   // CUTYPE: INDIVIDUAL (default), GROUP, RESOURCE, ROOM, UNKNOWN
}

// On Event:
//   Organizer *Organizer // nil = not a group-scheduled event
//   Attendees []Attendee
//   Sequence  int        // SEQUENCE; 0 for a new event (RFC 5545 §3.8.7.4)
```

Parameter semantics and defaults are fixed by [RFC 5545]: `PARTSTAT` §3.2.12
(for VEVENT the values are `NEEDS-ACTION`, `ACCEPTED`, `DECLINED`, `TENTATIVE`,
`DELEGATED`; default `NEEDS-ACTION`), `ROLE` §3.2.16 (default
`REQ-PARTICIPANT`), `RSVP` §3.2.17 (default `FALSE`), `CUTYPE` §3.2.3 (default
`INDIVIDUAL`), `CN` §3.2.2. A group-scheduled component requires an
`ORGANIZER` and at least one `ATTENDEE` in `REQUEST`/`CANCEL` ([RFC 5546]
§3.2.2, §3.2.5); a component with neither organizer nor attendees is a
personal event and stays as today (organizer/attendees nil/empty).

We deliberately do **not** model the delegation parameters (`DELEGATED-FROM`,
`DELEGATED-TO`, `SENT-BY`, [RFC 5545] §3.2.4/§3.2.5/§3.2.18) — see §6. Because
§1.3 rebuilds each `ORGANIZER`/`ATTENDEE` property from the modelled fields,
those parameters (and other unmodelled ones: `MEMBER`, `DIR`, `LANGUAGE`) are
**dropped on re-encode**, not preserved from the parsed source. The design's
"out of scope ⇒ preserved" intent holds only for fully unmodelled properties
(e.g. `CATEGORIES`); it does not hold for parameters on the lines we rebuild.

### 1.2 Parse

In `parseEvent`, read `ORGANIZER` (single) and every `ATTENDEE` (repeatable),
plus `SEQUENCE`. Reading the parameters via `go-ical`'s `Params` is exact:
`Prop.Props.Get(ical.PropOrganizer)`, `Props.Values(ical.PropAttendee)` (a
`VEVENT` may carry many `ATTENDEE` lines — [RFC 5545] §3.8.4.1), and
`Props.Get(ical.PropSequence).Int()`. Constants already exist in the pinned
`go-ical`: `ical.PropOrganizer`, `ical.PropAttendee`, `ical.PropSequence`,
`ical.PropDateTimeStamp`, and `ical.ParamCommonName`,
`ical.ParamCalendarUserType`, `ical.ParamParticipationStatus`, `ical.ParamRole`,
`ical.ParamRSVP`. **[inference]** (verified against pkg.go.dev for the pinned
commit `439c63cef608`; the repo's version is `v0.0.0-20240127095438-fc1c9d8fb2b6`).

Malformed `SEQUENCE` / a missing `ORGANIZER` must not fail the whole event the
way a missing `DTSTART` does: treat a non-integer `SEQUENCE` as `0` and log it
as a per-event problem (the existing per-event-resilient parse already supports
this pattern).

### 1.3 Encode, and surviving the merge-on-edit path (ticket 01)

`component()` already builds from a clone of `e.raw` and then overwrites the
modelled properties — this **is** the merge-on-edit path: the form edits only
`Summary`/`Start`/`End`/…, and everything else comes through from the parsed
master. The new fields must be written there exactly like `Status`, because a
clone of `raw` still contains the *old* `ORGANIZER`/`ATTENDEE`/`SEQUENCE` lines:

- `props.Set(organizerProp)` for the organizer; `props.Del(ical.PropOrganizer)`
  when nil.
- **`props.Del(ical.PropAttendee)` first, then `props.Add(...)` once per
  attendee.** `Props.Set` replaces the whole slice for a name and `Props.Add`
  appends (`go-ical` `Props`); without the `Del`, the cloned `raw` attendees
  would be duplicated. Preserve the master's attendee order so a no-op save is
  byte-stable.
- `props.Set(sequenceProp)` (and `Del` when 0, to match the "MUST be present if
  >0; MAY be present if 0" rule of [RFC 5546] §3.2.2).

`CN`/`ROLE`/`PARTSTAT`/`RSVP`/`CUTYPE` are emitted **only when non-default**
except `PARTSTAT`, which is always emitted (it is the field attendees and
organizers fight over), and `RSVP=TRUE` emitted only when true. `ATTENDEE` and
`ORGANIZER` values are written as `mailto:` + address ([RFC 6047] §2.3).

`DTSTAMP` handling is unchanged: `component()` sets it only when absent, so a
stored resource keeps its authored stamp. The outgoing iTIP copy sets a fresh
one (§4).

**Critical seam:** `Encode` deliberately drops `METHOD` and only emits
`VERSION`/`PRODID`/`VTIMEZONE`/`VEVENT` (see its doc comment). A stored
resource is not an iTIP message. The send ticket therefore needs a **separate
encode path** (or an option on `Encode`) that sets `CALSCALE`/`METHOD:<method>`
at the VCALENDAR level, because [RFC 6047] §2.4 requires the `METHOD` property
to match the Content-Type `method` parameter.

---

## 2. MIME structure

### 2.1 What the RFCs require

- Human-readable fallback is expected: "scheduling messages SHOULD be sent with
  an alternative, human-readable form"; `multipart/alternative` with `text/plain`
  + `text/calendar` is the RFC's own example ([RFC 6047] §2.4, §4.2).
- The calendar part's `Content-Type` is `text/calendar; method=<METHOD>;
  component=vevent`, `charset=UTF-8` **MUST** be present if the body is not
  pure US-ASCII ([RFC 6047] §2.4). `component` is optional; `vevent` is the
  value.
- A single-component message may instead be a bare `text/calendar` body, or a
  `text/calendar` **attachment** (`Content-Disposition: attachment;
  filename="invite.ics"`) — the RFC permits both (§2.6, §4.4–§4.6), and the
  `.ics` extension comes from [RFC 5545] §8.1.
- `multipart/alternative` **MUST NOT** hold two slightly different iCalendar
  objects ([RFC 6047] §2.4).

### 2.2 What actually works in clients (decisive)

The attachment form is a trap on the dominant client: Microsoft documents that
when the `text/calendar` part has `Content-Disposition: attachment`, Outlook
**treats it as an attachment and not as an iMIP message** (MS-STANOICAL,
"[RFC6047] Section 4.6 …"). Outlook's own export puts `text/calendar` inside
`multipart/alternative` with **no** `Content-Disposition`. CalConnect's
DEVGUIDE likewise instructs: include both `text/plain` and `text/calendar` and
**wrap them in `multipart/alternative`**, with `method` matching the `METHOD`
property. The classic Exchange-compatibility write-up (mavetju.org) shows the
same: a `multipart/alternative` message with a disposition-less
`text/calendar` part and a top-level `Content-Class:
urn:content-classes:calendarmessage` header yields Outlook's
Accept/Decline buttons, whereas a `multipart/mixed` + attachment does not.

**Decision:** send the calendar part **inline inside `multipart/alternative`,
with no `Content-Disposition`** (not as an attachment). This is compatible with
[RFC 6047] §2.4/§4.2 and with the clients that matter.

### 2.3 The exact outgoing messages

`REQUEST` (organizer → each attendee):

```
Content-Type: multipart/alternative; boundary="b"
Content-Class: urn:content-classes:calendarmessage   ; MS/Exchange hint, harmless elsewhere

--b
Content-Type: text/plain; charset=utf-8

Invitation: Project sync
When: 2026-06-01 15:00–15:30 (UTC)
Organizer: Alice <alice@example.com>

--b
Content-Type: text/calendar; method=REQUEST; component=vevent; charset=utf-8

BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//git.assilvestrar.club//webmail//EN
METHOD:REQUEST
BEGIN:VEVENT
UID:calsrv.example.com-...@example.com
SEQUENCE:0
DTSTAMP:20260520T120000Z
ORGANIZER;CN=Alice:mailto:alice@example.com
ATTENDEE;CN=Bob;ROLE=REQ-PARTICIPANT;PARTSTAT=NEEDS-ACTION;RSVP=TRUE;CUTYPE=INDIVIDUAL:mailto:bob@example.net
DTSTART:20260601T150000Z
DTEND:20260601T153000Z
SUMMARY:Project sync
END:VEVENT
END:VCALENDAR

--b--
```

`CANCEL` (organizer → affected attendees): same shape, `method=CANCEL`, and the
VEVENT carries `STATUS:CANCELLED`, a **bumped `SEQUENCE`**, and the
attendees being removed ([RFC 5546] §3.2.5). Cancelling the whole event sets
`STATUS:CANCELLED`; uninviting a single attendee omits `STATUS` and lists only
that attendee (§4.2.10).

`REPLY` (attendee → organizer only): same shape, `method=REPLY`, sent to the
organizer's address, and the VEVENT carries only `ORGANIZER`, the replying
`ATTENDEE` (with the new `PARTSTAT`), `UID`, `SEQUENCE` (echoed, or omitted if
0), and `DTSTAMP` ([RFC 5546] §3.2.3). A `REPLY` **MUST NOT** carry other
attendees and **MUST NOT** bump `SEQUENCE` (§2.1.4, §3.2.3).

`Content-Transfer-Encoding`: the inline parts are written 8-bit; RFC 6047 §2.5
requires quoted-printable/base64 only when the object cannot survive 7-bit
transport, which does not apply to our submission path.

**Filename:** only relevant if a client re-attaches the part; the `.ics`
extension is the registered one ([RFC 5545] §8.1). We set no filename because we
send no attachment (per §2.2).

### 2.4 What `compose.Write` can and cannot express, and the smallest change

`internal/compose/message.go`:

- Can: top-level headers (so `Content-Class` already works via
  `Message.Headers`), a `multipart/alternative` of `text/plain` + `text/html`,
  and `multipart/mixed` with base64 attachments whose Content-Type params are
  preserved. `writeAttachment` → `CreateAttachment` **forces
  `Content-Disposition: attachment`** — i.e. exactly the Outlook-breaking form.
- Cannot: a third non-attachment `text/calendar` part inside the alternative;
  `writeAlternative` hard-codes plain-then-HTML, and the mixed path's
  `CreateInline()` only wraps those two.

**Smallest change [inference]:** add one field to `compose.Message` and teach
`Write` to place it as the **last** part of the alternative (last = the most
preferred representation inside `multipart/alternative`, [RFC 2046]; matches
[RFC 6047] §4.2 where the calendar part follows the plain text):

```go
// CalendarPart is an inline text/calendar body (an iMIP message part).
type CalendarPart struct {
    Method    string // REQUEST, CANCEL, REPLY
    Component string // VEVENT
    Data      []byte // the full VCALENDAR
}
// Message gains: Calendar *CalendarPart
```

- Build the alternative whenever `Calendar != nil`, even with only `Text` set
  (today the alternative branch needs both `Text` and `HTML`).
- Emit the calendar part with `SetContentType("text/calendar", map[string]string{
  "charset":"utf-8", "method": c.Method, "component": c.Component})` and **no**
  `Content-Disposition`.
- When attachments are also present, wrap that alternative in `multipart/mixed`
  (the existing mixed container) with the attachments as siblings.

This is a `compose`-local change (no new dependency) and does not disturb the
existing plain/HTML/attachment behaviour when `Calendar == nil`.

---

## 3. Identity mapping

`store.Identity` carries `DisplayName`, `Address`, `ReplyTo`
([`internal/store/identities.go`](../../../internal/store/identities.go)).

- **`From`** = the chosen send-as identity: `DisplayName <Address>`.
- **`ORGANIZER`** = `mailto:` + the **same** identity's `Address`, `CN` =
  `DisplayName`. RFC 6047 §2.3 fixes the `mailto:` form; CalConnect's DEVGUIDE
  fixes the practice ("use the organizer's email address as both the SMTP MAIL
  FROM and the ORGANIZER value").
- **`Reply-To`** = the identity's `ReplyTo` if set, else the organizer address
  ([RFC 6047] §1: `Reply-To` "typically contains the email address of the
  originator").
- **When they differ:** the identity chosen at creation becomes the event's
  `ORGANIZER` and is persisted with the event. On a later send, if the selected
  identity's `Address` does not equal the stored `ORGANIZER` address, do **not**
  silently rewrite `ORGANIZER` (that would be "changing the organizer", which
  requires a bumped `SEQUENCE` and effectively a new authority — [RFC 5546]
  §3.2.2.4). Pin: **the send UI defaults to the identity matching the stored
  `ORGANIZER`; a non-matching identity is either refused (no matching identity
  → offer to add one) or, if the user explicitly confirms, treated as a
  deliberate re-organize and sent with `SEQUENCE` bumped.** `REPLY` is always
  sent `From` the attendee identity whose address equals the user's `ATTENDEE`
  entry, `To` the organizer's address.

(Today only the event's *creator* identity is relevant; multi-user access to a
calendar is out of scope.)

---

## 4. SEQUENCE and DTSTAMP

### 4.1 SEQUENCE

[RFC 5545] §3.8.7.4: starts at 0, monotonically incremented by the organizer's
CUA on significant revisions. [RFC 5546] §2.1.4 and §3.2.2 spell out the
iTIP rules:

| Trigger | Rule |
| --- | --- |
| First invite / first save with attendees | Send `method=REQUEST`, `SEQUENCE` = stored value (0 for a new event). No bump from "nothing" to "0". |
| Save changes a **trigger property**: `DTSTART`, `DTEND`, `DURATION`, `RRULE`, `RDATE`, `EXDATE`, `STATUS` | **`SEQUENCE` += 1**, send `REQUEST` ([RFC 5546] §2.1.4, MUST). |
| Save changes the **attendee list** (add/remove) | Treat as significant: `SEQUENCE` += 1; send `REQUEST` (and a `CANCEL` to a removed attendee, §4.2.10). |
| Save changes `LOCATION` (or anything the organizer judges affects participation) | **`SEQUENCE` += 1** ([RFC 5546] §2.1.4: increment is required when the change "jeopardize[s] the validity of the participation status"; it names a distant-location move as the example). |
| Save changes only cosmetic fields (`SUMMARY`, `DESCRIPTION`) on an already-sent event | No bump. Send `REQUEST` with the **same** `SEQUENCE` (an update/reconfirmation, [RFC 5546] §3.2.2.2) **only** if re-confirmation is wanted, e.g. re-set `RSVP=TRUE`; otherwise send nothing. |
| `CANCEL` | **`SEQUENCE` += 1** ([RFC 5546] §2.1.4: "MUST be incremented each time the Organizer uses the ADD or CANCEL methods"; §3.2.5). |
| `REPLY` / `REFRESH` / `COUNTER` | **Never** bump ([RFC 5546] §2.1.4). A `REPLY` echoes the `SEQUENCE` it is answering (§3.2.3). |

The persisted `SEQUENCE` lives on the stored VEVENT, so the next send knows what
to bump. **[inference on the LOCATION/attendee-list rows]**: §2.1.4 states the
mandatory set and permits (does not mandate) other increments; the table pins
our conservative choice. Rule for tickets 07–08: **bump iff `SEQUENCE` changes
are needed for one of the rows above; a save that sends no mail MUST NOT bump
`SEQUENCE`.**

### 4.2 DTSTAMP

[RFC 5545] §3.8.7.2: when the object carries `METHOD`, `DTSTAMP` is the time
**that iCalendar instance was created** (distinct from the store's
`LAST-MODIFIED`/`CREATED`). Therefore:

- Set `DTSTAMP = time.Now().UTC()` on the outgoing copy, **once per iTIP
  message**, at the moment the message is built (REQUEST, CANCEL and REPLY
  each get a fresh value).
- The send path must **override** the stored VEVENT's `DTSTAMP` (which
  `component()` preserves) rather than reuse it.
- `DTSTAMP` is the sequencing tie-breaker when `UID`/`RECURRENCE-ID`/`SEQUENCE`
  all match — [RFC 5546] §2.1.5 rule 4 — so it must be current, not the store's.
- A plain save that sends no mail changes neither `SEQUENCE` nor `DTSTAMP` in
  any way that matters to attendee CUAs.

---

## 5. Receive / RSVP rules

### 5.1 Recognition (the seam in `internal/mailparse`)

`mailparse.Parse`/`Open` classify text leaves: `text/plain` → `Message.Plain`,
`text/html` → `Message.HTML`, **everything else → `Attachment`**
([`internal/mailparse/walk.go`](../../../internal/mailparse/walk.go)
`walkLeaf`, default case). A `text/calendar` part with no `Content-Disposition`
is therefore surfaced as `Attachment{ContentType:"text/calendar", Inline:true,
Section:[…]}`, and its **bytes are drained, not kept**. So:

1. Detection = scan `Message.Attachments` for a part whose lowercased
   `ContentType` has media type `text/calendar` **and** a `method` parameter
   (the parameter is not currently stored on `Attachment`, so either the parser
   must keep it or the receive path must re-read the part header). Per
   [RFC 6047] §2.4, a `text/calendar` part without `method` is **not** an iMIP
   part and is ignored. **[inference]** Add a small `mailparse` field (e.g.
   `Message.Calendars []CalendarPart{Method, Component string; Data []byte}`)
   populated for `text/calendar` parts, fetching their bytes the same way the
   parser already fetches inline text (bounded by `MaxPartBytes`); alternative
   is to fetch by `Section` in the IMAP layer. Either way the calendar body
   must be decoded (transfer-encoding + charset) like any text part.
2. Parse the VCALENDAR (`calendar.Parse`), require `METHOD` == the part's
   `method` parameter ([RFC 6047] §2.4), and map `METHOD` → handler. Unknown
   methods are ignored (iTIP fallback: reply with `REQUEST-STATUS:3.14` only if
   the user asks; we just log — [RFC 5546] §5.1.1).

### 5.2 Who the user is (address correlation, not headers)

The user's addresses are their **send-as identities**. Correlate the VCALENDAR's
`mailto:` `ATTENDEE`/`ORGANIZER` values against those addresses
([RFC 6047] §2.3: never trust `From`):

- User appears as an `ATTENDEE` → an incoming `REQUEST`/`CANCEL` (organizer
  acting on the user).
- User appears as the `ORGANIZER` → an incoming `REPLY` (attendee acting on the
  user's event).

[RFC 5546] §3.7.2 is the matching algorithm when a group address is involved
(prefer `CUTYPE=INDIVIDUAL`); we treat groups as out of scope and match
individual mailboxes.

### 5.3 Dispatch and state

- **`REQUEST` (user is attendee):** find the stored event by `UID` (+
  `RECURRENCE-ID` when present — out of scope v1). Apply the newer-wins rule
  (§5.4): replace stored `ORGANIZER`/`ATTENDEE`/`SEQUENCE`/times from the
  message, but **preserve the user's own `PARTSTAT`** if they already replied —
  [RFC 5546] §2.1.5 warns an organizer may not have received the final reply.
  A new `UID` creates a pending invitation (auto-add or prompt; product choice,
  not pinned here). `STATUS` from the message is stored as-is.
- **`REPLY` (user is organizer):** load the stored event by `UID`; apply
  newer-wins on `SEQUENCE` then `DTSTAMP` (§5.4). Update **only** the stored
  `ATTENDEE` whose address equals the `REPLY`'s single `ATTENDEE` address, setting
  `PARTSTAT` (and `CN` if the reply supplies one). If the reply's address is not
  a stored attendee, it is a party-crasher: ignore for v1, or offer to add
  ([RFC 5546] §3.2.3). Never let a `REPLY` from a different address mutate
  another attendee's `PARTSTAT` ([RFC 6047] §2.2.1 authorization).
- **`CANCEL` (user is attendee):** mark the stored event `STATUS:CANCELLED`
  (or delete), only if the `CANCEL`'s `SEQUENCE` ≥ the stored one
  ([RFC 5546] §3.2.5, §4.2.9 "messages related to a previously cancelled event
  MUST be ignored"). An unknown `UID` with `SEQUENCE > 0` may be held
  ([RFC 5546] §5.2.1); pin: log and ignore for v1.
- All state changes happen against the user's stored calendar resource (DAV
  `PUT`), so a `REPLY` updates the master the organizer owns.

### 5.4 Matching a REPLY (newer-wins)

[RFC 5546] §2.1.5:
1. Primary key = `UID` (+ `RECURRENCE-ID` to reference an instance).
2. Secondary key = `SEQUENCE`; the highest value obsoletes lower ones.
3. For replies, the `SEQUENCE` is the revision being answered; the highest
   `SEQUENCE` reply wins.
4. Same `UID`+`RECURRENCE-ID`+`SEQUENCE` → `DTSTAMP` tie-break, latest wins.

So the organizer stores the `SEQUENCE`/`DTSTAMP` of each attendee's latest reply
and discards an out-of-order older reply. **Pin for v1:** persist per-attendee
last-response `SEQUENCE`+`DTSTAMP` alongside the event (or at least compare
against the stored event `SEQUENCE`); drop a `REPLY` whose `SEQUENCE` is below
the stored revision.

### 5.5 RSVP → PARTSTAT

The attendee's UI choice maps 1:1 to the `REPLY` `ATTENDEE;PARTSTAT` and to the
stored attendee entry ([RFC 5545] §3.2.12; [RFC 5546] §3.2.3):

| UI | PARTSTAT |
| --- | --- |
| Accept | `ACCEPTED` |
| Tentative | `TENTATIVE` |
| Decline | `DECLINED` |

`DELEGATED` is accepted on receipt and stored verbatim, but the UI never sends it
(§6). A subject-less inbound `REQUEST` still yields `PARTSTAT=NEEDS-ACTION` for
the user until they respond.

---

## 6. Out of scope and risks

**Out of scope (do not implement in tickets 06–08):** properties the model does
not touch (e.g. `CATEGORIES`) survive a round-trip on the retained raw
component, but parameters on the `ORGANIZER`/`ATTENDEE` lines the model rebuilds
are dropped on re-encode (§1.4):

- **Delegation** — `DELEGATED-FROM`, `DELEGATED-TO`, `SENT-BY` and the
  delegation `REQUEST`/`REPLY` flows ([RFC 5545] §3.2.4/§3.2.5/§3.2.18;
  [RFC 5546] §3.2.2.3, §4.2.5–4.2.7). `PARTSTAT=DELEGATED` is stored if received
  but never generated. These parameters are **dropped** when the webmail
  re-encodes an event, because it rebuilds the attendee/organizer lines (§1.4);
  ticket `08`'s REPLY-apply path must merge them (by cal-address) if it rewrites
  an attendee, or it will lose a foreign client's delegation state.
- **Per-instance (`RECURRENCE-ID`) invitations** — instance-level
  `REQUEST`/`REPLY`/`CANCEL` ([RFC 5546] §3.7.1, §4.4). v1 sends/cancels the
  whole series. The model already carries `RecurrenceID` for overrides; when set,
  the invitation code may attach `RECURRENCE-ID`, but no series-splitting UI.
- **iTIP `COUNTER`/`DECLINECOUNTER`, `REFRESH`, `ADD`** and all `VTODO`/
  `VJOURNAL`/`VFREEBUSY` methods ([RFC 5546] §1.4, §3.4, §3.5).
- **S/MIME signing/encryption** — [RFC 6047] §2.2.2/§3 says authentication
  **MUST** use S/MIME and that unsigned messages "may not be trusted". We cannot
  sign. This is a real, documented gap (see risks).
- **CalDAV server-side scheduling** (none on the reference server;
  [`radicale-calendar-capabilities.md`](./radicale-calendar-capabilities.md)).

**Risks and mitigations:**

- **Spoofable mail.** Without S/MIME we cannot cryptographically prove sender
  authority ([RFC 6047] §2.2.2, §3). Mitigate: correlate `ORGANIZER`/`ATTENDEE`
  to known addresses (§5.2), require user confirmation before an organizer-side
  `REPLY` mutates a master, and record the gap in the release notes. Never
  auto-apply a `CANCEL`/`REQUEST` from an address that is not the stored
  organizer/attendee.
- **Clients that ignore the calendar part.** CalConnect and Microsoft both warn
  that some clients render `text/calendar` as an attachment or ignore it (e.g.
  Google Calendar has known gaps with `multipart/alternative` invites). We always
  ship the `text/plain` fallback (§2.3) so the human still gets the details.
- **The attachment trap.** Sending `text/calendar` with
  `Content-Disposition: attachment` makes Outlook treat it as a plain
  attachment, not an invitation (MS-STANOICAL). This is why §2.2 pins the
  disposition-less `multipart/alternative` form and why `compose.Message` gains a
  dedicated `CalendarPart` rather than reusing `Attachment`.
- **Partial sends.** The DAV write (`PUT`) can succeed while SMTP fails, leaving
  `SEQUENCE` bumped with no mail out. Pin the order: **write the DAV resource
  first, then build+bump+send**, and on send failure surface the error and allow
  a retry that resends with the same `SEQUENCE` (idempotent for the attendee).
  Consider sending before bumping only if the stored `SEQUENCE` is not yet
  advanced.
- **`Content-Class` is Microsoft-specific.** `urn:content-classes:calendarmessage`
  is an Exchange/Outlook message class, not an RFC 6047 element; it improves
  Outlook and is ignored elsewhere. Safe to always set.
- **Timezone correctness.** Any `TZID` in `DTSTART`/`DTEND` requires the matching
  `VTIMEZONE` in the outgoing object ([RFC 5546] §3.1.2). `calendar.Encode`
  already carries referenced `VTIMEZONE`s; the new iTIP encode path must keep
  doing so.

**Missing evidence / to confirm during implementation (not decided here):**

- Whether the DAV layer can fetch an event by `UID` efficiently (a
  `calendar-query` on `UID` vs. scanning the collection) — needed for REPLY
  matching (§5.4). Not verified in this design pass.
- Whether `go-message`'s inline writer faithfully emits arbitrary Content-Type
  parameters (`method`, `component`) — believed yes from `InlineHeader.SetContentType`,
  to be asserted by a `compose` unit test in ticket 07.
- Real end-to-end behaviour in the specific target clients (Outlook desktop,
  Thunderbird, Gmail) — not tested here; the browser-smoke harness likely cannot
  cover a mail client, so this stays a manual check.

---

## References (primary)

- [RFC 6047] iMIP — https://www.rfc-editor.org/rfc/rfc6047.txt (§2.3, §2.4,
  §2.5, §2.6, §3, §4.2, §4.4–§4.6).
- [RFC 5546] iTIP — https://www.rfc-editor.org/rfc/rfc5546.txt (§1.3, §1.4,
  §2.1.4, §2.1.5, §3.2.2, §3.2.3, §3.2.5, §3.7.2, §5.1.1, §5.2.1, §6).
- [RFC 5545] iCalendar — https://www.rfc-editor.org/rfc/rfc5545.txt (§3.2.2,
  §3.2.3, §3.2.12, §3.2.16, §3.2.17, §3.7.2, §3.8.4.1, §3.8.4.3, §3.8.7.2,
  §3.8.7.4, §8.1).
- [RFC 2046] MIME Part Two (multipart/alternative ordering) —
  https://www.rfc-editor.org/rfc/rfc2046.
- MS-STANOICAL, "[RFC6047] Section 4.6 …" — attachment-dispositioned
  `text/calendar` is not treated as iMIP by Outlook.
- MS Exchange, `urn:content-classes:calendarmessage` content class.
- CalConnect DEVGUIDE, iMIP best practices / introduction.
- mavetju.org, "Exchange compatible ICAL invitations" (worked example of
  `multipart/alternative` + `Content-Class`).
