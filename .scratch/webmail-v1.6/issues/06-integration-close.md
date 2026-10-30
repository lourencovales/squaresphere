# 06: Integration and close

**Type:** task
**Status:** pending
**Blocked by:** 01, 02, 03, 04, 05

## Work

Merge only reviewed lanes, resolve cross-lane interactions, and obtain a bounded independent integration review. Update DESIGN.md, docs/frontend.md, compatibility notes where routes change, blueprint status, and generated BLUEPRINT.md. Run formatting, build, vet, full tests, and targeted browser checks at desktop and phone sizes.

## Acceptance

- Every implementation ticket has independent review evidence and findings resolved.
- Documentation matches shipped behavior and generated blueprint is drift-free.
- `gofmt -l .` is empty; `CGO_ENABLED=0 go build ./...`, `go vet ./...`, and `go test ./...` pass.
- Targeted browser checks cover focus/history/search return, compose recovery, keyboard rows, confirmations, and mobile polish.
