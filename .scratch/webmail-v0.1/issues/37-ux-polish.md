# 37: UX polish: keyboard, settings, themes, a11y

**What to build:** The app is usable by keyboard, configurable, themeable, and responsive.

**Blocked by:** 34 Realtime UI updates, 35 Search over cached envelopes with IMAP fallback

**Status:** ready-for-agent

- [ ] keyboard navigation (j/k, o/enter, r, d, f, s) dispatching htmx events, documented
- [ ] settings page (page size, html/plain default, image policy, timezone) persisted in Postgres and honored
- [ ] light/dark theme via CSS variables + prefers-color-scheme; responsive three-pane layout; loading/error/empty states; a11y landmarks/aria/focus
