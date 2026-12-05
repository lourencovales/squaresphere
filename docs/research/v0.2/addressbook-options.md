# Research: address book backing store for a self-hosted postfix + dovecot + postgres webmail (Ticket 14)

> **Provenance / evidence caveat.** This brief was produced in a run where **no web-search or source-verification tool was callable** — only file read/write. Every claim about an external project (library names, protocol support, specs, server features) is marked **[UNVERIFIED — no web access]** and must be confirmed by the parent, which does have web access, before this ticket is recorded as answered. Nothing below should be treated as settled external fact. In-repo facts are cited to file paths.

## Summary
For a Greenfield Go webmail on an existing postfix+dovecot+postgres stack, the **local Postgres table** is the recommended v0.2 backing store for the address book. It is the only option that needs no new inbound service, no new credential, and no new protocol surface; it feeds compose autocomplete directly with a single SQL query; and it fits the project's existing "italicize nothing new" architecture (session password vault + envelope cache both already live in Postgres — `GLOSSARY.md`, `docs/blueprint.json`). CardDAV is the strongest *interop* option and stays the natural v0.3+ sync target via a Go library that offers read **and** write **[UNVERIFIED — no web access]**, but it imports a second auth story and a second server dependency that the dev stack is not documented as having. JMAP is architecturally attractive but is a much larger lift (a JMAP server + JMAP Contacts semantics) with no evidence the dev dovecot advertises it.

## Findings

1. **Recommendation: start with a local Postgres table (`addressbook` / `contacts` + `contact_emails`).**
   **Sources:** `docs/blueprint.json` (phase 1 sets up Postgres schema; envelope cache pattern), `GLOSSARY.md` (Envelope cache / vault vocabulary), the dev environment notes (retired; git history) (local Postgres on a loopback port is already the app DB).
   **Support:** direct in-repo evidence that Postgres is already the app's durable store and that migrations are the established mechanism (`docs/blueprint.json` task 1.3, `migrations/0001_init.sql`).
   **Confidence:** high (in-repo fit); the *external* comparison below is low-confidence.

2. **CardDAV is the best interop story and should be the eventual sync target, not the v0.2 primary store.**
   **Sources:** external — **[UNVERIFIED — no web access]**. Likely candidate: `emersion/go-webdav` (same author as `go-imap/v2`, `go-smtp`, `go-message` already locked in `docs/blueprint.json`), which is believed to provide a CardDAV/CalDAV **client with both read and write** (address-object GET/PUT/DELETE) **[UNVERIFIED — no web access]**. If true, it is the logical pick precisely because it matches the project's existing dependency family.
   **Support:** interpretation. The project already standardizes on emersion's Go mail stack (`docs/blueprint.json` phase 1), so an emersion CardDAV client would minimize dependency surface — **but this is inference, not a verified library capability.**
   **Confidence:** low until verified. **The specific question "which Go client offers read AND write?" is the single most important thing to verify.**

3. **The dev stack is not documented as running any CardDAV endpoint.**
   **Sources:** the dev environment notes (retired; git history) — the recorded IMAP post-login `CAPABILITY` set and SMTP features are listed, but nothing about CardDAV/CalDAV, and the services table lists only IMAP 993, SMTP 587, and Postgres. Postfix is an MTA; these are not CardDAV servers.
   **Support:** direct in-repo evidence (absence of any CardDAV mention anywhere in the dev-environment doc).
   **Confidence:** high for "not documented"; medium for "not present" (absence of evidence ≠ absence, but the doc is detailed enough that omission is meaningful). **[UNVERIFIED — no web access]** whether the user's dovecot has any CardDAV-adjacent service.

4. **JMAP is the largest architectural lift and is likely out of scope for v0.2.**
   **Sources:** external — **[UNVERIFIED — no web access]**. JMAP core is IETF-standardized (RFC 8620) with JMAP Mail (RFC 8621) **[UNVERIFIED — no web access]**; JMAP **Contacts** and the JSContact data model are believed to be newer/less settled (a draft and/or a recent RFC) **[UNVERIFIED — no web access]**. Using JMAP would require a JMAP server in the stack; nothing in the dev environment notes (retired; git history) indicates the dev dovecot offers JMAP.
   **Support:** interpretation.
   **Confidence:** low.

5. **Auth implications — reuse the password vault vs separate credentials.**
   **Sources:** `GLOSSARY.md` ("Password vault": AES-GCM copy of the IMAP/SMTP password inside the session, per Roundcube model, see **ADR-0003**); `docs/blueprint.json` task 2.3 (vault is AES-GCM at rest in `sessions`, records a key id).
   **Support:** direct in-repo evidence of the vault design.
   **Explanation (researcher inference):**
   - **Postgres table:** no new credential at all — the contact rows are keyed by the same `user_id` as sessions/envelope cache. Nothing to authenticate. This is the decisive auth advantage.
   - **CardDAV:** typically a second server + a second set of credentials (often same username, different secret). Reusing the vault password only works if the CardDAV secret is identical to the IMAP/SMTP one — which cannot be assumed. Otherwise it means a second vaulted secret (extend the vault to hold a per-user map of credentials) or OAuth/HTTP-basic handling **[UNVERIFIED — no web access]**.
   - **JMAP:** same problem plus a full SASL/OAuth-capable server; the vault would need to grow a JMAP credential.
   **Confidence:** medium (inference from in-repo auth model).

