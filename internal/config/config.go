// Package config loads the Squaresphere configuration from a TOML file and applies
// SQUARESPHERE_* environment overrides on top, then validates the result. Loading is
// fail-fast: an unreadable file, an unknown key, an unparseable value, or an
// invalid combination returns an actionable error so the process exits at
// startup instead of failing on first use.
package config

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	toml "github.com/pelletier/go-toml/v2"
)

// envPrefix is prepended to every environment override name, e.g.
// SQUARESPHERE_SERVER_LISTEN_ADDR overrides server.listen_addr.
const envPrefix = "SQUARESPHERE_"

// legacyEnvPrefix is the pre-rename spelling, read as a fallback by envLookup
// for one release (ADR-0034). It goes away at v2.1: an alias carried forever is
// two names to document forever.
const legacyEnvPrefix = "WEBMAIL_"

// envLookup finds an override under its SQUARESPHERE_ name, falling back to the
// WEBMAIL_ spelling a deployment renamed from the working name may still carry.
func envLookup(name string) (string, bool) {
	if v, ok := os.LookupEnv(name); ok {
		return v, true
	}
	if rest, ok := strings.CutPrefix(name, envPrefix); ok {
		if v, ok := os.LookupEnv(legacyEnvPrefix + rest); ok {
			return v, true
		}
	}
	return "", false
}

// Duration is a time.Duration that decodes from a TOML string such as "24h" or
// "90m". Use Std to obtain the standard library value.
type Duration time.Duration

// UnmarshalText implements encoding.TextUnmarshaler for TOML decoding.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// Std returns the value as a time.Duration. UnmarshalText is the only text
// conversion Duration needs: nothing writes a duration back out.
func (d Duration) Std() time.Duration { return time.Duration(d) }

// Config is the fully validated Squaresphere configuration.
type Config struct {
	Server   Server   `toml:"server"`
	IMAP     IMAP     `toml:"imap"`
	SMTP     SMTP     `toml:"smtp"`
	Storage  Storage  `toml:"storage"`
	Postgres Postgres `toml:"postgres"`
	SQLite   SQLite   `toml:"sqlite"`
	Session  Session  `toml:"session"`
	Limits   Limits   `toml:"limits"`
	CardDAV  CardDAV  `toml:"carddav"`
	CalDAV   CalDAV   `toml:"caldav"`
	Push     Push     `toml:"push"`
	Log      Log      `toml:"log"`
}

// Log configures the process logger. Level is the minimum severity the default
// slog handler records: info is the written policy's default (one line per
// decision or outcome), and debug adds the per-command, per-message and
// per-folder records that make a degraded path observable.
type Log struct {
	Level string `toml:"level"` // debug, info, warn, error
}

// SlogLevel parses Level into the slog level the handler filters on. A value
// that is not one of the four names is an error, so a typo fails startup
// instead of silently leaving the logger at the default.
func (l Log) SlogLevel() (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(l.Level)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("log.level %q must be one of debug, info, warn, error", l.Level)
}

// Server configures the HTTP listener.
type Server struct {
	ListenAddr string `toml:"listen_addr"`
	BaseURL    string `toml:"base_url"`
	TLS        TLS    `toml:"tls"`
	// TrustedProxies are the reverse-proxy networks (CIDR, or a bare IP meaning
	// a single host) whose X-Forwarded-For is trusted when deriving the client
	// IP for rate limiting. Empty means the transport peer is always used.
	TrustedProxies []string `toml:"trusted_proxies"`
}

// TrustedProxyPrefixes parses TrustedProxies into networks. An unparseable
// entry is skipped; Load validates every entry up front, so a value that
// reaches a running server parses cleanly. A bare IP becomes a /32 or /128.
func (s Server) TrustedProxyPrefixes() []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(s.TrustedProxies))
	for _, raw := range s.TrustedProxies {
		if p, err := parseTrustedProxy(raw); err == nil {
			prefixes = append(prefixes, p)
		}
	}
	return prefixes
}

