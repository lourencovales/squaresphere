# 20: ManageSieve filter editor prototype

**Type:** prototype
**Blocked by:** 19
**Status:** resolved

## Question

What should the filter editor look and behave like? The choice is between a raw Sieve script editor (textarea, syntax-ish, validation on save) and a rules-builder UI that generates Sieve. Build the cheapest throwaway artifact that raises the fidelity of this decision — an htmx fragment or a static mock — using the `prototype` skill. Link the artifact from this ticket and record which direction the decision goes. Feeds ticket 21.

## Prototype (2026-10-10)

Built a throwaway static mock with both options side by side: [`prototypes/managesieve-editor.html`](prototypes/managesieve-editor.html).

- **A — Raw Sieve editor:** script picker (list/new/delete/activate) + a `<textarea>` with `Check & save` / `Revert`, and the server's advertised `SIEVE` extension list shown.
- **B — Rules builder:** a couple of rule rows (match header / action move-to + stop; vacation) with `Add rule` / `Check & save` / `View generated Sieve`, where the generator hands off to the raw editor for anything outside the baseline.

React to A vs B (or a hybrid); that decision resolves this ticket and unblocks 21.

## Answer (2026-10-10)

**Both, in one UI.** Ticket 21 builds a **rules builder** *and* a **raw Sieve editor** together: the builder generates the script and hands off to the raw editor ("View generated Sieve") for anything outside the baseline; the raw editor is always available for power users. The baseline the builder covers is driven by the server's advertised `SIEVE` capability. Feeds ticket 21.
