# Compatibility and support policy

What a deployment may rely on at v2.0: what is frozen, how it may change, and what
we test against.

## What is frozen

- **The configuration key surface.** [`configuration.md`](configuration.md) lists
  every key and default, and that list is frozen. Unknown keys are rejected at
  startup, so removing a key breaks a boot rather than defaulting silently.
- **The route families.** [`routes.md`](routes.md) is the inventory of registered
  routes and their authentication requirement from `internal/server/routes.go`.
  Adding a route is additive; moving one is a deprecation.
- **The markup contract**, below — the only markup promised at all.

## The markup contract

Every HTML surface is one document on every entry path — a click, a typed URL, a
reload, a no-JS load, Back, an htmx region swap, a history restore. Held exactly
once: `main#main`, `header.app-bar`, `footer.app-footer`, and no id twice.
`GET /login` and `GET /leave` draw no bar or footer and are otherwise under the
same rule. The regions a swap site names in `hx-select` with `outerHTML` are
contract too: `#message-list`, `#mail-pane`, `#contacts-list` — never `#main`.

The bar's four destinations are contract — **Mail, Calendar, Contacts,
Settings** — not the five the 2.0 line first froze: Quota and ManageSieve left the
product ([ADR-0029](adr/0029-quota-and-managesieve-are-not-in-the-2.0-surface.md)).

Every other id, class, attribute, element order, template name and all styling is
**not** contract; changing a selector or destination above is a decision, not an
edit ([ADR-0020](adr/0020-one-composition.md)).

## Deprecation policy

A frozen interface is deprecated before it is removed: the release that deprecates
it says so and warns where it can; it keeps working for at least one further minor
release; it is removed in a major release, never in a minor one. A config key
therefore warns before it goes, a renamed route serves the old path as an alias,
and a column is dropped only after the release that stopped writing it.

## Support envelope

"Supported" means we test this; the rest is best-effort, not a release blocker.
Install and prerequisites: [`deployment.md`](deployment.md).

| Component | Supported | Notes |
| --- | --- | --- |
| Dovecot | 2.3, 2.4 | special-use folders, IDLE, `mail_max_userip_connections` ≥ the connection budget |
| Postfix | 3.x | submission on 587 with STARTTLS |
| Postgres | 14+ | the default backend |
| SQLite | via the CGO-free `modernc.org/sqlite` | **single writer**; one instance, local disk, never a network filesystem |
| Browsers | evergreen, current and previous major | Chrome, Firefox, Safari, Edge |

## How this document is maintained

Reviewed, not tested: no test reads a document
([ADR-0027](adr/0027-documentation-is-generated-or-pruned.md)). Changing what is
frozen, the policy or the envelope needs an ADR; the one generated part is
[`routes.md`](routes.md), which `cmd/docsgen` derives from the router, and
[`README.md`](README.md) places this file in the operator tier.