// parseTrustedProxy parses one trusted-proxy entry as a CIDR network, or a
// single address in CIDR form (host bits are masked).
func parseTrustedProxy(raw string) (netip.Prefix, error) {
	raw = strings.TrimSpace(raw)
	if p, err := netip.ParsePrefix(raw); err == nil {
		return p.Masked(), nil
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("trusted proxy %q is not an IP or CIDR: %w", raw, err)
	}
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// TLS configures the HTTP listener's TLS termination. It is disabled by default
// (dev), where a reverse proxy is expected to terminate TLS.
type TLS struct {
	Enabled  bool   `toml:"enabled"`
	CertFile string `toml:"cert_file"`
	KeyFile  string `toml:"key_file"`
}

// IMAP configures the default IMAP server Squaresphere connects to.
type IMAP struct {
	Host     string `toml:"host"`
	Port     int    `toml:"port"`
	TLSMode  string `toml:"tls_mode"` // implicit, starttls, or none
	PoolSize int    `toml:"pool_size"`
}

// SMTP configures the submission server used to send mail.
type SMTP struct {
	Host        string   `toml:"host"`
	Port        int      `toml:"port"`
	TLSMode     string   `toml:"tls_mode"` // implicit (465), starttls (587), or none
	Timeout     Duration `toml:"timeout"`
	DialTimeout Duration `toml:"dial_timeout"`
}

// Storage selects the persistence backend. Postgres is the default; SQLite is
// opt-in and configured by the [sqlite] section. The value is one of the driver
// names in internal/storage.
type Storage struct {
	Driver string `toml:"driver"` // postgres or sqlite
	// AutoMigrate has the server apply pending database migrations itself at
	// startup (ADR-0033), so a deployment is one binary. Default true; set
	// false to keep the DDL step an explicit `squaresphere-migrate` run. The knob
	// governs the Postgres auto-apply: SQLite's schema application is part of
	// opening the database file and cannot be declined.
	AutoMigrate bool `toml:"auto_migrate"`
}

// SQLite configures the embedded SQLite backend selected by
// storage.driver = "sqlite". Path is the database file, required for that
// backend.
type SQLite struct {
	Path string `toml:"path"`
}

// Postgres configures the connection pool to the envelope/session database.
type Postgres struct {
	DSN      string `toml:"dsn"`
	MaxConns int32  `toml:"max_conns"`
	MinConns int32  `toml:"min_conns"`
}

// Session configures the server-side session cookie and password vault.
type Session struct {
	CookieName    string   `toml:"cookie_name"`
	TTL           Duration `toml:"ttl"`
	IdleTTL       Duration `toml:"idle_ttl"`
	MaxPerUser    int      `toml:"max_per_user"`
	KeyID         string   `toml:"key_id"`
	EncryptionKey string   `toml:"encryption_key"` // base64-encoded 32 bytes

	// RetiredKeys are decryption-only vault keys kept after a rotation until
	// every session row has been re-encrypted under the active key. The vault
	// never seals under a retired key, so a rotation interrupted partway still
	// leaves every row readable.
	RetiredKeys []RetiredKey `toml:"retired_keys"`
}

// RetiredKey is a decryption-only vault key left behind by a past rotation.
type RetiredKey struct {
	KeyID         string `toml:"key_id"`
	EncryptionKey string `toml:"encryption_key"` // base64-encoded 32 bytes
}

// Key returns the AES-256 key bytes for the password vault.
func (s Session) Key() ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(s.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("session.encryption_key is not valid base64: %w", err)
	}
	return key, nil
}

// Key returns the AES-256 key bytes for a retired vault key.
func (r RetiredKey) Key() ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(r.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("session.retired_keys key_id %q encryption_key is not valid base64: %w", r.KeyID, err)
	}
	return key, nil
}

// CardDAV configures the address book's CardDAV endpoint. The address book is
// a CardDAV client, not a local store: contacts live on the server and the
// session's mail credentials authenticate every request.
type CardDAV struct {
	URL string `toml:"url"`
	// AddressBookName is the collection name created when the user has no
	// address book. It has no effect once a collection is discovered.
	AddressBookName string `toml:"address_book_name"`
}

// CalDAV configures the calendar's CalDAV endpoint. The calendar is a CalDAV
// client, not a local store: calendars and events live on the server and the
// session's mail credentials authenticate every request.
type CalDAV struct {
	URL string `toml:"url"`
	// CalendarName is the collection name created when the user has no
	// calendar. It has no effect once a collection is discovered.
	CalendarName string `toml:"calendar_name"`
}

