# Registered routes

The router's inventory: every route `internal/server/routes.go` registers, and
whether it answers before a session exists (`public`) or behind the signed-in
session (`session`). The `public` ones are the landing redirect, the sign-in
form, the static assets, the service worker, the PWA manifest and the two
probes; everything a reader reaches in a mailbox, calendar, contacts or settings
surface is `session`.

It is generated, not kept: `cmd/docsgen` parses the registrations out of that
file and rewrites the block below, because a hand-kept list drifted from the
router ([ADR-0027](adr/0027-documentation-is-generated-or-pruned.md)). The
promises about this table are in
[`compatibility.md`](compatibility.md#what-is-frozen).

<!-- begin:routes -->
| Route | Access |
| --- | --- |
| `GET /calendar` | session |
| `POST /calendar/delete` | session |
| `GET /calendar/delete/confirm` | session |
| `GET /calendar/event` | session |
| `GET /calendar/new` | session |
| `POST /calendar/save` | session |
| `POST /calendar/visibility` | session |
| `GET /compose` | session |
| `GET /compose/draft` | session |
| `POST /compose/draft` | session |
| `POST /compose/draft/discard` | session |
| `GET /compose/draft/discard/confirm` | session |
| `GET /compose/draft/resume` | session |
| `GET /compose/forward` | session |
| `GET /compose/reply` | session |
| `GET /compose/reply-all` | session |
| `POST /compose/send` | session |
| `GET /contacts` | session |
| `POST /contacts/delete` | session |
| `GET /contacts/delete/confirm` | session |
| `GET /contacts/edit` | session |
| `GET /contacts/list` | session |
| `POST /contacts/save` | session |
| `GET /healthz` | public |
| `GET /leave` | session |
| `GET /login` | public |
| `POST /login` | public |
| `POST /logout` | session |
| `GET /mail` | session |
| `POST /mail/attention` | session |
| `POST /mail/bulk/delete` | session |
| `GET /mail/bulk/delete/confirm` | session |
| `POST /mail/bulk/flag` | session |
| `POST /mail/bulk/move` | session |
| `POST /mail/invitation` | session |
| `GET /mail/message` | session |
| `GET /mail/message/attachment` | session |
| `POST /mail/message/delete` | session |
| `GET /mail/message/delete/confirm` | session |
| `POST /mail/message/flag` | session |
| `POST /mail/message/images` | session |
| `GET /mail/message/part` | session |
| `GET /mail/messages` | session |
| `GET /mail/search` | session |
| `GET /mail/updates` | session |
| `GET /manifest.webmanifest` | public |
| `GET /readyz` | public |
| `GET /settings` | session |
| `POST /settings` | session |
| `POST /settings/identities` | session |
| `POST /settings/identities/delete` | session |
| `GET /settings/identities/delete/confirm` | session |
| `GET /static/` | public |
| `GET /sw.js` | public |
| `POST /undo/{id}` | session |
| `GET /{$}` | public |
<!-- end:routes -->

Never edit the block by hand: edit the router, then run `./scripts/docs.sh`.
