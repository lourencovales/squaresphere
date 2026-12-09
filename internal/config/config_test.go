package config_test

import (
	"bytes"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
)

// devKey is a valid base64-encoded 32-byte AES-256 key used across tests.
const devKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func setRequiredKey(t *testing.T) {
	t.Helper()
	t.Setenv("SQUARESPHERE_SESSION_ENCRYPTION_KEY", devKey)
}

// clearWebmailEnv removes every SQUARESPHERE_* and legacy WEBMAIL_* variable
// from the process environment for the duration of the test, then restores it.
// Without this, a developer's sourced dev.env leaks into Load and makes these
// tests order- and machine-dependent — and because the legacy WEBMAIL_ prefix
// is still honoured through the fallback (ADR-0034), clearing only the new
// name would leak right past it.
func clearWebmailEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(name, "SQUARESPHERE_") && !strings.HasPrefix(name, "WEBMAIL_") {
			continue
		}
		old, had := os.LookupEnv(name)
		if err := os.Unsetenv(name); err != nil {
			t.Fatalf("unset %s: %v", name, err)
		}
		t.Cleanup(func() {
			if had {
				os.Setenv(name, old) //nolint:errcheck // restoring ambient state; best effort
			} else {
				os.Unsetenv(name) //nolint:errcheck // restoring ambient state; best effort
			}
		})
	}
}

func TestLoadDefaults(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Server.ListenAddr != ":8080" {
		t.Errorf("server.listen_addr = %q, want :8080", cfg.Server.ListenAddr)
	}
	if cfg.IMAP.Port != 993 || cfg.IMAP.TLSMode != "implicit" || cfg.IMAP.PoolSize != 3 {
		t.Errorf("imap defaults = %+v", cfg.IMAP)
	}
	if cfg.SMTP.Port != 587 || cfg.SMTP.TLSMode != "starttls" {
		t.Errorf("smtp defaults = %+v", cfg.SMTP)
	}
	if cfg.Storage.Driver != "postgres" {
		t.Errorf("storage.driver = %q, want the postgres default", cfg.Storage.Driver)
	}
	if !cfg.Storage.AutoMigrate {
		t.Errorf("storage.auto_migrate = false, want the true default (ADR-0033: the default path must be the one that just works)")
	}
	if cfg.Session.CookieName != "squaresphere_session" || cfg.Session.TTL.Std() != 24*time.Hour {
		t.Errorf("session defaults = %+v", cfg.Session)
	}
	if cfg.Limits.PageSize != 50 {
		t.Errorf("limits.page_size = %d, want 50", cfg.Limits.PageSize)
	}
	if cfg.Limits.MaxRecipients != 100 {
		t.Errorf("limits.max_recipients = %d, want 100", cfg.Limits.MaxRecipients)
	}
	if cfg.CardDAV.URL != "https://dav.example.com/radicale/" {
		t.Errorf("carddav.url = %q, want the Radicale default", cfg.CardDAV.URL)
	}
	if cfg.CardDAV.AddressBookName != "contacts" {
		t.Errorf("carddav.address_book_name = %q, want the contacts default", cfg.CardDAV.AddressBookName)
	}
	if cfg.CalDAV.URL != "https://dav.example.com/radicale/" {
		t.Errorf("caldav.url = %q, want the Radicale default", cfg.CalDAV.URL)
	}
	if cfg.CalDAV.CalendarName != "calendar" {
		t.Errorf("caldav.calendar_name = %q, want the calendar default", cfg.CalDAV.CalendarName)
	}
}

