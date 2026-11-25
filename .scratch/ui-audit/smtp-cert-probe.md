# SMTP submission certificate probe (read-only)

**Question:** is the renewed TLS certificate now live on the SMTP submission service (`mail.assilvestrar.club:587`)?

**Answer:** **No.** Port 587 (and 465) still serve the *previous*, already-expired certificate. Port 993 serves a new, valid certificate. The submission service is presenting a certificate the IMAP service has already replaced.

Maintainer restarted postfix on the mail host before this probe; the observation below is post-restart. Nothing was changed, reloaded, or restarted by this probe.

## 1. Timestamp

```
$ date -u +%Y-%m-%dT%H:%M:%SZ
2026-11-19T10:37:53Z
```

(Go test in step 7 observed local time `2026-11-19T11:38:14+01:00` = `10:38:14Z`.)

## 2. Name resolution

```
$ getent hosts mail.assilvestrar.club
202.61.248.229  mail.assilvestrar.club
```

Single address — one host answers on all probed ports.

## 3. Served certificate fingerprints (SHA-256), per endpoint with explicit SNI

### Port 993 (IMAPS)

```
$ openssl s_client -connect mail.assilvestrar.club:993 -servername mail.assilvestrar.club </dev/null 2>/dev/null \
    | openssl x509 -noout -fingerprint -sha256 -dates -issuer -subject
sha256 Fingerprint=76:CC:45:C0:41:F8:0B:C1:DF:99:79:B4:A3:EB:4C:A2:F2:16:E2:FF:D1:3E:C1:BC:CE:CE:2A:0E:10:57:66:F9
notBefore=Nov 16 18:35:49 2026 GMT
notAfter=Feb 14 18:35:48 2027 GMT
issuer=C=US, O=Let's Encrypt, CN=YE1
subject=CN=mail.assilvestrar.club
```

### Port 587 (submission, STARTTLS)

```
$ openssl s_client -starttls smtp -connect mail.assilvestrar.club:587 -servername mail.assilvestrar.club </dev/null 2>/dev/null \
    | openssl x509 -noout -fingerprint -sha256 -dates -issuer -subject
sha256 Fingerprint=C7:42:43:1E:22:B1:F8:A1:A6:69:51:05:34:68:92:D0:2A:E4:29:39:C7:96:8E:AE:7E:D0:CC:EC:07:EF:BF:1B
notBefore=Aug 21 09:10:44 2026 GMT
notAfter=Nov 19 09:10:43 2026 GMT
issuer=C=US, O=Let's Encrypt, CN=YE1
subject=CN=mail.assilvestrar.club
```

### Port 465 (SMTPS)

```
$ openssl s_client -connect mail.assilvestrar.club:465 -servername mail.assilvestrar.club </dev/null 2>/dev/null \
    | openssl x509 -noout -fingerprint -sha256 -dates -issuer -subject
sha256 Fingerprint=C7:42:43:1E:22:B1:F8:A1:A6:69:51:05:34:68:92:D0:2A:E4:29:39:C7:96:8E:AE:7E:D0:CC:EC:07:EF:BF:1B
notBefore=Aug 21 09:10:44 2026 GMT
notAfter=Nov 19 09:10:43 2026 GMT
issuer=C=US, O=Let's Encrypt, CN=YE1
subject=CN=mail.assilvestrar.club
```

### Comparison

**993 and 587 are DIFFERENT certificates.**

| Endpoint | SHA-256 fingerprint (abbrev) | notBefore | notAfter | Verdict at 10:37:53Z |
| --- | --- | --- | --- | --- |
| 993 | `76:CC:45:...:57:66:F9` | Nov 16 18:35:49 2026 | Feb 14 18:35:48 2027 | valid |
| 587 | `C7:42:43:...:EF:BF:1B` | Aug 21 09:10:44 2026 | Nov 19 09:10:43 2026 | **expired 1h27m ago** |
| 465 | `C7:42:43:...:EF:BF:1B` | Aug 21 09:10:44 2026 | Nov 19 09:10:43 2026 | **expired 1h27m ago** |

587 and 465 serve the *same* (old) certificate. 993 serves the new one (issued Nov 16 2026, ~2.7 days before this probe).

### App configuration (port/TLS only, no credentials)

```
$ grep -E '^(export )?WEBMAIL_SMTP_(PORT|TLS)=' /home/claude/webmail-dev/dev.env
WEBMAIL_SMTP_PORT=587
WEBMAIL_SMTP_TLS=starttls
```

The app is configured for the one SMTP endpoint that is still on the expired certificate.

Note: the literal command in the brief (`grep -E '^WEBMAIL_SMTP_(PORT|TLS)='`) returned nothing because the file uses `export KEY=value` lines; the values above come from the export-prefixed form.

## 4. Expiry sanity on 587

```
$ openssl s_client -starttls smtp -connect mail.assilvestrar.club:587 -servername mail.assilvestrar.club </dev/null 2>/dev/null \
    | openssl x509 -noout -checkend 0
Certificate will expire
exit=1

$ ... | openssl x509 -noout -checkend 86400
Certificate will expire
exit=1
```

In words: the 587 certificate is **not valid now** (`checkend 0` fails — it expired at 2026-11-19T09:10:43Z, ~1h27m before the probe) and will **not still be valid in 24 hours** (`checkend 86400` fails). Control on 993:

```
$ openssl s_client -connect mail.assilvestrar.club:993 ... | openssl x509 -noout -checkend 0
Certificate will not expire
exit=0
```

