All reads complete. Note on method: `git show`/committed-range inspection is not available to me (`watchdog_diff` excludes committed ranges), but `.git/refs/heads/main` = `2c24e573…` and the working tree shows no tracked modifications, so the files I read are exactly commit `2c24e57`'s state; the old text was taken from the dated supersession notes and the recon record.

## Review

- Correct:
  - **dev-environment.md trap bullet (243–267)** — every claim checks out against the code: `fixtures_test.go` sets `fixturesFolder = "FixtureCorpus"` (line 38), passes it to both scripts (`runFixtureScript(t, root, "seed-mail.sh", account, fixturesFolder)` and the reset calls), registers `deleteFixtureFolder` cleanup that removes it, and `TestFixtureCorpusResetLeavesInboxCorpus` is the INBOX-survival regression test exactly as described. "Creates and removes" is accurate (reset creates the missing mailbox; cleanup deletes it).
  - **"`scripts/seed-mail.sh test1` still loads the capture fixture"** — true: both scripts take `${2:-INBOX}` and the repo-facing human workflow is unchanged; no folder argument needed. The ambiguity risk is answered in all three places.
  - **"MESSAGES = 50"** — verified without touching the mailbox: `scripts/import-corpus.sh:25` `COUNT = 50`, `scripts/seed-mail.sh` refuses partial corpora, and the docs say 50 consistently (dev-environment.md:256, frontend.md:305, tests/integration/README.md:66).
  - **Obsolete workaround deleted, not softened** — no file instructs re-seeding after the gate. The old protocol appears only inside the two clearly dated supersession notes (dev-environment.md:262–267, frontend.md:308–310) as quoted history. `tools/browser-smoke/README.md:118–123` now scopes re-seed to "after an experiment that changed INBOX, not after `go test ./...`". The seed-once instruction that remains (after a fresh checkout or an INBOX-changing experiment) is legitimate and not a ritual.
  - **No second, still-live trap was covered by the deleted protocol** — lane 1's other work (folder discovery, quota) is read-only on `test1`; lanes 2/3 touch only `test2`/`test3`; the smoke harness's appends/expunges are unique-subject idempotent. Nothing else in the suite destroys `test1`'s INBOX.
  - **`curl /mail`** — criterion 5 holds: every mention (dev-environment.md:257, frontend.md:303) warns it is *not* valid and directs the reader to IMAP + the app render.
  - **Supersession dates** — `2026-11-19` matches the documented host clock of this environment (`ticket-10-close.md:122`, `smtp-cert-probe.md:13`, etc.), not an invented date; both notes are resolutions, not open questions, and neither contradicts the text above it.
  - **Lane table + new paragraph** (tests/integration/README.md:53, 61–69) agrees with fixtures_test.go and with the other three documents.
  - **Credentials** — none in the docs; only out-of-repo paths are referenced.

- Finding: **P2** — `docs/dev-environment.md:210` still says `go run ./cmd/smoke   # 18 PASS / 1 SKIP` and its "What it checks" list (222–230) omits the checks the tool itself documents (calendar views/grid, alarms, iMIP banner, compose send completion), while `tools/browser-smoke/README.md:70` says `21 PASS / 1 SKIP`. The four documents therefore disagree on the smoke check count. Almost certainly pre-existing staleness adjacent to (not caused by) the fixture correction, so not a P1; smallest fix: update dev-environment.md's count and check list to match the tool's README. I could not verify the true current PASS count — that needs a probe run, which is out of my scope.

- Merge verdict: **OK with notes** — the fixture-doc correction is true of the code as committed, the workaround is deleted rather than softened, records are superseded with dated notes, and the only cross-document contradiction found is the stale `18 PASS` count above.

---

