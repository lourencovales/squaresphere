# 24: HTML sanitization: bluemonday + CSS policy

**What to build:** Untrusted email HTML is reduced to an email-safe allowlist with CSS the project can trust.

**Blocked by:** 18 Message open fetch and streaming parse

**Status:** ready-for-agent

- [ ] bluemonday custom email policy: email-safe elements/attributes; URL schemes http/https/mailto; RequireParseableURLs; no <style> element
- [ ] inline style attributes filtered by a property allowlist forbidding url()/image-set()/var()/env() wrappers and position:fixed/sticky/absolute
- [ ] probe messages for SVG feImage, SMIL animate, and unquoted url() injection produce safe output