func TestLoadFileValues(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)

	path := writeConfig(t, `
[server]
listen_addr = "127.0.0.1:9000"
base_url = "https://mail.example.test"
[server.tls]
enabled = true
cert_file = "/etc/squaresphere/cert.pem"
key_file = "/etc/squaresphere/key.pem"

[imap]
host = "imap.example.test"
port = 143
tls_mode = "starttls"
pool_size = 5

[smtp]
host = "smtp.example.test"
port = 25
tls_mode = "none"
timeout = "45s"
dial_timeout = "15s"

[postgres]
dsn = "postgres://u:p@db:5432/w?sslmode=require"
max_conns = 20
min_conns = 4

[session]
cookie_name = "wm"
ttl = "2h"
key_id = "2026-01"
encryption_key = "QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVphYmNkZWY="

[limits]
max_message_size = 10485760
max_attachments = 10
max_recipients = 25
page_size = 25

[carddav]
url = "https://dav.example.test/radicale/"
address_book_name = "work"

[caldav]
url = "https://cal.example.test/radicale/"
calendar_name = "agenda"
`)

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Server.ListenAddr != "127.0.0.1:9000" {
		t.Errorf("server.listen_addr = %q", cfg.Server.ListenAddr)
	}
	if !cfg.Server.TLS.Enabled || cfg.Server.TLS.CertFile != "/etc/squaresphere/cert.pem" {
		t.Errorf("server.tls = %+v", cfg.Server.TLS)
	}
	if cfg.IMAP.Host != "imap.example.test" || cfg.IMAP.Port != 143 || cfg.IMAP.TLSMode != "starttls" || cfg.IMAP.PoolSize != 5 {
		t.Errorf("imap = %+v", cfg.IMAP)
	}
	if cfg.SMTP.Port != 25 || cfg.SMTP.TLSMode != "none" || cfg.SMTP.Timeout.Std() != 45*time.Second || cfg.SMTP.DialTimeout.Std() != 15*time.Second {
		t.Errorf("smtp = %+v", cfg.SMTP)
	}
	if cfg.Postgres.MaxConns != 20 || cfg.Postgres.MinConns != 4 {
		t.Errorf("postgres = %+v", cfg.Postgres)
	}
	if cfg.Session.CookieName != "wm" || cfg.Session.TTL.Std() != 2*time.Hour || cfg.Session.KeyID != "2026-01" {
		t.Errorf("session = %+v", cfg.Session)
	}
	if cfg.Limits.MaxMessageSize != 10485760 || cfg.Limits.MaxAttachments != 10 || cfg.Limits.MaxRecipients != 25 || cfg.Limits.PageSize != 25 {
		t.Errorf("limits = %+v", cfg.Limits)
	}
	if cfg.CardDAV.URL != "https://dav.example.test/radicale/" {
		t.Errorf("carddav.url = %q, want file value", cfg.CardDAV.URL)
	}
	if cfg.CardDAV.AddressBookName != "work" {
		t.Errorf("carddav.address_book_name = %q, want file value work", cfg.CardDAV.AddressBookName)
	}
	if cfg.CalDAV.URL != "https://cal.example.test/radicale/" {
		t.Errorf("caldav.url = %q, want file value", cfg.CalDAV.URL)
	}
	if cfg.CalDAV.CalendarName != "agenda" {
		t.Errorf("caldav.calendar_name = %q, want file value agenda", cfg.CalDAV.CalendarName)
	}
}