```markdown
# Review — fixture-isolation docs (commit 2c24e57, doc half)

Reviewer: reviewer subagent, 2026-11-19. Bounded review per prompt.

## Scope and method
- Reviewed the current state of the four named files as committed in `2c24e57`
  (verified `.git/refs/heads/main` = `2c24e573…` and no tracked working-tree
  modifications). `git show` of the committed hunks was not available to this
  toolset; the "before" text was taken from the dated supersession notes and
  `.scratch/webmail-v1.10/recon-fixture-isolation.md`.
- Cross-checked every code-dependent claim against `scripts/seed-mail.sh`,
  `scripts/reset-mail.sh`, `tests/integration/fixtures_test.go`, and
  `scripts/import-corpus.sh` (read only for the `COUNT = 50` claim).
- Read `.scratch/webmail-v1.10/backlog.md` §1 and
  `.scratch/webmail-v1.10/recon-fixture-isolation.md` as the intended truth.

## Verdict: PASS WITH FINDINGS (1 × P2)

## Correct — verified claims
- `docs/dev-environment.md:245–267` (trap bullet): `TestFixtureCorpusSeedAndReset`
  seeds/resets in `test1`'s `FixtureCorpus` folder (`fixtures_test.go:38`,
  `runFixtureScript(..., fixturesFolder)`), creates it (both scripts create a
  missing mailbox) and removes it at cleanup (`deleteFixtureFolder`); INBOX is
  never seeded or reset by the suite except by APPEND in
  `TestFixtureCorpusResetLeavesInboxCorpus` (`fixtures_test.go:107`), which only
  adds, never expunges.
- `scripts/seed-mail.sh test1` / `scripts/reset-mail.sh test1` unchanged for the
  human workflow (`${2:-INBOX}`); stated in all three affected docs. No ambiguity.
- `MESSAGES = 50` is true of the generator: `scripts/import-corpus.sh:25`
  `COUNT = 50`; seed refuses partial corpora. All three docs say 50 consistently.
- Obsolete re-seed-after-gate protocol is deleted, not softened: it survives only
  as quoted history inside the two dated supersession notes. No file tells a
  reader to re-seed before capture as current protocol.
- No second still-live trap was covered by the deleted instruction: lane 1's
  folder-discovery/quota tests are read-only on `test1`; lanes 2/3 touch only
  `test2`/`test3`; smoke appends/expunges are unique-subject idempotent.
- `curl /mail` is never offered as a validity check; all mentions warn it is not
  (`docs/dev-environment.md:257`, `docs/frontend.md:303`).
- Supersession notes are dated `2026-11-19`, consistent with the environment's
  documented host clock (`smtp-cert-probe.md:13`, `ticket-10-close.md:122`);
  both read as resolutions, not open questions, and agree with the text above.
- Lane table (`tests/integration/README.md:53`) and the new paragraph (:61–69)
  match `fixtures_test.go` and the other three documents.
- No credential value, token or key appears in the reviewed files; paths only.

## Findings
- **F1 — P2:** `docs/dev-environment.md:210` says `go run ./cmd/smoke   # 18 PASS
  / 1 SKIP`, and the "What it checks" list (:222–230) omits calendar views/grid,
  alarms, the iMIP banner and compose-send completion, while
  `tools/browser-smoke/README.md:70` says `21 PASS / 1 SKIP` and documents those
  checks. The four reviewed documents disagree on the smoke check count. Likely
  pre-existing staleness adjacent to (not caused by) the fixture correction.
  Smallest fix: update dev-environment.md's count and check list to match the
  tool's README. Not verified against a live probe run (out of scope).

## Could not verify
- The exact committed hunks (no committed-range diff tool in this session);
  compensated by confirming HEAD = `2c24e57` with a clean working tree.
- The live PASS/SKIP count of `cmd/smoke` (would require a probe run).
- The live `MESSAGES = 50` on the server (mailbox probes out of scope); verified
  against the generator instead.
```

VERDICT: PASS WITH FINDINGS
- F1 (P2): `docs/dev-environment.md:210` still says `18 PASS / 1 SKIP` for `cmd/smoke` and its check list omits calendar views/grid, alarms, iMIP and compose-send; `tools/browser-smoke/README.md:70` says `21 PASS / 1 SKIP` — cross-document contradiction, likely pre-existing, not caused by this commit.
- Still-stale instruction I would fix first: the `18 PASS / 1 SKIP` line and check list at `docs/dev-environment.md:210,222–230` (reconcile with the tool's README).
- Everything else verified true of the code as committed: folder isolation, script defaults (`${2:-INBOX}`), `MESSAGES = 50` (`import-corpus.sh:25` `COUNT = 50`), obsolete re-seed protocol deleted not softened (only quoted inside the dated supersession notes at `dev-environment.md:262` and `frontend.md:308`, dates consistent with the documented host clock), no second trap uncovered, no `curl /mail` validity check anywhere, no credential values.
- Could not verify: the exact committed hunks (no committed-range diff tool; HEAD confirmed = `2c24e57` with clean tree), the live smoke PASS count, and the live mailbox count (verified against the corpus generator instead).