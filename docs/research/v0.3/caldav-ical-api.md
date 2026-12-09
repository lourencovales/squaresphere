# Research: go-webdav `caldav` + `go-ical` API surface and recurrence expansion for an agenda window

Ticket: `.scratch/webmail-v0.3/record.md#01-gowebdav-caldav-ical-research`
Repo module: `git.assilvestrar.club/lourenco/squaresphere` (Go 1.27)
Pinned: `github.com/emersion/go-webdav v0.7.0` (go.mod, `go.sum`)
Transitive (module graph, `go.sum`): `github.com/emersion/go-ical v0.0.0-20240127095438-fc1c9d8fb2b6`, `github.com/teambition/rrule-go v1.8.2`

Scope note: this is a desk review of the library source and official docs. I did **not** run a Go build or execute any code (no toolchain use in this task); every signature below is quoted from the pinned/upstream source or pkg.go.dev. Claims that are not directly in source are labelled *inference*.

---

## Summary

`caldav.Client` (v0.7.0) gives exactly the six methods the ticket names — `FindCalendarHomeSet`, `FindCalendars`, `QueryCalendar`, `MultiGetCalendar`, `GetCalendarObject`, `PutCalendarObject` — plus delete/copy/move inherited from the embedded `webdav.Client` (`RemoveAll`, `Copy`, `Move`). `go-ical` parses RRULE/RDATE/EXDATE and, via `Component.RecurrenceSet(loc)`, builds a `rrule.Set` from the *pinned* `teambition/rrule-go` v1.8.2, which does support `COUNT`/`UNTIL` and windowed expansion (`Set.Between`). **Recurrence expansion for an agenda window is practical with no new dependency**, *provided* we (a) resolve TZID via IANA names / `time/tzdata`, and (b) write our own handling for `RECURRENCE-ID` overrides and `RANGE=THISANDFUTURE`, which neither `go-ical` nor `rrule-go` implements.

---

## Findings

### 1. `caldav.Client` construction and discovery

