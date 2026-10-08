# 01: Module, project layout, and config

**What to build:** The Go module exists with the agreed layout and a config package that loads TOML + env, so every later ticket has a home and a way to read settings.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] go.mod pins go-imap/v2 (>= v2.0.0-beta.8), go-smtp, go-message (+ charset), pgx/v5, bluemonday, html2text, go-sasl; `go build ./...` and `go vet ./...` pass
- [ ] layout matches the blueprint (cmd/webmail, internal/{config,server,session,auth,imap,cache,mailparse,sanitize,compose,smtp,web,plugins}, migrations, templates/partials, static, tests/integration); no internal/message package
- [ ] config loads TOML with env overrides for server, imap, smtp, postgres, session (encryption key + key id), limits; invalid config fails fast with an actionable error
- [ ] config doc example committed; `go test ./internal/config` passes
