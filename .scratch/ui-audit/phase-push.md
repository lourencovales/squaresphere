# v1.10 phase — closing chore and push

Run date: 2025-11-19 (session). Repo: `/home/claude/webmail`. Base at start: `8ea07a1`.

## Part 1 — closing chore: `.gitignore`

Diff (`git diff` before commit):

```diff
diff --git a/.gitignore b/.gitignore
index dfbefb1..0dd0973 100644
--- a/.gitignore
+++ b/.gitignore
@@ -31,3 +31,9 @@ go.work.sum
 .pi-subagents/
 .env
 *.local.toml
+
+# --- webmail: browser-smoke build output and local shot dumps ---
+# Binary built from tools/browser-smoke/cmd/shots (not source)
+tools/browser-smoke/shots
+# Root-level screenshot dump from ad-hoc smoke runs; anchored to the repo root
+/shots/
```

Style matched: a new `# --- webmail: … ---` section after the existing one, no reformatting
of the rest of the file.

Entry rationale:

- `tools/browser-smoke/shots` — the built binary, confirmed by `file` as
  `ELF 64-bit LSB executable, x86-64, statically linked, with debug_info, not stripped`,
  5,993,885 bytes (5.9 MB). The ignore names the full path rather than the bare name
  `shots`, because a bare name would also hide `tools/browser-smoke/cmd/shots/`, which is
  source.
- `/shots/` — the root-level dump of 13 PNGs duplicating the phase-0 captures. Anchored
  with a leading slash so it can only match the repo-root directory.

Verification:

```
$ git check-ignore -v tools/browser-smoke/shots shots/
.gitignore:37:tools/browser-smoke/shots	tools/browser-smoke/shots
.gitignore:39:/shots/	shots/
```

`git status --porcelain` no longer lists either path (the only remaining `shots` matches
are the unrelated untracked evidence dirs `ticket-07-shots/`, `ticket-08-shots/`,
`ticket-09-shots/`, `ticket-09-followup-shots/`).

### Evidence under `.scratch/ui-audit/` — left alone (separate decision)

- `.scratch/ui-audit/phase0-shots/` holds **50 PNGs** plus `MANIFEST.md` and `index.md`
  (52 files total). Note: the briefing said 101 PNGs; the observed count is 50. Across
  all of `.scratch/ui-audit/` there are 88 PNGs.
- State: **untracked, and not ignored** (`git check-ignore` exits 1 for that path). Left
  exactly as-is — no `.gitignore` entry added, nothing staged. They are deliberately
  untracked evidence.

### Commit

- Hash: `1e5ca918244d89575d06741977a860c78aa4d26c`
- Subject: `chore: ignore the shots build binary and local shot dumps`
- Body records what each entry covers and why, and that this is a closing chore after the
  v1.10 phase (`8ea07a1`).
- Contents: **only** `.gitignore` (`1 file changed, 6 insertions(+)`). No ticket file was
  written for this chore, so none was committed.

## Part 2 — push

### Remote

- `git remote -v`: `origin  webmail:lourenco/webmail.git (fetch/push)`
- `git config --get remote.origin.url`: `webmail:lourenco/webmail.git`
- Host/path: `git.assilvestrar.club:4445` (via the `webmail` SSH host alias), user
  `gitea`, path `lourenco/webmail.git`.
- No credential is embedded in the URL — nothing to redact.
- Scheme: **SSH**. `core.sshCommand` is unset; the `Host webmail` stanza in
  `~/.ssh/config` supplies `HostName git.assilvestrar.club`, `Port 4445`, `User gitea`,
  `IdentityFile /home/claude/.ssh/webmail_deploy`, `IdentitiesOnly yes`.

### Key candidates (paths and permissions only — no contents read or printed)

