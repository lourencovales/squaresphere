# Research briefs

Primary-source research gathered before the blueprint was written. Each brief is a background agent's cited findings; the blueprint (`docs/blueprint.json`) and the ADRs in `docs/adr/` cite the relevant ones. Kept verbatim as evidence — they are not maintained docs.

| Brief | Topic |
| --- | --- |
| [00](./00-go-mail-libraries.md) | emersion Go mail libraries: go-imap v1 vs v2, go-smtp, go-message; v2 beta status and QRESYNC/COMPRESS gaps |
| [01](./01-html-sanitization.md) | HTML sanitization: bluemonday custom policy, CSS bypass classes, remote content, sandboxed rendering |
| [02](./02-mime-edge-cases.md) | MIME parsing edge cases: encoded-words, charset fallback, multipart nesting, malformed CTEs, header injection |
| [03](./03-imap-caching-performance.md) | IMAP list performance and caching: `(mailbox, UIDVALIDITY, UID)` keys, partial fetches, connection budget, Roundcube's cache tables |
| [04](./04-roundcube-plugin-architecture.md) | Roundcube's hook bus and a Go-native plugin design: compile-time registry vs gRPC vs WASM; htmx partial slots |
| [05](./05-postfix-dovecot-postgres-integration.md) | postfix + dovecot + postgres integration: SQL passdb/userdb, master user, submission on 587, Dovecot capabilities and limits |
