# Research: Radicale calendar semantics (ticket 02, feeds 05 & 07)

Scope: how the deployment's Radicale behaves for calendars so the webmail client can target it correctly.
All source-code claims below are read from the **`Kozea/Radicale` `master` branch** (raw files fetched during this run; copyright headers read `2024-2026`), plus the published v3 docs. **The deployment's installed Radicale version is not known from this repo** — see "Only verifiable live".

## Summary
Radicale fully supports creating calendars via **Extended MKCOL (RFC 5689)** with `resourcetype` `collection`+`cal:calendar` (and also the plain `MKCALENDAR` method); it accepts `supported-calendar-component-set` and `displayname` at create time. Its `calendar-query`/`calendar-multiget` REPORTs **do honour `time-range` filters on `VEVENT`** (including recurrence expansion), so an agenda window can be a server-side query. It does **not** store items byte-verbatim (it re-serialises through `vobject`), and `RECURRENCE-ID;RANGE=THISANDFUTURE` semantics are explicitly **not** implemented. `.well-known/{caldav,carddav}` are handled by a built-in **301 redirect** to the server root (no per-user path), so auth behaves the same as the root collection.

## Findings

1. **Extended MKCOL (RFC 5689) works for calendars, identical to the address-book flow.**
   `do_MKCOL` reads the request body and calls `xmlutils.props_from_request`, which maps a `D:resourcetype` containing `C:calendar` to the internal `tag = "VCALENDAR"` (`radicale/app/mkcol.py`, `radicale/xmlutils.py`). The published docs give the exact client request (note: `MKCOL`, root element `create`, namespaces `DAV:`/`urn:ietf:params:xml:ns:caldav`):
   ```xml
   <create xmlns="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">
     <set><prop>
       <resourcetype><collection/><C:calendar/></resourcetype>
       <C:supported-calendar-component-set>
         <C:comp name="VEVENT"/></C:supported-calendar-component-set>
       </displayname>Calendar</displayname>
     </prop></set>
   </create>
   ```
   **Sources:** [radicale.org/v3.html](https://radicale.org/v3.html) ("Command line" section), [mkcol.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/mkcol.py), [xmlutils.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/xmlutils.py). **Support:** direct evidence. **Confidence:** high.

2. **`MKCALENDAR` is also implemented and always creates a VCALENDAR collection** (it forces `props["tag"] = "VCALENDAR"` regardless of body), so a client may use either method.
   **Source:** [mkcalendar.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/mkcalendar.py). **Support:** direct evidence. **Confidence:** high.

3. **`supported-calendar-component-set` and `displayname` are accepted and stored, but the component set is advertised, not enforced.**
   `props_from_request` stores the set as a comma-joined string under meta key `C:supported-calendar-component-set`; `PROPFIND` returns it, defaulting to `["VTODO","VEVENT","VJOURNAL"]` when unset. However `check_and_sanitize_items` only rejects component types outside `VTODO/VEVENT/VJOURNAL` — it never consults the collection's allowed set, so PUTting e.g. a `VTODO` into a `VEVENT`-only calendar is **not** rejected. This matches open-ish report [#840](https://github.com/Kozea/Radicale/issues/840) ("supported-calendar-component-set does not restrict…").
   **Sources:** [propfind.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/propfind.py), [item/__init__.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/item/__init__.py), [issue #840](https://github.com/Kozea/Radicale/issues/840). **Support:** direct evidence (source) + corroborating issue. **Confidence:** high for current `master`.
   - Practical consequence: **the client should not rely on the server enforcing the component set**; send only `VEVENT` for event calendars.

4. **`calendar-query` with a `VEVENT` `time-range` filter is honoured server-side (including recurrence).**
   `xml_report` runs `test_filter` → `radicale_filter.comp_match`, which implements `C:time-range` at comp-filter levels 0/1/2 including an "expand over the recurrence set" path (`time_range_match` + `visit_time_ranges`, which uses `vobject` `getrruleset` and honours `EXDATE` via `recurrences`/`ignore`). There is additionally a storage-level prefilter (`simplify_prefilters`) for the common `VCALENDAR/VEVENT/time-range` shape. So an agenda window is a genuine server-side query; the client does **not** need to fetch-and-filter.
   **Sources:** [report.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/report.py), [item/filter.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/item/filter.py). **Support:** direct evidence (source). **Confidence:** high.

5. **`calendar-multiget` fetches by `href` and applies any supplied `filter` too.** Both REPORTs are advertised in `D:supported-report-set` only for VCALENDAR collections.
   **Source:** [report.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/report.py), [propfind.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/propfind.py). **Support:** direct evidence. **Confidence:** high.

6. **Time-range caveats to design around.**
   - A `time-range` nested inside a `prop-filter` (e.g. filtering on `DTSTAMP`) was reported broken ([#984](https://github.com/Kozea/Radicale/issues/984)); it was closed with "reopen if reproducible on current version", i.e. *not* confirmed fixed. Keep `time-range` directly under the `VEVENT` comp-filter.
   - Naive (timezone-less) `DTSTART` values are treated as **UTC** for matching (`date_to_datetime` uses vobject's UTC). Send `Z`/TZID-qualified datetimes.
   - DoS guards exist: `[reporting] max_expand_occurrence` (default 10000) and `[server] max_vevent_rrule_occurrence` (default 10000, ≥3.7.8) can make a very wide window return HTTP 400 instead of results.
   **Sources:** [item/filter.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/item/filter.py), [report.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/report.py), [v3 docs](https://radicale.org/v3.html). **Support:** direct evidence (source) + docs. **Confidence:** high.

7. **Items are NOT stored byte-verbatim — Radicale parses with `vobject` and stores the re-serialised form.**
   On PUT the item is parsed (`read_components`), passed through `check_and_sanitize_items`, and persisted by `upload(...)` writing `item.serialize()` (vobject serialisation), not the raw request body. Normalisations include: EXDATE/RDATE value types coerced to match `DTSTART` (Evolution workaround), zero-duration `DURATION` removed (Lightning workaround), UIDs injected if missing, and (for whole-collection PUT) a Radicale `PRODID` injected with items regrouped by UID. `RRULE`/`EXDATE`/`RECURRENCE-ID` survive **semantically**, but property formatting/order and line folding are not preserved verbatim, and `getetag` is a SHA-256 of the re-serialised text.
   **Sources:** [app/put.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/put.py), [item/__init__.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/item/__init__.py), [storage/multifilesystem/upload.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/storage/multifilesystem/upload.py). **Support:** direct evidence (source). **Confidence:** high. (Researcher inference: a client that round-trips an event and diffs the raw ICS should expect differences; compare parsed semantics, not bytes.)

8. **`RECURRENCE-ID` overrides work as single-instance overrides; `RANGE=THISANDFUTURE` is explicitly unsupported.**
   `item/filter.py` carries an explicit `HACK` comment: *"According to rfc5545-3.8.4.4 a recurrence that is rescheduled with Recurrence ID affects the recurrence itself and all following recurrences too. This is not respected and client don't seem to bother either."* `report.py:_find_overridden` matches overrides only by exact `RECURRENCE-ID` value; the `RANGE` parameter is never read. So `RECURRENCE-ID;RANGE=THISANDFUTURE` is accepted/stored but treated as affecting **only that one instance**.
   **Sources:** [item/filter.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/item/filter.py), [report.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/report.py). **Support:** direct evidence (source). **Confidence:** high.

9. **Combining `RECURRENCE-ID` with `RRULE` on the same component can make Radicale reject the item.** The recurrence evaluator raises `ValueError("Overwritten recurrence with RRULESET")` ([#1264](https://github.com/Kozea/Radicale/issues/1264), closed as "not our bug", mitigated by PR #1643 in 3.3.2). Avoid emitting both on one VEVENT.
   **Source:** [issue #1264](https://github.com/Kozea/Radicale/issues/1264). **Support:** direct evidence (issue) + source `filter.py`. **Confidence:** medium (behaviour may differ across versions; PR #1643 wording suggests a mitigation).

10. **`/.well-known/caldav` and `/.well-known/carddav` are handled by a built-in 301 redirect to the server root — before authentication.** In `radicale/app/__init__.py`, any path ending in `/.well-known/caldav` or `/.well-known/carddav` returns `301 MOVED PERMANENTLY` to `base_prefix + "/"`; all other `.well-known` paths return 404. The redirect is emitted **before** the auth block, so it carries no `WWW-Authenticate`; the follow-up PROPFIND to `/` then triggers the normal 401/Basic flow. There is no per-user `/.well-known/caldav` target (the old `[well-known] caldav = '/%(user)s/caldav/'` config existed in Radicale 1.x and was removed, then re-added as this fixed redirect in 3.1.2).
    **Sources:** [app/__init__.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/__init__.py), [CHANGELOG.md](https://github.com/Kozea/Radicale/blob/master/CHANGELOG.md) ("Redirect '…/.well-known/caldav' … to base prefix", 3.1.2), [issue #1160](https://github.com/Kozea/Radicale/issues/1160). **Support:** direct evidence (source) + changelog. **Confidence:** high for ≥3.1.2.

11. **Auth is the same for CalDAV and CardDAV; there is no separate CalDAV auth path.** Auth type, realm, htpasswd, `X-Remote-User`/`REMOTE_USER`, etc. are global `[auth]` settings. The default since 3.5.0 is `denyall`, so the deployment must have configured something (`htpasswd`, `none`, reverse-proxy header, …) for calendars to work at all.
    **Source:** [v3 docs](https://radicale.org/v3.html) (`[auth]` section), [app/__init__.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/__init__.py). **Support:** direct evidence. **Confidence:** high.

## Contradictions
- **Component-set enforcement:** `supported-calendar-component-set` is *advertised* (docs + PROPFIND code) yet issue #840 shows it is *not enforced* on PUT; the source confirms no enforcement in `check_and_sanitize_items`. Not a true contradiction (docs never promise enforcement), but worth recording so the client does not rely on server-side restriction.
- **`RECURRENCE-ID` + `RRULE`:** issue #1264 argues this is legitimate iCalendar while maintainers labelled it "not our bug"; community references disagree on whether the combination is allowed (CalConnect devguide says an override "MUST NOT contain any RRULE/RDATE/EXDATE", RFC 5545 does not state this). Recorded as unresolved.
- No contradictions found among the primary source files themselves.

## Missing evidence / only verifiable live
- **Deployment Radicale version — unknown.** My source reads are `master` (headers show 2024-2026; docs features up to ≥3.8.2). Behaviours that are version-sensitive: the `.well-known` redirect (added 3.1.2), `max_vevent_rrule_occurrence` (≥3.7.8), `expand` in REPORTs, and the `RECURRENCE-ID`+`RRULE` handling (changed around 3.3.2 / PR #1643). **Verify live** with `PROPFIND` for `RADICALE:version` or a `--version` on the host.
- **Actual server responses** (status codes, exact `supported-report-set`, auth challenge on `/`) are config-dependent and were **not** exercised against the live deployment — this run only read source and docs.
- **Storage serialisation normalisations** are inferred from the PUT/`vobject` code path; a live round-trip (PUT an ICS with `RECURRENCE-ID`/`EXDATE`, GET it back, diff) would confirm the exact re-serialisation.
- **Could not run `date`** (no shell tool in this runtime); no absolute "as of" date is asserted. The `master` snapshot reflects copyright years 2024-2026.

## Sources
- **Kept:** Radicale v3 Documentation — [radicale.org/v3.html](https://radicale.org/v3.html) — official, gives the exact Extended-MKCOL calendar example and all config options.
- **Kept:** [radicale/app/__init__.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/__init__.py) — REPORT/MKCOL routing, `.well-known` redirect behavior.
- **Kept:** [radicale/app/mkcol.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/mkcol.py) & [mkcalendar.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/mkcalendar.py) — calendar creation paths.
- **Kept:** [radicale/xmlutils.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/xmlutils.py) — `resourcetype`/component-set/displayname mapping.
- **Kept:** [radicale/app/report.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/report.py) — calendar-query/multiget, time-range, recurrence expansion.
- **Kept:** [radicale/item/filter.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/item/filter.py) — time-range matching; explicit THISANDFUTURE non-support.
- **Kept:** [radicale/item/__init__.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/item/__init__.py), [app/put.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/put.py), [storage/multifilesystem/upload.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/storage/multifilesystem/upload.py) — sanitisation + non-verbatim storage.
- **Kept:** [propfind.py](https://raw.githubusercontent.com/Kozea/Radicale/master/radicale/app/propfind.py) — advertised reports, component-set default.
- **Kept:** Issues [#840](https://github.com/Kozea/Radicale/issues/840), [#984](https://github.com/Kozea/Radicale/issues/984), [#1160](https://github.com/Kozea/Radicale/issues/1160), [#1264](https://github.com/Kozea/Radicale/issues/1264) — real-world behaviour and version history.
- **Rejected/deprioritised:** RFC 5689 / RFC 4791 texts (definitions, not Radicale behaviour); DeepWiki/brochure/Wikipedia-style summaries (secondary); `kagi` snippets used only for discovery.

## Next steps
1. On the live deployment, `PROPFIND /` with `RADICALE:version` (or check the package) to pin the version; then re-check version-sensitive items (well-known redirect, occurrence limits, RECURRENCE-ID+RRULE).
2. Live smoke test: create a calendar via the exact MKCOL body above; PUT a recurring VEVENT with one overridden instance; run a `calendar-query` with a 1-month `time-range` and confirm it returns the expected instances; GET the item back and inspect re-serialisation.
3. If `THISANDFUTURE` editing is a product requirement, plan client-side handling — the server will not apply "and future" semantics.
