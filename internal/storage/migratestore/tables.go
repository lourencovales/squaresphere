package migratestore

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// columnKind is the source representation of a column, which also selects the
// conversion applied on the way to Postgres.
type columnKind int

const (
	// kindInt is an INTEGER copied as-is to a bigint/integer column.
	kindInt columnKind = iota
	// kindText is a TEXT copied as-is.
	kindText
	// kindBytes is a BLOB copied to bytea.
	kindBytes
	// kindUnixTime is an INTEGER unix second copied to timestamptz.
	kindUnixTime
	// kindNullableUnixTime is a nullable unix second (NULL stays NULL).
	kindNullableUnixTime
	// kindNullableText is a nullable TEXT (NULL stays NULL).
	kindNullableText
	// kindBool is an INTEGER 0/1 copied to boolean.
	kindBool
	// kindJSON is a TEXT JSON document copied to jsonb.
	kindJSON
	// kindInet is a TEXT address copied to inet (NULL stays NULL).
	kindInet
)

// visibility says whether a table is copied by default.
type visibility int

const (
	// durable tables are always copied.
	durable visibility = iota
	// transient tables are skipped unless Config.IncludeRateLimit is set.
	transient
	// cache tables are skipped unless Config.IncludeRenderCache is set.
	persistedCache
)

// column is one copied column.
type column struct {
	name string
	kind columnKind
}

// table describes one table's copy.
type table struct {
	name     string
	columns  []column
	class    visibility
	conflict []string
	// identityColumn is the name of a GENERATED ALWAYS AS IDENTITY primary
	// key, which needs OVERRIDING SYSTEM VALUE on insert and a setval after.
	identityColumn string
}

// allTables lists every copied table in foreign-key dependency order: users
// first, then the rows that reference it.
var allTables = []table{
	{
		name: "users",
		columns: []column{
			{"id", kindInt},
			{"username", kindText},
			{"created_at", kindUnixTime},
		},
		conflict:       []string{"id"},
		identityColumn: "id",
	},
	{
		name: "sessions",
		columns: []column{
			{"id", kindText},
			{"user_id", kindInt},
			{"encrypted_password", kindBytes},
			{"key_id", kindText},
			{"csrf_token", kindText},
			{"ip", kindInet},
			{"user_agent", kindText},
			{"created_at", kindUnixTime},
			{"last_seen", kindUnixTime},
			{"expires_at", kindUnixTime},
		},
		conflict: []string{"id"},
	},
	{
		name: "mailbox_index",
		columns: []column{
			{"user_id", kindInt},
			{"mailbox", kindText},
			{"uidvalidity", kindInt},
			{"uidnext", kindInt},
			{"highestmodseq", kindInt},
			{"exists_count", kindInt},
			{"uid_list", kindJSON},
			{"sort_field", kindText},
			{"valid", kindBool},
			{"syncing", kindBool},
		},
		conflict: []string{"user_id", "mailbox"},
	},
	{
		name: "envelope_cache",
		columns: []column{
			{"user_id", kindInt},
			{"mailbox", kindText},
			{"uidvalidity", kindInt},
			{"uid", kindInt},
			{"flags", kindInt},
			{"envelope", kindJSON},
			{"modseq", kindInt},
			{"size", kindInt},
			{"internaldate", kindNullableUnixTime},
			{"snippet", kindNullableText},
			{"decode_state", kindInt},
			{"decode_error", kindText},
			{"decode_attempts", kindInt},
			{"decode_last_attempt", kindNullableUnixTime},
		},
		conflict: []string{"user_id", "mailbox", "uidvalidity", "uid"},
	},
	{
		name: "user_settings",
		columns: []column{
			{"user_id", kindInt},
			{"page_size", kindInt},
			{"body_preference", kindText},
			{"remote_policy", kindText},
			{"timezone", kindText},
			{"list_density", kindText},
			{"dark_mail", kindBool},
			{"updated_at", kindUnixTime},
		},
		conflict: []string{"user_id"},
	},
	{
		name: "identities",
		columns: []column{
			{"id", kindInt},
			{"user_id", kindInt},
			{"display_name", kindText},
			{"address", kindText},
			{"reply_to", kindText},
			{"created_at", kindUnixTime},
			{"updated_at", kindUnixTime},
		},
		conflict:       []string{"id"},
		identityColumn: "id",
	},
	{
		name: "calendar_prefs",
		columns: []column{
			{"user_id", kindInt},
			{"calendar_path", kindText},
			{"color", kindText},
			{"visible", kindBool},
			{"updated_at", kindUnixTime},
		},
		conflict: []string{"user_id", "calendar_path"},
	},
	{
		name:  "rate_limit",
		class: transient,
		columns: []column{
			{"key", kindText},
			{"window_start", kindUnixTime},
			{"count", kindInt},
		},
		conflict: []string{"key", "window_start"},
	},
	{
		name:  "message_render",
		class: persistedCache,
		columns: []column{
			{"user_id", kindInt},
			{"mailbox", kindText},
			{"uidvalidity", kindInt},
			{"uid", kindInt},
			{"sanitize_version", kindInt},
			{"images_allowed", kindBool},
			{"body", kindText},
			{"blocked", kindBool},
			{"updated_at", kindUnixTime},
		},
		conflict: []string{"user_id", "mailbox", "uidvalidity", "uid", "sanitize_version", "images_allowed"},
	},
}

