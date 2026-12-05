# The six prose-reading tests are deleted; code facts are generated instead

**Status:** resolved
**Type:** task
**Blocked by:** none

**Decision (grill, 2026-12-05).** Tests are for code. A test that reads a `.md`
and asserts its text is deleted, and any fact it pinned moves to a generated
view of the code it duplicates. Recorded in ADR-0027.

## Symptom

Seven test functions in six files assert prose:

| Test | Reads |
| --- | --- |
| `TestReadmeLayoutListsEveryPackage` (`readme_layout_test.go`) | `README.md` |
| `TestADRIndexListsEveryDecision` (`docs_adr_index_test.go`) | `docs/adr/README.md` |
| `TestDeploymentDocMatchesShippedUnit` (`cmd/webmail/deployment_test.go`) | `docs/deployment.md` |
| `TestEveryFrozenRouteIsRegistered`, `TestTheContractSelectorsAreRenderedExactlyOnce` (`internal/server/compatibility_contract_internal_test.go`) | `docs/compatibility.md` |
| `TestBlueprintMDMatchesJSON` (`internal/server/blueprint_test.go`) | `docs/BLUEPRINT.md` |
| `TestDesignMDMatchesAppCSS` (`internal/server/assets_test.go`) | `DESIGN.md` |

They make every documentation edit a code change, and they enforce a shape on
prose that is not a contract with the code.

## Done means

- The seven functions and their now-unused helpers are gone; the files that held
  only them are gone; `internal/server/assets_test.go` keeps its colour-contrast
  tests and loses the frontmatter comparison.
- The facts they pinned are derived instead, per `derived-docs-generated.md`:
  route inventory, `DESIGN.md` frontmatter from `app.css`, the deployment unit
  included from `systemd/`.
- `docs/compatibility.md`'s "How this document is maintained" paragraph stops
  describing the deleted test and says what replaced it.
- `go build ./...`, `go vet ./...`, `go test ./...` pass.