// Push configures Web Push delivery for calendar reminders (ADR-0031, ticket
// 6). An empty PublicKey and PrivateKey means the feature is off: the settings
// page says so, and the in-page notifications remain the fallback. The keys
// are a VAPID ECDSA P-256 keypair (RFC 8292) in base64url — the same keypair
// browsers verify against the applicationServerKey they subscribed with.
// Subject is the contact the push services reach on abuse or expiry, a mailto:
// address.
type Push struct {
	PublicKey  string `toml:"vapid_public_key"`
	PrivateKey string `toml:"vapid_private_key"`
	Subject    string `toml:"vapid_subject"`
}

// Enabled reports whether push delivery is configured: both VAPID keys are
// present, which is the only state validate accepts when anything is.
func (p Push) Enabled() bool { return p.PublicKey != "" && p.PrivateKey != "" }

// Limits bounds resource use per request.
type Limits struct {
	MaxMessageSize int64 `toml:"max_message_size"` // bytes
	MaxAttachments int   `toml:"max_attachments"`  // count
	MaxRecipients  int   `toml:"max_recipients"`   // envelope recipients per send
	PageSize       int   `toml:"page_size"`        // messages per list page
}

// Defaults returns the development defaults, applied before any file or
// environment value overrides them.
func Defaults() Config {
	return Config{
		Server: Server{
			ListenAddr: ":8080",
			BaseURL:    "http://localhost:8080",
		},
		IMAP: IMAP{
			Host:     "localhost",
			Port:     993,
			TLSMode:  "implicit",
			PoolSize: 3,
		},
		SMTP: SMTP{
			Host:        "localhost",
			Port:        587,
			TLSMode:     "starttls",
			Timeout:     Duration(30 * time.Second),
			DialTimeout: Duration(10 * time.Second),
		},
		Storage: Storage{
			Driver:      "postgres",
			AutoMigrate: true,
		},
		Postgres: Postgres{
			DSN:      "postgres://webmail:webmail@localhost:5432/webmail?sslmode=disable",
			MaxConns: 10,
			MinConns: 1,
		},
		Session: Session{
			CookieName: "squaresphere_session",
			TTL:        Duration(24 * time.Hour),
			IdleTTL:    Duration(12 * time.Hour),
			MaxPerUser: 5,
			KeyID:      "dev",
		},
		Limits: Limits{
			MaxMessageSize: 25 << 20, // 25 MiB
			MaxAttachments: 50,
			MaxRecipients:  100,
			PageSize:       50,
		},
		CardDAV: CardDAV{
			URL:             "https://dav.example.com/radicale/",
			AddressBookName: "contacts",
		},
		CalDAV: CalDAV{
			URL:          "https://dav.example.com/radicale/",
			CalendarName: "calendar",
		},
		Log: Log{Level: "info"},
	}
}

// Load builds a configuration from defaults, then the TOML file at path (if
// non-empty), then SQUARESPHERE_* environment overrides (legacy WEBMAIL_* still read, ADR-0034), and validates the result.
// An empty path skips the file. Unknown keys in the file are rejected.
func Load(path string) (*Config, error) {
	cfg := Defaults()

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read config file %s: %w", path, err)
		}
		dec := toml.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			// go-toml's DecodeError and StrictMissingError both render the
			// offending source line, which names the key and value.
			var detail fmt.Stringer
			if errors.As(err, &detail) {
				return nil, fmt.Errorf("parse config file %s:\n%s", path, detail.String())
			}
			return nil, fmt.Errorf("parse config file %s: %w", path, err)
		}
		warnInsecureConfigPermissions(path)
	}

	if err := applyEnv(&cfg); err != nil {
		return nil, err
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	return &cfg, nil
}

// warnInsecureConfigPermissions warns when the config file is readable or
// writable by anyone but its owner. The file may carry session.encryption_key
// (and retired keys), which decrypt every stored mail password, so a 0644 mode
// hands the vault to any local account that can read it. It warns and does not
// refuse to start: an operator whose umask creates the file world-readable
// would otherwise be locked out of a service that is otherwise healthy, and the
// file is not the only way the key can arrive (SQUARESPHERE_SESSION_ENCRYPTION_KEY
// keeps it out of a file entirely).
func warnInsecureConfigPermissions(path string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	if mode := info.Mode().Perm(); mode&0o077 == 0 {
		return
	}
	slog.Warn("config: file is readable by more than its owner",
		"path", path,
		"mode", fmt.Sprintf("%04o", info.Mode().Perm()),
		"fix", fmt.Sprintf("chmod 600 %s", path),
		"detail", "this file may hold session.encryption_key; keep it owner-only or move the key to SQUARESPHERE_SESSION_ENCRYPTION_KEY",
	)
}

