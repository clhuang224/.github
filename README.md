# Shared GitHub configuration

This repository provides a default pull request template and a Dependabot
configuration to copy into individual projects.

## Pull requests

GitHub uses the [pull request template](.github/pull_request_template.md)
as the [account default](https://docs.github.com/en/communities/setting-up-your-project-for-healthy-contributions/creating-a-default-community-health-file)
for repositories without their own PR template. Keep this repository public
and the template on the default branch.

## Dependabot

The [Dependabot template](templates/dependabot.yml) targets npm projects
with a package manifest at the repository root. Each project maintains
its own copy. Changes here do not propagate automatically.

- **New configuration** — Copy the template to `.github/dependabot.yml`
  in the target repository. Review the schedule and cooldowns before
  committing.
- **Existing configuration** — Copy the groups you want into the root
  npm entry in the existing file. Check for name conflicts, especially
  with security update groups. Preserve project-specific settings and
  entries for other directories and ecosystems.

The template checks for updates on Mondays at 09:00 in `Asia/Taipei`.
The cooldown is 3 days by default and 14 days for major releases.

| Group | Packages | Version updates |
| --- | --- | --- |
| `testing` | Vitest and Testing Library | All |
| `linting` | ESLint, TypeScript ESLint, Prettier, Oxlint and Oxfmt | All |
| `others` | Remaining packages | Minor and patch |

Dependabot uses the [first matching group](https://docs.github.com/en/code-security/reference/supply-chain-security/dependabot-options-reference#groups).
Place specific rules before catch-all rules such as `others`. If you
already use a group like `npm-minor-and-patch`, review whether it should
be replaced by `others` before copying the template.
