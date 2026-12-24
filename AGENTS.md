# Project guide

## Scope

Read the [README](README.md) for the supported workflow. Keep the CLI
small enough for someone learning Go to trace from the command line to
the file update. Explain unfamiliar Go idioms when discussing changes.

## Implementation and review

- Prefer direct control flow and small functions with descriptive names.
  Introduce abstractions when a concrete use case calls for them.
- Preserve unrelated settings, local group priority and security rules.
  Return an error before writing if a configuration cannot be updated safely.
- Keep check mode read-only. A second sync should leave the file unchanged.
- Assess review findings against the documented single-writer workflow.
  Distinguish data loss from harmless formatting changes.
- Reject unsupported input with a clear error. Keep one-time migrations
  in the affected repository and follow the platform scope in the README.

## Validation

Run `gofmt` on changed Go files, then `go test ./...` and `go vet ./...`.
Use temporary directories for write tests. When changing merge behavior,
check a configuration with multiple ecosystems and inspect the diff.
