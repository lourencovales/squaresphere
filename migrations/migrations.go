// Package migrations embeds the SQL migration files applied by
// internal/store's migration runner. Files are named
// <version>_<name>.sql and applied in ascending version order.
package migrations

import "embed"

// FS holds the embedded migration files. It is the single source of truth for
// the schema; the runner reads it and never touches the filesystem.
//
//go:embed *.sql
var FS embed.FS
