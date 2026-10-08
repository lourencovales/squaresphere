# Research: emersion Go email libraries for a webmail client

## Summary

For a Go webmail client, the current recommended stack is **`github.com/emersion/go-imap/v2`** (`imapclient` — the actively maintained IMAP4rev2 client, currently pre-1.0 at v2.0.0-beta.8 with ongoing commits into late 2025; v1 is effectively frozen since v1.2.1, May 2022), **`github.com/emersion/go-message` v0.18.2** (+ its `charset` package) for MIME parsing, and **`github.com/emersion/go-smtp` v0.24.0** (+ `emersion/go-sasl`) for sending. The go-mail/mail "fork" is a red herring for parsing: it is a fork of **gomail** (a sending library, not of go-message), and the repository was **archived (read-only) on 2024-11-28** — do not build new work on it. go-imap v2 has folded most IMAP extensions into its core (IDLE, MOVE, UIDPLUS, ESEARCH, SORT, THREAD client-side, QUOTA client-side, STARTTLS, SASL-IR), but **QRESYNC and COMPRESS=DEFLATE are not yet supported in v2** (COMPRESS is v1-only via a separate package), and server-side CONDSTORE/QRESYNC are in-review PRs.

## Findings

### 1. go-imap v1 vs v2 (`github.com/emersion/go-imap/v2`)

**Which is maintained:** v2 is the active line. Latest tagged release **v2.0.0-beta.8** (pre-release), with commit-based pseudo-versions published through **v2.0.0-20251216103119-7ac47a9cfd9a (2025-12-16)**. Since beta.1 the maintainers stated "no more major/invasive changes are expected" to the API; beta.5–beta.8 have only been incremental (e.g. `FetchMessageBuffer.BodySection`/`BinarySection` changed from maps to slices in beta.5 with new `FindBodySection`/`FindBinarySection` helpers; `CapAuthPlain` removed in favor of `AuthCap("PLAIN")` in beta.6). The master README is the v2 README. v1's last tagged release is **v1.2.1 (2022-05-01)**; the v1 branch received only a few commits into Nov 2023 (`v1.2.2-0.20231103…` pseudo-versions) and is effectively frozen. [go-imap releases](https://github.com/emersion/go-imap/releases) · [pkg.go.dev version history](https://pkg.go.dev/github.com/emersion/go-imap) · [v1 README](https://github.com/emersion/go-imap/blob/v1/README.md)

