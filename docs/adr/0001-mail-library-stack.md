# IMAP, SMTP, and MIME stack: emersion go-imap/v2, go-smtp, go-message

We build on emersion's Go mail stack — go-imap/v2 (pinned at or above v2.0.0-beta.8), go-smtp v0.24+, and go-message v0.18.2 with the charset blank-import. v2 is still a beta, but v1 lacks the CONDSTORE, IDLE/UnilateralDataHandler, and streaming APIs that the envelope cache and realtime design depend on, and swapping the client later would touch the entire IMAP layer.

## Considered Options

- **go-imap v1** — stable, but no CONDSTORE, no streaming body reads, and no unilateral-data handling.
- **go-mail/mail** — rejected. It is not a fork of `go-message`: it is a fork of **gomail**, a sending-only wrapper with no MIME parsing engine, so it could not cover parsing. The repository is archived read-only (2024-11-28) and unmaintained, so new work uses `go-smtp` for sending and `go-message` for parsing. See `docs/research/00-go-mail-libraries.md`.