// selected reports whether cfg opts this table in.
func (t table) selected(cfg Config) bool {
	switch t.class {
	case transient:
		return cfg.IncludeRateLimit
	case persistedCache:
		return cfg.IncludeRenderCache
	default:
		return true
	}
}

// columnNames returns the copied column names in order.
func (t table) columnNames() []string {
	out := make([]string, len(t.columns))
	for i, c := range t.columns {
		out[i] = c.name
	}
	return out
}

// insertSQL builds the idempotent upsert for the table. An identity primary key
// needs OVERRIDING SYSTEM VALUE so an explicit id is accepted.
func (t table) insertSQL() string {
	names := t.columnNames()
	quoted := make([]string, len(names))
	placeholders := make([]string, len(names))
	for i, name := range names {
		quoted[i] = name
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}
	updates := make([]string, 0, len(names))
	for _, name := range names {
		if slices.Contains(t.conflict, name) {
			continue
		}
		updates = append(updates, name+" = EXCLUDED."+name)
	}
	override := ""
	if t.identityColumn != "" {
		override = " OVERRIDING SYSTEM VALUE"
	}
	return fmt.Sprintf(
		"INSERT INTO %s (%s)%s VALUES (%s) ON CONFLICT (%s) DO UPDATE SET %s",
		t.name, strings.Join(quoted, ", "), override, strings.Join(placeholders, ", "),
		strings.Join(t.conflict, ", "), strings.Join(updates, ", "),
	)
}

// convert maps one source value to the destination representation. A nil is
// only valid for the nullable kinds; anything else is a bug in the spec or
// a value the driver never produces.
func convert(kind columnKind, v any) (any, error) {
	if v == nil {
		switch kind {
		case kindNullableUnixTime, kindNullableText, kindInet:
			return nil, nil
		default:
			return nil, fmt.Errorf("unexpected NULL")
		}
	}
	switch kind {
	case kindInt:
		n, ok := v.(int64)
		if !ok {
			return nil, fmt.Errorf("expected int64, got %T", v)
		}
		return n, nil
	case kindText, kindNullableText:
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("expected string, got %T", v)
		}
		return s, nil
	case kindBytes:
		b, ok := v.([]byte)
		if !ok {
			return nil, fmt.Errorf("expected []byte, got %T", v)
		}
		return b, nil
	case kindUnixTime, kindNullableUnixTime:
		n, ok := v.(int64)
		if !ok {
			return nil, fmt.Errorf("expected int64 unix seconds, got %T", v)
		}
		return time.Unix(n, 0).UTC(), nil
	case kindBool:
		n, ok := v.(int64)
		if !ok {
			return nil, fmt.Errorf("expected int64 0/1, got %T", v)
		}
		return n != 0, nil
	case kindJSON:
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("expected JSON string, got %T", v)
		}
		return []byte(s), nil
	case kindInet:
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("expected string address, got %T", v)
		}
		// The app stores SQL NULL for the zero address, but an empty string is
		// treated the same way: Postgres inet cannot hold "".
		if s == "" {
			return nil, nil
		}
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("parse inet %q: %w", s, err)
		}
		return addr, nil
	default:
		return nil, fmt.Errorf("unknown column kind %d", kind)
	}
}
