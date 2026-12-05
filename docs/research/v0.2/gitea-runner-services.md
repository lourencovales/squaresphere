# Research: Gitea Actions runner capability + hivedav CI pinning (webmail v0.2, ticket 01)

> **Evidence-status warning.** This brief was produced by a subagent with **no web
> access and no reachable copy of the `hivedav` repository**. Every claim about
> Gitea, `act_runner`, GitHub/`act` semantics, or the `hivedav` workflow is marked
> **[UNVERIFIED — no web access]** and must be confirmed against primary sources
> before it is relied on. Claims marked *in-repo* were read from files in
> `<repo>`. Nothing here should be recorded as an answer until the
> "Needs verification" section is resolved.

## Summary

The runner behind `git.assilvestrar.club` and the exact pin strings in
`hivedav`'s `.gitea/workflows/ci.yaml` **could not be established in this run**:
there is no web tool available and no `hivedav` checkout on this filesystem.
From general knowledge (all **[UNVERIFIED — no web access]**), Gitea Actions job
containers and `services:` require a **Docker-type** `act_runner`, not the
host/label runner; whether that runner is in use at `git.assilvestrar.club` is
unknown. The pin/secret question is therefore left as searchable questions
rather than answers — **no pin strings or secret names have been invented.**

## What is confirmed in-repo (direct evidence)

