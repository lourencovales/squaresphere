# 39: Integration test suite completion

**What to build:** The full integration pyramid runs green against the dev stack.

**Blocked by:** 38 Security hardening pass

**Status:** in-review

- [x] integration tests cover auth round-trip, pool reuse, IDLE event, cold/warm list, search, send round-trip, attachment download, sanitizer probes
- [x] tests run against the provided mail server and local Postgres and pass consistently (no flakes)
- [x] CI target runs vet, race tests, and integration

## How to run

See `tests/integration/README.md` for the flow-to-test map, lane assignment,
and prerequisites. In short:

```sh
set -a; . /home/claude/webmail-dev/dev.env; set +a
go test ./tests/integration/ -count=1   # the suite
./scripts/ci.sh                         # gofmt + build + vet + race tests + suite
```

Shared setup lives in `tests/integration/harness_test.go`: one env loader
(`loadDevEnv`), one lane resolver (`accountFor`), one authenticated dialer
(`dialAccount`), one scratch-mailbox creator (`scratchMailbox`, with per-process
unique names) and one cleanup (`removeMailbox`).