**Claim:** `caldav.NewClient(c webdav.HTTPClient, endpoint string) (*Client, error)`; `Client` embeds `*webdav.Client`.
**Sources:** [caldav/client.go @ v0.7.0](https://github.com/emersion/go-webdav/blob/v0.7.0/caldav/client.go), [pkg.go.dev caldav](https://pkg.go.dev/github.com/emersion/go-webdav/caldav).
**Support:** direct evidence. **Confidence:** high.
Auth is configured on the `webdav.HTTPClient` via `webdav.HTTPClientWithBasicAuth(c, user, pass)` ([webdav/client.go @ v0.7.0](https://github.com/emersion/go-webdav/blob/v0.7.0/client.go)).

**Claim:** Discovery chain is `webdav.Client.FindCurrentUserPrincipal(ctx) → (string, error)`, then `Client.FindCalendarHomeSet(ctx, principal) (string, error)`, then `Client.FindCalendars(ctx, calendarHomeSet) ([]Calendar, error)`.
**Sources:** [caldav/client.go](https://github.com/emersion/go-webdav/blob/v0.7.0/caldav/client.go), [webdav/client.go](https://github.com/emersion/go-webdav/blob/v0.7.0/client.go).
**Support:** direct evidence. **Confidence:** high.
`FindCalendarHomeSet` does a PROPFIND for `calendar-home-set` and returns `prop.Href.Path` (path only, not absolute URL). `FindCalendars` does a Depth:1 PROPFIND, keeps only responses whose `resourcetype` contains `calendar`, and returns `[]Calendar{Path, Name, Description, MaxResourceSize, SupportedComponentSet}`.

### 2. Read/query methods and their signatures (v0.7.0)

All confirmed from source and pkg.go.dev:

| Method | Signature |
|---|---|
| GetCalendarObject | `func (c *Client) GetCalendarObject(ctx context.Context, path string) (*CalendarObject, error)` |
| QueryCalendar | `func (c *Client) QueryCalendar(ctx context.Context, calendar string, query *CalendarQuery) ([]CalendarObject, error)` |
| MultiGetCalendar | `func (c *Client) MultiGetCalendar(ctx context.Context, path string, multiGet *CalendarMultiGet) ([]CalendarObject, error)` |
| PutCalendarObject | `func (c *Client) PutCalendarObject(ctx context.Context, path string, cal *ical.Calendar) (*CalendarObject, error)` |

**Sources:** [caldav/client.go](https://github.com/emersion/go-webdav/blob/v0.7.0/caldav/client.go), [pkg.go.dev caldav](https://pkg.go.dev/github.com/emersion/go-webdav/caldav).
**Support:** direct evidence. **Confidence:** high.

Behaviour notes (direct evidence from source):
- `QueryCalendar` issues an HTTP `REPORT` with `Depth: 1` and a `calendar-query` body; `MultiGetCalendar` issues a `REPORT` with `calendar-multiget`. `MultiGetCalendar` with an empty `Paths` slice falls back to a single `Href{Path: path}`.
- Both decode the response body with `ical.NewDecoder(...).Decode()` into `CalendarObject.Data` (`*ical.Calendar`).
- `GetCalendarObject` uses HTTP `GET` with `Accept: text/calendar` and rejects a non-`text/calendar` `Content-Type`.
- `PutCalendarObject` encodes via `ical.NewEncoder`, sends `Content-Type: text/calendar`, and returns a `CalendarObject` populated from `Location`/`ETag`/`Content-Length`/`Last-Modified`. It does **not** send `If-Match`/`If-None-Match` — source contains `// TODO: add support for If-None-Match and If-Match`, and it buffers to a `bytes.Buffer` because some servers (Radicale) require `Content-Length`. *Implication (inference):* no optimistic-concurrency guard on PUT through this method; if we need If-Match we must do the request ourselves or use the server backend.
- `CalendarObject{Path, ModTime, ContentLength, ETag, Data *ical.Calendar}`.

### 3. `CalendarQuery` / `CompFilter` / `TextMatch` shape

**Claim:** Query/filter types:
```go
type CalendarQuery struct { CompRequest CalendarCompRequest; CompFilter CompFilter }
type CompFilter struct { Name string; IsNotDefined bool; Start, End time.Time; Props []PropFilter; Comps []CompFilter }
type PropFilter struct { Name string; IsNotDefined bool; Start, End time.Time; TextMatch *TextMatch; ParamFilter []ParamFilter }
type ParamFilter struct { Name string; IsNotDefined bool; TextMatch *TextMatch }
type TextMatch struct { Text string; NegateCondition bool }
type CalendarCompRequest struct { Name string; AllProps bool; Props []string; AllComps bool; Comps []CalendarCompRequest; Expand *CalendarExpandRequest }
type CalendarExpandRequest struct { Start, End time.Time } // added v0.7.0
type CalendarMultiGet struct { Paths []string; CompRequest CalendarCompRequest }
```
**Sources:** [caldav/caldav.go](https://github.com/emersion/go-webdav/blob/v0.7.0/caldav/caldav.go), [caldav/client.go](https://github.com/emersion/go-webdav/blob/v0.7.0/caldav/client.go).
**Support:** direct evidence. **Confidence:** high.

Notes:
- `Start`/`End` on `CompFilter`/`PropFilter` map to the CalDAV `<time-range>` element; `encodeCompFilter` only emits a `timeRange` when either bound is non-zero.
- `CalendarQuery` is `{CompRequest, CompFilter}`. `CompRequest` there is `CalendarCompRequest` (not the server-side `CalendarCompRequest` used by the `Backend` interface).
- `TextMatch` maps to `<text-match negate-condition="yes|no">`.
- `CalendarExpandRequest` (v0.7.0) is the CalDAV `<C:expand start=... end=...>` element inside `<calendar-data>`. When set in `CompRequest.Expand`, `QueryCalendar`/`MultiGetCalendar` ask the **server** to expand recurrences into individual instances ([RFC 4791 §9.6.5](https://www.rfc-editor.org/info/rfc4791/)). *Interpretation:* usable as a server-side expansion shortcut, but only where the remote server honours `expand`; must be treated as best-effort with a client-side fallback.
- `caldav.Filter(query *CalendarQuery, cos []CalendarObject) ([]CalendarObject, error)` and `caldav.Match(query CompFilter, co *CalendarObject) (bool, error)` exist for local filtering/matching without the network (added v0.4.0).

### 4. Delete / move / copy are inherited from the embedded `webdav.Client`

**Claim:** There is no `DeleteCalendarObject`/`MoveCalendarObject` on `caldav.Client`. Delete is `webdav.Client.RemoveAll(ctx, name string) error` (HTTP `DELETE`); move is `webdav.Client.Move(ctx, name, dest string, options *MoveOptions) error` (HTTP `MOVE`, sets `Destination` + `Overwrite`); copy is `webdav.Client.Copy(ctx, name, dest string, options *CopyOptions) error` (HTTP `COPY`, sets `Destination`, `Overwrite`, `Depth`).
**Sources:** [webdav/client.go @ v0.7.0](https://github.com/emersion/go-webdav/blob/v0.7.0/client.go), [caldav/client.go](https://github.com/emersion/go-webdav/blob/v0.7.0/caldav/client.go).
**Support:** direct evidence. **Confidence:** high.
`Client` embeds `*webdav.Client`, so these methods are promoted and callable directly on a `*caldav.Client`. `RemoveAll`/`Move`/`Copy` take a path/name string (the calendar object path). *Inference:* for CalDAV, deletion is DELETE on the object resource; there is no dedicated CalDAV-specific delete needed. `RemoveAll`'s name implies recursive deletion for collections, which is harmless for a single object resource.

### 5. `go-ical` recurrence: RRULE/RDATE/EXDATE only; COUNT/UNTIL via rrule-go

**Claim:** `Component.RecurrenceSet(loc *time.Location) (*rrule.Set, error)` returns the resolved recurrence set built from: RRULE (`Props.RecurrenceRule()`), DTSTART (`Props.DateTime(PropDateTimeStart, loc)`), every EXDATE property (`ruleSet.ExDate(...)`), and every RDATE property (`ruleSet.RDate(...)`). It returns `(nil, nil)` when there is no RRULE.
**Sources:** [go-ical components.go (439c63ce)](https://github.com/emersion/go-ical/blob/439c63cef608/components.go), [pkg.go.dev go-ical](https://pkg.go.dev/github.com/emersion/go-ical).
**Support:** direct evidence (read the function body). **Confidence:** high.

**Claim:** `Props.RecurrenceRule() (*rrule.ROption, error)` parses the RRULE string with `rrule.StrToROption(prop.Value)`; `rrule.ROption` exposes `Count`, `Until`, `Dtstart`, `Freq`, `Interval`, `Wkst`, and `By*` fields — i.e. **COUNT and UNTIL are supported** by the underlying parser.
**Sources:** [go-ical ical.go](https://github.com/emersion/go-ical/blob/439c63cef608/ical.go), [pkg.go.dev rrule-go](https://pkg.go.dev/github.com/teambition/rrule-go).
**Support:** direct evidence. **Confidence:** high.

**Claim:** `rrule.Set` supports `Between(after, before time.Time, inc bool) []time.Time` and `All()`, and the underlying `RRule` exposes `Between/After/Before/Iterator`. This is exactly the API for an agenda window; an infinite RRULE is bounded by the window via `Between`.
**Sources:** [pkg.go.dev rrule-go](https://pkg.go.dev/github.com/teambition/rrule-go), [rrule-go README](https://github.com/teambition/rrule-go).
**Support:** direct evidence. **Confidence:** high.

Caveats (flagged, see §6/§7):
- `RecurrenceSet` reads *one* datetime per EXDATE/RDATE `Prop`. RFC 5545 permits a comma-separated list of values in a single EXDATE/RDATE line. `exdateProp.DateTime(loc)` parses the entire `Value` as a single date-time (`time.ParseInLocation`), so a multi-value line would fail to parse. *Inference* from reading the source; not executed. Single-value-per-line properties work.
- RDATE with `VALUE=PERIOD` is not handled (only `DateTime`, which accepts DATE / DATE-TIME). *Inference* from source.

### 6. `RECURRENCE-ID` and `RANGE=THISANDFUTURE`: NOT implemented

**Claim:** Neither `go-ical` nor `rrule-go` processes `RECURRENCE-ID` or `RANGE=THISANDFUTURE`. `go-ical` defines the constant `PropRecurrenceID = "RECURRENCE-ID"` and the parameter `ParamRange = "RANGE"` but provides no logic to apply overrides. `RecurrenceSet` only consumes RRULE, RDATE, EXDATE.
**Sources:** [go-ical components.go](https://github.com/emersion/go-ical/blob/439c63cef608/components.go) (no RECURRENCE-ID/THISANDFUTURE code path), [go-ical pkg.go.dev constants](https://pkg.go.dev/github.com/emersion/go-ical), [rrule-go README/API](https://github.com/teambition/rrule-go).
**Support:** direct evidence (absence verified in the RecurrenceSet body and the public API; both expose only RRULE/RDATE/EXDATE). **Confidence:** high.

*What this means (researcher inference):* to render a correct agenda we must implement an override layer ourselves:
1. Group VEVENTs by UID. The master VEVENT (no RECURRENCE-ID) carries the RRULE; the others carry `RECURRENCE-ID` (+ optional `RANGE=THISANDFUTURE`).
2. Expand the master set over the window; drop instances whose start equals an EXDATE **or** a RECURRENCE-ID exception.
3. Re-insert the exception VEVENT(s) at their RECURRENCE-ID start (they may move the instance, change fields, or be `STATUS:CANCELLED` = cancelled).
4. `RANGE=THISANDFUTURE` modifies that instance and all subsequent ones — requires splitting the master rule at the RECURRENCE-ID and applying the override to the tail. This is the genuinely hard case and where most clients diverge.
None of this is provided; it is standard RFC 5545 §3.8.4.4 semantics, not a library feature.

### 7. `VTIMEZONE` / `TZID`: parsed but NOT used to build a `time.Location`

**Claim:** `Prop.DateTime(loc)` resolves a date-time as follows: defaults `loc` to `time.UTC`; if `VALUE=DATE` parse in `loc`; if the value ends in `Z` parse as UTC; otherwise, if a `TZID` parameter is present it calls `time.LoadLocation(tzid)` and errors if that fails; with no `TZID` it uses the supplied `loc`.
**Source:** [go-ical ical.go `Prop.DateTime`](https://github.com/emersion/go-ical/blob/439c63cef608/ical.go).
**Support:** direct evidence (function body). **Confidence:** high.

**Claim:** `go-ical` therefore resolves TZIDs from **Go's IANA tz database** (`time.LoadLocation`), not from the file's embedded `VTIMEZONE` component. In-file timezones are parsed structurally (the component and its props `TZID`/`TZNAME`/`TZOFFSETFROM`/`TZOFFSETTO`/`TZURL` exist) but are not converted into a `time.Location`.
**Sources:** [go-ical ical.go](https://github.com/emersion/go-ical/blob/439c63cef608/ical.go), [go-ical issue #10 "Reading in-file timezones"](https://github.com/emersion/go-ical/issues/10) (parser returns `unknown time zone local` for a non-IANA TZID), [go-ical issue #20 re TZID in VTIMEZONE](https://github.com/emersion/go-ical/issues/20), [DeepWiki go-ical timezone components](https://deepwiki.com/emersion/go-ical/7.4-timezone-components).
**Support:** direct evidence + issue corroboration. **Confidence:** high.

*Consequences (researcher inference, but strongly implied by the code path):*
- Most modern CalDAV servers (Radicale, Nextcloud, Fastmail, Google) emit IANA TZIDs (`Europe/Lisbon`, `America/New_York`). These resolve if the tz database is available.
- Non-IANA TZIDs (Outlook/Exchange Windows names like `W. Europe Standard Time`, or custom `local`) will **error** in `DateTime`, and the VTIMEZONE in the payload is not used as a fallback. We must either map such TZIDs to IANA names ourselves or handle the error.
- Guarantee tz availability by importing `time/tzdata` (embedded copy) — recommended for a server binary that shouldn't depend on OS tzdata ([pkg.go.dev time/tzdata](https://pkg.go.dev/time/tzdata)).
- `Event.DateTimeStart/DateTimeEnd(loc)` and `CalendarObject.Data` are all `*time.Location`-driven, so expansion must be done after resolving the TZID (or passing the right `loc`).
- **No third-party Go library was found that reliably converts `VTIMEZONE` → `time.Location`.** The ones surfaced either do the reverse (IANA → VTIMEZONE, e.g. `add2cal/timezones-ical-library`, JS) or parse VTIMEZONE without converting (`github.com/iswangwenbin/ical`). `arran4/golang-ical` parses typed recurrence props but explicitly "does not expand them into concrete occurrence dates" and its README asks for a co-maintainer.

### 8. Is a third library needed for expansion?

**Claim:** For the common path, no. `go-webdav/caldav` → `go-ical` → `rrule-go` already gives: parse RRULE with COUNT/UNTIL, attach DTSTART, add RDATE/EXDATE, and expand a window via `Set.Between`. `rrule-go` is already in our module graph at v1.8.2 (`go.sum`).
**Sources:** [go-ical components.go](https://github.com/emersion/go-ical/blob/439c63cef608/components.go), [pkg.go.dev rrule-go](https://pkg.go.dev/github.com/teambition/rrule-go), repo `go.sum`.
**Support:** direct evidence for the capability; inference for "no third library needed" given our requirements. **Confidence:** medium-high.

**Candidate third parties evaluated (name · licence · maintenance):**
- **`github.com/teambition/rrule-go`** — MIT (see repo `LICENSE`; the README's "License" paragraph has a copy-paste typo saying "Gear", but the licence file/badge is MIT). Latest tagged release **v1.8.2, 2023-01-13**; v1.6–v1.8 span 2020–2023, no newer tag on pkg.go.dev. *Maintenance: low activity but stable/settled; it's a port of python-dateutil's rrule and is the de-facto Go choice.* It is **already a transitive dependency** — promote to direct if we call it. Sources: [rrule-go repo](https://github.com/teambition/rrule-go), [versions on pkg.go.dev](https://pkg.go.dev/github.com/teambition/rrule-go?tab=versions).
- **`github.com/arran4/golang-ical`** — ICS parser/serialiser with typed RRULE/RDATE/EXDATE/EXRULE/RECURRENCE-ID access, **but does not expand recurrence** and "Looking for a co-maintainer". Licence: MIT (per repo). Not a fit as an *expansion* engine; only mildly useful as an alternative parser. Source: [pkg.go.dev golang-ical](https://pkg.go.dev/github.com/arran4/golang-ical), [repo](https://github.com/arran4/golang-ical).
- No maintained Go library found that both expands recurrence *and* folds `RECURRENCE-ID`/`RANGE=THISANDFUTURE` overrides for a window. That logic is ours to write regardless of library choice.

*Conclusion (researcher inference):* do **not** add a new dependency for the common case. Reuse `go-ical.RecurrenceSet` + `rrule.Set.Between` and add a small internal override/TZID layer. The only scenario that would justify a new dependency is if we decided against writing the override layer — and no strong candidate exists for that.

---

## Recommendation

1. **Client:** use `caldav.NewClient` with `webdav.HTTPClientWithBasicAuth`, then `FindCurrentUserPrincipal → FindCalendarHomeSet → FindCalendars`. Fetch with `QueryCalendar` (REPORT calendar-query, `<time-range>` from `CompFilter.Start/End`) or `MultiGetCalendar` for known paths; use `GetCalendarObject`/`PutCalendarObject` for single objects; `RemoveAll` (DELETE) and `Move`/`Copy` for lifecycle.
2. **Agenda-window expansion — primary path:** parse the object with `go-ical`, get `comp.RecurrenceSet(loc)`, and expand with `set.Between(windowStart, windowEnd, true)`. Also handle non-recurring events (`RecurrenceSet` returns nil) directly via `DateTimeStart/DateTimeEnd`.
3. **Optimisation, optional:** if the target server supports `expand`, set `CalendarQuery{CompRequest: {Expand: &CalendarExpandRequest{Start, End}}}` and use the server-expanded instances; keep the client-side `Between` path as fallback and for servers that ignore `expand`. Treat server expansion as best-effort, not guaranteed.
4. **Must-build (no library does this):**
   - `RECURRENCE-ID` override/cancellation merge per UID; `RANGE=THISANDFUTURE` tail-splitting.
   - TZID resolution hardening: import `time/tzdata`, and map/handle non-IANA TZIDs (Windows names, `local`) so `DateTime` doesn't error; surfaces an explicit "unknown timezone" path instead of failing the whole agenda.
   - Guard against multi-value EXDATE/RDATE lines and `RDATE;VALUE=PERIOD` (see §5 caveats).
5. **Dependency decision:** for v0.3, **add no new calendar dependency**. Promote `github.com/teambition/rrule-go v1.8.2` (MIT, stable-but-quiet) to a direct dependency only if we call its API directly; otherwise rely on go-ical's wrapper. Revisit only if the override layer proves too costly to own.

---

## Contradictions

None found in the primary material. One minor documentation wart, not a contradiction: the `rrule-go` README "License" paragraph says "Gear is licensed under the MIT license" (a copy-paste artefact from another Teambition project); the repo's `LICENSE` file and badge are MIT, so the licence is MIT.

## Missing evidence

- No execution/verification: signatures and behaviour are read from source/docs, not exercised by a Go build or against a live CalDAV server. Multi-value EXDATE/RDATE and `VALUE=PERIOD` failure modes are source-derived inferences (§5).
- `rrule-go` last-commit date (as opposed to last tagged release, v1.8.2, 2023-01-13) was not retrievable — GitHub API/commits feed returned no markdown. "Low activity" is inferred from the release timeline, not from a commit date.
- Server-side `expand` support across the specific servers we'll target was not tested; it is per-server behaviour.
- Whether `go-webdav` v0.7.0's `expand` request is wired for `QueryCalendar` only vs also `MultiGetCalendar` was confirmed for code path but not round-trip tested.

## Sources

Kept:
- [go-webdav caldav/client.go @ v0.7.0](https://github.com/emersion/go-webdav/blob/v0.7.0/caldav/client.go) — exact method bodies/signatures for the six client methods and encode/decode of queries.
- [go-webdav caldav/caldav.go @ v0.7.0](https://github.com/emersion/go-webdav/blob/v0.7.0/caldav/caldav.go) — query/filter/object type definitions (CompFilter, PropFilter, TextMatch, CalendarQuery, CalendarExpandRequest).
- [go-webdav webdav/client.go @ v0.7.0](https://github.com/emersion/go-webdav/blob/v0.7.0/client.go) — embedded client: FindCurrentUserPrincipal, RemoveAll, Copy, Move, auth helper.
- [pkg.go.dev caldav](https://pkg.go.dev/github.com/emersion/go-webdav/caldav) — published API index + version annotations (CalendarExpandRequest "added in v0.7.0").
- [go-ical components.go (439c63ce)](https://github.com/emersion/go-ical/blob/439c63cef608/components.go) — RecurrenceSet body: RRULE+DTSTART+EXDATE+RDATE only.
- [go-ical ical.go (439c63ce)](https://github.com/emersion/go-ical/blob/439c63cef608/ical.go) — Prop.DateTime TZID/LoadLocation behaviour; RecurrenceRule parsing.
- [pkg.go.dev go-ical](https://pkg.go.dev/github.com/emersion/go-ical) — public API and constants (PropRecurrenceID, ParamRange, VTIMEZONE props).
- [teambition/rrule-go repo](https://github.com/teambition/rrule-go) and [pkg.go.dev](https://pkg.go.dev/github.com/teambition/rrule-go) — ROption/Set API (COUNT/UNTIL, Between), MIT licence, usage.
- [rrule-go versions on pkg.go.dev](https://pkg.go.dev/github.com/teambition/rrule-go?tab=versions) — latest release v1.8.2 (Jan 13, 2023); maintenance signal.
- [RFC 4791 (CalDAV)](https://www.rfc-editor.org/info/rfc4791/) — server-side recurrence `expand` semantics.
- [go-ical issue #10](https://github.com/emersion/go-ical/issues/10), [issue #20](https://github.com/emersion/go-ical/issues/20) — corroboration that non-IANA TZIDs fail and VTIMEZONE isn't used.
- this repo `go.mod` / `go.sum` — pinned versions (go-webdav v0.7.0; go-ical commit fc1c9d8; rrule-go v1.8.2).

Deprioritised/rejected:
- DeepWiki pages (go-webdav, go-ical, rrule-go) — useful orientation but secondary; all key claims traced back to source instead.
- `arran4/golang-ical`, `iswangwenbin/ical`, `add2cal/timezones-ical-library` — considered for the VTIMEZONE/expansion gap; none provides VTIMEZONE→Location or override expansion, so not recommended.
- sabre.io "Building a CalDAV client", greenbytes RFC PDF — conceptual background, not needed for the concrete API answer.

## Next steps

1. Prototype the override layer against fixture `.ics` files (RRULE+EXDATE, RECURRENCE-ID move/cancel, RANGE=THISANDFUTURE) using `RecurrenceSet` + `Set.Between`; assert window output. (Feeds ticket 04.)
2. Decide TZID policy: import `time/tzdata` and define behaviour for unknown/Windows TZIDs (error vs UTC fallback vs name-map). (Feeds ticket 04.)
3. Probe target servers for CalDAV `expand` support; decide whether the optimised path is worth toggling. (Feeds ticket 08.)
4. If PUT concurrency matters, implement `If-Match`/`If-None-Match` directly since v0.7.0's `PutCalendarObject` omits them.