**API model differences:** v1 exposes blocking calls (`client.DialTLS(addr, tlsConfig)`, `client.Fetch(seqset, items, ch)`, `client.Move(seqset, dest)`, `client.Idle()` returning an `*IdleClient` with an `Updates` channel), and extensions live in **separate packages** (go-imap-move, go-imap-idle, go-imap-uidplus, go-imap-sortthread, go-imap-compress, go-imap-quota, go-imap-specialuse). v2 restructured into subpackages `imapclient`/`imapserver`/`imapmemserver` and **folded all supported extensions into the core** (a deliberate design decision documented in [issue #260](https://github.com/emersion/go-imap/issues/260)). v2 commands return command objects you `.Wait()` on or collect from, e.g. `c.Login(user, pass).Wait()`, `c.Select("INBOX", nil).Wait()`, `c.Fetch(seqSet, opts).Collect()`, `c.Idle()` → `*IdleCommand`. v2 also introduced a distinct `imap.UID` type and separate `SeqSet`/`UIDSet` (alpha.8). [pkg.go.dev imapclient](https://pkg.go.dev/github.com/emersion/go-imap/v2/imapclient)

**Verified v2 API signatures** (from `imapclient/client.go` at the v2 branch):

```go
func DialTLS(address string, options *Options) (*Client, error)          // implicit TLS
func DialInsecure(address string, options *Options) (*Client, error)     // plaintext
func DialStartTLS(address string, options *Options) (*Client, error)     // STARTTLS
func NewStartTLS(conn net.Conn, options *Options) (*Client, error)
func (c *Client) Login(username, password string) *Command
func (c *Client) Select(mailbox string, options *SelectOptions) *SelectCommand
func (c *Client) Fetch(seqSet imap.SeqSet, options *FetchOptions) *FetchCommand
func (c *Client) Search(options *SearchOptions) *SearchCommand
func (c *Client) Move(uidSet imap.UIDSet, destMailbox string, options *MoveOptions) *MoveCommand
func (c *Client) Idle() (*IdleCommand, error)
func (c *Client) Enable(caps ...imap.Cap) *Command
func (c *Client) Append(mailbox string, size int64, options *AppendOptions) *AppendCommand
func (c *Client) Authenticate(auth sasl.Client) error
func (c *Client) Caps() imap.CapSet
func (c *Client) Closed() <-chan struct{}
```

`Options` carries `TLSConfig`, `DebugWriter`, `Dialer`, `WordDecoder *mime.WordDecoder` (recommended: wire to `go-message/charset` for non-UTF-8 subjects/addresses), and `UnilateralDataHandler` (callbacks `Expunge`, `Mailbox`, `Fetch`, `Metadata`, `List`, `Status`, `NotificationOverflow`) — the v2 replacement for v1's `Updates` channel. [client.go at v2](https://github.com/emersion/go-imap/blob/v2/imapclient/client.go)

**Extension support (client/server), verified against [issue #533 matrix](https://github.com/emersion/go-imap/issues/533) and `capability.go` at v2.0.0-beta.8:**

| Extension (RFC) | v2 client | v2 server | Notes |
| --- | --- | --- | --- |
| IDLE (2177) | ✓ | ✓ | `Idle()`; also folded into IMAP4rev2 |
| MOVE (6851) | ✓ | ✓ | `Client.Move`; falls back to COPY+STORE+EXPUNGE if server lacks MOVE |
| CONDSTORE (7162) | ✓ | ✗ | client support since alpha.7; server-side in review [PR #756](https://github.com/emersion/go-imap/pull/756); `SelectOptions.CondStore`, `StoreOptions.UnchangedSince`, `SearchCriteria.ModSeq` |
| QRESYNC (7162) | ✗ (partial) | ✗ | client `VANISHED` handling in review [PR #757](https://github.com/emersion/go-imap/pull/757); otherwise unsupported in v2 |
| SORT (5256) | ✓ | ✗ | client-only |
| THREAD (5256) | ✓ | ✗ | client-only |
| ESEARCH (4731) | ✓ | ✓ | folded into IMAP4rev2 |
| UIDPLUS (4315) | ✓ | ✓ | `APPENDUID`/`COPYUID` resp-codes parsed |
| QUOTA (9208) | ✓ | ✗ | `GetQuota`/`GetQuotaRoot`/`SetQuota` in `imapclient/quota.go`; RFC 9208 (new QUOTA) |
| COMPRESS (4978) | ✗ | ✗ | not in v2 core; v1-only via `emersion/go-imap-compress` |
| STARTTLS | ✓ | ✓ | `DialStartTLS`/`NewStartTLS`; server-side handled |
| SASL-IR (4959) | ✓ | ✓ | folded into IMAP4rev2; mechs come from go-sasl |

Also supported in v2: NAMESPACE, UNSELECT, SEARCHRES, ENABLE, LIST-EXTENDED, LIST-STATUS, LITERAL-/LITERAL+, STATUS=SIZE, CHILDREN, SPECIAL-USE (server support added in beta.6), APPENDLIMIT, BINARY (client), METADATA (client), ACL/MYRIGHTS (client, added beta.4), ID (client), NOTIFY (client — `UnilateralDataHandler.List/Status/NotificationOverflow` are wired for RFC 5465), UNAUTHENTICATE, UTF8=ACCEPT (RFC 6855). [capability.go](https://github.com/emersion/go-imap/blob/v2/capability.go) · [imapclient response handlers](https://github.com/emersion/go-imap/blob/v2/imapclient/client.go)

**Dovecot note:** go-imap v2's CI runs `imapclient` integration tests against a real Dovecot (`imapclient/dovecot_test.go` spawns `doveadm exec imap`); the Dovecot config was adapted to **Dovecot 2.4** in beta.6, so Dovecot is a first-class interop target. [release notes beta.6](https://github.com/emersion/go-imap/releases/tag/v2.0.0-beta.6)

### 2. go-smtp (`github.com/emersion/go-smtp`)

**Status:** actively maintained. Latest release **v0.24.0 (2025-08-05)**; recent additions include DELIVERBY (RFC 2852) and MT-PRIORITY (RFC 6710); commits continue into 2026 (pseudo-version v0.24.1-0.2026…). Provides both ESMTP client and server (RFC 5321), replacing the frozen stdlib `net/smtp`. [releases](https://github.com/emersion/go-smtp/releases) · [README](https://github.com/emersion/go-smtp)

**Client:** `Dial(addr)`, `DialTLS(addr, *tls.Config)` (implicit TLS / SMTPS), `DialStartTLS(addr, tlsConfig)`, `NewClient(conn)`, `NewClientStartTLS(conn, tlsConfig)`, plus `SendMail(addr, sasl.Client, from, to, r)` convenience. Methods: `c.Auth(a sasl.Client)`, `c.SupportsAuth(mech string) bool`, `c.StartTLS(tlsConfig)`, `c.Mail(from, *MailOptions)`, `c.Rcpt(to, *RcptOptions)`, `c.Data() (io.WriteCloser, error)`, `c.BDAT(...)` (CHUNKING), `c.Reset`, `c.Noop`, `c.Quit`. `MailOptions` supports BODY=, SIZE, REQUIRETLS, SMTPUTF8, DSN RET=/ENVID=/AUTH=. [client.go](https://github.com/emersion/go-smtp/blob/master/client.go) · [smtp.go](https://github.com/emersion/go-smtp/blob/master/smtp.go)

**Server:** `smtp.NewServer(backend)` with configurable `Network`, `Addr`, `TLSConfig`, `LMTP` (RFC 2033), `MaxRecipients`, `MaxMessageBytes`, `AllowInsecureAuth`, `EnableSMTPUTF8`, `EnableREQUIRETLS`, `EnableBINARYMIME`, `EnableDSN`, timeouts, and debug writer; `ListenAndServe()` / `ListenAndServeTLS()`. Backend contract: `NewSession(conn) (Session, error)`, `Login(user, pass) (Session, error)`, `AnonymousLogin() (Session, error)`; `Session` has `Mail/Rcpt/Data/Reset/Logout`; optional `AuthSession` interface (`AuthMechanisms() []string`, `Auth(mech) (sasl.Server, error)`) enables pluggable AUTH. STARTTLS is advertised automatically when `TLSConfig` is set; AUTH is only advertised over TLS unless `AllowInsecureAuth` is true. [server.go](https://github.com/emersion/go-smtp/blob/master/server.go) · [conn.go](https://github.com/emersion/go-smtp/blob/master/conn.go)

**Auth mechanisms (PLAIN, LOGIN, CRAM-MD5, OAuth2/XOAUTH2):** AUTH support is generic — mechanisms come from **`github.com/emersion/go-sasl`**, which implements **ANONYMOUS, EXTERNAL, LOGIN, PLAIN, and OAUTHBEARER (RFC 7628)**. Critical caveats for a webmail client: **CRAM-MD5 is NOT supported** (maintainer explicitly declined CRAM-MD5/DIGEST-MD5 as insecure, [go-sasl issue #14](https://github.com/emersion/go-sasl/issues/14)) and **XOAUTH2 was removed** from go-sasl in favor of OAUTHBEARER ([go-sasl issue #18](https://github.com/emersion/go-sasl/issues/18)) — note that Outlook/Office365 advertises `AUTH=XOAUTH2` but not `OAUTHBEARER`, so a custom XOAUTH2 client may need to be vendored for O365 (the go-sasl issue documents this). Gmail switched to OAUTHBEARER. [go-sasl README](https://github.com/emersion/go-sasl)

### 3. go-message vs the go-mail/mail "fork"

**Key clarification:** `github.com/go-mail/mail` is **not** a fork of `emersion/go-message`. It is a fork of **gomail (`go-gomail/gomail`)**, a *sending*-oriented wrapper with no MIME parsing engine. [go-mail/mail README](https://github.com/go-mail/mail) · [pkg.go.dev](https://pkg.go.dev/github.com/go-mail/mail)

**Maintenance status:**

- **emersion/go-message** — actively maintained. Latest **v0.18.2 (2025-01-13)**. This is the parsing library used by aerc and go-imap v1's `mail` helpers. [releases](https://github.com/emersion/go-message/releases)
- **go-mail/mail** — latest v2.3.1 (Nov 2024), and the repository was **archived by the owner on 2024-11-28 (read-only)**. It is also effectively a side project with a partially-implemented checklist (timeouts/proxy done; non-ASCII filename/address encoding still listed as incomplete). Do not adopt for new webmail work. [go-mail/mail releases](https://github.com/go-mail/mail/releases)

**go-message MIME capabilities:** Implements RFC 5322 (Internet Message Format), RFC 2045/2046/2047 (MIME), RFC 2183 (Content-Disposition); streaming-first (`io.Reader`/`io.Writer`); the `mail` subpackage provides `mail.CreateReader(r io.Reader) (*Reader, error)` and `Reader.NextPart() (*Part, error)` which walk nested multiparts (mixed/alternative/related), classifying parts as `InlineHeader` vs `AttachmentHeader` text/attachments. Unknown charsets/transfer-encodings yield `message.IsUnknownCharset` errors but still return usable readers. [go-message README](https://github.com/emersion/go-message) · [mail/reader.go](https://github.com/emersion/go-message/blob/master/mail/reader.go)

**Charset/charmap handling:** the `charset` package's `charset.Reader(charset string, input io.Reader) (io.Reader, error)` converts any MIME charset to UTF-8 using `golang.org/x/text/encoding/ianaindex` + `htmlindex` + `charmap`; you opt into all charsets with `import _ "github.com/emersion/go-message/charset"` (~1 MiB binary-size cost), and can register extras via `charset.RegisterEncoding`. It is also the recommended `mime.WordDecoder.CharsetReader` for **RFC 2047 encoded-word** decoding — including go-imap v2's `imapclient.Options.WordDecoder`. [charset.go](https://github.com/emersion/go-message/blob/master/charset/charset.go) · [imapclient docs (WordDecoder example)](https://pkg.go.dev/github.com/emersion/go-imap/v2/imapclient)

**go-mail/mail capabilities (for completeness, if only sending):** `NewMessage()` (UTF-8 + quoted-printable by default), `SetBody`/`SetBodyWriter`/`AddAlternative(Writer)`, `Attach`/`AttachReader`/`Embed`/`EmbedReader`, `SetBoundary`, `Dialer` with `StartTLSPolicy` (MandatoryStartTLS/NoStartTLS), timeouts, and automatic CRAM-MD5 when the server offers it. Again: archived; prefer emersion/go-smtp (+ go-message writer APIs) for new code. [message.go](https://github.com/go-mail/mail/blob/v2/message.go)

### 4. Other relevant emersion libs

- **`emersion/go-sasl`** — SASL mechanism implementations (ANONYMOUS, EXTERNAL, LOGIN, PLAIN, OAUTHBEARER) shared by go-imap (AUTHENTICATE) and go-smtp (AUTH). XOAUTH2 removed; CRAM-MD5 never included. [go-sasl](https://github.com/emersion/go-sasl)
- **`emersion/go-pgpmail`** — PGP-encrypted email built on go-message + `github.com/ProtonMail/go-crypto` (openpgp). Latest **v0.2.2 (2025-01-13)**. Encrypts/decrypts message entities (PGP/MIME, RFC 3156). `go-pgpmime` is deprecated in favor of it. [go-pgpmail releases](https://github.com/emersion/go-pgpmail/releases) · [go-pgpmime](https://github.com/emersion/go-pgpmime)
- **`emersion/go-imap-specialuse`** — SPECIAL-USE (RFC 6154) for go-imap v1; **merged into go-imap core** (since commit `3e25bca974bb`); in v2 it's built-in (`CapSpecialUse`; imapserver gained SPECIAL-USE support in beta.6). Treat as superseded. [go-imap-specialuse](https://github.com/emersion/go-imap-specialuse)
- v1-only extension packages (superseded by v2 core, relevant only if pinned to v1): go-imap-move, go-imap-idle, go-imap-uidplus, go-imap-appendlimit, go-imap-quota, go-imap-sortthread, go-imap-compress, go-imap-capability. [go-imap-compress](https://github.com/emersion/go-imap-compress)
- Also from emersion: `go-msgauth` (DKIM/DMARC/ARC signing & verification), `go-mbox` (mbox format) — useful if the webmail adds sending-signature or import/export features.

### 5. Dovecot-specific quirks with go-imap

1. **`message/global` BODYSTRUCTURE parsing bug (v2, fixed):** Dovecot emits IMAP4rev1-style BODYSTRUCTURE for `message/global` attachments (omitting the embedded envelope/body/lines that RFC 9755 rev2 semantics imply). v2 imapclient failed with `imapwire: expected '(', got "N"` when fetching `BodyStructure` on such messages ([issue #678](https://github.com/emersion/go-imap/issues/678), [issue #741](https://github.com/emersion/go-imap/issues/741)). Fixed by [PR #704](https://github.com/emersion/go-imap/pull/704), which makes those fields optional. If a deployed version predates the fix, avoid `BodyStructure: &imap.FetchItemBodyStructure{Extended: true}` on messages with `message/global` parts or vendor the fix.
2. **Unilateral updates interleaved with commands:** Dovecot broadcasts unsolicited `FETCH`/`EXPUNGE`/`EXISTS` updates (e.g. other clients changing flags) even mid-command. In v1 this caused a UID FETCH to yield extra messages and deadlock naive consumers ([issue #430](https://github.com/emersion/go-imap/issues/430)). In v2, route all unsolicited data through `Options.UnilateralDataHandler` (and note the handler runs on an arbitrary goroutine and blocks the client — buffer slow work).
3. **Dovecot is the reference CI server for go-imap:** client tests spawn `doveadm exec imap` against a real Dovecot ([dovecot_test.go](https://github.com/emersion/go-imap/blob/v2/imapclient/dovecot_test.go)); NOTIFY client tests run against Dovecot specifically ([PR #718](https://github.com/emersion/go-imap/pull/718)); Dovecot's default hierarchy separator `/` is hardcoded in the test config. Compatibility with Dovecot is therefore continuously exercised.
4. **Dovecot 2.4 IMAP4rev2 is experimental:** Dovecot's rev2 support requires building with `--enable-experimental-imap4rev2` and `imap4rev2_enabled=yes` in config (Debian 13 packages ship it). go-imap v2 clients work fine against Dovecot in IMAP4rev1 mode; only enable rev2 assumptions (e.g. `CapIMAP4rev2`-driven behavior like skipping RECENT) if the server actually advertises IMAP4rev2. [dovecot.org mailing list](https://dovecot.org/mailman3/archives/list/dovecot@dovecot.org/message/A5GXMISPZVFZOOBG6233MEBUT4LLRGCR/)
5. **Out-of-range `UIDVALIDITY`:** one non-Dovecot hosting provider (Dynadot) was observed sending a 64-bit UIDVALIDITY exceeding uint32, which v2 rejects (`imapwire: expected number, got "]"`) — a general robustness note, not Dovecot-specific, but relevant when hardening against arbitrary servers ([issue #612](https://github.com/emersion/go-imap/issues/612)).

## Sources

- Kept: [go-imap Releases](https://github.com/emersion/go-imap/releases) — authoritative version history (v2.0.0-beta.8 latest, v1.2.1 last v1 tag).
- Kept: [pkg.go.dev go-imap v1 version history](https://pkg.go.dev/github.com/emersion/go-imap) — confirms v1.2.1 as last tagged v1 release and later pseudo-versions.
- Kept: [go-imap v2 imapclient client.go](https://github.com/emersion/go-imap/blob/v2/imapclient/client.go) — verified API signatures, Options, UnilateralDataHandler, STARTTLS support.
- Kept: [go-imap v2 imapclient quota.go](https://github.com/emersion/go-imap/blob/v2/imapclient/quota.go) — GetQuota/GetQuotaRoot/SetQuota signatures.
- Kept: [go-imap issue #533 Extension support status](https://github.com/emersion/go-imap/issues/533) — per-extension client/server matrix.
- Kept: [go-imap capability.go at v2.0.0-beta.8](https://github.com/emersion/go-imap/blob/v2.0.0-beta.8/capability.go) — capability constants and implied-capability logic (CONDSTORE implied by QRESYNC, etc.).
- Kept: [go-imap issue #260 (v2 design)](https://github.com/emersion/go-imap/issues/260) — rationale for folding extensions into core.
- Kept: [go-imap PR #756 (imapserver CONDSTORE+QRESYNC)](https://github.com/emersion/go-imap/pull/756) and [PR #757 (client VANISHED)](https://github.com/emersion/go-imap/pull/757) — in-review server/partial QRESYNC support.
- Kept: [go-smtp releases / v0.24.0](https://github.com/emersion/go-smtp/releases/tag/v0.24.0) — latest version and change history.
- Kept: [go-smtp client.go](https://github.com/emersion/go-smtp/blob/master/client.go) — client API incl. DialStartTLS/Auth/SupportsAuth.
- Kept: [go-smtp server.go](https://github.com/emersion/go-smtp/blob/master/server.go) and [conn.go](https://github.com/emersion/go-smtp/blob/master/conn.go) — server struct, Backend/Session/AuthSession contracts, STARTTLS/AUTH advertising.
- Kept: [go-smtp smtp.go](https://github.com/emersion/go-smtp/blob/master/smtp.go) — extension list and MailOptions.
- Kept: [go-message releases (v0.18.2)](https://github.com/emersion/go-message/releases) — latest version.
- Kept: [go-message charset.go](https://github.com/emersion/go-message/blob/master/charset/charset.go) — charset.Reader implementation.
- Kept: [go-message mail/reader.go](https://github.com/emersion/go-message/blob/master/mail/reader.go) — multipart walking, NextPart, Inline/Attachment headers.
- Kept: [go-mail/mail releases](https://github.com/go-mail/mail/releases) — **confirms archival on 2024-11-28** and v2.3.1 latest.
- Kept: [go-mail/mail README](https://github.com/go-mail/mail) — confirms it is a gomail fork, not a go-message fork.
- Kept: [go-sasl](https://github.com/emersion/go-sasl) + [issue #14](https://github.com/emersion/go-sasl/issues/14) + [issue #18](https://github.com/emersion/go-sasl/issues/18) — mechanism list, CRAM-MD5 declined, XOAUTH2 removed.
- Kept: [go-pgpmail releases](https://github.com/emersion/go-pgpmail/releases) — v0.2.2 latest.
- Kept: [go-imap-specialuse](https://github.com/emersion/go-imap-specialuse) — merged into go-imap core.
- Kept: [go-imap issue #678](https://github.com/emersion/go-imap/issues/678), [issue #741](https://github.com/emersion/go-imap/issues/741), [PR #704](https://github.com/emersion/go-imap/pull/704) — Dovecot message/global BODYSTRUCTURE quirk and fix.
- Kept: [go-imap issue #430](https://github.com/emersion/go-imap/issues/430) — Dovecot unilateral-update deadlock behavior.
- Kept: [Dovecot 2.4 news thread](https://dovecot.org/mailman3/archives/list/dovecot@dovecot.org/message/A5GXMISPZVFZOOBG6233MEBUT4LLRGCR/) — experimental IMAP4rev2 flag.
- Dropped: newreleases.io mirror pages — redundant re-encodings of GitHub release notes.
- Dropped: saeroun-ai/emlkit — third-party fork of go-message; irrelevant to the maintained-library question.
- Dropped: RFC 2047/4978/9208 full-text pages — normative background only; not library-specific.

## Gaps

- **QRESYNC/CONDSTORE server-side status:** whether PRs #756/#757 merged is time-sensitive; the extension matrix (issue #533) may lag the master branch. Check current merge state before relying on server-side CONDSTORE, and treat QRESYNC as unsupported in production v2 for now.
- **go-sasl version number** was not pinned (no recent tagged release found in this pass); mechanism list was verified from the README and issue history, but not the exact latest tag.
- **SORT/THREAD client support** in v2 is asserted from the project's own matrix (issue #533) and the presence of `handleSort`/`handleThread` and SORT/THREAD capability constants, but a full end-to-end SORT example for v2 wasn't verified.
- **Dovecot quirk detail:** no exhaustive list of Dovecot-specific deviations beyond the BODYSTRUCTURE case was found; the go-imap issue tracker is the best place to mine more if needed.

Suggested next steps: (1) check `git log` on go-imap v2 for merge status of PRs #756/#757; (2) verify `imapclient` SORT API (SearchOptions.Sort) against pkg.go.dev; (3) if Office365 support is required, confirm the XOAUTH2 workaround (vendored client) since go-sasl dropped it.