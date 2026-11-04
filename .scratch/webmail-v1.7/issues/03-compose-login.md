# 03: Compose and login

**Type:** task
**Status:** resolved

## Work

Apply the grammar to the compose form (recipients, subject, body, attachments, actions, and the sent-completion view) and the login panel. Compose fields get comfortable fixed measures instead of stretch-to-fill; the login panel is capped and centered per the grammar. No send/draft/resume behavior changes — the v1.6 compose lifecycle tests must stay green unmodified.

## Acceptance

- Compose fields and the sent view sit within the documented measure; no stretch-to-fill boxes.
- Login panel renders capped and composed in both themes.
- All existing compose/send/draft tests pass unmodified; no-JS flows intact.
- Reviewer pass with screenshots passes; maintainer eyeball accepts.

## Blocked by

01

## Answer

Landed as commit 782056b (branch `v1.7-ticket-03`, merged to `v1.7`): compose is a form surface capped at `var(--measure-form)` — form, saved-draft notice and sent completion all inside the measure, whole-page compose centred — with every gap on the spacing ladder and the link-actions on the control scale; the login panel keeps its pinned `min(26rem, 100% - 2rem)` centred cap. CSS-only change plus focused seam tests (`internal/server/compose_login_grammar_css_test.go`); existing compose/send/draft tests green unmodified.

Independent reviewer pass: **PASS** (deepseek-v4.1-flash, image-capable). One P2 — the sent-completion and in-pane (reply) compose had no screenshot evidence — was addressed by capturing them with the new `browser-smoke/cmd/shots` tool: `compose-sent-*` (a real send to the probe's own mailbox) and `compose-reply-*` (reply opened in the mail pane) at 1440×900, 390×844 and 3072×1728, light and dark, in `/home/claude/webmail-shots/webmail-shots-03/`. One P3 noted: in-pane compose is deliberately left-aligned in the flexible column (the pane's padding is the inset; DESIGN.md "a cap is a maximum, never a target").
