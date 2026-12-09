package migrations_test

import (
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"git.assilvestrar.club/lourenco/squaresphere/migrations"
)

// This file keeps the two migration sets honest. It parses the DDL of both
// dialects into a normalized description — table names, column names, primary
// keys, explicit indexes, column nullability, and every foreign key's delete
// action — rather than string-comparing raw SQL, and fails if the sets describe
// different schemas. It needs no database, so it guards every `go test ./...`
// run, Postgres or not. Column defaults differ by design (now() vs unixepoch(),
// jsonb vs TEXT) and are deliberately excluded.

var (
	reCreateTable = regexp.MustCompile(`(?is)^CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*\((.*)\)$`)
	reAlterAdd    = regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+([A-Za-z_][A-Za-z0-9_]*)\s+ADD\s+COLUMN\s+(.*)$`)
	reAlterDrop   = regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+([A-Za-z_][A-Za-z0-9_]*)\s+DROP\s+COLUMN\s+(?:IF\s+EXISTS\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	reDropTable   = regexp.MustCompile(`(?is)^DROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	reDropIndex   = regexp.MustCompile(`(?is)^DROP\s+INDEX\s+(?:IF\s+EXISTS\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	reRenameTable = regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+([A-Za-z_][A-Za-z0-9_]*)\s+RENAME\s+TO\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reCreateIndex = regexp.MustCompile(`(?is)^CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?([A-Za-z_][A-Za-z0-9_]*)\s+ON\s+([A-Za-z_][A-Za-z0-9_]*)\s*\((.*)\)$`)
	// Both dialects put the cascade inline on the referencing column
	// ("user_id ... REFERENCES users (id) ON DELETE CASCADE"), but the action is
	// optional syntax, so it is captured separately and defaulted to NO ACTION.
	reReferences = regexp.MustCompile(`(?is)\bREFERENCES\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(\s*([A-Za-z_][A-Za-z0-9_]*)\s*\)(?:\s+ON\s+DELETE\s+(CASCADE|RESTRICT|SET\s+NULL|SET\s+DEFAULT|NO\s+ACTION))?`)
	reNotNull    = regexp.MustCompile(`(?is)\bNOT\s+NULL\b`)
)

// schema is a normalized description of one dialect's migrations.
type schema struct {
	tables   map[string]map[string]bool // table -> column names
	pk       map[string]map[string]bool // table -> primary-key column names
	indexes  map[string]string          // index name -> "table(col1, col2 ...)"
	nullable map[string]map[string]bool // table -> nullable column names
	fk       map[string]string          // "table.column" -> "reftable(refcol) on delete <action>"
}

func newSchema() *schema {
	return &schema{
		tables:   map[string]map[string]bool{},
		pk:       map[string]map[string]bool{},
		indexes:  map[string]string{},
		nullable: map[string]map[string]bool{},
		fk:       map[string]string{},
	}
}

// setNullable records column as nullable in table unless it is a primary-key
// column, which is NOT NULL in both dialects even without the words.
func (s *schema) setNullable(table, column, def string) {
	if reNotNull.MatchString(def) {
		return
	}
	if s.nullable[table] == nil {
		s.nullable[table] = map[string]bool{}
	}
	s.nullable[table][column] = true
}

// setForeignKey records the foreign key on table.column, if def declares one.
func (s *schema) setForeignKey(table, column, def string) {
	m := reReferences.FindStringSubmatch(def)
	if m == nil {
		return
	}
	action := "no action"
	if m[3] != "" {
		action = strings.Join(strings.Fields(strings.ToLower(m[3])), " ")
	}
	s.fk[table+"."+column] = strings.ToLower(m[1]) + "(" + strings.ToLower(m[2]) + ") on delete " + action
}

// apply folds one statement into the schema. Statements that do not describe a
// table, column, key, or index are ignored.
func (s *schema) apply(stmt string) {
	switch {
	case reCreateTable.MatchString(stmt):
		m := reCreateTable.FindStringSubmatch(stmt)
		name := strings.ToLower(m[1])
		cols := map[string]bool{}
		pk := map[string]bool{}
		for _, def := range splitTopLevel(m[2]) {
			upper := strings.ToUpper(strings.TrimSpace(def))
			if upper == "" {
				continue
			}
			switch {
			case strings.HasPrefix(upper, "PRIMARY KEY"):
				for _, c := range parenColumns(def) {
					pk[c] = true
				}
			case strings.HasPrefix(upper, "FOREIGN KEY"):
				// A table-level foreign key: record its delete action against the
				// referencing column named in the local column list.
				if columns := parenColumns(def); len(columns) > 0 {
					s.setForeignKey(name, columns[0], def)
				}
			case strings.HasPrefix(upper, "UNIQUE"),
				strings.HasPrefix(upper, "CHECK"),
				strings.HasPrefix(upper, "CONSTRAINT"):
				// A table-level constraint; it does not add a column.
			default:
				col := firstIdentifier(def)
				if col == "" {
					continue
				}
				cols[col] = true
				isPK := strings.Contains(upper, "PRIMARY KEY")
				if isPK {
					pk[col] = true
				}
				if !isPK {
					s.setNullable(name, col, def)
				}
				s.setForeignKey(name, col, def)
			}
		}
		s.tables[name] = cols
		if len(pk) > 0 {
			s.pk[name] = pk
		}
	case reAlterAdd.MatchString(stmt):
		m := reAlterAdd.FindStringSubmatch(stmt)
		name := strings.ToLower(m[1])
		col := firstIdentifier(m[2])
		if col == "" {
			return
		}
		if s.tables[name] == nil {
			s.tables[name] = map[string]bool{}
		}
		s.tables[name][col] = true
		s.setNullable(name, col, m[2])
		s.setForeignKey(name, col, m[2])
	case reAlterDrop.MatchString(stmt):
		m := reAlterDrop.FindStringSubmatch(stmt)
		table, column := strings.ToLower(m[1]), strings.ToLower(m[2])
		delete(s.tables[table], column)
		delete(s.pk[table], column)
		delete(s.nullable[table], column)
		delete(s.fk, table+"."+column)
	case reDropTable.MatchString(stmt):
		name := strings.ToLower(reDropTable.FindStringSubmatch(stmt)[1])
		delete(s.tables, name)
		delete(s.pk, name)
		delete(s.nullable, name)
		for key := range s.fk {
			if strings.HasPrefix(key, name+".") {
				delete(s.fk, key)
			}
		}
	case reRenameTable.MatchString(stmt):
		m := reRenameTable.FindStringSubmatch(stmt)
		from, to := strings.ToLower(m[1]), strings.ToLower(m[2])
		if cols, ok := s.tables[from]; ok {
			s.tables[to] = cols
			delete(s.tables, from)
		}
		if pk, ok := s.pk[from]; ok {
			s.pk[to] = pk
			delete(s.pk, from)
		}
		if nullable, ok := s.nullable[from]; ok {
			s.nullable[to] = nullable
			delete(s.nullable, from)
		}
		for key, def := range s.fk {
			if column, ok := strings.CutPrefix(key, from+"."); ok {
				delete(s.fk, key)
				s.fk[to+"."+column] = def
			}
		}
	case reCreateIndex.MatchString(stmt):
		m := reCreateIndex.FindStringSubmatch(stmt)
		s.indexes[strings.ToLower(m[1])] = strings.ToLower(m[2]) + "(" + normalizeColumns(m[3]) + ")"
	case reDropIndex.MatchString(stmt):
		delete(s.indexes, strings.ToLower(reDropIndex.FindStringSubmatch(stmt)[1]))
	}
}

// lines renders the schema as sorted, comparable lines.
func (s *schema) lines() []string {
	var out []string
	for name, cols := range s.tables {
		out = append(out, fmt.Sprintf("table %s: %s", name, sortedKeys(cols)))
	}
	for name, pk := range s.pk {
		out = append(out, fmt.Sprintf("pk %s: %s", name, sortedKeys(pk)))
	}
	for name, def := range s.indexes {
		out = append(out, fmt.Sprintf("index %s: %s", name, def))
	}
	for name, cols := range s.nullable {
		out = append(out, fmt.Sprintf("nullable %s: %s", name, sortedKeys(cols)))
	}
	for key, def := range s.fk {
		out = append(out, fmt.Sprintf("fk %s: %s", key, def))
	}
	sort.Strings(out)
	return out
}

// readSchema parses every migration in fsys into its normalized description.
func readSchema(t *testing.T, fsys fs.FS) []string {
	t.Helper()
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	s := newSchema()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		body, err := fs.ReadFile(fsys, entry.Name())
		if err != nil {
			t.Fatalf("read migration %s: %v", entry.Name(), err)
		}
		for _, stmt := range splitStatements(string(body)) {
			s.apply(stmt)
		}
	}
	return s.lines()
}

// migrationNames returns the migration filenames in fsys, sorted.
func migrationNames(t *testing.T, fsys fs.FS) []string {
	t.Helper()
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	var out []string
	for _, entry := range entries {
		if !entry.IsDir() {
			out = append(out, entry.Name())
		}
	}
	return out
}

// splitStatements strips line comments and splits on semicolons. The migration
// DDL never contains a semicolon inside a literal, so this is sufficient.
func splitStatements(sql string) []string {
	var b strings.Builder
	for line := range strings.SplitSeq(sql, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	var out []string
	for stmt := range strings.SplitSeq(b.String(), ";") {
		if stmt = strings.TrimSpace(stmt); stmt != "" {
			out = append(out, stmt)
		}
	}
	return out
}

// splitTopLevel splits a CREATE TABLE body on commas that are not inside
// parentheses, so a composite PRIMARY KEY (a, b) stays one item.
func splitTopLevel(body string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range body {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, body[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, body[start:])
	return out
}

// parenColumns returns the lower-cased column names inside the first
// parenthesised list in def, e.g. "PRIMARY KEY (user_id, mailbox)".
func parenColumns(def string) []string {
	open := strings.Index(def, "(")
	closeIdx := strings.LastIndex(def, ")")
	if open < 0 || closeIdx <= open {
		return nil
	}
	var out []string
	for _, part := range strings.Split(def[open+1:closeIdx], ",") {
		if name := firstIdentifier(part); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// firstIdentifier returns the first whitespace-delimited token of def, lower
// cased and unquoted. It is the column name at the head of a column definition.
func firstIdentifier(def string) string {
	fields := strings.Fields(strings.TrimSpace(def))
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(strings.Trim(fields[0], `"'`+"`"+`[]`))
}

// normalizeColumns collapses a comma-separated column list to "a, b DESC",
// dropping a NULLS LAST suffix. Postgres defaults a DESC index key to NULLS
// FIRST, so the list index has to spell NULLS LAST to match the query; SQLite
// sorts NULLs last under DESC already and rejects the clause in an index. The
// two therefore declare one key order in two spellings, and "internaldate desc
// nulls last" and "internaldate desc" are the same line here. NULLS FIRST is
// kept: that one is a real disagreement.
func normalizeColumns(cols string) string {
	var parts []string
	for _, part := range strings.Split(cols, ",") {
		part = strings.Join(strings.Fields(part), " ")
		if part == "" {
			continue
		}
		part = strings.TrimSuffix(strings.ToLower(part), " nulls last")
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

// sortedKeys returns the keys of set, sorted and joined.
func sortedKeys(set map[string]bool) string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// diffLines reports the lines unique to each side, for a readable failure.
func diffLines(a, b []string) string {
	var out strings.Builder
	for _, line := range a {
		if !slices.Contains(b, line) {
			fmt.Fprintf(&out, "  postgres only: %s\n", line)
		}
	}
	for _, line := range b {
		if !slices.Contains(a, line) {
			fmt.Fprintf(&out, "  sqlite only:   %s\n", line)
		}
	}
	return out.String()
}

// checkUserForeignKeys returns how many parsed foreign keys reference users and
// which of those do not delete the child row with it. The migration sets say
// nothing about a missing cascade on both sides, so this absolute assertion is
// what catches it; the equality test only catches a difference between them.
func checkUserForeignKeys(lines []string) (total int, missingCascade []string) {
	for _, line := range lines {
		name, def, ok := strings.Cut(line, ": ")
		if !ok || !strings.HasPrefix(name, "fk ") {
			continue
		}
		if _, ok := strings.CutPrefix(def, "users("); !ok {
			continue
		}
		total++
		if !strings.HasSuffix(def, " on delete cascade") {
			missingCascade = append(missingCascade, name)
		}
	}
	return total, missingCascade
}

// sqliteOnlyMigrations names the migrations SQLite carries and Postgres does
// not. The FTS5 search index (0008) is a SQLite-only capability — Postgres keeps
// its cache scan — so it has no Postgres counterpart. Every other migration must
// land in both sets, and this allowlist is the only escape: a new shared
// migration still fails TestMigrationSetsInLockstep until it exists in both,
// and an entry that no longer matches a real file fails too.
var sqliteOnlyMigrations = []string{"0008_envelope_fts.sql"}

// sqliteMigrationRenames pairs a Postgres migration with the SQLite file that
// carries the same DDL under a different number. Once SQLite needed a migration
// Postgres does not have (the 0008 FTS index), the shared migrations that follow
// keep each set contiguous rather than making one dialect skip a version, so
// their filenames no longer match. This map is the only record of that: a
// renamed pair still has to describe the same schema (TestMigrationSetsMatchSchema)
// and both files still have to exist, so it cannot hide a one-sided migration.
var sqliteMigrationRenames = map[string]string{
	"0008_user_density.sql":           "0009_user_density.sql",
	"0009_snippet.sql":                "0010_snippet.sql",
	"0010_envelope_decode_state.sql":  "0011_envelope_decode_state.sql",
	"0011_user_dark_mail.sql":         "0012_user_dark_mail.sql",
	"0012_date_index.sql":             "0013_date_index.sql",
	"0013_render_cache_lifecycle.sql": "0014_render_cache_lifecycle.sql",
	"0014_push_subscriptions.sql":     "0015_push_subscriptions.sql",
	"0015_user_theme.sql":             "0016_user_theme.sql",
}

// sqliteName returns the SQLite file that carries the Postgres migration name,
// following a recorded rename when there is one.
func sqliteName(name string) string {
	if renamed, ok := sqliteMigrationRenames[name]; ok {
		return renamed
	}
	return name
}

// postgresName returns the Postgres file that carries the SQLite migration name,
// following a recorded rename when there is one.
func postgresName(name string) string {
	for original, renamed := range sqliteMigrationRenames {
		if renamed == name {
			return original
		}
	}
	return name
}

func TestMigrationSetsInLockstep(t *testing.T) {
	postgres := migrationNames(t, migrations.Postgres())
	sqlite := migrationNames(t, migrations.SQLite())
	if len(postgres) == 0 {
		t.Fatal("no migrations embedded")
	}
	// Every Postgres migration must exist in SQLite under its own name or under
	// a recorded rename, so the shared schema cannot drift and a Postgres-only
	// migration is caught here.
	for _, name := range postgres {
		if !slices.Contains(sqlite, sqliteName(name)) {
			t.Errorf("Postgres migration %s is missing from the SQLite set (expected %s)", name, sqliteName(name))
		}
	}
	// A SQLite migration with no Postgres counterpart must be an allowlisted,
	// deliberate SQLite-only file; otherwise it has to pair with a Postgres file.
	for _, name := range sqlite {
		if slices.Contains(postgres, postgresName(name)) || slices.Contains(sqliteOnlyMigrations, name) {
			continue
		}
		t.Errorf("SQLite-only migration %s has no Postgres counterpart and is not in sqliteOnlyMigrations; a shared migration must exist in both sets", name)
	}
	// The allowlist and the rename map must not name a migration that is not
	// there, or they would silently stop guarding the sets.
	for _, name := range sqliteOnlyMigrations {
		if !slices.Contains(sqlite, name) {
			t.Errorf("allowlisted SQLite-only migration %s is not in the SQLite set", name)
		}
	}
	for original, renamed := range sqliteMigrationRenames {
		if !slices.Contains(postgres, original) {
			t.Errorf("renamed Postgres migration %s is not in the Postgres set", original)
		}
		if !slices.Contains(sqlite, renamed) {
			t.Errorf("renamed SQLite migration %s is not in the SQLite set", renamed)
		}
	}
}

// TestMigrationSetIsTheV1GoldenSet pins the migration set the v1.0 upgrade path
// was tested against. v1.0 adds no schema change, so an upgrade from v0.9 is a
// binary replacement and a downgrade needs no schema work — that is the promise
// docs/deployment.md makes to operators.
//
// This test is the tripwire for it. Adding a migration breaks that promise: the
// schema becomes something an older binary may not read, so the upgrade and
// downgrade story has to be rewritten before this list is extended deliberately.
// v1.5 (ticket 02) is the first release to do so — 0008_user_density.sql adds the
// list_density column, and docs/deployment.md's "v1.5 adds a migration" section
// records the consequence — so the set below is the v1.0 promise plus each
// later, deliberately recorded migration. v1.9 (ticket 03) adds
// 0009_snippet.sql for the list row's preview line, v1.11 (ticket 11) adds
// 0010_envelope_decode_state.sql for per-message sync failure bookkeeping, and
// v1.12 (aerion ticket 18) adds 0011_user_dark_mail.sql for the reader's
// dark-mail setting, and v1.11 (tickets 09 and 18) adds 0012_date_index.sql:
// the ordered list index plus the seven column drops. v2.0 adds
// 0013_render_cache_lifecycle.sql (the render cache's lifecycle columns),
// 0014_push_subscriptions.sql (Web Push reminder subscriptions, ticket 6), and
// 0015_user_theme.sql (the interface theme preference, ADR-0032).
func TestMigrationSetIsTheV1GoldenSet(t *testing.T) {
	want := []string{
		"0001_init.sql",
		"0002_sessions_last_seen.sql",
		"0003_user_settings.sql",
		"0004_message_render.sql",
		"0005_sync_state.sql",
		"0006_identities.sql",
		"0007_calendar_prefs.sql",
		"0008_user_density.sql",
		"0009_snippet.sql",
		"0010_envelope_decode_state.sql",
		"0011_user_dark_mail.sql",
		"0012_date_index.sql",
		"0013_render_cache_lifecycle.sql",
		"0014_push_subscriptions.sql",
		"0015_user_theme.sql",
	}

	got := migrationNames(t, migrations.Postgres())
	if !slices.Equal(got, want) {
		t.Errorf("the Postgres migration set changed:\n got %v\nwant %v\n\n"+
			"A new migration ends v1.0's plain binary-swap upgrade: update the upgrade and "+
			"downgrade story in docs/deployment.md, then extend this list on purpose.", got, want)
	}

	// SQLite is the same set plus the one deliberate, SQLite-only FTS index,
	// with each shared migration under the filename its set carries (a rename
	// where the numbering diverged); the two sets are compared in filename
	// order, which is why the result is sorted.
	sqliteWant := make([]string, 0, len(want)+len(sqliteOnlyMigrations))
	for _, name := range want {
		sqliteWant = append(sqliteWant, sqliteName(name))
	}
	sqliteWant = slices.Concat(sqliteWant, sqliteOnlyMigrations)
	slices.Sort(sqliteWant)
	if got := migrationNames(t, migrations.SQLite()); !slices.Equal(got, sqliteWant) {
		t.Errorf("the SQLite migration set changed:\n got %v\nwant %v", got, sqliteWant)
	}
}

func TestMigrationSetsMatchSchema(t *testing.T) {
	postgres := readSchema(t, migrations.Postgres())
	sqlite := readSchema(t, migrations.SQLite())
	if !slices.Equal(postgres, sqlite) {
		t.Errorf("Postgres and SQLite migration sets describe different schemas:\n%s", diffLines(postgres, sqlite))
	}
}

// TestEveryUserForeignKeyCascades pins nullability's counterpart: every table
// that points at users must delete its rows with the user. A cascade dropped on
// both dialects at once would still satisfy TestMigrationSetsMatchSchema, so
// this checks the absolute contract, not only the drift.
func TestEveryUserForeignKeyCascades(t *testing.T) {
	// The schema has seven tables with a user_id foreign key. Assert the floor
	// so a parser regression cannot make the check vacuously pass.
	const wantUserForeignKeys = 8
	for name, fsys := range map[string]fs.FS{
		"postgres": migrations.Postgres(),
		"sqlite":   migrations.SQLite(),
	} {
		total, missing := checkUserForeignKeys(readSchema(t, fsys))
		if total != wantUserForeignKeys {
			t.Errorf("%s: parsed %d foreign keys to users, want %d", name, total, wantUserForeignKeys)
		}
		for _, fk := range missing {
			t.Errorf("%s: %s references users but does not ON DELETE CASCADE", name, fk)
		}
	}
}

// TestFTSMigrationIsIgnoredBySchemaParser guards the blind spot in the equality
// test: the SQLite-only FTS migration must not add a table, column, or index to
// the parsed schema, or the two sets would describe different app schemas and
// TestMigrationSetsMatchSchema would fail for the wrong reason.
func TestFTSMigrationIsIgnoredBySchemaParser(t *testing.T) {
	for _, line := range readSchema(t, migrations.SQLite()) {
		if strings.Contains(line, "envelope_fts") {
			t.Errorf("the FTS migration leaked into the parsed schema: %s", line)
		}
	}
}

// TestSchemaParserReadsKnownSchema guards the equality test itself: if the
// parser silently stopped reading a set, the comparison would pass trivially.
func TestSchemaParserReadsKnownSchema(t *testing.T) {
	for name, fsys := range map[string]fs.FS{
		"postgres": migrations.Postgres(),
		"sqlite":   migrations.SQLite(),
	} {
		lines := readSchema(t, fsys)
		for _, want := range []string{
			"table users: created_at, id, username",
			"table sessions: created_at, csrf_token, encrypted_password, expires_at, id, ip, key_id, last_seen, user_agent, user_id",
			"table user_settings: body_preference, dark_mail, list_density, page_size, remote_policy, theme, timezone, updated_at, user_id",
			"pk envelope_cache: mailbox, uid, uidvalidity, user_id",
			"index envelope_cache_date_idx: envelope_cache(user_id, mailbox, uidvalidity, internaldate desc, uid desc)",
			"nullable sessions: ip",
			"nullable envelope_cache: internaldate, snippet",
			"fk sessions.user_id: users(id) on delete cascade",
			"fk calendar_prefs.user_id: users(id) on delete cascade",
		} {
			if !slices.Contains(lines, want) {
				t.Errorf("%s schema is missing %q; parsed:\n%s", name, want, strings.Join(lines, "\n"))
			}
		}
	}
}

// TestEnvelopeDateIndexMatchesTheListOrder pins the RAW spelling of the ordered
// date index in both migration sets — not the parsed, normalized form.
//
// TestSchemaParserReadsKnownSchema above asserts the index as
// "internaldate desc, uid desc" for both dialects, because normalizeColumns
// deliberately drops a NULLS LAST suffix: that is what lets "internaldate DESC
// NULLS LAST" (Postgres) and "internaldate DESC" (SQLite, which sorts NULLs
// last under DESC and rejects the clause in an index) compare as one key order.
// That tolerance is precisely why the equality test cannot guard this. Postgres
// indexes a DESC key as NULLS FIRST, so deleting NULLS LAST from the Postgres
// CREATE INDEX leaves an index that does not match
// "ORDER BY internaldate DESC NULLS LAST, uid DESC" — the defect ticket 09
// fixes — while every schema, drift and lockstep test above stays green.
//
// This test exists to be that check, so it compares the statement's own text:
// do not rewrite it against normalizeColumns or drop it as redundant.
func TestEnvelopeDateIndexMatchesTheListOrder(t *testing.T) {
	for _, tc := range []struct {
		dialect string
		fsys    fs.FS
		file    string
		want    string
	}{
		{
			dialect: "postgres",
			fsys:    migrations.Postgres(),
			file:    "0012_date_index.sql",
			// Postgres defaults a DESC index key to NULLS FIRST, so the index has
			// to spell NULLS LAST to be the query's order.
			want: "CREATE INDEX envelope_cache_date_idx ON envelope_cache (user_id, mailbox, uidvalidity, internaldate DESC NULLS LAST, uid DESC)",
		},
		{
			dialect: "sqlite",
			fsys:    migrations.SQLite(),
			file:    "0013_date_index.sql",
			// SQLite sorts NULLs last under DESC already and rejects NULLS LAST
			// in an index definition, so its key is the bare DESC with the uid
			// tiebreak that makes the order total.
			want: "CREATE INDEX envelope_cache_date_idx ON envelope_cache (user_id, mailbox, uidvalidity, internaldate DESC, uid DESC)",
		},
	} {
		t.Run(tc.dialect, func(t *testing.T) {
			body, err := fs.ReadFile(tc.fsys, tc.file)
			if err != nil {
				t.Fatalf("read %s: %v", tc.file, err)
			}
			if got := createIndexStatement(t, string(body), "envelope_cache_date_idx"); got != tc.want {
				t.Errorf("%s %s index mismatch\n--- got ---\n%s\n--- want ---\n%s", tc.dialect, tc.file, got, tc.want)
			}
		})
	}
}

// createIndexStatement returns the CREATE INDEX statement for name in body with
// its line breaks and runs of spaces collapsed to one space, so the comparison
// is the statement's text and not its indentation. The file's comments are
// outside the statement and never compared.
func createIndexStatement(t *testing.T, body, name string) string {
	t.Helper()
	start := strings.Index(body, "CREATE INDEX "+name)
	if start < 0 {
		t.Fatalf("no CREATE INDEX %s in the migration", name)
	}
	end := strings.Index(body[start:], ";")
	if end < 0 {
		t.Fatalf("CREATE INDEX %s is not terminated by a semicolon", name)
	}
	return strings.Join(strings.Fields(body[start:start+end]), " ")
}

// TestSchemaDriftChecksCatchDrift guards the drift checks themselves: a dropped
// NOT NULL or a dropped cascade must change the parsed schema, or the
// nullability/cascade assertions would be tautological.
func TestSchemaDriftChecksCatchDrift(t *testing.T) {
	withNotNull := fstest.MapFS{"0001_init.sql": {Data: []byte(`
CREATE TABLE users (id INTEGER PRIMARY KEY);
CREATE TABLE notes (body TEXT NOT NULL);`)}}
	withoutNotNull := fstest.MapFS{"0001_init.sql": {Data: []byte(`
CREATE TABLE users (id INTEGER PRIMARY KEY);
CREATE TABLE notes (body TEXT);`)}}
	if slices.Equal(readSchema(t, withNotNull), readSchema(t, withoutNotNull)) {
		t.Error("dropping NOT NULL did not change the parsed schema; nullability is not compared")
	}

	// A DROP COLUMN and a DROP INDEX must be visible too: the v1.11 pair drops
	// seven columns and replaces an index, and a parser that ignored the drops
	// would describe a schema the database no longer has.
	withDrops := fstest.MapFS{
		"0001_init.sql": {Data: []byte(`
CREATE TABLE notes (body TEXT, draft TEXT);
CREATE INDEX notes_body_idx ON notes (body);`)},
		"0002_drops.sql": {Data: []byte(`
ALTER TABLE notes DROP COLUMN draft;
DROP INDEX notes_body_idx;`)},
	}
	if got, want := readSchema(t, withDrops), []string{"nullable notes: body", "table notes: body"}; !slices.Equal(got, want) {
		t.Errorf("parsed schema after DROP COLUMN and DROP INDEX = %v, want %v", got, want)
	}

	// The two dialects spell the list index's NULLS placement differently and
	// the parser treats those as one key order; a NULLS FIRST is still a
	// difference it catches.
	nullsLast := fstest.MapFS{"0001_init.sql": {Data: []byte(`
CREATE TABLE notes (body TEXT);
CREATE INDEX notes_body_idx ON notes (body DESC NULLS LAST);`)}}
	implicit := fstest.MapFS{"0001_init.sql": {Data: []byte(`
CREATE TABLE notes (body TEXT);
CREATE INDEX notes_body_idx ON notes (body DESC);`)}}
	if !slices.Equal(readSchema(t, nullsLast), readSchema(t, implicit)) {
		t.Error("NULLS LAST on an index key was not normalized to the implicit order")
	}
	nullsFirst := fstest.MapFS{"0001_init.sql": {Data: []byte(`
CREATE TABLE notes (body TEXT);
CREATE INDEX notes_body_idx ON notes (body DESC NULLS FIRST);`)}}
	if slices.Equal(readSchema(t, nullsLast), readSchema(t, nullsFirst)) {
		t.Error("NULLS FIRST on an index key normalized away; it is a different key order")
	}

	cascading := fstest.MapFS{"0001_init.sql": {Data: []byte(`
CREATE TABLE users (id INTEGER PRIMARY KEY);
CREATE TABLE sessions (id TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE);`)}}
	dropped := fstest.MapFS{"0001_init.sql": {Data: []byte(`
CREATE TABLE users (id INTEGER PRIMARY KEY);
CREATE TABLE sessions (id TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users (id));`)}}
	if slices.Equal(readSchema(t, cascading), readSchema(t, dropped)) {
		t.Error("dropping ON DELETE CASCADE did not change the parsed schema; cascades are not compared")
	}
	if total, missing := checkUserForeignKeys(readSchema(t, cascading)); total != 1 || len(missing) != 0 {
		t.Errorf("cascading schema: checkUserForeignKeys = (%d, %v), want (1, none)", total, missing)
	}
	if total, missing := checkUserForeignKeys(readSchema(t, dropped)); total != 1 || len(missing) != 1 {
		t.Errorf("schema with a dropped cascade: checkUserForeignKeys = (%d, %v), want (1, one offender)", total, missing)
	}
}