Full chain verification (read-only), 587 vs 993:

```
$ openssl s_client -starttls smtp -connect mail.assilvestrar.club:587 -servername mail.assilvestrar.club -verify_return_error </dev/null 2>&1 | grep -iE 'verify'
verify return:1   (x3)
verify error:num=10:certificate has expired
80C07C2E3F7F0000:error:0A000086:SSL routines:tls_post_process_server_certificate:certificate verify failed:ssl/statem/statem_clnt.c:2635:

$ openssl s_client -connect mail.assilvestrar.club:993 -servername mail.assilvestrar.club -verify_return_error </dev/null 2>&1 | grep -iE 'verify'
verify return:1   (x4)
Verification: OK
```

Issuer chain itself resolves (num=10/expired is an expiry error, not an untrusted-issuer error).

## 5. Is the served cert the one the app can trust by name?

587 subject + SAN:

```
$ openssl s_client -starttls smtp -connect mail.assilvestrar.club:587 -servername mail.assilvestrar.club </dev/null 2>/dev/null \
    | openssl x509 -noout -subject -ext subjectAltName
subject=CN=mail.assilvestrar.club
X509v3 Subject Alternative Name:
    DNS:mail.assilvestrar.club
```

993 subject + SAN for comparison:

```
subject=CN=mail.assilvestrar.club
X509v3 Subject Alternative Name:
    DNS:mail.assilvestrar.club
```

Both certificates name `mail.assilvestrar.club` correctly, so **hostname verification is not the problem** — validity dates are. Nothing here tells us *how* the app is configured to trust the name (CA bundle, pins, insecure-skip-verify) beyond the port/TLS values above; no such trust setting was read.

## 6. Local postfix introspection

```
$ command -v postconf
postconf: not available on this host
```

Not available on this host — postfix runs on the remote mail host, so there is nothing local to introspect. (Consistent with the brief's expectation.)

## 7. `TestDevEnvironmentSMTP` current state

```
$ cd /home/claude/webmail && go test -count=1 -run 'TestDevEnvironmentSMTP' ./tests/integration
--- FAIL: TestDevEnvironmentSMTP (0.57s)
    --- FAIL: TestDevEnvironmentSMTP/test1 (0.22s)
        dev_env_test.go:175: SMTP EHLO features before STARTTLS (test1): pod.localdomain | PIPELINING | SIZE 51200000 | ETRN | STARTTLS | ENHANCEDSTATUSCODES | 8BITMIME | DSN | SMTPUTF8 | CHUNKING
        dev_env_test.go:175: SMTP STARTTLS handshake: tls: failed to verify certificate: x509: certificate has expired or is not yet valid: current time 2026-11-19T11:38:14+01:00 is after 2026-11-19T09:10:43Z
    --- FAIL: TestDevEnvironmentSMTP/test2 (0.18s)
        dev_env_test.go:175: SMTP EHLO features before STARTTLS (test2): ... STARTTLS ...
        dev_env_test.go:175: SMTP STARTTLS handshake: tls: failed to verify certificate: x509: certificate has expired or is not yet valid: current time 2026-11-19T11:38:14+01:00 is after 2026-11-19T09:10:43Z
    --- FAIL: TestDevEnvironmentSMTP/test3 (0.17s)
        dev_env_test.go:175: SMTP EHLO features before STARTTLS (test3): ... STARTTLS ...
        dev_env_test.go:175: SMTP STARTTLS handshake: tls: failed to verify certificate: x509: certificate has expired or is not yet valid: current time 2026-11-19T11:38:15+01:00 is after 2026-11-19T09:10:43Z
FAIL
FAIL	git.assilvestrar.club/lourenco/webmail/tests/integration	0.574s
FAIL
EXIT=1
```

Exit code **1**. One-line message: `tls: failed to verify certificate: x509: certificate has expired or is not yet valid: current time 2026-11-19T11:38:14+01:00 is after 2026-11-19T09:10:43Z`.

Note the test's own reachability line proves TCP + STARTTLS negotiation still works on 587 and the server advertises STARTTLS; the failure is purely certificate validity. Full suite was not run.

## What this does and does not support

Supported by the data:
- 587 and 465 present cert `C7:42:...:1B`, notAfter `Nov 19 09:10:43 2026 GMT`, expired ~1h27m before the probe.
- 993 presents a different, currently valid cert `76:CC:...:F9`, notAfter `Feb 14 18:35:48 2027 GMT`.
- The app is configured for `WEBMAIL_SMTP_PORT=587`, `WEBMAIL_SMTP_TLS=starttls` — the stale endpoint.
- The postfix restart did not put the new certificate on 587/465.

Not established by this probe:
- *Why* 587/465 still serve the old cert (path in `main.cf`, `smtpd_tls_cert_file` vs `smtpd_tls_chain_files`, missing reload of the actual TLS-loading daemon, SNI map, etc.). postfix config was unreachable from this host.
- Whether the renewed cert files exist on the mail host and where.
- Whether port 465 has the same root cause as 587 (identical fingerprint, so same file today).

## Resolution — 2026-11-25

Closed. Ports 587, 465 and 993 now all serve the renewed certificate
(`notAfter Feb 14 18:35:48 2027 GMT`, the same one 993 already presented when this
probe was taken), and `go test ./tests/integration/ -run TestDevEnvironmentSMTP -count=1`
passes for every configured account. The cause recorded above (587/465 left on the
expired cert after the postfix restart) is no longer reachable, and this note makes
no claim about the fix path — only that the endpoints and the test agree today.