func TestLoadEnvOverridesFile(t *testing.T) {
	clearWebmailEnv(t)
	t.Setenv("SQUARESPHERE_SERVER_LISTEN_ADDR", ":7777")
	t.Setenv("SQUARESPHERE_IMAP_HOST", "env-imap.test")
	t.Setenv("SQUARESPHERE_IMAP_POOL_SIZE", "7")
	t.Setenv("SQUARESPHERE_SMTP_TLS_MODE", "implicit")
	t.Setenv("SQUARESPHERE_SESSION_TTL", "90m")
	t.Setenv("SQUARESPHERE_SESSION_ENCRYPTION_KEY", devKey)
	t.Setenv("SQUARESPHERE_AUTO_MIGRATE", "false")
	t.Setenv("SQUARESPHERE_LIMITS_PAGE_SIZE", "100")
	t.Setenv("SQUARESPHERE_CARDDAV_URL", "https://env-dav.test/radicale/")
	t.Setenv("SQUARESPHERE_CARDDAV_ADDRESS_BOOK_NAME", "env-contacts")
	t.Setenv("SQUARESPHERE_CALDAV_URL", "https://env-cal.test/radicale/")
	t.Setenv("SQUARESPHERE_CALDAV_CALENDAR_NAME", "env-agenda")

	path := writeConfig(t, `
[server]
listen_addr = "127.0.0.1:9000"

[imap]
host = "file-imap.test"
pool_size = 5

[smtp]
tls_mode = "starttls"

[session]
ttl = "1h"

[limits]
page_size = 25
`)

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Server.ListenAddr != ":7777" {
		t.Errorf("listen_addr = %q, want env override", cfg.Server.ListenAddr)
	}
	if cfg.IMAP.Host != "env-imap.test" || cfg.IMAP.PoolSize != 7 {
		t.Errorf("imap = %+v, want env overrides", cfg.IMAP)
	}
	if cfg.SMTP.TLSMode != "implicit" {
		t.Errorf("smtp.tls_mode = %q, want env override implicit", cfg.SMTP.TLSMode)
	}
	if cfg.Session.TTL.Std() != 90*time.Minute {
		t.Errorf("session.ttl = %v, want 90m", cfg.Session.TTL.Std())
	}
	if cfg.Storage.AutoMigrate {
		t.Errorf("storage.auto_migrate = true, want the env override false")
	}
	if cfg.Limits.PageSize != 100 {
		t.Errorf("limits.page_size = %d, want 100", cfg.Limits.PageSize)
	}
	if cfg.CardDAV.URL != "https://env-dav.test/radicale/" {
		t.Errorf("carddav.url = %q, want env override", cfg.CardDAV.URL)
	}
	if cfg.CardDAV.AddressBookName != "env-contacts" {
		t.Errorf("carddav.address_book_name = %q, want env override", cfg.CardDAV.AddressBookName)
	}
	if cfg.CalDAV.URL != "https://env-cal.test/radicale/" {
		t.Errorf("caldav.url = %q, want env override", cfg.CalDAV.URL)
	}
	if cfg.CalDAV.CalendarName != "env-agenda" {
		t.Errorf("caldav.calendar_name = %q, want env override", cfg.CalDAV.CalendarName)
	}
}

func TestLoadMissingFile(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)

	_, err := config.Load(filepath.Join(t.TempDir(), "does-not-exist.toml"))
	if err == nil {
		t.Fatal("Load: want error for missing file, got nil")
	}
	if !strings.Contains(err.Error(), "does-not-exist.toml") {
		t.Errorf("error = %v, want it to name the missing file", err)
	}
}

func TestLoadRejectsUnknownKey(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)

	path := writeConfig(t, `
[server]
lstien_addr = ":8080"
`)

	_, err := config.Load(path)
	if err == nil {
		t.Fatal("Load: want error for unknown key, got nil")
	}
	if !strings.Contains(err.Error(), "lstien_addr") {
		t.Errorf("error = %v, want it to name the unknown key", err)
	}

	// The exact migration path ADR-0031 authorizes: a config still carrying the
	// removed [smtp] starttls key must abort naming it, not silently ignore it.
	path = writeConfig(t, `
[smtp]
host = "localhost"
port = 587
starttls = true
`)

	_, err = config.Load(path)
	if err == nil {
		t.Fatal("Load: want error for the removed starttls key, got nil")
	}
	if !strings.Contains(err.Error(), "starttls") {
		t.Errorf("error = %v, want it to name starttls", err)
	}
}

// TestLoadMalformedTOML pins the shape of a parse error after go-toml/v2
// v2.4.x rewrote the parser and wrapped every decode error as *toml.DecodeError:
// an operator editing config.toml must still get the file name and the offending
// source line, not a bare "toml: ..." string.
func TestLoadMalformedTOML(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)

	path := writeConfig(t, "[server]\nlisten_addr = \n")

	_, err := config.Load(path)
	if err == nil {
		t.Fatal("Load: want error for malformed TOML, got nil")
	}
	msg := err.Error()
	if !strings.Contains(msg, "config.toml") {
		t.Errorf("error = %v, want it to name the file", err)
	}
	// The rendered source line names the offending key and its line number.
	if !strings.Contains(msg, "2| listen_addr") {
		t.Errorf("error = %v, want the offending source line", err)
	}
	if strings.HasPrefix(msg, "toml: ") {
		t.Errorf("error = %v, want a located DecodeError, not a bare toml error", err)
	}
}

