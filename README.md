# Shared GitHub configuration

This repository holds a [pull request template](.github/pull_request_template.md)
and a [Dependabot template](templates/dependabot.yml) for personal projects.
The CLI is also a small project for learning Go.

## Scope

`repo-sync` syncs npm version update groups in local checkouts. It only
touches the repositories passed on the command line. Review the diff and
commit changes yourself. The CLI does not contact GitHub or open PRs.

Run one writer at a time. Save any pending edits before syncing and avoid
editing the same configuration during a run. The CLI stages each update
in a temporary file, but it does not coordinate concurrent edits.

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
Use a single YAML document. When groups change, the CLI writes the
whole document and may normalize indentation, quoting and line endings.
Exact formatting and general-purpose YAML editing are outside its scope.
Avoid anchoring the root npm entry or its `groups` mapping. The CLI
refuses to rewrite either anchor because other entries may reuse it.

Local groups with other names stay ahead of the managed groups.
The CLI replaces these managed groups in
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

Start with [main.go](cmd/repo-sync/main.go) to see how the CLI processes
each repository. Follow `Sync` in [sync.go](internal/dependabot/sync.go)
for file handling, then `merge` in [merge.go](internal/dependabot/merge.go)
for the group rules. The [tests](internal/dependabot/sync_test.go) include
examples of local groups and security conflicts.

```sh
go test ./...
go vet ./...
```
