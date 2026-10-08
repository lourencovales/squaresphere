# 25: Remote content blocking and cid resolution

**What to build:** Remote images are blocked until the user asks for them, while inline cid images still work.

**Blocked by:** 24 HTML sanitization: bluemonday + CSS policy

**Status:** in-review

- [x] remote images replaced with a blocked_src placeholder; click-to-load re-renders with images allowed
- [x] cid: references resolve to internal part URLs (not the network)
- [x] per-user image policy (allow/ask/never) honored

Deferral: live cid rendering needs ticket 23's IMAP part-fetch adapter plus server
wiring (`server.WithPartSource`); until then the part handler fails closed with 501.
This ticket ships the PartSource seam, the part-serving handler, cid rewriting and
the remote-content policy.