func TestLoadInvalidConfig(t *testing.T) {
	clearWebmailEnv(t)
	tests := []struct {
		name    string
		body    string
		env     map[string]string
		wantSub string
	}{
		{
			name:    "missing encryption key",
			body:    "[session]\ncookie_name = \"wm\"\n",
			env:     map[string]string{"SQUARESPHERE_SESSION_ENCRYPTION_KEY": ""},
			wantSub: "encryption_key",
		},
		{
			name:    "encryption key wrong length",
			body:    "[session]\nencryption_key = \"c2hvcnQ=\"\n",
			wantSub: "32 bytes",
		},
		{
			name:    "encryption key not base64",
			body:    "[session]\nencryption_key = \"not base64!!\"\n",
			wantSub: "base64",
		},
		{
			name:    "bad tls mode",
			body:    "[imap]\ntls_mode = \"ssl\"\n",
			wantSub: "tls_mode",
		},
		{
			name:    "port out of range",
			body:    "[imap]\nport = 70000\n",
			wantSub: "port",
		},
		{
			name:    "pool size too small",
			body:    "[imap]\npool_size = 0\n",
			wantSub: "pool_size",
		},
		{
			name:    "negative page size",
			body:    "[limits]\npage_size = -1\n",
			wantSub: "page_size",
		},
		{
			name:    "zero message size",
			body:    "[limits]\nmax_message_size = 0\n",
			wantSub: "max_message_size",
		},
		{
			name:    "bad base url",
			body:    "[server]\nbase_url = \"://nope\"\n",
			wantSub: "base_url",
		},
		{
			name:    "tls enabled without cert",
			body:    "[server.tls]\nenabled = true\n",
			wantSub: "cert_file",
		},
		{
			name:    "bad carddav url",
			body:    "[carddav]\nurl = \"://nope\"\n",
			wantSub: "carddav.url",
		},
		{
			name:    "carddav address book name with slash",
			body:    "[carddav]\naddress_book_name = \"nested/contacts\"\n",
			wantSub: "carddav.address_book_name",
		},
		{
			name:    "carddav address book name dot segment",
			body:    "[carddav]\naddress_book_name = \"..\"\n",
			wantSub: "carddav.address_book_name",
		},
		{
			name:    "bad caldav url",
			body:    "[caldav]\nurl = \"://nope\"\n",
			wantSub: "caldav.url",
		},
		{
			name:    "caldav calendar name with slash",
			body:    "[caldav]\ncalendar_name = \"nested/calendar\"\n",
			wantSub: "caldav.calendar_name",
		},
		{
			name:    "caldav calendar name dot segment",
			body:    "[caldav]\ncalendar_name = \"..\"\n",
			wantSub: "caldav.calendar_name",
		},
		{
			name:    "min conns exceeds max",
			body:    "[postgres]\nmax_conns = 2\nmin_conns = 5\n",
			wantSub: "min_conns",
		},
		{
			name:    "bad duration",
			body:    "[session]\nttl = \"forever\"\n",
			wantSub: "ttl",
		},
		{
			name:    "bad storage driver",
			body:    "[storage]\ndriver = \"mysql\"\n",
			wantSub: "storage.driver",
		},
		{
			name:    "sqlite without a path",
			body:    "[storage]\ndriver = \"sqlite\"\n",
			wantSub: "sqlite.path",
		},
		{
			name:    "invalid env bool",
			body:    "",
			env:     map[string]string{"SQUARESPHERE_SERVER_TLS_ENABLED": "maybe"},
			wantSub: "SQUARESPHERE_SERVER_TLS_ENABLED",
		},
		{
			name:    "invalid smtp tls_mode",
			body:    "[smtp]\ntls_mode = \"bogus\"\n",
			wantSub: "smtp.tls_mode",
		},
		{
			name:    "invalid env int",
			body:    "",
			env:     map[string]string{"SQUARESPHERE_IMAP_PORT": "not-a-number"},
			wantSub: "SQUARESPHERE_IMAP_PORT",
		},
		{
			name:    "retired keys env malformed",
			body:    "",
			env:     map[string]string{"SQUARESPHERE_SESSION_RETIRED_KEYS": "not-a-pair"},
			wantSub: "SQUARESPHERE_SESSION_RETIRED_KEYS",
		},
		{
			name:    "retired key duplicates active",
			body:    "[session]\nkey_id = \"shared\"\nencryption_key = \"" + devKey + "\"\n[[session.retired_keys]]\nkey_id = \"shared\"\nencryption_key = \"" + retiredKey + "\"\n",
			wantSub: "duplicate",
		},
		{
			name:    "retired key duplicated",
			body:    "[session]\nkey_id = \"active\"\nencryption_key = \"" + devKey + "\"\n[[session.retired_keys]]\nkey_id = \"old\"\nencryption_key = \"" + retiredKey + "\"\n[[session.retired_keys]]\nkey_id = \"old\"\nencryption_key = \"" + devKey + "\"\n",
			wantSub: "duplicated",
		},
		{
			name:    "retired key bad base64",
			body:    "[session]\nencryption_key = \"" + devKey + "\"\n[[session.retired_keys]]\nkey_id = \"old\"\nencryption_key = \"not base64!!\"\n",
			wantSub: "base64",
		},
		{
			name:    "retired key wrong length",
			body:    "[session]\nencryption_key = \"" + devKey + "\"\n[[session.retired_keys]]\nkey_id = \"old\"\nencryption_key = \"c2hvcnQ=\"\n",
			wantSub: "32 bytes",
		},
		{
			name:    "retired key empty id",
			body:    "[session]\nencryption_key = \"" + devKey + "\"\n[[session.retired_keys]]\nkey_id = \"\"\nencryption_key = \"" + retiredKey + "\"\n",
			wantSub: "key_id",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// A valid key is present unless the case under test supplies its own
			// session.encryption_key; cases that test the missing/invalid key
			// must not inherit this default.
			if tc.env == nil {
				tc.env = map[string]string{}
			}
			_, hasKeyEnv := tc.env["SQUARESPHERE_SESSION_ENCRYPTION_KEY"]
			if !hasKeyEnv && !strings.Contains(tc.body, "encryption_key") {
				tc.env["SQUARESPHERE_SESSION_ENCRYPTION_KEY"] = devKey
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			path := ""
			if tc.body != "" {
				path = writeConfig(t, tc.body)
			}

			_, err := config.Load(path)
			if err == nil {
				t.Fatalf("Load: want error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %v, want it to contain %q", err, tc.wantSub)
			}
		})
	}
}

