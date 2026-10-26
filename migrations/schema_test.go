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

	"git.assilvestrar.club/lourenco/webmail/migrations"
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
	reDropTable   = regexp.MustCompile(`(?is)^DROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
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

// normalizeColumns collapses a comma-separated column list to "a, b DESC".
func normalizeColumns(cols string) string {
	var parts []string
	for _, part := range strings.Split(cols, ",") {
		if part = strings.Join(strings.Fields(part), " "); part != "" {
			parts = append(parts, strings.ToLower(part))
		}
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

func TestMigrationSetsInLockstep(t *testing.T) {
	postgres := migrationNames(t, migrations.Postgres())
	sqlite := migrationNames(t, migrations.SQLite())
	if len(postgres) == 0 {
		t.Fatal("no migrations embedded")
	}
	// Every Postgres migration must exist in SQLite, so the shared schema cannot
	// drift and a Postgres-only migration is caught here.
	for _, name := range postgres {
		if !slices.Contains(sqlite, name) {
			t.Errorf("Postgres migration %s is missing from the SQLite set", name)
		}
	}
	// A SQLite migration with no Postgres counterpart must be an allowlisted,
	// deliberate SQLite-only file.
	for _, name := range sqlite {
		if !slices.Contains(postgres, name) && !slices.Contains(sqliteOnlyMigrations, name) {
			t.Errorf("SQLite-only migration %s is not in sqliteOnlyMigrations; a shared migration must exist in both sets", name)
		}
	}
	// The allowlist must not name a migration that is not there, or it would
	// silently stop guarding the set.
	for _, name := range sqliteOnlyMigrations {
		if !slices.Contains(sqlite, name) {
			t.Errorf("allowlisted SQLite-only migration %s is not in the SQLite set", name)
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
func TestMigrationSetIsTheV1GoldenSet(t *testing.T) {
	want := []string{
		"0001_init.sql",
		"0002_sessions_last_seen.sql",
		"0003_user_settings.sql",
		"0004_message_render.sql",
		"0005_sync_state.sql",
		"0006_identities.sql",
		"0007_calendar_prefs.sql",
	}

	got := migrationNames(t, migrations.Postgres())
	if !slices.Equal(got, want) {
		t.Errorf("the Postgres migration set changed:\n got %v\nwant %v\n\n"+
			"A new migration ends v1.0's plain binary-swap upgrade: update the upgrade and "+
			"downgrade story in docs/deployment.md, then extend this list on purpose.", got, want)
	}

	// SQLite is the same set plus the one deliberate, SQLite-only FTS index.
	sqliteWant := append(slices.Clone(want), sqliteOnlyMigrations...)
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
	const wantUserForeignKeys = 7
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
			"pk envelope_cache: mailbox, uid, uidvalidity, user_id",
			"index envelope_cache_date_idx: envelope_cache(user_id, mailbox, uidvalidity, internaldate desc)",
			"nullable sessions: ip",
			"nullable envelope_cache: internaldate",
			"fk sessions.user_id: users(id) on delete cascade",
			"fk calendar_prefs.user_id: users(id) on delete cascade",
		} {
			if !slices.Contains(lines, want) {
				t.Errorf("%s schema is missing %q; parsed:\n%s", name, want, strings.Join(lines, "\n"))
			}
		}
	}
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