// envBool parses a boolean environment override.
func envBool(name string, target *bool) error {
	raw, ok := envLookup(name)
	if !ok {
		return nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return fmt.Errorf("environment variable %s: %q is not a valid boolean", name, raw)
	}
	*target = v
	return nil
}

// envInt parses an integer environment override.
func envInt(name string, target *int) error {
	raw, ok := envLookup(name)
	if !ok {
		return nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fmt.Errorf("environment variable %s: %q is not a valid integer", name, raw)
	}
	*target = v
	return nil
}

// envInt64 parses an int64 environment override.
func envInt64(name string, target *int64) error {
	raw, ok := envLookup(name)
	if !ok {
		return nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return fmt.Errorf("environment variable %s: %q is not a valid integer", name, raw)
	}
	*target = v
	return nil
}

// envInt32 parses an int32 environment override.
func envInt32(name string, target *int32) error {
	raw, ok := envLookup(name)
	if !ok {
		return nil
	}
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return fmt.Errorf("environment variable %s: %q is not a valid integer", name, raw)
	}
	*target = int32(v)
	return nil
}

// envString sets a string environment override when present.
func envString(name string, target *string) {
	if v, ok := envLookup(name); ok {
		*target = v
	}
}

// envCSV sets a comma-separated list environment override when present. Each
// element is trimmed and empty elements are dropped, so an unset variable and
// an empty value both leave the list empty.
func envCSV(name string, target *[]string) {
	raw, ok := envLookup(name)
	if !ok {
		return
	}
	var values []string
	for part := range strings.SplitSeq(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			values = append(values, part)
		}
	}
	*target = values
}

// envDuration parses a duration environment override.
func envDuration(name string, target *Duration) error {
	raw, ok := envLookup(name)
	if !ok {
		return nil
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return fmt.Errorf("environment variable %s: %q is not a valid duration", name, raw)
	}
	*target = Duration(v)
	return nil
}

// envRetiredKeys parses a comma-separated list of key_id:base64key pairs into
// retired vault keys. Standard base64 never contains a colon, so the first
// colon separates the id from the key material.
func envRetiredKeys(name string, target *[]RetiredKey) error {
	raw, ok := envLookup(name)
	if !ok {
		return nil
	}
	var keys []RetiredKey
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, key, ok := strings.Cut(part, ":")
		id = strings.TrimSpace(id)
		key = strings.TrimSpace(key)
		if !ok || id == "" || key == "" {
			return fmt.Errorf("environment variable %s: %q is not a key_id:base64key pair", name, part)
		}
		keys = append(keys, RetiredKey{KeyID: id, EncryptionKey: key})
	}
	*target = keys
	return nil
}

