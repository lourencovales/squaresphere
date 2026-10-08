# 41: Plugin seams: hook bus, retrofit, docs

**What to build:** The typed hook bus exists and the real seams dispatch through it, with the plugin architecture documented. (Non-blocking for the v0.1 tag.)

**Blocked by:** 26 Sandboxed render, two-scope CSP, link interception, 32 Sent copy and send failure UX, 34 Realtime UI updates, 37 UX polish: keyboard, settings, themes, a11y

**Status:** ready-for-agent

- [ ] internal/plugins hook bus with typed args + abort/break semantics, unit tested
- [ ] bus used by >=3 real seams (message.render, message.send, folder.list) with the earlier call sites retrofitted
- [ ] docs/plugins.md (contract, lifecycle, UI slots, loader decision tree: compile-time now, gRPC/WASM future) and docs/frontend.md (datastar vs htmx rationale) complete; no external plugin loading code in v1