6. **Compose autocomplete — every option *can* feed it; only the Postgres table feeds it trivially.**
   **Sources:** in-repo: compose/send stack is SMTP in `docs/blueprint.json` (phase 1, `internal/compose`, `internal/smtp`).
   **Explanation (researcher inference):**
   - **Postgres table:** autocomplete is `SELECT DISTINCT email, name ... WHERE user_id=$1 AND (email ILIKE $2 OR name ILIKE $2) ORDER BY ... LIMIT n`. One indexed query, no network hop. φ.
   - **CardDAV:** must be synced into a local mirror (a cache, like the envelope cache) before autocomplete is fast; otherwise every keystroke is a WebDAV request. So CardDAV effectively *becomes* a Postgres table plus a sync loop.
   - **JMAP:** same mirror requirement, plus JMAP Contacts query semantics.
   **Confidence:** medium-high for the Postgres claim (direct), low for the external mechanisms.

7. **The local-table option composes with the project's existing cache philosophy.**
   **Sources:** `GLOSSARY.md` (Envelope cache, Mailbox index, Sync validation ladder); `docs/blueprint.json` phase 3.
   **Support:** interpretation — the codebase already treats Postgres as a *local mirror of a remote protocol* (IMAP→envelope cache). A CardDAV-backed address book would be the same pattern with a new source, which argues for building the Postgres table **first as the primary store**, and later adding CardDAV/JMAP as *sync sources* into that same table. This avoids a rewrite when (if) CardDAV is added.
   **Confidence:** medium (inference, but strongly supported by the existing envelope-cache design).

## Contradictions
None found in-repo. Externally, the main tension is **CardDAV interop vs. operational simplicity**: CardDAV is the right answer if the user already runs a CardDAV server or needs to sync phones/clients; the Postgres table is the right answer if the address book is webmail-only. This is a requirements question, not a factual contradiction, and it is unresolved (see Missing evidence).

## Missing evidence / Needs verification
Each item below is phrased as a searchable question for the parent (which has web access). **Do not record the ticket answer until these are checked.**

1. **Go CardDAV clients with BOTH read and write:** which Go libraries provide a CardDAV client supporting address-object GET **and** PUT/DELETE (not just read)? Confirm name, repo URL, license, and last-release date. Candidate to check first: `emersion/go-webdav` — does it ship a CardDAV client with write methods, and is it maintained? (Verify; do not assume.)
2. **Other candidates:** are there maintained Go CardDAV client libraries besides emersion's (e.g. any `carddav` implementations)? Confirm write support and maintenance status.
3. **JMAP Contacts / JSContact status:** what is the exact IETF status and RFC/draft number for JMAP Contacts and JSContact? Is it a published RFC or still a draft as of the current date? Give the spec URL.
4. **JMAP servers in Go:** is there a maintained Go JMAP server (e.g. Stalwart or similar)? Confirm whether it offers JMAP Contacts and whether it is embeddable alongside postfix+dovecot or replaces them.
5. **Dovecot/Postfix CardDAV/JMAP reality:** does Dovecot (or the user's specific deployment behind `mail.example.com`) expose any CardDAV or JMAP endpoint? Does Dovecot have an official ability to act as a CardDAV server, or is that third-party (e.g. a separate carddav/WebDAV service)? Confirm against official Dovecot docs.
6. **Auth reuse:** can a CardDAV server be configured to authenticate against the *same* password store as dovecot IMAP (e.g. shared PAM/LDAP/SQL passdb), such that the session vault password is reusable? Cite the CardDAV server's auth docs.
7. **RFC references to cite authoritatively:** confirm RFC 6352 (CardDAV), RFC 8620 (JMAP core), RFC 8621 (JMAP Mail), JSContact RFC/draft, and the current vCard version (3.0 vs 4.0) relevant to CardDAV. **[UNVERIFIED — no web access]** — these numbers are from memory and must be checked.
8. **`emersion/go-webdav` version/license:** confirm module path, latest tag, and license before any dependency decision (do not invent a version).

## Sources
**In-repo (authoritative for this brief):**
- Kept: `docs/blueprint.json` — locks the library family (emersion mail stack), phase 1 Postgres schema, phase 2 vault, phase 3 envelope-cache-as-mirror pattern. Directly informs the recommendation.
- Kept: `GLOSSARY.md` — defines Password vault (ADR-0003), Envelope cache, Sync validation ladder; supplies the auth vocabulary.
- Kept: the dev environment notes (retired; git history) — the only source of truth for what the dev stack actually runs (IMAP 993, SMTP 587, a loopback Postgres); establishes there is no documented CardDAV/JMAP service.
- Kept: `docs/agents/domain.md`, `docs/agents/issue-tracker.md` — output convention (`.scratch/<feature>/issues/NN-slug.md`); the brief itself is written to `docs/research/v0.2/addressbook-options.md` per the ticket.

**External:**
- **None kept — none verifiable in this run.** All external library/spec/server claims are **[UNVERIFIED — no web access]** and are routed to "Needs verification" above rather than cited as fact.

## Next steps
1. Parent verifies Needs-verification items 1–2 (the read+write Go CardDAV client) — this is the linchpin of the CardDAV branch and the direct answer to the ticket's parenthetical.
2. Parent verifies item 5 (does the user's actual stack expose CardDAV/JMAP?) — this determines whether CardDAV is even reachable, independent of library support.
3. Given the likely answers, draft the v0.2 decision as: **Postgres `addressbook` table as primary store**, with a documented seam so a CardDAV/JMAP **sync source** can populate it later (mirroring the envelope-cache pattern).
4. If the parent confirms a maintained read+write Go CardDAV client *and* a CardDAV endpoint on the stack, record CardDAV as a v0.3 sync-source follow-up, not a v0.2 blocker.

## Recommendation (restated)
**Local Postgres table** for v0.2: zero new service, zero new credential (uses the existing `user_id` + vault model), trivial indexed autocomplete, and it matches the project's existing "Postgres as local mirror" philosophy. Design it so CardDAV (preferred) or JMAP can later sync **into** the same table.