```
~/.ssh/config                        -rw-------  (Host stanzas only)
~/.ssh/webmail_deploy                -rw-------  ED25519  fingerprint SHA256:+NZS0ibyx4Iz4XDPzaCDZilXVe5GYZuBuVgdxVxaIxE  (webmail-agent-push)
~/.ssh/webmail_deploy.pub            -rw-r--r--  same fingerprint
~/.ssh/go-nfogenerator_deploy        -rw-------  ED25519  fingerprint SHA256:BZNCpkjml4vplT19rBL0klFCJfozn6m0aFUnwcrO414  (go-nfogenerator deploy key)
~/.ssh/go-nfogenerator_deploy.pub    -rw-r--r--
~/.ssh/known_hosts                   -rw-------
```

`/home/claude/webmail-dev/` contains `ENVIRONMENT.md`, `dev.env`, `gitea.token`,
`release.secret`, `release.token`, `repo.secret` — none used; the SSH path made them
unnecessary. `ssh-add -l` reports no authentication agent; the push used the key file
directly.

**Key used:** `/home/claude/.ssh/webmail_deploy` (the key the `webmail` alias is configured
with). No token, key material, or password was printed, copied, or committed.

Push mechanism (key passed explicitly, nothing written to `.git/config`):

```
GIT_SSH_COMMAND='ssh -i /home/claude/.ssh/webmail_deploy -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new' git push origin HEAD:main
```

### Pre-push state

- `git rev-parse HEAD` → `1e5ca918244d89575d06741977a860c78aa4d26c`
- `git log --oneline -1` → `1e5ca91 chore: ignore the shots build binary and local shot dumps`
- `origin/main` **was fetched first** and was not stale: at `50f6856`, giving
  `git rev-list --count origin/main..HEAD` = **13**, and `HEAD..origin/main` = 0
  (clean fast-forward, no upstream drift).
- Remote default branch confirmed: `git ls-remote --symref origin HEAD` →
  `ref: refs/heads/main`.

### Push result

```
To webmail:lourenco/webmail.git
   50f6856..1e5ca91  HEAD -> main
```

Exit status 0. No server-side rejection of any kind (no non-fast-forward, no branch
protection, no auth failure), so there is no error message to quote.

### Post-push verification (from the remote, not local state)

```
$ git ls-remote origin refs/heads/main
1e5ca918244d89575d06741977a860c78aa4d26c	refs/heads/main        # == local HEAD

$ git fetch origin && git log --oneline origin/main -3
1e5ca91 chore: ignore the shots build binary and local shot dumps
8ea07a1 v1.10: docs, blueprint and CI bookkeeping (ticket 11)
8b1bea3 v1.10: positive structural gate (ticket 10)
```

`origin/main..HEAD` = 0 and `HEAD..origin/main` = 0 — fully in sync.

Commits pushed (13, all fast-forward on top of `50f6856`):

```
1e5ca91 chore: ignore the shots build binary and local shot dumps
8ea07a1 v1.10: docs, blueprint and CI bookkeeping (ticket 11)
8b1bea3 v1.10: positive structural gate (ticket 10)
f8772c1 v1.10: calendar desktop cells (ticket 09)
4dbada3 v1.10: filters coherence (ticket 08)
5db6838 v1.10: compose surface completion (ticket 07)
a235705 v1.10: state primitive (ticket 06)
719c032 v1.10: message-row legibility at 390px (ticket 05)
f1c5ac0 v1.10: phone density (ticket 04)
ff1efef v1.10: ticket 03 rendered verification (IMAP renewed; SMTP cert still expired)
f450e04 v1.10: pinned footer (ticket 03)
34547e8 v1.10: the .field primitive (ticket 02)
ae86976 v1.10: page shell grammar and reader capture (tickets 01, 12)
```

The twelve phase commits are the eleven above plus the closing chore; none was rebased,
amended, or rewritten, and no history operation other than a fast-forward push was
performed. No tags pushed, no branch created, no `--force`/`--mirror`.

## Constraints honoured

- No key/token/password content printed anywhere (paths and fingerprints only).
- No credential written to the repo or `.git/config`; the remote URL was not changed.
- Go test suite not run (per instruction).
- Staging index empty after the commit (`git diff --cached --name-only` → empty); the
  tree still carries the untracked `.scratch/ui-audit/` evidence and this report.
