# Documentation

Every document once, in the tier that owns it. When two documents disagree, the
higher tier wins: an operator document is corrected to match the agent
documentation, and history is never edited to match either.

- **Operator** — minimal and current. What an installer, an upgrader or an
  auditor reads. If it is wrong, that is a bug.
- **Agent** — authoritative. What an implementer or an agent reads before
  changing code. Reviewed with the change it describes.
- **History** — append-only. Records of what was believed and done, with dates.
  Superseded by a later record; never rewritten.

Two rules follow from the tiers. A document is **generated from code or it is
prose review owns** — no test reads a document ([ADR-0027](adr/0027-documentation-is-generated-or-pruned.md)).
And a fact lives in one place: every other document links to it rather than
restating it.

## Operator

| Document | What it answers |
| --- | --- |
| [`README.md`](../README.md) | What it is, what it does, how to run it, and the way into every other document. |
| [`deployment.md`](deployment.md) | Prerequisites, database, systemd, TLS, Dovecot/Postfix, backup, upgrades. |
| [`configuration.md`](configuration.md) | Every key, its `SQUARESPHERE_*` override and its default. |
| [`compatibility.md`](compatibility.md) | What is frozen, how it may change, and the support envelope. |
| [`routes.md`](routes.md) | The registered routes and whether each needs a session. Its inventory is generated from the router. |
| [`CHANGELOG.md`](../CHANGELOG.md) | Every release: its shipped entries, then its release narrative. The release body is extracted up to the `<!-- /release-body -->` marker. |
| [`../config.example.toml`](../config.example.toml) | The same keys as `configuration.md`, as a copyable file. |

## Agent

| Document | What it answers |
| --- | --- |
| [`AGENTS.md`](../AGENTS.md) | The working agreements: review, tests, log levels, generated documentation, secrets. |
| [`DESIGN.md`](DESIGN.md) | The design rules the UI is held to; its token frontmatter is generated from `static/app.css`. |
| [`GLOSSARY.md`](GLOSSARY.md) | The domain vocabulary — one spelling per concept, and the synonyms not to use. |
| [`adr/README.md`](adr/README.md) | Every durable decision, indexed with its status. Start here before changing a frozen interface. |
| [`frontend.md`](frontend.md) | How the client works: fragments, native controls, the one script, focus, history, the service worker. |
| [`agents/README.md`](agents/README.md) | How work is filed and closed locally, and what a decision has to become. |
| [`agents/engineering-lessons.md`](agents/engineering-lessons.md) | Twelve checks; read before implementing a ticket that cites a measurement, or writing a gate. |

## History

| Document | What it records |
| --- | --- |
| [`blueprint.json`](blueprint.json) | The plan of record for phases up to v2.0, as machine-readable JSON. Frozen after v2.0; no rendering is committed. |
| [`benchmarks.md`](benchmarks.md) | Measured numbers, the method, the hardware. Dated measurements, not a current picture. |
| [`research/README.md`](research/README.md) | The primary-source briefs gathered before the blueprint, and the palette audit. Verbatim evidence; not maintained. |

`.scratch/` is not a tier and is not tracked. Tickets, phase records, recon notes
and screenshot dumps stay on the machine that produced them; a decision that
outlives its work becomes an ADR, and what was done is the code and the git
history ([ADR-0028](adr/0028-local-scratch-is-not-a-record.md)).

## Generated sections

`./scripts/docs.sh` writes the two sections that duplicate something a machine
can read, and `-check` reports staleness without rewriting:

| Section | Source |
| --- | --- |
| the route inventory in [`routes.md`](routes.md) | `internal/server/routes.go` |
| the token frontmatter in [`DESIGN.md`](DESIGN.md) | `static/app.css` |

Run it in the same commit as a change that moves a route or a design token.
Nothing else is generated, and nothing reads a document to check it.