1. **Claim:** v0.2 is intended to run CI on `git.assilvestrar.club`, mirroring
   hivedav. **Source:** the v0.2 map, in git history under `.scratch/webmail-v0.2/`
   (the phase's outcome is in [`record.md`](record.md)). **Support:** direct
   evidence (map "Destination": "It runs its CI on `git.assilvestrar.club`,
   mirroring hivedav's workflow"). **Confidence:** high (in-repo).
2. **Claim:** The reference CI is `hivedav` at
   `git.assilvestrar.club/lourenco/hivedav`, with `.gitea/workflows/ci.yaml` +
   a `Makefile`, shaped `test → build → release-on-tag`. **Source:**
   the v0.2 map, in git history under `.scratch/webmail-v0.2/` (Notes → "Reference CI").
   **Support:** direct
   evidence. **Confidence:** high (in-repo).
   - Note the filename given in the map is **`ci.yaml`**, not `ci.yml`.
3. **Claim:** The repo has **no remote yet** ("the repo has no remote until
   ticket 02"). **Source:** the v0.2 map, in git history under
   `.scratch/webmail-v0.2/` (Notes → "Research output"). **Support:** direct evidence; corroborated by `.git/config` having
   no `[remote]` section. **Confidence:** high (in-repo).
4. **Claim:** The webmail repo currently has **no `.gitea/workflows/` directory
   and no `Makefile`**, and no local `hivedav` checkout exists at the paths
   probed (`<hivedav-checkout>`, `<hivedav-checkout>`,
   `<hivedav-checkout>`, `/tmp/hivedav`,
   `<hivedav-worktree>`). **Source:** `read` returned ENOENT for each.
   **Support:** direct evidence (negative result). **Confidence:** medium (only
   probed paths could be checked; directory listing was not available).
5. **Claim:** Dev-stack philosophy is **"No Docker anywhere in the build or the
   tests."** **Source:** the dev environment notes (retired; git history). **Support:** direct evidence.
   **Confidence:** high (in-repo). Inference: this is a constraint the mirrored
   CI should respect — if CI cannot or should not use `services:`/Docker job
   containers, that aligns with the stated no-Docker posture.

## Findings — external claims (ALL [UNVERIFIED — no web access])

6. **Claim:** Gitea Actions (`act_runner`) exposes distinct runner **labels
   mapped to execution environments**; the default config typically maps
   `ubuntu-latest` (and similar) to a **Docker** execution using an image such
   as `node:20-bookworm`/`catthehacker/ubuntu` variants, plus optional `host`
   labels that execute steps directly on the runner machine.
   **[UNVERIFIED — no web access]. Support:** interpretation (general
   knowledge, not read from any source this run). **Confidence:** low.
7. **Claim:** **Job containers and `services:` blocks are a Docker-runner
   capability.** A Docker-labeled `act_runner` spins up each job in a container
   and can start service containers on a shared network; a **host** runner
   executes steps on the host and does **not** provide the same container
   isolation/services semantics. **[UNVERIFIED — no web access]. Support:**
   interpretation. **Confidence:** low–medium (directionally well known;
   exact version-dependent behavior unconfirmed).
8. **Claim:** Gitea Actions is derived from `nektos/act`, and `services:`
   support has historically lagged full GitHub parity, so `services:`
   availability may depend on the Gitea server version **and** the `act_runner`
   version. **[UNVERIFIED — no web access]. Support:** interpretation.
   **Confidence:** low. **Inference:** even with a Docker runner, the safe
   assumption for a first CI is "no `services:`" until proven otherwise.
9. **Claim (ticket framing, not independently verified):** hivedav pins
   `lourenco/actions/checkout@v1` and `lourenco/actions/release@…`, and the
   workflow consumes secrets named `REPO_SECRET` and `RELEASE_SECRET`.
   **Source:** the parent's ticket text. **Support:** task-provided framing —
   **not** confirmed against the hivedav workflow in this run. **Confidence:**
   low. The `release@…` ref and the exact secret usage are **unknown** and must
   be read from hivedav's `ci.yaml`.
10. **Claim:** `lourenco/actions/*` are **first-party actions hosted on the same
    Gitea instance** (`git.assilvestrar.club/lourenco/actions`), referenced by
    local path rather than a marketplace owner. **[UNVERIFIED — no web access].
    Support:** interpretation (consistent with the `lourenco/` namespace and
    Gitea's ability to reference same-instance actions). **Confidence:** low.

## Contradictions

- None found within in-repo evidence. The one tension to watch: the repo's
  explicit **"no Docker in build/tests"** posture (the dev environment notes (retired; git history))
  versus a CI that would use Docker job containers / `services:`. This is not a
  contradiction in sources, but a design question ticket 01 must settle: does
  the mirrored CI avoid `services:` altogether (e.g. run the Go tests without a
  database container), or does it deliberately use a Docker runner for CI even
  though local dev/tests avoid Docker?

## Missing evidence

- The **runner type** actually registered for `git.assilvestrar.club`
  (Docker / host / Kubernetes) — unknown.
- Whether that runner can start **job containers / `services:`** — unknown.
- The **exact pin** for `lourenco/actions/release` (branch, tag, or SHA) — unknown.
- The **exact secret names and their scope** in the hivedav repo, and whether
  they are reusable by the webmail repo — unknown.
- Whether the webmail repo must create its own copies of those secrets (secrets
  are normally repo-scoped) — unknown.
- The **Gitea server version** and **`act_runner` version** at
  `git.assilvestrar.club` — unknown (both gate `services:` support).

## Needs verification (searchable questions — resolve before recording an answer)

1. **Runner type:** What `act_runner` execution types exist (docker, host, k8s)
   and how is each selected? How do you determine which type is registered for a
   given Gitea instance — is there a UI page (Site/Repo → Actions → Runners) or
   an admin API (`GET /api/v1/.../actions/runners`)?
2. **Docker job containers:** Does Gitea Actions with a docker `act_runner` run
   each job in its own container, and how is the job image chosen (default label
   mapping vs `container:` in the job)?
3. **`services:` support:** Does Gitea Actions support the `services:` key, and
   from which Gitea / `act_runner` version? What are the known limitations
   versus GitHub Actions (health checks, shared network, port mapping)?
4. **Version gate:** What Gitea server version and `act_runner` version are
   running at `git.assilvestrar.club`? (`act_runner --version`; Gitea
   `/api/v1/version`.)
5. **hivedav pins:** What exact ref does
   `git.assilvestrar.club/lourenco/hivedav`'s `.gitea/workflows/ci.yaml` use for
   `lourenco/actions/checkout@…` (confirm `v1`) and `lourenco/actions/release@…`
   (tag / branch / SHA)?
6. **hivedav secrets:** What secret names does that workflow reference
   (`REPO_SECRET`, `RELEASE_SECRET`, …), in what `uses:`/`env:` context, and are
   they defined at repo, org, or instance scope?
7. **Secret reuse:** To mirror the workflow in the webmail repo, are the same
   secret names reusable, or must equivalent secrets be created in the webmail
   repo (secrets being repo-scoped by default)?
8. **First-party actions:** Are `lourenco/actions/checkout` and
   `lourenco/actions/release` actions hosted on `git.assilvestrar.club` itself,
   and what inputs/secrets does each require?
9. **No-Docker alternative:** If the runner cannot do `services:`, what is the
   standard pattern for running Go integration tests in Gitea Actions without a
   service container (e.g. host Postgres on the runner, a `postgres` binary, or
   skipping integration tests in CI)?

## Sources

- Kept (in-repo): the v0.2 map, in git history under `.scratch/webmail-v0.2/` — the
  authoritative in-repo statement of the CI destination, the hivedav reference
  path/filename, and the no-remote-until-ticket-02 fact. The phase's outcome is in
  [`record.md`](record.md).
- Kept (in-repo): the dev environment notes (retired; git history) — the "no Docker in build/tests"
  posture and the local Postgres/test-account setup the CI must reconcile with.
- Kept (in-repo): `.git/config` — confirms no remote configured.
- **Rejected / unavailable:** the `hivedav` repository
  (`git.assilvestrar.club/lourenco/hivedav`) — not present on this filesystem at
  any probed path, and not reachable (no network tool).
- **Unavailable:** all Gitea / `act_runner` primary docs — no web access this
  run, so no external URL is cited (citing one would be fabricated).

## Next steps

1. With network access, read hivedav's `.gitea/workflows/ci.yaml` verbatim to
   capture the exact `uses:` pins and secret references (questions 5–8).
2. Query the Gitea instance for the runner type/version and the Gitea version
   (questions 1, 4) — this is the decision-critical unknown for `services:`.
3. Only then draft the webmail `.gitea/workflows/ci.yaml`, choosing between a
   Docker runner with `services:` and a no-Docker runner with host Postgres.

## Supervisor coordination

The parent orchestrator already steered this run (proceed without web tools,
mark claims unverified, do not invent pins/secrets). No further coordination
needed; the brief is returned as-is for external verification.