// TestLoadHonoursTheLegacyEnvPrefix pins the one-release fallback: a variable
// under the old WEBMAIL_ name still overrides the file, and the new name wins
// when both are set — so a deployment renamed at its own pace keeps working
// (ADR-0034).
func TestLoadHonoursTheLegacyEnvPrefix(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)

	t.Setenv("WEBMAIL_IMAP_HOST", "legacy.example.test")
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load with the legacy prefix: %v", err)
	}
	if cfg.IMAP.Host != "legacy.example.test" {
		t.Errorf("imap.host = %q, want the legacy WEBMAIL_IMAP_HOST value", cfg.IMAP.Host)
	}

	t.Setenv("SQUARESPHERE_IMAP_HOST", "current.example.test")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load with both prefixes: %v", err)
	}
	if cfg.IMAP.Host != "current.example.test" {
		t.Errorf("imap.host = %q, want the SQUARESPHERE_IMAP_HOST value to win", cfg.IMAP.Host)
	}
}

// TestLoadIgnoresAmbientEnv is the regression guard for tests reading a live
// SQUARESPHERE_* environment (the legacy prefix included, through the
// fallback): a value set before a test runs must not leak into it.
func TestLoadIgnoresAmbientEnv(t *testing.T) {
	// Simulate a variable present in the process environment, as when a
	// developer sources dev.env, then let the test isolate itself.
	os.Setenv("SQUARESPHERE_IMAP_HOST", "ambient.example.test") //nolint:errcheck // test setup
	clearWebmailEnv(t)

	setRequiredKey(t)

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.IMAP.Host != "localhost" {
		t.Errorf("imap.host = %q, want the default: an ambient SQUARESPHERE_IMAP_HOST leaked in", cfg.IMAP.Host)
	}
	if cfg.IMAP.Port != 993 {
		t.Errorf("imap.port = %d, want the default 993", cfg.IMAP.Port)
	}
}

