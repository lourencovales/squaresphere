# Webmail v0.1 — final status

The plan of record (`docs/blueprint.json`) is fully implemented on `v0.1-integration`, reviewed, and tagged **v0.1**.

**Health:** `gofmt -l .` empty; `go build ./...`, `go vet ./...`, `go test ./...` all pass with a clean environment **and** with the dev env sourced (`set -a; . /home/claude/webmail-dev/dev.env; set +a`). `./scripts/ci.sh` runs gofmt → build → vet → race suite with coverage → integration suite and prints `CI OK`.

## What shipped

| Area | Tickets |
| --- | --- |
| Foundation | `01` module/layout/config, `02` HTTP+htmx, `03` dev environment, `04` fixtures, `05` schema+migrations, `06` session store, `44` pool registry |
| IMAP core | `07` wrapper, `08` vault, `09` login+CSRF, `10` pool, `11` folders, `14` initial sync, `16` incremental sync, `17` deletes, `30`/`31`/`32` send path |
| Reading | `18` open/parse, `19` message view, `20`/`21`/`22` MIME robustness+corpus+fuzz, `23` attachments, `24`/`25`/`26`/`27` sanitization→remote content→sandboxed CSP→probes+cache |
| UI | `12` folder tree, `13` cache repos, `15` message list, `28` writer, `29` compose+draft, `37` UX polish, `34` realtime UI, `36` quota |
| Realtime/search | `33` IDLE watcher+bus, `35` search with IMAP fallback |
| Hardening + release | `38` security hardening, `39` integration suite, `40` coverage/CI, `41` plugin seams, `42` benchmarks, `43` deployment docs, `45` persisted render cache |

## How to run

```sh
# dev environment
set -a; . /home/claude/webmail-dev/dev.env; set +a
pg_ctl -D /home/claude/webmail-pg/data -l /home/claude/webmail-pg/postgres.log -o "-p 55432 -k /tmp" start

# verify everything
./scripts/ci.sh

# tracker
ls .scratch/webmail-v0.1/issues/           # all tickets, all done
```

Deployment, configuration reference, Dovecot/Postfix notes, backup and upgrade: `docs/deployment.md`. What shipped and the known limitations: `docs/release-notes-v0.1.md`.

## Known limitations (accepted for v0.1)

- Cold-cache population of a 10k mailbox is ~18–20 s (one autocommit `Upsert` per message); the warm path is ~2.1 ms p50. Root cause and tuning knob recorded in `docs/benchmarks.md`.
- The reference dev server does not advertise `QUOTA`, so the graceful-unavailable path is what integration exercises; the QUOTA-supported parser is unit-tested.
- The integration suite assumes one run at a time (three shared accounts) and needs the dev stack to be non-hermetic; it skips cleanly without `dev.env`.
- The realtime watcher is keyed per user, not per user+mailbox, so two tabs on different folders churn one IDLE connection (documented deferral).
- Several browser-dependent behaviours (keyboard navigation, iframe auto-fit/link confirm, theme rendering) are covered by wiring tests but not by a live browser smoke.

## Process notes

Every implemented ticket had an independent `reviewer` pass (different model, fresh context); findings were fixed by a `worker` pass and re-verified. Exported interfaces were frozen during each round (additive changes only), which caught several semantic merge conflicts at the post-merge build. Secrets never entered the repo — dev credentials live in `/home/claude/webmail-dev/dev.env` (chmod 600).

Decisions live in `docs/adr/` (0001–0009), vocabulary in `GLOSSARY.md`, and the plan of record in `docs/blueprint.json` (rendered to `docs/BLUEPRINT.md` by `scripts/render-blueprint.py`).
