// Package migrations embeds the SQL migration files applied by internal/store's
// migration runner. Files are named <version>_<name>.sql and applied in
// ascending version order.
//
// There are two sets, one per SQL dialect — postgres/ and sqlite/ — versioned
// in lockstep: the same versions and names, describing the same tables and
// columns, with two recorded exceptions. SQLite alone carries the 0008 FTS
// index, and from then on the shared migrations keep each set contiguous, so
// postgres/0008_user_density.sql pairs with sqlite/0009_user_density.sql. The
// schema-equality test in this package fails if either set drifts.
package migrations

import (
	"embed"
	"io/fs"
)

// postgresFS and sqliteFS hold the two embedded migration sets. They are the
// single source of truth for each schema; the runner reads them and never
// touches the filesystem.
//
//go:embed postgres/*.sql
var postgresFS embed.FS

//go:embed sqlite/*.sql
var sqliteFS embed.FS

// Postgres returns the Postgres migration set, rooted at the files themselves
// (0001_init.sql, not postgres/0001_init.sql), so a runner can read "." the
// same way for either set.
func Postgres() fs.FS { return sub(postgresFS, "postgres") }

// SQLite returns the SQLite migration set, rooted at the files themselves.
func SQLite() fs.FS { return sub(sqliteFS, "sqlite") }

// sub descends into dir. The directory is embedded above, so the only possible
// error is a programming mistake; panic rather than hand the caller a nil FS.
func sub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
