# 25: Remote content blocking and cid resolution

**What to build:** Remote images are blocked until the user asks for them, while inline cid images still work.

**Blocked by:** 24 HTML sanitization: bluemonday + CSS policy

**Status:** ready-for-agent

- [ ] remote images replaced with a blocked_src placeholder; click-to-load re-renders with images allowed
- [ ] cid: references resolve to internal part URLs (not the network)
- [ ] per-user image policy (allow/ask/never) honored
