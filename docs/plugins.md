# Plugin architecture (design document, not a contract)

> **This is a design document, not a contract.** No plugin loading exists in any
> release, and none is planned for 1.x. The hook bus in `internal/plugins` is an
> **internal seam** and is explicitly *excluded* from the v1.0 frozen interfaces
> — see [`docs/compatibility.md`](compatibility.md). Nothing described here may
> be relied upon, and the API may change without notice. This file exists
> because the v0.1 objective asked for a design doc for a Roundcube-like plugin
> system.

Webmail v0.1 loads no plugins. Per [ADR-0004](adr/0004-plugin-seams-not-plugins.md)
the module boundaries a Roundcube-like plugin system needs are drawn up front —
compile-time Go interfaces (*seams*) and a typed runtime *hook bus* — so a later
loader can be added without retrofitting call sites. This document is the design
of record for that system. It is **not load-bearing**: nine releases have shipped
without a loader, and none is planned for 1.x.

## The two layers

- **Seam** — a compile-time Go interface at which behaviour can be substituted.
  Example: `server.FolderSource` (list folders) and `server.Sender` (submit a
  message). Seams are the only extension point that changes code.
- **Hook bus** — runtime dispatch of typed hooks to registered handlers
  (`internal/plugins`). The bus is a seam's dynamic counterpart: the seam call
  site dispatches a named hook, and any registered handler may observe or
  adjust the operation without the call site knowing who is listening.

A seam may run a hook; a hook never replaces a seam. The seam owns the contract
(what the operation is); the hook bus owns participation (who gets consulted).

## Hook bus contract

`internal/plugins` is the whole implementation (`hookbus.go`). A handler is a
typed Go function:

```go
type Handler[T any] func(ctx context.Context, args *T) Outcome
```

- **Typed arguments.** Each hook name is bound to exactly one argument struct
  by its first registration. A hook receives a pointer to that struct and
  mutates it in place; the caller reads the mutated struct after dispatch.
  Registering a second argument type for the same name is an error, not a
  silently dead hook.
- **`Outcome` flow control.** The zero value continues. `Break` stops the
  remaining handlers for this dispatch but keeps what earlier handlers mutated.
  `Abort` does the same and additionally asks the caller to abandon the guarded
  operation (for example, cancel a send). `Abort` wins when both are set.
- **Synchronous and ordered.** Handlers run in registration order, inline on the
  calling goroutine.
- **Concurrency-safe.** Registration, unregistration, and dispatch may happen
  from any goroutine. Dispatch clones the handler list under a read lock and
  runs it outside the lock, so a handler may itself register or unregister
  without deadlocking; a change made during a dispatch affects later dispatches
  only.
- **Registration lifetime.** `Register` returns an `unregister` function that
  removes exactly that handler and is safe to call repeatedly.
- **No errors from the bus.** Handlers signal intent through `Outcome`, not by
  returning an error. A hook that wants the caller to fail the operation returns
  `Abort` and the caller maps that to its own user-facing error. The bus adds no
  I/O and does no logging of its own.

### Hook catalog

ADR-0004 reserves six seam names. The three marked *wired* already dispatch
through the bus; the others are named so a loader can register against them
without a rename, but no call site dispatches them yet.

| Hook | Seam | Arguments | Abort means |
| --- | --- | --- | --- |
| `message.render` *(wired)* | `server.renderHTMLBody` | `messageRenderArgs{Folder, UID, HTML}` | suppress the HTML body render |
| `message.send` *(wired)* | `server.handleComposeSend` | `messageSendArgs{From, Recipients, Subject, Size}` | cancel the send |
| `folder.list` *(wired)* | `server.folderTree` | `folderListArgs{Folders}` | suppress the folder tree |
| `message.load` | message open | — reserved — | — |
| `login_after` | successful login | — reserved — | — |
| `settings.render` | settings page | — reserved — | — |

The argument structs are defined unexported in `internal/server`, next to the
seam that dispatches them, so they can use the server's own types. The hook
*names* live in `internal/plugins` as constants.

