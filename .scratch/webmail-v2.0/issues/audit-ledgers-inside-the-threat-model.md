# 05: Three audit ledgers sit inside the threat model

**Status:** resolved
**Type:** task
**Blocked by:** none

## Symptom

`docs/security/threat-model.md` is the model: threats, boundaries, mitigations,
accepted risks and known gaps. Its `## Follow-ups` section also carries three
**review records** — tables of findings from passes that have already happened.
They are history, not a security claim about today's code, and they live in the
document a reader consults to learn what the model defends.

## Evidence

At `3dfdb1b`, `docs/security/threat-model.md` `## Follow-ups` (from line 575)
contains three tables:

1. The disposition table for what the model itself surfaced (coverage, QUOTA,
   session revocation, SVG descendant survival, unsigned invitations, the scale
   envelope).
2. `### From the v1.0 adversarial pass` — a pass that attacked all fourteen
   mitigations and falsified four claims; the table is per-finding, with the
   verdicts `P2`/`P3`/`P1 (re-check)` and the fix that closed each.
3. `### From the v1.0 executing security re-audit` — the later executed pass, ten
   findings, each closed by a claim correction or a code fix.

Tables 2 and 3 are ledgers: every row is dated by the pass, quotes the claim that
was wrong and the test that now pins the fix. They are valuable exactly as
records — which is why they do not belong in the model. The threat model's own
claims are written in the present ("T5 keeps the password encrypted"), and a
ledger written in the past tense beside them makes a reader read mitigation text
and audit text as one body. The same content has a defined home:
`.scratch/<version>/<topic>.md` post-close notes, and `.scratch/ui-audit/` for
review evidence.

## Done means

- The two pass ledgers (adversarial pass, executing re-audit) move to a dated
  record under `.scratch/` — a post-close note beside the phase, not a new ticket
  — with their rows intact and their dates preserved.
- `docs/security/threat-model.md` keeps what the model needs from them: the
  claims they corrected are corrected **in the threat sections themselves**, and
  `## Follow-ups` keeps one table of dispositions plus a single pointer to the
  record. A reader who wants the history follows one line; a reader who wants the
  mitigation reads the model without it.
- The first table is the judgement call: it is dispositions, not a ledger, so it
  may stay — but if it stays it should not restate the fixes the pass tables
  describe.
- No mitigation text loses a caveat in the move. Any row that is the only home of
  a live limitation (for example the accepted residual on the service-worker page
  cache window) has its limitation restated where the model states it before the
  ledger moves.

## Comments

Filed from the documentation sweep. Deliberately **not** moved in the sweep's own
commit: reorganising a security document is its own change with its own review,
and a move made inside a docs-tidy commit is a move nobody re-reads.

## Comments

Resolved 2026-12-05 by deleting the document rather than moving its ledgers.
`docs/security/threat-model.md` is gone at operator direction: security has been
reviewed, and a model plus two audit ledgers describing passes that closed is
history that no reader consults for today's code. The ledgers, the accepted
risks and the known gaps are in git history with the rest of the v1.0 security
work; `docs/compatibility.md` and `docs/security/security-review-brief.md` now
say so instead of linking to a file that no longer exists.
