# 05: Settings, contacts, and filters

**Type:** task
**Status:** resolved

## Work

Apply the grammar to the remaining surfaces: settings, contacts, and filters (including the delete confirmations). Forms get the documented measure and control scale; placements stop reading as stacked full-width blocks. No handler, CSRF, or confirmation behavior changes.

## Acceptance

- All three surfaces sit within the documented measure and control scale.
- Existing tests for these routes pass unmodified.
- Both themes, no horizontal overflow at 1440×900 and 390×844.
- Reviewer pass with screenshots passes; maintainer eyeball accepts.

## Blocked by

01

## Answer

Landed as commit 705d8aa (branch `v1.7-ticket-05`, merged to `v1.7`): a shared `.page` shape — one centred column of panels at `calc(var(--measure-form) * 2 + var(--pane-gap))` — carries settings (preferences beside identities as two form-measure columns), contacts (form beside address book) and filters (column of panels, rules as sub-panels); the three delete confirmations stay dialogs at `var(--measure-dialog)`, centred with the page's inset. Only the three root class lists changed in templates; no handler/CSRF/confirmation changes; existing route tests green unmodified.

Independent reviewer pass: **PASS** (deepseek-v4.1-flash, image-capable). One P2 — no screenshots of the delete confirmations — was addressed by driving the real flows with the `shots` tool: identity-confirm (throwaway identity created) and contact-confirm (throwaway contact created) captured at 1440×900, 390×844, 3072×1728, light and dark, in `/home/claude/webmail-shots/webmail-shots-05/`. **Limitation:** the filter delete-confirmation could not be rendered here — ManageSieve (4190) is unreachable on the reference dev server, so the filters editor shows its unavailable notice; the dialog is pinned structurally by the same shared `.confirm-delete` rules and `account_pages_templates_internal_test.go`. P3 noted: `.page`'s border-box padding leaves the two settings tracks 12px under the form measure; report-only.
