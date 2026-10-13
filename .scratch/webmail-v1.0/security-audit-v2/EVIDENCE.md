# v1.0 security re-audit — execution evidence

**Target:** commit `d26f4679587a0b013fe605ddae58d3a888067678` (`git describe`: `v1.0-2-gd26f467`)
**Environment:** Go 1.27.2 linux/amd64; dev app live on 127.0.0.1:8080; Postgres 127.0.0.1:55432; Chrome for Testing `chrome-headless-shell` provisioned.
**Who executed:** the parent session (has a shell). The `reviewer` agent that reads this file is **read-only** — no shell, no test execution. Do not claim to have run anything.

This file records what *was* executed. Nothing below is a claim by the reviewer; it is raw evidence to judge the threat-model claims against.

## Commands and outcomes

| Command | Result | Raw log |
| --- | --- | --- |
| `go build ./...` | OK | — |
| `go vet ./...` | OK, no diagnostics | — |
| `go test ./...` | **30 packages `ok`, 0 `FAIL`** | `04-full-test.txt` |
| `go test ./internal/sanitize -run 'TestHostileProbes\|TestHostileProbesThroughRenderBody\|TestInlineStyleRejectsPositioning\|TestNoSrcsetOrPing\|TestSVGDescendant\|TestMessageScopeCSP' -v` | all PASS (47 `TestHostileProbes*` subtests) | `05-sanitize-tests.txt` |
| `go test ./internal/session/... ./internal/store/... ./internal/auth/...` | ok | `04-full-test.txt` |
| `go test ./internal/storage/... ./internal/dav/...` | ok | `04-full-test.txt` |
| `go test ./internal/server/...` | ok (3.39s) | `04-full-test.txt` |
| `scripts/seed-mail.sh test1` | appended 50 fixture messages | — |
| browser smoke, seeded (`tools/browser-smoke`, `go run ./cmd/smoke`) | **exit 0** | `03-browser-smoke-seeded.txt` |

An earlier unseeded smoke (`02-browser-smoke.txt`) failed 4 checks (`SANDBOX-IFRAME`, `SEARCH`, `KEYBOARD`, `REALTIME-OOB`) purely because INBOX was empty after the integration suite reset it — the README's documented warm-cache/seed gotcha. After re-seeding, all four resolved to PASS/SKIP and the smoke exited 0.

## Direct probe: CSS `image()` / `url()` / `image-set()` primitives

`01-imagefn-probe.go.txt` is the temporary probe test (added, run, removed; tree clean). `01-imagefn-probe.txt` is its output. Every variant was fed to both the raw sanitizer and `RenderBody(..., RemoteAsk, ...)`:

| Input (`style="…"`) | raw output | render output | `blocked` |
| --- | --- | --- | --- |
| `background:image(//evil.example/a.png)` | `<p>x</p>` | `<html><head></head><body><p>x</p></body></html>` | false |
| `background:image('//evil.example/a.png')` | `<p>x</p>` | same | false |
| `background:url(//evil.example/a.png)` | `<p>x</p>` | same | false |
| `background:image-set(//evil.example/a.png)` | `<p>x</p>` | same | false |
| `background:image(https://evil.example/a.png)` | `<p>x</p>` | same | false |
| `<td background="image(//evil.example/a.png)">x</td>` | `<td>x</td>` | `<html>…<body>x</body></html>` | false |

No variant left `image(`, `url(`, `image-set(`, `evil.example`, or any `http(s):` token in the output. The `image(` entry is present in `internal/sanitize/css.go` `forbiddenStyleTokens`.

## Browser smoke (seeded), security-relevant rows

| Check | Result | Evidence |
| --- | --- | --- |
| `CSP` | PASS | `default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'`; an inline script did **not** run |
| `SANDBOX-IFRAME` | **SKIP** | checked 1 row without finding an HTML message body iframe (`Present:false Sandbox: HasDoc:false`) — the seeded page had no HTML message, so the frame path was not exercised in-browser |
| `CSRF-FAILURE` | PASS | corrupted token → rendered error fragment `"Your session expired. Please try again."` (POST `/compose/draft` → 403) |
| `LOGIN-FAILURE` | PASS | rejected login re-rendered `#login-error` in place; `"Incorrect email address or password."` (POST `/login` → 401) |
| `SW-REGISTERED` | PASS | service worker controlling the page (`/sw.js` activated) |
| `OFFLINE-PAGE` | PASS | offline reload served the cached page + offline banner |
| `IMIP` | PASS | appended iMIP REQUEST; message view rendered the RSVP banner with an "Accept" control |
| `SEARCH` | PASS | 50 rows (source=cache) |
| `REALTIME-OOB` | PASS | out-of-band append appeared in `#message-list` during the long poll |
| `KEYBOARD` | PASS | `j`/`k` moved selection; `?` toggled help |

## Explicitly NOT executed (do not assume these were tested)

The following were named by the v1.0 adversarial pass as probes worth running, and **were not run** in this pass. If a claim depends on one, say so and name the probe rather than treating it as covered:

1. **A real remote image actually loading after click-to-load.** No click-to-load check exists in the smoke; `SANDBOX-IFRAME` skipped. Only the unit tests (`TestMessageScopeCSPWidensOnlyWhenRemoteIsAllowed`, `TestMessageViewAllowsRemoteImagesUnderAllow`) cover the widened `img-src`.
2. **Concurrent login-lockout race** (check-then-act) and the **fixed-window boundary** burst.
3. **`X-Forwarded-For` rotation behind a trusted proxy** (needs a configured `server.trusted_proxies` prefix).
4. **A DTSTAMP-stripped replayed REQUEST** overwriting newer reply state (needs a calendar/iMIP harness).
5. **Service-worker page cache across a server-side TTL expiry** with no SW-visible navigation.
6. **Vault AAD envelope relocation** between two sessions under the same key (needs DB write access).
7. **`image/svg+xml` served inline** through the part route.

## Raw artefacts

- `01-imagefn-probe.txt`, `01-imagefn-probe.go.txt`
- `02-browser-smoke.txt` (unseeded), `03-browser-smoke-seeded.txt` (seeded)
- `04-full-test.txt`, `05-sanitize-tests.txt`
