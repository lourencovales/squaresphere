# 07: Enable SQLite OFD locking in code

**Type:** task
**Blocked by:** —
**Status:** resolved

The v0.7 whole-release review found a hardening gap: the ops docs tell an
operator to set `MODERNC_SQLITE_OFD_LOCK=1`, but nothing in the code enables it,
so an install that skips the line silently runs on POSIX record locks.

That matters because a POSIX lock belongs to the `(process, inode)` pair: **any**
`close()` of any descriptor for the database file anywhere in the process strips
SQLite's transaction locks, which can corrupt the database. Today the app does
not open the file directly (backups use `VACUUM INTO`), so the practical risk is
low — but it is a footgun waiting for the first piece of code that stats or reads
the file, and it should not depend on an environment variable an operator can
forget.

## Work

- Call `sqlite.OFDLocking(true)` in the SQLite driver **before the first
  connection is opened** (it is process-wide and returns
  `ErrOFDLockingTooLate` afterwards).
- Tolerate `ErrOFDLockingUnavailable` (non-Linux, or a kernel/filesystem that
  rejects OFD locks and falls back to POSIX): log it and continue — do not fail
  startup.
- Keep the environment variable as an escape hatch and note it in
  `docs/deployment.md` §11, reworded so the code, not the operator, is the
  default.
- Test: the call happens before the first `sql.Open` (and the unavailable path is
  handled, e.g. via an injectable hook or a build-tagged test).

## Acceptance criteria

- A SQLite deployment takes OFD locks without any environment variable.
- Startup still succeeds where OFD locks are unavailable.
- `docs/deployment.md` no longer presents the variable as required.

## Verification

- Unit test for ordering/handling; the existing gate; an independent `reviewer`
  pass.

## Resolution

Commits `431c077` (implementation) and `e4a27df` (review fixes) on `v0.8`.

`sqlite.Open` now calls `enableOFDLocking` before the first connection, so a
SQLite deployment takes OFD locks with no environment variable. `Unavailable`
and `TooLate` are logged and never fatal. Actioned from review: the escape hatch
is real — an explicit `MODERNC_SQLITE_OFD_LOCK` is left to the driver, so `=0`
still switches OFD locks off — and `Open` logs the mode actually in effect (the
query runs after the ping, so a filesystem that rejects F_OFD has already fallen
back). Tests pin the call order, both tolerated errors, the hatch, and the
ordering against the real driver in a re-exec'd child process, and neutralise an
ambient `MODERNC_SQLITE_OFD_LOCK` so they cannot pass vacuously.

Independently reviewed twice (the second pass re-verified the fixes against the
driver source); verdict **OK**.
