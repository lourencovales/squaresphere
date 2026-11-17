package migratestore

import (
	"net/netip"
	"strings"
	"testing"
	"time"
)

// TestConvertMapsSourceRepresentationsToPostgres pins the type mapping the
// migration relies on: unix INTEGER to timestamptz, 0/1 to boolean, TEXT JSON
// to jsonb bytes, BLOB to bytea, and NULL only where the destination column is
// nullable.
func TestConvertMapsSourceRepresentationsToPostgres(t *testing.T) {
	unixTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	tests := []struct {
		name string
		kind columnKind
		in   any
		want any
	}{
		{"int", kindInt, int64(42), int64(42)},
		{"text", kindText, "inbox", "inbox"},
		{"blob", kindBytes, []byte("secret"), []byte("secret")},
		{"unix time", kindUnixTime, unixTime.Unix(), unixTime},
		{"nullable unix time", kindNullableUnixTime, unixTime.Unix(), unixTime},
		{"nullable unix time null", kindNullableUnixTime, nil, nil},
		{"nullable text", kindNullableText, "a preview line", "a preview line"},
		{"nullable text null", kindNullableText, nil, nil},
		{"bool true", kindBool, int64(1), true},
		{"bool false", kindBool, int64(0), false},
		{"json", kindJSON, `{"subject":"hi"}`, []byte(`{"subject":"hi"}`)},
		{"inet", kindInet, "203.0.113.7", netip.MustParseAddr("203.0.113.7")},
		{"inet null", kindInet, nil, nil},
		{"inet empty is null", kindInet, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := convert(tt.kind, tt.in)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			switch want := tt.want.(type) {
			case []byte:
				gotBytes, ok := got.([]byte)
				if !ok || string(gotBytes) != string(want) {
					t.Errorf("convert = %v, want %q", got, want)
				}
			case time.Time:
				gotTime, ok := got.(time.Time)
				if !ok || !gotTime.Equal(want) {
					t.Errorf("convert = %v, want %v", got, want)
				}
			case int64:
				gotInt, ok := got.(int64)
				if !ok || gotInt != want {
					t.Errorf("convert = %v, want %v", got, want)
				}
			default:
				if got != tt.want {
					t.Errorf("convert = %#v, want %#v", got, tt.want)
				}
			}
		})
	}

	if _, err := convert(kindInt, nil); err == nil {
		t.Error("convert(kindInt, nil) = nil error, want a NULL rejection")
	}
	if _, err := convert(kindText, int64(1)); err == nil {
		t.Error("convert(kindText, int64) = nil error, want a type rejection")
	}
}

// TestInsertSQLOverridesIdentity pins the load-bearing Postgres detail: an
// explicit id on a GENERATED ALWAYS AS IDENTITY column is only accepted with
// OVERRIDING SYSTEM VALUE, and the upsert must not rewrite the primary key.
func TestInsertSQLOverridesIdentity(t *testing.T) {
	users := mustTable(t, "users")
	sql := users.insertSQL()
	if !strings.Contains(sql, "OVERRIDING SYSTEM VALUE") {
		t.Errorf("users insert SQL = %q, want OVERRIDING SYSTEM VALUE", sql)
	}
	if !strings.Contains(sql, "ON CONFLICT (id) DO UPDATE SET username = EXCLUDED.username") {
		t.Errorf("users insert SQL = %q, want an id-conflict upsert of the other columns", sql)
	}
	if strings.Contains(sql, "id = EXCLUDED.id") {
		t.Errorf("users insert SQL = %q, want the primary key left out of the update list", sql)
	}

	composite := mustTable(t, "envelope_cache")
	if got := composite.insertSQL(); !strings.Contains(got, "ON CONFLICT (user_id, mailbox, uidvalidity, uid) DO UPDATE SET") {
		t.Errorf("envelope_cache insert SQL = %q, want the composite primary key as the conflict target", got)
	}
	if got := composite.insertSQL(); strings.Contains(got, "OVERRIDING SYSTEM VALUE") {
		t.Errorf("envelope_cache insert SQL = %q, want no identity override", got)
	}
}

// TestTableSelectionSkipsCachesByDefault proves the cache and transient tables
// are opt-in while every durable table is copied by default.
func TestTableSelectionSkipsCachesByDefault(t *testing.T) {
	var cfg Config
	for _, name := range []string{"rate_limit", "message_render"} {
		if mustTable(t, name).selected(cfg) {
			t.Errorf("%s selected by default, want skipped unless opted in", name)
		}
	}
	for _, name := range []string{"users", "sessions", "mailbox_index", "envelope_cache", "user_settings", "identities", "calendar_prefs"} {
		if !mustTable(t, name).selected(cfg) {
			t.Errorf("%s not selected by default, want it copied", name)
		}
	}

	cfg = Config{IncludeRateLimit: true, IncludeRenderCache: true}
	for _, name := range []string{"rate_limit", "message_render"} {
		if !mustTable(t, name).selected(cfg) {
			t.Errorf("%s not selected with its opt-in flag set", name)
		}
	}
}

// TestAllTablesCoversEveryDurableTable guards against a migration added to the
// schema without a matching copy spec.
func TestAllTablesCoversEveryDurableTable(t *testing.T) {
	want := []string{
		"users", "sessions", "mailbox_index", "envelope_cache", "rate_limit",
		"user_settings", "message_render", "identities", "calendar_prefs",
	}
	if len(allTables) != len(want) {
		t.Fatalf("allTables has %d tables, want %d", len(allTables), len(want))
	}
	for _, name := range want {
		if !hasTable(name) {
			t.Errorf("allTables is missing %q", name)
		}
	}
}

func mustTable(t *testing.T, name string) table {
	t.Helper()
	for _, tbl := range allTables {
		if tbl.name == name {
			return tbl
		}
	}
	t.Fatalf("table %q not found", name)
	return table{}
}

func hasTable(name string) bool {
	for _, tbl := range allTables {
		if tbl.name == name {
			return true
		}
	}
	return false
}
