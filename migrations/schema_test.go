package migrations_test

import (
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/migrations"
)

// This file keeps the two migration sets honest. It parses the DDL of both
// dialects into a normalized description — table names, column names, primary
// keys, and explicit indexes — rather than string-comparing raw SQL, and fails
// if the sets describe different schemas. It needs no database, so it guards
// every `go test ./...` run, Postgres or not.

var (
	reCreateTable = regexp.MustCompile(`(?is)^CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*\((.*)\)$`)
	reAlterAdd    = regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+([A-Za-z_][A-Za-z0-9_]*)\s+ADD\s+COLUMN\s+(.*)$`)
	reDropTable   = regexp.MustCompile(`(?is)^DROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	reRenameTable = regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+([A-Za-z_][A-Za-z0-9_]*)\s+RENAME\s+TO\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reCreateIndex = regexp.MustCompile(`(?is)^CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?([A-Za-z_][A-Za-z0-9_]*)\s+ON\s+([A-Za-z_][A-Za-z0-9_]*)\s*\((.*)\)$`)
)

// schema is a normalized description of one dialect's migrations.
type schema struct {
	tables  map[string]map[string]bool // table -> column names
	pk      map[string]map[string]bool // table -> primary-key column names
	indexes map[string]string          // index name -> "table(col1, col2 ...)"
}

func newSchema() *schema {
	return &schema{
		tables:  map[string]map[string]bool{},
		pk:      map[string]map[string]bool{},
		indexes: map[string]string{},
	}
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
			case strings.HasPrefix(upper, "UNIQUE"),
				strings.HasPrefix(upper, "FOREIGN KEY"),
				strings.HasPrefix(upper, "CHECK"),
				strings.HasPrefix(upper, "CONSTRAINT"):
				// A table-level constraint; it does not add a column.
			default:
				col := firstIdentifier(def)
				if col == "" {
					continue
				}
				cols[col] = true
				if strings.Contains(upper, "PRIMARY KEY") {
					pk[col] = true
				}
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
	case reDropTable.MatchString(stmt):
		name := strings.ToLower(reDropTable.FindStringSubmatch(stmt)[1])
		delete(s.tables, name)
		delete(s.pk, name)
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

func TestMigrationSetsInLockstep(t *testing.T) {
	postgres := migrationNames(t, migrations.Postgres())
	sqlite := migrationNames(t, migrations.SQLite())
	if !slices.Equal(postgres, sqlite) {
		t.Fatalf("migration sets are not in lockstep:\n postgres: %v\n sqlite:   %v", postgres, sqlite)
	}
	if len(postgres) == 0 {
		t.Fatal("no migrations embedded")
	}
}

func TestMigrationSetsMatchSchema(t *testing.T) {
	postgres := readSchema(t, migrations.Postgres())
	sqlite := readSchema(t, migrations.SQLite())
	if !slices.Equal(postgres, sqlite) {
		t.Errorf("Postgres and SQLite migration sets describe different schemas:\n%s", diffLines(postgres, sqlite))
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
		} {
			if !slices.Contains(lines, want) {
				t.Errorf("%s schema is missing %q; parsed:\n%s", name, want, strings.Join(lines, "\n"))
			}
		}
	}
}
