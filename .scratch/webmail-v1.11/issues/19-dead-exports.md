# 19: Dead exports with no caller

**Status:** open
**Type:** task
**Lane:** D — `../../ponytail/lane4-storage-lean.md` finding 8
**Report finding:** 19 (nice to have)
**Blocked by:** (none)

## Brief

`deadcode -test ./...` plus grep finds no caller for five exported symbols:
`Duration.MarshalText` and `Duration.String` (`internal/config/config.go:42,50`),
`RebuildSearchIndex` (`internal/storage/sqlite/cache.go:401`, documented as the
search-index repair path but called only from its own test), `loadMigrations`
(`internal/store/migrate.go:81`, test-only) and `store.Open`
(`internal/store/store.go:109-113`). There is also a dangling doc comment about
a symbol that no longer exists (`internal/storage/storage.go:24-26`).

**The report's second half is wrong, and this ticket does not fix it.**
Finding 19 says `store.Open` is a "second way to build a pool with the sizing
skipped" and should be kept and fixed. It is not: `Open` is

```go
// Open creates a pool for dsn and verifies connectivity before returning.
// It is OpenWithConfig with the connection limits left to their derivation.
func Open(ctx context.Context, dsn string) (*Store, error) {
	return OpenWithConfig(ctx, Config{DSN: dsn})
}
```

and `OpenWithConfig` runs `poolLimitsFrom(cfg, cfg.NumAccounts)` and, when the
account count moves the limits, closes and reopens the pool once to apply them.
There is no unsized path, no configured bound is dropped, and `Open` has **no
caller at all** — the one real path already calls `OpenWithConfig`
(`internal/storage/postgres.go:24`). So the fix is deletion, not repair:

**Decided:** delete all five symbols — the four dead exports **and
`store.Open`** — and repoint the two `loadMigrations` call sites at
`loadMigrationsFrom(migrations.Postgres())`. Nothing else is repointed, because
nothing else calls what is being deleted.

## Reproduce first

A **pre-change** `deadcode` capture, not a test, because the defect is dead API
rather than wrong behaviour:

```sh
deadcode -test ./...            # or: go run golang.org/x/tools/cmd/deadcode@latest -test ./...
```

at HEAD, before any deletion, pasted into `## Comments`, showing all five
symbols as unreachable. This capture is the evidence. The same command run
**after** the deletion proves nothing — the symbols no longer exist, so it can
only report nothing — and must not be offered as the proof.

## Acceptance

- `Duration.MarshalText`, `Duration.String`, `RebuildSearchIndex`,
  `loadMigrations` and `store.Open` are deleted.
- **One co-edit, stated once:** the two tests in `internal/store/migrate_test.go`
  that call `loadMigrations` (`:91` and `:265`) are repointed at
  `loadMigrationsFrom(migrations.Postgres())`. That repoint is the only edit to
  an existing test; the tests covering `Duration.MarshalText`, `Duration.String`
  and `RebuildSearchIndex` are deleted with their subjects. No other test is
  co-edited.
- The dangling comment in `internal/storage/storage.go:24-26` is deleted.
- The pre-change `deadcode` output is in `## Comments`, with the command used
  and the HEAD revision.
- `RebuildSearchIndex`'s removal does not leave documentation claiming an
  operator-run repair path. **No migration file is touched**: an applied
  migration's text is a historical record, and
  `migrations/sqlite/0008_envelope_fts.sql` does not name the symbol (checked).
  `docs/deployment.md` does not name it either; if it turns out to, that
  sentence is corrected here.
- No behaviour change in `internal/config`'s parsing, `internal/store`'s
  migration runner or the SQLite cache; the store is opened exactly as before,
  through `OpenWithConfig`.
- The net diff is negative lines, recorded in `## Comments`.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`internal/config/config.go`, `internal/config/config_test.go`,
`internal/storage/sqlite/cache.go` (`RebuildSearchIndex` only),
`internal/storage/sqlite/cache_test.go`, `internal/store/migrate.go`,
`internal/store/migrate_test.go`, `internal/store/store.go`,
`internal/store/store_test.go`, `internal/storage/storage.go` (the dangling
comment only). No file under `migrations/`.