## Lifecycle

The bus is populated in two phases, mirroring Roundcube's `load_plugin` vs
`init()` (see [`docs/research/04-roundcube-plugin-architecture.md`](research/04-roundcube-plugin-architecture.md)):

1. **Register** — a plugin contributes handlers into the bus. Peer plugins may
   not be registered yet, so registration only records intent.
2. **Attach** — the host hands the plugin its context (config, template engine,
   router, bus). Attach is where handlers that depend on peers or host state are
   registered.

v0.1 has neither phase: `server.New` builds an empty bus and nothing registers
on it. The zero value of `plugins.Bus` is usable, so tests and future loaders
can construct one without a constructor.

## UI extension (design)

Plugins contribute UI as server-rendered HTML partials, never by shipping
client-side templates. The htmx analogue of Roundcube's `template_container`
and `register_handler` (see research brief 4 §5.7) is:

- **Named container slots.** Host templates render
  `<div hx-get="/plugins/{name}/partial" hx-trigger="load" hx-swap="innerHTML">`;
  the plugin serves the fragment.
- **Server-rendered fragments.** A plugin owns template fragments and returns
  HTML for a slot; `HX-Request` lets one handler serve both a full page and a
  fragment.
- **Multi-region updates.** After a plugin action the server may push
  `hx-swap-oob="true"` elements and fire client events with `HX-Trigger`,
  mirroring Roundcube's OOB/JS event model.
- **Static assets.** Plugin CSS/JS mount under `/plugins/{name}/…`.

No slot is implemented in v1. This is the shape a loader would target.

## Loader decision tree

The bus API is loader-agnostic; only how handlers get *into* the bus changes.
The options, in increasing cost and isolation:

1. **Compile-time registration (recommended baseline).** Plugins are in-tree Go
   packages that register in `init()`; the edition selects them with blank
   imports or build tags. Zero runtime overhead, full type safety, no version
   drift. Cost: every plugin ships in the binary and a change needs a rebuild.
   This is what the [Go `plugin` package docs](https://pkg.go.dev/plugin)
   themselves recommend.
2. **Do not use the stdlib `plugin` package.** It is Linux/FreeBSD/macOS only,
   requires host and plugin to match toolchain, build tags, and dependency
   versions exactly, cannot unload, and has race-detector gaps.
3. **Subprocess plugins over gRPC.** The HashiCorp `go-plugin` model: the host
   spawns a plugin process and speaks gRPC over a Unix socket. Crash isolation,
   polyglot, hot reload by restart. Cost: protobuf contracts plus process
   supervision; the `message.send` RTT budget tolerates it, hot render loops do
   not. Estimated **+4–8 weeks** over the baseline.
4. **WebAssembly via wazero.** Sandboxed by default, polyglot, hot reload by
   re-instantiation. Mature tooling (`knqyf263/go-plugin`, Extism). Cost: WASI
   ABI churn, serialization at the boundary, slower CPU-bound code. Estimated
   **+3–6 weeks** over the baseline.

Decision rule: start with (1). Move to (3) only when plugins come from *outside*
the repository and process isolation is required; choose (4) when untrusted
polyglot plugins are required. Both keep the same hook registration API, so the
bus and the seams do not change.

### Manifest (design)

A plugin manifest is the `info()` / `composer.json` equivalent: name, vendor,
version, license, required host version, required peer plugins, and a config
section merged over the host config. Dependency resolution runs before Attach
and fails loudly when a required plugin is missing. No manifest type is
implemented in v1.

## Deliberately absent in v1

- No plugin loading of any kind (no dynamic loading code ships).
- No per-request plugin scoping (`filter()` equivalent); all hooks are global.
- No plugin config merge, localization catalog, or manifest parser.
- No UI slot rendering.

These are documented here rather than left implicit, per ADR-0004 and the
Phase 8 scope in `docs/BLUEPRINT.md`. All remain absent in 1.0, and the hook bus
stays outside the frozen interfaces in [compatibility.md](compatibility.md).
