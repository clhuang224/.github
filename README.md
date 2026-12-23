# Shared GitHub configuration

This repository contains a [Dependabot template](templates/dependabot.yml)
and a Go CLI that syncs npm version update groups across local repositories.

## Usage

Run from this directory with Go 1.23 or later. Pass one or more existing
repository directories. The CLI only reads and writes local files.

```sh
go run ./cmd/repo-sync --check ../bus
go run ./cmd/repo-sync ../bus ../another-project
git -C ../bus diff -- .github/dependabot.yml
```

Check mode reports which repositories need changes without writing files.
The compiled CLI exits with 0 on success, 1 for pending changes in check
mode and 2 for errors. It continues to process other paths after an error.
Use the compiled binary when a script needs to distinguish exit codes.

```sh
go build -o ./repo-sync ./cmd/repo-sync
./repo-sync --check ../bus
```

The binary embeds the template. Rebuild it after editing the template.

## Sync behavior

New projects get the entire template at `.github/dependabot.yml`. Review
the weekly schedule and cooldowns before committing.

For existing `.yml` or `.yaml` files, the CLI requires exactly one npm
entry with `directory: /`. It updates that entry's groups and preserves
the surrounding settings, including other directories and ecosystems.
Use block-style YAML. The groups block may be reformatted.

Local groups take precedence. The CLI replaces these managed groups in
template order, including any local changes within their definitions.

| Group | Packages | Version updates |
| --- | --- | --- |
| testing | Vitest and Testing Library | All |
| linting | ESLint, Prettier, Oxlint, Oxfmt and related packages | All |
| others | Remaining packages | Minor and patch |

A local catch-all group can shadow shared rules. The CLI removes the old
`npm-minor-and-patch` group only if it contains exactly
`applies-to: version-updates` and `update-types: [minor, patch]`.
A security update group with a managed name stops the sync for that file.

## Development

The entry point is in [cmd/repo-sync](cmd/repo-sync). The merge logic
and tests live in [internal/dependabot](internal/dependabot).

```sh
go test ./...
go vet ./...
```
