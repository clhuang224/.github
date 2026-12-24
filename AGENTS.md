# Project guide

This repository maintains shared GitHub templates. See the [README](README.md)
for how each template is used.

- Keep the [pull request template](.github/pull_request_template.md) useful
  across projects. Avoid checks tied to a specific language or framework.
- Keep the [Dependabot template](templates/dependabot.yml) reusable. Leave
  project-specific settings and migrations in the consuming repository.
- When changing group rules, check their order and update the README if
  package coverage, update types, scheduling or cooldowns change.

## Validation

Check relative Markdown links and run `git diff --check`. Verify that
changed YAML files parse. Review Dependabot changes against the
[Dependabot options reference](https://docs.github.com/en/code-security/reference/supply-chain-security/dependabot-options-reference).