// applyEnv overlays SQUARESPHERE_* environment variables onto cfg.
func applyEnv(cfg *Config) error {
	envString("SQUARESPHERE_SERVER_LISTEN_ADDR", &cfg.Server.ListenAddr)
	envString("SQUARESPHERE_SERVER_BASE_URL", &cfg.Server.BaseURL)
	envCSV("SQUARESPHERE_SERVER_TRUSTED_PROXIES", &cfg.Server.TrustedProxies)
	if err := envBool("SQUARESPHERE_SERVER_TLS_ENABLED", &cfg.Server.TLS.Enabled); err != nil {
		return err
	}
	envString("SQUARESPHERE_SERVER_TLS_CERT_FILE", &cfg.Server.TLS.CertFile)
	envString("SQUARESPHERE_SERVER_TLS_KEY_FILE", &cfg.Server.TLS.KeyFile)

	envString("SQUARESPHERE_IMAP_HOST", &cfg.IMAP.Host)
	if err := envInt("SQUARESPHERE_IMAP_PORT", &cfg.IMAP.Port); err != nil {
		return err
	}
	envString("SQUARESPHERE_IMAP_TLS_MODE", &cfg.IMAP.TLSMode)
	if err := envInt("SQUARESPHERE_IMAP_POOL_SIZE", &cfg.IMAP.PoolSize); err != nil {
		return err
	}

	envString("SQUARESPHERE_SMTP_HOST", &cfg.SMTP.Host)
	if err := envInt("SQUARESPHERE_SMTP_PORT", &cfg.SMTP.Port); err != nil {
		return err
	}
	envString("SQUARESPHERE_SMTP_TLS_MODE", &cfg.SMTP.TLSMode)
	if err := envDuration("SQUARESPHERE_SMTP_TIMEOUT", &cfg.SMTP.Timeout); err != nil {
		return err
	}
	if err := envDuration("SQUARESPHERE_SMTP_DIAL_TIMEOUT", &cfg.SMTP.DialTimeout); err != nil {
		return err
	}

	envString("SQUARESPHERE_STORAGE_DRIVER", &cfg.Storage.Driver)
	if err := envBool("SQUARESPHERE_AUTO_MIGRATE", &cfg.Storage.AutoMigrate); err != nil {
		return err
	}

	envString("SQUARESPHERE_POSTGRES_DSN", &cfg.Postgres.DSN)
	if err := envInt32("SQUARESPHERE_POSTGRES_MAX_CONNS", &cfg.Postgres.MaxConns); err != nil {
		return err
	}
	if err := envInt32("SQUARESPHERE_POSTGRES_MIN_CONNS", &cfg.Postgres.MinConns); err != nil {
		return err
	}

	envString("SQUARESPHERE_SQLITE_PATH", &cfg.SQLite.Path)

	envString("SQUARESPHERE_SESSION_COOKIE_NAME", &cfg.Session.CookieName)
	if err := envDuration("SQUARESPHERE_SESSION_TTL", &cfg.Session.TTL); err != nil {
		return err
	}
	if err := envDuration("SQUARESPHERE_SESSION_IDLE_TTL", &cfg.Session.IdleTTL); err != nil {
		return err
	}
	if err := envInt("SQUARESPHERE_SESSION_MAX_PER_USER", &cfg.Session.MaxPerUser); err != nil {
		return err
	}
	envString("SQUARESPHERE_SESSION_KEY_ID", &cfg.Session.KeyID)
	envString("SQUARESPHERE_SESSION_ENCRYPTION_KEY", &cfg.Session.EncryptionKey)
	if err := envRetiredKeys("SQUARESPHERE_SESSION_RETIRED_KEYS", &cfg.Session.RetiredKeys); err != nil {
		return err
	}

	if err := envInt64("SQUARESPHERE_LIMITS_MAX_MESSAGE_SIZE", &cfg.Limits.MaxMessageSize); err != nil {
		return err
	}
	if err := envInt("SQUARESPHERE_LIMITS_MAX_ATTACHMENTS", &cfg.Limits.MaxAttachments); err != nil {
		return err
	}
	if err := envInt("SQUARESPHERE_LIMITS_MAX_RECIPIENTS", &cfg.Limits.MaxRecipients); err != nil {
		return err
	}
	if err := envInt("SQUARESPHERE_LIMITS_PAGE_SIZE", &cfg.Limits.PageSize); err != nil {
		return err
	}

	envString("SQUARESPHERE_CARDDAV_URL", &cfg.CardDAV.URL)
	envString("SQUARESPHERE_CARDDAV_ADDRESS_BOOK_NAME", &cfg.CardDAV.AddressBookName)
	envString("SQUARESPHERE_CALDAV_URL", &cfg.CalDAV.URL)
	envString("SQUARESPHERE_CALDAV_CALENDAR_NAME", &cfg.CalDAV.CalendarName)
	envString("SQUARESPHERE_PUSH_VAPID_PUBLIC_KEY", &cfg.Push.PublicKey)
	envString("SQUARESPHERE_PUSH_VAPID_PRIVATE_KEY", &cfg.Push.PrivateKey)
	envString("SQUARESPHERE_PUSH_VAPID_SUBJECT", &cfg.Push.Subject)

	envString("SQUARESPHERE_LOG_LEVEL", &cfg.Log.Level)
	return nil
}

