# Quota and ManageSieve are not part of the 2.0 surface

**Status:** accepted (v2.0). Supersedes the two rows of
[ADR-0027](0027-documentation-is-generated-or-pruned.md)'s compatibility contract
that promised a "graceful-unavailable path" for them, and the app bar's five
destinations in
[ADR-0020](0020-one-composition.md)'s contract statement.

## Context

Two features shipped that had never run against a server providing them:

- **Quota** — the `QUOTA`/`GETQUOTAROOT` client, the sidebar meter and its
  graceful-degradation path. The reference Dovecot does not load the quota
  plugin, so the footer's real state was always "unavailable".
- **Sieve filters** — the ManageSieve (RFC 5804) client, the script builder, the
  raw editor and seven `/filters` routes. The reference stack refuses 4190, so
  every path was verified against fakes only.

Three documents described both as **"config-gated"**: `README.md`'s feature
table and its footnotes 8 and 14, and `docs/deployment.md`'s "Quota and
ManageSieve are unsupported" table. Nothing gated them. `[managesieve]` had
`host`, `port` and `tls_mode` and no enabled flag; the routes registered
unconditionally; `cmd/squaresphere/main.go` supplied the filter store
unconditionally; and the app bar could not express a missing destination —
`barLinks` was a fixed five-entry var and `appBarLinks` took only the current
mode. So an operator read "unsupported" about a surface the app bar offered.

The honest options were to build the gate, or to remove the features. A gate is
a mechanism with a config key, a feature set threaded through the render layer,
and an off state nobody would ever turn on — more machinery than the two
surfaces are worth, for code that has never worked against a real server.

## Decision

**Remove both features outright.** No flag, no hidden surface, no
graceful-unavailable path.

- `internal/managesieve` (client, builder, connection manager), the seven
  `/filters` routes and their handlers, the filter-store seam and its templates
  are deleted.
- The `QUOTA` client, `mailbox.Quota`, the sidebar meter, its request-memo entry
  and its CSS are deleted.
- `[managesieve]` leaves the configuration surface, so `docs/configuration.md`
  and `config.example.toml` lose a section rather than gain an `enabled` key.
- **The app bar lists four destinations**: Mail, Calendar, Contacts, Settings.
  The render baselines were re-captured for that one layout change.

What remains is the historical fact that neither path had ever been verified —
which is recorded here rather than as a support caveat on a surface that no
longer exists.

## Considered Options

- **Feature-flag both.** Rejected: a flag for one or two surfaces is more code
  than the surfaces, and nothing in the repository would ever set it.
- **Remove Sieve, keep the quota client.** Rejected: the QUOTA client has no
  caller once the footer is gone, and both had the same verification status, so
  keeping one would be an arbitrary line rather than a principled one.
- **Leave them and correct the "config-gated" prose.** Rejected: the maintainer's
  requirement is that 2.0 does not ship unverified features visible in the
  interface, and prose cannot fix that.

## Consequences

- **A route family leaves the contract.** `docs/routes.md`'s generated inventory
  loses seven rows, and `docs/compatibility.md` states four app bar
  destinations, not five. Both changed in the same series as this removal, so the
  contract was never briefly wrong.
- **The configuration surface shrinks** by one section and three keys. Unknown
  keys abort startup, so a deployment that still carries `[managesieve]` in its
  TOML now fails to start with an error naming the setting. That is the intended
  behaviour and is called out in the v2.0 `CHANGELOG` entry as a breaking change.
- **The dead client is not recoverable from the shipped code.** It is in git
  history; nothing in the tree depends on it, and re-adding it means re-adding the
  verification the reference stack still cannot provide.
- **Calendar is not part of this decision**, and its own "config-gated" claim was
  equally false. It is still always available, pointed at `caldav.url`; the prose
  was corrected rather than the feature removed, because it is the one surface of
  the two that a deployment can actually exercise.
- **The coverage floor moved**, since deleted code carries deleted tests. It was
  verified before and after rather than assumed.
