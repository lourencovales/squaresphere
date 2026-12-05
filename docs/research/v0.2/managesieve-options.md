# Research: ManageSieve filter editing — options for webmail v0.2 (Ticket 19)

> **Provenance.** This run had **no network access** — no web search, no source
> fetcher, no shell, no ability to probe the reference server. Every claim below
> that is not marked `[repo]` is **recalled from model knowledge and unverified**;
> each is tagged **`[UNVERIFIED — no web access]`**. The only direct evidence is
> what I read from files under `<repo>` (tagged `[repo]`). Library
> names are recorded as **leads to check**, not as verified facts; no repo URLs,
> commit dates, or license claims are asserted because I could not check them.

## Summary

ManageSieve (RFC 5804, TCP port 4190) **[UNVERIFIED — no web access]** is a
small, line-oriented client protocol: authenticate with the user's existing mail
password, then list/get/put Sieve scripts and mark one active. The webmail
should act as a **ManageSieve client to the user's own Dovecot/Pigeonhole**
(exactly like Roundcube's managesieve plugin) — it does not interpret Sieve
itself. The protocol surface is small enough that a thin in-repo client is
viable, but a maintained Go client library may already exist. Two prerequisites
gate the whole feature and are **not documented in the repo**: Pigeonhole must
be installed with a 4190 listener, and mail must be **delivered through Dovecot
LMTP/LDA** or the user's scripts will never run.

## Findings

1. **ManageSieve command surface (small, text/line-oriented with IMAP-style
   literals).** **`[UNVERIFIED — no web access]`** Per RFC 5804 the mandatory
   commands are: unauthenticated `CAPABILITY`, `STARTTLS`, `AUTHENTICATE` (SASL,
   optional initial response), `NOOP`, `LOGOUT`; authenticated `LISTSCRIPTS`,
   `SETACTIVE "<name>"` (empty name deactivates), `GETSCRIPT "<name>"`,
   `PUTSCRIPT "<name>" "<script>"`, `DELETESCRIPT`, `RENAMESCRIPT`,
   `CHECKSCRIPT`, `HAVESPACE` (also spelled `HAVE SPACE`). Responses are
   `OK`/`NO`/`BYE` carrying response codes such as `(ACTIVE)`, `(WARNINGS)`,
   `(QUOTA …)`. Strings reuse IMAP `{n}\r\n` literals. **Support:** interpretation
   of recalled spec. **Confidence:** medium-high on shape; implementer must
   confirm against RFC 5804. The *only* direct-evidence part of this finding is
   that the project already has IMAP-style literal handling to imitate
   **[repo: docs/blueprint.json task 2.1, `internal/imap`]**.

2. **Auth and transport reuse what the project already has.** ManageSieve
   authenticates against the same Dovecot passdb as IMAP, so the password in the
   session vault is exactly what is needed. **[repo: docs/adr/0003-session-password-vault.md
   and docs/configuration.md `[session]`]**. **`[UNVERIFIED — no web access]`**
   Dovecot's `managesieve-login` supports `AUTH=PLAIN`/`AUTH=LOGIN` and STARTTLS
   on 4190 (implicit TLS available by marking the listener `ssl = yes`). The
   project already pins `go-sasl` for IMAP/SMTP **[repo: docs/blueprint.json
   phase 1]**, so the only new wire concern is the ManageSieve client itself.

3. **Architecture: client, not engine; scripts stay in Dovecot.**
   **[UNVERIFIED — no web access]** Sieve scripts live authoritatively in
   Dovecot (`sieve = file:~/sieve;active=…` or a SQL/global backend); the app
   lists/gets/puts them and toggles the active one. No Sieve evaluation and no
   script storage in Postgres is required (optionally cache `LISTSCRIPTS` for the
   picker). This is consistent with the app's stated "pure protocol client"
   posture **[repo: docs/deployment.md §1]** and with GLOSSARY's client model
   **[repo: GLOSSARY.md]**. **Confidence:** high.

4. **Sieve dialect to assume = RFC 5228 + whatever the server advertises.**
   **`[UNVERIFIED — no web access]`** The `SIEVE` list in `CAPABILITY` is the
   source of truth; build the rule builder from it at runtime. Pigeonhole is
   commonly shipped with a broad set: base RFC 5228 (`fileinto`, `redirect`,
   `keep`, `discard`, `stop`, `require`, `if/elsif/else`, tests
   `header`/`address`/`envelope`/`size`/`exists`) plus, frequently, `reject`/
   `ereject`, `vacation` (+`vacation-seconds`), `imap4flags`, `variables`,
   `relational`, `subaddress`, `copy`, `body`, `editheader`, `include`,
   `enotify`/`mailto`, `date`/`index`, `mailbox`, `ihave`, `foreverypart`/`break`
   (mime), `extlists`, `duplicate`, `special-use`, `regex`, `spamtest`. A
   pragmatic v0.2 baseline for a rule builder is the intersection
   `{ fileinto, reject, redirect, keep, discard, stop, imap4flags, vacation,
   variables, relational, subaddress, copy }`, with a raw-text editor for the
   rest. **Confidence:** medium; the per-server list is read at runtime, so the
   design is correct-by-construction even if this baseline is off.

5. **Two prerequisites are undocumented and gate the feature.**
   **[repo: the dev environment notes (retired; git history) "Mail server"]** records only IMAP 993 and
   SMTP 587/465/25 — **no 4190**. **`[UNVERIFIED — no web access]`** For the
   feature to work the server must run Pigeonhole with a 4190 listener
   (`protocols = imap lmtp sieve`; `service managesieve-login { inet_listener
   sieve { port = 4190 } }`) **and** Postfix must hand off to Dovecot LMTP/LDA —
   if Postfix delivers straight to the mailbox, scripts are stored but never
   executed. Whether the reference server satisfies either is unknown.
   **Confidence:** high for the gap (repo-verified), medium for the exact config.

6. **Candidate Go client libraries (leads supplied by the parent orchestrator,
   to be verified externally).** Treat each as a **lead, not a fact** — I could
   not fetch any of them, so I make **no** claims about existence, API, license,
   or maintenance:
   - `cuonglm/managesieve` — **`[UNVERIFIED — no web access]`** lead.
   - `migadu/go-managesieve` — **`[UNVERIFIED — no web access]`** lead.
   - `emersion/go-sieve` — **`[UNVERIFIED — no web access]`** lead (note: name
     suggests a Sieve *parser/generator*, which is a different concern from a
     ManageSieve *transport client*; verify what it actually does).
   Also recall-only: `emersion/go-managesieve` may exist, but I could not verify
   it. **The parent will verify these before recording an answer.**

7. **A direct in-repo client is a realistic fallback.** Given finding 1, a
   focused `internal/managesieve` client (dial/TLS, SASL via the already-pinned
   `go-sasl`, literal framing, ~9 commands) is a few hundred lines, shaped like
   the existing `internal/imap` wrapper **[repo: docs/blueprint.json task 2.1]**,
   testable with a fake server plus one integration test. **Confidence:** high
   (design judgment, not an external claim).

## Recommendation (provisional — depends on the verification list below)

1. **Verify the server first** — this blocks everything (Pigeonhole present?
   4190 reachable? TLS? SASL mechs? `SIEVE` list? LMTP delivery?). Record the
   result in the dev environment notes (retired; git history).
2. **Verify the candidate libraries** (existence, last commit, license,
   completeness of `LISTSCRIPTS`/`GETSCRIPT`/`PUTSCRIPT`/`SETACTIVE`, TLS, SASL).
   If one is current and complete, prefer it for consistency with the existing
   `emersion/*` pins **[repo: docs/blueprint.json phase 1]**.
3. If none is suitable, implement `internal/managesieve` directly (dial + TLS
   mode, SASL PLAIN/LOGIN via `go-sasl`, literal reader/writer) behind a small
   interface so a library can be swapped in later.
4. Config: add `[managesieve] {host, port=4190, tls_mode}` mirroring `[imap]`
   **[repo: docs/configuration.md]**; authenticate with the vault password
   **[repo: ADR-0003]**.
5. Backend endpoints `/filters` (list), `/filters/{name}` (get/put),
   `/filters/{name}/activate`, `/filters/validate` (CHECKSCRIPT) with htmx
   partials; raw editor plus an extension-aware rule builder driven by the
   runtime `SIEVE` list.
6. Tests: fake-server unit tests (framing/SASL/all commands) + one unskipped
   integration test against the reference 4190 (list → get → put → setactive →
   delete), gated by a capability probe like `TestDevEnvironment`.

## Contradictions

None found. No sources were fetched, so no cross-source disagreement could be
observed.

## Missing evidence

- Ticket 19's own acceptance criteria: I could not locate the ticket file under
  `.scratch/webmail-v0.2/` (no directory-listing tool), so scope is
  inferred from the task description and `map.md` **[repo]**.
- All external facts (RFC text, Dovecot/Pigeonhole docs, library viability,
  reference-server 4190/LMTP status) — see "Needs verification".

## Sources

- **Kept (direct repo evidence only):** the dev environment notes (retired; git history) (endpoints;
  no 4190), `docs/deployment.md` ("pure protocol client"; Dovecot notes),
  `docs/configuration.md` + `docs/adr/0003-session-password-vault.md` (`[imap]`
  shape; vault), `docs/blueprint.json` (pinned deps; `internal/imap` pattern),
  the v0.2 map, in git history under `.scratch/webmail-v0.2/` (feature is in v0.2);
  the phase's outcome is in [`record.md`](record.md).
- **Referenced but NOT fetched (all `[UNVERIFIED — no web access]`):** RFC 5804;
  RFC 5228 and the extension RFCs listed above; Dovecot/Pigeonhole docs; the
  library leads in finding 6. Leads to verify, not evidence.
- **Rejected/deprioritized:** none — nothing external was retrievable.

## Needs verification (searchable questions for the parent)

1. "RFC 5804 ManageSieve full command list and response codes" — confirm the
   exact grammar for `LISTSCRIPTS`/`GETSCRIPT`/`PUTSCRIPT`/`SETACTIVE`/
   `CHECKSCRIPT`/`HAVESPACE` and literal framing.
2. "RFC 5228 Sieve base + Pigeonhole supported extension list" — what does a
   current Dovecot advertise in the ManageSieve `SIEVE` capability?
3. "Dovecot Pigeonhole ManageSieve port 4190 configuration ssl starttls auth" —
   confirm listener config, TLS modes, and SASL mechanisms.
4. "Dovecot Pigeonhole sieve LMTP delivery requirement Postfix lmtp" — does
   Sieve run only when delivery goes through Dovecot LMTP/LDA?
5. "cuonglm/managesieve Go library" — exists? maintained? API covers
   LISTSCRIPTS/GETSCRIPT/PUTSCRIPT/SETACTIVE? license?
6. "migadu/go-managesieve" — same questions.
7. "emersion/go-sieve" — is it a Sieve parser/generator or a ManageSieve client?
8. "emersion/go-managesieve" — does it exist, and is it maintained/complete?
9. "ManageSieve SetActive empty string deactivate semantics" — confirm toggling
   behavior.
10. "mail.example.com port 4190 open Pigeonhole" — live probe against the
    reference server.