// validate checks every section and joins all problems into one error so the
// operator can fix them in a single pass.
func (c *Config) validate() error {
	var errs []error

	if c.Server.ListenAddr == "" {
		errs = append(errs, errors.New("server.listen_addr must not be empty"))
	}
	if u, err := url.Parse(c.Server.BaseURL); err != nil || u.Scheme == "" || u.Host == "" {
		errs = append(errs, fmt.Errorf("server.base_url %q must be an absolute URL like https://mail.example.com", c.Server.BaseURL))
	}
	if c.Server.TLS.Enabled {
		if c.Server.TLS.CertFile == "" {
			errs = append(errs, errors.New("server.tls.cert_file is required when server.tls.enabled is true"))
		}
		if c.Server.TLS.KeyFile == "" {
			errs = append(errs, errors.New("server.tls.key_file is required when server.tls.enabled is true"))
		}
	}

	if c.IMAP.Host == "" {
		errs = append(errs, errors.New("imap.host must not be empty"))
	}
	if c.IMAP.Port < 1 || c.IMAP.Port > 65535 {
		errs = append(errs, fmt.Errorf("imap.port %d must be between 1 and 65535", c.IMAP.Port))
	}
	switch c.IMAP.TLSMode {
	case "implicit", "starttls", "none":
	default:
		errs = append(errs, fmt.Errorf("imap.tls_mode %q must be one of implicit, starttls, none", c.IMAP.TLSMode))
	}
	if c.IMAP.PoolSize < 1 {
		errs = append(errs, fmt.Errorf("imap.pool_size %d must be at least 1", c.IMAP.PoolSize))
	}

	// [push]: the VAPID keys travel together and must decode to the shapes
	// RFC 8292 requires (65-byte uncompressed P-256 public point, 32-byte
	// private scalar, base64url). An empty pair is the feature-off state.
	if (c.Push.PublicKey == "") != (c.Push.PrivateKey == "") {
		errs = append(errs, errors.New("push.vapid_public_key and push.vapid_private_key must be set together"))
	}
	if c.Push.PublicKey != "" {
		// RFC 8292 §2.2: the VAPID sub claim must be a non-empty mailto: or
		// https: URL, and webpush-go sends exactly that — an empty subject
		// would make every delivery refused after a startup that "succeeded".
		if u := c.Push.Subject; u == "" || !(strings.HasPrefix(u, "mailto:") || strings.HasPrefix(u, "https://")) {
			errs = append(errs, errors.New("push.vapid_subject must be a mailto: or https: URL when push is configured"))
		}
		pub, err := base64.RawURLEncoding.DecodeString(c.Push.PublicKey)
		if err != nil || len(pub) != 65 {
			errs = append(errs, fmt.Errorf("push.vapid_public_key must be base64url of a 65-byte P-256 public point"))
		}
		priv, err := base64.RawURLEncoding.DecodeString(c.Push.PrivateKey)
		if err != nil || len(priv) != 32 {
			errs = append(errs, fmt.Errorf("push.vapid_private_key must be base64url of a 32-byte P-256 private scalar"))
		}
	}

	if c.SMTP.Host == "" {
		errs = append(errs, errors.New("smtp.host must not be empty"))
	}
	if c.SMTP.Port < 1 || c.SMTP.Port > 65535 {
		errs = append(errs, fmt.Errorf("smtp.port %d must be between 1 and 65535", c.SMTP.Port))
	}
	// The same vocabulary as imap.tls_mode, so one concept is spelled one way
	// across the configuration surface (ADR-0031).
	switch c.SMTP.TLSMode {
	case "implicit", "starttls", "none":
	default:
		errs = append(errs, fmt.Errorf("smtp.tls_mode %q must be one of implicit, starttls, none", c.SMTP.TLSMode))
	}
	if c.SMTP.Timeout.Std() <= 0 {
		errs = append(errs, errors.New("smtp.timeout must be positive"))
	}
	if c.SMTP.DialTimeout.Std() <= 0 {
		errs = append(errs, errors.New("smtp.dial_timeout must be positive"))
	}

	switch c.Storage.Driver {
	case "postgres":
		if c.Postgres.DSN == "" {
			errs = append(errs, errors.New("postgres.dsn must not be empty when storage.driver is \"postgres\""))
		}
		if c.Postgres.MaxConns < 1 {
			errs = append(errs, fmt.Errorf("postgres.max_conns %d must be at least 1", c.Postgres.MaxConns))
		}
		if c.Postgres.MinConns < 0 {
			errs = append(errs, fmt.Errorf("postgres.min_conns %d must not be negative", c.Postgres.MinConns))
		}
		if c.Postgres.MinConns > c.Postgres.MaxConns {
			errs = append(errs, fmt.Errorf("postgres.min_conns %d must not exceed postgres.max_conns %d", c.Postgres.MinConns, c.Postgres.MaxConns))
		}
	case "sqlite":
		if c.SQLite.Path == "" {
			errs = append(errs, errors.New("sqlite.path is required when storage.driver is \"sqlite\""))
		}
	default:
		errs = append(errs, fmt.Errorf("storage.driver %q must be one of postgres, sqlite", c.Storage.Driver))
	}

	if c.Session.CookieName == "" {
		errs = append(errs, errors.New("session.cookie_name must not be empty"))
	}
	if c.Session.TTL.Std() <= 0 {
		errs = append(errs, errors.New("session.ttl must be positive"))
	}
	if c.Session.IdleTTL.Std() <= 0 {
		errs = append(errs, errors.New("session.idle_ttl must be positive"))
	}
	if c.Session.MaxPerUser < 1 {
		errs = append(errs, fmt.Errorf("session.max_per_user %d must be at least 1", c.Session.MaxPerUser))
	}
	for _, raw := range c.Server.TrustedProxies {
		if _, err := parseTrustedProxy(raw); err != nil {
			errs = append(errs, fmt.Errorf("server.trusted_proxies: %w", err))
		}
	}
	if c.Session.KeyID == "" {
		errs = append(errs, errors.New("session.key_id must not be empty"))
	}
	if c.Session.EncryptionKey == "" {
		errs = append(errs, errors.New("session.encryption_key is required; set SQUARESPHERE_SESSION_ENCRYPTION_KEY (generate one with `openssl rand -base64 32`)"))
	} else if key, err := c.Session.Key(); err != nil {
		errs = append(errs, err)
	} else if len(key) != 32 {
		errs = append(errs, fmt.Errorf("session.encryption_key must decode to 32 bytes (AES-256), got %d", len(key)))
	}
	seenRetired := make(map[string]bool, len(c.Session.RetiredKeys))
	for i, rk := range c.Session.RetiredKeys {
		if rk.KeyID == "" {
			errs = append(errs, fmt.Errorf("session.retired_keys[%d].key_id must not be empty", i))
			continue
		}
		if rk.KeyID == c.Session.KeyID {
			errs = append(errs, fmt.Errorf("session.retired_keys[%d].key_id %q duplicates session.key_id", i, rk.KeyID))
		}
		if seenRetired[rk.KeyID] {
			errs = append(errs, fmt.Errorf("session.retired_keys[%d].key_id %q is duplicated", i, rk.KeyID))
		}
		seenRetired[rk.KeyID] = true
		if rk.EncryptionKey == "" {
			errs = append(errs, fmt.Errorf("session.retired_keys[%d].encryption_key is required", i))
		} else if key, err := rk.Key(); err != nil {
			errs = append(errs, err)
		} else if len(key) != 32 {
			errs = append(errs, fmt.Errorf("session.retired_keys[%d].encryption_key must decode to 32 bytes (AES-256), got %d", i, len(key)))
		}
	}

	if c.Limits.MaxMessageSize <= 0 {
		errs = append(errs, errors.New("limits.max_message_size must be positive"))
	}
	if c.Limits.MaxAttachments < 0 {
		errs = append(errs, fmt.Errorf("limits.max_attachments %d must not be negative", c.Limits.MaxAttachments))
	}
	if c.Limits.MaxRecipients < 1 {
		errs = append(errs, fmt.Errorf("limits.max_recipients %d must be at least 1", c.Limits.MaxRecipients))
	}
	if c.Limits.PageSize < 1 {
		errs = append(errs, fmt.Errorf("limits.page_size %d must be at least 1", c.Limits.PageSize))
	}

	if u, err := url.Parse(c.CardDAV.URL); err != nil || u.Scheme == "" || u.Host == "" {
		errs = append(errs, fmt.Errorf("carddav.url %q must be an absolute URL like https://dav.example.com/radicale/", c.CardDAV.URL))
	}
	if name := c.CardDAV.AddressBookName; name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		errs = append(errs, fmt.Errorf("carddav.address_book_name %q must be a non-empty path segment without slashes or dot segments", name))
	}

	if u, err := url.Parse(c.CalDAV.URL); err != nil || u.Scheme == "" || u.Host == "" {
		errs = append(errs, fmt.Errorf("caldav.url %q must be an absolute URL like https://dav.example.com/radicale/", c.CalDAV.URL))
	}
	if name := c.CalDAV.CalendarName; name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		errs = append(errs, fmt.Errorf("caldav.calendar_name %q must be a non-empty path segment without slashes or dot segments", name))
	}

	if _, err := c.Log.SlogLevel(); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}