// TestLoadSessionHardeningAndTrustedProxies proves the hardening knobs load and
// that trusted proxies parse into networks (a bare IP becoming a host route).
func TestLoadSessionHardeningAndTrustedProxies(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)
	t.Setenv("SQUARESPHERE_SESSION_IDLE_TTL", "45m")
	t.Setenv("SQUARESPHERE_SESSION_MAX_PER_USER", "2")
	t.Setenv("SQUARESPHERE_SERVER_TRUSTED_PROXIES", "10.0.0.0/8, 192.0.2.9")

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Session.IdleTTL.Std(); got != 45*time.Minute {
		t.Errorf("session.idle_ttl = %v, want 45m", got)
	}
	if got := cfg.Session.MaxPerUser; got != 2 {
		t.Errorf("session.max_per_user = %d, want 2", got)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("192.0.2.9/32"),
	}
	if got := cfg.Server.TrustedProxyPrefixes(); !slices.Equal(got, want) {
		t.Errorf("trusted proxies = %v, want %v", got, want)
	}
}

// TestLoadSQLiteBackend proves the sqlite selection needs only a path: the
// postgres DSN is not required once another driver is chosen.
func TestLoadSQLiteBackend(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)
	t.Setenv("SQUARESPHERE_POSTGRES_DSN", "")

	path := writeConfig(t, `
[storage]
driver = "sqlite"

[sqlite]
path = "/var/lib/squaresphere/squaresphere.sqlite3"
`)

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Storage.Driver != "sqlite" {
		t.Errorf("storage.driver = %q, want sqlite", cfg.Storage.Driver)
	}
	if cfg.SQLite.Path != "/var/lib/squaresphere/squaresphere.sqlite3" {
		t.Errorf("sqlite.path = %q, want the configured path", cfg.SQLite.Path)
	}
}

// TestLoadStorageEnvOverrides proves the backend selector and SQLite path honour
// the SQUARESPHERE_* naming convention.
func TestLoadStorageEnvOverrides(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)
	t.Setenv("SQUARESPHERE_STORAGE_DRIVER", "sqlite")
	t.Setenv("SQUARESPHERE_SQLITE_PATH", "/srv/squaresphere/squaresphere.sqlite3")

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Storage.Driver != "sqlite" {
		t.Errorf("storage.driver = %q, want the env value sqlite", cfg.Storage.Driver)
	}
	if cfg.SQLite.Path != "/srv/squaresphere/squaresphere.sqlite3" {
		t.Errorf("sqlite.path = %q, want the env value", cfg.SQLite.Path)
	}
}

// TestLoadRejectsBadTrustedProxy proves a malformed trusted-proxy entry fails
// startup rather than silently disabling proxy awareness.
func TestLoadRejectsBadTrustedProxy(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)
	t.Setenv("SQUARESPHERE_SERVER_TRUSTED_PROXIES", "not-an-ip")

	_, err := config.Load("")
	if err == nil || !strings.Contains(err.Error(), "trusted") {
		t.Fatalf("Load error = %v, want a trusted-proxy validation error", err)
	}
}

// retiredKey is a second valid base64-encoded 32-byte AES-256 key, distinct
// from devKey, used to exercise retired-key config parsing.
const retiredKey = "QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVphYmNkZWY="

// TestLoadRetiredKeys proves the file form of the rotation keyring: the active
// key plus each retired decryption-only key, in order.
func TestLoadRetiredKeys(t *testing.T) {
	clearWebmailEnv(t)
	path := writeConfig(t, `
[session]
key_id = "2026-07"
encryption_key = "`+devKey+`"

[[session.retired_keys]]
key_id = "2026-01"
encryption_key = "`+retiredKey+`"

[[session.retired_keys]]
key_id = "2025-10"
encryption_key = "`+devKey+`"
`)

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []config.RetiredKey{
		{KeyID: "2026-01", EncryptionKey: retiredKey},
		{KeyID: "2025-10", EncryptionKey: devKey},
	}
	if !slices.Equal(cfg.Session.RetiredKeys, want) {
		t.Errorf("session.retired_keys = %+v, want %+v", cfg.Session.RetiredKeys, want)
	}
}

