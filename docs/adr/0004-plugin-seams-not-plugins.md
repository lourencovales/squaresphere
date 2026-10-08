# No plugins in v1, but plugin seams and a hook bus are built now

v1 ships no plugin loading, yet module boundaries are drawn so a Roundcube-like plugin system can be retrofitted: clean Go interfaces (seams) at `message.render`, `message.send`, `folder.list`, `message.load`, `login_after`, and `settings.render` from the start, with a typed hook bus introduced in Phase 8 and the earlier call sites updated to dispatch through it. Building the bus before v0.2 has a consumer would be speculative; omitting the seams would make the retrofit invasive.

## Considered Options

- **Full plugin system in v1** — rejected: no plugins are wanted yet, and the loading mechanism (compile-time vs gRPC vs WASM) is unresolved.
- **No seams at all** — rejected: retrofitting plugin points into call sites after they exist is exactly the invasive change the seams avoid.