// TestLoadRetiredKeysFromEnv proves the environment form of the keyring:
// comma-separated key_id:base64key pairs override the file.
func TestLoadRetiredKeysFromEnv(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)
	t.Setenv("SQUARESPHERE_SESSION_KEY_ID", "2026-07")
	t.Setenv("SQUARESPHERE_SESSION_RETIRED_KEYS", "2026-01:"+retiredKey+", 2025-10:"+devKey)

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []config.RetiredKey{
		{KeyID: "2026-01", EncryptionKey: retiredKey},
		{KeyID: "2025-10", EncryptionKey: devKey},
	}
	if !slices.Equal(cfg.Session.RetiredKeys, want) {
		t.Errorf("session.retired_keys = %+v, want %+v", cfg.Session.RetiredKeys, want)
	}
}

// captureSlog redirects the default logger into a buffer for the test's
// duration. Load has no logger parameter, so this is the seam that observes
// what a startup warning actually says.
func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// TestLoadWarnsWhenTheConfigFileIsReadableByOthers proves the permission check
// that finding 18 asks for: the file may carry session.encryption_key, so a
// group- or world-readable mode leaks the vault key to local accounts. It
// warns and still loads — refusing to start would lock an operator out of a
// service whose file mode they may not control.
func TestLoadWarnsWhenTheConfigFileIsReadableByOthers(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)

	path := writeConfig(t, "[server]\nlisten_addr = \"127.0.0.1:9000\"\n")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	logs := captureSlog(t)

	if _, err := config.Load(path); err != nil {
		t.Fatalf("Load must not fail on a readable config file: %v", err)
	}
	out := logs.String()
	for _, want := range []string{"readable by more than its owner", path, "0644", "chmod 600 " + path} {
		if !strings.Contains(out, want) {
			t.Errorf("warning does not mention %q:\n%s", want, out)
		}
	}

	// The key itself must never be echoed into the log line.
	if strings.Contains(out, devKey) {
		t.Errorf("warning leaks the encryption key:\n%s", out)
	}

	logs.Reset()
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if _, err := config.Load(path); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := logs.String(); got != "" {
		t.Errorf("owner-only config logged a warning:\n%s", got)
	}
}

// TestLogLevelDefaultsToInfo proves the logger's default is the written
// policy's info level: a plain deployment records one line per decision, not the
// per-command records debug adds.
func TestLogLevelDefaultsToInfo(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Log.Level != "info" {
		t.Errorf("log.level = %q, want the info default", cfg.Log.Level)
	}
	level, err := cfg.Log.SlogLevel()
	if err != nil {
		t.Fatalf("SlogLevel: %v", err)
	}
	if level != slog.LevelInfo {
		t.Errorf("SlogLevel = %v, want info", level)
	}
}

// TestLogLevelSelectsDebug proves debug is selectable, from the file and from
// the environment, and that it reaches slog at the debug level so every
// slog.Debug call in the process becomes reachable.
func TestLogLevelSelectsDebug(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)

	path := writeConfig(t, "[log]\nlevel = \"debug\"\n")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	level, err := cfg.Log.SlogLevel()
	if err != nil {
		t.Fatalf("SlogLevel: %v", err)
	}
	if level != slog.LevelDebug {
		t.Errorf("log.level from file = %v, want debug", level)
	}

	t.Setenv("SQUARESPHERE_LOG_LEVEL", "warn")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load with SQUARESPHERE_LOG_LEVEL: %v", err)
	}
	if level, _ := cfg.Log.SlogLevel(); level != slog.LevelWarn {
		t.Errorf("SQUARESPHERE_LOG_LEVEL override = %v, want warn", level)
	}
}

// TestLoadRejectsAnUnknownLogLevel proves a typo fails startup instead of
// leaving the logger at the default without saying so.
func TestLoadRejectsAnUnknownLogLevel(t *testing.T) {
	clearWebmailEnv(t)
	setRequiredKey(t)

	path := writeConfig(t, "[log]\nlevel = \"verbose\"\n")
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("Load accepted log.level = \"verbose\"")
	}
	if !strings.Contains(err.Error(), `log.level "verbose" must be one of debug, info, warn, error`) {
		t.Errorf("error does not name the accepted levels: %v", err)
	}
}
